package storage

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/plugins/sqlite"
	"shihen/internal/domain"
)

const oldestTimeSQL = `(SELECT min(ts) FROM (
    SELECT min(start_ms) AS ts FROM app_usage
    UNION ALL SELECT min(minute_ms) FROM key_stats
    UNION ALL SELECT min(minute_ms) FROM sys_metrics
    UNION ALL SELECT min(peak_ms) FROM system_anomaly
    UNION ALL SELECT min(minute_ms) FROM app_sys_metrics
    UNION ALL SELECT min(at_ms) FROM ai_space
    UNION ALL SELECT min(start_ms) FROM ai_alert
    UNION ALL SELECT min(start_ms) FROM ai_daily
    UNION ALL SELECT min(at_ms) FROM ai_usage
    UNION ALL SELECT min((SELECT min(at_ms) FROM ai_quota WHERE series=s.id)) FROM ai_quota_series s
    UNION ALL SELECT min(at_ms) FROM api_samples
    UNION ALL SELECT min(start_ms) FROM api_days
  ) WHERE ts IS NOT NULL)`

func (s *store) Stats(ctx context.Context) (domain.DBStats, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	st := domain.DBStats{Path: s.path}
	if s.file {
		space, err := s.space(ctx)
		if err != nil {
			return st, fmt.Errorf("storage breakdown: %w", err)
		}
		st.Space = space
		st.Growth, err = s.storageReadings(ctx, time.Now(), space)
		if err != nil {
			return st, fmt.Errorf("storage growth: %w", err)
		}
		for _, suffix := range []string{"", "-wal", "-shm"} {
			if info, err := os.Stat(s.path + suffix); err == nil {
				st.SizeBytes += info.Size()
				if suffix != "" {
					st.JournalBytes += info.Size()
				}
			}
		}
	}
	rows, err := s.db.Query(ctx, `SELECT
  (SELECT count(*) FROM app_usage),
  (SELECT count(*) FROM key_stats),
  (SELECT count(*) FROM sys_metrics)+(SELECT count(*) FROM system_anomaly),
  (SELECT count(*) FROM app_sys_metrics),
  (SELECT count(*) FROM ai_space)+(SELECT count(*) FROM ai_alert)+(SELECT count(*) FROM ai_daily)+(SELECT count(*) FROM ai_usage)+(SELECT count(*) FROM ai_quota)+(SELECT count(*) FROM api_samples)+(SELECT count(*) FROM api_days),
  `+oldestTimeSQL+`,
  (SELECT max(ts) FROM (
    SELECT max(end_ms) AS ts FROM app_usage
    UNION ALL SELECT max(minute_ms) FROM key_stats
    UNION ALL SELECT max(minute_ms) FROM sys_metrics
    UNION ALL SELECT max(peak_ms) FROM system_anomaly
    UNION ALL SELECT max(minute_ms) FROM app_sys_metrics
    UNION ALL SELECT max(at_ms) FROM ai_space
    UNION ALL SELECT max(end_ms) FROM ai_alert
    UNION ALL SELECT max(end_ms-1) FROM ai_daily
    UNION ALL SELECT max(coalesce(last_ms,at_ms)) FROM ai_usage
    UNION ALL SELECT max((SELECT max(at_ms) FROM ai_quota WHERE series=s.id)) FROM ai_quota_series s
    UNION ALL SELECT max(at_ms) FROM api_samples
    UNION ALL SELECT max(start_ms) FROM api_days
  ) WHERE ts IS NOT NULL)`)
	if err != nil {
		return domain.DBStats{}, fmt.Errorf("db stats: %w", err)
	}
	if len(rows.Values) == 1 {
		r := rows.Values[0]
		st.AppRows = r[0].(int64)
		st.KeyRows = r[1].(int64)
		st.SystemRows = r[2].(int64)
		st.AppSysRows = r[3].(int64)
		st.AIRows = r[4].(int64)
		if v, ok := r[5].(int64); ok {
			st.OldestMS = v
		}
		if v, ok := r[6].(int64); ok {
			st.NewestMS = v
		}
	}
	return st, nil
}

func (s *store) Clear(ctx context.Context, scope string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.intervals = nil
	s.days = nil
	var queries []string
	scope = strings.ToLower(strings.TrimSpace(scope))
	switch scope {
	case "apps":
		queries = []string{"DELETE FROM app_usage"}
	case "keys":
		// key_shortcut, key_code_stats, key_combo_stats cascade via PRAGMA foreign_keys=ON.
		queries = []string{"DELETE FROM key_stats"}
	case "system":
		queries = []string{"DELETE FROM sys_metrics", "DELETE FROM app_sys_metrics", "DELETE FROM resource_apps"}
	case "ai":
		queries = []string{"DELETE FROM ai_usage", "DELETE FROM ai_series", "DELETE FROM ai_quota", "DELETE FROM ai_quota_state", "DELETE FROM ai_quota_series", "DELETE FROM ai_cursor"}
	case "all":
		queries = []string{
			"DELETE FROM storage_days",
			"DELETE FROM app_usage",
			"DELETE FROM key_stats",
			"DELETE FROM sys_metrics",
			"DELETE FROM app_sys_metrics", "DELETE FROM resource_apps",
			"DELETE FROM ai_usage", "DELETE FROM ai_series",
			"DELETE FROM ai_quota", "DELETE FROM ai_quota_state", "DELETE FROM ai_quota_series",
			"DELETE FROM ai_cursor",
		}
	default:
		return fmt.Errorf("unsupported clear scope %q", scope)
	}
	if s.file {
		if _, err := s.backupLocked(ctx, "clear"); err != nil {
			return fmt.Errorf("backup before clear: %w", err)
		}
	}
	if scope == "system" || scope == "all" {
		queries = append(queries, "DELETE FROM system_anomaly", "UPDATE system_rollup SET hourly_before=0,daily_before=0")
	}
	stmts := make([]sqlite.Statement, len(queries))
	for i, q := range queries {
		stmts[i] = sqlite.Statement{SQL: q}
	}
	if scope == "ai" || scope == "all" {
		stmts = append(stmts, sqlite.Statement{SQL: "DELETE FROM ai_space"}, sqlite.Statement{SQL: "DELETE FROM ai_alert"}, sqlite.Statement{SQL: "DELETE FROM ai_daily"}, sqlite.Statement{SQL: "DELETE FROM api_days"}, sqlite.Statement{SQL: "DELETE FROM api_samples"})
		// Session logs outlive Shihen's database. Persist the boundary atomically
		// with the deletion so a restart or a queued page cannot restore usage.
		stmts = append(stmts, sqlite.Statement{SQL: "UPDATE ai_history SET cleared_ms = ?,quota_before_ms=0", Args: []any{time.Now().UnixMilli()}})
	}
	if _, err := s.db.Transaction(ctx, stmts); err != nil {
		return fmt.Errorf("clear %s: %w", scope, err)
	}
	if s.file {
		if err := compact(ctx, s.db); err != nil {
			return fmt.Errorf("%w: %w", domain.ErrClearCompact, err)
		}
	}
	return nil
}

func (s *store) Export(ctx context.Context, w domain.Window, format, path string) error {
	if path == "" {
		return fmt.Errorf("export path required")
	}
	fmtKind := strings.ToLower(strings.TrimSpace(format))
	if fmtKind != "json" && fmtKind != "csv" {
		return fmt.Errorf("unsupported export format %q", format)
	}
	h, err := s.Read(ctx, w)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".shihen-export-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if fmtKind == "json" {
		payload := struct {
			ExportedAtMS int64          `json:"exported_at_ms"`
			History      domain.History `json:"history"`
		}{time.Now().UnixMilli(), h}
		enc := json.NewEncoder(f)
		enc.SetIndent("", "  ")
		err = enc.Encode(payload)
	} else {
		err = writeCSV(csv.NewWriter(f), &h)
	}
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

// One row per aggregate. Column names carry the units, and an empty field
// distinguishes an unobserved metric from a recorded zero.
func writeCSV(cw *csv.Writer, h *domain.History) error {
	columns := []string{"section", "timestamp_ms", "name", "detail", "active_ms", "focus_ms", "sessions", "switches", "unfiltered_ms", "idle_ms", "cpu_ms", "gpu_ms", "memory_bytes", "download_bytes", "upload_bytes", "read_bytes", "write_bytes", "requests", "input_tokens", "cached_tokens", "cache_write_tokens", "output_tokens", "reasoning_tokens", "keys", "cpu_percent", "daily_tokens"}
	if err := cw.Write(columns); err != nil {
		return err
	}
	n := func(v int64) string { return strconv.FormatInt(v, 10) }
	row := func(section, ts, name, detail string, fields map[string]string) error {
		record := []string{section, ts, csvText(name), csvText(detail)}
		for _, col := range columns[4:] {
			record = append(record, fields[col])
		}
		return cw.Write(record)
	}
	for _, a := range h.Apps {
		if err := row("app", "", a.Name, a.AppID, map[string]string{
			"active_ms": n(a.ActiveMS), "focus_ms": n(a.FocusMS), "sessions": n(a.Sessions), "switches": n(a.Switches), "unfiltered_ms": n(a.UnfilteredMS),
		}); err != nil {
			return err
		}
	}
	for _, a := range h.SysApps {
		metric := func(kind domain.ResourceMask, v int64) string {
			if a.Omitted&kind != 0 {
				return ""
			}
			return n(v)
		}
		if err := row("sys_app", "", a.Name, a.AppID, map[string]string{
			"cpu_ms": metric(domain.CPU, a.CPUMS), "gpu_ms": metric(domain.GPU, a.GPUMS), "memory_bytes": metric(domain.Memory, a.MemBytes),
			"download_bytes": metric(domain.Network, a.NetRxBytes), "upload_bytes": metric(domain.Network, a.NetTxBytes),
			"read_bytes": metric(domain.Disk, a.DiskReadBytes), "write_bytes": metric(domain.Disk, a.DiskWriteBytes),
		}); err != nil {
			return err
		}
	}
	for _, a := range h.AI {
		daily := ""
		if a.DailyTokens > 0 {
			daily = n(a.DailyTokens)
		}
		if err := row("ai", "", a.Agent, a.Model, map[string]string{
			"daily_tokens": daily,
			"input_tokens": fmtOptInt64(a.InputTokens), "cached_tokens": fmtOptInt64(a.CachedTokens), "cache_write_tokens": fmtOptInt64(a.CacheWriteTokens),
			"output_tokens": fmtOptInt64(a.OutputTokens), "reasoning_tokens": fmtOptInt64(a.ReasoningTokens), "requests": fmtOptInt64(a.Requests), "sessions": fmtOptInt64(a.Sessions),
		}); err != nil {
			return err
		}
	}
	for _, c := range h.Keys.Combos {
		if err := row("shortcut", "", c.Combo, "", map[string]string{"keys": n(c.Hits)}); err != nil {
			return err
		}
	}
	for _, code := range slices.Sorted(maps.Keys(h.Keys.KeyCodes)) {
		if err := row("key_code", "", strconv.Itoa(code), "", map[string]string{"keys": n(h.Keys.KeyCodes[code])}); err != nil {
			return err
		}
	}
	for _, b := range h.Hours {
		if b.ActiveMS+b.UnfilteredMS+b.IdleMS == 0 && b.Keys.ObservedMS == 0 && b.AI.Events == 0 && b.System == nil {
			continue
		}
		fields := map[string]string{"active_ms": n(b.ActiveMS), "unfiltered_ms": n(b.UnfilteredMS), "idle_ms": n(b.IdleMS), "focus_ms": n(b.FocusMS)}
		if b.Keys.ObservedMS > 0 {
			fields["keys"] = n(b.Keys.Total)
		}
		if b.AI.Events > 0 {
			fields["input_tokens"] = n(b.AI.InputTokens)
			fields["output_tokens"] = n(b.AI.OutputTokens)
			fields["cached_tokens"] = n(b.AI.CachedTokens)
		}
		if b.System != nil && b.System.CPUPct != nil {
			fields["cpu_percent"] = strconv.FormatFloat(*b.System.CPUPct, 'f', 2, 64)
		}
		if err := row("hour", n(b.StartMS), "", "", fields); err != nil {
			return err
		}
	}
	cw.Flush()
	return cw.Error()
}

func csvText(s string) string {
	if t := strings.TrimLeft(s, " "); t != "" && strings.ContainsAny(t[:1], "=+-@\t\r\n") {
		return "'" + s
	}
	return s
}

func fmtOptInt64(p *int64) string {
	if p == nil {
		return ""
	}
	return strconv.FormatInt(*p, 10)
}
