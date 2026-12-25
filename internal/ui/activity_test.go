package ui

import (
	"math"
	"testing"
	"time"

	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/ui"
	"shihen/internal/domain"
)

func TestActivityHeatmap(t *testing.T) {
	now := time.Now()
	today := localDayStart(now)
	days := make([]domain.ActivityDay, 365)
	for i := range days {
		d := today.AddDate(0, 0, i-364)
		days[i] = domain.ActivityDay{StartMS: d.UnixMilli(), EndMS: d.AddDate(0, 0, 1).UnixMilli(), ActiveMS: int64(i*i%11) * 3600000, Keystrokes: int64(i%7) * 183, AITokens: int64(i%13) * 7351, Observed: domain.ActivityMonitor | domain.KeyboardMonitor | domain.AIMonitor}
	}
	dash := newFakeDashboard()
	dash.initial = sampleSnapshot(now.UnixMilli())
	dash.initial.ActivityDays = days
	const width = 1360
	tt := ui.NewTester(RootWithHost(dash, HostActions{KeyboardEnabled: true}), width, 820)
	defer tt.Close()
	tt.SetLocale("zh-Hans")
	tt.SetRegion(i18n.Region{Locale: "zh-Hans-CN", FirstWeekday: time.Monday})
	waitForText(t, tt, "近 365 天")
	tt.Frame()
	tt.Frame()
	box, ok := tt.Find("活动热力图")
	if !ok || box.H < 100 {
		t.Fatal(box, tt.Texts())
	}
	g := layoutHeat(box.W, days, time.Monday, 0)
	if box.W != heatLeft+float32(g.columns)*g.pitch || math.Abs(float64(box.X+box.W/2-width/2)) > 0.5 {
		t.Fatal("heatmap bounds", box)
	}
	if g.columns != 53 || g.hit(heatLeft+g.pitch-1, heatTop+1) != -1 {
		t.Fatal(g)
	}
	click := func(i int) {
		slot := i + g.offset
		tt.ClickAt(ui.Point{X: box.X + heatLeft + float32(slot/7)*g.pitch + 4, Y: box.Y + heatTop + float32(slot%7)*g.pitch + 4})
	}
	click(363)
	if dash.selected != domain.Custom || dash.customFromMS != days[363].StartMS || dash.customToMS != days[363].EndMS {
		t.Fatal("date", dash.selected, dash.customFromMS, box)
	}
	click(363)
	if dash.selected != domain.Today {
		t.Fatal("did not reset")
	}
	tt.Key(0, ui.KeyLeft)
	tt.Key(0, ui.KeyEnter)
	if dash.selected != domain.Custom || dash.customFromMS != days[356].StartMS {
		t.Fatal("keyboard selection", dash.selected, dash.customFromMS)
	}
	if err := tt.Click("活动指标 · 键盘"); err != nil {
		t.Fatal(err)
	}
	tt.Resize(560, 700)
	tt.SetDark(true)
	tt.Frame()
	tt.Frame()

	if err := tt.Click("查看更早的周"); err != nil {
		t.Fatal(err)
	}
	tt.SetLocale("en")
	waitForText(t, tt, "Last 365 days")
	if u := tt.Untracked(); len(u) > 0 {
		t.Fatal(u)
	}
}

func TestOverviewRankingAndScale(t *testing.T) {
	rows := []domain.AITotal{}
	for i := range 7 {
		rows = append(rows, domain.AITotal{AIGroup: domain.AIGroup{Agent: "qoder", Model: string(rune('a' + i))}, InputTokens: new(int64(i))})
	}
	rows = append(rows, domain.AITotal{AIGroup: domain.AIGroup{Agent: "qoder", Model: "b", Account: "other"}, OutputTokens: new(int64(9))})
	top := overviewTopAI(rows)
	if len(top) != 5 || top[0].model != "b" || top[0].input != 1 || top[1].model != "g" {
		t.Fatal(top)
	}
	a := activityStats([]domain.ActivityDay{{Keystrokes: 1}, {Keystrokes: 2}, {Keystrokes: 3}, {Keystrokes: 1000}, {Keystrokes: 0}}, domain.KeyboardMonitor)
	if a.level(0) != 0 || a.level(1) != 1 || a.level(1000) != 4 || a.total != 1006 {
		t.Fatal(a)
	}
}

func TestExportRangeAndScopedClear(t *testing.T) {
	d := newFakeDashboard()
	d.initial = sampleSnapshot(time.Now().UnixMilli())
	exported := make(chan domain.Window, 1)
	tt := ui.NewTester(RootWithHost(d, HostActions{ExportData: func(_ string, w domain.Window) (string, error) { exported <- w; return "demo.csv", nil }}), 980, 1450)
	defer tt.Close()
	tt.SetLocale("zh-Hans")
	waitForText(t, tt, "Terminal")
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	click("设置")
	click("存储")
	click("导出历史")
	click("时间范围")
	click("过去 24 小时")
	click("导出 CSV")
	waitForText(t, tt, "demo.csv")
	if w := <-exported; w.Range != domain.Last24Hours || d.selected != domain.Today {
		t.Fatal(w, d.selected)
	}
	click("清理历史")
	click("清空范围 · 键盘")
	click("清空数据")
	if !tt.HasText("「键盘」") {
		t.Fatal(tt.Texts())
	}
	click("确认清空")
	waitForText(t, tt, "已清空本地数据")
	if d.clearedScope != "keys" {
		t.Fatal(d.clearedScope)
	}
}

func TestDetailActivity(t *testing.T) {
	d := newFakeDashboard()
	now := time.Now()
	d.initial = sampleSnapshot(now.UnixMilli())
	today := localDayStart(now)
	days := make([]domain.ActivityDay, 365)
	for i := range days {
		start := today.AddDate(0, 0, i-364)
		days[i] = domain.ActivityDay{StartMS: start.UnixMilli(), EndMS: start.AddDate(0, 0, 1).UnixMilli(), ActiveMS: 3600000 * int64(i%8), Keystrokes: 2, AITokens: 10, Observed: domain.ActivityMonitor | domain.KeyboardMonitor | domain.AIMonitor}
	}
	days[0].Apps = map[string]domain.AppActivity{"old": {Name: "Archive", ActiveMS: 1800000}}
	days[0].ActiveMS = 1800000
	days[0].TokensByAgent = map[string]int64{"pi": 4, "codex": 6}
	d.initial.ActivityDays = days
	tt := ui.NewTester(RootWithHost(d, HostActions{KeyboardEnabled: true}), 960, 810)
	defer tt.Close()
	tt.SetLocale("zh-Hans")
	waitForText(t, tt, "近 365 天")
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(label, err, tt.Texts())
		}
	}
	check := func(text string) {
		t.Helper()
		if !tt.HasText(text) {
			t.Fatal(text, tt.Texts())
		}
	}
	click("应用")
	tt.Frame()
	click("按应用查看活动")
	click("Archive")
	check("30m · 1 天有活动")
	click("近 365 天 · 活跃时长")
	if _, ok := tt.Find("活动热力图"); ok {
		t.Fatal("did not collapse")
	}
	click("键盘")
	check("730 · 365 天有活动")
	click("应用")
	if _, ok := tt.Find("活动热力图"); ok {
		t.Fatal("lost collapse state")
	}
	click("展开 · 近 365 天 · 活跃时长")
	check("30m · 1 天有活动")
	click("按应用查看活动")
	click("全部应用")
	check("全部应用")
	if days[0].ActiveMS != 1800000 || days[1].ActiveMS != 3600000 {
		t.Fatal("filtered shared activity days")
	}
	click("AI")
	click("AI来源:Pi")
	check("4 · 1 天有活动")
	click("AI来源:全部")
	check("3,650 · 365 天有活动")
	tt.Resize(560, 780)
	tt.SetDark(true)
	tt.Frame()
	click("应用")
	tt.Frame()
	if len(tt.Untracked()) > 0 {
		t.Fatal(tt.Untracked())
	}
}
