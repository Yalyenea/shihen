package storage

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/egoist/mygo/plugins/sqlite"
	"shihen/internal/domain"
)

func (s *store) backupRoot() string {
	if s.backupDir != "" {
		return s.backupDir
	}
	return domain.DefaultBackupDir(s.path)
}

func (s *store) BackupDir() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.backupRoot()
}

func (s *store) SetBackupDir(dir string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if dir != "" && !filepath.IsAbs(dir) {
		return errors.New("backup directory must be an absolute path")
	}
	if dir == "" {
		dir = domain.DefaultBackupDir(s.path)
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".shihen-probe-*")
	if err != nil {
		return err
	}
	if err := errors.Join(f.Close(), os.Remove(f.Name())); err != nil {
		return err
	}
	s.backupDir = dir
	return nil
}

func (s *store) beforeUpgrade(ctx context.Context) error {
	rows, err := s.db.Query(ctx, "PRAGMA user_version")
	if err != nil {
		return err
	}
	if v := rows.Values[0][0].(int64); v > 0 && v < int64(len(migrations)) {
		if _, err := s.backupLocked(ctx, fmt.Sprintf("before-v%d", len(migrations))); err != nil {
			return fmt.Errorf("backup before upgrade: %w", err)
		}
	}
	return nil
}

func (s *store) Backup(ctx context.Context, reason string) (string, error) {
	if reason != "manual" && reason != "retention" {
		return "", fmt.Errorf("unknown backup reason %q", reason)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.backupLocked(ctx, reason)
}

func (s *store) backupLocked(ctx context.Context, reason string) (string, error) {
	return s.snapshot(ctx, "shihen-"+reason+"-"+time.Now().Format("20060102-150405")+"-", "")
}

// Snapshot only the main file after all WAL frames have reached it. Keep
// SQLite's writer reservation while copying, including during upgrades.
func (s *store) snapshot(ctx context.Context, prefix, name string) (string, error) {
	if s.pages == nil {
		return "", errors.New("backup requires an open file database")
	}
	dir := s.backupRoot()
	if err := os.MkdirAll(dir, 0700); err != nil {
		return "", err
	}
	file, err := os.CreateTemp(dir, "."+prefix+"*.tmp")
	if err != nil {
		return "", err
	}
	tmp := file.Name()
	defer os.Remove(tmp)
	var n int64
	check, err := s.db.Query(ctx, "PRAGMA wal_checkpoint(TRUNCATE)")
	if err == nil && (check.Values[0][0] != int64(0) || check.Values[0][1] != check.Values[0][2]) {
		err = errors.New("backup checkpoint busy")
	}
	if err == nil {
		err = s.db.TransactionFunc(ctx, func(*sqlite.Tx) error {
			info, e := s.pages.Stat()
			if e != nil {
				return e
			}
			n, e = io.CopyN(file, io.NewSectionReader(s.pages, 0, info.Size()), info.Size())
			return e
		})
	}
	if err == nil {
		err = file.Sync()
	}
	if err = errors.Join(err, file.Close()); err != nil {
		return "", err
	}
	if n == 0 {
		return "", errors.New("empty source database")
	}
	if err := verifySnapshot(ctx, tmp); err != nil {
		return "", err
	}
	if name != "" && n >= compressBackupAt {
		path := filepath.Join(dir, name+".gz")
		if err := archiveSnapshot(tmp, path); err != nil {
			return "", err
		}
		return path, nil
	}
	if name == "" {
		name = strings.TrimSuffix(strings.TrimPrefix(filepath.Base(tmp), "."), ".tmp") + ".db"
	}
	path := filepath.Join(dir, name)
	if err := os.Rename(tmp, path); err != nil {
		return "", err
	}
	return path, nil
}

func verifySnapshot(ctx context.Context, path string) error {
	db, err := sqlite.Open(ctx, path, sqlite.OpenOptions{})
	if err != nil {
		return err
	}
	return errors.Join(checkBackup(ctx, db), db.Close())
}

func checkBackup(ctx context.Context, db *sqlite.DB) error {
	if _, err := db.Execute(ctx, "PRAGMA trusted_schema=OFF"); err != nil {
		return err
	}
	rows, err := db.Query(ctx, "PRAGMA quick_check(1)")
	if err != nil {
		return err
	}
	if len(rows.Values) != 1 || rows.Values[0][0] != "ok" {
		return errors.New("backup integrity check failed")
	}
	return nil
}

// Only rotate the files belonging to this machine and database. Multiple
// installations may share the same user-selected cloud directory.
func (s *store) ScheduledBackup(ctx context.Context, now time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.file {
		return nil
	}
	rows, err := s.db.Query(ctx, `SELECT EXISTS(
 SELECT 1 FROM app_usage UNION ALL SELECT 1 FROM key_stats UNION ALL SELECT 1 FROM sys_metrics
 UNION ALL SELECT 1 FROM system_anomaly UNION ALL SELECT 1 FROM app_sys_metrics UNION ALL SELECT 1 FROM ai_space UNION ALL SELECT 1 FROM ai_alert UNION ALL SELECT 1 FROM ai_daily UNION ALL SELECT 1 FROM ai_usage UNION ALL SELECT 1 FROM ai_quota
 UNION ALL SELECT 1 FROM api_samples UNION ALL SELECT 1 FROM api_days)`)
	if err != nil || rows.Values[0][0] == int64(0) {
		return err
	}
	host, err := os.Hostname()
	if err != nil {
		return err
	}
	path, err := filepath.Abs(s.path)
	if err != nil {
		return err
	}
	id := sha256.Sum256([]byte(host + "\x00" + path))
	prefix := fmt.Sprintf("shihen-%x-", id[:6])
	year, week := now.ISOWeek()
	var today string
	for _, plan := range []struct {
		label, stamp, pattern string
		keep                  int
	}{
		{"daily", now.Format(time.DateOnly), `\d{4}-\d{2}-\d{2}`, 7},
		{"weekly", fmt.Sprintf("%04d-W%02d", year, week), `\d{4}-W\d{2}`, 4},
	} {
		head := prefix + plan.label + "-"
		name := head + plan.stamp + ".db"
		dir := s.backupRoot()
		path := filepath.Join(dir, name)
		exists, err := scheduledExists(path)
		if err != nil {
			return err
		}
		if !exists {
			linked, err := linkArchive(today, path)
			if err != nil {
				return err
			}
			if !linked {
				today, err = s.snapshot(ctx, head, name)
				if err != nil {
					return err
				}
			}
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			return err
		}
		pattern := regexp.MustCompile("^" + head + plan.pattern + `\.db(\.gz)?$`)
		for i := len(entries) - 1; i >= 0; i-- {
			entry := entries[i]
			if entry.Type().IsRegular() && pattern.MatchString(entry.Name()) {
				plan.keep--
				if plan.keep < 0 {
					if err := os.Remove(filepath.Join(dir, entry.Name())); err != nil {
						return err
					}
				}
			}
		}
	}
	return nil
}
