package ui

import (
	"fmt"
	"path/filepath"
	"runtime"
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
}

func TestTrayDeviceReading(t *testing.T) {
	local := sampleSnapshot(time.Now().UnixMilli())
	cfg := DefaultTrayConfig()
	cfg.ShowAI = true
	cfg.DeviceID = "desk"
	pt := domain.SystemPoint{CPUPct: new(87.), MemUsed: new(int64(2)), MemTotal: new(int64(8))}
	row := remote.Row{Device: remote.Device{ID: cfg.DeviceID, Name: "Desk"}, Recent: []domain.SystemPoint{pt}}
	v := &remote.View{Online: 2, Rows: []remote.Row{row}, Total: remote.Row{Device: remote.Device{ID: remote.TotalID}, Recent: []domain.SystemPoint{{CPUPct: new(44.)}}}}
	snap, visible, off, name := TrayReading(local, cfg, domain.CPU, v)
	if name != "Desk" || !visible.ShowCPU || visible.ShowAI || snap.History != nil || len(snap.LiveApps) != 0 || len(visible.trayMetrics(off)) > 0 {
		t.Fatal("remote selection mixed in local data")
	}
	cols := BuildTrayColumns(snap, visible)
	if len(cols) != 2 || cols[0].Top.Value != "Desk" || cols[1].Top.Value != "87%" || cols[1].Bot.Value != "25%" {
		t.Fatal(cols)
	}
	v.Rows[0].Recent = nil
	v.Rows[0].Err = remote.ErrOffline
	snap, visible, _, _ = TrayReading(local, cfg, 0, v)
	if latestSystem(snap) != nil || BuildTrayColumns(snap, visible)[1].Top.Value != "—" {
		t.Fatal("disconnected host must not show local or combined readings")
	}
	cfg.DeviceID = remote.TotalID
	snap, visible, _, _ = TrayReading(local, cfg, 0, v)
	if *latestSystem(snap).CPUPct != 44 || visible.sourceLabel == "" {
		t.Fatal("total was not selected")
	}
	cfg.DeviceID = ""
	if snap, visible, _, _ := TrayReading(local, cfg, 0, v); snap != local || !visible.ShowAI {
		t.Fatal("local settings not restored")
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

func TestFlyoutSourceSwitch(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	m := remote.New(t.Context(), filepath.Join(t.TempDir(), "devices.json"), nil, nil)
	if err := m.Save(remote.Device{Address: "desk"}, ""); err != nil {
		t.Fatal(err)
	}
	id := m.Devices()[0].ID
	local := ui.NewSignal(sampleSnapshot(time.Now().UnixMilli()))
	var selected string
	var target Destination
	cfg := DefaultTrayConfig()
	cfg.ShowNet = true
	cfg.Order = trayOrder{domain.Network, domain.CPU, domain.Memory, domain.GPU, domain.Disk, domain.AIMonitor}
	tt := ui.NewTester(DeviceFlyout(local, 0, cfg, nil, func(d Destination) { target = d }, nil, nil, m, func(edit func(*TrayConfig)) {
		prev := cfg.DeviceID
		edit(&cfg)
		if cfg.DeviceID != prev {
			selected = cfg.DeviceID
			m.Pin(cfg.DeviceID, 2)
		}
	}), 348, 900)
	defer tt.Close()
	tt.SetLocale("zh-Hans")
	tt.Frame()
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	click(locales.SortBy(locales.ShortMemory()))
	if cfg.RankBy != domain.Memory {
		t.Fatalf("expected flyout rank persisted as Memory, got %v", cfg.RankBy)
	}
	prefix := "菜单栏 · "
	if runtime.GOOS != "darwin" {
		prefix = "托盘 · "
	}
	click(prefix + "desk")
	if selected != id || tt.HasText("Google Chrome") || tt.HasText("21.2%") {
		t.Fatal("local reading remained on remote device", tt.Texts())
	}
	click(locales.QuickMetric("CPU"))
	if target.DeviceID != id {
		t.Fatal("remote metric navigation", target)
	}
	click(prefix + "合计")
	if selected != remote.TotalID {
		t.Fatal("did not select total")
	}
	click(locales.QuickMetric(locales.Network()))
	if target.DeviceID != remote.TotalID || target.Metric != domain.Network {
		t.Fatal("reused detail view opened the previous source", target)
	}
	click(prefix + "总览")
	if selected != remote.OverviewID || !tt.HasText(locales.Network()) || !tt.HasText("↓ 62K") {
		t.Fatal("overview lost the selected network reading", tt.Texts())
	}
	click(locales.RemoteMonitoring("desk"))
	if target.DeviceID != id {
		t.Fatal("overview row navigation", target)
	}
	click(prefix + "本机")
	if selected != "" || !tt.HasText("21.2%") {
		t.Fatal("did not restore local metrics")
	}
}

func TestTrayOverviewColumns(t *testing.T) {
	cfg := DefaultTrayConfig()
	cfg.DeviceID = remote.OverviewID
	cfg.ShowMem = false
	cfg.HideLabels = true
	now := time.Now().UnixMilli()
	row := func(id string, value float64) remote.Row {
		return remote.Row{Device: remote.Device{ID: id, Name: id}, Recent: []domain.SystemPoint{{AtMS: now, CPUPct: new(value)}}}
	}
	v := &remote.View{Online: 2, Rows: []remote.Row{row(remote.LocalID, 8), row("Desk", 37), {Device: remote.Device{ID: "paused", Paused: true}}}}
	snap, visible, _, _ := TrayReading(sampleSnapshot(now), cfg, 0, v)
	cols := BuildTrayColumns(snap, visible)
	if len(cols) != 4 || cols[1].Top.Value != "8%" || cols[2].Top.Value != "Desk" || cols[3].Top.Value != "37%" {
		t.Fatal(cols)
	}
	cfg.Style = TrayStyleCompact
	cfg.HideLabels = false
	v.Rows = []remote.Row{row(remote.LocalID, 10), row("hp", 13), row("Mac mini", 24), row("lab-pc", 38)}
	snap, visible, _, _ = TrayReading(nil, cfg, 0, v)
	text := FormatTrayTitleWithConfig(snap, visible)
	if strings.Count(text, "CPU") != 1 || !strings.Contains(text, "lab-pc") || !strings.Contains(text, "38%") {
		t.Fatal("compact overview should share its label and fit four devices", text)
	}
	v.Rows = []remote.Row{row("文档服务器-0-2026版", 34), row("文档服务器-1-2026版", 12)}
	cols = BuildTrayColumns(snap, visible)
	if len(cols) < 4 || cols[0].Top.Value == cols[2].Top.Value {
		t.Fatal("device number obscured by the common suffix", cols)
	}
	path := filepath.Join(t.TempDir(), "tray.json")
	if err := SaveTrayConfig(path, cfg); err != nil || LoadTrayConfig(path) != cfg {
		t.Fatal("source preference", err)
	}
}

func TestManyTrayDevices(t *testing.T) {
	var list []remote.Device
	for i := range 32 {
		name := fmt.Sprintf("Studio Production Workstation %02d", i)
		if i == 0 {
			name = "Total"
		}
		list = append(list, remote.Device{ID: fmt.Sprintf("id%d", i), Name: name})
	}
	selected := ui.NewSignal("")
	tt := ui.NewTester(func() {
		trayPicker(trayDeviceOptions(list), selected.Get, selected.Set, true)
	}, 348, 180)
	defer tt.Close()
	tt.SetLocale("en")
	tt.SetSystemMenus(true)
	tt.Frame()
	if err := tt.Click(trayChoiceLabel("Total")); err != nil || selected.Peek() != remote.TotalID {
		t.Fatal("reserved name displaced the aggregate", err)
	}
	if err := tt.Click(trayChoiceLabel(locales.Devices())); err != nil || len(tt.Menu()) != len(list) {
		t.Fatal("device menu does not contain all peers", err, tt.Menu())
	}
	last := list[len(list)-1]
	if err := tt.ChooseMenuItem(last.Name); err != nil || selected.Peek() != last.ID {
		t.Fatal("last device unreachable", err)
	}
	tt.Frame()
	if r, ok := tt.Find(trayChoiceLabel("Total")); !ok || r.X+r.W > 348 || r.Y > 32 {
		t.Fatal("long names displaced the selector", r)
	}

	view := &remote.View{}
	for _, d := range list {
		view.Rows = append(view.Rows, remote.Row{Device: d})
	}
	cfg := DefaultTrayConfig()
	cfg.DeviceID = remote.OverviewID
	cfg.ShowGPU, cfg.ShowNet, cfg.ShowDisk = true, true, true
	for _, style := range []string{TrayStyleStacked, TrayStyleCompact} {
		cfg.Style = style
		snap, visible, _, _ := TrayReading(nil, cfg, 0, view)
		before := BuildTrayColumns(snap, visible)
		for i := range view.Rows {
			view.Rows[i].Recent = []domain.SystemPoint{{CPUPct: new(100.), ReadBPS: new(1e9), RxBPS: new(1e9)}}
		}
		after := BuildTrayColumns(snap, visible)
		if len(before) < 3 || len(after) != len(before) || !strings.HasPrefix(after[len(after)-1].Top.Value, "+") || after[1].Top.Value != "100%" {
			t.Fatal("the bounded overview changed size or lost its first reading", after)
		}
		for i := range view.Rows {
			view.Rows[i].Recent = nil
		}
	}
}
