package service

import (
	"math"
	"time"

	"shihen/internal/domain"
)

type loadTracker struct {
	cpu, gpu, memory domain.LoadEvent
}

const sustainedMS = int64(10 * time.Second / time.Millisecond)

func (a *aggregate) trackLoad(p domain.SystemPoint) {
	cfg := a.recording
	off := cfg.SystemOmit | cfg.MonitorOff
	track := func(e *domain.LoadEvent, kind string, mask domain.ResourceMask, value *float64, threshold float64) {
		if cfg.SystemOff || off&mask != 0 || value == nil || math.IsNaN(*value) || *value < threshold || *value > 100 || p.AtMS < a.cutoff {
			*e = domain.LoadEvent{}
			return
		}
		if e.Kind != kind || e.StartMS < a.cutoff || p.AtMS <= e.EndMS || p.AtMS-e.EndMS > p.Refresh.MaxGap().Milliseconds() {
			*e = domain.LoadEvent{Kind: kind, StartMS: p.AtMS}
		}
		e.EndMS = p.AtMS
		if *value > e.Peak {
			e.Peak, e.PeakMS = *value, p.AtMS
			e.AppName, e.AppValue = "", 0
		}
		a.recordLoad(*e)
	}
	track(&a.load.cpu, domain.LoadCPU, domain.CPU, p.CPUPct, 90)
	track(&a.load.gpu, domain.LoadGPU, domain.GPU, p.GPUPct, 90)
	if p.MemStallPct != nil {
		track(&a.load.memory, domain.LoadStall, domain.Memory, p.MemStallPct, 10)
	} else {
		var level float64
		if p.MemPressure != nil {
			switch *p.MemPressure {
			case "warning":
				level = 1
			case "critical":
				level = 2
			}
		}
		track(&a.load.memory, domain.LoadPressure, domain.Memory, &level, 1)
	}
}

// System and per-app samples arrive separately. Only attribute an app when
// its measurement was taken at the peak; a previous frame may be stale.
func (a *aggregate) attributeLoad(f domain.AppResourceFrame) {
	if a.recording.AppsOff || a.recording.MonitorOff&domain.ActivityMonitor != 0 || len(f.Apps) == 0 {
		return
	}
	for _, e := range []*domain.LoadEvent{&a.load.cpu, &a.load.gpu, &a.load.memory} {
		if e.Kind == "" || e.PeakMS != f.AtMS {
			continue
		}
		mask := e.Metric()
		if (a.recording.AppsOmit|a.recording.MonitorOff)&mask != 0 || (mask != domain.Memory && f.IntervalMS <= 0) {
			continue
		}
		for i := range f.Apps {
			app := &f.Apps[i]
			if app.Omitted&mask != 0 || app.Name == "" {
				continue
			}
			value := float64(app.MemBytes)
			switch mask {
			case domain.CPU:
				value = app.CPUPct
			case domain.GPU:
				value = app.GPUPct
			}
			if value > e.AppValue {
				e.AppValue, e.AppName = value, app.Name
			}
		}
		if e.AppName != "" {
			a.recordLoad(*e)
		}
	}
}

func (a *aggregate) recordLoad(e domain.LoadEvent) {
	if e.EndMS-e.StartMS < sustainedMS {
		return
	}
	for i := range a.batch.Anomalies {
		old := &a.batch.Anomalies[i]
		if old.Kind == e.Kind && old.StartMS == e.StartMS {
			*old = e
			return
		}
	}
	a.batch.Anomalies = append(a.batch.Anomalies, e)
}
