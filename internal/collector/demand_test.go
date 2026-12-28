package collector

import (
	"context"
	"runtime"
	"testing"
	"time"

	"shihen/internal/domain"
)

func TestUsageWarmsProcessSampler(t *testing.T) {
	if runtime.GOOS != "darwin" && runtime.GOOS != "windows" && runtime.GOOS != "linux" {
		t.Skip("desktop sampler")
	}
	d := New(domain.HistorySettings{AppsOff: true, SystemOff: true, Refresh: 10})
	d.SetDemand(domain.CPU|domain.Memory, false)
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
	defer cancel()
	asked, ready := false, false
	err := d.runSystem(ctx, nil, func(e domain.Event) error {
		if e.System != nil && !asked {
			asked = true
			d.RequestUsage()
		}
		if f := e.AppResources; f != nil && len(f.Apps) > 0 && f.IntervalMS > 0 {
			ready = true
			cancel()
		}
		return nil
	})
	if err != nil || !ready {
		t.Fatal("cold CPU sample missed the detail deadline", err)
	}
}

func TestSamplingDemand(t *testing.T) {
	cfg := domain.HistorySettings{SystemOff: true, AppsOff: true}
	active := func(live domain.ResourceMask) domain.ResourceMask {
		return (domain.SystemMetrics | domain.ActivityMonitor) &^ samplingConfig(cfg, live).MonitorOff
	}
	if active(0) != 0 || active(domain.CPU) != domain.CPU {
		t.Fatal("background should only sample requested data")
	}
	cfg.SystemOff = false
	cfg.SystemOmit = domain.SystemMetrics &^ domain.Memory
	if active(domain.CPU) != domain.CPU|domain.Memory {
		t.Fatal("omitted recorded memory")
	}
	cfg.AppsOff = false
	cfg.AppsOmit = domain.AppMetrics &^ domain.Network
	if active(0) != domain.ActivityMonitor|domain.Memory|domain.Network {
		t.Fatal("omitted per-app traffic")
	}
	cfg.MonitorOff = domain.Network | domain.GPU
	if active(domain.GPU) != domain.Memory {
		t.Fatal("display demand overrode disabled monitors")
	}
}
