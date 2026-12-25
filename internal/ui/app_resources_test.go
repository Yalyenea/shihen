package ui

import (
	"fmt"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"shihen/internal/domain"
)

func TestAppNetworkCoverage(t *testing.T) {
	omitted := domain.AppResource{Omitted: domain.Network, NetRxBPS: 123, NetRxBytes: 456}
	for _, mode := range []string{SysModeLive, SysModeHistory} {
		apps := []domain.AppResource{omitted}
		if _, ok := connectedAppCount(apps, mode); ok {
			t.Fatal("missing network reading reported as measured", mode)
		}
		apps = append(apps, domain.AppResource{})
		if n, ok := connectedAppCount(apps, mode); !ok || n != 0 {
			t.Fatal("expected measured, idle network", mode, n, ok)
		}
		apps = append(apps, domain.AppResource{NetTxBPS: 1, NetTxBytes: 1})
		if n, ok := connectedAppCount(apps, mode); !ok || n != 1 {
			t.Fatal("expected one active application", mode, n, ok)
		}
	}
}

func TestOmittedAppReadings(t *testing.T) {
	dash := newFakeDashboard()
	snap := sampleSnapshot(time.Now().UnixMilli())
	snap.LiveApps = []domain.AppResource{
		{Name: "OnlyCPU", CPUPct: 24, GPUPct: 73, MemBytes: 100, DiskReadBPS: 1, NetTxBPS: 1, Omitted: domain.AppMetrics &^ domain.CPU},
		{Name: "Missing", Omitted: domain.AppMetrics},
	}
	dash.initial = snap
	tt := ui.NewTester(Root(dash), 940, 940)
	t.Cleanup(tt.Close)
	tt.SetLocale("zh-Hans")
	tt.Frame()
	waitForText(t, tt, "Terminal")
	if err := tt.Click("CPU"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("OnlyCPU") || !tt.HasText("24.0%") || tt.HasText("Missing") || tt.HasText("73.0%") || !tt.HasText("—") {
		t.Fatal("incorrect compute readings", tt.Texts())
	}
	for _, tab := range []string{"内存", "磁盘", "网络"} {
		if err := tt.Click(tab); err != nil {
			t.Fatal(err)
		}
		if tt.HasText("OnlyCPU") || tt.HasText("Missing") {
			t.Fatal("unavailable metric in app table", tab, tt.Texts())
		}
	}
	if !tt.HasText("暂无网络占用数据") && !tt.HasText("当前系统仅提供整机网络流量") {
		t.Fatal("expected network empty state", tt.Texts())
	}
	for _, m := range DefaultTrayConfig().trayMetrics(0) {
		want := 0
		if m.kind == domain.CPU {
			want = 1
		}
		if got := len(m.top(snap.LiveApps, 3)); got != want {
			t.Fatalf("%s ranked %d apps, want %d", m.label, got, want)
		}
	}
}

func TestCompareAcrossResourceTabs(t *testing.T) {
	d := newFakeDashboard()
	snap := sampleSnapshot(time.Now().UnixMilli())
	snap.LiveApps[1].GPUPct = 65
	snap.LiveApps = append(snap.LiveApps, domain.AppResource{AppID: "other", Name: "OtherApp", CPUPct: 5, MemBytes: 1234567})
	d.initial = snap
	nav := ui.NewSignal(Destination{Page: PageSystem, Metric: domain.GPU})
	tt := ui.NewTester(RootWithHost(d, HostActions{NavSignal: nav}), 990, 1250)
	defer tt.Close()
	tt.SetLocale("zh-Hans")
	waitForText(t, tt, "Google Chrome")
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(label, err)
		}
	}
	above := func(top, bottom string) {
		t.Helper()
		a, ok := tt.Find(top)
		b, ok2 := tt.Find(bottom)
		if !ok || !ok2 || a.Y >= b.Y {
			t.Fatal(top, bottom, a, b, tt.Texts())
		}
	}
	above("Zed", "Google Chrome")
	nav.Set(Destination{Page: PageSystem, Metric: domain.CPU})
	tt.Frame()
	above("Google Chrome", "Zed")
	click("按 CPU 或 GPU 用量筛选应用")
	tt.Type("GOOGLE Chrome， zed、 ")
	tt.Frame()
	if tt.HasExactText("OtherApp") || !tt.HasExactText("Google Chrome") || !tt.HasExactText("Zed") {
		t.Fatal(tt.Texts())
	}
	click("内存")
	if tt.HasExactText("OtherApp") || !tt.HasExactText("Zed") {
		t.Fatal(tt.Texts())
	}
	click("Google Chrome")
	click("筛选内存应用")
	tt.Type("zed")
	tt.Frame()
	click("Zed")
	if !tt.HasText("清除对比") || !tt.HasExactText("Google Chrome") || !tt.HasExactText("Zed") {
		t.Fatal(tt.Texts())
	}
	click("清除对比")
	if !tt.HasExactText("OtherApp") {
		t.Fatal(tt.Texts())
	}
	nav.Set(Destination{Page: PageSystem, Metric: domain.Disk, App: "Zed", AppID: snap.LiveApps[1].AppID})
	tt.Frame()
	if !tt.HasText("清除对比") || !tt.HasExactText("Zed") || tt.HasExactText("Google Chrome") {
		t.Fatal(tt.Texts())
	}
}

func TestFlyoutExpandedRanking(t *testing.T) {
	snap := sampleSnapshot(time.Now().UnixMilli())
	for i := range 50 {
		name := fmt.Sprintf("Tool %02d", i)
		snap.LiveApps = append(snap.LiveApps, domain.AppResource{Name: name, AppID: name, CPUPct: 5.0 / float64(i+1), MemBytes: 128})
	}
	var target Destination
	tt := ui.NewTester(Flyout(ui.NewSignal(snap), 0, DefaultTrayConfig(), nil, func(d Destination) { target = d }, nil, nil), 348, 760)
	defer tt.Close()
	tt.SetLocale("zh-Hans")
	tt.Frame()
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	if !tt.HasExactText("Tool 02") || tt.HasExactText("Tool 03") {
		t.Fatal(tt.Texts())
	}
	click("速览:占用")
	if target.Page != "" || !tt.HasExactText("Tool 07") || tt.HasExactText("Tool 49") {
		t.Fatal(target, tt.Texts())
	}
	tt.Resize(348, 580)
	if r, ok := tt.Find("退出"); !ok || r.Y+r.H > 580 {
		t.Fatal("actions clipped", r)
	}
	r, ok := tt.Find("Google Chrome")
	if !ok {
		t.Fatal(tt.Texts())
	}
	tt.Scroll(ui.Point{X: r.X + 10, Y: r.Y + 8}, 0, 3000)
	if !tt.HasExactText("Tool 49") {
		t.Fatal("cannot reach last app", tt.Texts())
	}
	click("多应用用逗号分隔")
	tt.Type("Zed，Tool 49")
	tt.Frame()
	click("排序:内存")
	if !tt.HasExactText("Tool 49") || !tt.HasExactText("Zed") || tt.HasExactText("Google Chrome") {
		t.Fatal(tt.Texts())
	}
	click("速览:Tool 49")
	if target.AppID != "Tool 49" || target.Metric != domain.Memory {
		t.Fatal(target)
	}
	click("速览:占用")
	if tt.HasText("查看全部") || !tt.HasExactText("Google Chrome") {
		t.Fatal(tt.Texts())
	}
}

func TestViewAllFromFlyout(t *testing.T) {
	d := newFakeDashboard()
	snap := sampleSnapshot(time.Now().UnixMilli())
	for i := range 20 {
		name := fmt.Sprintf("Worker %02d", i)
		snap.LiveApps = append(snap.LiveApps, domain.AppResource{Name: name, AppID: name, CPUPct: 1})
	}
	d.initial = snap
	nav := ui.NewSignal(Destination{Page: PageSystem, Metric: domain.CPU, App: "Zed", AppID: snap.LiveApps[1].AppID})
	tt := ui.NewTester(RootWithHost(d, HostActions{NavSignal: nav}), 960, 680)
	defer tt.Close()
	tt.SetLocale("zh-Hans")
	waitForText(t, tt, "清除对比")
	nav.Set(Destination{Page: PageSystem, Metric: domain.CPU, AllApps: true})
	waitForText(t, tt, "Worker 19")
	if tt.HasText("清除对比") {
		t.Fatal(tt.Texts())
	}
}
