package storage

import (
	"context"
	_ "embed"
	"fmt"
	"strings"

	"github.com/egoist/mygo/plugins/sqlite"
)

//go:embed migrations/001.sql
var schemaV1 string

//go:embed migrations/002.sql
var schemaV2 string

//go:embed migrations/003.sql
var schemaV3 string

func execMigration(ctx context.Context, db *sqlite.DB, sqlText string, version int) error {
	var stmts []sqlite.Statement
	for q := range strings.SplitSeq(sqlText, ";") {
		if sql := strings.TrimSpace(q); sql != "" {
			stmts = append(stmts, sqlite.Statement{SQL: sql})
		}
	}
	if _, err := db.Transaction(ctx, stmts); err != nil {
		return fmt.Errorf("migrate SQLite to v%d: %w", version, err)
	}
	return nil
}

func initialize(ctx context.Context, db *sqlite.DB, file bool) error {
	// Enforce ON DELETE CASCADE for child key_stats tables on every connection.
	if _, err := db.Execute(ctx, "PRAGMA foreign_keys=ON"); err != nil {
		return fmt.Errorf("enable foreign_keys: %w", err)
	}
	if file {
		rows, err := db.Query(ctx, "PRAGMA journal_mode=WAL")
		if err != nil {
			return fmt.Errorf("enable WAL: %w", err)
		}
		if len(rows.Values) != 1 || rows.Values[0][0] != "wal" {
			return fmt.Errorf("SQLite did not enable WAL: %v", rows.Values)
		}
	}
	rows, err := db.Query(ctx, "PRAGMA user_version")
	if err != nil {
		return err
	}
	switch v := rows.Values[0][0].(int64); v {
	case 3:
		return nil
	case 2:
		return execMigration(ctx, db, schemaV3, 3)
	case 1:
		if err := execMigration(ctx, db, schemaV2, 2); err != nil {
			return err
		}
		return execMigration(ctx, db, schemaV3, 3)
	case 0:
		if err := execMigration(ctx, db, schemaV1, 1); err != nil {
			return err
		}
		if err := execMigration(ctx, db, schemaV2, 2); err != nil {
			return err
		}
		return execMigration(ctx, db, schemaV3, 3)
	default:
		return fmt.Errorf("unsupported SQLite user_version %d", v)
	}
}
