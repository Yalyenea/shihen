package ui

import (
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"shihen/internal/domain"
	"shihen/internal/locales"

	"github.com/egoist/mygo/ui"
)

func TestTraySettingsRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "tray.json")
	if err := os.WriteFile(path, []byte(`{"style":"stacked","show_cpu":true,"show_mem":true}`), 0600); err != nil {
		t.Fatal(err)
	}
	cfg := LoadTrayConfig(path)
	if !reflect.DeepEqual(cfg, DefaultTrayConfig()) {
		t.Fatalf("old preferences: %+v", cfg)
	}
	st := &appState{windowState: newWindowState(nil, cfg, func(c TrayConfig) { cfg = c }, HostActions{})}
	tt := ui.NewTester(func() { menuBarSettings(st) }, 430, 780)
	defer tt.Close()
	tt.SetLocale("zh-Hans")
	tt.Frame()
	if runtime.GOOS != "darwin" {
		st.snap.Set(sampleSnapshot(0))
		tt.Frame()
		if !tt.HasText("悬停提示") || !tt.HasText("Shihen\nCPU 21%\nMEM 50%") || tt.HasText("面板文字") != (runtime.GOOS == "linux") {
			t.Fatal(tt.Texts())
		}
	}
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(label, err, tt.Texts())
		}
	}
	click("其他内容 · Agent 内存")
	if !cfg.QuickAgentMemory || cfg.TrayAgentMemory {
		t.Fatal(cfg)
	}
	click(locales.MetricLabel(locales.QuickAgentMemory()))
	if !cfg.QuickAgentMemory || !cfg.TrayAgentMemory {
		t.Fatal(cfg)
	}
	click("显示多机")
	if !cfg.HideDevices {
		t.Fatal("device visibility did not change")
	}
	click("调整顺序")
	click("上移 · 内存")
	click("速览默认排行 · GPU")
	click("速览收起时显示 · 3")
	if cfg.Rows != 3 || cfg.RankBy != domain.GPU || cfg.Order[0] != domain.Memory || cfg.Order[1] != domain.CPU {
		t.Fatal(cfg)
	}
	st.recording.Set(domain.HistorySettings{MonitorOff: domain.GPU})
	tt.Frame()
	if !tt.HasText("暂按 内存 排序") || cfg.RankBy != domain.GPU {
		t.Fatal(tt.Texts(), cfg)
	}
	st.recording.Set(domain.HistorySettings{})
	tt.Frame()
	if tt.HasText("暂按") || cfg.RankBy != domain.GPU {
		t.Fatal(tt.Texts(), cfg)
	}
	if err := SaveTrayConfig(path, cfg); err != nil {
		t.Fatal(err)
	}
	if got := LoadTrayConfig(path); !reflect.DeepEqual(got, cfg) {
		t.Fatal(got, cfg)
	}
	click("恢复默认顺序")
	if cfg.Order != (trayOrder{}) || cfg.Rows != 3 || cfg.RankBy != domain.GPU {
		t.Fatal("reset changed other settings", cfg)
	}
}

func TestCustomTrayMetrics(t *testing.T) {
	snap := sampleSnapshot(0)
	cfg := TrayConfig{Style: TrayStyleStacked, ShowCPU: true, ShowGPU: true, ShowMem: true, ShowNet: true, ShowDisk: true, ShowAI: true,
		Order: trayOrder{domain.GPU, domain.Disk, domain.AIMonitor, domain.Memory, domain.Network, domain.CPU}, RankBy: domain.Memory, Rows: 3}
	cols := BuildTrayColumns(snap, cfg)
	if len(cols) != 5 || cols[0].Top.Label != "GPU" || cols[0].Bot.Value != "" || cols[1].Top.Label != "R" || cols[2].Top.Label != "AI" || cols[2].Bot.Label != "MEM" || cols[3].Top.Label != "↑" || cols[4].Top.Label != "CPU" {
		t.Fatal(cols)
	}
	cfg.Style = TrayStyleCompact
	if got := FormatTrayTitleWithConfig(snap, cfg); !strings.HasPrefix(got, "GPU ") || !strings.HasSuffix(got, "CPU 21%") || strings.Index(got, "AI ") > strings.Index(got, "MEM ") {
		t.Fatal(got)
	}
	cfg.HideLabels = true
	if !strings.HasPrefix(FormatTrayTitleWithConfig(snap, cfg), "15%") {
		t.Fatal("hidden labels changed order")
	}
	snap.LiveApps = []domain.AppResource{
		{AppID: "a", Name: "A", MemBytes: 4 << 20, GPUPct: 1},
		{AppID: "b", Name: "B", MemBytes: 3 << 20, GPUPct: 2},
		{AppID: "c", Name: "C", MemBytes: 2 << 20, GPUPct: 3},
		{AppID: "d", Name: "D", MemBytes: 1 << 20, GPUPct: 4},
	}
	for _, off := range []domain.ResourceMask{0, domain.Memory} {
		panel := ui.NewTester(Flyout(ui.NewSignal(snap), off, cfg, nil, nil, nil, nil), 348, 560)
		panel.SetLocale("zh-Hans")
		panel.Frame()
		if panel.HasExactText("A") != (off == 0) || panel.HasExactText("D") != (off != 0) {
			t.Fatal(off, panel.Texts())
		}
		if err := panel.Click("速览:占用"); err != nil || !panel.HasExactText("A") || !panel.HasExactText("D") {
			t.Fatal(off, err, panel.Texts())
		}
		if err := panel.Click("速览:占用"); err != nil || panel.HasExactText("D") != (off != 0) {
			t.Fatal(off, err, panel.Texts())
		}
		panel.Close()
	}
}

func TestTrayTokenSettings(t *testing.T) {
	for _, dark := range []bool{false, true} {
		cfg := TrayConfig{Style: TrayStyleStacked, ShowAI: true}
		st := &appState{windowState: newWindowState(nil, cfg, func(c TrayConfig) { cfg = c }, HostActions{})}
		tt := ui.NewTester(func() { menuBarSettings(st) }, 360, 810)
		tt.SetLocale("zh-Hans")
		tt.SetDark(dark)
		tt.Frame()
		click := func(name string) {
			t.Helper()
			if err := tt.Click(name); err != nil {
				t.Fatal(name, err, tt.Texts())
			}
		}
		click(locales.MetricLabel(locales.AiUsage()))
		if !cfg.ShowAI || !cfg.ShowTokens || cfg.TokenRange != domain.Today {
			t.Fatal(cfg)
		}
		snap := sampleSnapshot(0)
		snap.History.TrayTokenRange, snap.History.TrayTokens = domain.Today, 1234567
		st.snap.Set(snap)
		tt.Frame()
		if got := BuildTrayColumns(snap, cfg); len(got) != 1 || got[0].Bot.text() != "TOK 1.23M" {
			t.Fatal(got)
		}
		if !strings.Contains(TrayTooltip("Shihen", snap, 0, cfg), "今天  1234567") {
			t.Fatal("tooltip lacks exact total")
		}
		for _, o := range []choice[domain.Range]{{domain.Last24Hours, "24h"}, {domain.Today, "今天"}, {domain.Days7, "1w"}, {domain.Days30, "1m"}} {
			click("总 Token · " + o.label)
			if cfg.TrayQuery(false, 0).TokenRange != o.value {
				t.Fatal(cfg)
			}
		}
		if got := FormatTrayTitleWithConfig(snap, cfg); !strings.HasSuffix(got, "TOK —") {
			t.Fatal("stale range", got)
		}
		if cfg.TrayQuery(false, domain.AIMonitor).TokenRange != 0 || cfg.Visible(domain.AIMonitor).HasMetrics() {
			t.Fatal(cfg)
		}
		path := filepath.Join(t.TempDir(), "tray.json")
		if err := SaveTrayConfig(path, cfg); err != nil || !reflect.DeepEqual(LoadTrayConfig(path), cfg) {
			t.Fatal(err, cfg)
		}
		click(locales.StyleLabel(locales.IconOnly()))
		if cfg.TrayQuery(false, 0).TokenRange != 0 || tt.HasExactText("1m") {
			t.Fatal(cfg)
		}
		if len(tt.Untracked())+len(tt.StaticEffects()) != 0 {
			t.Fatal(tt.Untracked(), tt.StaticEffects())
		}
		tt.Close()
	}
}
