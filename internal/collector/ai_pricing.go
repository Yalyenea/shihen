package collector

import "shihen/internal/domain"

func estimate(u *domain.Usage, write, hour int64) {
	if write > 0 {
		u.CacheWriteTokens = new(write)
	}
	if u.InputTokens == nil || u.CachedTokens == nil || u.OutputTokens == nil {
		return
	}
	cost, ok := domain.EstimateAICost(u.Model, *u.InputTokens, *u.CachedTokens, *u.OutputTokens, write, hour)
	if !ok {
		return
	}
	u.CostUSDMicros = new(cost)
	u.CostKind = new("estimated")
}
