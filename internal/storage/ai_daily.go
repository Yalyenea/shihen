package storage

import (
	"cmp"
	"context"
	"maps"
	"slices"

	"shihen/internal/domain"
)

// Prefer detailed sessions for each model and day, even if they were
// restored after the daily report. Never charge a whole day to a partial range.
func (s *store) dailyTokens(ctx context.Context, from, to int64, add func(int64, string, int64)) error {
	rows, err := s.db.Query(ctx, `SELECT d.start_ms,d.model,d.tokens FROM ai_daily d
 WHERE d.start_ms>=? AND d.start_ms<? AND d.end_ms<=? AND NOT EXISTS (
 SELECT 1 FROM ai_usage u JOIN ai_series a ON a.id=u.series
 WHERE u.at_ms>=d.start_ms AND u.at_ms<d.end_ms AND u.source='ai:claude' AND a.model=d.model)
 ORDER BY d.start_ms,d.model`, from, to, to)
	if err != nil {
		return err
	}
	for _, row := range rows.Values {
		add(row[0].(int64), row[1].(string), row[2].(int64))
	}
	return nil
}

func (s *store) readDailyAI(ctx context.Context, h *domain.History) error {
	added := false
	err := s.dailyTokens(ctx, h.Window.FromMS, h.Window.ToMS, func(start int64, model string, tokens int64) {
		group := domain.AIGroup{Source: "ai:claude", Provider: "anthropic", Account: "local", Agent: "claude", Model: model}
		i := slices.IndexFunc(h.AI, func(a domain.AITotal) bool { return a.AIGroup == group })
		if i < 0 {
			i = len(h.AI)
			h.AI = append(h.AI, domain.AITotal{AIGroup: group})
			added = true
		}
		h.AI[i].DailyTokens += tokens
		h.AI[i].PartialRequests = true
		if len(h.Days) == 0 { // The tray requests totals without calendar buckets.
			return
		}
		day := &h.Days[bucketIndex(h.Days, start)]
		if day.AIByAgent == nil {
			day.AIByAgent = make(map[string]domain.AIBucket)
		} else if len(h.Hours) == 0 {
			// Keep the cached day free of daily totals added after this query.
			day.AIByAgent = maps.Clone(day.AIByAgent)
		}
		a := day.AIByAgent["claude"]
		a.DailyTokens += tokens
		day.AIByAgent["claude"] = a
		day.AI.DailyTokens += tokens
	})
	if err == nil && added {
		slices.SortFunc(h.AI, func(a, b domain.AITotal) int {
			return cmp.Or(
				cmp.Compare(a.Source, b.Source),
				cmp.Compare(a.Provider, b.Provider),
				cmp.Compare(a.Account, b.Account),
				cmp.Compare(a.Agent, b.Agent),
				cmp.Compare(a.Model, b.Model),
			)
		})
	}
	return err
}
