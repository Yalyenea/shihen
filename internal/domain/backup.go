package domain

import (
	"context"
	"path/filepath"
	"time"
)

func DefaultBackupDir(database string) string {
	return filepath.Join(filepath.Dir(database), "backups")
}

// RestorePreview counts primary history rows. Key details follow their minute.
type RestorePreview struct {
	OldestMS, NewestMS     int64
	Rows, Conflicts, Added int64
}

type BackupManager interface {
	BackupDir() string
	SetBackupDir(dir string) error
	Backup(ctx context.Context, reason string) (string, error)
	ScheduledBackup(ctx context.Context, now time.Time) error
	PreviewRestore(ctx context.Context, path, scope string) (RestorePreview, error)
	Restore(ctx context.Context, path, scope string) (RestorePreview, error)
}
