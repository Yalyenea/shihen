package service

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"shihen/internal/domain"
)

const (
	flushInterval        = 15 * time.Second
	defaultIdleMinutes   = 5
	defaultRetentionDays = 365
)

var restartBackoffs = [...]time.Duration{5 * time.Second, 15 * time.Second, 30 * time.Second}

var _ domain.Dashboard = (*Engine)(nil)

type Engine struct {
	MeasureAgents      func(context.Context, []string) []domain.AgentSpace
	InitialSeenStorage []string
	rescan             chan struct{}
	store              domain.Store
	cloud              *Accounts
	backups            domain.BackupManager
	sources            []domain.Collector
	updates            chan *domain.Snapshot
	changed            chan struct{}
	ops                chan func(*runner)
	done               chan struct{}

	mu              sync.Mutex
	cancel, abort   context.CancelFunc
	started         bool
	err             error
	selected        domain.Range
	customFromMS    int64
	customToMS      int64
	keyboard        bool
	requested       viewState
	aiSettings      domain.AISettings
	historySettings domain.HistorySettings
	idleMinutes     int
	retentionDays   int
}

func New(store domain.Store, sources []domain.Collector) *Engine {
	return &Engine{
		rescan:        make(chan struct{}, 1),
		store:         store,
		sources:       slices.Clone(sources),
		updates:       make(chan *domain.Snapshot, 1),
		changed:       make(chan struct{}, 1),
		ops:           make(chan func(*runner)),
		done:          make(chan struct{}),
		selected:      domain.Today,
		idleMinutes:   defaultIdleMinutes,
		retentionDays: defaultRetentionDays,
	}
}

func (e *Engine) Updates() <-chan *domain.Snapshot { return e.updates }

func (e *Engine) notify() {
	select {
	case e.changed <- struct{}{}:
	default:
	}
}

type viewState struct {
	trayOnly bool
	panel    bool
	query    domain.TrayQuery
}

// SetView distinguishes a menu bar or quick view from the full dashboard.
func (e *Engine) SetView(dashboard, panel bool, query domain.TrayQuery) {
	e.mu.Lock()
	if !panel {
		query.TokenRange = 0
	}
	next := viewState{query: domain.TrayQuery{TokenRange: query.TokenRange}}
	if !dashboard {
		next = viewState{trayOnly: true, panel: panel, query: query}
	}
	if e.requested == next {
		e.mu.Unlock()
		return
	}
	e.requested = next
	e.mu.Unlock()
	e.notify()
}

func (e *Engine) Select(r domain.Range) {
	if r <= 0 && r != domain.Last24Hours && r != domain.AllTime {
		r = domain.Today
	}
	e.mu.Lock()
	e.selected = r
	e.customFromMS = 0
	e.customToMS = 0
	e.mu.Unlock()
	e.notify()
}

func (e *Engine) SelectCustom(fromMS, toMS int64) {
	if toMS <= fromMS {
		return
	}
	e.mu.Lock()
	e.selected = domain.Custom
	e.customFromMS = fromMS
	e.customToMS = toMS
	e.mu.Unlock()
	e.notify()
}

func (e *Engine) SetKeyboard(enabled bool) {
	e.mu.Lock()
	e.keyboard = enabled
	e.mu.Unlock()
	e.notify()
}

func (e *Engine) SetHistory(settings domain.HistorySettings) {
	e.mu.Lock()
	e.historySettings = settings
	e.mu.Unlock()
	e.notify()
}

func (e *Engine) SetAI(settings domain.AISettings) {
	e.mu.Lock()
	settings.EnabledAgents = slices.Clone(settings.EnabledAgents)
	settings.AgentLimits = maps.Clone(settings.AgentLimits)
	e.aiSettings = settings
	e.mu.Unlock()
	e.notify()
}

func (e *Engine) SetIdleMinutes(minutes int) {
	if minutes < 1 {
		minutes = 1
	} else if minutes > 60 {
		minutes = 60
	}
	e.mu.Lock()
	e.idleMinutes = minutes
	e.mu.Unlock()
	e.notify()
}

func (e *Engine) SetRetentionDays(days int) {
	if days <= 0 {
		days = 0
	} else if days < 7 {
		days = 7
	} else if days > 3650 {
		days = 3650
	}
	e.mu.Lock()
	e.retentionDays = days
	e.mu.Unlock()
	e.notify()
}

func (e *Engine) runOp(ctx context.Context, fn func(*runner)) error {
	done := make(chan struct{})
	wrapped := func(r *runner) {
		defer close(done)
		fn(r)
	}
	select {
	case e.ops <- wrapped:
	case <-e.done:
		return errors.New("engine closed")
	case <-ctx.Done():
		return ctx.Err()
	}
	select {
	case <-done:
		return nil
	case <-e.done:
		return errors.New("engine closed")
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (e *Engine) Stats(ctx context.Context) (domain.DBStats, error) {
	var (
		st  domain.DBStats
		err error
	)
	if opErr := e.runOp(ctx, func(r *runner) {
		st, err = r.store.Stats(ctx)
	}); opErr != nil {
		return domain.DBStats{}, opErr
	}
	return st, err
}

func (e *Engine) CountBefore(ctx context.Context, beforeMS int64) (int64, error) {
	var rows int64
	var err error
	if opErr := e.runOp(ctx, func(r *runner) { rows, err = r.store.CountBefore(ctx, beforeMS) }); opErr != nil {
		return 0, opErr
	}
	return rows, err
}

func (e *Engine) Clear(ctx context.Context, scope string) error {
	var err error
	if opErr := e.runOp(ctx, func(r *runner) {
		err = r.store.Clear(ctx, scope)
		if err != nil && !errors.Is(err, domain.ErrClearCompact) {
			return
		}
		scope = strings.ToLower(strings.TrimSpace(scope))
		r.clearMemory(scope)
		if scope == "ai" || scope == "all" {
			r.reloadReports(ctx, true)
		}
		if scope != "system" {
			r.ActivityDays = nil
			r.activityDirty = true
		}
		if !r.pending() {
			r.resetRetry()
		}
		r.History = nil
		r.refresh(ctx)
		r.refreshActivity(ctx)
		r.publish()
	}); opErr != nil {
		return opErr
	}
	return err
}

func (e *Engine) Export(ctx context.Context, w domain.Window, format, path string) error {
	if w.ToMS <= w.FromMS {
		e.mu.Lock()
		w = domain.ResolveWindow(time.Now(), e.selected, e.customFromMS, e.customToMS)
		e.mu.Unlock()
	} else if w.Location == nil {
		w.Location = time.Local
	}
	// Only the database read needs to serialize with writes. File encoding
	// and filesystem latency must not stall the collectors or the UI.
	return e.store.Export(ctx, w, format, path)
}

func (e *Engine) Start(parent context.Context) error {
	e.mu.Lock()
	if e.started {
		e.mu.Unlock()
		return errors.New("engine already started or closed")
	}
	e.started = true
	ctx, cancel := context.WithCancel(parent)
	// An in-flight commit and final emissions must survive producer cancellation.
	ioCtx, abort := context.WithCancel(context.WithoutCancel(parent))
	e.cancel, e.abort = cancel, abort
	e.mu.Unlock()

	r := &runner{Engine: e, events: make(chan message, 32), ioCtx: ioCtx}
	if err := r.initialize(ctx); err != nil {
		e.finish(err)
		return e.err
	}
	go func() { e.finish(r.run(ctx)) }()
	return nil
}

func (e *Engine) finish(err error) {
	if e.cancel != nil {
		e.cancel()
		e.abort()
	}
	e.err = errors.Join(err, e.store.Close())
	e.mu.Lock()
	close(e.updates)
	close(e.done)
	e.mu.Unlock()
}

func (e *Engine) Shutdown(ctx context.Context) error {
	e.mu.Lock()
	select {
	case <-e.done:
		e.mu.Unlock()
		return e.err
	default:
	}
	if !e.started {
		e.started = true
		go e.finish(nil)
	}
	if e.cancel != nil {
		e.cancel()
	}
	e.mu.Unlock()
	select {
	case <-e.done:
		return e.err
	case <-ctx.Done():
		if e.abort != nil {
			e.abort()
		}
		return ctx.Err()
	}
}

type message struct {
	source           string
	event            domain.Event
	exited, canceled bool
	err              error
}

type runner struct {
	agent agentMonitor
	*Engine
	aggregate
	ioCtx                      context.Context
	events                     chan message
	active                     int
	keys                       domain.Collector
	stopKeys                   context.CancelFunc
	stopAI                     map[string]context.CancelFunc
	quotaPolls                 map[string]*quotaPoll
	ai                         domain.AISettings
	byID                       map[string]domain.Collector
	resume                     map[string][]domain.Cursor
	restarts                   map[string]int
	retryAt                    map[string]time.Time
	dayStartMS                 int64
	nextRollup                 time.Time
	nextAIRollup               time.Time
	nextQuotaRollup            time.Time
	rollingQuotas              bool
	retryBackup                time.Time
	dirty                      bool
	activityDirty              bool
	quotasDirty                bool
	tokensDirty                bool
	view                       viewState
	retry                      time.Time
	failures                   int
	discardKeys                bool
	appsCleared, systemCleared int64
}

func (r *runner) initialize(ctx context.Context) error {
	r.mu.Lock()
	r.Agents.SeenStorage = slices.Clone(r.InitialSeenStorage)
	r.KeyboardEnabled = r.keyboard
	r.IdleMinutes = r.idleMinutes
	r.RetentionDays = r.retentionDays
	r.view = r.requested
	r.mu.Unlock()

	now := time.Now()
	r.dayStartMS = domain.DayStart(now, 0).UnixMilli()
	r.cutoff = domain.RetentionCutoff(now, r.RetentionDays)
	r.scheduledBackup(ctx, now)
	if r.cutoff > 0 {
		if err := r.store.Prune(ctx, r.cutoff); err != nil {
			return fmt.Errorf("prune: %w", err)
		}
	}
	if err := r.loadAgentReadings(ctx); err != nil {
		return err
	}
	if err := r.initAccounts(ctx); err != nil {
		return err
	}
	r.Selected = domain.Today
	if err := r.read(ctx); err != nil {
		return err
	}
	r.refreshQuickUsage(ctx)
	r.publish()
	r.stopAI = make(map[string]context.CancelFunc)
	r.quotaPolls = make(map[string]*quotaPoll)
	r.byID = make(map[string]domain.Collector, len(r.sources))
	r.resume = make(map[string][]domain.Cursor, len(r.sources))
	r.restarts = make(map[string]int)
	r.retryAt = make(map[string]time.Time)
	for _, c := range r.sources {
		id := c.ID()
		if _, ok := r.byID[id]; ok {
			return fmt.Errorf("duplicate collector ID %q", id)
		}
		r.byID[id] = c
		// startAI loads cursors on demand once this agent is selected.
		if strings.HasPrefix(id, "ai:") {
			continue
		}
		cursors, err := r.store.LoadCursors(ctx, id)
		if err != nil {
			return err
		}
		r.resume[id] = cursors
		if id == "key_stats" {
			r.keys = c
		}
	}
	return ctx.Err()
}

func (r *runner) launch(ctx context.Context, c domain.Collector) {
	id := c.ID()
	r.active++
	resume := r.resume[id]
	send := func(m message) error {
		select {
		case r.events <- m:
			return nil
		case <-r.ioCtx.Done():
			return r.ioCtx.Err()
		}
	}
	go func() {
		err := c.Run(ctx, resume, func(ev domain.Event) error { return send(message{source: id, event: ev}) })
		// Completion follows all of this producer's events, including its final delta.
		_ = send(message{source: id, exited: true, canceled: ctx.Err() != nil, err: err})
	}()
}

func (r *runner) aiEnabled(id string) bool {
	return !r.ai.Disabled && r.recording.MonitorOff&domain.AIMonitor == 0 && r.ai.Selected(strings.TrimPrefix(id, "ai:"))
}

func (r *runner) startAI(ctx context.Context, c domain.Collector) {
	id := c.ID()
	if _, ok := r.resume[id]; !ok {
		cursors, err := r.store.LoadCursors(ctx, id)
		if err != nil {
			r.report(domain.Status{Source: id, Capability: "collector", State: domain.Error, Detail: "cursor_read"})
			r.retryAt[id] = time.Now().Add(restartBackoffs[0])
			return
		}
		// A rapid off/on can precede the next batch commit. Resume from the
		// latest cursor for each stream, including its original hashing salt.
		latest := make(map[string]domain.Cursor)
		for _, cur := range r.batch.AI.Cursors {
			if cur.Source == id {
				latest[cur.StreamHash] = cur
			}
		}
		for i, cur := range cursors {
			if pending, ok := latest[cur.StreamHash]; ok {
				cursors[i] = pending
				delete(latest, cur.StreamHash)
			}
		}
		for _, cur := range latest {
			cursors = append(cursors, cur)
		}
		r.resume[id] = cursors
	}
	child, cancel := context.WithCancel(ctx)
	r.stopAI[id] = cancel
	if src, ok := c.(domain.UsageCollector); ok {
		src.SetUsageRefresh(r.ai.UsageRefresh())
	}
	if src, ok := c.(domain.QuotaCollector); ok {
		p := &quotaPoll{request: make(chan struct{}, 1)}
		r.quotaPolls[id] = p
		c = src.WithQuotaRequests(p.request)
	}
	r.launch(child, c)
	// The scanner owns its checkpoints now. A restart reads committed
	// positions again and overlays the pending batch above.
	delete(r.resume, id)
}

func (r *runner) prune(ctx context.Context, cutoff int64) bool {
	if err := r.store.Prune(ctx, cutoff); err != nil {
		r.report(domain.Status{Source: "storage", Capability: "prune", State: domain.Error, Detail: "prune_failed"})
		return false
	}
	r.Status = slices.DeleteFunc(r.Status, func(s domain.Status) bool { return s.Source == "storage" && s.Capability == "prune" })
	r.ActivityDays = nil
	r.activityDirty = true
	r.reloadReports(ctx, false)
	r.History = nil
	return true
}

func (r *runner) controls(ctx context.Context) {
	r.mu.Lock()
	selected, cFrom, cTo, keys := r.selected, r.customFromMS, r.customToMS, r.keyboard
	idleMin, retDays := r.idleMinutes, r.retentionDays
	view := r.requested
	previousRefresh := r.ai.UsageRefresh()
	r.ai = r.aiSettings
	history := r.historySettings
	history.ActivityOff = history.ActivityOff || history.MonitorOff&domain.ActivityMonitor != 0
	history.AppsOmit |= history.MonitorOff & domain.AppMetrics
	history.SystemOmit |= history.MonitorOff & domain.SystemMetrics
	r.mu.Unlock()
	// Switching the Quick View period must not reload the dashboard.
	if r.view.query.TokenRange != view.query.TokenRange {
		r.view.query.TokenRange = view.query.TokenRange
		r.refreshQuickUsage(ctx)
	}
	if r.view != view {
		r.view = view
		if view.trayOnly {
			r.ActivityDays = nil
			r.activityDirty = true
		} else {
			r.refreshActivity(ctx)
		}
		r.refresh(ctx)
		if view.trayOnly {
			if s, ok := r.store.(interface{ ShrinkMemory(context.Context) }); ok {
				s.ShrinkMemory(ctx)
			}
		}
	}
	if history.ActivityOff && !r.recording.ActivityOff {
		r.extend(time.Now())
		r.session = domain.Session{}
	}
	if history.MonitorOff&domain.ActivityMonitor != 0 {
		r.Current = nil
		r.LiveApps = nil
	}
	if history.MonitorOff&domain.SystemMetrics == domain.SystemMetrics {
		r.Recent = nil
		r.LiveApps = nil
	}
	if history.AutoRollup != r.recording.AutoRollup {
		r.nextRollup = time.Time{}
		r.RollingUp = false
		r.clearRollupError()
	}
	if history.SystemOff != r.recording.SystemOff || history.SystemOmit != r.recording.SystemOmit {
		r.load = loadTracker{}
	}
	r.recording = history
	r.accountControls(ctx)
	r.IdleMinutes = idleMin
	if retDays != r.RetentionDays {
		cutoff := domain.RetentionCutoff(time.Now(), retDays)
		// Publish only applied settings: the host persists the retention
		// period from the snapshot, including after a failed change.
		if cutoff > r.cutoff && !r.shortenRetention(ctx, cutoff) {
			r.mu.Lock()
			if r.retentionDays == retDays {
				r.retentionDays = r.RetentionDays
			}
			r.mu.Unlock()
		} else {
			if cutoff > r.cutoff {
				r.refresh(ctx)
				r.refreshActivity(ctx)
			}
			r.RetentionDays = retDays
			r.cutoff = cutoff
		}
	}
	r.trimAgentReadings()
	r.configureAgents(ctx)
	for id, c := range r.byID {
		if !strings.HasPrefix(id, "ai:") {
			continue
		}
		if !r.aiEnabled(id) {
			if stop := r.stopAI[id]; stop != nil {
				stop()
			}
			delete(r.retryAt, id)
			delete(r.quotaPolls, id)
			delete(r.restarts, id)
			r.Status = slices.DeleteFunc(r.Status, func(s domain.Status) bool { return s.Source == id })
		} else if _, waiting := r.retryAt[id]; !waiting && r.stopAI[id] == nil {
			r.startAI(ctx, c)
		} else if previousRefresh != r.ai.UsageRefresh() {
			if src, ok := c.(domain.UsageCollector); ok {
				src.SetUsageRefresh(r.ai.UsageRefresh())
			}
		}
	}
	if keys != r.KeyboardEnabled {
		r.KeyboardEnabled = keys
		r.clearKeyboardStatus()
		if !keys {
			delete(r.retryAt, "key_stats")
			delete(r.restarts, "key_stats")
			if r.stopKeys != nil {
				r.stopKeys()
			}
		}
	}
	if _, waiting := r.retryAt["key_stats"]; keys && r.stopKeys == nil && !waiting {
		if r.keys == nil {
			r.report(domain.Status{Source: "key_stats", Capability: "keyboard", State: domain.Unsupported})
		} else {
			child, cancel := context.WithCancel(ctx)
			r.stopKeys = cancel
			r.launch(child, r.keys)
		}
	}
	if selected != r.Selected || cFrom != r.CustomFromMS || cTo != r.CustomToMS {
		r.Selected = selected
		r.CustomFromMS = cFrom
		r.CustomToMS = cTo
		r.History = nil
		r.refresh(ctx)
	}
}

func (r *runner) clearMemory(scope string) {
	now := time.Now().UnixMilli()
	if (scope == "keys" || scope == "all") && r.stopKeys != nil {
		// The collector owns a partially accumulated minute. Discard its final
		// delta and all queued deltas through its ordered exit message.
		r.discardKeys = true
		r.stopKeys()
	}
	clearApps := func() {
		r.appsCleared = now
		r.batch.Sessions = nil
		r.session = domain.Session{}
		r.Current = nil
	}
	clearSys := func() {
		r.systemCleared = now
		r.load = loadTracker{}
		r.batch.Anomalies = nil
		r.batch.System = nil
		r.batch.AppResources = nil
		r.Recent = nil
		r.LiveApps = nil
	}
	if scope == "ai" || scope == "all" {
		if r.agent.cancel != nil {
			r.agent.cancel()
		}
		r.agent = agentMonitor{tracking: make(map[alertKey]domain.AgentAlert)}
		r.Agents = domain.AgentResources{}
		r.batch.AgentReadings = nil
		r.batch.AgentAlerts = nil
		r.notify()
	}
	switch scope {
	case "apps":
		clearApps()
	case "keys":
		r.batch.Keys = nil
	case "system":
		clearSys()
	case "ai":
		r.batch.AI = domain.AIPage{}
	case "all":
		clearApps()
		r.batch.Keys = nil
		clearSys()
		r.batch.AI = domain.AIPage{}
		r.LastCommitMS = 0
	}
}

func (r *runner) accept(m message) {
	if m.exited {
		r.active--
		if stop := r.stopAI[m.source]; stop != nil {
			stop()
			delete(r.stopAI, m.source)
			delete(r.quotaPolls, m.source)
			delete(r.resume, m.source)
			if !r.aiEnabled(m.source) {
				return
			}
			if m.canceled {
				r.notify()
			}
		}
		if m.source == "key_stats" {
			r.discardKeys = false
			if r.stopKeys != nil {
				r.stopKeys()
				r.stopKeys = nil
			}
			if m.canceled && r.KeyboardEnabled {
				r.notify()
			}
		}
		if !m.canceled && (m.err != nil || m.source == "key_stats" || strings.HasPrefix(m.source, "ai:")) {
			r.report(domain.Status{Source: m.source, Capability: "collector", State: domain.Error, Detail: "collector_failed"})
			if m.source != "key_stats" || r.KeyboardEnabled {
				attempt := r.restarts[m.source]
				delay := restartBackoffs[min(attempt, len(restartBackoffs)-1)]
				r.restarts[m.source] = attempt + 1
				r.retryAt[m.source] = time.Now().Add(delay)
			}
		}
		return
	}
	ev := m.event
	if (ev.Keys != nil && r.discardKeys) ||
		(ev.Foreground != nil && r.appsCleared != 0 && ev.Foreground.ObservedAt.UnixMilli() <= r.appsCleared) ||
		(ev.System != nil && r.systemCleared != 0 && ev.System.AtMS <= r.systemCleared) ||
		(ev.AppResources != nil && r.systemCleared != 0 && ev.AppResources.AtMS-ev.AppResources.IntervalMS <= r.systemCleared) {
		return
	}
	if m.event.Status != nil && ((m.source == "key_stats" && !r.KeyboardEnabled) || (strings.HasPrefix(m.source, "ai:") && !r.aiEnabled(m.source))) {
		return
	}
	if m.event.Status == nil || m.event.Status.State == domain.Active {
		delete(r.restarts, m.source)
		r.clearCollectorError(m.source)
	}
	r.ingest(m.source, m.event)
	if ev.AppResources != nil {
		r.agentFrame(*ev.AppResources)
	}
}

func (r *runner) run(ctx context.Context) error {
	for _, c := range r.sources {
		if c.ID() != "key_stats" && !strings.HasPrefix(c.ID(), "ai:") {
			r.launch(ctx, c)
		}
	}
	r.controls(ctx)
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	lastLiveTick := time.Now().Unix()
	statusChanged := false
	next := time.Now().Add(flushInterval)
	r.activityDirty = true
	if !r.view.trayOnly {
		r.refreshActivity(ctx)
		if r.ActivityDays != nil {
			r.publish()
		}
	}
	// A producer can report cancellation before the select sees shutdown.
	// Drain its final events without restarting it on the queued control wakeup.
	for ctx.Err() == nil {
		periodic := false
		push := false
		// Backpressure keeps an outage from queuing unlimited pages in RAM.
		// The failed batch stays intact until its transaction commits.
		events := r.events
		if !r.retry.IsZero() {
			events = nil
		}
		select {
		case <-ctx.Done():
			continue
		case op := <-r.ops:
			op(r)
		case <-r.changed:
			r.controls(ctx)
			push = true
		case <-r.rescan:
			r.agent.nextScan = time.Time{}
			r.scanAgentSpace(ctx, time.Now())
			push = true
		case spaces := <-r.agent.results:
			r.receiveAgentSpace(spaces)
			push = true
		case m := <-events:
			previousAlerts := r.Agents.Alerts
			r.accept(m)
			statusChanged = statusChanged || m.event.Status != nil || m.exited
			if !slices.EqualFunc(previousAlerts, r.Agents.Alerts, domain.AgentAlert.SameEvent) {
				push = true
			}
			if m.event.QuotaRefreshed {
				if poll := r.quotaPolls[m.source]; poll != nil {
					poll.busy = false
					// The collector sends the sample before its completion status.
					// Publish its history immediately, without waiting for a flush tick.
					periodic = len(r.batch.AI.Quotas) > 0
					push = true
				}
			}
			if r.view.trayOnly && !r.view.panel && !m.exited && (m.event.System != nil || m.event.Status != nil || m.event.AppResources != nil) {
				push = true
			}
		case now := <-tick.C:
			r.syncAccounts(now)
			if r.expireAgentFrame(now) {
				push = true
			}
			r.scanAgentSpace(ctx, now)
			// Keep housekeeping on the one-second ticker. Publishing a
			// duplicate live frame keeps the renderer and its surfaces busy.
			if !r.view.trayOnly || r.view.panel {
				elapsed := now.Unix() - lastLiveTick
				if elapsed < 0 || elapsed >= int64(r.recording.Refresh.Seconds()) {
					lastLiveTick = now.Unix()
					push = true
				}
				push = push || statusChanged
			}
			statusChanged = false
			if r.retry.IsZero() && r.LastCommitMS == 0 && now.After(r.last) {
				// Include the first still-open session before the next app poll.
				r.extend(now)
			}
			for id, at := range r.retryAt {
				if now.Before(at) {
					continue
				}
				delete(r.retryAt, id)
				if id == "key_stats" {
					if r.KeyboardEnabled && r.stopKeys == nil && r.keys != nil {
						child, cancel := context.WithCancel(ctx)
						r.stopKeys = cancel
						r.launch(child, r.keys)
					}
					continue
				}
				if c := r.byID[id]; c != nil {
					if strings.HasPrefix(id, "ai:") {
						if r.aiEnabled(id) {
							r.startAI(ctx, c)
						}
						continue
					}
					if cursors, err := r.store.LoadCursors(ctx, id); err == nil {
						r.resume[id] = cursors
					}
					r.launch(ctx, c)
				}
			}
			todayMS := domain.DayStart(now, 0).UnixMilli()
			if todayMS != r.dayStartMS || (!r.retryBackup.IsZero() && !now.Before(r.retryBackup)) {
				r.scheduledBackup(ctx, now)
			}
			if todayMS != r.dayStartMS {
				r.dayStartMS = todayMS
				r.tokensDirty = true
				r.nextRollup = time.Time{}
				r.activityDirty = true
				if r.RetentionDays > 0 {
					cutoff := domain.RetentionCutoff(now, r.RetentionDays)
					if cutoff != r.cutoff && r.prune(ctx, cutoff) {
						r.cutoff = cutoff
					}
				}
				r.dirty = true
				periodic = true
			}
			if r.retry.IsZero() && !now.Before(r.nextAIRollup) {
				r.rollupAI(ctx, now)
			}
			if r.retry.IsZero() && !now.Before(r.nextQuotaRollup) {
				r.rollupQuotas(ctx, now)
			}
			if r.recording.AutoRollup && r.retry.IsZero() && !now.Before(r.nextRollup) {
				r.rollup(ctx, now)
			}
			// Publish newly scanned usage promptly on a custom cadence. Keep the
			// regular write schedule when only unrelated telemetry is pending.
			if r.ai.UsageRefresh() > 0 && r.batch.AI.HasUsage() && now.UnixMilli()-r.LastCommitMS >= (5*time.Second).Milliseconds() {
				periodic = true
			}
			if !now.Before(next) || (r.LastCommitMS == 0 && r.pending()) {
				periodic = true
			}
		}
		if !r.retry.IsZero() {
			periodic = !time.Now().Before(r.retry)
		}
		// Quota-only imports and completed archives can produce thousands
		// of samples or checkpoints without a single new usage event.
		page := &r.batch.AI
		if periodic || r.retry.IsZero() && max(len(page.Usage), len(page.Quotas), len(page.Cursors)) >= 256 {
			first := r.LastCommitMS == 0
			if err := r.commit(); err != nil {
				r.report(domain.Status{Source: "storage", Capability: "write", State: domain.Error, Detail: "commit_failed"})
				r.retry = time.Now().Add(restartBackoffs[min(r.failures, len(restartBackoffs)-1)])
				r.failures++
				r.publish()
				continue
			}
			if r.failures > 0 {
				r.resetRetry()
			}
			if periodic || first {
				next = time.Now().Add(flushInterval)
				if !r.view.trayOnly {
					r.refreshActivity(ctx)
				}
				q := r.view.query
				if q.TokenRange != 0 && (r.tokensDirty || q.TokenRange == domain.Last24Hours) {
					r.refreshQuickUsage(ctx)
					push = true
				}
				if !r.view.trayOnly || q.Activity || (q.Quotas && r.quotasDirty) {
					if r.dirty || r.Selected == domain.Last24Hours {
						r.refresh(ctx)
					}
					push = true
				} else if first {
					push = true
				}
			}
		}
		if push {
			r.publish()
		}
	}
	return r.drain()
}

// Collectors poll every 5–15 seconds and discover new files once a minute.
// Allow the final page to arrive before sealing a half hour.
const aiImportDelay = time.Minute

func (r *runner) pendingAIImport(now time.Time) bool {
	cutoff := now.Truncate(domain.AIUsageInterval).UnixMilli()
	return len(r.batch.AI.ReplacedCodexIDs) > 0 ||
		slices.ContainsFunc(r.batch.AI.Usage, func(u domain.Usage) bool { return u.AtMS < cutoff })
}

func (r *runner) rollupAI(ctx context.Context, now time.Time) {
	if r.pendingAIImport(now) {
		r.nextAIRollup = now.Add(aiImportDelay)
		return
	}
	until := now.Add(-aiImportDelay).Truncate(domain.AIUsageInterval)
	if err := r.store.RollupAI(ctx, until); err != nil {
		r.report(domain.Status{Source: "storage", Capability: "ai_rollup", State: domain.Error, Detail: "ai_rollup_failed"})
		r.nextAIRollup = now.Add(5 * time.Minute)
		return
	}
	r.Status = slices.DeleteFunc(r.Status, func(s domain.Status) bool { return s.Source == "storage" && s.Capability == "ai_rollup" })
	r.nextAIRollup = until.Add(domain.AIUsageInterval + aiImportDelay)
	r.dirty = true
}

func (r *runner) rollupQuotas(ctx context.Context, now time.Time) {
	more, err := r.store.CompactQuotas(ctx, now)
	r.rollingQuotas = more && err == nil
	if err != nil {
		r.report(domain.Status{Source: "storage", Capability: "quota_rollup", State: domain.Error, Detail: "ai_rollup_failed"})
		r.nextQuotaRollup = now.Add(5 * time.Minute)
		return
	}
	r.Status = slices.DeleteFunc(r.Status, func(s domain.Status) bool { return s.Source == "storage" && s.Capability == "quota_rollup" })
	if !more {
		r.nextQuotaRollup = now.Add(domain.AIUsageInterval)
		r.dirty = true
	}
}

func (r *runner) clearRollupError() {
	r.Status = slices.DeleteFunc(r.Status, func(s domain.Status) bool { return s.Source == "storage" && s.Capability == "rollup" })
}

func (r *runner) rollup(ctx context.Context, now time.Time) {
	more, err := r.store.RollupSystem(ctx, now)
	r.RollingUp = more
	if err != nil {
		r.report(domain.Status{Source: "storage", Capability: "rollup", State: domain.Error, Detail: "rollup_failed"})
		r.nextRollup = now.Add(5 * time.Minute)
		return
	}
	r.clearRollupError()
	if more {
		r.dirty = true
	} else {
		r.nextRollup = domain.DayStart(now, 1)
	}
}

func (r *runner) resetRetry() {
	r.Status = slices.DeleteFunc(r.Status, func(s domain.Status) bool { return s.Source == "storage" && s.Capability == "write" })
	r.retry = time.Time{}
	r.failures = 0
}

func (r *runner) refreshActivity(ctx context.Context) {
	if r.view.trayOnly || !r.activityDirty {
		return
	}
	days, err := r.store.ReadActivity(ctx, time.Now())
	if err != nil {
		r.report(domain.Status{Source: "storage", Capability: "activity", State: domain.Error, Detail: "read_failed"})
		return
	}
	r.Status = slices.DeleteFunc(r.Status, func(s domain.Status) bool { return s.Source == "storage" && s.Capability == "activity" })
	r.ActivityDays = days
	r.activityDirty = false
}

func (r *runner) drain() error {
	stopped := time.Now()
	for r.active > 0 {
		select {
		case m := <-r.events:
			r.accept(m)
		case <-r.ioCtx.Done():
			return r.ioCtx.Err()
		}
	}
	r.extend(stopped)
	return r.commit()
}

func (r *runner) commit() error {
	if !r.pending() {
		return nil
	}
	if r.cutoff > 0 {
		// The retention period may have shortened while this batch was queued.
		r.batch.AgentAlerts = slices.DeleteFunc(r.batch.AgentAlerts, func(e domain.AgentAlert) bool { return e.EndMS < r.cutoff })
		r.batch.AgentReadings = slices.DeleteFunc(r.batch.AgentReadings, func(p domain.AgentReading) bool { return p.AtMS < r.cutoff })
		r.batch.Anomalies = slices.DeleteFunc(r.batch.Anomalies, func(e domain.LoadEvent) bool { return e.PeakMS < r.cutoff })
		r.batch.AI.Daily = slices.DeleteFunc(r.batch.AI.Daily, func(d domain.AIDaily) bool { return d.StartMS < r.cutoff })
		r.batch.AI.Usage = slices.DeleteFunc(r.batch.AI.Usage, func(u domain.Usage) bool { return u.AtMS < r.cutoff })
		r.batch.AI.Quotas = slices.DeleteFunc(r.batch.AI.Quotas, func(q domain.Quota) bool { return q.AtMS < r.cutoff })
	}
	if err := r.store.Write(r.ioCtx, r.batch); err != nil {
		return fmt.Errorf("commit telemetry: %w", err)
	}
	now := time.Now()
	if r.pendingAIImport(now) {
		r.nextAIRollup = now.Add(aiImportDelay)
	}
	b := &r.batch
	usageChanged := b.AI.HasUsage()
	r.tokensDirty = r.tokensDirty || usageChanged
	if len(b.Sessions)+len(b.Keys) > 0 || usageChanged {
		r.activityDirty = true
	}
	if len(b.AI.Quotas) > 0 {
		r.quotasDirty = true
		if slices.ContainsFunc(b.AI.Quotas, func(q domain.Quota) bool { return q.AtMS < now.Add(-48*time.Hour).UnixMilli() }) {
			r.nextQuotaRollup = now.Add(aiImportDelay)
		}
	}
	r.batch = domain.Batch{}
	r.LastCommitMS = now.UnixMilli()
	r.dirty = true
	return nil
}

func (r *runner) refreshQuickUsage(ctx context.Context) {
	r.QuickUsage = nil
	r.tokensDirty = false
	if span := r.view.query.TokenRange; span != 0 {
		usage, err := r.store.ReadAITokens(ctx, domain.ResolveWindow(time.Now(), span, 0, 0))
		if err != nil {
			r.tokensDirty = true
			r.report(domain.Status{Source: "storage", Capability: "quick_usage", State: domain.Error, Detail: "read_failed"})
			return
		}
		r.QuickUsage = &usage
	}
	r.Status = slices.DeleteFunc(r.Status, func(s domain.Status) bool {
		return s.Source == "storage" && s.Capability == "quick_usage"
	})
}

func (r *runner) read(ctx context.Context) error {
	w := domain.ResolveWindow(time.Now(), r.Selected, r.CustomFromMS, r.CustomToMS)
	var h domain.History
	var err error
	if r.view.trayOnly {
		h, err = r.store.ReadTray(ctx, w, r.view.query)
	} else {
		h, err = r.store.ReadDashboard(ctx, w)
	}
	if err != nil {
		return fmt.Errorf("read dashboard: %w", err)
	}
	r.History = &h
	r.HistoryRevision++
	r.dirty = false
	r.quotasDirty = false
	return nil
}

func (r *runner) refresh(ctx context.Context) {
	s := domain.Status{Source: "storage", Capability: "read", State: domain.Active}
	if r.History == nil && r.view.query.TokenRange != 0 {
		r.refreshQuickUsage(ctx)
	}
	if err := r.read(ctx); err != nil {
		r.dirty = true
		s.State = domain.Error
		s.Detail = "read_failed"
	}
	r.report(s)
}

func (r *runner) publish() {
	r.AsOfMS = time.Now().UnixMilli()
	r.trimRecent(r.AsOfMS)
	snap := r.Snapshot
	snap.RollingUp = r.RollingUp || r.rollingQuotas
	for _, id := range r.ai.EnabledAgents {
		if p := r.quotaPolls["ai:"+id]; p != nil {
			snap.QuotaSources = append(snap.QuotaSources, domain.QuotaSource{Agent: id, Refreshing: p.busy})
		}
	}
	// Keep a recovered event visible until the history transaction catches up.
	if !r.view.trayOnly {
		snap.Agents.Pending = slices.Clone(r.batch.AgentAlerts)
	}
	// The collapsed bar and incoming device shares only consume the last
	// point. Keep the full series on the runner for the next visible frame.
	if r.view.trayOnly && !r.view.panel && len(snap.Recent) > 1 {
		snap.Recent = snap.Recent[len(snap.Recent)-1:]
	}
	frame := cloneSnapshot(snap)
	select {
	case <-r.updates:
	default:
	}
	r.updates <- frame
}
