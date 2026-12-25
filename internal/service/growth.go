package service

import (
	"context"
	"slices"
	"time"

	"shihen/internal/domain"
)

// An unavailable size reading must not prevent a backup or collection.
func (r *runner) recordGrowth(ctx context.Context, now time.Time) {
	if err := r.store.RecordStorageDay(ctx, now); err != nil {
		r.report(domain.Status{Source: "storage", Capability: "growth", State: domain.Error, Detail: "growth_failed"})
		return
	}
	r.Status = slices.DeleteFunc(r.Status, func(s domain.Status) bool {
		return s.Source == "storage" && s.Capability == "growth"
	})
}
