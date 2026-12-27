package ui

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestNavigationHistory(t *testing.T) {
	d := newFakeDashboard()
	d.initial = sampleSnapshot(time.Now().UnixMilli())
	tt := ui.NewTester(Root(d), 960, 720)
	defer tt.Close()
	tt.SetLocale("zh-Hans")
	waitForText(t, tt, "Terminal")
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	expect := func(label string) {
		t.Helper()
		if !tt.HasText(label) {
			t.Fatalf("want %s, got %v", label, tt.Texts())
		}
	}
	tt.Key(ui.Cmd, ui.KeyLeft)
	expect("Terminal")
	click("系统实时")
	click("内存")
	click("历史模式")
	tt.Key(ui.Cmd, ui.Key6)
	tt.Key(ui.Cmd, ui.KeyLeft)
	expect("时间范围")
	click("上一页")
	expect("内存曲线")
	click("上一页")
	expect("CPU 曲线")
	tt.Key(ui.Cmd, ui.KeyRight)
	expect("内存曲线")
	click("下一页")
	expect("时间范围")
	click("应用")
	tt.Key(ui.Cmd, ui.KeyRight)
	expect("筛选应用排行")
	click("筛选应用排行")
	tt.Type("foo")
	tt.Key(ui.Cmd, ui.KeyLeft)
	tt.Type("bar")
	if got := tt.TextInputState().Text; got != "barfoo" {
		t.Fatalf("search field lost cursor movement: %q", got)
	}
	tt.Key(ui.Cmd, ui.KeyRight)
	expect("筛选应用排行")
	click("上一页")
	expect("时间范围")
	tt.SetLocale("en")
	tt.Frame()
	click("Forward")
	expect("No matching apps")
}
