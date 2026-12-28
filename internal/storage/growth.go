package storage

import (
	"context"
	"time"

	"github.com/egoist/mygo/plugins/sqlite"
	"shihen/internal/domain"
)

// RecordStorageDay retains the first measurement of each local day. Restarts
// and backup retries must not replace it with a later, partial-day reading.
func (s *store) RecordStorageDay(ctx context.Context, now time.Time) error {
	if !s.file {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	day := now.Format(time.DateOnly)
	rows, err := s.db.Query(ctx, "SELECT 1 FROM storage_days WHERE day=?", day)
	if err != nil || len(rows.Values) != 0 {
		return err
	}
	v, err := s.space(ctx)
	if err != nil {
		return err
	}
	batch := []sqlite.Statement{
		{SQL: "DELETE FROM ai_space WHERE at_ms < ?", Args: []any{domain.DayStart(now, 1-domain.StorageHistoryDays).UnixMilli()}},
		{SQL: "DELETE FROM storage_days WHERE day < ?", Args: []any{domain.DayStart(now, 1-domain.StorageHistoryDays).Format(time.DateOnly)}},
		{SQL: `INSERT INTO storage_days(day,measured_ms,apps,keys,system,app_system,ai_usage,quotas,accounts,other,free,hourly_before,daily_before)
		 SELECT ?,?,?,?,?,?,?,?,?,?,?,hourly_before,daily_before FROM system_rollup WHERE id=1`,
			Args: []any{day, now.UnixMilli(), v.Apps, v.Keys, v.System, v.AppSystem, v.AIUsage, v.Quotas, v.Accounts, v.Other, v.Free}},
	}
	// Keep a full week plus a day on either side of the seven-day
	// comparison. The older part of the directory chart only uses day ends.
	for i := 1 - domain.StorageHistoryDays; i < -8; i++ {
		batch = append(batch, sqlite.Statement{
			SQL: `DELETE FROM ai_space WHERE at_ms>=?1 AND at_ms<?2 AND (at_ms,agent) NOT IN
 (SELECT max(at_ms),agent FROM ai_space WHERE at_ms>=?1 AND at_ms<?2 GROUP BY agent)`,
			Args: []any{domain.DayStart(now, i).UnixMilli(), domain.DayStart(now, i+1).UnixMilli()},
		})
	}
	_, err = s.db.Transaction(ctx, batch)
	return err
}

// Include a fresh reading without writing to disk just to view Settings.
func (s *store) storageReadings(ctx context.Context, now time.Time, current domain.StorageSpace) ([]domain.StorageReading, error) {
	rows, err := s.db.Query(ctx, `SELECT day,measured_ms,hourly_before,daily_before,apps,keys,system,app_system,ai_usage,quotas,accounts,other,free
	 FROM storage_days WHERE day BETWEEN ? AND ? ORDER BY day`, domain.DayStart(now, 1-domain.StorageHistoryDays).Format(time.DateOnly), now.Format(time.DateOnly))
	if err != nil {
		return nil, err
	}
	out := make([]domain.StorageReading, 0, len(rows.Values)+1)
	for _, r := range rows.Values {
		out = append(out, domain.StorageReading{Day: r[0].(string), MeasuredMS: r[1].(int64), HourlyBefore: r[2].(int64), DailyBefore: r[3].(int64), Space: domain.StorageSpace{
			Apps: r[4].(int64), Keys: r[5].(int64), System: r[6].(int64), AppSystem: r[7].(int64), AIUsage: r[8].(int64), Quotas: r[9].(int64), Accounts: r[10].(int64), Other: r[11].(int64), Free: r[12].(int64),
		}})
	}
	rollup, err := s.db.Query(ctx, "SELECT hourly_before,daily_before FROM system_rollup WHERE id=1")
	if err != nil {
		return nil, err
	}
	r := rollup.Values[0]
	return append(out, domain.StorageReading{Day: now.Format(time.DateOnly), MeasuredMS: now.UnixMilli(), Space: current, HourlyBefore: r[0].(int64), DailyBefore: r[1].(int64)}), nil
}
