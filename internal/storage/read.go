package storage

import (
	"cmp"
	"context"
	"fmt"
	"math"
	"slices"
	"sort"
	"strings"
	"time"

	"shihen/internal/domain"
)

func (s *store) Read(ctx context.Context, w domain.Window) (domain.History, error) {
	return s.read(ctx, w, false)
}

// Exports need all hours. Long dashboard ranges only draw days.
func (s *store) ReadDashboard(ctx context.Context, w domain.Window) (domain.History, error) {
	return s.read(ctx, w, true)
}

func (s *store) read(ctx context.Context, w domain.Window, dashboard bool) (domain.History, error) {
	if w.Location == nil || w.ToMS < w.FromMS {
		return domain.History{}, fmt.Errorf("invalid history window")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if w.Range == domain.AllTime {
		rows, err := s.db.Query(ctx, "SELECT "+oldestTimeSQL)
		if err != nil {
			return domain.History{}, err
		}
		first, ok := rows.Values[0][0].(int64)
		if !ok || first >= w.ToMS || first <= 0 {
			first = w.ToMS - 1
		}
		w.FromMS = domain.DayStart(time.UnixMilli(first).In(w.Location), 0).UnixMilli()
	}
	h := domain.History{Window: w}
	daily := dashboard && w.Daily()
	h.Hours, h.Days = splitBuckets(w, daily)
	slots := h.Hours
	if daily {
		slots = h.Days
	}
	// Reuse the finished buckets of the last range until a late write
	// invalidates them. Sessions crossing a boundary are resolved afresh.
	cached := 0
	for cached < min(len(s.intervals), len(slots)-1) {
		old, next := s.intervals[cached], slots[cached]
		if old.StartMS != next.StartMS || old.EndMS != next.EndMS {
			break
		}
		cached++
	}
	copy(slots, s.intervals[:cached])
	if err := s.readSlots(ctx, slots[cached:], w.FromMS); err != nil {
		return domain.History{}, err
	}
	if err := s.readAIIntervals(ctx, &h, slots, cached); err != nil {
		return domain.History{}, err
	}
	if len(slots) > 1 && len(slots) <= 366 {
		clear(s.intervals[cached:])
		s.intervals = append(s.intervals[:cached], slots[cached:len(slots)-1]...)
	} else {
		s.intervals = nil
	}
	if err := s.readSessions(ctx, &h); err != nil {
		return domain.History{}, err
	}
	daySys := make([]*domain.SystemSummary, len(h.Days))
	var system *domain.SystemSummary
	for _, hour := range h.Hours {
		idx := bucketIndex(h.Days, hour.StartMS)
		day := &h.Days[idx]
		mergeKeys(&day.Keys, hour.Keys)
		h.HourlyKeyPeak = max(h.HourlyKeyPeak, hour.Keys.Total)
		mergeAI(day, hour)
		if hour.System != nil {
			if daySys[idx] == nil {
				daySys[idx] = &domain.SystemSummary{AtMS: hour.System.AtMS}
			}
			daySys[idx].Add(*hour.System)
		}
	}
	for i := range h.Days {
		mergeKeys(&h.Keys, h.Days[i].Keys)
		if daySys[i] != nil {
			h.Days[i].System = daySys[i].Point()
		}
		if p := h.Days[i].System; p != nil {
			if system == nil {
				system = &domain.SystemSummary{AtMS: p.AtMS}
			}
			system.Add(*p)
		}
	}
	if system != nil {
		h.System = system.Point()
	}
	if daily && h.Keys.Total > 0 {
		if err := s.readKeyPeak(ctx, &h); err != nil {
			return domain.History{}, err
		}
	}
	if err := s.readKeyDetails(ctx, &h); err != nil {
		return domain.History{}, err
	}
	if err := s.readAI(ctx, &h); err != nil {
		return domain.History{}, err
	}
	if err := s.readQuotas(ctx, &h); err != nil {
		return domain.History{}, err
	}
	alerts, err := s.agentAlerts(ctx, "WHERE end_ms>=? AND start_ms<? ORDER BY end_ms DESC, agent, kind", h.Window.FromMS, h.Window.ToMS)
	if err != nil {
		return domain.History{}, err
	}
	h.AgentAlerts = alerts
	if err := s.readLoadEvents(ctx, &h); err != nil {
		return domain.History{}, err
	}
	if err := s.readSysApps(ctx, &h); err != nil {
		return domain.History{}, err
	}
	return h, nil
}

func buckets(w domain.Window) (hours, days []domain.Bucket) { return splitBuckets(w, false) }

// Advance by elapsed time to the next local clock hour or zone transition.
// Reconstructing a repeated wall-clock time with time.Date loses one occurrence.
func splitBuckets(w domain.Window, daily bool) (hours, days []domain.Bucket) {
	if daily {
		for start := w.FromMS; start < w.ToMS; {
			end := min(domain.DayStart(time.UnixMilli(start).In(w.Location), 1).UnixMilli(), w.ToMS)
			days = append(days, domain.Bucket{StartMS: start, EndMS: end})
			start = end
		}
		return
	}
	var lastDate string
	for start := w.FromMS; start < w.ToMS; {
		t := time.UnixMilli(start).In(w.Location)
		next := t.Truncate(time.Minute).Add(time.Duration(60-t.Minute()) * time.Minute)
		if _, change := t.ZoneBounds(); !change.IsZero() && change.After(t) && change.Before(next) {
			next = change
		}
		end := min(next.UnixMilli(), w.ToMS)
		b := domain.Bucket{StartMS: start, EndMS: end}
		hours = append(hours, b)
		date := t.Format(time.DateOnly)
		if date != lastDate {
			days = append(days, b)
			lastDate = date
		} else {
			days[len(days)-1].EndMS = end
		}
		start = end
	}
	return
}

func bucketIndex(bs []domain.Bucket, at int64) int {
	return sort.Search(len(bs), func(i int) bool { return bs[i].EndMS > at })
}

func (s *store) readSessions(ctx context.Context, h *domain.History) error {
	w := h.Window
	apps := make(map[string]*domain.AppTotal)
	// Page on the indexed end time, using rowid to disambiguate ties.
	end, id := w.FromMS, int64(0)
	for {
		rows, err := s.db.Query(ctx, `SELECT end_ms,rowid,start_ms,kind,app_id,app_name,switched FROM app_usage
   WHERE end_ms>? AND start_ms<? AND (end_ms,rowid)>(?,?) ORDER BY end_ms,rowid LIMIT 1024`, w.FromMS, w.ToMS, end, id)
		if err != nil {
			return err
		}
		for _, r := range rows.Values {
			end, id = r[0].(int64), r[1].(int64)
			x := domain.Session{StartMS: r[2].(int64), EndMS: end, Kind: r[3].(string), Switched: r[6].(int64) != 0}
			addSession(&h.Activity, x, w.FromMS, w.ToMS)
			if x.Kind != "idle" {
				key := r[4].(string)
				if apps[key] == nil {
					apps[key] = &domain.AppTotal{AppID: key}
				}
				apps[key].Name = r[5].(string)
				addSession(&apps[key].Activity, x, w.FromMS, w.ToMS)
			}
			for _, bs := range [][]domain.Bucket{h.Hours, h.Days} {
				for i := bucketIndex(bs, x.StartMS); i < len(bs) && bs[i].StartMS < end; i++ {
					addSession(&bs[i].Activity, x, bs[i].StartMS, bs[i].EndMS)
				}
			}
		}
		if len(rows.Values) < 1024 {
			break
		}
	}
	// A window class can predate PID capture. Link older sessions too, but
	// never pick an arbitrary executable when a class is shared.
	links, err := s.db.Query(ctx, `SELECT app_id,min(resource_id),max(resource_id) FROM app_usage
      WHERE resource_id IS NOT NULL AND app_id IS NOT NULL GROUP BY app_id`)
	if err != nil {
		return err
	}
	for _, r := range links.Values {
		if app := apps[r[0].(string)]; app != nil {
			app.ResourceAmbiguous = r[1] != r[2]
			if !app.ResourceAmbiguous {
				app.ResourceID = r[1].(string)
			}
		}
	}
	for _, a := range apps {
		h.Apps = append(h.Apps, *a)
	}
	slices.SortFunc(h.Apps, func(a, b domain.AppTotal) int {
		return cmp.Or(cmp.Compare(b.ActiveMS+b.UnfilteredMS, a.ActiveMS+a.UnfilteredMS), cmp.Compare(a.AppID, b.AppID))
	})
	return nil
}

func addSession(a *domain.Activity, x domain.Session, from, to int64) {
	duration := min(x.EndMS, to) - max(x.StartMS, from)
	if duration <= 0 {
		return
	}
	if x.Kind == "idle" {
		a.IdleMS += duration
		return
	}
	focus := x.Kind == "active" && x.EndMS-x.StartMS >= (25*time.Minute).Milliseconds()
	if x.Kind == "active" {
		a.ActiveMS += duration
	} else {
		a.UnfilteredMS += duration
	}
	if focus {
		a.FocusMS += duration
	}
	if x.StartMS >= from {
		a.Sessions++
		if x.Switched {
			a.Switches++
		}
		if focus {
			a.FocusCount++
		}
	}
}

// Pass local hour boundaries into SQLite so it returns at most one summary
// per hour instead of buffering every minute of a 30-day window in Go.
func (s *store) readSlots(ctx context.Context, periods []domain.Bucket, fromMS int64) error {
	for slots := range slices.Chunk(periods, 256) {
		sql := `WITH slots(i,lo,hi) AS (VALUES ` + strings.TrimSuffix(strings.Repeat("(?,?,?),", len(slots)), ",") + ") "
		args := make([]any, 0, len(slots)*3)
		for i, h := range slots {
			args = append(args, i, h.StartMS, h.EndMS)
		}
		rows, err := s.db.Query(ctx, sql+`SELECT i,sum(observed_ms),sum(alpha),sum(digit),sum(enter_key),sum(backspace),
   sum(modifier),sum(shortcut),sum(arrow),sum(space),sum(other),
   sum(alpha+digit+enter_key+backspace+modifier+shortcut+arrow+space+other>0)
   FROM slots JOIN key_stats ON minute_ms>=lo AND minute_ms<hi GROUP BY i`, args...)
		if err != nil {
			return err
		}
		for _, r := range rows.Values {
			k := &slots[r[0].(int64)].Keys
			k.ObservedMS = r[1].(int64)
			k.Counts = domain.KeyCounts{Alpha: r[2].(int64), Digit: r[3].(int64), Enter: r[4].(int64), Backspace: r[5].(int64),
				Modifier: r[6].(int64), Shortcut: r[7].(int64), Arrow: r[8].(int64), Space: r[9].(int64), Other: r[10].(int64)}
			k.ActiveMinutes = r[11].(int64)
			cadence(k)
		}
		rows, err = s.db.Query(ctx, sql+`SELECT i,chord,sum(hits) FROM slots JOIN key_shortcut
   ON minute_ms>=lo AND minute_ms<hi GROUP BY i,chord`, args...)
		if err != nil {
			return err
		}
		for _, r := range rows.Values {
			slots[r[0].(int64)].Keys.Chords[r[1].(int64)-1] = r[2].(int64)
		}
		rows, err = s.db.Query(ctx, sql+readSystemSQL, append(args, fromMS)...)
		if err != nil {
			return err
		}
		for _, r := range rows.Values {
			slots[r[0].(int64)].System = systemHour(r)
		}
	}
	return nil
}

// Daily closing values hide consumption in windows that reset during the day.
// Query only the selected track, at half-hour resolution up to a bounded plot size.
func (s *store) ReadQuotaTrend(ctx context.Context, w domain.Window, series domain.Quota) ([]domain.Bucket, error) {
	if w.Location == nil || w.ToMS <= w.FromMS {
		return nil, fmt.Errorf("invalid quota window")
	}
	const limit = 768
	half := domain.AIUsageInterval.Milliseconds()
	span := w.ToMS - w.FromMS
	step := (1 + (span-1)/(limit*half)) * half
	slots := make([]domain.Bucket, 0, 1+span/step)
	for start := w.FromMS; start < w.ToMS; {
		end := min(w.ToMS, quotaSlot(time.UnixMilli(start).In(w.Location)).UnixMilli()+step)
		slots = append(slots, domain.Bucket{StartMS: start, EndMS: end})
		start = end
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for chunk := range slices.Chunk(slots, 256) {
		sql, args := aiSlotBounds(chunk)
		if err := s.readQuotaSlots(ctx, chunk, sql, args, &series); err != nil {
			return nil, err
		}
	}
	return slots, nil
}

func aiSlotBounds(slots []domain.Bucket) (string, []any) {
	sql := `WITH slots(i,lo,hi) AS (VALUES ` + strings.TrimSuffix(strings.Repeat("(?,?,?),", len(slots)), ",") + ") "
	args := make([]any, 0, len(slots)*3)
	for i, b := range slots {
		args = append(args, i, b.StartMS, b.EndMS)
	}
	return sql, args
}

func (s *store) readQuotaSlots(ctx context.Context, slots []domain.Bucket, sql string, args []any, series *domain.Quota) error {
	// Keep series outside the lookup loop. A free join order can scan every sample per slot.
	sql += `SELECT i,s.source,s.provider,s.account,s.scope,p.at_ms,
 v.remaining,v.capacity,v.used_pct,v.reset_ms,v.unit,v.credits_left,v.credit_limit
 FROM slots CROSS JOIN ai_quota_series s CROSS JOIN ai_quota p ON p.series=s.id AND p.at_ms=(
 SELECT max(at_ms) FROM ai_quota WHERE series=s.id AND at_ms>=lo AND at_ms<hi)
 JOIN ai_quota_state v ON v.id=p.state `
	if series != nil {
		sql += " WHERE s.source=? AND s.provider=? AND s.account=? AND s.scope=? "
		args = append(args, series.Source, series.Provider, series.Account, series.Scope)
	}
	rows, err := s.db.Query(ctx, sql+" ORDER BY i,s.id", args...)
	if err != nil {
		return err
	}
	for _, r := range rows.Values {
		b := &slots[r[0].(int64)]
		b.QuotaPoints = append(b.QuotaPoints, domain.Quota{Source: r[1].(string), Provider: r[2].(string), Account: r[3].(string), Scope: r[4].(string), AtMS: r[5].(int64), Remaining: optionalFloat(r[6]), Capacity: optionalFloat(r[7]), UsedPct: optionalFloat(r[8]), ResetMS: optional[int64](r[9]), Unit: optional[string](r[10]), CreditsLeft: optionalFloat(r[11]), CreditLimit: optionalFloat(r[12])})
	}
	return nil
}

// Short ranges expose half-hour points. Read them once and merge them into
// the existing hourly summaries used by exports and the activity dashboard.
func (s *store) readAIIntervals(ctx context.Context, h *domain.History, periods []domain.Bucket, cached int) error {
	slots := periods[cached:]
	if !h.Window.Daily() {
		for _, hour := range h.Hours {
			for start := hour.StartMS; start < hour.EndMS; {
				t := time.UnixMilli(start).In(h.Window.Location)
				end := min(hour.EndMS, t.Truncate(time.Minute).Add(time.Duration(30-t.Minute()%30)*time.Minute).UnixMilli())
				h.AIIntervals = append(h.AIIntervals, domain.Bucket{StartMS: start, EndMS: end})
				start = end
			}
		}
		slots = h.AIIntervals
	}
	for slots := range slices.Chunk(slots, 256) {
		sql, args := aiSlotBounds(slots)
		if err := s.readQuotaSlots(ctx, slots, sql, args, nil); err != nil {
			return err
		}
		rows, err := s.db.Query(ctx, sql+`SELECT i,agent,coalesce(sum(input_tokens),0),coalesce(sum(cached_tokens),0),
   coalesce(sum(output_tokens),0),coalesce(sum(requests),0),sum(events),sum(coalesce(counted,requests IS NOT NULL))
   FROM slots JOIN ai_usage ON at_ms>=lo AND at_ms<hi AND (last_ms IS NULL OR last_ms<?)
   JOIN ai_series ON series=ai_series.id GROUP BY i,agent`, append(args, h.Window.ToMS)...)
		if err != nil {
			return err
		}
		for _, r := range rows.Values {
			slot := &slots[r[0].(int64)]
			agent := r[1].(string)
			ab := domain.AIBucket{
				InputTokens:   r[2].(int64),
				CachedTokens:  r[3].(int64),
				OutputTokens:  r[4].(int64),
				Requests:      r[5].(int64),
				Events:        r[6].(int64),
				CountedEvents: r[7].(int64),
			}
			addAIBucket(&slot.AI, ab)
			if slot.AIByAgent == nil {
				slot.AIByAgent = make(map[string]domain.AIBucket)
			}
			cur := slot.AIByAgent[agent]
			addAIBucket(&cur, ab)
			slot.AIByAgent[agent] = cur
		}
	}
	for _, b := range h.AIIntervals {
		i := bucketIndex(h.Hours, b.StartMS)
		if i >= cached {
			mergeAI(&h.Hours[i], b)
		}
	}
	return nil
}

// A daily chart still shows the busiest clock hour. Split at timezone
// transitions so the two occurrences of a repeated hour remain distinct.
func (s *store) readKeyPeak(ctx context.Context, h *domain.History) error {
	w := h.Window
	for start := w.FromMS; start < w.ToMS; {
		t := time.UnixMilli(start).In(w.Location)
		base := t.Truncate(time.Minute).Add(-time.Duration(t.Minute()) * time.Minute)
		end := w.ToMS
		if _, change := t.ZoneBounds(); change.After(t) {
			end = min(end, change.UnixMilli())
		}
		rows, err := s.db.Query(ctx, `SELECT coalesce(max(hits),0) FROM (
 SELECT sum(alpha+digit+enter_key+backspace+modifier+shortcut+arrow+space+other) hits
 FROM key_stats WHERE minute_ms>=? AND minute_ms<? GROUP BY (minute_ms-?)/3600000)`, start, end, base.UnixMilli())
		if err != nil {
			return err
		}
		h.HourlyKeyPeak = max(h.HourlyKeyPeak, rows.Values[0][0].(int64))
		start = end
	}
	return nil
}

func (s *store) readKeyDetails(ctx context.Context, h *domain.History) error {
	rows, err := s.db.Query(ctx, `SELECT key_code, sum(hits) FROM key_code_stats
   WHERE minute_ms>=? AND minute_ms<? GROUP BY key_code`, h.Window.FromMS, h.Window.ToMS)
	if err != nil {
		return err
	}
	if len(rows.Values) > 0 {
		h.Keys.KeyCodes = make(map[int]int64, len(rows.Values))
		for _, r := range rows.Values {
			h.Keys.KeyCodes[int(r[0].(int64))] = r[1].(int64)
		}
	}
	rows, err = s.db.Query(ctx, `SELECT combo, sum(hits) FROM key_combo_stats
   WHERE minute_ms>=? AND minute_ms<? GROUP BY combo ORDER BY sum(hits) DESC, combo ASC`, h.Window.FromMS, h.Window.ToMS)
	if err != nil {
		return err
	}
	if len(rows.Values) > 0 {
		h.Keys.Combos = make([]domain.KeyCombo, 0, len(rows.Values))
		for _, r := range rows.Values {
			h.Keys.Combos = append(h.Keys.Combos, domain.KeyCombo{
				Combo: r[0].(string),
				Hits:  r[1].(int64),
			})
		}
	}
	return nil
}

func mergeKeys(k *domain.Keyboard, part domain.Keyboard) {
	k.Counts.Add(part.Counts)
	k.ObservedMS += part.ObservedMS
	k.ActiveMinutes += part.ActiveMinutes
	for i, n := range part.Chords {
		k.Chords[i] += n
	}
	cadence(k)
}

func cadence(k *domain.Keyboard) {
	k.Total = k.Counts.Total()
	if k.ActiveMinutes > 0 {
		v := float64(k.Total) / float64(k.ActiveMinutes)
		k.KPM = &v
	}
}

func optional[T any](v any) *T {
	if v == nil {
		return nil
	}
	x := v.(T)
	return &x
}

func optionalFloat(v any) *float64 {
	switch x := v.(type) {
	case nil:
		return nil
	case float64:
		return &x
	case int64:
		f := float64(x)
		return &f
	default:
		return nil
	}
}

func mergeAI(dst *domain.Bucket, src domain.Bucket) {
	addAIBucket(&dst.AI, src.AI)
	if len(src.AIByAgent) > 0 {
		if dst.AIByAgent == nil {
			dst.AIByAgent = make(map[string]domain.AIBucket, len(src.AIByAgent))
		}
		for agent, ab := range src.AIByAgent {
			cur := dst.AIByAgent[agent]
			addAIBucket(&cur, ab)
			dst.AIByAgent[agent] = cur
		}
	}
	for _, q := range src.QuotaPoints {
		idx := slices.IndexFunc(dst.QuotaPoints, func(prev domain.Quota) bool {
			return prev.Source == q.Source && prev.Provider == q.Provider && prev.Account == q.Account && prev.Scope == q.Scope
		})
		if idx < 0 {
			dst.QuotaPoints = append(dst.QuotaPoints, q)
		} else {
			dst.QuotaPoints[idx] = q
		}
	}
}

func addAIBucket(dst *domain.AIBucket, src domain.AIBucket) {
	dst.InputTokens += src.InputTokens
	dst.CachedTokens += src.CachedTokens
	dst.OutputTokens += src.OutputTokens
	dst.Requests += src.Requests
	dst.Events += src.Events
	dst.CountedEvents += src.CountedEvents
}

func flag(v any) *bool {
	if v == nil {
		return nil
	}
	x := v.(int64) != 0
	return &x
}

const usageBounds = ` WHERE at_ms>=?1 AND at_ms<?2 AND (last_ms IS NULL OR last_ms<?2) `

// ReadAITokens groups only by tool, without loading model or session details.
func (s *store) ReadAITokens(ctx context.Context, w domain.Window) (domain.TokenUsage, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	rows, err := s.db.Query(ctx, `SELECT agent, sum(coalesce(input_tokens,0)+coalesce(output_tokens,0))
 FROM ai_usage JOIN ai_series ON ai_series.id=series`+usageBounds+`GROUP BY agent`, w.FromMS, w.ToMS)
	if err != nil {
		return domain.TokenUsage{}, err
	}
	usage := domain.TokenUsage{Range: w.Range, ByAgent: make(map[string]int64, len(rows.Values))}
	for _, row := range rows.Values {
		usage.ByAgent[row[0].(string)] = row[1].(int64)
	}
	err = s.dailyTokens(ctx, w.FromMS, w.ToMS, func(_ int64, _ string, tokens int64) {
		usage.ByAgent["claude"] += tokens
	})
	for _, n := range usage.ByAgent {
		usage.Total += n
	}
	return usage, err
}

func (s *store) readAI(ctx context.Context, h *domain.History) error {
	// A sealed group's first and last events bound its contribution. Exclude
	// groups split by a range edge rather than attributing the entire total.
	from, to := h.Window.FromMS, h.Window.ToMS
	rows, err := s.db.Query(ctx, `SELECT EXISTS(SELECT 1 FROM ai_usage
 WHERE at_ms>=?1-?3 AND at_ms<?1 AND last_ms>=?1) OR EXISTS(SELECT 1 FROM ai_usage
 WHERE at_ms>=?2-?3 AND at_ms<?2 AND last_ms>=?2)`, from, to, domain.AIUsageInterval.Milliseconds())
	if err != nil {
		return err
	}
	h.PartialAI = rows.Values[0][0].(int64) != 0
	const usageInRange = ` FROM ai_usage JOIN ai_series ON series=ai_series.id` + usageBounds
	rows, err = s.db.Query(ctx, `SELECT source,provider,account,agent,model,
  sum(input_tokens),sum(output_tokens),sum(cached_tokens),sum(requests),
  nullif(count(DISTINCT nullif(session_hash,'')),0),
  sum(events) != sum(coalesce(counted,requests IS NOT NULL)),sum(reasoning_tokens),sum(cache_write_tokens)
  `+usageInRange+`GROUP BY 1,2,3,4,5 ORDER BY 1,2,3,4,5`, from, to)
	if err != nil {
		return err
	}
	for _, r := range rows.Values {
		a := domain.AITotal{
			AIGroup:     domain.AIGroup{Source: r[0].(string), Provider: r[1].(string), Account: r[2].(string), Agent: r[3].(string), Model: r[4].(string)},
			InputTokens: optional[int64](r[5]), OutputTokens: optional[int64](r[6]), CachedTokens: optional[int64](r[7]),
			Requests: optional[int64](r[8]), Sessions: optional[int64](r[9]),
			CacheWriteTokens: optional[int64](r[12]), ReasoningTokens: optional[int64](r[11]),
			PartialRequests: r[10].(int64) != 0,
		}
		h.AI = append(h.AI, a)
	}
	rows, err = s.db.Query(ctx, `SELECT agent,count(DISTINCT nullif(session_hash,''))
 `+usageInRange+`GROUP BY agent`, from, to)
	if err != nil {
		return err
	}
	h.AISessions = make(map[string]int64, len(rows.Values))
	for _, r := range rows.Values {
		h.AISessions[r[0].(string)] = r[1].(int64)
	}
	return s.readDailyAI(ctx, h)
}

// Keep the menu bar live even when the dashboard is viewing an earlier period.
// If the last snapshot predates the start by over an hour, compare the actual
// samples inside the range instead of charging earlier usage to this period.
func (s *store) readQuotas(ctx context.Context, h *domain.History) error {
	rows, err := s.db.Query(ctx, `WITH bounds AS MATERIALIZED (
 SELECT s.*,
  (SELECT max(at_ms) FROM ai_quota WHERE series=s.id) live,
  (SELECT max(at_ms) FROM ai_quota WHERE series=s.id AND at_ms<?2) last,
  coalesce((SELECT max(at_ms) FROM ai_quota WHERE series=s.id AND at_ms BETWEEN ?1-3600000 AND ?1 AND at_ms<?2),
           (SELECT min(at_ms) FROM ai_quota WHERE series=s.id AND at_ms>=?1 AND at_ms<?2)) baseline
 FROM ai_quota_series s)
 SELECT x.source,x.provider,x.account,x.scope,point.at_ms,q.balance_micros,q.currency,
  q.remaining,q.capacity,q.unit,q.used_pct,q.reset_ms,live,last,b.remaining,b.reset_ms,baseline,q.credit_limit,q.credits_left
 FROM bounds x CROSS JOIN ai_quota point ON point.series=x.id AND point.at_ms IN (live,last)
 JOIN ai_quota_state q ON q.id=point.state
 LEFT JOIN ai_quota first ON first.series=x.id AND first.at_ms=baseline
 LEFT JOIN ai_quota_state b ON b.id=first.state
 ORDER BY x.source!='ai:codex',x.source='ai:agy',1,2,3,4`, h.Window.FromMS, h.Window.ToMS)
	if err != nil {
		return err
	}
	for _, r := range rows.Values {
		q := domain.Quota{Source: r[0].(string), Provider: r[1].(string), Account: r[2].(string), Scope: r[3].(string),
			AtMS: r[4].(int64), BalanceMicros: optional[int64](r[5]), Currency: optional[string](r[6]), Remaining: optional[float64](r[7]),
			Capacity: optional[float64](r[8]), Unit: optional[string](r[9]), UsedPct: optional[float64](r[10]), ResetMS: optional[int64](r[11]), CreditLimit: optionalFloat(r[17]), CreditsLeft: optionalFloat(r[18])}
		if q.UsedPct == nil && q.Remaining != nil && q.Capacity != nil && *q.Capacity > 0 {
			q.UsedPct = new(100 * (1 - *q.Remaining / *q.Capacity))
		}
		if q.AtMS == r[12] && (q.ResetMS == nil || *q.ResetMS > time.Now().UnixMilli()) {
			h.LiveQuotas = append(h.LiveQuotas, q)
		}
		if q.AtMS != r[13] || (q.ResetMS != nil && *q.ResetMS < h.Window.ToMS) {
			continue
		}
		// Reset timestamps inferred from relative headers can drift by a few seconds.
		reset, hasReset := r[15].(int64)
		start, hasStart := r[14].(float64)
		if hasReset && hasStart && q.Remaining != nil && q.ResetMS != nil && reset > q.AtMS && r[16] != q.AtMS &&
			math.Abs(float64(reset-*q.ResetMS)) <= 5000 && q.AtMS >= h.Window.FromMS && *q.Remaining <= start+5 {
			q.StartRemaining = &start
			q.StartMS = r[16].(int64)
		}
		h.Quotas = append(h.Quotas, q)
	}
	return nil
}

// ReadTray skips time buckets, process history and per-app session attribution.
func (s *store) ReadTray(ctx context.Context, w domain.Window, q domain.TrayQuery) (domain.History, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	h := domain.History{Window: w}
	if q.Activity {
		rows, err := s.db.Query(ctx, `SELECT kind, sum(min(end_ms,?2)-max(start_ms,?1))
 FROM app_usage WHERE end_ms>?1 AND start_ms<?2 AND kind!='idle' GROUP BY kind`, w.FromMS, w.ToMS)
		if err != nil {
			return domain.History{}, err
		}
		for _, r := range rows.Values {
			if r[0] == "active" {
				h.ActiveMS = r[1].(int64)
			} else {
				h.UnfilteredMS += r[1].(int64)
			}
		}
	}
	if q.Quotas {
		live, err := s.readLiveQuotas(ctx)
		if err != nil {
			return domain.History{}, err
		}
		h.LiveQuotas = live
	}
	return h, nil
}

func (s *store) readLiveQuotas(ctx context.Context) ([]domain.Quota, error) {
	rows, err := s.db.Query(ctx, `WITH bounds AS MATERIALIZED (
 SELECT s.*, (SELECT max(at_ms) FROM ai_quota WHERE series=s.id) live
 FROM ai_quota_series s)
 SELECT x.source,x.provider,x.account,x.scope,point.at_ms,q.balance_micros,q.currency,
  q.remaining,q.capacity,q.unit,q.used_pct,q.reset_ms,q.credit_limit,q.credits_left
 FROM bounds x JOIN ai_quota point ON point.series=x.id AND point.at_ms=x.live
 JOIN ai_quota_state q ON q.id=point.state
 ORDER BY x.source!='ai:codex',x.source='ai:agy',1,2,3,4`)
	if err != nil {
		return nil, err
	}
	nowMS := time.Now().UnixMilli()
	var out []domain.Quota
	for _, r := range rows.Values {
		q := domain.Quota{Source: r[0].(string), Provider: r[1].(string), Account: r[2].(string), Scope: r[3].(string),
			AtMS: r[4].(int64), BalanceMicros: optional[int64](r[5]), Currency: optional[string](r[6]), Remaining: optional[float64](r[7]),
			Capacity: optional[float64](r[8]), Unit: optional[string](r[9]), UsedPct: optional[float64](r[10]), ResetMS: optional[int64](r[11]),
			CreditLimit: optionalFloat(r[12]), CreditsLeft: optionalFloat(r[13])}
		if q.UsedPct == nil && q.Remaining != nil && q.Capacity != nil && *q.Capacity > 0 {
			q.UsedPct = new(100 * (1 - *q.Remaining / *q.Capacity))
		}
		if q.ResetMS == nil || *q.ResetMS > nowMS {
			out = append(out, q)
		}
	}
	return out, nil
}

func (s *store) readSysApps(ctx context.Context, h *domain.History) error {
	// Never attribute an entire historical bucket to a partial rolling window.
	for _, edge := range []int64{h.Window.FromMS, h.Window.ToMS} {
		rows, err := s.db.Query(ctx, `SELECT EXISTS(
 SELECT 1 FROM sys_metrics WHERE minute_ms>?1-60000 AND minute_ms<?1+3600000 AND rollup_start_ms<?1 AND at_ms>=?1
 UNION ALL SELECT 1 FROM app_sys_metrics WHERE minute_ms=(SELECT max(minute_ms) FROM app_sys_metrics WHERE minute_ms<?1) AND rollup_end_ms>?1)`, edge)
		if err != nil {
			return err
		}
		if rows.Values[0][0] == int64(1) {
			h.PartialSystem = true
			break
		}
	}
	rows, err := s.db.Query(ctx, `SELECT app_id, max(app_name), coalesce(sum(samples) FILTER(WHERE mem_bytes_sum IS NOT NULL),0), sum(observed_ms),
  sum(cpu_ms), sum(gpu_ms), sum(mem_bytes_sum), max(mem_bytes_max),
  sum(disk_read_bytes), sum(disk_write_bytes), sum(net_rx_bytes), sum(net_tx_bytes),
  coalesce(sum(observed_ms) FILTER(WHERE cpu_ms IS NOT NULL),0),
  coalesce(sum(observed_ms) FILTER(WHERE gpu_ms IS NOT NULL),0)
  FROM app_sys_metrics JOIN resource_identities ON app_key=resource_identities.id WHERE minute_ms>=?1 AND minute_ms<?2 AND (rollup_end_ms IS NULL OR rollup_end_ms<=?2) GROUP BY app_id`, h.Window.FromMS, h.Window.ToMS)
	if err != nil {
		return err
	}
	out := make([]domain.AppResource, 0, len(rows.Values))
	for _, r := range rows.Values {
		samples := r[2].(int64)
		obsMS := r[3].(int64)
		var omitted domain.ResourceMask
		metric := func(kind domain.ResourceMask, col int) int64 {
			if r[col] == nil {
				omitted |= kind
				return 0
			}
			return r[col].(int64)
		}
		cpuMS := metric(domain.CPU, 4)
		gpuMS := metric(domain.GPU, 5)
		memSum := metric(domain.Memory, 6)
		var cpuPct, gpuPct float64
		if cpuObserved := r[12].(int64); cpuObserved > 0 {
			cpuPct = 100 * float64(cpuMS) / float64(cpuObserved)
		}
		if gpuObserved := r[13].(int64); gpuObserved > 0 {
			gpuPct = 100 * float64(gpuMS) / float64(gpuObserved)
		}
		var memAvg int64
		if samples > 0 {
			memAvg = memSum / samples
		}
		out = append(out, domain.AppResource{
			AppID:          r[0].(string),
			Name:           r[1].(string),
			CPUPct:         cpuPct,
			CPUMS:          cpuMS,
			GPUPct:         gpuPct,
			GPUMS:          gpuMS,
			MemBytes:       memAvg,
			MemPeakBytes:   metric(domain.Memory, 7),
			DiskReadBytes:  metric(domain.Disk, 8),
			DiskWriteBytes: metric(domain.Disk, 9),
			NetRxBytes:     metric(domain.Network, 10),
			NetTxBytes:     metric(domain.Network, 11),
			ObservedMS:     obsMS,
			Omitted:        omitted,
		})
	}
	h.SysApps = out
	return nil
}
