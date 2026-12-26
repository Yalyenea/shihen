package ui

import (
	"testing"
	"time"

	"shihen/internal/domain"

	"github.com/egoist/mygo/ui"
)

func TestAIAllTimeAndQuotaStatus(t *testing.T) {
	d := newFakeDashboard()
	snap := sampleSnapshot(time.Now().UnixMilli())
	snap.Status = []domain.Status{{Source: "ai:agy", Capability: "quota", State: domain.Error, Detail: "quota_refresh"}}
	snap.History.AI = append(snap.History.AI, domain.AITotal{
		AIGroup: domain.AIGroup{Source: "ai:claude", Agent: "claude", Model: "sonnet"}, DailyTokens: 12345,
	})
	snap.History.PartialAI = true
	d.initial = snap
	host := HostActions{AIAgents: []string{"agy"}, AISettings: domain.AISettings{EnabledAgents: []string{"agy"}}, SetAI: func(domain.AISettings) {}}
	tt := ui.NewTester(RootWithHost(d, host), 980, 1450)
	defer tt.Close()
	tt.SetLocale("en")
	waitForText(t, tt, "Collection status")
	click := func(name string) {
		t.Helper()
		if err := tt.Click(name); err != nil {
			t.Fatal(name, err, tt.Texts())
		}
	}
	if tt.HasText("Could not refresh quota") {
		t.Fatal(tt.Texts())
	}
	click("AI")
	tt.SetDark(true)
	tt.Resize(560, 1450)
	waitForText(t, tt, "sonnet")
	if !tt.HasText(fmtCount(12345)) || tt.HasText("daily summaries") || tt.HasText("30-minute intervals") || tt.HasText("Recorded estimates") || tt.HasText("Could not refresh quota") {
		t.Fatal(tt.Texts())
	}
	click("Date range")
	click("All time")
	if d.selected != domain.AllTime {
		t.Fatal(d.selected)
	}
	click("Collection status")
	waitForText(t, tt, "Antigravity CLI (agy)")
	if len(tt.Untracked()) > 0 {
		t.Fatal(tt.Untracked())
	}
}

func TestQuotaTrendOnlyWeekly(t *testing.T) {
	var qs []domain.Quota
	add := func(agent, scope string) {
		qs = append(qs, domain.Quota{Source: "ai:" + agent, Scope: scope, UsedPct: new(30.0)})
	}
	add("codex", "weekly")
	add("codex", "custom:10080m")
	add("claude", "weekly_all")
	add("agy", "3p-weekly")
	add("agy", "gemini-weekly")
	weekly := len(qs)
	add("codex", "codex:300m")
	add("claude", "session")
	add("agy", "3p-5h")
	add("agy", "gemini-5h")
	add("qoder-cn", "Credits")
	keys, tracks := quotaHistory([]domain.Bucket{{QuotaPoints: qs}}, "all")
	if len(keys) != weekly || len(tracks) != weekly {
		t.Fatal(keys)
	}
	for _, q := range qs[:weekly] {
		if tracks[trackOf(q)] == nil {
			t.Fatal("missing weekly track", q.Scope)
		}
	}
	if keys, _ := quotaHistory([]domain.Bucket{{QuotaPoints: qs[weekly:]}}, "agy"); len(keys) != 0 {
		t.Fatal("short-only selection should have no chart", keys)
	}
}

func TestQuotaTrendResetAndMissing(t *testing.T) {
	q := domain.Quota{Source: "ai:codex", Scope: "weekly", AtMS: 10, UsedPct: new(60.0), ResetMS: new(int64(40))}
	next := q
	next.AtMS = 42
	next.UsedPct = new(1.0)
	next.ResetMS = new(int64(100))
	slots := []domain.Bucket{{QuotaPoints: []domain.Quota{q}}, {QuotaPoints: []domain.Quota{next}}, {}}
	keys, tracks := quotaHistory(slots, "codex")
	series := tracks[trackOf(q)]
	if len(keys) != 1 || series[0].Value != 40 || !series[1].Break || series[1].Value != 99 || series[2].HasData {
		t.Fatal(keys, series)
	}
	if keys, _ := quotaHistory(slots, "pi"); len(keys) != 0 {
		t.Fatal(keys)
	}
	// A new window can start before the previously projected reset.
	slots[0].QuotaPoints[0].ResetMS = new(int64(10000))
	slots[1].QuotaPoints[0].ResetMS = new(int64(20000))
	_, tracks = quotaHistory(slots, "all")
	if !tracks[trackOf(q)][1].Break {
		t.Fatal("early replenishment connected across reset")
	}
	slots[1].QuotaPoints[0].UsedPct = new(59.0)
	_, tracks = quotaHistory(slots, "all")
	if tracks[trackOf(q)][1].Break {
		t.Fatal("reset time drift split a series")
	}
}

func TestHistoryChartModes(t *testing.T) {
	d := newFakeDashboard()
	snap := sampleSnapshot(time.Now().UnixMilli())
	snap.History.Hours[0].QuotaPoints = []domain.Quota{{Source: "ai:codex", Scope: "weekly", UsedPct: new(20.0)}}
	d.initial = snap
	tt := ui.NewTester(Root(d), 850, 1800)
	defer tt.Close()
	tt.SetLocale("zh-Hans")
	waitForText(t, tt, "Terminal")
	for _, label := range []string{"AI", "AI趋势:输入与输出", "AI趋势:含缓存", "柱状", "折线"} {
		if err := tt.Click(label); err != nil {
			t.Fatal(label, err, tt.Texts())
		}
	}
	if !tt.HasText("剩余额度趋势") || !tt.HasText("用量趋势") {
		t.Fatal(tt.Texts())
	}
}
