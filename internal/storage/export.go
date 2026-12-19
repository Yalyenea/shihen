package storage

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/plugins/sqlite"
	"shihen/internal/domain"
)

func (s *store) Stats(ctx context.Context) (domain.DBStats, error) {
	st := domain.DBStats{Path: s.path}
	if s.file {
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
  (SELECT count(*) FROM sys_metrics),
  (SELECT count(*) FROM app_sys_metrics),
  (SELECT count(*) FROM ai_usage),
  (SELECT min(ts) FROM (
    SELECT min(start_ms) AS ts FROM app_usage
    UNION ALL SELECT min(minute_ms) FROM key_stats
    UNION ALL SELECT min(minute_ms) FROM sys_metrics
    UNION ALL SELECT min(minute_ms) FROM app_sys_metrics
    UNION ALL SELECT min(at_ms) FROM ai_usage
  ) WHERE ts IS NOT NULL),
  (SELECT max(ts) FROM (
    SELECT max(end_ms) AS ts FROM app_usage
    UNION ALL SELECT max(minute_ms) FROM key_stats
    UNION ALL SELECT max(minute_ms) FROM sys_metrics
    UNION ALL SELECT max(minute_ms) FROM app_sys_metrics
    UNION ALL SELECT max(at_ms) FROM ai_usage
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
	var queries []string
	switch strings.ToLower(strings.TrimSpace(scope)) {
	case "apps":
		queries = []string{"DELETE FROM app_usage"}
	case "keys":
		// key_shortcut, key_code_stats, key_combo_stats cascade via PRAGMA foreign_keys=ON.
		queries = []string{"DELETE FROM key_stats"}
	case "system":
		queries = []string{"DELETE FROM sys_metrics", "DELETE FROM app_sys_metrics", "DELETE FROM resource_apps"}
	case "ai":
		queries = []string{"DELETE FROM ai_usage", "DELETE FROM ai_series", "DELETE FROM ai_quota", "DELETE FROM ai_cursor"}
	case "all":
		queries = []string{
			"DELETE FROM app_usage",
			"DELETE FROM key_stats",
			"DELETE FROM sys_metrics",
			"DELETE FROM app_sys_metrics", "DELETE FROM resource_apps",
			"DELETE FROM ai_usage", "DELETE FROM ai_series",
			"DELETE FROM ai_quota",
			"DELETE FROM ai_cursor",
		}
	default:
		return fmt.Errorf("unsupported clear scope %q", scope)
	}
	stmts := make([]sqlite.Statement, len(queries))
	for i, q := range queries {
		stmts[i] = sqlite.Statement{SQL: q}
	}
	if _, err := s.db.Transaction(ctx, stmts); err != nil {
		return fmt.Errorf("clear %s: %w", scope, err)
	}
	if s.file {
		return compact(ctx, s.db)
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
	tmp := path + ".tmp"
	if fmtKind == "json" {
		payload := struct {
			ExportedAtMS int64          `json:"exported_at_ms"`
			History      domain.History `json:"history"`
		}{
			ExportedAtMS: time.Now().UnixMilli(),
			History:      h,
		}
		data, err := json.MarshalIndent(payload, "", "  ")
		if err != nil {
			return err
		}
		if err := os.WriteFile(tmp, data, 0o600); err != nil {
			return err
		}
		return os.Rename(tmp, path)
	}

	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	cw := csv.NewWriter(f)
	writeRow := func(rec ...string) error { return cw.Write(rec) }
	if err := writeRow("section", "timestamp_ms", "name", "detail", "value1", "value2", "value3", "value4"); err != nil {
		_ = f.Close()
		_ = os.Remove(tmp)
		return err
	}
	for _, a := range h.Apps {
		if err := writeRow("app", "", a.Name, a.AppID,
			strconv.FormatInt(a.ActiveMS, 10), strconv.FormatInt(a.FocusMS, 10),
			strconv.FormatInt(a.Sessions, 10), strconv.FormatInt(a.Switches, 10)); err != nil {
			_ = f.Close()
			_ = os.Remove(tmp)
			return err
		}
	}
	for _, a := range h.SysApps {
		metric := func(kind domain.ResourceMask, v int64) string {
			if a.Omitted&kind != 0 {
				return ""
			}
			return strconv.FormatInt(v, 10)
		}
		if err := writeRow("sys_app", "", a.Name, a.AppID, metric(domain.CPU, a.CPUMS), metric(domain.GPU, a.GPUMS),
			metric(domain.Memory, a.MemBytes), metric(domain.Network, a.NetRxBytes+a.NetTxBytes)); err != nil {
			_ = f.Close()
			_ = os.Remove(tmp)
			return err
		}
	}
	for _, a := range h.AI {
		credits := ""
		if a.Credits != nil {
			credits = strconv.FormatFloat(*a.Credits, 'f', -1, 64)
		}
		if err := writeRow("ai_detail", "", a.Agent, a.Model, fmtOptInt64(a.Requests), fmtOptInt64(a.CacheWriteTokens), fmtOptInt64(a.ReasoningTokens), credits); err != nil {
			_ = f.Close()
			_ = os.Remove(tmp)
			return err
		}
		if err := writeRow("ai", "", a.Agent, a.Model,
			fmtOptInt64(a.InputTokens), fmtOptInt64(a.CachedTokens),
			fmtOptInt64(a.OutputTokens), fmtOptInt64(a.CostUSDMicros)); err != nil {
			_ = f.Close()
			_ = os.Remove(tmp)
			return err
		}
	}
	for _, b := range h.Hours {
		if b.ActiveMS == 0 && b.Keys.Total == 0 && b.AI.Events == 0 && b.System == nil {
			continue
		}
		cpuStr := ""
		if b.System != nil && b.System.CPUPct != nil {
			cpuStr = strconv.FormatFloat(*b.System.CPUPct, 'f', 2, 64)
		}
		if err := writeRow("hour", strconv.FormatInt(b.StartMS, 10), "", "",
			strconv.FormatInt(b.ActiveMS, 10), strconv.FormatInt(b.Keys.Total, 10),
			strconv.FormatInt(b.AI.InputTokens+b.AI.OutputTokens, 10), cpuStr); err != nil {
			_ = f.Close()
			_ = os.Remove(tmp)
			return err
		}
	}
	cw.Flush()
	if err := cw.Error(); err != nil {
		_ = f.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, path)
}

func fmtOptInt64(p *int64) string {
	if p == nil {
		return ""
	}
	return strconv.FormatInt(*p, 10)
}
