package collector

import (
	"context"
	"math"
	"runtime"
	"time"

	"github.com/shirou/gopsutil/v4/cpu"
	"github.com/shirou/gopsutil/v4/disk"
	"github.com/shirou/gopsutil/v4/load"
	"github.com/shirou/gopsutil/v4/mem"
	"shihen/internal/domain"
)

type counters map[string][2]uint64
type baseline struct {
	refresh   domain.RefreshSeconds
	at        time.Time
	cpu       *cpu.TimesStat
	disk, net counters
}

func rates(prev, next counters, seconds, maxSeconds float64) (*float64, *float64) {
	if seconds <= 0 || seconds > maxSeconds {
		return nil, nil
	}
	var a, b float64
	valid := false
	for id, v := range next {
		p, ok := prev[id]
		if !ok || v[0] < p[0] || v[1] < p[1] {
			continue
		}
		a += float64(v[0]-p[0]) / seconds
		b += float64(v[1]-p[1]) / seconds
		valid = true
	}
	if !valid {
		return nil, nil
	}
	return &a, &b
}

func cpuPercent(p, n *cpu.TimesStat) *float64 {
	tot, _, _ := cpuBreakdown(p, n)
	return tot
}

func cpuBreakdown(p, n *cpu.TimesStat) (totalPct, userPct, sysPct *float64) {
	if p == nil || n == nil {
		return nil, nil, nil
	}
	user := (n.User - p.User) + (n.Nice - p.Nice)
	sys := (n.System - p.System) + (n.Irq - p.Irq) + (n.Softirq - p.Softirq) + (n.Steal - p.Steal)
	idle := (n.Idle - p.Idle) + (n.Iowait - p.Iowait)
	active := user + sys
	total := active + idle
	if user < 0 || sys < 0 || idle < 0 || total <= 0 {
		return nil, nil, nil
	}
	return new(100 * active / total), new(100 * user / total), new(100 * sys / total)
}

func (prev *baseline) sample(off domain.ResourceMask) domain.SystemPoint {
	now := time.Now()
	p := domain.SystemPoint{AtMS: now.UnixMilli(), Refresh: prev.refresh}
	next := baseline{at: now, refresh: prev.refresh}
	gap := prev.refresh.MaxGap()
	seconds := now.Sub(prev.at).Seconds()
	if now.UnixMilli()-prev.at.UnixMilli() > gap.Milliseconds() {
		seconds = 0
	}
	if off&domain.CPU == 0 {
		p.CPUCores = runtime.NumCPU()
		next.cpu = cpuTimes()
		if seconds > 0 && seconds <= gap.Seconds() {
			p.CPUPct, p.CPUUserPct, p.CPUSysPct = cpuBreakdown(prev.cpu, next.cpu)
		}
		if a, err := load.Avg(); err == nil {
			p.Load1 = &a.Load1
		}
	}
	if off&domain.Memory == 0 {
		memoryStats(&p)
		if m, err := mem.SwapMemory(); err == nil {
			p.SwapTotal, p.SwapUsed = new(int64(m.Total)), new(int64(m.Used))
		}
	}
	if off&domain.Disk == 0 {
		diskSpace(&p)
		if drives, err := disk.IOCounters(); err == nil {
			next.disk = make(counters)
			for id, d := range drives {
				if wholeDisk(id) {
					next.disk[id] = [2]uint64{d.ReadBytes, d.WriteBytes}
				}
			}
		}
		p.ReadBPS, p.WriteBPS = rates(prev.disk, next.disk, seconds, gap.Seconds())
	}
	if off&domain.Network == 0 {
		next.net = network()
		p.RxBPS, p.TxBPS = rates(prev.net, next.net, seconds, gap.Seconds())
	}
	if (domain.Thermal|domain.Power)&^off != 0 {
		power(&p, off)
	}
	*prev = next
	return p
}

func percent(value, total float64) *float64 {
	if value < 0 || total <= 0 || value > total || math.IsNaN(value+total) || math.IsInf(value+total, 0) {
		return nil
	}
	return new(100 * value / total)
}

type appSampler interface {
	sample(now time.Time, p *domain.SystemPoint) *domain.AppResourceFrame
}

type configurableAppSampler interface {
	configure(ctx context.Context, cfg domain.HistorySettings, visible bool)
}

func startAppSampler(ctx context.Context, cfg domain.HistorySettings, visible bool) (appSampler, context.Context, context.CancelFunc) {
	child, stop := context.WithCancel(ctx)
	s := newAppSampler(child, cfg)
	if c, ok := s.(configurableAppSampler); ok {
		c.configure(child, cfg, visible)
	}
	return s, child, stop
}

// Keep foreground-session tracking independent of process resource sampling.
// GPU usage is read by the process sampler even when only system data is needed.
func samplingConfig(cfg domain.HistorySettings, live domain.ResourceMask) domain.HistorySettings {
	need := live & domain.SystemMetrics
	if !cfg.SystemOff {
		need |= domain.SystemMetrics &^ cfg.SystemOmit
	}
	var apps domain.ResourceMask
	if cfg.MonitorOff&domain.ActivityMonitor == 0 {
		if !cfg.AppsOff {
			apps = domain.AppMetrics &^ cfg.AppsOmit
		}
		if live&domain.ActivityMonitor != 0 {
			apps |= live & domain.AppMetrics
		}
	}
	if apps&^cfg.MonitorOff == 0 {
		cfg.MonitorOff |= domain.ActivityMonitor
	}
	cfg.MonitorOff |= domain.SystemMetrics &^ (need | apps)
	return cfg
}

func (d *desktop) runSystem(ctx context.Context, _ []domain.Cursor, emit func(domain.Event) error) error {
	h := health{}
	var prev baseline
	var usageIdle <-chan time.Time
	config := func() domain.HistorySettings {
		live := domain.ResourceMask(d.live.Load())
		if usageIdle != nil {
			live |= domain.ActivityMonitor | domain.CPU | domain.Memory
		}
		return samplingConfig(*d.config.Load(), live)
	}
	cfg := config()
	tick := time.NewTicker(cfg.Refresh.Duration())
	defer tick.Stop()
	var apps appSampler
	var appCtx context.Context
	var stop context.CancelFunc
	defer func() {
		if stop != nil {
			stop()
		}
	}()
	var last domain.ResourceMask
	for ctx.Err() == nil {
		off := cfg.MonitorOff
		refreshChanged := prev.refresh.Seconds() != cfg.Refresh.Seconds()
		// The sampler owns nettop. Cancel it even when all metrics are off.
		if stop != nil && ((last^off)&(domain.AppMetrics|domain.ActivityMonitor) != 0 || refreshChanged) {
			stop()
			apps, appCtx, stop = nil, nil, nil
		}
		if stop == nil && (off&domain.GPU == 0 || off&domain.ActivityMonitor == 0 && off&domain.AppMetrics != domain.AppMetrics) {
			apps, appCtx, stop = startAppSampler(ctx, cfg, d.visible.Load())
		} else if c, ok := apps.(configurableAppSampler); ok {
			c.configure(appCtx, cfg, d.visible.Load())
		}
		last = off
		var prime <-chan time.Time
		if off&domain.SystemMetrics != domain.SystemMetrics {
			prev.refresh = cfg.Refresh
			p := prev.sample(off)
			var frame *domain.AppResourceFrame
			if apps != nil {
				frame = apps.sample(prev.at, &p)
				// CPU needs two observations, even at the 5s and 10s cadences.
				if frame != nil && frame.IntervalMS == 0 && off&domain.CPU == 0 && cfg.Refresh.Duration() > time.Second {
					prime = time.After(time.Second)
				}
			}
			state := domain.Active
			if (off&domain.CPU == 0 && prev.cpu == nil) || (off&domain.Memory == 0 && p.MemTotal == nil) || (off&domain.Disk == 0 && p.DiskTotal == nil) {
				state = domain.Error
			}
			if err := h.report(emit, status("sys_metrics", "system", state)); err != nil {
				return err
			}
			if err := emit(domain.Event{System: &p}); err != nil {
				return err
			}
			if frame != nil {
				if err := emit(domain.Event{AppResources: frame}); err != nil {
					return err
				}
			}
		} else {
			prev = baseline{}
			tick.Stop()
		}
	wait:
		for {
			select {
			case <-ctx.Done():
				return nil
			case <-d.visChanged:
				if c, ok := apps.(configurableAppSampler); ok {
					c.configure(appCtx, cfg, d.visible.Load())
				}
				continue
			case <-d.usage:
				// Cover the longest supported viewer interval (10s) plus transit.
				usageIdle = time.After(12 * time.Second)
			case <-usageIdle:
				usageIdle = nil
			case <-d.changed:
			case <-prime:
				tick.Reset(cfg.Refresh.Duration())
				break wait
			case <-tick.C:
				break wait
			}
			if next := config(); cfg != next {
				cfg = next
				tick.Reset(cfg.Refresh.Duration())
				break wait
			}
		}
	}
	return nil
}
