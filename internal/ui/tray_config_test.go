package ui

import (
	"runtime"
	"slices"
	"testing"

	"shihen/internal/domain"
	"shihen/internal/remote"
)

func TestDesktopTrayText(t *testing.T) {
	snap := sampleSnapshot(0)
	cfg := DefaultTrayConfig()
	title, tip := DesktopTrayText("Shihen", snap, cfg)
	if title != "CPU 21%  MEM 50%" || tip != "Shihen\nCPU 21%\nMEM 50%" {
		t.Fatal(title, tip)
	}
	cfg.Style = TrayStyleCompact
	cfg.HideLabels = true
	title, tip = DesktopTrayText("Shihen", snap, cfg.Visible(domain.CPU))
	if title != "50%" || tip != "Shihen\n50%" {
		t.Fatal(title, tip)
	}
	for _, c := range []TrayConfig{cfg.Visible(domain.SystemMetrics), {Style: TrayStyleIconOnly, ShowCPU: true}} {
		if title, tip := DesktopTrayText("Shihen", snap, c); title != "" || tip != "Shihen" {
			t.Fatal(title, tip)
		}
	}
}

func TestTemperaturesAreOptional(t *testing.T) {
	snap := sampleSnapshot(0)
	snap.Temperatures = domain.Temperatures{CPU: 54.2, GPU: 44.8}
	cfg := TrayConfig{Style: TrayStyleCompact, QuickTemperatures: true, ShowTemperatures: true}
	if got := FormatTrayTitleWithConfig(snap, cfg); got != "" {
		t.Fatal(got)
	}
	cfg.TrayTemperatures = true
	if got := FormatTrayTitleWithConfig(snap, cfg); got != "CPU 54°C  GPU 45°C" {
		t.Fatal(got)
	}
	if got := FormatTrayTitleWithConfig(snap, cfg.Visible(domain.Thermal)); got != "" {
		t.Fatal(got)
	}
	if cfg.LiveMetrics(false, nil)&domain.Thermal == 0 {
		t.Fatal("no tray sensor demand")
	}
}

func TestTrayDemand(t *testing.T) {
	cfg := DefaultTrayConfig()
	cfg.HideDevices, cfg.HideRanking, cfg.HideQuickUsage = true, true, true
	cfg.QuickHidden = domain.AppMetrics | domain.ActivityMonitor | domain.AIMonitor
	if live := cfg.LiveMetrics(false, nil); live != domain.CPU|domain.Memory {
		t.Fatal("collapsed tray requested extra metrics", live)
	}
	cfg.HideDevices = false
	if live := cfg.LiveMetrics(true, nil); live != domain.CPU|domain.Memory|domain.Power {
		t.Fatal("battery must be sampled for the open panel", live)
	}
	peers := []remote.Device{{ID: "desk"}}
	if live := cfg.LiveMetrics(true, peers); live&domain.GPU == 0 {
		t.Fatal("combined GPU needs a local sample")
	}
	cfg.HiddenRows = []string{remote.TotalID}
	if live := cfg.LiveMetrics(true, peers); live&domain.GPU != 0 {
		t.Fatal("remote GPU alone does not require a local sample")
	}
	if q := cfg.TrayQuery(true, 0); q != (domain.TrayQuery{}) {
		t.Fatal("hidden summaries still queried", q)
	}
	cfg.ShowAI = true
	if !cfg.TrayQuery(false, 0).Quotas || cfg.TrayQuery(true, domain.AIMonitor).Quotas {
		t.Fatal("collapsed quota ignored the monitor preference")
	}
}

func TestTrayUsageColors(t *testing.T) {
	snap := sampleSnapshot(0)
	pt := &snap.Recent[len(snap.Recent)-1]
	pt.MemPressure = new("warning")
	pt.CPUPct, pt.GPUPct = new(49.4), new(79.5)
	cfg := TrayConfig{Style: TrayStyleStacked, HideLabels: true, ShowCPU: true, ShowMem: true, ShowGPU: true, ShowAI: true, ShowNet: true}
	cols := BuildTrayColumns(snap, cfg)
	if cols[0].Top.color != trayLow || cols[0].Bot.color != trayMedium || cols[1].Top.color != trayHigh {
		t.Fatalf("expected green 49%%, yellow 50%% and red 80%%: %+v", cols)
	}
	if cols[1].Bot.color.IsSet() || cols[2].Top.color.IsSet() {
		t.Fatal("remaining quota and rates should use the foreground")
	}
	cfg.Style = TrayStyleCompact
	pt.CPUPct, pt.GPUPct = nil, new(79.4)
	cols = BuildTrayColumns(snap, cfg)
	if cols[0].Top.color.IsSet() || cols[2].Top.color != trayMedium || cols[2].Bot.Value != "" {
		t.Fatalf("expected neutral placeholder and yellow 79%% on one line: %+v", cols)
	}
}

func TestTrayMacMemoryPressure(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("macOS memory pressure")
	}
	snap := sampleSnapshot(0)
	pt := &snap.Recent[len(snap.Recent)-1]
	pt.MemUsed, pt.MemTotal = new(int64(94)), new(int64(100))
	for _, style := range []string{TrayStyleStacked, TrayStyleCompact} {
		cfg := TrayConfig{Style: style, HideLabels: true, ShowMem: true}
		pt.MemPressure = new("normal")
		normal := BuildTrayColumns(snap, cfg)
		pt.MemPressure = new("critical")
		critical := BuildTrayColumns(snap, cfg)
		if normal[0].Top.Value != "94%" || normal[0].Top.color != trayLow || critical[0].Top.color != trayHigh || slices.Equal(normal, critical) {
			t.Fatalf("%s: pressure change at 94%% should redraw green to red", style)
		}
		pt.MemPressure = nil
		if BuildTrayColumns(snap, cfg)[0].Top.color.IsSet() {
			t.Fatal("unknown pressure should stay neutral")
		}
	}
}
