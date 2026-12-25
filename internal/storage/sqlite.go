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
	mu    sync.Mutex
	hours []domain.Bucket
	days  []domain.ActivityDay
	db    *sqlite.DB
	path  string
	file  bool
	pages *os.File
}

// Database shares a connection between telemetry and the account manager.
type Database interface {
	domain.Store
	domain.AccountStore
}

func Open(ctx context.Context, path string) (Database, error) {
	db, err := sqlite.Open(ctx, path, sqlite.OpenOptions{BusyTimeout: time.Second})
	if err != nil {
		return nil, err
	}
	file := path != "" && path != ":memory:"
	if err := initialize(ctx, db, file); err != nil {
		return nil, errors.Join(err, db.Close())
	}
	s := &store{db: db, path: path, file: file}
	if file {
		// Closing any descriptor on this inode can release SQLite's POSIX locks.
		// Keep the read-only handle until after SQLite closes.
		s.pages, err = os.Open(path)
		if err != nil {
			return nil, errors.Join(err, db.Close())
		}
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

var retainedTables = []string{
	"app_usage WHERE end_ms <= ?",
	"key_stats WHERE minute_ms < ?",
	"sys_metrics WHERE minute_ms < ?",
	"app_sys_metrics WHERE minute_ms < ?",
	"ai_usage WHERE at_ms < ?",
	"ai_quota WHERE at_ms < ?",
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
	s.hours = nil
	s.days = nil
	batch := []sqlite.Statement{{SQL: "UPDATE app_usage SET start_ms=?,switched=0 WHERE start_ms<? AND end_ms>?", Args: []any{beforeMS, beforeMS, beforeMS}}}
	for _, table := range retainedTables {
		batch = append(batch, sqlite.Statement{SQL: "DELETE FROM " + table, Args: []any{beforeMS}})
	}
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
	_, err := s.db.Transaction(ctx, batch)
	return err
}

func (s *store) LoadCursors(ctx context.Context, source string) ([]domain.Cursor, error) {
	rows, err := s.db.Query(ctx, `SELECT stream_hash,generation,position,updated_ms
 FROM ai_cursor WHERE source=? ORDER BY stream_hash`, source)
	if err != nil {
		return nil, fmt.Errorf("load cursors: %w", err)
	}
	out := make([]domain.Cursor, 0, len(rows.Values))
	for _, r := range rows.Values {
		out = append(out, domain.Cursor{Source: source, StreamHash: r[0].(string), Generation: r[1].(string), Position: r[2].(int64), UpdatedMS: r[3].(int64)})
	}
	return out, nil
}
