package storage

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/egoist/mygo/plugins/sqlite"
	"shihen/internal/domain"
)

type store struct {
	db   *sqlite.DB
	path string
	file bool
}

func Open(ctx context.Context, path string) (domain.Store, error) {
	db, err := sqlite.Open(ctx, path, sqlite.OpenOptions{BusyTimeout: time.Second})
	if err != nil {
		return nil, err
	}
	file := path != "" && path != ":memory:"
	if err := initialize(ctx, db, file); err != nil {
		return nil, errors.Join(err, db.Close())
	}
	return &store{db: db, path: path, file: file}, nil
}

func (s *store) Close() error {
	if s.file {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		_, _ = s.db.Query(ctx, "PRAGMA wal_checkpoint(PASSIVE)")
		cancel()
	}
	return s.db.Close()
}

func (s *store) Prune(ctx context.Context, beforeMS int64) error {
	var batch []sqlite.Statement
	for _, q := range []string{
		"DELETE FROM app_usage WHERE end_ms <= ?",
		"DELETE FROM key_stats WHERE minute_ms < ?",
		"DELETE FROM sys_metrics WHERE minute_ms < ?",
		"DELETE FROM app_sys_metrics WHERE minute_ms < ?",
		"DELETE FROM ai_usage WHERE at_ms < ?",
		"DELETE FROM ai_quota WHERE at_ms < ?",
		"DELETE FROM ai_cursor WHERE updated_ms < ?",
	} {
		batch = append(batch, sqlite.Statement{SQL: q, Args: []any{beforeMS}})
	}
	for _, q := range []string{
		"DELETE FROM resource_apps WHERE id NOT IN (SELECT app_key FROM app_sys_metrics)",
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
