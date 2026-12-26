package storage

import (
	"context"
	"slices"
	"sort"
	"strings"
	"time"

	"shihen/internal/domain"
)

// ReadActivity shares only immutable completed days. The last day always has
// a full calendar boundary for navigation, but its totals stop at now.
func (s *store) ReadActivity(ctx context.Context, now time.Time) ([]domain.ActivityDay, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	days := make([]domain.ActivityDay, 365)
	start := domain.DayStart(now, 1-len(days)).UnixMilli()
	cached := 0
	for i := range days {
		d := &days[i]
		d.StartMS = start
		d.EndMS = domain.DayStart(now, i+2-len(days)).UnixMilli()
		start = d.EndMS
		if i == cached && i < len(s.days) && d.StartMS == s.days[i].StartMS && d.EndMS == s.days[i].EndMS {
			*d = s.days[i]
			cached++
		}
	}
	last := &days[len(days)-1]
	end := last.EndMS
	last.EndMS = now.UnixMilli()
	if err := s.activitySessions(ctx, days[cached:]); err != nil {
		return nil, err
	}
	for chunk := range slices.Chunk(days[cached:], 256) {
		sql := "WITH days(i,lo,hi) AS (VALUES " + strings.TrimSuffix(strings.Repeat("(?,?,?),", len(chunk)), ",") + ") "
		args := make([]any, 0, len(chunk)*3)
		for i, d := range chunk {
			args = append(args, i, d.StartMS, d.EndMS)
		}
		rows, err := s.db.Query(ctx, sql+`SELECT i,sum(alpha+digit+enter_key+backspace+modifier+shortcut+arrow+space+other)
 FROM days JOIN key_stats ON minute_ms>=lo AND minute_ms<hi GROUP BY i`, args...)
		if err != nil {
			return nil, err
		}
		for _, r := range rows.Values {
			d := &chunk[r[0].(int64)]
			d.Keystrokes = r[1].(int64)
			d.Observed |= domain.KeyboardMonitor
		}
		rows, err = s.db.Query(ctx, sql+`SELECT i,agent,sum(coalesce(input_tokens,0)+coalesce(output_tokens,0))
 FROM days JOIN ai_usage ON at_ms>=lo AND at_ms<hi JOIN ai_series ON series=ai_series.id GROUP BY i,agent`, args...)
		if err != nil {
			return nil, err
		}
		for _, r := range rows.Values {
			d := &chunk[r[0].(int64)]
			if d.TokensByAgent == nil {
				d.TokensByAgent = make(map[string]int64)
			}
			tokens := r[2].(int64)
			d.TokensByAgent[r[1].(string)] = tokens
			d.AITokens += tokens
			d.Observed |= domain.AIMonitor
		}
	}
	if err := s.dailyTokens(ctx, days[cached].StartMS, last.EndMS, func(start int64, model string, tokens int64) {
		i := sort.Search(len(days), func(i int) bool { return days[i].EndMS > start })
		d := &days[i]
		if d.TokensByAgent == nil {
			d.TokensByAgent = make(map[string]int64)
		}
		d.TokensByAgent["claude"] += tokens
		d.AITokens += tokens
		d.Observed |= domain.AIMonitor
	}); err != nil {
		return nil, err
	}
	last.EndMS = end
	s.days = days[:len(days)-1]
	return days, nil
}

// A JOIN per day would rescan the entire suffix of the end_ms index.
func (s *store) activitySessions(ctx context.Context, days []domain.ActivityDay) error {
	end, id := days[0].StartMS, int64(0)
	for {
		rows, err := s.db.Query(ctx, `SELECT end_ms,rowid,start_ms,kind,app_id,app_name FROM app_usage
 WHERE end_ms>? AND start_ms<? AND (end_ms,rowid)>(?,?) ORDER BY end_ms,rowid LIMIT 1024`, days[0].StartMS, days[len(days)-1].EndMS, end, id)
		if err != nil {
			return err
		}
		for _, r := range rows.Values {
			end, id = r[0].(int64), r[1].(int64)
			start := r[2].(int64)
			for i := sort.Search(len(days), func(i int) bool { return days[i].EndMS > start }); i < len(days) && days[i].StartMS < end; i++ {
				d := &days[i]
				if ms := min(end, d.EndMS) - max(start, d.StartMS); ms > 0 {
					d.Observed |= domain.ActivityMonitor
					if r[3] != "idle" {
						d.ActiveMS += ms
						if d.Apps == nil {
							d.Apps = make(map[string]domain.AppActivity)
						}
						key := r[4].(string)
						app := d.Apps[key]
						app.Name = r[5].(string)
						app.ActiveMS += ms
						d.Apps[key] = app
					}
				}
			}
		}
		if len(rows.Values) < 1024 {
			return nil
		}
	}
}

func (s *store) invalidateDays(at int64) {
	for len(s.days) > 0 && s.days[len(s.days)-1].EndMS > at {
		s.days = s.days[:len(s.days)-1]
	}
}
