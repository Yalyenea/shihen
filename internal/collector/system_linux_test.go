//go:build linux && !android

package collector

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"shihen/internal/domain"
)

func TestMemoryPSI(t *testing.T) {
	for input, want := range map[string]float64{
		"some avg10=0.00 avg60=8.3 total=10":         0,
		"full avg10=0.12\nsome avg10=3.40 avg60=2.5": 3.4,
	} {
		if got := memoryPSI(input); got == nil || *got != want {
			t.Fatalf("unexpected some avg10 for %q", input)
		}
	}
	for _, input := range []string{"", "full avg10=0", "some avg10=NaN", "some avg10=101"} {
		if memoryPSI(input) != nil {
			t.Fatalf("unexpected pressure for %q", input)
		}
	}
}

func TestLinuxGPUAndThermal(t *testing.T) {
	root := t.TempDir()
	write := func(name, value string) {
		t.Helper()
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(value+"\n"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("card1/device/gpu_busy_percent", "42")
	write("card1/device/mem_info_vram_used", "1024")
	write("card1-eDP-1/device/mem_info_vram_used", "1024")
	write("card2/device/gpu_busy_percent", "55")
	write("card2/device/mem_info_vram_used", "2048")
	write("card3/device/gpu_busy_percent", "101")
	var p domain.SystemPoint
	linuxGPU(&p, root)
	if p.GPUPct == nil || *p.GPUPct != 55 || p.GPUMemUsed == nil || *p.GPUMemUsed != 3072 {
		t.Fatalf("multi GPU: %+v", p)
	}
	write("thermal_zone0/temp", "70000")
	if linuxThermal(root) != nil {
		t.Fatal("inferred thermal state without a trip point")
	}
	write("thermal_zone0/trip_point_0_type", "passive")
	write("thermal_zone0/trip_point_0_temp", "80000")
	write("thermal_zone0/trip_point_1_type", "critical")
	write("thermal_zone0/trip_point_1_temp", "90000")
	for temp, want := range map[string]string{"70000": "nominal", "80000": "fair", "92000": "critical"} {
		write("thermal_zone0/temp", temp)
		if got := linuxThermal(root); got == nil || *got != want {
			t.Fatalf("unexpected thermal state for %s", temp)
		}
	}
}

func TestDRMClientCounters(t *testing.T) {
	path := filepath.Join(t.TempDir(), "fdinfo")
	header := "drm-pdev:\t0000:05:00.0\ndrm-client-id:\t18\ndrm-engine-gfx:\t"
	write := func(ns string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(header+ns+" ns\n"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	now := time.Now()
	s := drmSampler{lastScan: now, fds: []drmDescriptor{{42, path}, {42, path}, {43, path}}}
	write("100000")
	if s.sample(t.Context(), now) != nil {
		t.Fatal("first sample has no baseline")
	}
	write("500100000")
	if got := s.sample(t.Context(), now.Add(2*time.Second)); len(got) != 1 || got[42] != 25 {
		t.Fatalf("shared descriptor counted twice: %v", got)
	}
	write("0")
	if got := s.sample(t.Context(), now.Add(4*time.Second)); len(got) != 0 {
		t.Fatalf("counter reset produced utilization: %v", got)
	}
}

func TestLinuxBatteryTime(t *testing.T) {
	data := map[string]string{"time_to_empty_avg": "7200", "power_now": "20", "current_now": "10"}
	read := func(k string) string { return data[k] }
	if got := linuxBatteryMinutes(read, "Discharging", "energy", 30, 50); got == nil || *got != 120 {
		t.Fatal("missing driver estimate")
	}
	delete(data, "time_to_empty_avg")
	if got := linuxBatteryMinutes(read, "Discharging", "energy", 30, 50); got == nil || *got != 90 {
		t.Fatal("incorrect discharge estimate")
	}
	if got := linuxBatteryMinutes(read, "Charging", "charge", 30, 50); got == nil || *got != 120 {
		t.Fatal("incorrect charge estimate")
	}
	if linuxBatteryMinutes(read, "Charging", "capacity", 30, 50) != nil {
		t.Fatal("cannot infer duration from percentage")
	}
}
