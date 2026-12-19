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
	if w.Location == nil || w.ToMS < w.FromMS {
		return domain.History{}, fmt.Errorf("invalid history window")
	}
	h := domain.History{Window: w}
	h.Hours, h.Days = buckets(w)
	if err := s.readSessions(ctx, &h); err != nil {
		return domain.History{}, err
	}
	if err := s.readHours(ctx, h.Hours); err != nil {
		return domain.History{}, err
	}
	daySys := make([]daySystemAcc, len(h.Days))
	for _, hour := range h.Hours {
		idx := bucketIndex(h.Days, hour.StartMS)
		day := &h.Days[idx]
		mergeKeys(&day.Keys, hour.Keys)
		mergeKeys(&h.Keys, hour.Keys)
		addAIBucket(&day.AI, hour.AI)
		if len(hour.AIByAgent) > 0 {
			if day.AIByAgent == nil {
				day.AIByAgent = make(map[string]domain.AIBucket, len(hour.AIByAgent))
			}
			for agent, ab := range hour.AIByAgent {
				cur := day.AIByAgent[agent]
				addAIBucket(&cur, ab)
				day.AIByAgent[agent] = cur
			}
		}
		if hour.System != nil {
			daySys[idx].add(hour.System)
		}
	}
	for i := range h.Days {
		if daySys[i].has {
			h.Days[i].System = daySys[i].build()
		}
	}
	if err := s.readKeyDetails(ctx, &h); err != nil {
		return domain.History{}, err
	}
	if err := s.readAI(ctx, &h); err != nil {
		return domain.History{}, err
	}
	if err := s.readSysApps(ctx, &h); err != nil {
		return domain.History{}, err
	}
	return h, nil
}

// Advance by elapsed time to the next local clock hour or zone transition.
// Reconstructing a repeated wall-clock time with time.Date loses one occurrence.
func buckets(w domain.Window) (hours, days []domain.Bucket) {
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
	for _, a := range apps {
		h.Apps = append(h.Apps, *a)
	}
	slices.SortFunc(h.Apps, func(a, b domain.AppTotal) int {
		return cmp.Or(cmp.Compare(b.ActiveMS, a.ActiveMS), cmp.Compare(b.UnfilteredMS, a.UnfilteredMS), cmp.Compare(a.AppID, b.AppID))
	})
	if len(h.Apps) > 200 {
		h.Apps = h.Apps[:200]
	}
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
func (s *store) readHours(ctx context.Context, hours []domain.Bucket) error {
	for slots := range slices.Chunk(hours, 256) {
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
		rows, err = s.db.Query(ctx, sql+`SELECT i,max(m.at_ms),
   avg(m.cpu_pct),avg(m.gpu_pct),avg(m.gpu_mem_used),avg(m.load1),
   avg(m.mem_used),avg(m.mem_total),avg(m.swap_used),avg(m.swap_total),
   avg(m.disk_used),avg(m.disk_total),avg(m.read_bps),avg(m.write_bps),
   avg(m.rx_bps),avg(m.tx_bps),avg(m.battery_pct),
   (SELECT m2.charging FROM sys_metrics m2 WHERE m2.minute_ms>lo-60000 AND m2.minute_ms<hi AND m2.at_ms>=lo AND m2.at_ms<hi AND m2.charging IS NOT NULL ORDER BY m2.at_ms DESC LIMIT 1),
   (SELECT m2.on_ac FROM sys_metrics m2 WHERE m2.minute_ms>lo-60000 AND m2.minute_ms<hi AND m2.at_ms>=lo AND m2.at_ms<hi AND m2.on_ac IS NOT NULL ORDER BY m2.at_ms DESC LIMIT 1),
   (SELECT m2.thermal FROM sys_metrics m2 WHERE m2.minute_ms>lo-60000 AND m2.minute_ms<hi AND m2.at_ms>=lo AND m2.at_ms<hi AND m2.thermal IS NOT NULL ORDER BY m2.at_ms DESC LIMIT 1)
   FROM slots JOIN sys_metrics m ON m.minute_ms>lo-60000 AND m.minute_ms<hi AND m.at_ms>=lo AND m.at_ms<hi
   GROUP BY i`, args...)
		if err != nil {
			return err
		}
		for _, r := range rows.Values {
			slots[r[0].(int64)].System = &domain.SystemPoint{
				AtMS: r[1].(int64), CPUPct: optionalFloat(r[2]), GPUPct: optionalFloat(r[3]), GPUMemUsed: optionalRoundInt64(r[4]),
				Load1: optionalFloat(r[5]), MemUsed: optionalRoundInt64(r[6]), MemTotal: optionalRoundInt64(r[7]),
				SwapUsed: optionalRoundInt64(r[8]), SwapTotal: optionalRoundInt64(r[9]),
				DiskUsed: optionalRoundInt64(r[10]), DiskTotal: optionalRoundInt64(r[11]), ReadBPS: optionalFloat(r[12]), WriteBPS: optionalFloat(r[13]),
				RxBPS: optionalFloat(r[14]), TxBPS: optionalFloat(r[15]), BatteryPct: optionalFloat(r[16]),
				Charging: flag(r[17]), OnAC: flag(r[18]), Thermal: optional[string](r[19]),
			}
		}
		rows, err = s.db.Query(ctx, sql+`SELECT i,agent,coalesce(sum(input_tokens),0),coalesce(sum(cached_tokens),0),
   coalesce(sum(output_tokens),0),coalesce(sum(requests),0),coalesce(sum(cost_usd_micros),0),count(*),count(cost_usd_micros),count(requests)
   FROM slots JOIN ai_usage ON at_ms>=lo AND at_ms<hi JOIN ai_series ON series=ai_series.id GROUP BY i,agent`, args...)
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
				CostUSDMicros: r[6].(int64),
				Events:        r[7].(int64),
				PricedEvents:  r[8].(int64), CountedEvents: r[9].(int64),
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
   WHERE minute_ms>=? AND minute_ms<? GROUP BY combo ORDER BY sum(hits) DESC, combo ASC LIMIT 16`, h.Window.FromMS, h.Window.ToMS)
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

func optionalRoundInt64(v any) *int64 {
	switch x := v.(type) {
	case nil:
		return nil
	case int64:
		return &x
	case float64:
		n := int64(math.Round(x))
		return &n
	default:
		return nil
	}
}

func addAIBucket(dst *domain.AIBucket, src domain.AIBucket) {
	dst.InputTokens += src.InputTokens
	dst.CachedTokens += src.CachedTokens
	dst.OutputTokens += src.OutputTokens
	dst.Requests += src.Requests
	dst.CostUSDMicros += src.CostUSDMicros
	dst.Events += src.Events
	dst.PricedEvents += src.PricedEvents
	dst.CountedEvents += src.CountedEvents
}

type floatAcc struct {
	sum float64
	n   int64
}

func (a *floatAcc) add(p *float64) {
	if p != nil {
		a.sum += *p
		a.n++
	}
}

func (a floatAcc) avg() *float64 {
	if a.n == 0 {
		return nil
	}
	v := a.sum / float64(a.n)
	return &v
}

type intAcc struct {
	sum int64
	n   int64
}

func (a *intAcc) add(p *int64) {
	if p != nil {
		a.sum += *p
		a.n++
	}
}

func (a intAcc) avg() *int64 {
	if a.n == 0 {
		return nil
	}
	v := int64(math.Round(float64(a.sum) / float64(a.n)))
	return &v
}

type daySystemAcc struct {
	has                                                    bool
	atMS                                                   int64
	cpu, gpu, load1, readBPS, writeBPS, rxBPS, txBPS, batt floatAcc
	gpuMem, memUsed, memTotal, swapUsed, swapTotal, dU, dT intAcc
	charging, onAC                                         *bool
	thermal                                                *string
}

func (a *daySystemAcc) add(p *domain.SystemPoint) {
	a.has = true
	if p.AtMS > a.atMS {
		a.atMS = p.AtMS
	}
	a.cpu.add(p.CPUPct)
	a.gpu.add(p.GPUPct)
	a.gpuMem.add(p.GPUMemUsed)
	a.load1.add(p.Load1)
	a.memUsed.add(p.MemUsed)
	a.memTotal.add(p.MemTotal)
	a.swapUsed.add(p.SwapUsed)
	a.swapTotal.add(p.SwapTotal)
	a.dU.add(p.DiskUsed)
	a.dT.add(p.DiskTotal)
	a.readBPS.add(p.ReadBPS)
	a.writeBPS.add(p.WriteBPS)
	a.rxBPS.add(p.RxBPS)
	a.txBPS.add(p.TxBPS)
	a.batt.add(p.BatteryPct)
	if p.Charging != nil {
		a.charging = p.Charging
	}
	if p.OnAC != nil {
		a.onAC = p.OnAC
	}
	if p.Thermal != nil {
		a.thermal = p.Thermal
	}
}

func (a *daySystemAcc) build() *domain.SystemPoint {
	return &domain.SystemPoint{
		AtMS: a.atMS, CPUPct: a.cpu.avg(), GPUPct: a.gpu.avg(), GPUMemUsed: a.gpuMem.avg(),
		Load1: a.load1.avg(), MemUsed: a.memUsed.avg(), MemTotal: a.memTotal.avg(),
		SwapUsed: a.swapUsed.avg(), SwapTotal: a.swapTotal.avg(),
		DiskUsed: a.dU.avg(), DiskTotal: a.dT.avg(), ReadBPS: a.readBPS.avg(), WriteBPS: a.writeBPS.avg(),
		RxBPS: a.rxBPS.avg(), TxBPS: a.txBPS.avg(), BatteryPct: a.batt.avg(),
		Charging: a.charging, OnAC: a.onAC, Thermal: a.thermal,
	}
}

func flag(v any) *bool {
	if v == nil {
		return nil
	}
	x := v.(int64) != 0
	return &x
}

func (s *store) readAI(ctx context.Context, h *domain.History) error {
	rows, err := s.db.Query(ctx, `SELECT source,provider,account,agent,model,
  sum(input_tokens),sum(output_tokens),sum(cached_tokens),sum(requests),sum(cost_usd_micros),
  nullif(count(DISTINCT nullif(session_hash,'')),0),count(*) FILTER(WHERE cost_kind='estimated'),
  count(*), count(input_tokens),count(output_tokens),count(cached_tokens),count(requests),
  count(cost_usd_micros),count(nullif(session_hash,'')),sum(reasoning_tokens),sum(credits),sum(cache_write_tokens)
  FROM ai_usage JOIN ai_series ON series=ai_series.id WHERE at_ms>=? AND at_ms<? GROUP BY 1,2,3,4,5 ORDER BY 1,2,3,4,5`, h.Window.FromMS, h.Window.ToMS)
	if err != nil {
		return err
	}
	for _, r := range rows.Values {
		a := domain.AITotal{
			AIGroup:     domain.AIGroup{Source: r[0].(string), Provider: r[1].(string), Account: r[2].(string), Agent: r[3].(string), Model: r[4].(string)},
			InputTokens: optional[int64](r[5]), OutputTokens: optional[int64](r[6]), CachedTokens: optional[int64](r[7]),
			Requests: optional[int64](r[8]), CostUSDMicros: optional[int64](r[9]), Sessions: optional[int64](r[10]), Estimated: r[11].(int64) > 0,
			CacheWriteTokens: optional[int64](r[21]), Credits: optionalFloat(r[20]), ReasoningTokens: optional[int64](r[19]),
			PartialRequests: r[16] != r[12], PartialCost: r[17] != r[12],
		}
		for _, n := range r[13:19] {
			if n.(int64) > 0 && n != r[12] {
				a.Partial = true
			}
		}
		h.AI = append(h.AI, a)
	}
	rows, err = s.db.Query(ctx, `SELECT agent,count(DISTINCT nullif(session_hash,''))
 FROM ai_usage JOIN ai_series ON series=ai_series.id WHERE at_ms>=? AND at_ms<? GROUP BY agent`, h.Window.FromMS, h.Window.ToMS)
	if err != nil {
		return err
	}
	h.AISessions = make(map[string]int64, len(rows.Values))
	for _, r := range rows.Values {
		h.AISessions[r[0].(string)] = r[1].(int64)
	}
	return s.readQuotas(ctx, h)
}

// Keep the menu bar live even when the dashboard is viewing an earlier period.
// If the last snapshot predates the start by over an hour, compare the actual
// samples inside the range instead of charging earlier usage to this period.
func (s *store) readQuotas(ctx context.Context, h *domain.History) error {
	rows, err := s.db.Query(ctx, `WITH bounds AS (
 SELECT source,provider,account,scope,max(at_ms) live,
  max(at_ms) FILTER(WHERE at_ms<?2) last,
  coalesce(max(at_ms) FILTER(WHERE at_ms BETWEEN ?1-3600000 AND ?1 AND at_ms<?2),
           min(at_ms) FILTER(WHERE at_ms>=?1 AND at_ms<?2)) baseline
 FROM ai_quota GROUP BY 1,2,3,4)
 SELECT x.source,x.provider,x.account,x.scope,q.at_ms,q.balance_micros,q.currency,
  q.remaining,q.capacity,q.unit,q.used_pct,q.reset_ms,live,last,b.remaining,b.reset_ms,baseline,q.credit_limit,q.credits_left
 FROM bounds x JOIN ai_quota q USING(source,provider,account,scope)
 LEFT JOIN ai_quota b ON (b.source,b.provider,b.account,b.scope,b.at_ms)=(x.source,x.provider,x.account,x.scope,baseline)
 WHERE q.at_ms IN (live,last)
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

func (s *store) readSysApps(ctx context.Context, h *domain.History) error {
	rows, err := s.db.Query(ctx, `SELECT app_id, max(app_name), coalesce(sum(samples) FILTER(WHERE mem_bytes_sum IS NOT NULL),0), sum(observed_ms),
  sum(cpu_ms), sum(gpu_ms), sum(mem_bytes_sum), max(mem_bytes_max),
  sum(disk_read_bytes), sum(disk_write_bytes), sum(net_rx_bytes), sum(net_tx_bytes),
  coalesce(sum(observed_ms) FILTER(WHERE cpu_ms IS NOT NULL),0),
  coalesce(sum(observed_ms) FILTER(WHERE gpu_ms IS NOT NULL),0)
  FROM app_sys_metrics JOIN resource_apps ON app_key=resource_apps.id WHERE minute_ms>=? AND minute_ms<? GROUP BY app_id`, h.Window.FromMS, h.Window.ToMS)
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
