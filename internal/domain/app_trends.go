package domain

import "context"

// AppTrends is aligned with History.Hours or History.Days. A nil reading
// denotes a missing observation, distinct from a recorded zero.
type AppTrends struct {
	Daily  bool
	Values map[string][]*float64
}

// AppTrendReader reads selected series only when a comparison is visible.
// The supplied history carries the same immutable time boundaries as the UI.
type AppTrendReader interface {
	ReadAppTrends(context.Context, *History, ResourceMask, []string) (AppTrends, error)
}
