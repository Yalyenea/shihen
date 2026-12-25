package storage

import (
	"path/filepath"
	"testing"
	"time"

	"shihen/internal/domain"
)

func TestStorageGrowthSamples(t *testing.T) {
	ctx := t.Context()
	s := openTest(t, filepath.Join(t.TempDir(), "growth.db"))
	now := time.Now()
	start := domain.DayStart(now, 0)
	record := func(at time.Time) {
		t.Helper()
		if err := s.RecordStorageDay(ctx, at); err != nil {
			t.Fatal(err)
		}
	}
	record(domain.DayStart(now, -30))
	record(domain.DayStart(now, -1))
	record(start)
	if _, err := s.db.Execute(ctx, "INSERT INTO ai_cursor VALUES('a','b',hex(zeroblob(16384)),1,1)"); err != nil {
		t.Fatal(err)
	}
	record(now)
	if _, err := s.db.Execute(ctx, "UPDATE system_rollup SET daily_before=1"); err != nil {
		t.Fatal(err)
	}
	stats, err := s.Stats(ctx)
	if err != nil || len(stats.Growth) != 3 {
		t.Fatal(err, stats.Growth)
	}
	first, base, live := stats.Growth[0], stats.Growth[1], stats.Growth[2]
	if first.Day != domain.DayStart(now, -1).Format(time.DateOnly) || base.MeasuredMS != start.UnixMilli() || base.Space.AIUsage >= live.Space.AIUsage || base.DailyBefore != 0 || live.DailyBefore != 1 {
		t.Fatalf("daily baseline or live reading incorrect: %+v", stats.Growth)
	}
	if live.Space.Used()+live.Space.Free != stats.SizeBytes-stats.JournalBytes {
		t.Fatal("logs included in trend", live)
	}
	if err := s.Prune(ctx, start.UnixMilli()); err != nil {
		t.Fatal(err)
	}
	if stats, err := s.Stats(ctx); err != nil || len(stats.Growth) != 2 {
		t.Fatal(err, stats.Growth)
	}
	if err := s.Clear(ctx, "all"); err != nil {
		t.Fatal(err)
	}
	if stats, err := s.Stats(ctx); err != nil || len(stats.Growth) != 1 {
		t.Fatal(err, stats.Growth)
	}
}
