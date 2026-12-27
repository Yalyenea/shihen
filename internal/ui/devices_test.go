package ui

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"shihen/internal/domain"
	"shihen/internal/locales"
	"shihen/internal/remote"

	"github.com/egoist/mygo/ui"
)

func TestDeviceEditor(t *testing.T) {
	// An unavailable client exercises the connection error without touching SSH.
	t.Setenv("PATH", t.TempDir())
	m := remote.New(t.Context(), filepath.Join(t.TempDir(), "devices.json"), nil, nil)
	d := newFakeDashboard()
	d.initial = sampleSnapshot(time.Now().UnixMilli())
	tt := ui.NewTester(RootWithHost(d, HostActions{Devices: m}), 560, 640)
	defer tt.Close()
	tt.SetLocale("zh-Hans")
	waitForText(t, tt, "Terminal")
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	click("系统")
	click("设备")
	click("添加设备")
	click("保存")
	waitForText(t, tt, locales.RemoteBadAddress())
	click("Shihen 直连")
	if tt.HasText(locales.RemoteBadAddress()) {
		t.Fatal("address error carried over to the sharing link form")
	}
	click("共享链接")
	tt.Type("hidden-value")
	if tt.HasText("hidden-value") {
		t.Fatal("link was not masked")
	}
	click("SSH")
	click("SSH 地址")
	tt.Type("user@studio:2222")
	click("设备名称")
	tt.Type("Desk")
	click("保存")
	waitForText(t, tt, "编辑 · Desk")
	click("查看占用")
	click("实时监控 · Desk")
	if tt.HasText("实时 · 近 2 分钟") {
		t.Fatal("selected an unavailable device but still showing total")
	}
	click("管理设备")
	waitForText(t, tt, "找不到 SSH 客户端")
	click("监控 · Desk")
	waitForText(t, tt, "已暂停")
	if tt.HasText(locales.RemoteView()) {
		t.Fatal("offered an empty dashboard while all devices were paused")
	}
	click("编辑 · Desk")
	click("删除")
	waitForText(t, tt, "移除「Desk」？")
	click("删除")
	waitForText(t, tt, "添加设备")
	if len(m.View(time.Now(), nil).Rows) != 1 {
		t.Fatal("device not removed")
	}
}

func TestRemoteOnlySystem(t *testing.T) {
	m := remote.New(t.Context(), filepath.Join(t.TempDir(), "devices.json"), nil, nil)
	d := newFakeDashboard()
	d.initial = sampleSnapshot(time.Now().UnixMilli())
	d.initial.Recent = nil
	tt := ui.NewTester(RootWithHost(d, HostActions{Devices: m, HistorySettings: domain.HistorySettings{MonitorOff: domain.SystemMetrics}}), 560, 540)
	defer tt.Close()
	tt.SetLocale("en")
	tt.SetDark(true)
	waitForText(t, tt, "Terminal")
	if err := tt.Click("System"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("Add device") || tt.HasText("Performance") {
		t.Fatal(tt.Texts())
	}
	tt.Key(ui.Cmd, ui.Key3)
	if tt.HasText("Add device") {
		t.Fatal("failed to leave the devices tab")
	}
	tt.Key(ui.Cmd, ui.KeyLeft)
	if !tt.HasText("Add device") {
		t.Fatal("back skipped the only available system tab", tt.Texts())
	}
}

func TestDeviceDetailRefreshAndTotals(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	m := remote.New(t.Context(), filepath.Join(t.TempDir(), "devices.json"), nil, nil)
	host := HostActions{Devices: m}
	now := time.Now()
	snap := ui.NewSignal(sampleSnapshot(now.UnixMilli()))
	st := &appState{windowState: newWindowState(snap, DefaultTrayConfig(), nil, host), host: host}
	st.page.Set(PageSystem)
	st.sysTab.Set(sysTabDevices)
	tt := ui.NewTester(func() { st.bindDevices(); viewDevices(st) }, 905, 745)
	defer tt.Close()
	tt.SetLocale("zh-Hans")
	tt.Frame()
	next := sampleSnapshot(now.Add(time.Second).UnixMilli())
	for i := range next.Recent {
		next.Recent[i].CPUCores = 8
	}
	next.Recent[len(next.Recent)-1].BatteryPct = new(76.)
	snap.Set(next)
	tt.Frame()
	if !tt.HasExactText("76%") {
		t.Fatal("local device did not update without peers", tt.Texts())
	}
	if err := m.Save(remote.Device{Address: "desk"}, ""); err != nil {
		t.Fatal(err)
	}
	st.refreshDevices()
	tt.Frame()
	for _, label := range []string{"实时监控 · 本机", "设备信息", "实时监控 · 合计"} {
		if err := tt.Click(label); err != nil {
			t.Fatal(label, err, tt.Texts())
		}
		tt.Frame()
	}
	if st.deviceID.Peek() != remote.TotalID || !tt.HasExactText("性能总览 · CPU") {
		t.Fatal("total must show live metrics even when device details are selected", tt.Texts())
	}
}

func TestComparisonSeries(t *testing.T) {
	now := time.Now().UnixMilli()
	sample := domain.SystemPoint{AtMS: now, CPUPct: new(9.), MemUsed: new(int64(6)), MemTotal: new(int64(8)), ReadBPS: new(200.), WriteBPS: new(0.)}
	d := remote.Device{ID: "one", Name: "Desk"}
	v := &remote.View{Rows: []remote.Row{{Device: d, Recent: []domain.SystemPoint{sample}}}}
	plot := comparisonPlot(v, []remote.Device{d}, domain.Memory, now)
	if plot.ceiling != 80 || len(plot.lines) != 1 || plot.lines[0].name != "Desk" || *comparisonValue(&sample, domain.Memory) != 75 || *comparisonValue(&sample, domain.Disk) != 200 || comparisonValue(&sample, domain.GPU) != nil {
		t.Fatal(plot)
	}
	if plot.tooltip(-1) == "" || !strings.Contains(plot.tooltip(1), "Desk  75.0%") {
		t.Fatal("first hover needs both an anchor and a real reading")
	}
	if plot.lines[0].valueAt(now-8000, domain.Memory) != nil {
		t.Fatal("a missing interval borrowed a stale reading")
	}
}

func TestSingleDeviceFlyout(t *testing.T) {
	local := ui.NewSignal(sampleSnapshot(time.Now().UnixMilli()))
	cfg := DefaultTrayConfig()
	tt := ui.NewTester(DeviceFlyout(local, 0, cfg, nil, nil, nil, nil, nil, 3, func(edit func(*TrayConfig)) { edit(&cfg) }), 348, 900)
	defer tt.Close()
	tt.Frame()
	if err := tt.Click(locales.SortBy(locales.ShortMemory())); err != nil || cfg.RankBy != domain.Memory {
		t.Fatal("local flyout did not persist ranking", err, cfg.RankBy)
	}
}

func TestMultiDeviceFlyout(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	m := remote.New(t.Context(), filepath.Join(t.TempDir(), "devices.json"), nil, nil)
	if err := m.Save(remote.Device{Address: "desk"}, ""); err != nil {
		t.Fatal(err)
	}
	id := m.Devices()[0].ID
	local := ui.NewSignal(sampleSnapshot(time.Now().UnixMilli()))
	var target Destination
	cfg := DefaultTrayConfig()
	cfg.HideDevices = true
	hidden := ui.NewTester(DeviceFlyout(local, 0, cfg, nil, nil, nil, nil, m, 3, nil), 348, 800)
	hidden.Frame()
	if hidden.HasText("desk") || hidden.HasText(locales.Combined()) || !hidden.HasText("Google Chrome") {
		t.Fatal("hidden devices affected local flyout", hidden.Texts())
	}
	hidden.Close()
	cfg.HideDevices = false
	tt := ui.NewTester(DeviceFlyout(local, 0, cfg, nil, func(d Destination) { target = d }, nil, nil, m, 3, func(edit func(*TrayConfig)) { edit(&cfg) }), 348, 900)
	defer tt.Close()
	tt.SetLocale("zh-Hans")
	tt.SetDark(true)
	tt.Frame()
	if tt.HasText(locales.Overview()) || tt.HasText(locales.RemoteLocal()) || !tt.HasText("21.2%") || !tt.HasText("Google Chrome") || !tt.HasText("50%") || !tt.HasText("15%") {
		t.Fatal("expected local readings and embedded devices", tt.Texts())
	}
	for _, row := range []struct{ name, id string }{{"desk", id}, {locales.Combined(), remote.TotalID}} {
		if err := tt.Click(locales.RemoteMonitoring(row.name)); err != nil || target.DeviceID != row.id || target.Page != PageSystem {
			t.Fatal("row navigation", row.name, target, err)
		}
	}
	if err := tt.Click(locales.QuickMetric("CPU")); err != nil || target.DeviceID != "" || target.Metric != domain.CPU {
		t.Fatal("local metrics opened a peer", target, err)
	}
	if err := tt.Click(locales.SortBy(locales.ShortMemory())); err != nil || cfg.RankBy != domain.Memory {
		t.Fatal("local ranking unavailable with devices", err, cfg)
	}
}

func TestQuickViewSelection(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	dir := t.TempDir()
	m := remote.New(t.Context(), filepath.Join(dir, "devices.json"), nil, nil)
	for _, name := range []string{"desk", "studio"} {
		if err := m.Save(remote.Device{Address: name}, ""); err != nil {
			t.Fatal(err)
		}
	}
	cfg := DefaultTrayConfig()
	host := HostActions{Devices: m}
	st := &appState{windowState: newWindowState(nil, cfg, func(c TrayConfig) { cfg = c }, host), host: host}
	st.page.Set(PageSettings)
	st.settingsTab.Set(settingsMenu)
	settings := ui.NewTester(func() {
		st.bindDevices()
		menuBarSettings(st)
	}, 480, 800)
	defer settings.Close()
	settings.SetLocale("zh-Hans")
	settings.Frame()
	click := func(name string) {
		t.Helper()
		if err := settings.Click(name); err != nil {
			t.Fatal(name, err, settings.Texts())
		}
	}
	click("本机指标 · CPU")
	click("本机指标 · 电量")
	click("其他内容 · 活跃时长")
	click("其他内容 · AI 额度")
	click("多机指标 · GPU")
	click("显示设备 · desk")
	path := filepath.Join(dir, "tray.json")
	if err := SaveTrayConfig(path, cfg); err != nil {
		t.Fatal(err)
	}
	saved := LoadTrayConfig(path)
	snap := ui.NewSignal(sampleSnapshot(time.Now().UnixMilli()))
	if got := FormatTrayTitleWithConfig(snap.Peek(), saved); got != "CPU 21%  MEM 50%" {
		t.Fatal("quick view changed bar", got)
	}
	panel := ui.NewTester(DeviceFlyout(snap, 0, saved, nil, nil, nil, nil, m, 3, nil), 348, 800)
	panel.SetLocale("zh-Hans")
	panel.Frame()
	for _, name := range []string{"desk", "21.2%", "82%", "活跃 · 今天", "48%", "15%"} {
		if panel.HasText(name) {
			t.Fatal("unexpected item", name, panel.Texts())
		}
	}
	for _, name := range []string{"studio", "合计", "50%", "15.2%", "Google Chrome"} {
		if !panel.HasText(name) {
			t.Fatal("missing item", name, panel.Texts())
		}
	}
	panel.Close()
	click("其他内容 · 应用占用")
	click("显示设备 · 合计")
	if settings.HasText("默认排行") {
		t.Fatal("ranking controls still visible")
	}
	panel = ui.NewTester(DeviceFlyout(snap, 0, cfg, nil, nil, nil, nil, m, 3, nil), 348, 800)
	defer panel.Close()
	panel.SetLocale("zh-Hans")
	panel.Frame()
	if panel.HasText("Google Chrome") || panel.HasText("合计") || !panel.HasText("studio") {
		t.Fatal(panel.Texts())
	}
}
