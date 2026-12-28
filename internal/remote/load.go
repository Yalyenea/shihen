package remote

import (
	"context"
	"time"

	"shihen/internal/domain"
)

type LoadNotice struct {
	Device  Device
	Metric  domain.ResourceMask
	Percent float64
	Usage   Usage
}
type loadHandler func(context.Context, LoadNotice)

const HighDuration = time.Minute
const HighPercent = 90

type streak struct {
	start, last time.Time
	sent, dip   bool
	dismiss     context.CancelFunc
}

func (s *streak) clearNotice() {
	if s.dismiss != nil {
		s.dismiss()
		s.dismiss = nil
	}
}

func (s *streak) reset() {
	s.clearNotice()
	*s = streak{}
}

func (s *streak) check(now time.Time, pct float64, gap time.Duration) bool {
	if s.last.IsZero() || !now.After(s.last) || now.Sub(s.last) > gap {
		s.reset()
		s.start = now
	}
	if pct < HighPercent {
		if s.sent && !s.dip && pct >= HighPercent-2 {
			s.dip = true
			s.last = now
			return false
		}
		s.reset()
		return false
	}
	s.dip = false
	s.last = now
	if !s.sent && now.Sub(s.start) >= HighDuration {
		s.sent = true
		return true
	}
	return false
}

// BeginUsageView acknowledges only this device. The live view already has
// its own detail stream, so a threshold crossing need not open a second one.
func (m *Monitor) BeginUsageView(id string) func() {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.usageViews == nil {
		m.usageViews = make(map[string]int)
	}
	m.usageViews[id]++
	if c := m.active[id]; c != nil {
		c.cpu.clearNotice()
		c.memory.clearNotice()
	}
	return func() {
		m.mu.Lock()
		if m.usageViews[id] <= 1 {
			delete(m.usageViews, id)
		} else {
			m.usageViews[id]--
		}
		m.mu.Unlock()
	}
}

func (m *Monitor) SetLoadHandler(refresh domain.RefreshSeconds, notify func(context.Context, LoadNotice)) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.onLoad = notify
	m.setRefreshLocked(refresh)
	m.syncLocked()
}

func (m *Monitor) backgroundLocked() bool {
	if m.onLoad != nil {
		for _, d := range m.cfg.Devices {
			if d.Alert && !d.Paused {
				return true
			}
		}
	}
	return false
}

func (m *Monitor) checkLoadLocked(c *connection, d Device, p domain.SystemPoint, now time.Time) {
	if m.onLoad == nil || !d.Alert {
		return
	}
	if m.duplicateLocked(c, now) {
		c.cpu.reset()
		c.memory.reset()
		return
	}
	cpu, mem := 0., 0.
	if p.CPUPct != nil {
		cpu = *p.CPUPct
	}
	if p.MemUsed != nil && p.MemTotal != nil && *p.MemTotal > 0 {
		mem = 100 * float64(*p.MemUsed) / float64(*p.MemTotal)
	}
	type delivery struct {
		ctx    context.Context
		notice LoadNotice
	}
	var notices []delivery
	check := func(s *streak, metric domain.ResourceMask, pct float64) {
		if !s.check(now, pct, p.Refresh.MaxGap()) || m.usageViews[d.ID] > 0 {
			return
		}
		ctx, dismiss := context.WithCancel(c.ctx)
		s.dismiss = dismiss
		notices = append(notices, delivery{ctx, LoadNotice{Device: d, Metric: metric, Percent: pct}})
	}
	check(&c.cpu, domain.CPU, cpu)
	check(&c.memory, domain.Memory, mem)
	if len(notices) == 0 {
		return
	}
	notify := m.onLoad
	m.wg.Add(1)
	go func() {
		defer m.wg.Done()
		ctx, cancel := context.WithTimeout(c.ctx, 8*time.Second)
		defer cancel()
		for _, d := range notices {
			defer context.AfterFunc(d.ctx, func() {
				for _, pending := range notices {
					if pending.ctx.Err() == nil {
						return
					}
				}
				cancel()
			})()
		}
		var usage Usage
		// Aggregate readings are still useful when the peer declined details.
		_ = m.Inspect(ctx, d.ID, func(u Usage) bool { usage = u; return false })
		for _, pending := range notices {
			if pending.ctx.Err() == nil {
				pending.notice.Usage = usage
				notify(pending.ctx, pending.notice)
			}
		}
	}()
}
