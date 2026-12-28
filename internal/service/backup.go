package service

import (
	"context"
	"slices"
	"time"

	"shihen/internal/domain"
)

// Backups serializes manual copies and merges with the telemetry writer.
type Backups struct {
	domain.BackupManager
	engine *Engine
}

func (e *Engine) AttachBackups(b *Backups, db domain.BackupManager) {
	b.engine = e
	b.BackupManager = db
	e.backups = db
}

func (b *Backups) Save(ctx context.Context) (string, error) {
	var path string
	var err error
	if opErr := b.engine.runOp(ctx, func(r *runner) {
		if err = r.commit(); err == nil {
			path, err = b.Backup(ctx, "manual")
		}
	}); opErr != nil {
		return "", opErr
	}
	return path, err
}

func (b *Backups) Restore(ctx context.Context, path, scope string) (domain.RestorePreview, error) {
	var result domain.RestorePreview
	var err error
	if opErr := b.engine.runOp(ctx, func(r *runner) {
		if err = r.commit(); err != nil {
			return
		}
		result, err = b.BackupManager.Restore(ctx, path, scope)
		if err != nil {
			return
		}
		if scope == "ai" || scope == "all" {
			if err = r.loadAgentReadings(ctx); err != nil {
				return
			}
			r.checkAgentSpace()
			r.activeAgentAlerts()
			r.reloadReports(ctx, false)
			r.nextAIRollup = time.Time{}
			r.nextQuotaRollup = time.Time{}
		}
		r.nextRollup = time.Time{}
		r.History = nil
		r.ActivityDays = nil
		r.activityDirty = true
		r.refresh(ctx)
		r.refreshActivity(ctx)
		r.publish()
	}); opErr != nil {
		return domain.RestorePreview{}, opErr
	}
	return result, err
}

func (r *runner) scheduledBackup(ctx context.Context, now time.Time) {
	r.recordGrowth(ctx, now)
	if r.backups == nil {
		return
	}
	if err := r.backups.ScheduledBackup(ctx, now); err != nil {
		r.report(domain.Status{Source: "storage", Capability: "backup", State: domain.Error, Detail: "backup_failed"})
		r.retryBackup = now.Add(time.Hour)
		return
	}
	r.retryBackup = time.Time{}
	r.Status = slices.DeleteFunc(r.Status, func(s domain.Status) bool {
		return s.Source == "storage" && s.Capability == "backup"
	})
}

// Only an explicit shortening creates a retention restore point. The regular
// calendar cutoff already has a daily copy and must not create unbounded extras.
func (r *runner) shortenRetention(ctx context.Context, cutoff int64) bool {
	if r.backups != nil {
		if _, err := r.backups.Backup(ctx, "retention"); err != nil {
			r.report(domain.Status{Source: "storage", Capability: "prune", State: domain.Error, Detail: "backup_prune_failed"})
			return false
		}
	}
	return r.prune(ctx, cutoff)
}
