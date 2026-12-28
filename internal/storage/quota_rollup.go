package storage

import (
	"context"
	"time"

	"github.com/egoist/mygo/plugins/sqlite"
	"shihen/internal/domain"
)

const (
	quotaSizeLimit = 1 << 20
	quotaRawWindow = 48 * time.Hour
)

// Use the same local half hours as the trend chart, including zones
// with a quarter-hour offset. Never cut a bucket at the 48-hour boundary.
func quotaSlot(t time.Time) time.Time {
	start := t.Truncate(time.Minute).Add(-time.Duration(t.Minute()%30) * time.Minute)
	if change, _ := t.ZoneBounds(); change.After(start) {
		return change
	}
	return start
}

// CompactQuotas advances one bounded slice of history. The cursor travels
// with the deletes so a shutdown or a late import cannot strand older rows.
func (s *store) CompactQuotas(ctx context.Context, now time.Time) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	until := quotaSlot(now.Add(-quotaRawWindow)).UnixMilli()
	rows, err := s.db.Query(ctx, `SELECT quota_before_ms,
 (SELECT min((SELECT min(at_ms) FROM ai_quota WHERE series=s.id AND at_ms>=quota_before_ms AND at_ms<?))
  FROM ai_quota_series s) FROM ai_history WHERE id=1`, until)
	if err != nil {
		return false, err
	}
	first, exists := rows.Values[0][1].(int64)
	if !exists {
		return s.reclaimPages(ctx)
	}
	if rows.Values[0][0].(int64) == 0 {
		if !s.file {
			return false, nil
		}
		space, err := s.space(ctx)
		if err != nil {
			return false, err
		}
		if space.Quotas < quotaSizeLimit {
			return s.reclaimPages(ctx)
		}
	}

	start := quotaSlot(time.UnixMilli(first).In(now.Location()))
	end := min(until, start.Add(7*24*time.Hour).UnixMilli())
	if _, change := start.ZoneBounds(); !change.IsZero() {
		end = min(end, change.UnixMilli())
	}
	err = s.db.TransactionFunc(ctx, func(tx *sqlite.Tx) error {
		if _, err := tx.Execute(trimQuotaSQL, start.UnixMilli(), end, domain.AIUsageInterval.Milliseconds()); err != nil {
			return err
		}
		if end < until {
			next, err := tx.Query(`SELECT EXISTS(SELECT 1 FROM ai_quota_series s CROSS JOIN ai_quota p
 WHERE p.series=s.id AND p.at_ms>=? AND p.at_ms<?)`, end, until)
			if err != nil {
				return err
			}
			if next.Values[0][0] == int64(0) {
				end = until
			}
		}
		if end == until {
			if err := pruneQuotaStates(tx); err != nil {
				return err
			}
		}
		_, err := tx.Execute("UPDATE ai_history SET quota_before_ms=? WHERE id=1", end)
		return err
	})
	if err != nil {
		return false, err
	}
	s.intervals = nil
	more, err := s.reclaimPages(ctx)
	return end < until || more, err
}

// Both neighbours must be in this bucket and in the same reset cycle.
// Relative reset estimates can drift by seconds, as in readQuotas.
const trimQuotaSQL = `WITH samples AS (
 SELECT p.series,p.at_ms,v.reset_ms,
  lag(p.at_ms) OVER w AS prev, lead(p.at_ms) OVER w AS next,
  lag(v.reset_ms) OVER w AS previous_reset, lead(v.reset_ms) OVER w AS next_reset
 FROM ai_quota_series s CROSS JOIN ai_quota p ON p.series=s.id
 CROSS JOIN ai_quota_state v ON v.id=p.state
 WHERE p.at_ms>=?1 AND p.at_ms<?2
 WINDOW w AS (PARTITION BY p.series ORDER BY p.at_ms)
)
DELETE FROM ai_quota WHERE (series,at_ms) IN (
 SELECT series,at_ms FROM samples
 WHERE (prev-?1)/?3=(next-?1)/?3
 AND (reset_ms IS previous_reset OR abs(reset_ms-previous_reset)<=5000)
 AND (reset_ms IS next_reset OR abs(reset_ms-next_reset)<=5000)
 AND (previous_reset IS NULL OR prev>=previous_reset OR at_ms<previous_reset)
 AND (reset_ms IS NULL OR at_ms>=reset_ms OR next<reset_ms)
)`
