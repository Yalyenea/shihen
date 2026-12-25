package ui

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"shihen/internal/domain"
)

func TestLoadHistory(t *testing.T) {
	now := time.Now().UnixMilli()
	d := newFakeDashboard()
	d.initial = sampleSnapshot(now)
	d.initial.History.Anomalies = []domain.LoadEvent{
		{StartMS: now - 20000, PeakMS: now - 10000, EndMS: now, Kind: domain.LoadCPU, Peak: 98.3, AppName: "Compiler", AppValue: 375.1},
		{StartMS: now - 30000, PeakMS: now - 20000, EndMS: now, Kind: domain.LoadPressure, Peak: 2, AppName: "Editor", AppValue: 4 << 30},
	}
	tt := ui.NewTester(RootWithHost(d, HostActions{SidebarOpen: true}), 560, 540)
	defer tt.Close()
	tt.SetLocale("zh-Hans")
	waitForText(t, tt, "Terminal")
	for _, label := range []string{"系统", "高负载"} {
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	for _, label := range []string{"时间范围", "高负载记录", "Compiler", "375.1%", "98.3%", "严重", "4.0 GB"} {
		r, ok := tt.Find(label)
		if !ok || r.X < 0 || r.X+r.W > 560 || r.Y+r.H > 540 {
			t.Fatal(label, r, tt.Texts())
		}
	}
	if tt.HasText("历史模式") {
		t.Fatal("unexpected mode switch")
	}
	for _, tab := range sysTabItems(domain.CPU | domain.Memory | domain.GPU) {
		if tab.ID == sysTabLoad {
			t.Fatal("inactive monitors exposed the event tab")
		}
	}
}
