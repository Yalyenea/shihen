package storage

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo/plugins/sqlite"
	"shihen/internal/domain"
)

type store struct {
	// A history read spans multiple SQL statements. Exclude writes until
	// those statements agree on a single revision, including during export.
	mu        sync.Mutex
	intervals []domain.Bucket
	days      []domain.ActivityDay
	db        *sqlite.DB
	path      string
	file      bool
	pages     *os.File
	backupDir string
}

// Database shares a connection between telemetry and the account manager.
type Database interface {
	domain.Store
	domain.AccountStore
	domain.BackupManager
}

func Open(ctx context.Context, path string) (Database, error) {
	return OpenWithBackups(ctx, path, "")
}

func OpenWithBackups(ctx context.Context, path, dir string) (Database, error) {
	db, err := sqlite.Open(ctx, path, sqlite.OpenOptions{BusyTimeout: time.Second})
	if err != nil {
		return nil, err
	}
	s := &store{db: db, path: path, file: path != "" && path != ":memory:", backupDir: dir}
	if s.file {
		// Closing any descriptor on this inode can release SQLite's POSIX locks.
		// Keep the read-only handle until after SQLite closes.
		s.pages, err = os.Open(path)
		if err != nil {
			return nil, errors.Join(err, db.Close())
		}
		if err := s.beforeUpgrade(ctx); err != nil {
			return nil, errors.Join(err, s.Close())
		}
	}
	if err := initialize(ctx, db, s.file); err != nil {
		return nil, errors.Join(err, s.Close())
	}
	return s, nil
}

func (s *store) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.file {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		_, _ = s.db.Query(ctx, "PRAGMA wal_checkpoint(PASSIVE)")
		cancel()
	}
	err := s.db.Close()
	if s.pages != nil {
		err = errors.Join(err, s.pages.Close())
		s.pages = nil
	}
	return err
}

// ShrinkMemory releases cached time buckets and trims SQLite's page cache
// while no UI surface is open.
func (s *store) ShrinkMemory(ctx context.Context) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.intervals = nil
	s.days = nil
	_, _ = s.db.Query(ctx, "PRAGMA shrink_memory")
}

var retainedTables = []string{
	"app_usage WHERE end_ms <= ?",
	"key_stats WHERE minute_ms < ?",
	"sys_metrics WHERE minute_ms < ?",
	"system_anomaly WHERE peak_ms < ?",
	"app_sys_metrics WHERE minute_ms < ?",
	"ai_space WHERE at_ms < ?",
	"ai_alert WHERE end_ms < ?",
	"ai_daily WHERE start_ms < ?",
	"ai_usage WHERE at_ms < ?",
	"ai_quota WHERE series IN (SELECT id FROM ai_quota_series) AND at_ms < ?",
	"api_samples WHERE at_ms < ?",
	"api_days WHERE start_ms < ?",
}

// CountBefore reports deletable history rows, excluding scanner metadata.
func (s *store) CountBefore(ctx context.Context, beforeMS int64) (int64, error) {
	counts := make([]string, 0, len(retainedTables))
	args := make([]any, 0, len(retainedTables))
	for _, table := range retainedTables {
		counts = append(counts, "(SELECT count(*) FROM "+table+")")
		args = append(args, beforeMS)
	}
	rows, err := s.db.Query(ctx, "SELECT "+strings.Join(counts, "+"), args...)
	if err != nil {
		return 0, err
	}
	return rows.Values[0][0].(int64), nil
}

func (s *store) Prune(ctx context.Context, beforeMS int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.intervals = nil
	s.days = nil
	batch := []sqlite.Statement{{SQL: "UPDATE app_usage SET start_ms=?,switched=0 WHERE start_ms<? AND end_ms>?", Args: []any{beforeMS, beforeMS, beforeMS}}}
	for _, table := range retainedTables {
		batch = append(batch, sqlite.Statement{SQL: "DELETE FROM " + table, Args: []any{beforeMS}})
	}
	batch = append(batch, sqlite.Statement{SQL: "DELETE FROM storage_days WHERE measured_ms < ?", Args: []any{beforeMS}})
	batch = append(batch, sqlite.Statement{SQL: "DELETE FROM ai_cursor WHERE updated_ms < ?", Args: []any{beforeMS}})
	// A subsequent provider sync may include days the user already pruned.
	batch = append(batch, sqlite.Statement{SQL: "UPDATE ai_history SET api_pruned_ms=max(api_pruned_ms,?) WHERE id=1", Args: []any{beforeMS}})
	for _, q := range []string{
		"DELETE FROM resource_apps WHERE id NOT IN (SELECT app_key FROM app_sys_metrics)",
		"DELETE FROM ai_quota_series WHERE id NOT IN (SELECT series FROM ai_quota)",
		"DELETE FROM ai_series WHERE id NOT IN (SELECT series FROM ai_usage)",
	} {
		batch = append(batch, sqlite.Statement{SQL: q})
	}
	return s.db.TransactionFunc(ctx, func(tx *sqlite.Tx) error {
		for _, stmt := range batch {
			if _, err := tx.Execute(stmt.SQL, stmt.Args...); err != nil {
				return err
			}
		}
		return pruneQuotaStates(tx)
	})
}

func pruneQuotaStates(tx *sqlite.Tx) error {
	const unused = " FROM ai_quota_state WHERE id NOT IN (SELECT state FROM ai_quota)"
	check, err := tx.Query("SELECT EXISTS(SELECT 1" + unused + "), EXISTS(SELECT 1 FROM ai_quota)")
	if err != nil || check.Values[0][0] == int64(0) {
		return err
	}
	if check.Values[0][1] == int64(0) {
		_, err = tx.Execute("DELETE FROM ai_quota_state")
		return err
	}
	// Each foreign key check would otherwise scan all surviving samples.
	// Keep the index only for this transaction so ordinary writes stay small.
	if _, err = tx.Execute("CREATE INDEX ai_quota_prune ON ai_quota(state)"); err != nil {
		return err
	}
	if _, err = tx.Execute("DELETE" + unused); err != nil {
		return err
	}
	_, err = tx.Execute("DROP INDEX ai_quota_prune")
	return err
}

func (s *store) LoadCursors(ctx context.Context, source string) ([]domain.Cursor, error) {
	rows, err := s.db.Query(ctx, `SELECT CASE typeof(stream_hash) WHEN 'blob' THEN lower(hex(stream_hash)) ELSE stream_hash END,
 generation,position,updated_ms FROM ai_cursor WHERE source=? ORDER BY 1`, source)
	if err != nil {
		return nil, fmt.Errorf("load cursors: %w", err)
	}
	out := make([]domain.Cursor, 0, len(rows.Values))
	for _, r := range rows.Values {
		out = append(out, domain.Cursor{Source: source, StreamHash: r[0].(string), Generation: r[1].(string), Position: r[2].(int64), UpdatedMS: r[3].(int64)})
	}
	return out, nil
}
