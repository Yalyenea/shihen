package service

import (
	"maps"
	"slices"
	"time"

	"shihen/internal/domain"
)

func dayStart(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, t.Location())
}

func window(now time.Time, r domain.Range, customFromMS, customToMS int64) domain.Window {
	if r == domain.Custom && customToMS > customFromMS {
		to := min(customToMS, now.UnixMilli())
		if to <= customFromMS {
			to = customToMS
		}
		return domain.Window{Range: domain.Custom, FromMS: customFromMS, ToMS: to, Location: now.Location()}
	}
	if r == domain.Last24Hours {
		return domain.Window{Range: r, FromMS: now.Add(-24 * time.Hour).UnixMilli(), ToMS: now.UnixMilli(), Location: now.Location()}
	}
	if r <= 0 {
		r = domain.Today
	}
	return domain.Window{Range: r, FromMS: dayStart(now).AddDate(0, 0, 1-int(r)).UnixMilli(), ToMS: now.UnixMilli(), Location: now.Location()}
}

func copyPtr[T any](x *T) *T {
	if x == nil {
		return nil
	}
	return new(*x)
}

func clonePoint(p domain.SystemPoint) domain.SystemPoint {
	p.CPUPct = copyPtr(p.CPUPct)
	p.CPUUserPct = copyPtr(p.CPUUserPct)
	p.CPUSysPct = copyPtr(p.CPUSysPct)
	p.GPUPct = copyPtr(p.GPUPct)
	p.GPUMemUsed = copyPtr(p.GPUMemUsed)
	p.Load1 = copyPtr(p.Load1)
	p.MemUsed = copyPtr(p.MemUsed)
	p.MemTotal = copyPtr(p.MemTotal)
	p.MemApp = copyPtr(p.MemApp)
	p.MemWired = copyPtr(p.MemWired)
	p.MemCompressed = copyPtr(p.MemCompressed)
	p.MemCached = copyPtr(p.MemCached)
	p.MemPressure = copyPtr(p.MemPressure)
	p.MemStallPct = copyPtr(p.MemStallPct)
	p.SwapUsed = copyPtr(p.SwapUsed)
	p.SwapTotal = copyPtr(p.SwapTotal)
	p.DiskUsed = copyPtr(p.DiskUsed)
	p.DiskTotal = copyPtr(p.DiskTotal)
	p.ReadBPS = copyPtr(p.ReadBPS)
	p.WriteBPS = copyPtr(p.WriteBPS)
	p.RxBPS = copyPtr(p.RxBPS)
	p.TxBPS = copyPtr(p.TxBPS)
	p.BatteryPct = copyPtr(p.BatteryPct)
	p.BatteryMin = copyPtr(p.BatteryMin)
	p.Charging = copyPtr(p.Charging)
	p.OnAC = copyPtr(p.OnAC)
	p.LowPower = copyPtr(p.LowPower)
	p.Thermal = copyPtr(p.Thermal)
	return p
}

func cloneBuckets(src []domain.Bucket) []domain.Bucket {
	out := slices.Clone(src)
	for i := range out {
		b := &out[i]
		b.Keys.KPM = copyPtr(b.Keys.KPM)
		b.AIByAgent = maps.Clone(b.AIByAgent)
		if b.System != nil {
			b.System = new(clonePoint(*b.System))
		}
	}
	return out
}

func cloneHistory(src *domain.History) *domain.History {
	if src == nil {
		return nil
	}
	h := *src
	h.Keys.KPM = copyPtr(h.Keys.KPM)
	h.Keys.KeyCodes = maps.Clone(h.Keys.KeyCodes)
	h.Keys.Combos = slices.Clone(h.Keys.Combos)
	h.Apps = slices.Clone(h.Apps)
	h.SysApps = slices.Clone(h.SysApps)
	h.Hours = cloneBuckets(h.Hours)
	h.Days = cloneBuckets(h.Days)
	h.AISessions = maps.Clone(h.AISessions)
	h.AI = slices.Clone(h.AI)
	for i := range h.AI {
		a := &h.AI[i]
		a.InputTokens = copyPtr(a.InputTokens)
		a.OutputTokens = copyPtr(a.OutputTokens)
		a.CachedTokens = copyPtr(a.CachedTokens)
		a.ReasoningTokens = copyPtr(a.ReasoningTokens)
		a.Credits = copyPtr(a.Credits)
		a.CacheWriteTokens = copyPtr(a.CacheWriteTokens)
		a.Requests = copyPtr(a.Requests)
		a.Sessions = copyPtr(a.Sessions)
		a.CostUSDMicros = copyPtr(a.CostUSDMicros)
	}
	h.Quotas = cloneQuotas(h.Quotas)
	h.LiveQuotas = cloneQuotas(h.LiveQuotas)
	return &h
}

func cloneQuotas(src []domain.Quota) []domain.Quota {
	qs := slices.Clone(src)
	for i := range qs {
		q := &qs[i]
		q.StartRemaining = copyPtr(q.StartRemaining)
		q.CreditLimit = copyPtr(q.CreditLimit)
		q.CreditsLeft = copyPtr(q.CreditsLeft)
		q.BalanceMicros = copyPtr(q.BalanceMicros)
		q.Currency = copyPtr(q.Currency)
		q.Remaining = copyPtr(q.Remaining)
		q.Capacity = copyPtr(q.Capacity)
		q.Unit = copyPtr(q.Unit)
		q.UsedPct = copyPtr(q.UsedPct)
		q.ResetMS = copyPtr(q.ResetMS)
	}
	return qs
}

func cloneSnapshot(s domain.Snapshot) *domain.Snapshot {
	s.History = cloneHistory(s.History)
	s.Current = copyPtr(s.Current)
	if f := s.Current; f != nil {
		f.IdleMS = copyPtr(f.IdleMS)
	}
	s.Status = slices.Clone(s.Status)
	s.LiveApps = slices.Clone(s.LiveApps)
	s.Recent = slices.Clone(s.Recent)
	for i, p := range s.Recent {
		s.Recent[i] = clonePoint(p)
	}
	return &s
}
