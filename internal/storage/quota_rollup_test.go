package storage

import (
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/plugins/sqlite"
	"shihen/internal/domain"
)

func TestQuotaSizeRollup(t *testing.T) {
	ctx := t.Context()
	loc := time.FixedZone("NPT", (5*60+45)*60)
	start := time.Date(2026, 8, 1, 0, 0, 0, 0, loc)
	now := start.AddDate(0, 0, 10).Add(22 * time.Minute)
	path := filepath.Join(t.TempDir(), "quota.db")
	s := openTest(t, path)
	write := func(points ...domain.Quota) {
		t.Helper()
		if err := s.Write(ctx, domain.Batch{AI: domain.AIPage{Quotas: points}}); err != nil {
			t.Fatal(err)
		}
	}
	point := func(minute, reset int) domain.Quota {
		return domain.Quota{Source: "ai:codex", Scope: "weekly", AtMS: start.Add(time.Duration(minute) * time.Minute).UnixMilli(), Remaining: new(float64(minute % 100)), Unit: new("percent"), ResetMS: new(start.Add(time.Duration(reset) * time.Minute).UnixMilli())}
	}
	// Different cycles in a single local half-hour, a gap, then fresh samples.
	for _, m := range []int{1, 3, 8, 9, 14, 18, 29, 30, 41, 57, 120, 125, 131, 7*1440 + 1, 8*1440 + 1, 8*1440 + 2, 8*1440 + 3} {
		reset := 9
		if m >= 9 {
			reset = 12 * 1440
		}
		write(point(m, reset))
	}
	read := func() domain.History {
		t.Helper()
		h, err := s.Read(ctx, domain.Window{FromMS: start.UnixMilli(), ToMS: start.Add(3 * time.Hour).UnixMilli(), Location: loc})
		if err != nil {
			t.Fatal(err)
		}
		return h
	}
	query := func(sql string) int64 {
		t.Helper()
		rows, err := s.db.Query(ctx, sql)
		if err != nil {
			t.Fatal(err)
		}
		return rows.Values[0][0].(int64)
	}
	if more, err := s.CompactQuotas(ctx, now); err != nil || more || query("SELECT count(*) FROM ai_quota") != 17 {
		t.Fatal("small database was summarized", more, err)
	}
	// Force the byte threshold with a dense series. Count alone must not
	// decide whether a half-hour is eligible.
	_, err := s.db.Execute(ctx, "INSERT INTO ai_quota_series(source,provider,account,scope) VALUES('ai:codex','','','codex:300m')")
	if err != nil {
		t.Fatal(err)
	}
	_, err = s.db.Execute(ctx, `WITH RECURSIVE seq(n) AS (SELECT 1 UNION ALL SELECT n+1 FROM seq WHERE n<75000)
 INSERT INTO ai_quota SELECT 2,?+n*20,1 FROM seq`, start.UnixMilli())
	if err != nil {
		t.Fatal(err)
	}
	curve := func() []domain.Bucket {
		t.Helper()
		w := domain.Window{FromMS: start.Add(2 * time.Minute).UnixMilli(), ToMS: start.Add(9 * 24 * time.Hour).UnixMilli(), Location: loc}
		slots, err := s.ReadQuotaTrend(ctx, w, point(1, 9))
		if err != nil || len(slots) != 432 || slots[0].StartMS != w.FromMS || slots[431].EndMS != w.ToMS || len(slots[0].QuotaPoints) != 1 || slots[0].QuotaPoints[0].AtMS != point(29, 0).AtMS || len(slots[2].QuotaPoints) != 0 || len(slots[336].QuotaPoints) != 1 {
			t.Fatal("unexpected quota series or gap", err, len(slots))
		}
		return slots
	}
	beforeCurve := curve()
	before := read()
	if _, err = s.db.Execute(ctx, "CREATE TEMP TRIGGER reject_trim BEFORE DELETE ON ai_quota BEGIN SELECT RAISE(ABORT,'reject'); END"); err != nil {
		t.Fatal(err)
	}
	if _, err = s.CompactQuotas(ctx, now); err == nil || query("SELECT quota_before_ms FROM ai_history") != 0 || query("SELECT count(*) FROM ai_quota") != 75017 {
		t.Fatal("failed batch did not roll back", err)
	}
	if _, err = s.db.Execute(ctx, "DROP TRIGGER reject_trim"); err != nil {
		t.Fatal(err)
	}
	more, err := s.CompactQuotas(ctx, now)
	if err != nil || !more {
		t.Fatal("next batch", more, err)
	}
	if err = s.Close(); err != nil {
		t.Fatal(err)
	}
	s = openTest(t, path)
	finish := func() {
		t.Helper()
		for range 10 {
			more, err := s.CompactQuotas(ctx, now)
			if err != nil {
				t.Fatal(err)
			}
			if !more {
				return
			}
		}
		t.Fatal("compaction did not settle")
	}
	finish()
	if !reflect.DeepEqual(beforeCurve, curve()) {
		t.Fatal("multi-day quota curve changed")
	}
	if after := read(); !reflect.DeepEqual(before, after) {
		t.Fatal("chart or quota boundaries changed")
	}
	check := func(want []int64) {
		t.Helper()
		rows, err := s.db.Query(ctx, "SELECT (at_ms-?)/60000 FROM ai_quota WHERE series=1 ORDER BY at_ms", start.UnixMilli())
		if err != nil {
			t.Fatal(err)
		}
		var actual []int64
		for _, r := range rows.Values {
			actual = append(actual, r[0].(int64))
		}
		if !reflect.DeepEqual(actual, want) {
			t.Fatalf("kept %v, want %v", actual, want)
		}
		// The dense series crosses the 9-minute reset even though the
		// provider kept reporting the same reset time on both sides.
		if query("SELECT count(*) FROM ai_quota WHERE series=2") != 4 || query("SELECT count(*) FROM ai_quota_state WHERE id NOT IN (SELECT state FROM ai_quota)") != 0 {
			t.Fatal("unexpected dense samples or orphan states")
		}
	}
	want := []int64{1, 8, 9, 29, 30, 57, 120, 131, 7*1440 + 1, 8*1440 + 1, 8*1440 + 2, 8*1440 + 3}
	check(want)
	write(point(5, 9), point(58, 12*1440))
	finish()
	want[5] = 58
	check(want)
	if err = s.Clear(ctx, "ai"); err != nil || query("SELECT quota_before_ms FROM ai_history") != 0 {
		t.Fatal("clear did not reset quota maintenance", err)
	}
}

func TestCompactArchiveCursors(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "cursor.db")
	db, err := sqlite.Open(ctx, path, sqlite.OpenOptions{})
	if err != nil {
		t.Fatal(err)
	}
	for i, sql := range migrations[:16] {
		if err = execMigration(ctx, db, sql, i+1); err != nil {
			t.Fatal(err)
		}
	}
	key := strings.Repeat("a3", 32)
	active := `{"Salt":"local","File":"active","Total":{"input":10},"UsageVersion":2}`
	archived := `{"Salt":"local","File":"archive","Model":"model","Session":"session","Total":{"input":10},"UsageVersion":2,"ZstdComplete":true}`
	if _, err = db.Execute(ctx, `INSERT INTO ai_cursor VALUES('ai:codex',?, ?,100,1),('ai:codex','open',?,101,2),('ai:codex','other','opaque',2,3)`, key, archived, active); err != nil {
		t.Fatal(err)
	}
	if err = db.Close(); err != nil {
		t.Fatal(err)
	}
	s := openTest(t, path)
	cs, err := s.LoadCursors(ctx, "ai:codex")
	if err != nil || len(cs) != 3 {
		t.Fatal(err, len(cs))
	}
	if cs[0].StreamHash != key || cs[0].Generation != `{"Salt":"local","File":"archive","UsageVersion":2,"ZstdComplete":true}` || cs[1].Generation != active || cs[2].Generation != "opaque" {
		t.Fatal("incorrect checkpoint migration", cs)
	}
	cs[0].Position++
	if err = s.Write(ctx, domain.Batch{AI: domain.AIPage{Cursors: cs}}); err != nil {
		t.Fatal(err)
	}
	if got, err := s.LoadCursors(ctx, "ai:codex"); err != nil || !reflect.DeepEqual(got, cs) {
		t.Fatal("cursor identity changed on replay", err)
	}
}
