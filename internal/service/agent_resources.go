package service

import (
	"cmp"
	"context"
	"maps"
	"math"
	"slices"
	"time"

	"shihen/internal/domain"
)

type agentMonitor struct {
	enabled            []string
	processes          map[int32]*domain.ProcessResource
	previous, resolved map[int32]processOwner
	lastFrame          int64
	lastRefresh        domain.RefreshSeconds
	settings           domain.AISettings
	tracking           map[alertKey]domain.AgentAlert
	resume             map[alertKey]domain.AgentAlert
	nextScan           time.Time
	results            chan []domain.AgentSpace
	cancel             context.CancelFunc
	off                domain.ResourceMask
}

type alertKey struct{ agent, kind string }

func (e *Engine) MarkAgentAlertsSeen(ctx context.Context, visible []domain.AgentAlert) {
	_ = e.runOp(ctx, func(r *runner) {
		if r.markAgentAlertsSeen(visible) {
			r.publish()
		}
	})
}

func (r *runner) markAgentAlertsSeen(visible []domain.AgentAlert) bool {
	changed := false
	for _, v := range visible {
		key := alertKey{v.Agent, v.Kind}
		a, ok := r.agent.tracking[key]
		if !ok || a.Seen || !a.SameEvent(v) || !r.sustained(a) {
			continue
		}
		a.Seen = true
		r.agent.tracking[key] = a
		if key.storage() && !slices.Contains(r.Agents.SeenStorage, key.id()) {
			r.Agents.SeenStorage = append(r.Agents.SeenStorage, key.id())
		}
		changed = true
	}
	if changed {
		r.activeAgentAlerts()
	}
	return changed
}

func (k alertKey) storage() bool { return k.kind == domain.AgentDisk || k.kind == domain.AgentGrowth }
func (k alertKey) id() string    { return k.agent + ":" + k.kind }

func (e *Engine) RefreshAgentSpace() {
	select {
	case e.rescan <- struct{}{}:
	default:
	}
}

func (r *runner) loadAgentReadings(ctx context.Context) error {
	from := max(r.cutoff, domain.DayStart(time.Now(), 1-domain.StorageHistoryDays).UnixMilli())
	p, err := r.store.ReadAgentSpace(ctx, from)
	if err != nil {
		return err
	}
	alerts, err := r.store.LastStorageAlerts(ctx, from)
	if err != nil {
		return err
	}
	r.Agents.Readings = p
	r.agent.resume = make(map[alertKey]domain.AgentAlert, len(alerts))
	for _, e := range alerts {
		key := alertKey{e.Agent, e.Kind}
		if _, ok := r.agent.tracking[key]; !ok {
			e.Resumed = true
			e.Seen = slices.Contains(r.Agents.SeenStorage, key.id())
			r.agent.resume[key] = e
		}
	}
	return nil
}

func (r *runner) configureAgents(ctx context.Context) {
	m := &r.agent
	var enabled []string
	if !r.ai.Disabled && r.recording.MonitorOff&domain.AIMonitor == 0 {
		for _, id := range r.ai.EnabledAgents {
			if r.byID["ai:"+id] != nil && !slices.Contains(enabled, id) {
				enabled = append(enabled, id)
			}
		}
	}
	off := r.recording.MonitorOff
	diskOff := off&domain.Disk != 0
	selectionChanged := !slices.Equal(enabled, m.enabled)
	if selectionChanged || (off^m.off)&domain.Disk != 0 {
		if m.cancel != nil {
			m.cancel()
		}
		m.results, m.cancel = nil, nil
		m.enabled = enabled
		m.nextScan = time.Time{}
		r.Agents.Scanning = false
		r.Agents.Spaces = slices.DeleteFunc(slices.Clone(r.Agents.Spaces), func(v domain.AgentSpace) bool { return diskOff || !slices.Contains(enabled, v.Reading.Agent) })
		r.Status = slices.DeleteFunc(r.Status, func(s domain.Status) bool {
			return s.Capability == "agent_space" && (diskOff || !r.aiEnabled(s.Source))
		})
	}
	if selectionChanged {
		maps.DeleteFunc(m.previous, func(_ int32, p processOwner) bool { return !slices.Contains(enabled, p.agent) })
		r.Agents.Live = slices.DeleteFunc(slices.Clone(r.Agents.Live), func(a domain.AgentLive) bool { return !slices.Contains(enabled, a.Agent) })
		// The total now covers a different set of agents.
		r.Agents.Recent = nil
	}
	if m.tracking == nil {
		m.tracking = make(map[alertKey]domain.AgentAlert)
	}
	runtimeOff := off&domain.ActivityMonitor != 0 || off&(domain.CPU|domain.Memory) == domain.CPU|domain.Memory || len(enabled) == 0
	for k, e := range m.tracking {
		if !slices.Contains(enabled, k.agent) || k.storage() && diskOff || !k.storage() && runtimeOff {
			if k.storage() {
				if m.resume == nil {
					m.resume = make(map[alertKey]domain.AgentAlert)
				}
				e.Resumed = true
				m.resume[k] = e
			}
			delete(m.tracking, k)
			continue
		}
		if k.storage() {
			continue
		}
		old, next := m.settings.Limits(k.agent), r.ai.Limits(k.agent)
		if k.kind == domain.AgentCPU && (off&domain.CPU != 0 || next.CPU == 0 || next.CPU != old.CPU) ||
			k.kind == domain.AgentMemory && (off&domain.Memory != 0 || next.Memory == 0 || next.Memory != old.Memory) ||
			k.kind == domain.AgentOrphans && !next.Orphans {
			delete(m.tracking, k)
		} else if r.sustained(e) && !slices.ContainsFunc(r.Agents.Alerts, e.SameEvent) {
			// A shorter duration may promote a pending event between samples.
			r.saveAgentAlert(e)
		}
	}
	if runtimeOff {
		r.Agents.Live = nil
		r.Agents.Recent = nil
		m.previous = nil
		m.lastFrame = 0
	} else if (off^m.off)&(domain.CPU|domain.Memory) != 0 {
		r.Agents.Live = nil
		// Keep unaffected history, masking disabled metrics in a new snapshot.
		r.Agents.Recent = slices.Clone(r.Agents.Recent)
		for i := range r.Agents.Recent {
			if off&domain.CPU != 0 {
				r.Agents.Recent[i].CPUPct = nil
			}
			if off&domain.Memory != 0 {
				r.Agents.Recent[i].MemUsed = nil
			}
		}
	}
	m.settings, m.off = r.ai, off
	r.checkAgentSpace()
	r.activeAgentAlerts()
	r.scanAgentSpace(ctx, time.Now())
}

func (r *runner) scanAgentSpace(ctx context.Context, now time.Time) {
	m := &r.agent
	if r.MeasureAgents == nil || m.off&domain.Disk != 0 || len(m.enabled) == 0 || m.results != nil || now.Before(m.nextScan) {
		return
	}
	job, cancel := context.WithCancel(ctx)
	results := make(chan []domain.AgentSpace, 1)
	m.cancel, m.results = cancel, results
	r.Agents.Scanning = true
	go func(ids []string) {
		results <- r.MeasureAgents(job, ids)
	}(m.enabled)
}

func (r *runner) receiveAgentSpace(spaces []domain.AgentSpace) {
	r.agent.cancel()
	r.agent.results, r.agent.cancel = nil, nil
	// Compare wall times so a sleeping Mac catches up on wake.
	r.agent.nextScan = time.Now().Round(0).Add(domain.AgentScanInterval)
	r.Agents.Scanning = false
	r.Agents.Spaces = spaces
	for _, s := range spaces {
		p := s.Reading
		status := domain.Status{Source: "ai:" + p.Agent, Capability: "agent_space", State: domain.Active}
		if s.Partial {
			status.State, status.Detail = domain.Error, "agent_space"
		}
		r.report(status)
		if s.Missing || s.Partial || p.AtMS < r.cutoff {
			continue
		}
		r.batch.AgentReadings = append(r.batch.AgentReadings, p)
		r.Agents.Readings = append(r.Agents.Readings, p)
	}
	r.trimAgentReadings()
	r.checkAgentSpace()
	r.activeAgentAlerts()
}

func (r *runner) trimAgentReadings() {
	from := max(r.cutoff, domain.DayStart(time.Now(), 1-domain.StorageHistoryDays).UnixMilli())
	for len(r.Agents.Readings) > 0 && r.Agents.Readings[0].AtMS < from {
		r.Agents.Readings = r.Agents.Readings[1:]
	}
}

func (r *runner) checkAgentSpace() {
	for _, s := range r.Agents.Spaces {
		p := s.Reading
		limits := r.ai.Limits(p.Agent)
		growth, ok := p.Delta(r.Agents.Readings, p.AtMS-(24*time.Hour).Milliseconds())
		valid := !s.Missing && !s.Partial && p.AtMS > 0
		if s.Missing {
			r.resetStorageNotice(alertKey{p.Agent, domain.AgentDisk})
			r.resetStorageNotice(alertKey{p.Agent, domain.AgentGrowth})
			continue
		}
		r.trackAgent(p.Agent, domain.AgentDisk, p.AtMS, float64(p.Bytes), float64(limits.Disk)*(1<<30), valid, "", 0)
		r.trackAgent(p.Agent, domain.AgentGrowth, p.AtMS, float64(growth), float64(limits.Growth)*(1<<30), valid && ok, "", 0)
	}
}

func (r *runner) resetStorageNotice(key alertKey) {
	e, ok := r.agent.tracking[key]
	if !ok {
		e, ok = r.agent.resume[key]
	}
	if ok && e.EndMS >= r.cutoff {
		e.Resolved = true
		r.saveAgentAlert(e)
	}
	delete(r.agent.tracking, key)
	delete(r.agent.resume, key)
	if id := key.id(); slices.Contains(r.Agents.SeenStorage, id) {
		r.Agents.SeenStorage = slices.DeleteFunc(slices.Clone(r.Agents.SeenStorage), func(v string) bool { return v == id })
	}
}

func (r *runner) trackRuntime(at int64, a *domain.AgentLive) {
	cfg := r.ai.Limits(a.Agent)
	var cpu, mem, orphan domain.AgentProcess
	var stranded int
	for _, p := range a.Processes {
		if p.CPU > cpu.CPU {
			cpu = p
		}
		if p.Memory > mem.Memory {
			mem = p
		}
		if p.Orphan && (p.CPU >= 0.1 || p.Memory >= 64<<20) {
			stranded++
			if orphan.Name == "" || p.Memory > orphan.Memory || p.Memory == orphan.Memory && p.CPU > orphan.CPU {
				orphan = p
			}
		}
	}
	if a.Omitted&domain.CPU == 0 || len(a.Processes) == 0 {
		r.trackAgent(a.Agent, domain.AgentCPU, at, a.CPU, float64(cfg.CPU), a.Omitted&domain.CPU == 0, cpu.Name, cpu.CPU)
	} else {
		r.expireMetric(at, alertKey{a.Agent, domain.AgentCPU})
	}
	if a.Omitted&domain.Memory == 0 || len(a.Processes) == 0 {
		r.trackAgent(a.Agent, domain.AgentMemory, at, float64(a.Memory), float64(cfg.Memory)*(1<<30), a.Omitted&domain.Memory == 0, mem.Name, float64(mem.Memory))
	} else {
		r.expireMetric(at, alertKey{a.Agent, domain.AgentMemory})
	}
	r.trackAgent(a.Agent, domain.AgentOrphans, at, float64(stranded), 1, cfg.Orphans, orphan.Name, float64(orphan.Memory))
}

func (r *runner) frameGapMS() int64 {
	return max(r.recording.Refresh.MaxGap(), r.agent.lastRefresh.MaxGap()).Milliseconds()
}

func (r *runner) expireMetric(at int64, k alertKey) {
	if v, ok := r.agent.tracking[k]; ok && (at < v.EndMS || at-v.EndMS > r.frameGapMS()) {
		delete(r.agent.tracking, k)
	}
}

func (r *runner) trackAgent(id, kind string, at int64, value, limit float64, valid bool, process string, part float64) {
	key := alertKey{id, kind}
	m := r.agent.tracking
	valid = valid && !math.IsNaN(value) && !math.IsInf(value, 0)
	if key.storage() {
		// A partial scan, sleep or a missing baseline cannot establish recovery.
		if limit <= 0 || valid && value < limit {
			r.resetStorageNotice(key)
			return
		}
		if !valid || at < r.cutoff {
			return
		}
		if old, ok := r.agent.resume[key]; ok {
			if old.EndMS <= at && old.EndMS >= r.cutoff {
				m[key] = old
			}
			delete(r.agent.resume, key)
		}
	}
	e := m[key]
	if !valid || limit <= 0 || value < limit || at < r.cutoff {
		// A single marginal dip may be rounding noise. Never bridge it
		// while establishing the initial continuous high interval.
		if valid && limit > 0 && at >= r.cutoff && value >= limit*0.95 && e.EndMS == r.agent.lastFrame && r.sustained(e) {
			return
		}
		delete(m, key)
		return
	}
	if e.StartMS == 0 || e.EndMS < r.cutoff || at < e.EndMS || !key.storage() && at-e.EndMS > r.frameGapMS() {
		e = domain.AgentAlert{Agent: id, Kind: kind, StartMS: at, Seen: key.storage() && slices.Contains(r.Agents.SeenStorage, key.id())}
	}
	e.EndMS = at
	if value > e.Peak || value == e.Peak && part > e.ProcessValue {
		e.Peak, e.Process, e.ProcessValue = value, process, part
	}
	if e == m[key] {
		return
	}
	m[key] = e
	if r.sustained(e) {
		r.saveAgentAlert(e)
	}
}

func (r *runner) saveAgentAlert(e domain.AgentAlert) {
	for i, old := range r.batch.AgentAlerts {
		if old.SameEvent(e) {
			r.batch.AgentAlerts[i] = e
			return
		}
	}
	r.batch.AgentAlerts = append(r.batch.AgentAlerts, e)
}

func (r *runner) sustained(e domain.AgentAlert) bool {
	return e.Kind == domain.AgentDisk || e.Kind == domain.AgentGrowth || (e.EndMS-e.StartMS)/1000 >= int64(r.ai.Limits(e.Agent).Seconds)
}

func (r *runner) activeAgentAlerts() {
	var active []domain.AgentAlert
	for _, e := range r.agent.tracking {
		if r.sustained(e) {
			active = append(active, e)
		}
	}
	slices.SortFunc(active, func(a, b domain.AgentAlert) int {
		return cmp.Or(cmp.Compare(b.StartMS, a.StartMS), cmp.Compare(a.Agent, b.Agent), cmp.Compare(a.Kind, b.Kind))
	})
	r.Agents.Alerts = active
}

func (r *runner) expireAgentFrame(now time.Time) bool {
	age := now.UnixMilli() - r.agent.lastFrame
	if r.agent.lastFrame == 0 || age >= 0 && age <= r.frameGapMS() {
		return false
	}
	r.agent.lastFrame = 0
	r.Agents.Live = nil
	r.Agents.Recent = nil
	for k := range r.agent.tracking {
		if k.kind != domain.AgentDisk && k.kind != domain.AgentGrowth {
			delete(r.agent.tracking, k)
		}
	}
	r.activeAgentAlerts()
	return true
}
