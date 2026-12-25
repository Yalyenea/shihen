package ui

import (
	"context"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"shihen/internal/domain"
)

type compareReader struct{}

func (compareReader) ReadAppTrends(ctx context.Context, h *domain.History, metric domain.ResourceMask, ids []string) (domain.AppTrends, error) {
	data := domain.AppTrends{Values: make(map[string][]*float64)}
	for i, id := range ids {
		data.Values[id] = []*float64{new(float64(i+1) * 1e5), new(8e4)}
	}
	return data, nil
}

func TestAppComparisonPanel(t *testing.T) {
	d := newFakeDashboard()
	d.AppTrendReader = compareReader{}
	snap := sampleSnapshot(time.Now().UnixMilli())
	snap.History.SysApps = append(snap.History.SysApps, domain.AppResource{Name: "Zed", AppID: "app:/Applications/Zed.app", CPUMS: 10, GPUMS: 20, MemBytes: 150})
	d.initial = snap
	tt := ui.NewTester(Root(d), 900, 1280)
	defer tt.Close()
	tt.SetLocale("zh-Hans")
	waitForText(t, tt, "Terminal")
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(label, err)
		}
	}
	click("应用")
	click("筛选应用排行")
	tt.Type("Terminal,Zed,Chrome")
	waitForText(t, tt, "活跃时长 · 按小时")
	click("系统")
	click("性能总览 · CPU")
	if tt.HasText("应用趋势对比") {
		t.Fatal("live table queried history")
	}
	click("历史模式")
	waitForText(t, tt, "CPU · 按小时")
	click("应用趋势对比 · GPU")
	waitForText(t, tt, "GPU · 按小时")
	click("内存")
	waitForText(t, tt, "平均内存占用 · 按小时")
	if u := tt.Untracked(); len(u) > 0 {
		t.Fatal(u)
	}
}

func TestComparisonIdentityAndColors(t *testing.T) {
	f := newAppFilter()
	a, b := comparedApp{"app:/one/Editor.app", "Editor"}, comparedApp{"app:/two/Editor.app", "Editor"}
	if a.matches(b.name, b.id) || !a.matches("editor", "com.example.editor") {
		t.Fatal("incorrect executable identity")
	}
	h := &domain.History{SysApps: []domain.AppResource{{AppID: a.id, Name: a.name}, {AppID: b.id, Name: b.name}}}
	apps := comparisonApps(h, appMatch{terms: []string{"edit"}}, domain.CPU)
	if len(apps) != 2 || apps[0].name == apps[1].name {
		t.Fatal(apps)
	}
	colors := f.trendColors(apps)
	if colors[0] == colors[1] || f.trendColors(apps[1:])[0] != colors[1] {
		t.Fatal(colors)
	}
}
