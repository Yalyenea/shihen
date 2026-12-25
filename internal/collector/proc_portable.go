//go:build (linux && !android) || windows

package collector

import (
	"context"
	"math"
	"time"

	"shihen/internal/domain"
)

type processReading struct {
	id, name      string
	start         uint64
	cpu           time.Duration
	rss           int64
	read, written uint64
	hasIO         bool
}

type portableAppSampler struct {
	refresh    domain.RefreshSeconds
	ctx        context.Context
	off        domain.ResourceMask
	gpu        func(*domain.SystemPoint, bool) map[int32]float64
	scanner    processScanner
	prevAt     time.Time
	prev, next map[int32]processReading
	index      map[string]int
}

func (s *portableAppSampler) sample(now time.Time, p *domain.SystemPoint) *domain.AppResourceFrame {
	apps := s.off&domain.ActivityMonitor == 0
	var gpu map[int32]float64
	if s.gpu != nil {
		gpu = s.gpu(p, apps)
	}
	const available = domain.CPU | domain.Memory | domain.Disk
	if !apps || (s.off&available == available && len(gpu) == 0) {
		return nil
	}
	if s.next == nil {
		s.next = make(map[int32]processReading, 256)
	}
	clear(s.next)
	s.scanner.scan(s.ctx, s.off, s.next)
	frame := s.group(now, gpu)
	s.prev, s.next = s.next, s.prev
	s.prevAt = now
	return frame
}

func (s *portableAppSampler) group(now time.Time, gpu map[int32]float64) *domain.AppResourceFrame {
	if len(s.next) == 0 {
		return nil
	}
	intervalMS := now.UnixMilli() - s.prevAt.UnixMilli()
	if s.prevAt.IsZero() || intervalMS <= 0 || intervalMS > s.refresh.MaxGap().Milliseconds() {
		intervalMS = 0
	}
	if s.index == nil {
		s.index = make(map[string]int)
	}
	list := make([]domain.AppResource, 0, len(s.index)+16)
	clear(s.index)
	for pid, cur := range s.next {
		pct, hasGPU := gpu[pid]
		if !cur.hasIO && !hasGPU && s.off&(domain.CPU|domain.Memory) == domain.CPU|domain.Memory {
			continue
		}
		i, ok := s.index[cur.id]
		if !ok {
			i = len(list)
			s.index[cur.id] = i
			list = append(list, domain.AppResource{
				AppID: cur.id, Name: cur.name, ObservedMS: intervalMS,
				Omitted: domain.Network | domain.GPU | domain.Disk | (s.off & domain.AppMetrics),
			})
		}
		app := &list[i]
		app.Procs++
		if s.off&domain.Memory == 0 {
			app.IncludesRSS = true
			app.MemBytes += cur.rss
			app.MemPeakBytes = app.MemBytes
		}
		if hasGPU {
			app.Omitted &^= domain.GPU
			app.GPUPct += pct
			app.GPUMS = int64(math.Round(app.GPUPct * float64(intervalMS) / 100))
		}
		if cur.hasIO {
			app.Omitted &^= domain.Disk
			app.DiskReadTotal += int64(cur.read)
			app.DiskWriteTotal += int64(cur.written)
		}
		// PID reuse, exec and sleep must not turn lifetime counters into spikes.
		old, ok := s.prev[pid]
		if !ok || intervalMS == 0 || old.start != cur.start || old.id != cur.id {
			continue
		}
		if s.off&domain.CPU == 0 && cur.cpu >= old.cpu {
			delta := cur.cpu - old.cpu
			app.CPUMS += delta.Milliseconds()
			app.CPUPct += 100 * float64(delta) / float64(time.Duration(intervalMS)*time.Millisecond)
		}
		if cur.hasIO && old.hasIO {
			if cur.read >= old.read {
				app.DiskReadBytes += int64(cur.read - old.read)
			}
			if cur.written >= old.written {
				app.DiskWriteBytes += int64(cur.written - old.written)
			}
			app.DiskReadBPS = float64(app.DiskReadBytes) * 1000 / float64(intervalMS)
			app.DiskWriteBPS = float64(app.DiskWriteBytes) * 1000 / float64(intervalMS)
		}
	}
	return &domain.AppResourceFrame{AtMS: now.UnixMilli(), IntervalMS: intervalMS, Apps: list}
}
