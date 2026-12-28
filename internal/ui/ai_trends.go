package ui

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"time"

	"shihen/internal/domain"
	"shihen/internal/locales"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type quotaTrack struct{ source, provider, account, scope string }

func trackOf(q domain.Quota) quotaTrack {
	return quotaTrack{q.Source, q.Provider, q.Account, q.Scope}
}

func quotaReading(q domain.Quota) (float64, bool) {
	switch {
	case q.UsedPct != nil:
		return max(0, min(100, 100-*q.UsedPct)), true
	case q.Remaining != nil && q.Capacity != nil && *q.Capacity > 0:
		return 100 * *q.Remaining / *q.Capacity, true
	case q.Remaining != nil && q.Unit != nil && *q.Unit == "percent":
		return *q.Remaining, true
	}
	return 0, false
}

func quotaHistory(slots []domain.Bucket, agent string) ([]quotaTrack, map[quotaTrack][]barDatum) {
	tracks := map[quotaTrack][]barDatum{}
	previous := map[quotaTrack]domain.Quota{}
	var keys []quotaTrack
	for i, b := range slots {
		for _, q := range b.QuotaPoints {
			if !weeklyQuota(q.Scope) || (agent != "all" && q.Source != "ai:"+agent) {
				continue
			}
			v, ok := quotaReading(q)
			if !ok {
				continue
			}
			key := trackOf(q)
			if tracks[key] == nil {
				keys = append(keys, key)
				tracks[key] = make([]barDatum, len(slots))
			}
			d := barDatum{Value: v, HasData: true, Tip: percentTrend(v)}
			d.Tip += "\n" + fmt.Sprintf(locales.QuotaSample(), time.UnixMilli(q.AtMS).Format("01/02 15:04"))
			if prior := previous[key]; prior.ResetMS != nil {
				at := *prior.ResetMS
				before, _ := quotaReading(prior)
				// Reset estimates can drift. Only break early if a new window
				// also replenishes the balance, as in the quota ring comparison.
				d.Break = q.AtMS >= at || (q.ResetMS != nil && *q.ResetMS > at+5000 && v > before+5)
			}
			if q.ResetMS != nil {
				d.Tip += " · " + fmt.Sprintf(locales.QuotaResetAt(), time.UnixMilli(*q.ResetMS).Format("01/02 15:04"))
			}
			previous[key] = q
			tracks[key][i] = d
		}
	}
	slices.SortStableFunc(keys, func(a, b quotaTrack) int {
		return cmp.Or(cmp.Compare(quotaPriority(a.source), quotaPriority(b.source)), cmp.Compare(a.source, b.source))
	})
	return keys, tracks
}

func quotaPriority(source string) int {
	switch source {
	case "ai:codex":
		return 0
	case "ai:agy":
		return 2
	}
	return 1
}

func (st *appState) quotaTrend(h *domain.History, agent string, selected *ui.Signal[quotaTrack]) {
	slots := trendSlots(h)
	keys, tracks := quotaHistory(slots, agent)
	if len(keys) == 0 {
		return
	}
	active := selected.Get()
	if tracks[active] == nil {
		active = keys[0]
	}
	names := make(map[quotaTrack]string, len(keys))
	for _, k := range keys {
		name := friendlyQuotaTitle(domain.Quota{Source: k.source, Provider: k.provider, Scope: k.scope})
		if slices.ContainsFunc(keys, func(other quotaTrack) bool { return other.source == k.source && other.scope == k.scope && other != k }) {
			name += " · " + k.account[:min(6, len(k.account))]
		}
		names[k] = name
	}
	st.section().Style(s.Width(s.Fill), s.Gap(9)).Children(func() {
		sectionHeader(locales.AiLimitTrend(), nil)
		ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Gap(4)).Children(func() {
			for _, k := range keys {
				ui.Text(names[k]).Label(locales.AiLimitTrack(names[k])).Style(stRangeTab, s.When(active == k, stRangeTabActive)).OnClick(func() { selected.Set(k) })
			}
		})
		draw := func(buckets []domain.Bucket, points []barDatum) {
			if len(points) == 0 {
				return
			}
			trendChart(locales.AiLimitTrend(), buckets, []trendLine{{name: names[active], color: colTeal, points: points, curve: true}}, 100, percentTrend)
		}
		if !h.Window.Daily() {
			draw(slots, tracks[active])
			return
		}
		series := domain.Quota{Source: active.source, Provider: active.provider, Account: active.account, Scope: active.scope}
		result := ui.NewAsync[struct{}](nil, func(ctx context.Context, _ struct{}) ([]domain.Bucket, error) {
			return st.dash.ReadQuotaTrend(ctx, h.Window, series)
		})
		ui.Errored(func(_ error, _ func()) { ui.Text(locales.HistoryReadFailed()).Style(stMuted, s.TextColor(colRose)) }, func() {
			ui.Dynamic(func() {
				detail := result.Get()
				_, points := quotaHistory(detail, agent)
				draw(detail, points[active])
			})
		})
	})
}

func trendCadence(h *domain.History) string {
	if h.Window.Daily() && len(h.Days) > 0 {
		return locales.AiDay()
	}
	if len(h.AIIntervals) > 0 {
		return locales.AiHalfHour()
	}
	return locales.AiHour()
}
