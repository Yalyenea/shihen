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

//go:embed migrations/004.sql
var schemaV4 string

//go:embed migrations/005.sql
var schemaV5 string

//go:embed migrations/006.sql
var schemaV6 string

//go:embed migrations/007.sql
var schemaV7 string

//go:embed migrations/008.sql
var schemaV8 string

//go:embed migrations/009.sql
var schemaV9 string

//go:embed migrations/010.sql
var schemaV10 string

//go:embed migrations/011.sql
var schemaV11 string

//go:embed migrations/012.sql
var schemaV12 string

//go:embed migrations/013.sql
var schemaV13 string

//go:embed migrations/014.sql
var schemaV14 string

//go:embed migrations/015.sql
var schemaV15 string

//go:embed migrations/016.sql
var schemaV16 string

//go:embed migrations/017.sql
var schemaV17 string

var migrations = []string{schemaV1, schemaV2, schemaV3, schemaV4, schemaV5, schemaV6, schemaV7, schemaV8, schemaV9, schemaV10, schemaV11, schemaV12, schemaV13, schemaV14, schemaV15, schemaV16, schemaV17}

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
		// Checkpoint after roughly 256 KiB at the default page size. Limit
		// space retained by the WAL after bulk imports and schema changes.
		for _, q := range []string{"PRAGMA wal_autocheckpoint=64", "PRAGMA journal_size_limit=262144"} {
			if _, err := db.Query(ctx, q); err != nil {
				return err
			}
		}
	}
	rows, err := db.Query(ctx, "PRAGMA user_version")
	if err != nil {
		return err
	}
	v := int(rows.Values[0][0].(int64))
	if v < 0 || v > len(migrations) {
		return fmt.Errorf("unsupported SQLite user_version %d", v)
	}
	for i := v; i < len(migrations); i++ {
		if err := execMigration(ctx, db, migrations[i], i+1); err != nil {
			return err
		}
	}
	if file {
		// Pointer maps support incremental space reclamation and size accounting.
		mode, err := db.Query(ctx, "PRAGMA auto_vacuum")
		if err != nil {
			return err
		}
		previous := mode.Values[0][0].(int64)
		if previous != 2 {
			if _, err := db.Execute(ctx, "PRAGMA auto_vacuum=INCREMENTAL"); err != nil {
				return err
			}
		}
		if previous == 0 || (v > 0 && v < 12) {
			return compact(ctx, db)
		}
	}
	return nil
}

func compact(ctx context.Context, db *sqlite.DB) error {
	if _, err := db.Execute(ctx, "VACUUM"); err != nil {
		return fmt.Errorf("compact database: %w", err)
	}
	_, err := db.Query(ctx, "PRAGMA wal_checkpoint(TRUNCATE)")
	return err
}
