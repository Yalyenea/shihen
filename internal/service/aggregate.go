package service

import (
	"crypto/rand"
	"maps"
	"slices"
	"time"

	"shihen/internal/domain"
)

const (
	maxGap    = 5 * time.Second
	idleAfter = 5 * time.Minute
)

// Only the engine loop mutates this state. A session keeps its ID across flushes.
type aggregate struct {
	load loadTracker
	domain.Snapshot
	recording domain.HistorySettings
	batch     domain.Batch
	appIndex  map[appBucket]int
	session   domain.Session
	last      time.Time
	cutoff    int64
}

func (a *aggregate) ingest(source string, ev domain.Event) {
	switch {
	case ev.Status != nil:
		s := *ev.Status
		s.Source = source
		a.report(s)
		if source == "app_usage" && s.Capability == "foreground" && s.State != domain.Active {
			a.Current = nil
			a.session = domain.Session{}
		}
	case ev.Foreground != nil:
		if a.recording.MonitorOff&domain.ActivityMonitor != 0 {
			return
		}
		a.foreground(*ev.Foreground)
	case ev.Keys != nil:
		k := *ev.Keys
		if a.recording.KeyCodesOff {
			k.KeyCodes = nil
		}
		if a.recording.ShortcutsOff {
			k.Chords = [6]int64{}
			k.Combos = nil
		}
		for i := range a.batch.Keys {
			old := &a.batch.Keys[i]
			if old.MinuteMS == k.MinuteMS {
				old.ObservedMS += k.ObservedMS
				old.Counts.Add(k.Counts)
				for j, n := range k.Chords {
					old.Chords[j] += n
				}
				if len(k.KeyCodes) > 0 {
					if old.KeyCodes == nil {
						old.KeyCodes = make(map[int]int64, len(k.KeyCodes))
					}
					for code, n := range k.KeyCodes {
						old.KeyCodes[code] += n
					}
				}
				if len(k.Combos) > 0 {
					if old.Combos == nil {
						old.Combos = make(map[string]int64, len(k.Combos))
					}
					for combo, n := range k.Combos {
						old.Combos[combo] += n
					}
				}
				return
			}
		}
		k.KeyCodes = maps.Clone(k.KeyCodes)
		k.Combos = maps.Clone(k.Combos)
		a.batch.Keys = append(a.batch.Keys, k)
	case ev.System != nil:
		p := *ev.System
		a.Recent = append(a.Recent, p)
		a.trimRecent(p.AtMS)
		a.trackLoad(p)
		cfg := a.recording
		if cfg.SystemOff || cfg.SystemOmit&domain.SystemMetrics == domain.SystemMetrics {
			return
		}
		p = recordedPoint(p, cfg.SystemOmit)
		points := a.batch.System
		if n := len(points); n > 0 && points[n-1].AtMS/60000 == p.AtMS/60000 {
			minute := points[n-1].Summary()
			minute.Add(p)
			p.Samples = &minute
			points[n-1] = p
		} else {
			a.batch.System = append(points, p)
		}
	case ev.AppResources != nil:
		a.attributeLoad(*ev.AppResources)
		a.appResources(*ev.AppResources)
	case ev.AI != nil:
		if source == "ai:claude" {
			for _, d := range ev.AI.Daily {
				if d.StartMS >= a.cutoff {
					a.batch.AI.Daily = append(a.batch.AI.Daily, d)
				}
			}
		}
		for _, u := range ev.AI.Usage {
			if a.cutoff > 0 && u.AtMS < a.cutoff {
				continue
			}
			u.Source = source
			a.batch.AI.Usage = append(a.batch.AI.Usage, u)
		}
		if source == "ai:codex" {
			a.batch.AI.ReplacedCodexIDs = append(a.batch.AI.ReplacedCodexIDs, ev.AI.ReplacedCodexIDs...)
		}
		for _, q := range ev.AI.Quotas {
			if a.cutoff > 0 && q.AtMS < a.cutoff {
				continue
			}
			q.Source = source
			a.batch.AI.Quotas = append(a.batch.AI.Quotas, q)
		}
		for _, c := range ev.AI.Cursors {
			c.Source = source
			a.batch.AI.Cursors = append(a.batch.AI.Cursors, c)
		}
	}
}

func recordedPoint(p domain.SystemPoint, omit domain.ResourceMask) domain.SystemPoint {
	if omit&domain.CPU != 0 {
		p.CPUPct, p.CPUUserPct, p.CPUSysPct, p.Load1, p.CPUCores = nil, nil, nil, nil, 0
	}
	if omit&domain.GPU != 0 {
		p.GPUPct, p.GPUMemUsed = nil, nil
	}
	if omit&domain.Memory != 0 {
		p.MemUsed, p.MemTotal, p.MemApp, p.MemWired, p.MemCompressed, p.MemCached, p.MemPressure = nil, nil, nil, nil, nil, nil, nil
		p.MemStallPct = nil
		p.SwapUsed, p.SwapTotal = nil, nil
	}
	if omit&domain.Disk != 0 {
		p.DiskUsed, p.DiskTotal, p.ReadBPS, p.WriteBPS = nil, nil, nil, nil
	}
	if omit&domain.Network != 0 {
		p.RxBPS, p.TxBPS = nil, nil
	}
	if omit&domain.Power != 0 {
		p.BatteryPct, p.BatteryMin, p.Charging, p.OnAC, p.LowPower = nil, nil, nil, nil, nil
	}
	if omit&domain.Thermal != 0 {
		p.Thermal = nil
	}
	return p
}

func (a *aggregate) trimRecent(now int64) {
	cutoff := now - domain.RecentSpan.Milliseconds()
	for len(a.Recent) > 0 && a.Recent[0].AtMS <= cutoff {
		a.Recent = a.Recent[1:]
	}
}

func (a *aggregate) report(s domain.Status) {
	if s.CheckedMS == 0 {
		s.CheckedMS = time.Now().UnixMilli()
	}
	if s.State == domain.Active && s.LastOKMS == 0 {
		s.LastOKMS = s.CheckedMS
	}
	for i, old := range a.Status {
		if old.Source == s.Source && old.Capability == s.Capability {
			if s.LastOKMS == 0 {
				s.LastOKMS = old.LastOKMS
			}
			a.Status[i] = s
			return
		}
	}
	a.Status = append(a.Status, s)
}

func (a *aggregate) foreground(f domain.Foreground) {
	a.extend(f.ObservedAt)
	a.last = f.ObservedAt
	a.Current = &f
	idleLimit := time.Duration(a.IdleMinutes) * time.Minute
	if idleLimit <= 0 {
		idleLimit = idleAfter
	}
	kind := "active"
	switch {
	case f.IdleMS != nil && *f.IdleMS >= idleLimit.Milliseconds():
		kind = "idle"
	case f.AppID == "":
		a.Current = nil
		a.session = domain.Session{}
		return
	case f.IdleMS == nil:
		kind = "unfiltered"
	}
	if a.recording.ActivityOff {
		return
	}
	prev := a.session
	same := prev.AppID != nil && *prev.AppID == f.AppID
	newExecutable := f.ResourceID != "" && (prev.ResourceID == nil || *prev.ResourceID != f.ResourceID)
	if prev.Kind == kind && (kind == "idle" || same && !newExecutable) {
		return
	}
	a.session = domain.Session{SessionID: rand.Text(), Kind: kind, StartMS: f.ObservedAt.UnixMilli()}
	if kind != "idle" {
		a.session.AppID = new(f.AppID)
		a.session.AppName = new(f.Name)
		if f.ResourceID != "" {
			a.session.ResourceID = new(f.ResourceID)
		}
		a.session.Switched = prev.AppID != nil && !same
	}
}

// Charge elapsed time to the previous observation only while samples are continuous.
func (a *aggregate) extend(at time.Time) {
	if a.session.Kind == "" {
		return
	}
	elapsed := at.Sub(a.last)
	wall := at.UnixMilli() - a.last.UnixMilli()
	if elapsed < 0 || elapsed > maxGap || wall < 0 || wall > maxGap.Milliseconds() {
		a.session = domain.Session{}
		return
	}
	if at.UnixMilli() <= a.session.StartMS {
		return
	}
	a.session.EndMS = at.UnixMilli()
	sessions := a.batch.Sessions
	if n := len(sessions); n > 0 && sessions[n-1].SessionID == a.session.SessionID {
		sessions[n-1] = a.session
	} else {
		a.batch.Sessions = append(sessions, a.session)
	}
}

type appBucket struct {
	id      string
	minute  int64
	omitted domain.ResourceMask
}

func (a *aggregate) appResources(f domain.AppResourceFrame) {
	if a.recording.MonitorOff&domain.ActivityMonitor != 0 {
		return
	}
	// Published snapshots have their own copy, so this buffer can be reused.
	clear(a.LiveApps[min(len(f.Apps), len(a.LiveApps)):])
	a.LiveApps = append(a.LiveApps[:0], f.Apps...)
	a.LiveAppsMS, a.LiveIntervalMS = f.AtMS, f.IntervalMS
	disabled := a.recording.AppsOmit & domain.AppMetrics
	if a.recording.AppsOff || disabled == domain.AppMetrics || f.IntervalMS <= 0 || len(f.Apps) == 0 {
		return
	}
	// Align to local time so an hourly bucket never crosses local midnight.
	at := time.UnixMilli(f.AtMS)
	offset := int64(at.Minute() % a.recording.AppPeriod())
	minuteMS := at.Truncate(time.Minute).UnixMilli() - offset*60000
	// Commit and clear both drop the slice. Keep its index intact on a failed write.
	if a.batch.AppResources == nil {
		a.batch.AppResources = make([]domain.AppResourceMinute, 0, len(f.Apps))
		if a.appIndex == nil {
			a.appIndex = make(map[appBucket]int, len(f.Apps))
		} else {
			clear(a.appIndex)
		}
	}
	const minPersistMem = 16 << 20
	for _, app := range f.Apps {
		omit := disabled | (app.Omitted & domain.AppMetrics)
		if app.AppID == "" || omit == domain.AppMetrics {
			continue
		}
		if omit&domain.CPU != 0 {
			app.CPUMS = 0
		}
		if omit&domain.GPU != 0 {
			app.GPUMS = 0
		}
		if omit&domain.Memory != 0 {
			app.MemBytes = 0
		}
		if omit&domain.Network != 0 {
			app.NetRxBytes, app.NetTxBytes = 0, 0
		}
		if omit&domain.Disk != 0 {
			app.DiskReadBytes, app.DiskWriteBytes = 0, 0
		}
		if app.CPUMS == 0 && app.GPUMS == 0 &&
			app.DiskReadBytes == 0 && app.DiskWriteBytes == 0 &&
			app.NetRxBytes == 0 && app.NetTxBytes == 0 &&
			app.MemBytes < minPersistMem {
			continue
		}
		key := appBucket{app.AppID, minuteMS, omit}
		i, found := a.appIndex[key]
		if !found {
			i = len(a.batch.AppResources)
			a.appIndex[key] = i
			a.batch.AppResources = append(a.batch.AppResources, domain.AppResourceMinute{
				Omitted: omit, MinuteMS: minuteMS, AppID: app.AppID,
			})
		}
		total := &a.batch.AppResources[i]
		if total.Samples == 0 || offset < total.FirstMinute {
			total.FirstMinute = offset
		}
		total.LastMinute = max(total.LastMinute, offset)
		total.Name = app.Name
		total.Samples++
		total.ObservedMS += f.IntervalMS
		total.CPUMS += app.CPUMS
		total.GPUMS += app.GPUMS
		total.MemBytesSum += app.MemBytes
		total.MemBytesMax = max(total.MemBytesMax, app.MemBytes)
		total.DiskReadBytes += app.DiskReadBytes
		total.DiskWriteBytes += app.DiskWriteBytes
		total.NetRxBytes += app.NetRxBytes
		total.NetTxBytes += app.NetTxBytes
	}
}

func (a *aggregate) pending() bool {
	b := a.batch
	return len(b.AgentAlerts)+len(b.AgentReadings)+len(b.Anomalies)+len(b.Sessions)+len(b.Keys)+len(b.System)+len(b.AppResources)+len(b.AI.Usage)+len(b.AI.Quotas)+len(b.AI.Daily)+len(b.AI.Cursors)+len(b.AI.ReplacedCodexIDs) > 0
}

func (a *aggregate) clearKeyboardStatus() {
	a.Status = slices.DeleteFunc(a.Status, func(s domain.Status) bool { return s.Source == "key_stats" })
}

func (a *aggregate) clearCollectorError(source string) {
	a.Status = slices.DeleteFunc(a.Status, func(s domain.Status) bool {
		return s.Source == source && s.Capability == "collector" && s.State == domain.Error
	})
}
