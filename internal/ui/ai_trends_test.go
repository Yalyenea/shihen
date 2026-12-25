package ui

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"shihen/internal/domain"
)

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
