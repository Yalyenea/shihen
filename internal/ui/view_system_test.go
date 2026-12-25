package ui

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"shihen/internal/domain"
)

func TestLiveRateAndTotals(t *testing.T) {
	app := domain.AppResource{NetRxTotal: 213, NetRxBytes: 100, DiskReadTotal: 500, DiskWriteBPS: 30}
	apps := []domain.AppResource{app}
	if n, ok := connectedAppCount(apps, SysModeLive); !ok || n != 0 {
		t.Fatalf("idle app counted as active: %d %t", n, ok)
	}
	if n, ok := connectedAppCount(apps, SysModeHistory); !ok || n != 1 {
		t.Fatalf("history: %d %t", n, ok)
	}
	if netBarValue(app, SysModeLive, "rate") != 0 || netBarValue(app, SysModeLive, "rx") != 213 || netBarValue(app, SysModeHistory, "rx") != 100 || diskBarValue(app, SysModeLive, "rate") != 30 {
		t.Fatal("activity bars do not match the sort metric")
	}
}

func TestSystemHistoryUsesWindowStats(t *testing.T) {
	dash := newFakeDashboard()
	snap := sampleSnapshot(time.Now().UnixMilli())
	snap.History.System = &domain.SystemPoint{CPUPct: new(12.46), PeakCPU: new(100.0), MemUsed: new(int64(3 << 30)), PeakMemory: new(int64(8 << 30))}
	dash.initial = snap
	tt := ui.NewTester(Root(dash), 940, 940)
	t.Cleanup(tt.Close)
	tt.SetLocale("zh-Hans")
	tt.Frame()
	waitForText(t, tt, "Terminal")
	for _, target := range []string{"系统实时", "性能总览 · CPU", "历史模式"} {
		if err := tt.Click(target); err != nil {
			t.Fatal(err)
		}
	}
	if !tt.HasText("12.5%") || !tt.HasText("100.0%") {
		t.Fatalf("historical CPU: %v", tt.Texts())
	}
	if err := tt.Click("内存"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("3.0 GB") || !tt.HasText("8.0 GB") {
		t.Fatalf("historical memory: %v", tt.Texts())
	}
}

func TestPerformanceOverview(t *testing.T) {
	dash := newFakeDashboard()
	dash.initial = sampleSnapshot(time.Now().UnixMilli())
	tt := ui.NewTester(RootWithHost(dash, HostActions{SidebarOpen: true}), 560, 540)
	t.Cleanup(tt.Close)
	tt.SetLocale("zh-Hans")
	waitForText(t, tt, "Terminal")
	click := func(name string) {
		t.Helper()
		if err := tt.Click(name); err != nil {
			t.Fatal(err)
		}
	}
	click("系统")
	for _, label := range []string{"CPU 曲线", "内存曲线", "GPU 曲线", "磁盘 I/O 曲线", "网络曲线", "性能总览 · 磁盘可用"} {
		if box, ok := tt.Find(label); !ok || box.X < 0 || box.Y < 0 || box.X+box.W > 560 || box.Y+box.H > 540 {
			t.Fatalf("not visible on first screen: %s %v", label, box)
		}
	}
	for _, val := range []string{"21.2%", "50.0%", "14.5%", "109 KB/s", "77 KB/s", "12.0 GB / 24.0 GB"} {
		if !tt.HasExactText(val) {
			t.Fatal("missing reading", val, tt.Texts())
		}
	}
	for _, resource := range []string{"CPU", "内存", "GPU", "磁盘 I/O", "网络"} {
		click("性能总览 · " + resource)
		if !tt.HasText("历史模式") || tt.HasText("时间范围") {
			t.Fatal("expected live details", resource, tt.Texts())
		}
		click("性能总览")
	}
	click("内存")
	click("历史模式")
	tt.Key(ui.Cmd, ui.Key2)
	if tt.HasText("时间范围") || !tt.HasText("近 2 分钟") {
		t.Fatal("shortcut should open live overview", tt.Texts())
	}
}

func TestPerformanceWaitingForSamples(t *testing.T) {
	dash := newFakeDashboard()
	dash.initial = sampleSnapshot(time.Now().UnixMilli())
	dash.initial.Recent = nil
	host := HostActions{HistorySettings: domain.HistorySettings{MonitorOff: domain.SystemMetrics &^ domain.Memory}}
	tt := ui.NewTester(RootWithHost(dash, host), 900, 640)
	t.Cleanup(tt.Close)
	tt.SetLocale("zh-Hans")
	waitForText(t, tt, "Terminal")
	if err := tt.Click("系统"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("等待采集数据") || !tt.HasExactText("—") || !tt.HasText("内存曲线") || tt.HasText("CPU") || tt.HasText("网络") || tt.HasText("磁盘") || tt.HasText("电源") || tt.HasText("散热状态") {
		t.Fatal(tt.Texts())
	}
}

func TestTemperatureViews(t *testing.T) {
	d := newFakeDashboard()
	d.initial = sampleSnapshot(time.Now().UnixMilli())
	host := HostActions{Temperatures: func(off domain.ResourceMask) domain.Temperatures {
		var t domain.Temperatures
		if off&domain.CPU == 0 {
			t.CPU = 65
		}
		if off&domain.GPU == 0 {
			t.GPU = 48
		}
		if off&domain.Memory == 0 {
			t.Memory = 41
		}
		return t
	}}
	tt := ui.NewTester(RootWithHost(d, host), 960, 680)
	t.Cleanup(tt.Close)
	tt.SetLocale("zh-Hans")
	waitForText(t, tt, "Terminal")
	for _, step := range []struct {
		target string
		values []string
	}{
		{"系统", []string{"65 °C", "48 °C", "41 °C"}},
		{"CPU / GPU", []string{"65 °C", "48 °C"}},
		{"内存", []string{"41 °C"}},
		{"历史模式", nil},
	} {
		if err := tt.Click(step.target); err != nil {
			t.Fatal(err)
		}
		for _, v := range step.values {
			waitForText(t, tt, v)
		}
	}
	if tt.HasText("°C") {
		t.Fatal("live temperature shown in history")
	}
}
