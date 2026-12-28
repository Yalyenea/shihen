package collector

import (
	"context"
	"sync/atomic"
	"time"

	"shihen/internal/domain"
)

type source struct {
	id  string
	run func(context.Context, []domain.Cursor, func(domain.Event) error) error
}

func (s source) ID() string { return s.id }
func (s source) Run(ctx context.Context, resume []domain.Cursor, emit func(domain.Event) error) error {
	if ctx.Err() != nil {
		return nil
	}
	return s.run(ctx, resume, emit)
}

type desktop struct {
	paused     atomic.Uint32
	visible    atomic.Bool
	live       atomic.Uint32
	config     atomic.Pointer[domain.HistorySettings]
	changed    chan struct{}
	visChanged chan struct{}
	usage      chan struct{}
}

func New(cfg domain.HistorySettings) *desktop {
	d := &desktop{changed: make(chan struct{}, 1), visChanged: make(chan struct{}, 1), usage: make(chan struct{}, 1)}
	d.visible.Store(true)
	d.live.Store(uint32(domain.SystemMetrics | domain.ActivityMonitor))
	d.config.Store(&cfg)
	return d
}

// RequestUsage keeps the process sampler warm between authorized detail reads.
// It does not subscribe the viewer to future snapshots.
func (d *desktop) RequestUsage() {
	select {
	case d.usage <- struct{}{}:
	default:
	}
}

// SetDemand reports live readings needed in addition to recorded history.
// Background sampling can relax auxiliary probes like /bin/ps and nettop.
func (d *desktop) SetDemand(live domain.ResourceMask, visible bool) {
	if d.live.Swap(uint32(live)) != uint32(live) {
		select {
		case d.changed <- struct{}{}:
		default:
		}
	}
	if d.visible.Swap(visible) != visible {
		select {
		case d.visChanged <- struct{}{}:
		default:
		}
	}
}

func (d *desktop) SetMonitoring(cfg domain.HistorySettings) {
	prev := d.config.Swap(&cfg)
	changed := prev.MonitorOff ^ cfg.MonitorOff
	if changed&(domain.SystemMetrics|domain.ActivityMonitor) != 0 ||
		prev.Refresh.Seconds() != cfg.Refresh.Seconds() ||
		prev.SystemOff != cfg.SystemOff || prev.SystemOmit != cfg.SystemOmit ||
		prev.AppsOff != cfg.AppsOff ||
		(prev.AppsOmit^cfg.AppsOmit)&domain.AppMetrics != 0 {
		select {
		case d.changed <- struct{}{}:
		default:
		}
	}
}

func (d *desktop) disabled() domain.ResourceMask { return d.config.Load().MonitorOff }

func (d *desktop) Sources() []domain.Collector {
	return []domain.Collector{
		source{"app_usage", d.runApp},
		source{"key_stats", d.runKeys},
		source{"sys_metrics", d.runSystem},
		newAI("codex"), newAI("claude"), newOpenCode(), newAI("qoder"), newAI("qoder-cn"), newAI("pi"), newAI("agy"), newDevin(),
		newAI("kimi"), newAI("qwen"), newAI("omp"), newHermes(), newCopilot(), newCline(), newKilo(), newAmp(),
	}
}

func status(source, cap string, state domain.State) domain.Status {
	return domain.Status{Source: source, Capability: cap, State: state}
}

type health map[string]domain.Status

func (h health) report(emit func(domain.Event) error, s domain.Status) error {
	prior := h[s.Capability]
	s.CheckedMS = time.Now().UnixMilli()
	s.LastOKMS = prior.LastOKMS
	if s.State == domain.Active {
		s.LastOKMS = s.CheckedMS
	}
	h[s.Capability] = s
	if prior.State == s.State && prior.Detail == s.Detail {
		return nil
	}
	return emit(domain.Event{Status: &s})
}

func waitStatus(ctx context.Context, emit func(domain.Event) error, s domain.Status) error {
	if err := (health{}).report(emit, s); err != nil {
		return err
	}
	<-ctx.Done()
	return nil
}

func poll(ctx context.Context, interval time.Duration, sample func() error) error {
	tick := time.NewTicker(interval)
	defer tick.Stop()
	for ctx.Err() == nil {
		if err := sample(); err != nil {
			return err
		}
		select {
		case <-ctx.Done():
			return nil
		case <-tick.C:
		}
	}
	return nil
}
