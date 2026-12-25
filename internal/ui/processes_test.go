package ui

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"shihen/internal/domain"
)

func TestExpandLiveProcesses(t *testing.T) {
	d := newFakeDashboard()
	snap := sampleSnapshot(time.Now().UnixMilli())
	app := &snap.LiveApps[0]
	app.Procs = 2
	app.Processes = &domain.ProcessResource{
		PID: 1088, ParentPID: 1, Name: "Chrome main", CPUPct: 10, MemBytes: 512 << 20, DiskReadTotal: 2 << 20,
		Next: &domain.ProcessResource{PID: 2099, ParentPID: 1088, Name: "Helper Renderer", CPUPct: 5.2, MemBytes: 1536 << 20, DiskWriteTotal: 7 << 20, NetRxTotal: 13 << 20},
	}
	d.initial = snap
	tt := ui.NewTester(Root(d), 920, 1240)
	defer tt.Close()
	tt.SetLocale("zh-Hans")
	waitForText(t, tt, "Terminal")
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err, tt.Texts())
		}
	}
	click("CPU")
	if tt.HasText("PID 2099") {
		t.Fatal("expected collapsed rows")
	}
	click("展开 Google Chrome 的进程")
	for _, want := range []string{"PID 1088", "PID 2099", "Helper Renderer", "5.2%"} {
		if !tt.HasText(want) {
			t.Fatal(want, tt.Texts())
		}
	}
	click("内存")
	if !tt.HasText("PID 2099") || !tt.HasText("1.5 GB") {
		t.Fatal(tt.Texts())
	}
	click("磁盘")
	if !tt.HasText("7 MB") {
		t.Fatal(tt.Texts())
	}
	if appResourceKinds()&domain.Network != 0 {
		click("网络")
		if !tt.HasText("13 MB") {
			t.Fatal(tt.Texts())
		}
	}
	click("收起 Google Chrome 的进程")
	if tt.HasText("PID 2099") {
		t.Fatal(tt.Texts())
	}
	click("展开 Google Chrome 的进程")
	click("历史")
	if tt.HasText("PID 2099") {
		t.Fatal("history has no PID samples")
	}
}
