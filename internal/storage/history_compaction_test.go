package storage

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"shihen/internal/domain"
)

func TestDailyDashboardMatchesExport(t *testing.T) {
	ctx := t.Context()
	loc, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	start := time.Date(2026, 11, 1, 0, 0, 0, 0, loc)
	s := openTest(t, ":memory:")
	var b domain.Batch
	// The two occurrences of 01:00 must be distinct for peak typing speed.
	for i, offset := range []int{61, 121, 203, 1751} {
		ms := start.Add(time.Duration(offset) * time.Minute).UnixMilli()
		b.Keys = append(b.Keys, domain.KeyMinute{MinuteMS: ms, Counts: domain.KeyCounts{Alpha: int64(i + 4)}, ObservedMS: 4000})
		b.System = append(b.System, domain.SystemPoint{AtMS: ms, MemUsed: new(int64(200 + i)), CPUPct: new(float64(i))})
		b.AI.Quotas = append(b.AI.Quotas, domain.Quota{Source: "ai:codex", Scope: "weekly", AtMS: ms, Remaining: new(float64(90 - i))})
	}
	b.Sessions = []domain.Session{{SessionID: "across", Kind: "active", StartMS: start.Add(24*time.Hour + 50*time.Minute).UnixMilli(), EndMS: start.Add(25*time.Hour + time.Minute).UnixMilli(), AppID: new("editor"), AppName: new("Editor")}}
	if err = s.Write(ctx, b); err != nil {
		t.Fatal(err)
	}
	w := domain.Window{FromMS: start.UnixMilli(), ToMS: start.AddDate(0, 0, 3).UnixMilli(), Location: loc}
	full, err := s.Read(ctx, w)
	if err != nil {
		t.Fatal(err)
	}
	if len(full.Hours) != 73 || full.HourlyKeyPeak != 7 {
		t.Fatal(len(full.Hours), full.HourlyKeyPeak)
	}
	full.Hours = nil
	for range 2 {
		view, err := s.ReadDashboard(ctx, w)
		if err != nil || !reflect.DeepEqual(view, full) {
			t.Fatalf("daily view drifted: %v, peak %d, hours %d", err, view.HourlyKeyPeak, len(view.Hours))
		}
	}
	w.ToMS = start.Add(24 * time.Hour).UnixMilli()
	short, err := s.ReadDashboard(ctx, w)
	if err != nil || len(short.Hours) != 24 || len(short.AIIntervals) != 48 || short.HourlyKeyPeak != 6 {
		t.Fatal("short view lost detail", err)
	}
}

func TestIdentityAcrossAppSummaries(t *testing.T) {
	ctx := t.Context()
	s := openTest(t, filepath.Join(t.TempDir(), "apps.db"))
	clock := time.Date(2026, 1, 4, 0, 0, 0, 0, time.UTC)
	legacy := domain.AppResourceMinute{AppID: "proc:Editor", Name: "Editor", MinuteMS: clock.UnixMilli(), Samples: 1, ObservedMS: 1000, CPUMS: 100}
	exe := legacy
	exe.AppID = "exe:editor"
	exe.MinuteMS += 15 * 60000
	if err := s.Write(ctx, domain.Batch{AppResources: []domain.AppResourceMinute{legacy, exe}}); err != nil {
		t.Fatal(err)
	}
	w := domain.Window{FromMS: clock.UnixMilli(), ToMS: clock.AddDate(0, 0, 1).UnixMilli(), Location: time.UTC}
	check := func(s *store) {
		t.Helper()
		h, err := s.Read(ctx, w)
		if err != nil || len(h.SysApps) != 1 || h.SysApps[0].AppID != exe.AppID || h.SysApps[0].CPUMS != 200 {
			t.Fatal("identity changed", err, h.SysApps)
		}
	}
	check(s)
	for _, age := range []int{8, 31} {
		if _, err := s.RollupSystem(ctx, clock.AddDate(0, 0, age)); err != nil {
			t.Fatal(err)
		}
		check(s)
	}
	backup, err := s.Backup(ctx, "manual")
	if err != nil {
		t.Fatal(err)
	}
	target := openTest(t, filepath.Join(t.TempDir(), "result.db"))
	if _, err = target.Restore(ctx, backup, "system"); err != nil {
		t.Fatal(err)
	}
	check(target)
}

func TestCompressedBackupRotationAndRecovery(t *testing.T) {
	ctx := t.Context()
	s := openTest(t, filepath.Join(t.TempDir(), "active.db"))
	if err := s.Write(ctx, domain.Batch{Sessions: []domain.Session{{SessionID: "session", StartMS: 10, EndMS: 20, Kind: "idle"}}}); err != nil {
		t.Fatal(err)
	}
	// Exercise the file-size trigger independently of the number of samples.
	if _, err := s.db.Execute(ctx, "INSERT INTO ai_cursor VALUES('test','k',hex(zeroblob(600000)),0,1)"); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 6, 3, 12, 0, 0, 0, time.UTC)
	for range 2 {
		if err := s.ScheduledBackup(ctx, now); err != nil {
			t.Fatal(err)
		}
	}
	files, err := filepath.Glob(filepath.Join(s.BackupDir(), "*.db.gz"))
	if err != nil || len(files) != 2 {
		t.Fatal("daily and weekly backups", files, err)
	}
	target := openTest(t, filepath.Join(t.TempDir(), "target.db"))
	preview, err := target.PreviewRestore(ctx, files[0], "all")
	if err != nil || preview.Added != 1 {
		t.Fatal(preview, err)
	}
	got, err := target.Restore(ctx, files[1], "all")
	if err != nil || got != preview {
		t.Fatal(got, err)
	}
	raw, err := os.ReadFile(files[0])
	if err != nil {
		t.Fatal(err)
	}
	raw[len(raw)-5] ^= 1
	bad := filepath.Join(t.TempDir(), "corrupt.db.gz")
	if err = os.WriteFile(bad, raw, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = target.PreviewRestore(ctx, bad, "all"); err == nil {
		t.Fatal("corrupt archive accepted")
	}
	for i := 1; i <= 8; i++ {
		if err = s.ScheduledBackup(ctx, now.AddDate(0, 0, i)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err = os.Stat(files[0]); !os.IsNotExist(err) {
		t.Fatal("expired daily retained", err)
	}
	if _, err = target.PreviewRestore(ctx, files[1], "all"); err != nil {
		t.Fatal("weekly backup expired with daily", err)
	}
}
