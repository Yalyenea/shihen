package storage

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/plugins/sqlite"
	"shihen/internal/domain"
)

func TestBackupRotationProtectsManualAndOtherDatabases(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	s := openTest(t, filepath.Join(dir, "main.db"))
	if err := s.SetBackupDir(filepath.Join(dir, "my backups")); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.Local)
	if err := s.ScheduledBackup(ctx, now); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(s.BackupDir())
	if err != nil || len(entries) != 0 {
		t.Fatal(err, entries)
	}
	if err := s.Write(ctx, domain.Batch{Sessions: []domain.Session{{SessionID: "one", StartMS: 1, EndMS: 2, Kind: "idle"}}}); err != nil {
		t.Fatal(err)
	}
	manual, err := s.Backup(ctx, "manual")
	if err != nil {
		t.Fatal(err)
	}
	other := filepath.Join(s.BackupDir(), "shihen-foreign-daily-1990-01-01.db")
	if err := os.WriteFile(other, []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	for i := range 40 {
		if err := s.ScheduledBackup(ctx, now.AddDate(0, 0, i)); err != nil {
			t.Fatal(err)
		}
	}
	entries, err = os.ReadDir(s.BackupDir())
	if err != nil || len(entries) != 13 {
		t.Fatal(err, entries)
	}
	for _, path := range []string{manual, other} {
		if _, err := os.Stat(path); err != nil {
			t.Fatal(err)
		}
	}
	daily, weekly := 0, 0
	for _, e := range entries {
		if e.Name() == filepath.Base(other) {
			continue
		}
		if strings.Contains(e.Name(), "-daily-") {
			daily++
		}
		if strings.Contains(e.Name(), "-weekly-") {
			weekly++
		}
	}
	if daily != 7 || weekly != 4 {
		t.Fatal(daily, weekly)
	}
	if err := s.SetBackupDir(""); err != nil || s.BackupDir() != filepath.Join(dir, "backups") {
		t.Fatal(err, s.BackupDir())
	}
}

func TestRestoreScopesAndIdentityConflicts(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	s := openTest(t, filepath.Join(dir, "source.db"))
	batch := domain.Batch{
		Sessions:     []domain.Session{{SessionID: "one", StartMS: 1, EndMS: 20, Kind: "idle"}, {SessionID: "two", StartMS: 20, EndMS: 40, Kind: "idle"}},
		Keys:         []domain.KeyMinute{{ObservedMS: 2, KeyCodes: map[int]int64{1: 2}}, {MinuteMS: 60000, ObservedMS: 2, KeyCodes: map[int]int64{1: 3}}},
		System:       []domain.SystemPoint{{AtMS: 2, CPUPct: new(50.0)}},
		AppResources: []domain.AppResourceMinute{{AppID: "src", Name: "Old", MinuteMS: 0, Samples: 2, ObservedMS: 1000, CPUMS: 30}},
		AI: domain.AIPage{
			Usage: []domain.Usage{
				{AIGroup: domain.AIGroup{Source: "a", Model: "old"}, EventID: "12345678-one", AtMS: 100, InputTokens: new(int64(20))},
				{AIGroup: domain.AIGroup{Source: "a", Model: "old"}, EventID: "12345678-two", AtMS: 101, InputTokens: new(int64(21))},
			},
			Quotas: []domain.Quota{{Source: "a", Scope: "day", AtMS: 101, Remaining: new(25.0)}},
		},
	}
	if err := s.Write(ctx, batch); err != nil {
		t.Fatal(err)
	}
	path, err := s.Backup(ctx, "manual")
	if err != nil {
		t.Fatal(err)
	}
	dst := openTest(t, filepath.Join(dir, "dest.db"))
	batch.Sessions = []domain.Session{{SessionID: "other", StartMS: 3, EndMS: 9, Kind: "idle"}}
	batch.Keys = []domain.KeyMinute{{ObservedMS: 5, KeyCodes: map[int]int64{2: 9}}}
	batch.AI.Usage = batch.AI.Usage[:1]
	batch.AI.Usage[0].Model = "current"
	batch.AI.Usage[0].InputTokens = new(int64(50))
	batch.AI.Quotas[0].Source = "b"
	batch.AI.Quotas[0].Remaining = new(12.0)
	batch.AppResources[0].AppID = "other"
	batch.System = nil
	if err := dst.Write(ctx, batch); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		scope            string
		added, conflicts int64
	}{{"apps", 1, 1}, {"keys", 1, 1}, {"ai", 2, 1}, {"system", 2, 0}} {
		preview, err := dst.PreviewRestore(ctx, path, tc.scope)
		if err != nil || preview.Added != tc.added || preview.Conflicts != tc.conflicts {
			t.Fatal(tc, preview, err)
		}
		result, err := dst.Restore(ctx, path, tc.scope)
		if err != nil || result != preview {
			t.Fatal(tc, result, err)
		}
	}
	result, err := dst.PreviewRestore(ctx, path, "all")
	if err != nil || result.Added != 0 || result.Conflicts != 9 {
		t.Fatal(result, err)
	}
	for _, sql := range []string{
		"SELECT 1 FROM key_code_stats WHERE minute_ms=0 AND key_code=2 AND hits=9",
		"SELECT 1 FROM key_code_stats WHERE minute_ms=60000 AND key_code=1 AND hits=3",
		"SELECT 1 WHERE NOT EXISTS(SELECT 1 FROM key_code_stats WHERE minute_ms=0 AND key_code=1)",
		"SELECT 1 FROM ai_usage a JOIN ai_series s ON a.series=s.id WHERE a.input_tokens=50 AND s.model='current'",
		"SELECT 1 FROM ai_usage a JOIN ai_series s ON a.series=s.id WHERE a.input_tokens=21 AND s.model='old'",
		"SELECT 1 FROM ai_quota a JOIN ai_quota_series s ON s.id=a.series JOIN ai_quota_state q ON a.state=q.id WHERE s.source='a' AND q.remaining=25",
		"SELECT 1 FROM app_sys_metrics a JOIN resource_apps r ON r.id=a.app_key WHERE r.app_id='src' AND a.cpu_ms=30",
		"SELECT 1 WHERE NOT EXISTS(SELECT 1 FROM pragma_foreign_key_check)",
	} {
		if r, err := dst.db.Query(ctx, sql); err != nil || len(r.Values) != 1 {
			t.Fatal(sql, r.Values, err)
		}
	}
	if err := dst.Clear(ctx, "apps"); err != nil {
		t.Fatal(err)
	}
	match, err := filepath.Glob(filepath.Join(dst.BackupDir(), "shihen-clear-*"))
	if err != nil || len(match) != 1 {
		t.Fatal(err, match)
	}
	if r, err := dst.Restore(ctx, match[0], "apps"); err != nil || r.Added != 2 {
		t.Fatal(r, err)
	}
}

func TestRestoreRespectsRolledUpIntervals(t *testing.T) {
	ctx := t.Context()
	s := openTest(t, filepath.Join(t.TempDir(), "history.db"))
	b := domain.Batch{}
	for _, minute := range []int64{0, 15, 45} {
		b.System = append(b.System, domain.SystemPoint{AtMS: minute*60000 + 1, CPUPct: new(3.0)})
		b.AppResources = append(b.AppResources, domain.AppResourceMinute{AppID: "app", Samples: 1, ObservedMS: 1000, MinuteMS: minute * 60000})
	}
	if err := s.Write(ctx, b); err != nil {
		t.Fatal(err)
	}
	path, err := s.Backup(ctx, "manual")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.RollupSystem(ctx, time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}
	if p, err := s.PreviewRestore(ctx, path, "system"); err != nil || p.Added != 0 || p.Conflicts != 6 {
		t.Fatal(p, err)
	}
}

func TestUpgradeSnapshotAndFailedProtection(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	path := filepath.Join(dir, "older.db")
	db, err := sqlite.Open(ctx, path, sqlite.OpenOptions{})
	if err != nil {
		t.Fatal(err)
	}
	for i, sql := range migrations[:11] {
		if err := execMigration(ctx, db, sql, i+1); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.Execute(ctx, "INSERT INTO app_usage VALUES('example',1,10,'idle',NULL,NULL,0)"); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	s := openTest(t, path)
	snapshots, err := filepath.Glob(filepath.Join(s.BackupDir(), fmt.Sprintf("shihen-before-v%d-*.db", len(migrations))))
	if err != nil || len(snapshots) != 1 {
		t.Fatal(err, snapshots)
	}
	src := snapshots[0]
	before, err := os.ReadFile(src)
	if err != nil {
		t.Fatal(err)
	}
	if p, err := s.PreviewRestore(ctx, src, "apps"); err != nil || p.Conflicts != 1 {
		t.Fatal(err, p)
	}
	if after, err := os.ReadFile(src); err != nil || string(before) != string(after) {
		t.Fatal("snapshot was changed", err)
	}
	if _, err := s.PreviewRestore(ctx, path, "apps"); err == nil {
		t.Fatal("live DB accepted")
	}
	if _, err := s.Restore(ctx, src, "wrong"); err == nil {
		t.Fatal("bad scope accepted")
	}
	s.backupDir = src
	if err := s.Clear(context.Background(), "apps"); err == nil {
		t.Fatal("cleared despite protection failure")
	}
	if st, err := s.Stats(ctx); err != nil || st.AppRows != 1 {
		t.Fatal(err, st)
	}
}

func TestRestoreRollbackAcrossCategories(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	src := openTest(t, filepath.Join(dir, "source.db"))
	if err := src.Write(ctx, domain.Batch{
		Sessions: []domain.Session{{SessionID: "one", StartMS: 1, EndMS: 20, Kind: "idle"}},
		Keys:     []domain.KeyMinute{{ObservedMS: 10}},
	}); err != nil {
		t.Fatal(err)
	}
	path, err := src.Backup(ctx, "manual")
	if err != nil {
		t.Fatal(err)
	}
	dst := openTest(t, filepath.Join(dir, "target.db"))
	if _, err := dst.db.Execute(ctx, `CREATE TRIGGER reject BEFORE INSERT ON key_stats BEGIN SELECT RAISE(ABORT,'reject'); END`); err != nil {
		t.Fatal(err)
	}
	if _, err := dst.Restore(ctx, path, "all"); err == nil {
		t.Fatal("failed merge succeeded")
	}
	if stats, err := dst.Stats(ctx); err != nil || stats.KeyRows != 0 || stats.AppRows != 0 {
		t.Fatal(stats, err)
	}
	if _, err := dst.db.Execute(ctx, "DROP TRIGGER reject"); err != nil {
		t.Fatal(err)
	}
	if p, err := dst.Restore(ctx, path, "all"); err != nil || p.Added != 2 {
		t.Fatal(p, err)
	}
}
