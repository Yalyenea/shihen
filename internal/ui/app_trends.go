package ui

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"

	"shihen/internal/domain"
	"shihen/internal/locales"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func comparisonApps(h *domain.History, q appMatch, metric domain.ResourceMask) []comparedApp {
	var apps []comparedApp
	if metric == domain.ActivityMonitor {
		for _, a := range h.Apps {
			if q.matches(a.Name, a.AppID) {
				apps = append(apps, comparedApp{a.AppID, a.Name})
			}
		}
	} else {
		for _, a := range h.SysApps {
			if q.matches(a.Name, a.AppID) {
				apps = append(apps, comparedApp{a.AppID, a.Name})
			}
		}
	}
	slices.SortFunc(apps, func(a, b comparedApp) int {
		return cmp.Or(cmp.Compare(a.name, b.name), cmp.Compare(a.id, b.id))
	})
	for i := 0; i < len(apps); {
		j := i + 1
		for j < len(apps) && apps[j].name == apps[i].name {
			j++
		}
		if j > i+1 {
			for k := i; k < j; k++ {
				apps[k].name += fmt.Sprintf(" (%d)", k-i+1)
			}
		}
		i = j
	}
	return apps
}

// Retain a series' color across metric changes even if another app has no
// readings on the next tab. Resolve collisions before assigning new colors.
func (f appFilter) trendColors(apps []comparedApp) []s.Color {
	palette := []s.Color{colAccent, colTeal, colAmber, colCyan, colRose, s.LightDark(s.Hex("#9655a2"), s.Hex("#e092ec"))}
	result := make([]s.Color, len(apps))
	used := make([]bool, len(palette))
	for i, a := range apps {
		if index, ok := f.colors[a.name]; ok && !used[index] {
			result[i] = palette[index]
			used[index] = true
		}
	}
	for i, a := range apps {
		if result[i].IsSet() {
			continue
		}
		index := slices.Index(used, false)
		f.colors[a.name] = index
		result[i] = palette[index]
		used[index] = true
	}
	return result
}

func comparisonMetric(metric domain.ResourceMask) (string, func(float64) string) {
	bytes := func(v float64) string { return fmtBytes(int64(v)) }
	switch metric {
	case domain.CPU:
		return "CPU", percentTrend
	case domain.GPU:
		return "GPU", percentTrend
	case domain.Memory:
		return locales.CompareMemory(), bytes
	case domain.Network:
		return locales.CompareNetwork(), bytes
	case domain.Disk:
		return locales.CompareDisk(), bytes
	default:
		return locales.CompareDuration(), func(v float64) string { return fmtDurationMS(int64(v)) }
	}
}

func (st *appState) appTrendPanel(kinds domain.ResourceMask) {
	ui.Dynamic(func() {
		if kinds != domain.ActivityMonitor && st.sysMode.Get() != SysModeHistory {
			return
		}
		q := st.appFilter.current()
		if !q.active() {
			return
		}
		snap := st.systemHistory.Get()
		if snap == nil || snap.History == nil {
			return
		}
		h := snap.History
		metric := kinds
		if kinds == domain.CPU|domain.GPU {
			metric = domain.CPU
			if st.computeSort.Get() == "gpu" {
				metric = domain.GPU
			}
		}
		apps := comparisonApps(h, q, metric)
		if len(apps) < 2 {
			if len(q.terms)+len(q.pinned) >= 2 {
				ui.Text(locales.CompareNone()).Style(stMuted)
			}
			return
		}
		if len(apps) > 6 {
			ui.Text(locales.CompareNarrow()).Style(stMuted, s.Width(s.Fill))
			return
		}
		names := make([]string, len(apps))
		for i, app := range apps {
			names[i] = app.id
		}
		colors := st.appFilter.trendColors(apps)
		heading, format := comparisonMetric(metric)
		sectionHeader(locales.CompareTrend(), func() {
			if kinds == domain.CPU|domain.GPU {
				for _, key := range []string{"cpu", "gpu"} {
					ui.Text(strings.ToUpper(key)).Style(stRangeTab, s.When(func() bool { return st.computeSort.Get() == key }, stRangeTabActive)).Label(locales.CompareTrend() + " · " + strings.ToUpper(key)).OnClick(func() { st.computeSort.Set(key); st.computeDesc.Set(true) })
				}
			}
		})
		result := ui.NewAsync[struct{}](nil, func(ctx context.Context, _ struct{}) (domain.AppTrends, error) {
			return st.dash.ReadAppTrends(ctx, h, metric, names)
		})
		ui.Errored(func(_ error, _ func()) { ui.Text(locales.HistoryReadFailed()).Style(stMuted, s.TextColor(colRose)) }, func() {
			ui.Dynamic(func() {
				data := result.Get()
				slots, resolution := h.Hours, locales.CompareHours()
				if data.Daily {
					slots, resolution = h.Days, locales.CompareDays()
				}
				var lines []trendLine
				var observed bool
				for i, a := range apps {
					line := trendLine{name: a.name, color: colors[i], points: make([]barDatum, len(slots))}
					for j, v := range data.Values[a.id] {
						if v != nil {
							line.points[j] = barDatum{HasData: true, Value: *v}
							observed = true
						}
					}
					lines = append(lines, line)
				}
				if !observed {
					ui.Text(locales.CompareNone()).Style(stMuted)
					return
				}
				ui.Text(heading+" · "+resolution+" · "+locales.CompareMissing()).Style(stMuted, s.Width(s.Fill))
				trendChart(locales.CompareTrend()+" · "+heading, slots, lines, 0, format)
			})
		})
	})
}
