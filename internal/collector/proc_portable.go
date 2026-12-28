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
	parent        int32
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
	s.scanner.scan(s.ctx, s.off, s.next, s.prev)
	frame := s.group(now, gpu)
	s.prev, s.next = s.next, s.prev
	s.prevAt = now
	return frame
}

func (s *portableAppSampler) group(now time.Time, gpu map[int32]float64) *domain.AppResourceFrame {
	if len(s.next) == 0 {
		return nil
	}
	intervalMS := now.Sub(s.prevAt).Milliseconds()
	wallMS := now.UnixMilli() - s.prevAt.UnixMilli()
	if s.prevAt.IsZero() || intervalMS <= 0 || intervalMS > s.refresh.MaxGap().Milliseconds() || wallMS <= 0 || wallMS > s.refresh.MaxGap().Milliseconds() {
		intervalMS = 0
	}
	if s.index == nil {
		s.index = make(map[string]int)
	}
	groups := newProcessGroups(s.index, len(s.next))
	for pid, cur := range s.next {
		pct, hasGPU := gpu[pid]
		if !cur.hasIO && !hasGPU && s.off&(domain.CPU|domain.Memory) == domain.CPU|domain.Memory {
			continue
		}
		proc := domain.AppResource{Name: cur.name, ObservedMS: intervalMS, Omitted: domain.Network | domain.GPU | domain.Disk | (s.off & domain.AppMetrics)}
		if s.off&domain.Memory == 0 {
			proc.IncludesRSS = true
			proc.MemBytes = cur.rss
		}
		if hasGPU {
			proc.Omitted &^= domain.GPU
			proc.GPUPct = pct
		}
		if cur.hasIO {
			proc.Omitted &^= domain.Disk
			proc.DiskReadTotal += int64(cur.read)
			proc.DiskWriteTotal += int64(cur.written)
		}
		// PID reuse, exec and sleep must not turn lifetime counters into spikes.
		old, ok := s.prev[pid]
		if ok && intervalMS > 0 && old.start == cur.start && old.id == cur.id {
			if s.off&domain.CPU == 0 && cur.cpu >= old.cpu {
				delta := cur.cpu - old.cpu
				proc.CPUMS += delta.Milliseconds()
				proc.CPUPct += 100 * float64(delta) / float64(time.Duration(intervalMS)*time.Millisecond)
			}
			if cur.hasIO && old.hasIO {
				if cur.read >= old.read {
					proc.DiskReadBytes += int64(cur.read - old.read)
				}
				if cur.written >= old.written {
					proc.DiskWriteBytes += int64(cur.written - old.written)
				}
				proc.DiskReadBPS = float64(proc.DiskReadBytes) * 1000 / float64(intervalMS)
				proc.DiskWriteBPS = float64(proc.DiskWriteBytes) * 1000 / float64(intervalMS)
			}
		}
		groups.add(cur.id, cur.name, pid, cur.parent, proc).Started = cur.start
	}
	for i := range groups.apps {
		app := &groups.apps[i]
		app.GPUMS = int64(math.Round(app.GPUPct * float64(intervalMS) / 100))
	}
	return &domain.AppResourceFrame{AtMS: now.UnixMilli(), IntervalMS: intervalMS, Apps: groups.apps}
}
