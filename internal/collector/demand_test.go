package collector

import (
	"testing"

	"shihen/internal/domain"
)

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
