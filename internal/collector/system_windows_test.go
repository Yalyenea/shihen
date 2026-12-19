package collector

import (
	"testing"

	"shihen/internal/domain"
)

func checkDiskSpace(t *testing.T, p domain.SystemPoint) {
	t.Helper()
	if *p.DiskTotal <= 0 || *p.DiskUsed < 0 || *p.DiskUsed > *p.DiskTotal {
		t.Fatalf("invalid disk usage %d/%d", *p.DiskUsed, *p.DiskTotal)
	}
}

func TestWindowsMemoryStats(t *testing.T) {
	var p domain.SystemPoint
	memoryStats(&p)
	if p.MemTotal == nil || p.MemUsed == nil || p.MemCached == nil || p.MemPressure == nil {
		t.Fatal("missing Windows memory counters")
	}
	if *p.MemUsed > *p.MemTotal || *p.MemCached > *p.MemTotal || *p.MemCached < 0 {
		t.Fatalf("invalid total=%d used=%d cache=%d", *p.MemTotal, *p.MemUsed, *p.MemCached)
	}
	t.Logf("total=%d used=%d cache=%d pressure=%s", *p.MemTotal, *p.MemUsed, *p.MemCached, *p.MemPressure)
}

func TestWindowsPowerStatus(t *testing.T) {
	var vm, laptop domain.SystemPoint
	systemPowerStatus{ac: 1, flags: 128, percent: 255, remaining: ^uint32(0)}.apply(&vm)
	if vm.OnAC == nil || !*vm.OnAC || vm.BatteryPct != nil || vm.Charging != nil || vm.BatteryMin != nil {
		t.Fatal("unexpected battery on a system without one")
	}
	systemPowerStatus{ac: 0, flags: 1, percent: 72, remaining: 7200, saver: 1}.apply(&laptop)
	if *laptop.OnAC || *laptop.Charging || *laptop.BatteryPct != 72 || *laptop.BatteryMin != 120 || !*laptop.LowPower {
		t.Fatal("incorrect battery reading")
	}
}
