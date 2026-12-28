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

func TestQuickUsageSettings(t *testing.T) {
	for _, dark := range []bool{false, true} {
		cfg := TrayConfig{Style: TrayStyleStacked, ShowAI: true}
		st := &appState{windowState: newWindowState(nil, cfg, func(c TrayConfig) { cfg = c }, HostActions{})}
		tt := ui.NewTester(func() { menuBarSettings(st) }, 360, 960)
		tt.SetLocale("zh-Hans")
		tt.SetDark(dark)
		tt.Frame()
		click := func(name string) {
			t.Helper()
			if err := tt.Click(name); err != nil {
				t.Fatal(name, err, tt.Texts())
			}
		}
		if tt.HasText(locales.MetricLabel(locales.AiUsage())) || tt.HasExactText("1m") {
			t.Fatal("usage belongs to Quick View", tt.Texts())
		}
		click("其他内容 · AI 用量")
		if !cfg.HideQuickUsage || !cfg.TrayQuery(true, 0).Quotas || cfg.TrayQuery(true, 0).TokenRange != 0 {
			t.Fatal(cfg)
		}
		click("其他内容 · AI 额度")
		click("其他内容 · AI 用量")
		if !cfg.ShowAI || cfg.HideQuickUsage || cfg.QuickHidden&domain.AIMonitor == 0 || cfg.TokenRange != domain.Today {
			t.Fatal(cfg)
		}
		snap := sampleSnapshot(0)
		snap.QuickUsage = &domain.TokenUsage{Range: domain.Today, Total: 1234567, ByAgent: map[string]int64{"codex": 1234567}}
		if cols := BuildTrayColumns(snap, cfg); len(cols) != 1 || cols[0].Bot.Value != "" || !strings.HasPrefix(cols[0].Top.text(), "AI ") {
			t.Fatal("usage leaked into menu bar", cols)
		}
		if strings.Contains(TrayTooltip("Shihen", snap, 0, cfg), "1234567") || cfg.TrayQuery(false, 0).TokenRange != 0 {
			t.Fatal("collapsed tray requested token usage")
		}
		click(locales.StyleLabel(locales.IconOnly()))
		if q := cfg.TrayQuery(true, 0); q.Quotas || q.TokenRange != domain.Today || cfg.TrayQuery(true, domain.AIMonitor).TokenRange != 0 {
			t.Fatal(q)
		}
		if len(tt.Untracked())+len(tt.StaticEffects()) != 0 {
			t.Fatal(tt.Untracked(), tt.StaticEffects())
		}
		tt.Close()
	}
}

func TestQuickUsagePanel(t *testing.T) {
	cfg := DefaultTrayConfig()
	snap := sampleSnapshot(0)
	snap.QuickUsage = &domain.TokenUsage{Range: domain.Today, Total: 1234567, ByAgent: map[string]int64{"codex": 1200000, "pi": 34567}}
	sig := ui.NewSignal(snap)
	var target Destination
	actions := FlyoutActions{UpdateTray: func(edit func(*TrayConfig)) { edit(&cfg) }}
	tt := ui.NewTester(DeviceFlyout(sig, 0, cfg, nil, func(d Destination) { target = d }, nil, nil, actions), 348, 760)
	defer tt.Close()
	tt.SetLocale("zh-Hans")
	tt.Frame()
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(label, err, tt.Texts())
		}
	}
	for _, label := range []string{"AI 额度", "48%", "AI 用量", "1.23M", "1.20M", "34.6K"} {
		if !tt.HasExactText(label) {
			t.Fatal(label, tt.Texts())
		}
	}
	click("AI 用量 · Pi")
	if target.Page != PageAI || target.UsageAgent != "pi" {
		t.Fatal(target)
	}
	click("总 Token")
	if target != (Destination{Page: PageAI}) {
		t.Fatal(target)
	}
	many := *snap
	many.QuickUsage = &domain.TokenUsage{Range: domain.Today, Total: 100, ByAgent: map[string]int64{"codex": 50, "pi": 10, "claude": 25, "agy": 15}}
	sig.Set(&many)
	tt.Resize(348, 560)
	tt.Frame()
	if r, ok := tt.Find("退出"); !ok || r.Y+r.H > 560 {
		t.Fatal("actions clipped", r)
	}
	first, _ := tt.Find("AI 用量 · Codex")
	tt.Scroll(first.Center(), 0, 300)
	click("AI 用量 · Pi")
	if target.UsageAgent != "pi" {
		t.Fatal("cannot reach last tool", target)
	}
	tt.Resize(348, 760)
	sig.Set(snap)
	tt.Frame()
	for _, o := range []choice[domain.Range]{{domain.Last24Hours, "24h"}, {domain.Today, "今天"}, {domain.Days7, "1w"}, {domain.Days30, "1m"}} {
		click("AI 用量 · " + o.label)
		if cfg.TrayQuery(true, 0).TokenRange != o.value || cfg.TrayQuery(false, 0).TokenRange != 0 {
			t.Fatal(cfg)
		}
		if tt.HasText("1.23M") || tt.HasText("34.6K") {
			t.Fatal("stale period", tt.Texts())
		}
		next := *snap
		next.QuickUsage = &domain.TokenUsage{Range: o.value, Total: 1234567, ByAgent: snap.QuickUsage.ByAgent}
		sig.Set(&next)
		tt.Frame()
		if !tt.HasText("1.23M") || !tt.HasText("48%") {
			t.Fatal(tt.Texts())
		}
	}
	path := filepath.Join(t.TempDir(), "tray.json")
	if err := SaveTrayConfig(path, cfg); err != nil || !reflect.DeepEqual(LoadTrayConfig(path), cfg) {
		t.Fatal(err, cfg)
	}
	tt.SetDark(true)
	tt.SetLocale("en")
	click("AI usage · 24h")
	if cfg.TokenRange != domain.Last24Hours {
		t.Fatal(cfg)
	}
	if len(tt.Untracked())+len(tt.StaticEffects()) != 0 {
		t.Fatal(tt.Untracked(), tt.StaticEffects())
	}
}
