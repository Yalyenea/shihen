package storage

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/plugins/sqlite"
	"shihen/internal/domain"
)

const appHistoryBudget = 2 << 20

// RollupSystem advances at most one local date per tick. The two cursors move
// with the data in the same transaction, so restarts skip completed work.
func (s *store) RollupSystem(ctx context.Context, now time.Time) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	var more bool
	err := s.db.TransactionFunc(ctx, func(tx *sqlite.Tx) error {
		for _, days := range []int{30, 7} {
			cursor := "hourly_before"
			if days == 30 {
				cursor = "daily_before"
			}
			cutoff := domain.RetentionCutoff(now, days)
			rows, err := tx.Query(`SELECT min(first) FROM (
 SELECT min(minute_ms) first FROM sys_metrics WHERE minute_ms>=(SELECT `+cursor+` FROM system_rollup) AND minute_ms<?1
 UNION ALL SELECT min(minute_ms) FROM app_sys_metrics WHERE minute_ms>=(SELECT `+cursor+` FROM system_rollup) AND minute_ms<?1)`, cutoff)
			if err != nil {
				return err
			}
			first, ok := rows.Values[0][0].(int64)
			if !ok {
				continue
			}
			date := time.UnixMilli(first).In(now.Location())
			start := domain.DayStart(date, 0)
			end := domain.DayStart(date, 1).UnixMilli()
			if end <= first || end > cutoff {
				return fmt.Errorf("invalid rollup boundary for %v", date)
			}
			if err := rollupDay(tx, domain.Window{FromMS: start.UnixMilli(), ToMS: end, Location: date.Location()}, days == 30); err != nil {
				return err
			}
			more = true
			if days == 30 {
				_, err = tx.Execute("UPDATE system_rollup SET daily_before=?1,hourly_before=max(hourly_before,?1)", end)
			} else {
				_, err = tx.Execute("UPDATE system_rollup SET hourly_before=?", end)
			}
			return err
		}
		return nil
	})
	if err != nil {
		return false, err
	}
	if !more && s.file {
		more, err = s.rollupLargeAppHistory(ctx, now)
		if err != nil {
			return false, err
		}
	}
	if more {
		s.intervals = nil
	}
	pages, err := s.reclaimPages(ctx)
	return more || pages, err
}

// The finest per-app trend uses clock hours. For a large history, keep
// the original samples near rolling window edges and coalesce older hours.
// RollupSystem is only scheduled while the user has auto-rollup enabled.
func (s *store) rollupLargeAppHistory(ctx context.Context, now time.Time) (bool, error) {
	end := now.Add(-48 * time.Hour)
	end = end.Truncate(time.Minute).Add(-time.Duration(end.Minute()) * time.Minute)
	first, err := s.db.Query(ctx, `SELECT min(minute_ms) FROM app_sys_metrics
 WHERE minute_ms>=? AND minute_ms<? AND rollup_end_ms IS NULL`, domain.RetentionCutoff(now, 7), end.UnixMilli())
	if err != nil {
		return false, err
	}
	at, ok := first.Values[0][0].(int64)
	if !ok {
		return false, nil
	}
	space, err := s.space(ctx)
	if err != nil || space.AppSystem < appHistoryBudget {
		return false, err
	}
	t := time.UnixMilli(at).In(now.Location())
	w := domain.Window{FromMS: domain.DayStart(t, 0).UnixMilli(), ToMS: min(domain.DayStart(t, 1).UnixMilli(), end.UnixMilli()), Location: now.Location()}
	hours, _ := buckets(w)
	err = s.db.TransactionFunc(ctx, func(tx *sqlite.Tx) error {
		return mergeSlots(tx, "app_sys_metrics", rollupAppsSQL, hours)
	})
	return err == nil, err
}

// Bound each maintenance pass even after a large backlog. Leave a
// small reserve for new writes instead of moving pages every day.
func (s *store) reclaimPages(ctx context.Context) (bool, error) {
	if !s.file {
		return false, nil
	}
	rows, err := s.db.Query(ctx, "PRAGMA freelist_count")
	if err != nil {
		return false, err
	}
	free := rows.Values[0][0].(int64)
	if free <= 32 {
		return false, nil
	}
	_, err = s.db.Query(ctx, "PRAGMA incremental_vacuum(512)")
	return free > 544, err
}

const rollupAppsSQL = ` SELECT lo,app_key,omitted,sum(samples),sum(observed_ms),
 sum(cpu_ms),sum(gpu_ms),sum(mem_bytes_sum),max(mem_bytes_max),sum(disk_read_bytes),
 sum(disk_write_bytes),sum(net_rx_bytes),sum(net_tx_bytes),hi,
 (min(minute_ms+coalesce(first_minute,0)*60000)-lo)/60000,
 (max(coalesce(minute_ms+last_minute*60000,rollup_end_ms-60000,minute_ms))-lo)/60000
 FROM slots JOIN app_sys_metrics ON minute_ms>=lo AND minute_ms<hi
 GROUP BY lo,app_key,omitted`

func rollupDay(tx *sqlite.Tx, w domain.Window, daily bool) error {
	hours, days := buckets(w)
	system, apps := hours, days
	if !daily {
		apps = hours
		system = nil
		const step = 5 * 60_000
		for _, hour := range hours {
			for lo := hour.StartMS; lo < hour.EndMS; lo += step {
				system = append(system, domain.Bucket{StartMS: lo, EndMS: min(lo+step, hour.EndMS)})
			}
		}
	}
	if err := mergeSlots(tx, "sys_metrics", rollupSystemSQL, system); err != nil {
		return err
	}
	return mergeSlots(tx, "app_sys_metrics", rollupAppsSQL, apps)
}

func mergeSlots(tx *sqlite.Tx, table, query string, slots []domain.Bucket) error {
	args := make([]any, 0, len(slots)*2)
	for _, b := range slots {
		args = append(args, b.StartMS, b.EndMS)
	}
	values := strings.TrimSuffix(strings.Repeat("(?,?),", len(slots)), ",")
	if _, err := tx.Execute("CREATE TEMP TABLE merged AS WITH slots(lo,hi) AS (VALUES "+values+")"+query, args...); err != nil {
		return err
	}
	if _, err := tx.Execute("DELETE FROM "+table+" WHERE minute_ms>=? AND minute_ms<?", slots[0].StartMS, slots[len(slots)-1].EndMS); err != nil {
		return err
	}
	if _, err := tx.Execute("INSERT INTO " + table + " SELECT * FROM merged"); err != nil {
		return err
	}
	_, err := tx.Execute("DROP TABLE temp.merged")
	return err
}
