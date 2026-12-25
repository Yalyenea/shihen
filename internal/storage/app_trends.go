package storage

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"shihen/internal/domain"
)

// Weight CPU/GPU by observed time and memory by sample count. Null measurements
// must not contribute to a metric's denominator when recording changed mid-slot.
var appTrendSQL = map[domain.ResourceMask]string{
	domain.CPU:     "100.0*sum(cpu_ms)/nullif(sum(observed_ms) FILTER(WHERE cpu_ms IS NOT NULL),0)",
	domain.GPU:     "100.0*sum(gpu_ms)/nullif(sum(observed_ms) FILTER(WHERE gpu_ms IS NOT NULL),0)",
	domain.Memory:  "1.0*sum(mem_bytes_sum)/nullif(sum(samples) FILTER(WHERE mem_bytes_sum IS NOT NULL),0)",
	domain.Network: "sum(net_rx_bytes + net_tx_bytes)",
	domain.Disk:    "sum(disk_read_bytes + disk_write_bytes)",
}

func (s *store) ReadAppTrends(ctx context.Context, h *domain.History, metric domain.ResourceMask, ids []string) (domain.AppTrends, error) {
	var out domain.AppTrends
	if h == nil || h.Window.ToMS < h.Window.FromMS || len(ids) == 0 {
		return out, fmt.Errorf("invalid app comparison")
	}
	expr := appTrendSQL[metric]
	if metric != domain.ActivityMonitor && expr == "" {
		return out, fmt.Errorf("unknown comparison metric %d", metric)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	params := make([]any, len(ids))
	for i, id := range ids {
		params[i] = id
	}
	in := "(" + strings.TrimSuffix(strings.Repeat("?,", len(ids)), ",") + ")"
	w := h.Window
	out.Daily = w.ToMS-w.FromMS > (36 * time.Hour).Milliseconds()
	if !out.Daily && metric != domain.ActivityMonitor {
		// A daily aggregate must never appear as a spike at midnight.
		r, err := s.db.Query(ctx, `SELECT EXISTS(SELECT 1 FROM resource_identities a CROSS JOIN app_sys_metrics m ON m.app_key=a.id
 WHERE a.app_id IN `+in+` AND m.minute_ms>=? AND m.minute_ms<? AND m.rollup_end_ms>m.minute_ms+3600000)`, append(params, w.FromMS, w.ToMS)...)
		if err != nil {
			return out, err
		}
		out.Daily = r.Values[0][0] == int64(1)
	}
	slots := h.Hours
	if out.Daily {
		slots = h.Days
	}
	out.Values = make(map[string][]*float64, len(ids))
	for _, id := range ids {
		out.Values[id] = make([]*float64, len(slots))
	}
	if metric == domain.ActivityMonitor {
		return out, s.appDurationTrends(ctx, w, slots, in, params, out.Values)
	}
	// Resolve legacy IDs once per chunk, then seek only the selected apps in each slot.
	offset := 0
	for chunk := range slices.Chunk(slots, 256) {
		sql := `WITH slots(i,lo,hi) AS (VALUES ` + strings.TrimSuffix(strings.Repeat("(?,?,?),", len(chunk)), ",") + `),
 selected AS MATERIALIZED (SELECT id,app_id FROM resource_identities WHERE app_id IN ` + in + `)
 SELECT i,a.app_id,` + expr + ` FROM selected a CROSS JOIN slots CROSS JOIN app_sys_metrics m
 WHERE m.app_key=a.id AND m.minute_ms>=lo AND m.minute_ms<hi
 AND (m.rollup_end_ms IS NULL OR m.rollup_end_ms<=hi) GROUP BY i,a.app_id`
		args := make([]any, 0, 3*len(chunk)+len(params))
		for i, b := range chunk {
			args = append(args, offset+i, b.StartMS, b.EndMS)
		}
		r, err := s.db.Query(ctx, sql, append(args, params...)...)
		if err != nil {
			return out, err
		}
		for _, row := range r.Values {
			out.Values[row[1].(string)][row[0].(int64)] = optionalFloat(row[2])
		}
		offset += len(chunk)
	}
	return out, nil
}

func (s *store) appDurationTrends(ctx context.Context, w domain.Window, slots []domain.Bucket, in string, params []any, values map[string][]*float64) error {
	for i, b := range slots {
		if b.ActiveMS+b.IdleMS+b.UnfilteredMS > 0 {
			for _, series := range values {
				series[i] = new(float64)
			}
		}
	}
	end, id := w.FromMS, int64(0)
	for {
		r, err := s.db.Query(ctx, `SELECT end_ms,rowid,start_ms,app_id FROM app_usage WHERE app_id IN `+in+`
 AND start_ms<? AND (end_ms,rowid)>(?,?) ORDER BY end_ms,rowid LIMIT 1024`, append(params, w.ToMS, end, id)...)
		if err != nil {
			return err
		}
		for _, row := range r.Values {
			end, id = row[0].(int64), row[1].(int64)
			start := row[2].(int64)
			series := values[row[3].(string)]
			for i := bucketIndex(slots, start); i < len(slots) && slots[i].StartMS < end; i++ {
				duration := min(end, slots[i].EndMS) - max(start, slots[i].StartMS)
				if series[i] == nil {
					series[i] = new(float64)
				}
				*series[i] += float64(duration)
			}
		}
		if len(r.Values) < 1024 {
			return nil
		}
	}
}
