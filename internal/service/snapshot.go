package service

import (
	"slices"
	"time"

	"shihen/internal/domain"
)

func dayStart(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, t.Location())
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

func cloneSnapshot(s domain.Snapshot) *domain.Snapshot {
	// Read returns a new immutable History on every revision. Only the live
	// data below belongs to the mutable accumulator.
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
