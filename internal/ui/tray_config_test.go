package ui

import (
	"runtime"
	"slices"
	"testing"

	"shihen/internal/domain"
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
