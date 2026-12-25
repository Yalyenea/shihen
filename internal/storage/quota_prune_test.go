package storage

import (
	"testing"

	"shihen/internal/domain"
)

func TestPruneQuotaStates(t *testing.T) {
	s := openTest(t, ":memory:")
	ctx := t.Context()
	sample := func(scope string, at int64, remaining float64) domain.Quota {
		return domain.Quota{Source: "ai:codex", Scope: scope, AtMS: at, Remaining: &remaining}
	}
	page := domain.AIPage{Quotas: []domain.Quota{
		sample("hourly", 1, 50), sample("hourly", 2, 20), sample("hourly", 3, 10),
		sample("weekly", 4, 50), sample("weekly", 5, 30),
	}}
	if err := s.Write(ctx, domain.Batch{AI: page}); err != nil {
		t.Fatal(err)
	}
	query := func(sql string) int64 {
		t.Helper()
		rows, err := s.db.Query(ctx, sql)
		if err != nil {
			t.Fatal(err)
		}
		return rows.Values[0][0].(int64)
	}
	check := func(samples, states, series int64) {
		t.Helper()
		for table, want := range map[string]int64{"ai_quota": samples, "ai_quota_state": states, "ai_quota_series": series} {
			if got := query("SELECT count(*) FROM " + table); got != want {
				t.Fatalf("%s rows = %d, want %d", table, got, want)
			}
		}
		if query("SELECT count(*) FROM sqlite_schema WHERE name='ai_quota_prune'") != 0 {
			t.Fatal("quota pruning index survived the transaction")
		}
	}
	// The earliest state is still used by another series at the next cutoff.
	version := query("PRAGMA schema_version")
	if err := s.Prune(ctx, 2); err != nil {
		t.Fatal(err)
	}
	check(4, 4, 2)
	if query("PRAGMA schema_version") != version {
		t.Fatal("created an index without any orphaned states")
	}
	if _, err := s.db.Execute(ctx, `CREATE TEMP TRIGGER reject_prune BEFORE DELETE ON ai_quota_state
 WHEN EXISTS(SELECT 1 FROM main.sqlite_schema WHERE name='ai_quota_prune')
 BEGIN SELECT RAISE(ABORT,'reject prune'); END`); err != nil {
		t.Fatal(err)
	}
	if err := s.Prune(ctx, 4); err == nil {
		t.Fatal("expected indexed quota cleanup to abort")
	}
	check(4, 4, 2)
	if _, err := s.db.Execute(ctx, "DROP TRIGGER reject_prune"); err != nil {
		t.Fatal(err)
	}
	if err := s.Prune(ctx, 4); err != nil {
		t.Fatal(err)
	}
	check(2, 2, 1)
	if query("SELECT count(*) FROM ai_quota p JOIN ai_quota_state s ON p.state=s.id WHERE p.at_ms=4 AND s.remaining=50") != 1 {
		t.Fatal("lost shared state at cutoff")
	}
	if err := s.Prune(ctx, 6); err != nil {
		t.Fatal(err)
	}
	check(0, 0, 0)
}
