package ui

import (
	"context"
	"fmt"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"shihen/internal/domain"

	"github.com/egoist/mygo/ui"
)

func trayTab(zh bool) string {
	if runtime.GOOS == "darwin" {
		if zh {
			return "菜单栏"
		}
		return "Menu bar"
	}
	if zh {
		return "系统托盘"
	}
	return "System tray"
}

type fakeDashboard struct {
	domain.AppTrendReader
	domain.QuotaTrendReader
	mu            sync.Mutex
	initial       *domain.Snapshot
	selected      domain.Range
	customFromMS  int64
	customToMS    int64
	keyboard      bool
	idleMinutes   int
	retentionDays int
	stats         domain.DBStats
	clearedScope  string
	exportFormat  string
	exportPath    string
}

func newFakeDashboard() *fakeDashboard {
	return &fakeDashboard{
		selected:      domain.Today,
		idleMinutes:   5,
		retentionDays: 365,
		stats: domain.DBStats{
			Path:       "/tmp/shihen.db",
			SizeBytes:  2 << 20,
			AppRows:    120,
			KeyRows:    450,
			SystemRows: 1200,
			AppSysRows: 900,
			AIRows:     48,
			OldestMS:   time.Date(2026, 12, 1, 0, 0, 0, 0, time.Local).UnixMilli(),
			NewestMS:   time.Date(2026, 12, 18, 22, 0, 0, 0, time.Local).UnixMilli(),
		},
	}
}

func (f *fakeDashboard) Updates() <-chan *domain.Snapshot {
	// SetLocale remounts the view. Each subscription needs its own snapshot,
	// even if the previous view consumed its update just before disposal.
	ch := make(chan *domain.Snapshot, 1)
	if f.initial != nil {
		ch <- f.initial
	}
	close(ch)
	return ch
}

func (f *fakeDashboard) Select(r domain.Range) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.selected = r
	f.customFromMS = 0
	f.customToMS = 0
}
func (f *fakeDashboard) SelectCustom(fromMS, toMS int64) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.selected = domain.Custom
	f.customFromMS = fromMS
	f.customToMS = toMS
}
func (f *fakeDashboard) SetKeyboard(on bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.keyboard = on
}
func (f *fakeDashboard) SetIdleMinutes(m int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.idleMinutes = m
}
func (f *fakeDashboard) SetRetentionDays(d int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.retentionDays = d
}
func (f *fakeDashboard) CountBefore(context.Context, int64) (int64, error) { return 10, nil }
func (f *fakeDashboard) Stats(context.Context) (domain.DBStats, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.stats, nil
}
func (f *fakeDashboard) Clear(_ context.Context, scope string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.clearedScope = scope
	return nil
}
func (f *fakeDashboard) Export(_ context.Context, _ domain.Window, format, path string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.exportFormat = format
	f.exportPath = path
	return nil
}

func ptr[T any](v T) *T { return &v }

func sampleSnapshot(nowMS int64) *domain.Snapshot {
	snap := &domain.Snapshot{
		AsOfMS:          nowMS,
		LastCommitMS:    nowMS - 3000,
		Selected:        domain.Today,
		KeyboardEnabled: true,
		IdleMinutes:     5,
		RetentionDays:   365,
		Current: &domain.Foreground{
			ObservedAt: time.UnixMilli(nowMS),
			AppID:      "com.apple.Terminal",
			Name:       "Terminal",
			IdleMS:     ptr(int64(0)),
		},
		Recent: []domain.SystemPoint{
			{AtMS: nowMS - 4000, CPUPct: ptr(18.5), GPUPct: ptr(12.0), GPUMemUsed: ptr(int64(400 << 20)), Load1: ptr(1.42), MemUsed: ptr(int64(12 << 30)), MemTotal: ptr(int64(24 << 30)), DiskUsed: ptr(int64(200 << 30)), DiskTotal: ptr(int64(500 << 30)), ReadBPS: ptr(120000.0), WriteBPS: ptr(48000.0), RxBPS: ptr(45000.0), TxBPS: ptr(12000.0), BatteryPct: ptr(82.0), Charging: ptr(false), OnAC: ptr(true)},
			{AtMS: nowMS - 2000, CPUPct: ptr(24.0), GPUPct: ptr(15.0), GPUMemUsed: ptr(int64(420 << 20)), Load1: ptr(1.50), MemUsed: ptr(int64(12 << 30)), MemTotal: ptr(int64(24 << 30)), DiskUsed: ptr(int64(200 << 30)), DiskTotal: ptr(int64(500 << 30)), ReadBPS: ptr(90000.0), WriteBPS: ptr(62000.0), RxBPS: ptr(92000.0), TxBPS: ptr(18000.0), BatteryPct: ptr(82.0), Charging: ptr(false), OnAC: ptr(true)},
			{AtMS: nowMS, CPUPct: ptr(21.2), GPUPct: ptr(14.5), GPUMemUsed: ptr(int64(450 << 20)), Load1: ptr(1.48), MemUsed: ptr(int64(12 << 30)), MemTotal: ptr(int64(24 << 30)), DiskUsed: ptr(int64(200 << 30)), DiskTotal: ptr(int64(500 << 30)), ReadBPS: ptr(80000.0), WriteBPS: ptr(32000.0), RxBPS: ptr(64000.0), TxBPS: ptr(15000.0), BatteryPct: ptr(82.0), Charging: ptr(false), OnAC: ptr(true)},
		},
		LiveApps: []domain.AppResource{
			{AppID: "app:/Applications/Google Chrome.app", Name: "Google Chrome", Procs: 14, CPUPct: 15.2, GPUPct: 8.5, MemBytes: 2 << 30, DiskReadBPS: 64000, DiskWriteBPS: 12000, NetRxBPS: 52000, NetTxBPS: 9000},
			{AppID: "app:/Applications/Zed.app", Name: "Zed", Procs: 3, CPUPct: 6.0, GPUPct: 4.0, MemBytes: 900 << 20, DiskReadBPS: 16000, DiskWriteBPS: 20000, NetRxBPS: 12000, NetTxBPS: 6000},
		},
		Status: []domain.Status{
			{Source: "app_usage", Capability: "foreground", State: domain.Active, LastOKMS: nowMS},
			{Source: "key_stats", Capability: "keyboard", State: domain.Active, LastOKMS: nowMS},
			{Source: "sys_metrics", Capability: "system", State: domain.Active, LastOKMS: nowMS},
			{Source: "ai:codex", Capability: "usage", State: domain.Active, LastOKMS: nowMS},
		},
		History: &domain.History{
			Window: domain.Window{Range: domain.Today, FromMS: nowMS - 3600_000*6, ToMS: nowMS, Location: time.Local},
			Activity: domain.Activity{
				ActiveMS:   3600_000 * 3,
				IdleMS:     600_000,
				Sessions:   12,
				Switches:   28,
				FocusMS:    1800_000,
				FocusCount: 1,
			},
			Apps: []domain.AppTotal{
				{AppID: "com.apple.Terminal", Name: "Terminal", Activity: domain.Activity{ActiveMS: 3600_000 * 2, FocusMS: 1800_000, Switches: 10}},
				{AppID: "dev.zed.Zed", Name: "Zed", Activity: domain.Activity{ActiveMS: 3600_000, Switches: 8}},
			},
			SysApps: []domain.AppResource{
				{AppID: "app:/Applications/Google Chrome.app", Name: "Google Chrome", CPUPct: 14.0, CPUMS: 180_000, GPUPct: 6.5, GPUMS: 80_000, MemBytes: 2 << 30, MemPeakBytes: 3 << 30, DiskReadBytes: 50 << 20, DiskWriteBytes: 20 << 20, NetRxBytes: 120 << 20, NetTxBytes: 18 << 20, ObservedMS: 1_200_000},
			},
			Keys: domain.Keyboard{
				ObservedMS:    3600_000,
				Counts:        domain.KeyCounts{Alpha: 2400, Space: 500, Backspace: 210, Enter: 140, Shortcut: 95, Modifier: 300},
				Total:         3645,
				ActiveMinutes: 35,
				KPM:           ptr(104.1),
				Chords:        [6]int64{42, 38, 6, 12, 24, 9},
				KeyCodes:      map[int]int64{49: 500, 14: 340, 0: 280, 51: 210, 55: 180},
				Combos: []domain.KeyCombo{
					{Combo: ui.ShortcutText(ui.Cmd, ui.KeyC), Hits: 42},
					{Combo: ui.ShortcutText(ui.Cmd, ui.KeyV), Hits: 38},
					{Combo: ui.ShortcutText(ui.Cmd|ui.Shift, ui.KeyP), Hits: 15},
				},
			},
			Hours: []domain.Bucket{
				{StartMS: nowMS - 3600_000*2, EndMS: nowMS - 3600_000, Activity: domain.Activity{ActiveMS: 2400_000}, Keys: domain.Keyboard{ObservedMS: 1800_000, Total: 1500}, AI: domain.AIBucket{InputTokens: 200_000, CachedTokens: 150_000, OutputTokens: 8_000, Requests: 5, CountedEvents: 5, Events: 5}},
				{StartMS: nowMS - 3600_000, EndMS: nowMS, Activity: domain.Activity{ActiveMS: 3000_000}, Keys: domain.Keyboard{ObservedMS: 1800_000, Total: 2145}, AI: domain.AIBucket{InputTokens: 220_000, CachedTokens: 160_000, OutputTokens: 10_000, Requests: 7, CountedEvents: 7, Events: 7}},
			},
			AI: []domain.AITotal{
				{
					AIGroup:      domain.AIGroup{Source: "ai:codex", Provider: "openai", Account: "local", Agent: "codex", Model: "gpt-6.3-astra"},
					InputTokens:  ptr(int64(420_000)),
					CachedTokens: ptr(int64(310_000)),
					OutputTokens: ptr(int64(18_000)),
					Requests:     ptr(int64(12)),
					Sessions:     ptr(int64(4)),
				},
				{
					AIGroup:      domain.AIGroup{Source: "ai:opencode", Provider: "deepseek", Account: "local", Agent: "opencode", Model: "deepseek-v4"},
					InputTokens:  ptr(int64(80_000)),
					CachedTokens: ptr(int64(60_000)),
					OutputTokens: ptr(int64(6_000)),
					Requests:     ptr(int64(4)),
					Sessions:     ptr(int64(2)),
				},
			},
			Quotas: []domain.Quota{
				{
					Source:    "ai:codex",
					Provider:  "openai",
					Account:   "local",
					Scope:     "weekly",
					AtMS:      nowMS,
					Remaining: ptr(48.0),
					Capacity:  ptr(100.0),
					UsedPct:   ptr(52.0),
					Unit:      ptr("percent"),
					ResetMS:   ptr(nowMS + 3600_000*36),
				},
			},
		},
	}
	snap.History.LiveQuotas = snap.History.Quotas
	snap.History.AISessions = map[string]int64{"codex": 4, "opencode": 2}
	return snap
}

func waitForText(t *testing.T, tt *ui.Tester, text string) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Frame()
		if tt.HasText(text) {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for text %q; got: %v", text, tt.Texts())
}

func TestRootNavigationAndLayouts(t *testing.T) {
	dash := newFakeDashboard()
	nowMS := time.Date(2026, 12, 18, 22, 0, 0, 0, time.Local).UnixMilli()
	snap := sampleSnapshot(nowMS)
	snap.Recent[len(snap.Recent)-1].MemPressure = ptr("warning")
	snap.LiveApps = append(snap.LiveApps, domain.AppResource{Name: "WindowServer", MemBytes: 120 << 20, IncludesRSS: true})
	dash.initial = snap

	tt := ui.NewTester(Root(dash), 880, 600)
	t.Cleanup(tt.Close)
	tt.SetLocale("zh-Hans")
	tt.Frame()

	// Default landing page is Overview (first nav tab) with live system strip and view-all links.
	waitForText(t, tt, "Terminal")
	if !tt.HasText("21.2%") || !tt.HasText("82% 电源") {
		t.Fatalf("expected live snapshot content and system strip in overview, got texts: %v", tt.Texts())
	}
	if err := tt.Click("应用:查看全部"); err != nil {
		t.Fatalf("click overview apps view-all: %v", err)
	}
	if !tt.HasText("时段分布") {
		t.Fatalf("expected Apps page after clicking view-all, got texts: %v", tt.Texts())
	}
	if err := tt.Click("总览"); err != nil {
		t.Fatalf("back to overview: %v", err)
	}
	if err := tt.Click("系统实时"); err != nil {
		t.Fatalf("click overview live system strip: %v", err)
	}
	if !tt.HasText("近 2 分钟") || !tt.HasText("内存曲线") || !tt.HasText("网络曲线") {
		t.Fatal("expected system performance overview", tt.Texts())
	}
	if err := tt.Click("性能总览 · GPU"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("Google Chrome") || !tt.HasText("14.5%") {
		t.Fatalf("expected live system per-app content, got texts: %v", tt.Texts())
	}
	for _, tab := range []string{"内存", "磁盘", "网络", "CPU / GPU"} {
		if err := tt.Click(tab); err != nil {
			t.Fatalf("click system sub-tab %q: %v", tab, err)
		}
		if tab == "内存" && (!tt.HasText("偏高") || !tt.HasText("120 MB RSS") || !tt.HasText("2.0 GB")) {
			t.Fatalf("missing pressure or per-app memory: %v", tt.Texts())
		}
	}
	if err := tt.Click("历史模式"); err != nil {
		t.Fatalf("switch system to history mode: %v", err)
	}
	if !tt.HasText("时间范围") {
		t.Fatalf("system history mode should show range picker")
	}
	if err := tt.Click("实时模式"); err != nil {
		t.Fatalf("switch system back to live mode: %v", err)
	}

	// Visit remaining pages including enhanced Keyboard and AI views.
	if err := tt.Click("键盘"); err != nil {
		t.Fatalf("click 键盘: %v", err)
	}
	for _, label := range []string{"总敲击", "按键热力图", "修正率", "6.8%", "高频快捷键", "按键分类", "时段分布"} {
		if !tt.HasText(label) {
			t.Fatalf("missing %s in keyboard view: %v", label, tt.Texts())
		}
	}
	if runtime.GOOS == "darwin" {
		if !tt.HasText("⇧⌘P") || !tt.HasExactText("⌥") {
			t.Fatalf("missing Mac keyboard labels: %v", tt.Texts())
		}
	} else if !tt.HasText("Ctrl+Shift+P") || !tt.HasExactText("Alt") || tt.HasText("⌘") || tt.HasText("⌥") {
		t.Fatalf("unexpected PC keyboard labels: %v", tt.Texts())
	}
	if err := tt.Click("AI"); err != nil {
		t.Fatalf("click AI: %v", err)
	}
	if !tt.HasText("总 Token") || !tt.HasText("524.0K") || !tt.HasText("不含缓存 154.0K") {
		t.Fatal("missing total or uncached token count", tt.Texts())
	}
	if !tt.HasText("缓存命中") || !tt.HasText("OpenCode") {
		t.Fatalf("expected AI cache metrics and OpenCode filter, got texts: %v", tt.Texts())
	}
	if err := tt.Click("AI来源:Codex"); err != nil {
		t.Fatalf("filter AI by Codex: %v", err)
	}
	if !tt.HasText("438.0K") || !tt.HasText("gpt-6.3-astra") || !tt.HasExactText("12") {
		t.Fatalf("missing filtered token count, model or requests: %v", tt.Texts())
	}
	if err := tt.Click("AI趋势:请求"); err != nil {
		t.Fatalf("switch AI trend chart to requests: %v", err)
	}
	if err := tt.Click("AI来源:全部"); err != nil {
		t.Fatalf("reset AI filter to all: %v", err)
	}
	for _, label := range []string{"应用", "设置", "总览"} {
		if err := tt.Click(label); err != nil {
			t.Fatalf("topbar click nav %q: %v", label, err)
		}
	}

	// Toggle Sidebar mode.
	tt.Resize(560, 600)
	if err := tt.Click("切换侧边栏"); err != nil {
		t.Fatalf("toggle sidebar: %v", err)
	}
	if err := tt.Click("AI"); err != nil {
		t.Fatalf("sidebar click AI: %v", err)
	}

	// Verify range picker presets, stepping, and custom calendar.
	for _, label := range []string{"时间范围", "过去 24 小时", "上一时段", "下一时段"} {
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		if label == "上一时段" && (dash.selected != domain.Custom || dash.customToMS-dash.customFromMS != (24*time.Hour).Milliseconds()) {
			t.Fatal("not a 24h period")
		}
	}
	if dash.selected != domain.Last24Hours {
		t.Fatal("failed to resume rolling range")
	}
	if err := tt.Click("时间范围"); err != nil {
		t.Fatalf("open range dropdown: %v", err)
	}
	if err := tt.Click("昨天"); err != nil {
		t.Fatalf("choose 昨天 preset: %v", err)
	}
	if dash.selected != domain.Custom {
		t.Fatalf("expected custom range for 昨天, got %v", dash.selected)
	}
	if err := tt.Click("下一时段"); err != nil {
		t.Fatalf("step forward back to today: %v", err)
	}
	if dash.selected != domain.Today {
		t.Fatalf("expected stepping forward from 昨天 to snap to Today, got %v", dash.selected)
	}
	if err := tt.Click("时间范围"); err != nil {
		t.Fatalf("reopen range dropdown: %v", err)
	}
	if err := tt.Click("1 周"); err != nil {
		t.Fatalf("choose 1 周 preset: %v", err)
	}
	if dash.selected != domain.Days7 {
		t.Fatalf("expected selected range Days7, got %v", dash.selected)
	}
	if err := tt.Click("上一时段"); err != nil {
		t.Fatalf("step backward by 1 week: %v", err)
	}
	if dash.selected != domain.Custom {
		t.Fatalf("expected custom range after stepping backward, got %v", dash.selected)
	}
	if err := tt.Click("时间范围"); err != nil {
		t.Fatalf("reopen range dropdown for calendar: %v", err)
	}
	if err := tt.Click("更多时间"); err != nil {
		t.Fatalf("open custom range calendar: %v", err)
	}
	if !tt.HasText("自定义时间") {
		t.Fatalf("expected custom date range calendar header")
	}

	if u := tt.Untracked(); len(u) > 0 {
		t.Fatalf("untracked signal reads detected: %v", u)
	}
}

func TestPCKeyboardLayout(t *testing.T) {
	for platform, meta := range map[string]string{"windows": "Win", "linux": "Super"} {
		layout := keyboardLayout(platform)
		row := layout[len(layout)-1]
		for i, code := range []int{59, 55, 58, 49, 61, 54, 62} {
			label := []string{"Ctrl", meta, "Alt", "Space", "Alt", meta, "Ctrl"}[i]
			if row[i].Code != code || row[i].Label != label {
				t.Fatalf("%s position %d: got %+v, want %s (%d)", platform, i, row[i], label, code)
			}
		}
	}
}

func TestKeyboardWithoutPermission(t *testing.T) {
	dash := newFakeDashboard()
	snap := sampleSnapshot(time.Now().UnixMilli())
	snap.Status[1] = domain.Status{Source: "key_stats", State: domain.NeedsPermission, Permission: domain.KeyboardDevice}
	snap.History.Keys = domain.Keyboard{}
	snap.History.Hours = nil
	dash.initial = snap
	tt := ui.NewTester(Root(dash), 880, 600)
	t.Cleanup(tt.Close)
	tt.SetLocale("zh-Hans")
	waitForText(t, tt, "Terminal")
	if err := tt.Click("键盘"); err != nil {
		t.Fatal(err)
	}
	if tt.HasText("键盘设备权限") || !tt.HasText("采集状态提醒") || !tt.HasText("暂无键位敲击记录") || !tt.HasText("暂无快捷键记录") ||
		tt.HasText("采集中") || tt.HasText("打开系统设置") || tt.HasExactText("Tab") || tt.HasText("0.0%") {
		t.Fatal(tt.Texts())
	}
}

func TestSettingsAndHostActions(t *testing.T) {
	dash := newFakeDashboard()
	nowMS := time.Date(2026, 12, 18, 22, 0, 0, 0, time.Local).UnixMilli()
	snap := sampleSnapshot(nowMS)
	snap.Status[1] = domain.Status{
		Source:     "key_stats",
		Capability: "keyboard",
		State:      domain.NeedsPermission,
		Permission: domain.InputMonitoring,
	}
	dash.initial = snap

	var (
		gotTheme       string
		gotAutostart   bool
		gotStartHidden bool
		gotSidebar     bool
		gotPerm        string
		gotReveal      bool
		gotExportFmt   string
	)
	var requests []string
	navSig := ui.NewSignal(Destination{})

	host := HostActions{
		Theme:              ThemeModeSystem,
		SetTheme:           func(m string) { gotTheme = m },
		AutostartSupported: true,
		Autostart:          false,
		SetAutostart:       func(on bool) error { gotAutostart = on; return nil },
		StartHidden:        false,
		SetStartHidden:     func(on bool) { gotStartHidden = on },
		SidebarOpen:        false,
		SetSidebarOpen:     func(on bool) { gotSidebar = on },
		RequestPermission:  func(kind string) { requests = append(requests, kind) },
		OpenPermission:     func(kind string) { gotPerm = kind },
		ShowDBInFolder:     func() { gotReveal = true },
		ExportData: func(format string, _ domain.Window) (string, error) {
			gotExportFmt = format
			return "/tmp/shihen-export." + format, nil
		},
		NavSignal: navSig,
	}

	tt := ui.NewTester(RootWithHost(dash, host), 920, 1100)
	t.Cleanup(tt.Close)
	tt.SetLocale("zh-Hans")
	tt.Frame()

	waitForText(t, tt, "采集状态提醒")
	if tt.HasText("前往设置") || tt.HasText("输入监控") {
		t.Fatal("unexpected overview notice", tt.Texts())
	}
	if err := tt.Click("采集状态提醒"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("监控 · 键盘统计"); err != nil || len(requests) != 0 || gotPerm != "" || dash.keyboard {
		t.Fatalf("disable keyboard: %v, %v, %q", err, requests, gotPerm)
	}
	if err := tt.Click("监控 · 键盘统计"); err != nil || !dash.keyboard {
		t.Fatalf("enable keyboard: %v, %v, %q", err, requests, gotPerm)
	}
	if runtime.GOOS == "darwin" {
		if len(requests) != 1 || requests[0] != PermInputMonitoring {
			t.Fatalf("unexpected keyboard permission requests: %v", requests)
		}
	} else if len(requests) != 0 {
		t.Fatalf("unexpected permission requests on %s: %v", runtime.GOOS, requests)
	}
	tab := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(label, err)
		}
	}
	if tt.HasText("导出时段") {
		t.Fatal("storage controls in monitoring tab")
	}
	tab("存储")
	if tt.HasText("导出时段") || tt.HasText("清空数据") {
		t.Fatal("storage actions must start collapsed")
	}
	tab("导出历史")
	if !tt.HasText("导出时段") {
		t.Fatal("missing export range")
	}

	// Verify DBStats loaded asynchronously on Storage mount.
	waitForText(t, tt, "2.0 MiB")

	// Status bar customization + General controls.
	tab(trayTab(true))
	if err := tt.Click("状态栏样式:单行极简"); err != nil {
		t.Fatalf("click compact tray style: %v", err)
	}
	if err := tt.Click("显示指标名称"); err != nil || !tt.HasText("21%  50%") {
		t.Fatalf("hide metric names: %v, got %v", err, tt.Texts())
	}
	if err := tt.Click("状态栏指标:网络"); err != nil {
		t.Fatalf("toggle tray net metric: %v", err)
	}
	if err := tt.Click("状态栏样式:双行紧凑"); err != nil {
		t.Fatalf("switch back to stacked tray style: %v", err)
	}
	if !tt.HasText("50%") || tt.HasText("MEM") || !tt.HasText("↓") {
		t.Fatalf("stacked value-only preview lost after style change: %v", tt.Texts())
	}
	tab("通用")
	if err := tt.Click("外观:深色"); err != nil || gotTheme != ThemeModeDark {
		t.Fatalf("set dark theme: err=%v got=%q", err, gotTheme)
	}
	if err := tt.Click("开机自启"); err != nil || !gotAutostart {
		t.Fatalf("toggle autostart: err=%v got=%v", err, gotAutostart)
	}
	if err := tt.Click("启动时隐藏主窗口"); err != nil || !gotStartHidden {
		t.Fatalf("toggle start hidden: err=%v got=%v", err, gotStartHidden)
	}
	if err := tt.Click("导航方式:侧边栏"); err != nil || !gotSidebar {
		t.Fatalf("set sidebar nav: err=%v got=%v", err, gotSidebar)
	}
	if err := tt.Click("空闲判定:10 分钟"); err != nil || dash.idleMinutes != 10 {
		t.Fatalf("set idle minutes: err=%v got=%d", err, dash.idleMinutes)
	}
	tab("存储")
	tab("保留与汇总")
	if err := tt.Click("数据保留:90 天"); err != nil {
		t.Fatal(err)
	}
	waitForText(t, tt, "删除旧记录")
	if dash.retentionDays != 365 || !tt.HasText("10 条") {
		t.Fatal("retention changed before confirmation", tt.Texts())
	}
	if err := tt.Click("取消"); err != nil || dash.retentionDays != 365 {
		t.Fatal("cancel failed", err)
	}
	if err := tt.Click("数据保留:90 天"); err != nil {
		t.Fatal(err)
	}
	waitForText(t, tt, "删除旧记录")
	if err := tt.Click("删除旧记录"); err != nil || dash.retentionDays != 90 {
		t.Fatalf("set retention days: err=%v got=%d", err, dash.retentionDays)
	}

	tab("监控")
	if runtime.GOOS == "darwin" {
		if tt.HasText("窗口标题") || tt.HasText("辅助功能") || gotPerm != "" {
			t.Fatalf("unexpected permission state: %v, %q", tt.Texts(), gotPerm)
		}
	}
	// Collector permission deep link & data actions.
	if err := tt.Click("前往授权:input_monitoring"); err != nil || gotPerm != PermInputMonitoring {
		t.Fatalf("open permission settings: err=%v got=%q", err, gotPerm)
	}
	tab("存储")
	if err := tt.Click("打开所在文件夹"); err != nil || !gotReveal {
		t.Fatalf("reveal db in finder: err=%v got=%v", err, gotReveal)
	}
	tab("导出历史")
	if err := tt.Click("导出 JSON"); err != nil {
		t.Fatalf("export json: %v", err)
	}
	waitForText(t, tt, "shihen-export.json")
	if gotExportFmt != "json" {
		t.Fatalf("expected json export, got %q", gotExportFmt)
	}

	// Opening a second action hides the previous one.
	tab("清理历史")
	if tt.HasText("导出时段") {
		t.Fatal("export still expanded")
	}
	// Clear data with confirmation AlertDialog.
	if err := tt.Click("清空数据"); err != nil {
		t.Fatalf("open clear confirmation dialog: %v", err)
	}
	if err := tt.Click("清空全部"); err != nil {
		t.Fatalf("confirm clear all: %v", err)
	}
	waitForText(t, tt, "已清空本地数据")
	dash.mu.Lock()
	cleared := dash.clearedScope
	dash.mu.Unlock()
	if cleared != "all" {
		t.Fatalf("expected Clear('all'), got %q", cleared)
	}

	// NavSignal deep-link from flyout jumps directly to target page.
	navSig.Set(Destination{Page: PageApps})
	tt.Frame()
	if !tt.HasText("时段分布") {
		t.Fatalf("expected NavSignal to jump to Apps page, got texts: %v", tt.Texts())
	}

	if u := tt.Untracked(); len(u) > 0 {
		t.Fatalf("untracked reads in settings test: %v", u)
	}
}

func TestFlyoutAndTrayTitle(t *testing.T) {
	nowMS := time.Date(2026, 12, 18, 23, 0, 0, 0, time.Local).UnixMilli()
	snap := sampleSnapshot(nowMS)
	snap.Recent[len(snap.Recent)-1].CPUCores = 10
	if got := FormatTrayTitle(snap); got != "CPU 21%  MEM 50%" {
		t.Fatalf("unexpected default compact tray title %q", got)
	}
	cfg := DefaultTrayConfig()
	cfg.ShowNet = true
	cols := BuildTrayColumns(snap, cfg)
	if len(cols) != 2 || cols[0].Top.Label != "CPU" || cols[0].Bot.Label != "MEM" || cols[1].Top.Label != "↑" {
		t.Fatalf("unexpected tray columns: %+v", cols)
	}
	cfgPath := filepath.Join(t.TempDir(), "tray.json")
	cfg.HideLabels = true
	if err := SaveTrayConfig(cfgPath, cfg); err != nil {
		t.Fatal(err)
	}
	if loaded := LoadTrayConfig(cfgPath); !reflect.DeepEqual(loaded, cfg) {
		t.Fatalf("tray config round-trip mismatch: got %+v want %+v", loaded, cfg)
	}

	sig := ui.NewSignalFunc[*domain.Snapshot](snap, nil)
	opened, quit := false, false
	var navigated []Destination
	tt := ui.NewTester(Flyout(sig, 0, DefaultTrayConfig(), func() { opened = true }, func(p Destination) { navigated = append(navigated, p) }, func() { quit = true }, nil), 348, 580)
	t.Cleanup(tt.Close)
	tt.SetLocale("zh-Hans")
	tt.Frame()

	// As in the app, initialize the native UI before drawing Core Text tray labels.
	values := BuildTrayColumns(snap, cfg)
	if values[0].Top.Label != "" || values[0].Bot.Label != "" || values[1].Top.Label != "↑" || values[1].Bot.Label != "↓" {
		t.Fatalf("expected hidden names and visible directions: %+v", values)
	}
	if preview := FormatTrayPreview(snap, cfg.Visible(domain.Network)); preview != "21% / 50%" {
		t.Fatalf("unexpected value-only preview %q", preview)
	}
	if runtime.GOOS == "darwin" {
		pngBytes, w, h, ok := RenderTray(cols, cfg.Style, false)
		if !ok || len(pngBytes) < 64 || w < 40 || h != 22 {
			t.Fatalf("RenderTray failed: ok=%v len=%d w=%d h=%d", ok, len(pngBytes), w, h)
		}
		if _, narrow, _, ok := RenderTray(values, cfg.Style, false); !ok || narrow >= w {
			t.Fatalf("expected a narrower menu bar image without names: %d vs %d", narrow, w)
		}
	}

	if !tt.HasText("Google Chrome") || !tt.HasText("15.2%") || !tt.HasText("21.2%") || !tt.HasText("活跃 · 今天") {
		t.Fatalf("expected live metrics and range badge in flyout, got %v", tt.Texts())
	}
	for _, detail := range []string{"2.1 / 10 核", "12.0 / 24 GB", "显存 450 MB"} {
		if !tt.HasText(detail) || !strings.Contains(TrayTooltip("Shihen", snap, 0, DefaultTrayConfig()), detail) {
			t.Errorf("missing tray detail %q in flyout or tooltip", detail)
		}
	}
	if !tt.HasText("电量") || !tt.HasText("82%") || !tt.HasText("已接电源") {
		t.Fatalf("expected battery level and power source, got %v", tt.Texts())
	}
	for _, tc := range []struct {
		label string
		want  Destination
	}{
		{"速览:CPU", Destination{Page: PageSystem, Metric: domain.CPU}},
		{"速览:内存", Destination{Page: PageSystem, Metric: domain.Memory}},
		{"速览:GPU", Destination{Page: PageSystem, Metric: domain.GPU}},
		{"速览:磁盘", Destination{Page: PageSystem, Metric: domain.Disk}},
		{"速览:网络", Destination{Page: PageSystem, Metric: domain.Network}},
		{"速览:电量", Destination{Page: PageSystem, Metric: domain.Power}},
		{"速览:应用", Destination{Page: PageApps}},
		{"速览:AI", Destination{Page: PageAI}},
		{"速览:设置", Destination{Page: PageSettings}},
	} {
		navigated = nil
		if err := tt.Click(tc.label); err != nil {
			t.Fatal(tc.label, err)
		}
		if len(navigated) != 1 || navigated[0] != tc.want {
			t.Fatalf("%s: %+v", tc.label, navigated)
		}
	}
	if err := tt.Click("排序:GPU"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("速览:占用"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("查看全部"); err != nil || navigated[len(navigated)-1] != (Destination{Page: PageSystem, Metric: domain.GPU, AllApps: true}) {
		t.Fatal(err, navigated)
	}
	if err := tt.Click("速览:Google Chrome"); err != nil {
		t.Fatal(err)
	}
	last := navigated[len(navigated)-1]
	if last.Metric != domain.GPU || last.AppID != snap.LiveApps[0].AppID {
		t.Fatal(last)
	}
	// Quick View usage stays independent of quota availability.
	noQuota := sampleSnapshot(nowMS)
	noQuota.QuickUsage = &domain.TokenUsage{Range: domain.Today, Total: 524000, ByAgent: map[string]int64{"codex": 438000, "opencode": 86000}}
	noQuota.History.Quotas = nil
	noQuota.History.LiveQuotas = nil
	sig.Set(noQuota)
	tt.Frame()
	if !tt.HasText("524.0K") {
		t.Fatalf("expected AI usage without quotas, got %v", tt.Texts())
	}
	if err := tt.Click("524.0K"); err != nil || navigated[len(navigated)-1].Page != PageAI {
		t.Fatal("AI usage summary did not open AI", err, navigated)
	}
	desktop := sampleSnapshot(nowMS)
	desktop.Recent[len(desktop.Recent)-1].BatteryPct = nil
	sig.Set(desktop)
	tt.Frame()
	if tt.HasText("电量") {
		t.Fatalf("unexpected battery row without a battery, got %v", tt.Texts())
	}

	if err := tt.Click("打开 Shihen"); err != nil || !opened {
		t.Fatalf("click open main failed: err=%v opened=%v", err, opened)
	}
	if err := tt.Click("退出"); err != nil || !quit {
		t.Fatalf("click quit failed: err=%v quit=%v", err, quit)
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Fatalf("untracked reads in flyout: %v", u)
	}
}

func TestFlyoutLiveRanking(t *testing.T) {
	snap := &domain.Snapshot{LiveApps: []domain.AppResource{
		{Name: "Idle"},
		{Name: "Network", NetRxBPS: 1024, NetTxBPS: 2048},
		{Name: "Disk", DiskReadBPS: 4096, DiskWriteBPS: 1024},
		{Name: "Renderer", GPUPct: 42.3},
		{Name: "Editor", MemBytes: 3 << 30},
		{Name: "Compiler", CPUPct: 208.2},
		{Name: "Worker", CPUPct: 12},
	}}
	top := DefaultTrayConfig().trayMetrics(0)[0].top(snap.LiveApps, 1)
	if len(top) != 1 || top[0].Name != "Compiler" || snap.LiveApps[0].Name != "Idle" {
		t.Fatalf("unexpected ranking or mutated snapshot: %v", top)
	}
	sig := ui.NewSignalFunc[*domain.Snapshot](nil, nil)
	tt := ui.NewTester(Flyout(sig, 0, DefaultTrayConfig(), nil, nil, nil, nil), 348, 580)
	defer tt.Close()
	tt.SetLocale("zh-Hans")
	tt.Frame()
	if !tt.HasText("等待应用采样") {
		t.Fatal(tt.Texts())
	}
	sig.Set(snap)
	tt.Frame()
	for _, tc := range []struct{ label, name, value string }{
		{"CPU", "Compiler", "208.2%"}, {"内存", "Editor", "3.0 GB"}, {"GPU", "Renderer", "42.3%"}, {"网络", "Network", "3 KB/s"}, {"磁盘", "Disk", "5 KB/s"},
	} {
		if tc.name == "Network" && runtime.GOOS != "darwin" {
			if tt.HasText("排序:网络") {
				t.Fatal("unsupported network ranking visible")
			}
			continue
		}
		if err := tt.Click("排序:" + tc.label); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if !tt.HasText(tc.name) || !tt.HasText(tc.value) || tt.HasText("Idle") {
			t.Fatalf("%s: %v", tc.label, tt.Texts())
		}
	}
	sig.Set(&domain.Snapshot{LiveApps: []domain.AppResource{{Name: "Idle"}}})
	tt.Frame()
	if !tt.HasText("暂无磁盘占用数据") {
		t.Fatal(tt.Texts())
	}
}

func TestLocaleSwitchPreservesSettings(t *testing.T) {
	dash := newFakeDashboard()
	snap := sampleSnapshot(time.Now().UnixMilli())
	dash.initial = snap
	var chosen string
	host := HostActions{
		ChosenLocale: func() string { return chosen },
		SetLocale:    func(tag string) { chosen = tag },
	}
	tt := ui.NewTester(RootWithHost(dash, host), 1280, 760)
	t.Cleanup(tt.Close)
	tt.SetLocale("zh-Hans")
	waitForText(t, tt, "Terminal")
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	click("设置")
	click(trayTab(true))
	click("状态栏样式:仅图标")
	click("通用")
	click("语言:English")
	if chosen != "en" {
		t.Fatalf("locale = %q", chosen)
	}
	tt.SetLocale(chosen)
	if !tt.HasText("Idle after") || !tt.HasText("Language") || tt.HasText("Metrics") {
		t.Fatalf("settings or icon-only choice lost after language change: %v", tt.Texts())
	}
	tt.Resize(560, 1100)
	click(trayTab(false))
	if tt.HasText("Metrics") {
		t.Fatal("icon only preference lost")
	}
	click("Style: Two lines")
	if !tt.HasText("Metrics") {
		t.Fatal(tt.Texts())
	}
	click("General")
	click("Language: 简体中文")
	if chosen != "zh-Hans" {
		t.Fatalf("locale = %q", chosen)
	}
	tt.SetLocale(chosen)
	if !tt.HasText("空闲判定") || !tt.HasText(trayTab(true)) || !tt.HasText("存储") {
		t.Fatal(tt.Texts())
	}
	click("语言:跟随系统")
	if chosen != "" {
		t.Fatalf("expected system locale, got %q", chosen)
	}
}

func TestUpdateSettings(t *testing.T) {
	dash := newFakeDashboard()
	dash.initial = sampleSnapshot(time.Now().UnixMilli())
	checks, downloads, requests := true, false, 0
	updates := &UpdateHost{
		Version:               "0.1.0",
		Check:                 func() { requests++ },
		AutomaticChecks:       ui.NewSignal(checks),
		AutomaticDownloads:    ui.NewSignal(downloads),
		SetAutomaticChecks:    func(on bool) { checks = on },
		SetAutomaticDownloads: func(on bool) { downloads = on },
	}
	tt := ui.NewTester(RootWithHost(dash, HostActions{Updates: updates}), 960, 900)
	defer tt.Close()
	tt.SetLocale("zh-Hans")
	waitForText(t, tt, "Terminal")
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(label, err, tt.Texts())
		}
	}
	click("设置")
	if !tt.HasText("Shihen 0.1.0") || !tt.Checked("软件更新 · 自动检查更新") || tt.Checked("软件更新 · 自动下载并安装") {
		t.Fatal(tt.Texts())
	}
	click("软件更新 · 自动下载并安装")
	click("软件更新 · 自动检查更新")
	if !downloads || checks || tt.HasText("自动下载并安装") {
		t.Fatal("background updates did not pause")
	}
	tt.Resize(560, 900)
	tt.SetDark(true)
	tt.SetLocale("en")
	click("Check for updates…")
	click("Software updates · Check automatically")
	if requests != 1 || !checks || !tt.Checked("Software updates · Download and install automatically") {
		t.Fatal(requests, checks, tt.Texts())
	}
	updates.AutomaticDownloads.Set(false)
	tt.Frame()
	if tt.Checked("Software updates · Download and install automatically") {
		t.Fatal("settings did not follow the update window")
	}
	if len(tt.Untracked()) != 0 || len(tt.StaticEffects()) != 0 {
		t.Fatal(tt.Untracked(), tt.StaticEffects())
	}
}

func TestAISettingsKeepAgentChoices(t *testing.T) {
	dash := newFakeDashboard()
	dash.initial = sampleSnapshot(time.Now().UnixMilli())
	var cfg domain.AISettings
	host := HostActions{AIAgents: []string{"codex", "claude", "opencode", "qoder", "qoder-cn", "pi", "agy"}, SetAI: func(next domain.AISettings) { cfg = next }}
	tt := ui.NewTester(RootWithHost(dash, host), 1200, 1100)
	t.Cleanup(tt.Close)
	tt.SetLocale("zh-Hans")
	waitForText(t, tt, "Terminal")
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	click("AI")
	click("选择采集工具")
	for _, label := range []string{"采集 Pi 用量", "采集 Codex 用量", "采集 Qoder 用量", "采集 Qoder CN 用量", "采集 Antigravity CLI (agy) 用量"} {
		if tt.Checked(label) {
			t.Fatal("enabled by default", label)
		}
	}
	click("用量刷新间隔 · 5 秒")
	click("采集 Pi 用量")
	if !cfg.Selected("pi") || cfg.Selected("qoder-cn") || cfg.Selected("qoder") {
		t.Fatal(cfg)
	}
	click("采集 Pi 用量")
	click("采集 Antigravity CLI (agy) 用量")
	if cfg.Selected("pi") || !cfg.Selected("agy") {
		t.Fatal(cfg)
	}
	click("监控 · AI 用量")
	if !cfg.Disabled || cfg.Selected("qoder") {
		t.Fatal(cfg)
	}
	tt.SetLocale("en")
	click("Monitor · AI usage")
	if cfg.Disabled || cfg.Selected("pi") || cfg.Selected("qoder-cn") || tt.Checked("Track Qoder usage") || !tt.Checked("Track Antigravity CLI (agy) usage") {
		t.Fatal(cfg, tt.Texts())
	}
	click("Track Qoder usage")
	if !cfg.Selected("qoder") || cfg.UsageRefresh() != 5*time.Second {
		t.Fatal(cfg)
	}
}

func TestMonitorSwitches(t *testing.T) {
	dash := newFakeDashboard()
	snap := sampleSnapshot(time.Now().UnixMilli())
	snap.Status = []domain.Status{
		{Source: "app_usage", State: domain.Error},
		{Source: "key_stats", State: domain.NeedsPermission, Permission: domain.KeyboardDevice},
		{Source: "ai:codex", State: domain.Error},
	}
	dash.initial = snap
	var history domain.HistorySettings
	var keyboard bool
	var ai domain.AISettings
	tt := ui.NewTester(RootWithHost(dash, HostActions{
		SetHistory:  func(next domain.HistorySettings) { history = next },
		SetKeyboard: func(on bool) { keyboard = on },
		SetAI:       func(next domain.AISettings) { ai = next },
		AIAgents:    []string{"codex"},
	}), 1280, 1640)
	t.Cleanup(tt.Close)
	tt.SetLocale("zh-Hans")
	waitForText(t, tt, "Terminal")
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	click("设置")
	click("监控")
	if tt.Checked("监控 · 键盘统计") {
		t.Fatal("a stale snapshot overrode the keyboard preference")
	}
	click("监控 · 键盘统计")
	if !keyboard || dash.keyboard || tt.HasText("前往授权:input_monitoring") {
		t.Fatal("keyboard toggle must use only its host callback and respect the permission kind")
	}
	click("监控 · 应用")
	click("监控 · 键盘统计")
	click("监控 · AI 用量")
	if history.MonitorOff != domain.ActivityMonitor || keyboard || !ai.Disabled {
		t.Fatal(history, keyboard, ai)
	}
	if tt.HasText("应用使用时长与切换") || tt.HasText("各应用资源占用历史") || tt.HasText("采集 Codex 用量") || !tt.HasText("系统资源历史") {
		t.Fatal(tt.Texts())
	}
	click("总览")
	if tt.HasText("采集状态提醒") || tt.HasText("Terminal") {
		t.Fatal("disabled monitors still visible", tt.Texts())
	}
	click("设置")
	click("监控 · 应用")
	if history.MonitorOff != 0 || !tt.HasText("各应用资源占用历史") || !ai.Disabled || keyboard {
		t.Fatal(history, keyboard, ai)
	}
}

func TestHistoryControls(t *testing.T) {
	dash := newFakeDashboard()
	dash.initial = sampleSnapshot(time.Now().UnixMilli())
	var config domain.HistorySettings
	tt := ui.NewTester(RootWithHost(dash, HostActions{SetHistory: func(c domain.HistorySettings) { config = c }}), 1200, 1480)
	t.Cleanup(tt.Close)
	tt.SetLocale("zh-Hans")
	waitForText(t, tt, "Terminal")
	click := func(s string) {
		t.Helper()
		if err := tt.Click(s); err != nil {
			t.Fatal(err)
		}
	}
	click("设置")
	click("监控")
	click("系统刷新 · 10 秒")
	if config.Refresh.Seconds() != 10 {
		t.Fatal(config)
	}
	click("存储")
	click("保留与汇总")
	click("自动汇总系统历史")
	click("取消")
	if config.AutoRollup {
		t.Fatal("enabled before confirmation")
	}
	click("自动汇总系统历史")
	click("开启汇总")
	if !config.AutoRollup {
		t.Fatal("not enabled")
	}
	click("监控")
	click("应用使用时长与切换")
	click("系统资源历史 · CPU")
	click("各应用资源占用历史 · 磁盘")
	click("快捷键明细")
	click("按键热力图")
	click("汇总间隔 · 1 小时")
	click("各应用资源占用历史")
	if !config.AppsOff || !config.ActivityOff || config.SystemOff || config.SystemOmit != domain.CPU || config.AppsOmit != domain.Disk || !config.ShortcutsOff || !config.KeyCodesOff || config.AppPeriod() != 60 {
		t.Fatal(config)
	}
	tt.SetLocale("en")
	click("Per-app resource history")
	if config.AppsOff || config.AppsOmit != domain.Disk {
		t.Fatal(config)
	}
	click("Per-app resource history · Disk")
	if config.AppsOmit != 0 {
		t.Fatal(config)
	}
}

func TestNetworkMonitorControlsSurfaces(t *testing.T) {
	d := newFakeDashboard()
	snap := sampleSnapshot(time.Now().UnixMilli())
	d.initial = snap
	var config domain.HistorySettings
	tt := ui.NewTester(RootWithHost(d, HostActions{SetHistory: func(s domain.HistorySettings) { config = s }}), 1200, 1480)
	t.Cleanup(tt.Close)
	tt.SetLocale("zh-Hans")
	waitForText(t, tt, "Terminal")
	click := func(s string) {
		t.Helper()
		if err := tt.Click(s); err != nil {
			t.Fatal(err)
		}
	}
	click("系统")
	click("网络")
	click("设置")
	click("监控")
	var omitted domain.ResourceMask
	if runtime.GOOS == "darwin" {
		click("各应用资源占用历史 · 网络")
		omitted = domain.Network
	} else if tt.HasText("各应用资源占用历史 · 网络") {
		t.Fatal("unsupported network history option visible")
	}
	click("监控 · 网络")
	if config.MonitorOff != domain.Network || tt.HasText("系统资源历史 · 网络") {
		t.Fatal(config, tt.Texts())
	}
	click(trayTab(true))
	if tt.HasText("状态栏指标:网络") {
		t.Fatal("network option still visible")
	}
	click("系统")
	if tt.HasText("网络") || !tt.HasText("CPU 曲线") || !tt.HasText("磁盘 I/O 曲线") {
		t.Fatal(tt.Texts())
	}
	click("总览")
	if tt.HasText("网络") {
		t.Fatal(tt.Texts())
	}
	click("设置")
	click("监控")
	click("监控 · 网络")
	click(trayTab(true))
	if config.MonitorOff != 0 || config.AppsOmit != omitted || !tt.HasText("状态栏指标:网络") {
		t.Fatal(config)
	}
	cfg := TrayConfig{ShowNet: true, ShowDisk: true}
	if got := cfg.Visible(domain.Network); got.ShowNet || !got.ShowDisk {
		t.Fatal(got)
	}
	panel := ui.NewTester(Flyout(ui.NewSignalFunc(snap, nil), domain.Network|domain.Power, DefaultTrayConfig(), nil, nil, nil, nil), 348, 580)
	t.Cleanup(panel.Close)
	panel.SetLocale("zh-Hans")
	panel.Frame()
	if panel.HasText("网络") || panel.HasText("电量") || !panel.HasText("磁盘") {
		t.Fatal(panel.Texts())
	}
}

func TestTrayQuotaRings(t *testing.T) {
	now := time.Now().UnixMilli()
	snap := sampleSnapshot(now)
	snap.QuotaSources = []domain.QuotaSource{{Agent: "codex"}, {Agent: "agy"}}
	add := func(agent, scope string, left float64) {
		snap.History.LiveQuotas = append(snap.History.LiveQuotas, domain.Quota{Source: "ai:" + agent, Scope: scope, Remaining: new(left), Unit: new("percent")})
	}
	add("qoder-cn", "Credits", 45)
	add("agy", "3p-5h", 98)
	add("agy", "3p-weekly", 96)
	add("agy", "gemini-5h", 100)
	add("agy", "gemini-weekly", 63)
	sig := ui.NewSignalFunc[*domain.Snapshot](snap, nil)
	actions := FlyoutActions{RefreshQuotas: func(string) {}}
	tt := ui.NewTester(DeviceFlyout(sig, 0, DefaultTrayConfig(), nil, nil, nil, nil, actions), 348, 680)
	t.Cleanup(tt.Close)
	tt.SetLocale("zh-Hans")
	tt.Frame()
	for _, label := range []string{"Codex", "Qoder CN", "Claude & GPT", "Gemini", "5 小时", "7 天", "63%"} {
		if !tt.HasExactText(label) {
			t.Fatalf("missing %q: %v", label, tt.Texts())
		}
	}
	center := func(label string) ui.Point {
		t.Helper()
		r, ok := tt.Find(label)
		if !ok {
			t.Fatalf("missing %q: %v", label, tt.Texts())
		}
		return r.Center()
	}
	aligned := func(a, b float32) bool { return a-b < 1 && b-a < 1 }
	refresh := center("刷新额度")
	if !aligned(refresh.Y, center("速览:AI").Y) || refresh.Y >= center("Codex").Y {
		t.Fatal("refresh must stay in the heading above the limits")
	}
	for _, label := range []string{"45%", "98%", "96%", "100%", "63%"} {
		if !aligned(center(label).Y, center("48%").Y) {
			t.Fatalf("mixed single and double limits should fit on one row: %s", label)
		}
	}
	pairWidth := center("96%").X - center("98%").X
	if pairWidth <= 0 || !aligned(center("63%").X-center("100%").X, pairWidth) {
		t.Fatal("inconsistent spacing between paired limits")
	}
	if err := tt.Hover("63%"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	const tip = "Antigravity · Gemini · 7 天"
	if !tt.HasText(tip) {
		t.Fatal("no quota tooltip", tt.Texts())
	}
	for i := range 4 {
		next := *snap
		next.AsOfMS += int64(i+1) * 1000
		sig.Set(&next)
		tt.Frame()
		tt.Advance(250 * time.Millisecond)
		if !tt.HasText(tip) {
			t.Fatalf("tooltip disappeared on update %d", i)
		}
	}
	tt.MoveTo(ui.Point{X: 1, Y: 1})
	tt.Frame()
	if tt.HasText(tip) {
		t.Fatal("tooltip remained after leaving")
	}
	// A new Codex window can arrive during a refresh while the popover is open.
	next, h := *snap, *snap.History
	h.LiveQuotas = append(h.LiveQuotas, domain.Quota{Source: "ai:codex", Account: "local", Scope: "codex:300m", UsedPct: new(8.0)})
	next.History = &h
	sig.Set(&next)
	tt.Frame()
	a, b, c, d := center("Codex"), center("Qoder CN"), center("Claude & GPT"), center("Gemini")
	if !aligned(a.Y, b.Y) || !aligned(c.Y, d.Y) || a.Y >= c.Y || !aligned(a.X, c.X) || !aligned(b.X, d.X) {
		t.Fatalf("expected two balanced rows, got %v %v %v %v", a, b, c, d)
	}
	if !aligned(center("63%").X-center("100%").X, pairWidth) || center("刷新额度") != refresh {
		t.Fatal("wrapping moved refresh or stretched the Gemini pair")
	}
}

func TestQuickViewShortcut(t *testing.T) {
	dash := newFakeDashboard()
	dash.initial = sampleSnapshot(time.Now().UnixMilli())
	var key ui.KeyShortcut
	host := HostActions{
		QuickViewShortcut: func() (ui.KeyShortcut, bool) { return key, true },
		SetQuickViewShortcut: func(next ui.KeyShortcut) error {
			if next.Key == ui.KeyK {
				return context.Canceled
			}
			key = next
			return nil
		},
	}
	tt := ui.NewTester(RootWithHost(dash, host), 1200, 1100)
	defer tt.Close()
	tt.SetLocale("zh-Hans")
	waitForText(t, tt, "Terminal")
	if err := tt.Click("设置"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click(trayTab(true)); err != nil {
		t.Fatal(err)
	}
	record := func(mods ui.Modifiers, k ui.Key) {
		t.Helper()
		if err := tt.Click("速览全局快捷键"); err != nil {
			t.Fatal(err)
		}
		tt.Key(mods, k)
		tt.Frame()
	}
	record(ui.Cmd|ui.Shift, ui.KeyJ)
	saved := key
	if key.Key != ui.KeyJ || key.Mods != ui.Cmd|ui.Shift {
		t.Fatal(key)
	}
	record(ui.Cmd|ui.Shift, ui.KeyK)
	if key != saved || !tt.HasText("此快捷键不可用，请换一个组合。") {
		t.Fatal(tt.Texts())
	}
	record(ui.Ctrl|ui.Alt, ui.KeyY)
	if key.Key != ui.KeyY {
		t.Fatal(key)
	}
	record(0, ui.KeyEscape)
	if key.Key != ui.KeyY {
		t.Fatal(key)
	}
	record(0, ui.KeyBackspace)
	if !key.IsZero() {
		t.Fatal(key)
	}
}

func TestExportUsesSelectedRangeWhileLoading(t *testing.T) {
	st := &appState{windowState: newWindowState(nil, DefaultTrayConfig(), nil, HostActions{})}
	st.snap.Set(sampleSnapshot(time.Now().UnixMilli()))
	st.selectCustom(1000, 2000)
	if w := st.currentWindow(); w.Range != domain.Custom || w.FromMS != 1000 || w.ToMS != 2000 {
		t.Fatal(w)
	}
	st.selectPreset(domain.Last24Hours)
	if w := st.currentWindow(); w.Range != domain.Last24Hours || w.ToMS-w.FromMS != 86400_000 {
		t.Fatal(w)
	}
}

func TestSeparatePageRanges(t *testing.T) {
	d := newFakeDashboard()
	d.initial = sampleSnapshot(time.Now().UnixMilli())
	var saved bool
	tt := ui.NewTester(RootWithHost(d, HostActions{
		KeyboardEnabled:   true,
		SetSeparateRanges: func(on bool) { saved = on },
		ExportData:        func(string, domain.Window) (string, error) { return "", nil },
	}), 980, 1450)
	defer tt.Close()
	tt.SetLocale("zh-Hans")
	waitForText(t, tt, "Terminal")
	click := func(labels ...string) {
		t.Helper()
		for _, label := range labels {
			if err := tt.Click(label); err != nil {
				t.Fatal(label, err, tt.Texts())
			}
		}
	}
	want := func(r domain.Range) {
		t.Helper()
		if d.selected != r {
			t.Fatalf("got %v, want %v", d.selected, r)
		}
	}
	const toggle = "各页面独立记忆时间范围"
	click("时间范围", "1 周", "应用")
	want(domain.Days7)
	click("设置", toggle)
	if !saved {
		t.Fatal("switch was not saved")
	}
	click("应用", "时间范围", "昨天")
	want(domain.Custom)
	from, to := d.customFromMS, d.customToMS
	click("键盘")
	want(domain.Days7)
	click("时间范围", "过去 24 小时", "AI")
	want(domain.Days7)
	click("时间范围", "30 天", "应用")
	want(domain.Custom)
	if d.customFromMS != from || d.customToMS != to {
		t.Fatal("lost custom bounds")
	}
	click("总览")
	want(domain.Days7)
	click("AI")
	want(domain.Days30)
	click("键盘")
	want(domain.Last24Hours)
	click("设置", "存储", "导出历史", "时间范围", "今天", "通用", toggle, "应用")
	if saved {
		t.Fatal("switch not disabled")
	}
	want(domain.Last24Hours)
	click("时间范围", "今天", "AI")
	want(domain.Today)
	if u := tt.Untracked(); len(u) > 0 {
		t.Fatal(u)
	}
}

func TestSettingsNavigationInNarrowSidebar(t *testing.T) {
	d := newFakeDashboard()
	d.initial = sampleSnapshot(time.Now().UnixMilli())
	var tools []string
	for i := range 24 {
		tools = append(tools, fmt.Sprintf("tool-%02d", i))
	}
	host := HostActions{SidebarOpen: true, SetHistory: func(domain.HistorySettings) {}, SetAI: func(domain.AISettings) {}, AIAgents: tools, Accounts: make(settingsManager, 1), Screenshot: &ScreenshotHost{Preferences: func() ScreenshotPrefs { return ScreenshotPrefs{} }, SetPreferences: func(ScreenshotPrefs) {}}}
	tt := ui.NewTester(RootWithHost(d, host), 560, 540)
	defer tt.Close()
	tt.SetLocale("en")
	waitForText(t, tt, "Terminal")
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(label, err)
		}
	}
	click("Settings")
	click("AI tools")
	bar, ok := tt.Find("AI tools")
	if !ok {
		t.Fatal("missing AI tools tab")
	}
	tt.Scroll(ui.Point{X: 340, Y: 400}, 0, 1100)
	tt.Frame()
	if next, found := tt.Find("AI tools"); !found || next != bar {
		t.Fatal("tab moved while scrolling", bar, next)
	}
	click("Track tool-23 usage")
	click("General")
	click("Appearance: Dark")
	click("Monitors")
	click(trayTab(false))
	click("Storage")
	click("Capture")
	click("Accounts")
	click("AI tools")
	if r, ok := tt.Find("Search local tools"); !ok || r.Y < bar.Y+bar.H || r.Y > 180 {
		t.Fatal("search not at top", r)
	}
	if reads := tt.Untracked(); len(reads) != 0 {
		t.Fatal(reads)
	}
}
