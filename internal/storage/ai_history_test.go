package storage

import (
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"shihen/internal/domain"
)

func TestUsageFullIdentityAndHistoryReplay(t *testing.T) {
	s := openTest(t, ":memory:")
	ctx := t.Context()
	event := func(source, end string, n int64) domain.Usage {
		return domain.Usage{AIGroup: domain.AIGroup{Source: source, Agent: "codex", Provider: "openai"}, EventID: strings.Repeat("01", 31) + end, AtMS: 1000, InputTokens: new(n)}
	}
	a, b, c := event("ai:codex", "01", 10), event("ai:codex", "02", 20), event("other", "01", 40)
	write := func(p domain.AIPage) {
		t.Helper()
		if err := s.Write(ctx, domain.Batch{AI: p}); err != nil {
			t.Fatal(err)
		}
	}
	check := func(first, second int64) {
		t.Helper()
		h, err := s.Read(ctx, domain.Window{ToMS: 7200000, Location: time.UTC})
		if err != nil || len(h.Hours) != 2 || h.Hours[0].AI.InputTokens != first || h.Hours[1].AI.InputTokens != second {
			t.Fatalf("usage after replay: %v %+v", err, h.Hours)
		}
	}
	write(domain.AIPage{Usage: []domain.Usage{a, b, c, b}})
	check(70, 0)
	a.AtMS = 3600001
	a.InputTokens = new(int64(17))
	write(domain.AIPage{Usage: []domain.Usage{a}})
	check(60, 17)
	write(domain.AIPage{ReplacedCodexIDs: []string{b.EventID}})
	check(40, 17)
	other := event("ai:pi", "03", 13)
	other.Agent, other.OutputTokens = "pi", new(int64(9))
	write(domain.AIPage{Usage: []domain.Usage{other}})
	u, err := s.ReadAITokens(ctx, domain.Window{Range: domain.Today, ToMS: 7200000, Location: time.UTC})
	if err != nil || u.Range != domain.Today || u.Total != 79 || !reflect.DeepEqual(u.ByAgent, map[string]int64{"codex": 57, "pi": 22}) {
		t.Fatal("quick view totals after replay", u, err)
	}
}

func TestQuotaSeriesRetainsSamplesAndUsesLastReading(t *testing.T) {
	s := openTest(t, ":memory:")
	ctx := t.Context()
	sample := func(at int64, v float64) domain.Quota {
		return domain.Quota{Source: "ai:codex", Scope: "weekly", AtMS: at, Remaining: new(v), Capacity: new(100.0)}
	}
	write := func(qs ...domain.Quota) {
		t.Helper()
		if err := s.Write(ctx, domain.Batch{AI: domain.AIPage{Quotas: qs}}); err != nil {
			t.Fatal(err)
		}
	}
	read := func() domain.History {
		t.Helper()
		h, err := s.Read(ctx, domain.Window{ToMS: 10800000, Location: time.UTC})
		if err != nil {
			t.Fatal(err)
		}
		return h
	}
	write(sample(1, 90), sample(2, 90), sample(7200000, 85))
	q, err := s.ReadTray(ctx, domain.Window{Location: time.UTC, ToMS: 2}, domain.TrayQuery{Quotas: true})
	if err != nil || len(q.LiveQuotas) != 1 || *q.LiveQuotas[0].Remaining != 85 || len(q.Quotas) != 0 {
		t.Fatal("tray needs the latest quota even when viewing past history", err, q.LiveQuotas)
	}
	if h := read(); len(h.Hours[0].QuotaPoints) != 1 || h.Hours[0].QuotaPoints[0].AtMS != 2 || len(h.Hours[1].QuotaPoints) != 0 {
		t.Fatal(h.Hours)
	}
	write(sample(3, 87), sample(2, 90))
	h := read()
	if *h.Hours[0].QuotaPoints[0].Remaining != 87 || *h.Days[0].QuotaPoints[0].Remaining != 85 {
		t.Fatal(h.Days)
	}
	rows, err := s.db.Query(ctx, "SELECT (SELECT count(*) FROM ai_quota),(SELECT count(*) FROM ai_quota_state)")
	if err != nil || rows.Values[0][0] != int64(4) || rows.Values[0][1] != int64(3) {
		t.Fatal(err, rows)
	}
}

func TestUsageRollupBoundariesAndReplay(t *testing.T) {
	ctx := t.Context()
	s := openTest(t, ":memory:")
	const half = int64(1800000)
	u := domain.Usage{AIGroup: domain.AIGroup{Source: "ai:codex", Agent: "codex", Model: "m"}, SessionHash: new("abc"), InputTokens: new(int64(12)), OutputTokens: new(int64(5)), Requests: new(int64(1)), CachedTokens: new(int64(4)), ReasoningTokens: new(int64(3)), CacheWriteTokens: new(int64(1))}
	var events []domain.Usage
	for i, at := range []int64{1, half - 1, half, 2*half - 1, 2 * half, 2*half + 5} {
		u.AtMS, u.EventID = at, string(rune('a'+i))
		events = append(events, u)
	}
	events[1].Requests = nil
	events[2].SessionHash = new("other")
	write := func(us ...domain.Usage) {
		t.Helper()
		if err := s.Write(ctx, domain.Batch{AI: domain.AIPage{Usage: us}}); err != nil {
			t.Fatal(err)
		}
	}
	read := func() domain.History {
		t.Helper()
		h, err := s.Read(ctx, domain.Window{ToMS: 3 * half, Location: time.UTC})
		if err != nil {
			t.Fatal(err)
		}
		return h
	}
	write(events...)
	h := read()
	if len(h.AIIntervals) != 3 || h.AIIntervals[0].AI.Events != 2 || h.AIIntervals[0].AI.CountedEvents != 1 || h.Hours[0].AI.Events != 4 || !h.AI[0].PartialRequests || *h.AI[0].Sessions != 2 {
		t.Fatal(h.AIIntervals, h.AI)
	}
	for range 2 {
		if err := s.RollupAI(ctx, time.UnixMilli(2*half+1234)); err != nil {
			t.Fatal(err)
		}
		write(events...)
		if !reflect.DeepEqual(h, read()) {
			t.Fatal("rollup or replay changed dashboard")
		}
	}
	rows, err := s.db.Query(ctx, "select count(*),count(event_id),sum(events) from ai_usage")
	if err != nil || !reflect.DeepEqual(rows.Values[0], []any{int64(5), int64(2), int64(6)}) {
		t.Fatal(err, rows)
	}
	for _, bounds := range [][2]int64{{0, half - 1}, {2, half}} {
		partial, err := s.Read(ctx, domain.Window{FromMS: bounds[0], ToMS: bounds[1], Location: time.UTC})
		if u, err := s.ReadAITokens(ctx, partial.Window); err != nil || u.Total != 0 || len(u.ByAgent) != 0 {
			t.Fatal("split quick view interval", u, err)
		}
		if err != nil || !partial.PartialAI || len(partial.AI) != 0 || len(partial.AISessions) != 0 ||
			partial.AIIntervals[0].AI.Events != 0 || partial.Hours[0].AI.Events != 0 {
			t.Fatal("split interval included", err, partial)
		}
	}
	events[1].InputTokens = new(int64(1000))
	events[4].InputTokens = new(int64(2))
	write(events[1], events[4])
	h = read()
	if u, err := s.ReadAITokens(ctx, h.Window); err != nil || u.Total != 62+*h.AI[0].OutputTokens || u.ByAgent["codex"] != u.Total {
		t.Fatal("quick usage", u, err)
	}
	if *h.AI[0].InputTokens != 62 || h.AIIntervals[0].AI.InputTokens != 24 || h.AIIntervals[2].AI.InputTokens != 14 {
		t.Fatal(h.AIIntervals)
	}
	if err := s.Prune(ctx, half); err != nil {
		t.Fatal(err)
	}
	if h := read(); h.Days[0].AI.Events != 4 || h.AI[0].PartialRequests {
		t.Fatal(h.AI)
	}
}

func TestUsageRestoreAcrossRollup(t *testing.T) {
	dir := t.TempDir()
	ctx := t.Context()
	src := openTest(t, filepath.Join(dir, "source.db"))
	ev := domain.Usage{AIGroup: domain.AIGroup{Source: "ai:test"}, EventID: "one", AtMS: 100, InputTokens: new(int64(1))}
	other := ev
	other.EventID, other.AtMS = "two", 200
	if err := src.Write(ctx, domain.Batch{AI: domain.AIPage{Usage: []domain.Usage{ev, other}}}); err != nil {
		t.Fatal(err)
	}
	raw, err := src.Backup(ctx, "manual")
	if err != nil {
		t.Fatal(err)
	}
	if err := src.RollupAI(ctx, time.Now()); err != nil {
		t.Fatal(err)
	}
	sealed, err := src.Backup(ctx, "manual")
	if err != nil {
		t.Fatal(err)
	}
	for i, path := range []string{raw, sealed} {
		dst := openTest(t, filepath.Join(dir, []string{"one.db", "two.db"}[i]))
		if x, err := dst.Restore(ctx, path, "ai"); err != nil || x.Added != int64(2-i) {
			t.Fatal(x, err)
		}
		for _, dup := range []string{sealed, raw} {
			if x, err := dst.Restore(ctx, dup, "ai"); err != nil || x.Added != 0 {
				t.Fatal(x, err)
			}
		}
		if h, err := dst.Read(ctx, domain.Window{ToMS: 1800000, Location: time.UTC}); err != nil || h.Hours[0].AI.Events != 2 || *h.AI[0].InputTokens != 2 {
			t.Fatal(h, err)
		}
	}
}
