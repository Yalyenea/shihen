package ui

import (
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
	if err := tt.Click("系统实时"); err != nil {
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
	for _, m := range trayMetrics(0) {
		want := 0
		if m.kind == domain.CPU {
			want = 1
		}
		if got := len(m.top(snap.LiveApps, 3)); got != want {
			t.Fatalf("%s ranked %d apps, want %d", m.label, got, want)
		}
	}
}
