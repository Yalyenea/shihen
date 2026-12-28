package storage

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo/plugins/sqlite"
	"shihen/internal/domain"
)

func (s *store) PreviewRestore(ctx context.Context, path, scope string) (domain.RestorePreview, error) {
	return s.mergeBackup(ctx, path, scope, false)
}

func (s *store) Restore(ctx context.Context, path, scope string) (domain.RestorePreview, error) {
	return s.mergeBackup(ctx, path, scope, true)
}

func (s *store) mergeBackup(ctx context.Context, path, scope string, apply bool) (domain.RestorePreview, error) {
	var plan domain.RestorePreview
	if scope != "all" && scope != "apps" && scope != "keys" && scope != "system" && scope != "ai" {
		return plan, fmt.Errorf("unknown restore scope %q", scope)
	}
	if !s.file {
		return plan, errors.New("restore requires a file database")
	}
	// Opening and closing another descriptor of the live database can release
	// SQLite's own file locks. Reject hard links as well as the original path.
	info, err := os.Stat(path)
	if err != nil {
		return plan, err
	}
	live, err := os.Stat(s.path)
	if err != nil {
		return plan, err
	}
	if !info.Mode().IsRegular() || os.SameFile(live, info) {
		return plan, errors.New("select a standalone Shihen backup")
	}
	for _, suffix := range []string{"-wal", "-journal"} {
		f, err := os.Stat(path + suffix)
		if err == nil && f.Size() > 0 {
			return plan, errors.New("backup has a pending journal")
		}
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return plan, err
		}
	}

	// Migrate only a private copy, never the selected snapshot.
	dir, err := os.MkdirTemp(filepath.Dir(s.path), ".restore-*")
	if err != nil {
		return plan, err
	}
	defer os.RemoveAll(dir)
	copyPath := filepath.Join(dir, "snapshot.db")
	if err := copySnapshot(path, copyPath); err != nil {
		return plan, err
	}
	source, err := sqlite.Open(ctx, copyPath, sqlite.OpenOptions{})
	if err != nil {
		return plan, err
	}
	defer source.Close()
	if err := checkBackup(ctx, source); err != nil {
		return plan, err
	}
	v, err := source.Query(ctx, "PRAGMA user_version")
	if err != nil {
		return plan, err
	}
	if v.Values[0][0] == int64(0) {
		return plan, errors.New("unversioned backup")
	}
	if err := initialize(ctx, source, false); err != nil {
		return plan, err
	}
	fk, err := source.Query(ctx, "SELECT 1 FROM pragma_foreign_key_check LIMIT 1")
	if err != nil {
		return plan, err
	}
	if len(fk.Values) > 0 {
		return plan, errors.New("backup has broken references")
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if apply {
		if _, err := s.backupLocked(ctx, "restore"); err != nil {
			return plan, fmt.Errorf("backup before restore: %w", err)
		}
	}
	// Use the exact merge for preview, rolling it back (including mapping
	// tables) instead of duplicating conflict rules in an estimate.
	preview := errors.New("preview")
	err = s.db.TransactionFunc(ctx, func(tx *sqlite.Tx) error {
		for _, group := range restoreGroups {
			if scope != "all" && scope != group.scope {
				continue
			}
			for _, table := range group.tables {
				if err := stageBackup(ctx, source, tx, table); err != nil {
					return fmt.Errorf("read %s: %w", table, err)
				}
			}
			var counters []string
			for _, t := range group.counts {
				counters = append(counters, "(SELECT count(*) FROM "+t.name+")")
			}
			total := "SELECT " + strings.Join(counters, "+")
			before, err := tx.Query(total)
			if err != nil {
				return err
			}
			for _, stmt := range group.statements {
				if _, err := tx.Execute(stmt); err != nil {
					return fmt.Errorf("restore %s: %w", group.scope, err)
				}
			}
			after, err := tx.Query(total)
			if err != nil {
				return err
			}
			added := after.Values[0][0].(int64) - before.Values[0][0].(int64)
			if group.scope == "system" && added > 0 {
				// Backfilled samples can precede an already completed rollup.
				if _, err := tx.Execute("UPDATE system_rollup SET hourly_before=0,daily_before=0"); err != nil {
					return err
				}
				if group.scope == "ai" && added > 0 {
					if _, err := tx.Execute("UPDATE ai_history SET quota_before_ms=1 WHERE quota_before_ms>0"); err != nil {
						return err
					}
				}
			}
			plan.Added += added
			for _, t := range group.counts {
				rows, err := source.Query(ctx, "SELECT count(*),min("+t.start+"),max("+t.end+") FROM "+t.name)
				if err != nil {
					return err
				}
				r := rows.Values[0]
				if r[0] == int64(0) {
					continue
				}
				lo, lok := r[1].(int64)
				hi, hok := r[2].(int64)
				if !lok || !hok {
					return errors.New("invalid backup timestamps")
				}
				if plan.Rows == 0 || lo < plan.OldestMS {
					plan.OldestMS = lo
				}
				plan.NewestMS = max(plan.NewestMS, hi)
				plan.Rows += r[0].(int64)
			}
			for _, table := range group.tables {
				if _, err := tx.Execute("DROP TABLE temp.src_" + table); err != nil {
					return err
				}
			}
		}
		plan.Conflicts = plan.Rows - plan.Added
		if !apply || plan.Added == 0 {
			return preview
		}
		return nil
	})
	if err == preview {
		return plan, nil
	}
	if err != nil {
		return domain.RestorePreview{}, err
	}
	s.intervals, s.days = nil, nil
	return plan, nil
}

func copySnapshot(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	if strings.EqualFold(filepath.Ext(src), ".gz") {
		err = unpackSnapshot(out, in)
	} else {
		_, err = io.Copy(out, in)
	}
	return errors.Join(err, out.Close())
}

// The SQLite plugin disallows ATTACH. Transfer bounded keyset pages from the
// private copy into transaction-local tables, preserving BLOB and TEXT IDs.
func stageBackup(ctx context.Context, source *sqlite.DB, tx *sqlite.Tx, table string) error {
	cols, err := tx.Query("SELECT name,pk FROM pragma_table_info(?) ORDER BY cid", table)
	if err != nil {
		return err
	}
	names := make([]string, len(cols.Values))
	keys := make([]string, len(cols.Values))
	indexes := make([]int, len(cols.Values))
	var nkeys int
	for i, r := range cols.Values {
		names[i] = r[0].(string)
		if pk := r[1].(int64); pk > 0 {
			keys[pk-1] = names[i]
			indexes[pk-1] = i
			nkeys++
		}
	}
	keys, indexes = keys[:nkeys], indexes[:nkeys]
	list := strings.Join(names, ",")
	if _, err := tx.Execute("CREATE TEMP TABLE src_" + table + "(" + list + ")"); err != nil {
		return err
	}
	if len(keys) == 0 {
		keys = []string{"rowid"}
		indexes = []int{len(names)}
		list += ",rowid"
	}
	order := strings.Join(keys, ",")
	placeholders := func(n int) string { return "(" + strings.TrimSuffix(strings.Repeat("?,", n), ",") + ")" }
	var cursor []any
	for {
		query := "SELECT " + list + " FROM " + table
		if len(cursor) > 0 {
			query += " WHERE (" + order + ")>" + placeholders(len(keys))
		}
		const limit = 512
		page, err := source.Query(ctx, query+" ORDER BY "+order+fmt.Sprint(" LIMIT ", limit), cursor...)
		if err != nil {
			return err
		}
		n := len(page.Values)
		if n == 0 {
			return nil
		}
		values := make([]any, 0, n*len(names))
		for _, r := range page.Values {
			values = append(values, r[:len(names)]...)
		}
		sql := "INSERT INTO temp.src_" + table + " VALUES " + strings.TrimSuffix(strings.Repeat(placeholders(len(names))+",", n), ",")
		if _, err := tx.Execute(sql, values...); err != nil {
			return err
		}
		if n < limit {
			return nil
		}
		cursor = cursor[:0]
		for _, i := range indexes {
			cursor = append(cursor, page.Values[n-1][i])
		}
	}
}

type restoreCount struct{ name, start, end string }

var restoreGroups = []struct {
	scope      string
	tables     []string
	counts     []restoreCount
	statements []string
}{
	{"apps", []string{"app_usage"}, []restoreCount{{"app_usage", "start_ms", "end_ms"}}, []string{
		`INSERT INTO app_usage SELECT * FROM src_app_usage a
		 WHERE NOT EXISTS(SELECT 1 FROM app_usage WHERE session_id=a.session_id)
		 AND coalesce((SELECT start_ms FROM app_usage WHERE end_ms>a.start_ms ORDER BY end_ms LIMIT 1),a.end_ms)>=a.end_ms`,
	}},
	{"keys", []string{"key_stats", "key_code_stats", "key_combo_stats", "key_shortcut"}, []restoreCount{{"key_stats", "minute_ms", "minute_ms"}}, []string{
		"DELETE FROM src_key_stats WHERE minute_ms IN (SELECT minute_ms FROM key_stats)",
		"INSERT INTO key_stats SELECT * FROM src_key_stats",
		"INSERT INTO key_code_stats SELECT * FROM src_key_code_stats WHERE minute_ms IN (SELECT minute_ms FROM src_key_stats)",
		"INSERT INTO key_combo_stats SELECT * FROM src_key_combo_stats WHERE minute_ms IN (SELECT minute_ms FROM src_key_stats)",
		"INSERT INTO key_shortcut SELECT * FROM src_key_shortcut WHERE minute_ms IN (SELECT minute_ms FROM src_key_stats)",
	}},
	{"system", []string{"sys_metrics", "resource_apps", "app_sys_metrics", "system_anomaly"},
		[]restoreCount{{"sys_metrics", "coalesce(rollup_start_ms,minute_ms)", "at_ms"}, {"app_sys_metrics", "minute_ms", "coalesce(rollup_end_ms-1,minute_ms)"}, {"system_anomaly", "peak_ms", "peak_ms"}}, []string{
			`INSERT INTO sys_metrics SELECT * FROM src_sys_metrics a WHERE NOT EXISTS (
		 SELECT 1 FROM sys_metrics b WHERE b.minute_ms>=coalesce(a.rollup_start_ms,a.minute_ms)
		 AND b.minute_ms<a.minute_ms+3600000 AND coalesce(b.rollup_start_ms,b.minute_ms)<=a.minute_ms)`,
			"INSERT OR IGNORE INTO resource_apps(app_id,app_name) SELECT app_id,app_name FROM src_resource_apps",
			"CREATE UNIQUE INDEX temp.restore_apps ON src_resource_apps(id)",
			`INSERT INTO app_sys_metrics SELECT a.minute_ms,r.id,a.omitted,a.samples,a.observed_ms,a.cpu_ms,a.gpu_ms,
		 a.mem_bytes_sum,a.mem_bytes_max,a.disk_read_bytes,a.disk_write_bytes,a.net_rx_bytes,a.net_tx_bytes,a.rollup_end_ms,a.first_minute,a.last_minute
		 FROM src_app_sys_metrics a JOIN src_resource_apps b ON a.app_key=b.id JOIN resource_apps r USING(app_id,app_name)
		 WHERE NOT EXISTS(SELECT 1 FROM app_sys_metrics m WHERE m.app_key=r.id AND m.omitted=a.omitted
		  AND m.minute_ms>=a.minute_ms AND m.minute_ms<coalesce(a.rollup_end_ms,a.minute_ms+60000))
		 AND coalesce((SELECT rollup_end_ms FROM app_sys_metrics m WHERE m.app_key=r.id AND m.omitted=a.omitted
		  AND m.minute_ms<a.minute_ms ORDER BY minute_ms DESC LIMIT 1),a.minute_ms)<=a.minute_ms`,
			"INSERT INTO system_anomaly SELECT * FROM src_system_anomaly WHERE true ON CONFLICT DO NOTHING",
		}},
	{"ai", []string{"ai_space", "ai_alert", "ai_daily", "ai_usage", "ai_series", "ai_quota", "ai_quota_series", "ai_quota_state", "api_accounts", "api_samples", "api_days"},
		[]restoreCount{{"ai_space", "at_ms", "at_ms"}, {"ai_alert", "start_ms", "end_ms"}, {"ai_daily", "start_ms", "end_ms-1"}, {"ai_usage", "at_ms", "coalesce(last_ms,at_ms)"}, {"ai_quota", "at_ms", "at_ms"}, {"api_samples", "at_ms", "at_ms"}, {"api_days", "start_ms", "start_ms"}}, []string{
			"INSERT INTO ai_space SELECT * FROM src_ai_space WHERE true ON CONFLICT DO NOTHING",
			"INSERT INTO ai_alert SELECT * FROM src_ai_alert WHERE true ON CONFLICT DO NOTHING",
			`INSERT INTO ai_daily SELECT s.* FROM src_ai_daily s
		 WHERE NOT EXISTS(SELECT 1 FROM ai_daily d WHERE d.model=s.model AND d.start_ms<s.end_ms AND d.end_ms>s.start_ms)
		 ON CONFLICT DO NOTHING`,
			"INSERT OR IGNORE INTO ai_series(provider,account,agent,model,session_hash) SELECT provider,account,agent,model,session_hash FROM src_ai_series",
			"CREATE UNIQUE INDEX temp.restore_series ON src_ai_series(id)",
			"CREATE UNIQUE INDEX temp.restore_events ON src_ai_usage(source,event_id)",
			`INSERT INTO ai_usage SELECT a.source,a.event_id,a.at_ms,s.id,a.input_tokens,a.output_tokens,a.cached_tokens,a.requests,
		 a.reasoning_tokens,a.cache_write_tokens,a.estimated_usd_micros,a.events,a.counted,a.last_ms FROM src_ai_usage a JOIN src_ai_series b ON a.series=b.id
		 JOIN ai_series s USING(provider,account,agent,model,session_hash)
		 WHERE NOT EXISTS (SELECT 1 FROM ai_usage u WHERE substr(u.event_id,1,8)=substr(a.event_id,1,8)
		  AND u.event_id=a.event_id AND u.source=a.source)
		 AND NOT EXISTS (SELECT 1 FROM ai_usage u WHERE u.series=s.id AND u.source=a.source
		  AND u.at_ms/1800000=a.at_ms/1800000 AND u.event_id IS NULL)
		 AND (a.event_id IS NOT NULL OR NOT EXISTS (SELECT 1 FROM ai_usage u
		  WHERE u.series=s.id AND u.source=a.source AND u.at_ms>=a.at_ms/1800000*1800000
		   AND u.at_ms<(a.at_ms/1800000+1)*1800000))`,
			"INSERT OR IGNORE INTO ai_quota_series(source,provider,account,scope) SELECT source,provider,account,scope FROM src_ai_quota_series",
			`INSERT OR IGNORE INTO ai_quota_state(balance_micros,currency,remaining,capacity,unit,used_pct,reset_ms,credit_limit,credits_left)
		 SELECT balance_micros,currency,remaining,capacity,unit,used_pct,reset_ms,credit_limit,credits_left FROM src_ai_quota_state
		 EXCEPT SELECT balance_micros,currency,remaining,capacity,unit,used_pct,reset_ms,credit_limit,credits_left FROM ai_quota_state`,
			"CREATE UNIQUE INDEX temp.restore_quota_series ON src_ai_quota_series(id)",
			"CREATE UNIQUE INDEX temp.restore_quota_state ON src_ai_quota_state(id)",
			`INSERT INTO ai_quota SELECT series.id,a.at_ms,v.id FROM src_ai_quota a
		 JOIN src_ai_quota_series b ON b.id=a.series JOIN ai_quota_series series USING(source,provider,account,scope)
		 JOIN src_ai_quota_state q ON q.id=a.state JOIN ai_quota_state v
		 ON (v.reset_ms,v.remaining,v.balance_micros,v.credits_left,v.currency,v.capacity,v.unit,v.used_pct,v.credit_limit)
		 IS (q.reset_ms,q.remaining,q.balance_micros,q.credits_left,q.currency,q.capacity,q.unit,q.used_pct,q.credit_limit)
		 WHERE true ON CONFLICT DO NOTHING`,
			`DELETE FROM src_api_accounts WHERE NOT EXISTS(SELECT 1 FROM api_accounts a WHERE
		 (a.id,a.provider,a.project_id,a.endpoint,a.env_var)=(src_api_accounts.id,src_api_accounts.provider,src_api_accounts.project_id,src_api_accounts.endpoint,src_api_accounts.env_var))
		  OR EXISTS(SELECT 1 FROM src_api_samples s JOIN api_samples m ON m.account_id=s.account_id
		     WHERE m.account_id=src_api_accounts.id AND s.env_tag!='' AND m.env_tag!='' AND s.env_tag!=m.env_tag)`,
			"INSERT INTO api_samples SELECT * FROM src_api_samples WHERE account_id IN (SELECT id FROM src_api_accounts) ON CONFLICT DO NOTHING",
			"INSERT INTO api_days SELECT * FROM src_api_days WHERE account_id IN (SELECT id FROM src_api_accounts) ON CONFLICT DO NOTHING",
		}},
}
