package storage

import (
	"context"
	"time"

	"github.com/egoist/mygo/plugins/sqlite"
	"shihen/internal/domain"
)

// RollupAI seals completed half hours. Only the open period needs event IDs
// for replay and corrections. A NULL event_id marks a sealed group.
// Track request coverage separately because some logs omit request counts.
func (s *store) RollupAI(ctx context.Context, now time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	before := now.Truncate(domain.AIUsageInterval).UnixMilli()
	var changed bool
	err := s.db.TransactionFunc(ctx, func(tx *sqlite.Tx) error {
		result, err := tx.Execute(`INSERT INTO ai_usage(source,at_ms,series,input_tokens,output_tokens,cached_tokens,
 requests,reasoning_tokens,cache_write_tokens,estimated_usd_micros,events,counted,last_ms)
 SELECT source,min(at_ms),series,sum(input_tokens),sum(output_tokens),sum(cached_tokens),
 sum(requests),sum(reasoning_tokens),sum(cache_write_tokens),sum(estimated_usd_micros),count(*),count(requests),max(at_ms)
 FROM ai_usage WHERE event_id IS NOT NULL AND at_ms<? GROUP BY at_ms/1800000,series,source`, before)
		if err != nil {
			return err
		}
		changed = result.Changes > 0
		if !changed {
			return nil
		}
		_, err = tx.Execute("DELETE FROM ai_usage WHERE event_id IS NOT NULL AND at_ms<?", before)
		return err
	})
	if err != nil || !changed {
		return err
	}
	s.intervals, s.days = nil, nil
	if s.file {
		_, err = s.db.Query(ctx, "PRAGMA incremental_vacuum(1024)")
	}
	return err
}
