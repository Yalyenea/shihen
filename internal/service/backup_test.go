package service

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"shihen/internal/domain"
)

type backupStub struct {
	domain.BackupManager
	scheduled  int
	fail       bool
	lastReason string
}

func (b *backupStub) ScheduledBackup(context.Context, time.Time) error {
	b.scheduled++
	if b.fail {
		return errors.New("full")
	}
	return nil
}
func (b *backupStub) Backup(_ context.Context, reason string) (string, error) {
	b.lastReason = reason
	if b.fail {
		return "", errors.New("full")
	}
	return "manual.db", nil
}
func (b *backupStub) Restore(_ context.Context, _ string, scope string) (domain.RestorePreview, error) {
	return domain.RestorePreview{Rows: 3, Added: 2, Conflicts: 1}, nil
}

func TestBackupRetentionAndRestore(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		db := new(testStore)
		manager := &backupStub{fail: true}
		e := New(db, nil)
		actions := new(Backups)
		e.AttachBackups(actions, manager)
		e.SetRetentionDays(0)
		if err := e.Start(t.Context()); err != nil {
			t.Fatal(err)
		}
		defer e.Shutdown(t.Context())
		if initial := latest(t, e); manager.scheduled != 1 || initial.RetentionDays != 0 {
			t.Fatal(manager.scheduled, initial.RetentionDays)
		}
		e.SetRetentionDays(30)
		if snap := latest(t, e); manager.lastReason != "retention" || len(db.prunes) != 0 || snap.RetentionDays != 0 {
			t.Fatal("backup failure must cancel shortening", snap.RetentionDays, db.prunes)
		}
		manager.fail = false
		e.SetRetentionDays(30)
		if snap := latest(t, e); len(db.prunes) != 1 || snap.RetentionDays != 30 {
			t.Fatal("retry", snap.RetentionDays, db.prunes)
		}
		path, err := actions.Save(t.Context())
		if err != nil || path != "manual.db" || manager.lastReason != "manual" {
			t.Fatal(path, err)
		}
		restored, err := actions.Restore(t.Context(), path, "apps")
		if err != nil || restored.Added != 2 || restored.Conflicts != 1 {
			t.Fatal(restored, err)
		}
		if post := latest(t, e); post.History == nil || post.HistoryRevision < 3 {
			t.Fatal("history not refreshed", post)
		}
	})
}
