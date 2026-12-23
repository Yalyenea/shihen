package ui

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestOverviewLinksOpenMatchingLiveTab(t *testing.T) {
	d := newFakeDashboard()
	d.initial = sampleSnapshot(time.Now().UnixMilli())
	tt := ui.NewTester(Root(d), 900, 780)
	t.Cleanup(tt.Close)
	tt.SetLocale("zh-Hans")
	waitForText(t, tt, "Terminal")
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	click("系统")
	click("网络")
	click("历史模式")
	for _, test := range []struct{ metric, section string }{
		{"内存", "内存趋势"},
		{"CPU", "CPU 曲线"},
		{"网络", "网络吞吐"},
	} {
		click("总览")
		click(test.metric)
		if !tt.HasText(test.section) || tt.HasText("时间范围") {
			t.Fatalf("%s opened wrong system view: %v", test.metric, tt.Texts())
		}
	}
}
