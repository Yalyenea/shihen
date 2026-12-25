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
	a, b := comparedApp{id: "app:/one/Editor.app", name: "Editor"}, comparedApp{id: "app:/two/Editor.app", name: "Editor"}
	if a.matches(b) || !a.matches(comparedApp{name: "editor", id: "com.example.editor"}) {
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

func TestDesktopComparisonIdentity(t *testing.T) {
	for _, a := range []domain.AppTotal{
		{AppID: "org.example.Editor", Name: "org.example.Editor", ResourceID: "exe:linux"},
		{AppID: "win:c:\\one\\editor.exe", Name: "Editor"},
	} {
		id := a.ResourceID
		if id == "" {
			id = domain.ExecutableID("c:\\one\\editor.exe")
		}
		h := &domain.History{Apps: []domain.AppTotal{a}, SysApps: []domain.AppResource{
			{AppID: id, Name: "Editor"}, {AppID: "exe:other", Name: "Editor"},
		}}
		q := appMatch{pinned: []comparedApp{foregroundApp(a)}}
		got := comparisonApps(h, q, domain.CPU)
		if len(got) != 1 || got[0].id != id {
			t.Fatal(got)
		}
		back := comparisonApps(h, appMatch{pinned: got}, domain.ActivityMonitor)
		if len(back) != 1 || back[0].id != a.AppID {
			t.Fatal(back)
		}
	}
}

func TestKnownExecutableDoesNotMatchConcurrentProcess(t *testing.T) {
	app := foregroundApp(domain.AppTotal{AppID: "Editor", Name: "Editor", ResourceID: "exe:one"})
	concurrent := comparedApp{id: "proc:Editor", name: "Editor"}
	if app.matches(concurrent) || concurrent.matches(app) {
		t.Fatal("unresolved same-name process matched an identified executable")
	}
}

func TestSharedWindowClassDoesNotMatchByName(t *testing.T) {
	a := foregroundApp(domain.AppTotal{AppID: "Editor", Name: "Editor", ResourceAmbiguous: true})
	exe := comparedApp{id: "exe:first", name: "Editor"}
	if a.matches(exe) || exe.matches(a) || !a.matches(a) {
		t.Fatal("shared window class must only match its exact activity ID")
	}
}
