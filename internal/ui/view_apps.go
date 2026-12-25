package ui

import (
	"cmp"
	"fmt"
	"slices"

	"shihen/internal/domain"
	"shihen/internal/locales"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const defaultTableLimit = 15

func viewApps(st *appState) {
	query := st.appFilter.query
	sortCol := ui.NewSignal("active")
	sortDesc := ui.NewSignal(true)
	expanded := ui.NewSignal(false)
	focusHint := locales.FocusHint()

	ui.Column().Style(s.Width(s.Fill), s.Gap(34)).Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.Gap(10)).Children(func() {
			st.pageToolbar(ui.Row().Style(s.Width(s.Fill), s.Justify(s.End))).Children(func() {
				rangePicker(st.rangeState)
			})
			metricRow(func() {
				currentHint := locales.CurrentAppHint()
				ui.Column().Style(s.Width(s.Fill), s.Padding(8, 10), s.Radius(10), s.Gap(6)).Tooltip(currentHint).Children(func() {
					ui.Text(locales.Current()).Style(stMicroLabel)
					ui.Text(func() string {
						snap := st.historyFrame.Get()
						if snap == nil || snap.Current == nil || snap.Current.Name == "" {
							return "—"
						}
						return snap.Current.Name
					}).Style(stKPIVal, s.SingleLine(true))
				})

				kpi(locales.Active(), func() string {
					snap := st.historyFrame.Get()
					if snap == nil || snap.History == nil {
						return "—"
					}
					return fmtDurationMS(snap.History.ActiveMS + snap.History.UnfilteredMS)
				}, nil).Tooltip(locales.ActiveTimeHint())

				kpi(locales.Focus(), func() string {
					snap := st.historyFrame.Get()
					if snap == nil || snap.History == nil {
						return "—"
					}
					return fmtDurationMS(snap.History.FocusMS)
				}, nil).Tooltip(focusHint)

				kpi(locales.Idle(), func() string {
					snap := st.historyFrame.Get()
					if snap == nil || snap.History == nil {
						return "—"
					}
					return fmtDurationMS(snap.History.IdleMS)
				}, nil).Tooltip(locales.IdleTimeHint())
			})
		})

		detailActivity(st, domain.ActivityMonitor, locales.ActiveTime())
		ui.Column().Style(s.Width(s.Fill), s.Gap(16)).Children(func() {
			sectionHeader(locales.TimeDistribution(), nil)
			ui.Dynamic(func() {
				snap := st.historyFrame.Get()
				if snap == nil || snap.History == nil {
					bucketBarChart(locales.TimeDistribution(), 136, nil, colAccent)
					return
				}
				h := snap.History
				useDays := h.Window.ToMS-h.Window.FromMS > 36*3600_000 && len(h.Days) > 0
				src := h.Hours
				if useDays {
					src = h.Days
				}
				bars := make([]barDatum, 0, len(src))
				for _, b := range src {
					cov := b.ActiveMS + b.IdleMS + b.UnfilteredMS
					act := b.ActiveMS + b.UnfilteredMS
					lbl := formatAxisHour(b.StartMS, useDays)
					bars = append(bars, barDatum{
						Label:   lbl,
						Value:   float64(act) / 60000.0,
						HasData: cov > 0,
						Tip:     fmt.Sprintf("%s · %s", lbl, fmtDurationMS(act)),
					})
				}
				bucketBarChart(locales.TimeDistribution(), 136, bars, colAccent)
			})
		})

		ui.Column().Style(s.Width(s.Fill), s.Gap(12)).Children(func() {
			sectionHeader(locales.Ranking(), func() {
				compactSearchField(query, locales.FilterApps(), locales.FilterRanking())
			})
			st.comparison(domain.ActivityMonitor)
			ui.Dynamic(func() {
				snap := st.historyFrame.Get()
				q := st.appFilter.current()
				activeCol := sortCol.Get()
				desc := sortDesc.Get()
				isExp := expanded.Get()

				if snap == nil || snap.History == nil || len(snap.History.Apps) == 0 {
					ui.Text(locales.NoAppActivity()).Style(stSubtle)
					return
				}

				filtered := make([]domain.AppTotal, 0, len(snap.History.Apps))
				for _, a := range snap.History.Apps {
					if q.includes(foregroundApp(a)) {
						filtered = append(filtered, a)
					}
				}
				if len(filtered) == 0 {
					ui.Text(locales.NoMatches()).Style(stSubtle)
					return
				}

				slices.SortFunc(filtered, func(a, b domain.AppTotal) int {
					var primary int
					switch activeCol {
					case "focus":
						primary = cmp.Compare(a.FocusMS, b.FocusMS)
					case "switches":
						primary = cmp.Compare(a.Switches, b.Switches)
					default:
						primary = cmp.Compare(a.ActiveMS+a.UnfilteredMS, b.ActiveMS+b.UnfilteredMS)
					}
					if desc {
						primary = -primary
					}
					return cmp.Or(
						primary,
						cmp.Compare(b.ActiveMS+b.UnfilteredMS, a.ActiveMS+a.UnfilteredMS),
						cmp.Compare(a.Name, b.Name),
					)
				})

				totalMS := snap.History.ActiveMS + snap.History.UnfilteredMS
				if totalMS <= 0 {
					totalMS = 1
				}

				totalFiltered := len(filtered)
				visible := filtered
				if !isExp && len(visible) > defaultTableLimit {
					visible = visible[:defaultTableLimit]
				}

				curID := ""
				if snap.Current != nil {
					curID = snap.Current.AppID
				}

				onToggle := func(key string) { toggleSort(sortCol, sortDesc, key) }

				cols := s.Columns(s.Tracks(s.Fr(1), s.Fr(0.65).Max(140), s.Fixed(78), s.Fixed(74), s.Fixed(58)))
				ui.Column().Style(s.Width(s.Fill), s.Margin(0, -10, 0, -10), s.Gap(4)).Children(func() {
					ui.Box().Style(s.Width(s.Fill), cols, s.Gap(14), s.Padding(4, 10, 6, 10)).Children(func() {
						ui.Text(locales.Apps()).Style(stMicroLabel)
						ui.Text(locales.Share()).Style(stMicroLabel)
						sortableColHeader(locales.Active(), "active", activeCol, desc, onToggle)
						sortableColHeader(locales.Focus(), "focus", activeCol, desc, onToggle)
						sortableColHeader(locales.Switches(), "switches", activeCol, desc, onToggle)
					})

					for _, a := range visible {
						dur := a.ActiveMS + a.UnfilteredMS
						pct := float64(dur) * 100 / float64(totalMS)
						barCol := colAccent
						if curID != "" && a.AppID == curID {
							barCol = colTeal
						}
						ui.Box().Style(
							s.Width(s.Fill), cols, s.Gap(14), s.Align(s.Center),
							s.Padding(9, 10),
							s.Radius(10),
							s.Hover(s.Background(colHover)),
						).Children(func() {
							st.appFilter.name(a.Name, a.Name, foregroundApp(a))
							ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
								ui.Box().Style(s.Grow(1)).Children(func() {
									slimBar(pct, barCol, 5)
								})
								ui.Text(fmt.Sprintf("%2.0f%%", pct)).Style(stSubtle, s.Width(30), s.TextAlign(s.End))
							})
							ui.Text(fmtDurationMS(dur)).Style(stNum, s.TextAlign(s.End))
							ui.Text(fmtDurationMS(a.FocusMS)).Style(stNumMuted, s.TextAlign(s.End)).Tooltip(focusHint)
							ui.Text(fmt.Sprintf("%d", a.Switches)).Style(stNumMuted, s.TextAlign(s.End))
						})
					}

					expandToggle(totalFiltered, defaultTableLimit, isExp, expanded, locales.ExpandAll())
				})
			})
		})
	})
}

// compactSearchField renders a borderless search box sized for section headers.
func compactSearchField(query *ui.Signal[string], placeholder, label string) {
	searchField(query, placeholder, label).Style(s.Width(168))
}

func searchField(query *ui.Signal[string], placeholder, label string) ui.Element {
	return ui.SearchField(query).
		Placeholder(placeholder).
		Label(label).
		Style(
			s.Height(26),
			s.MinHeight(26),
			s.Padding(4, 24, 4, 28),
			s.FontSize(12),
			s.Radius(8),
			s.BorderWidth(0),
			s.Background(colHover),
			s.Hover(s.Background(colActiveBg)),
			s.Focused(s.Background(colActiveBg)),
		)
}

func sortableColHeader(label, key, activeCol string, desc bool, onToggle func(string)) {
	active := activeCol == key
	col := colMuted
	if active {
		col = colInk
	}
	ui.Row().Style(stMicroLabel, s.TextColor(col), s.Align(s.Center), s.Justify(s.End), s.Gap(3),
		s.Cursor(s.CursorPointer), s.Hover(s.TextColor(colInk)),
	).Label(locales.SortBy(label)).OnClick(func() { onToggle(key) }).Children(func() {
		ui.Text(label).Style(s.SingleLine(true))
		if active {
			icon := icoChevronUp
			if desc {
				icon = icoChevronDown
			}
			ui.Icon(icon).Style(stChevron, s.Width(10), s.Height(10))
		}
	})
}

func toggleSort(sortCol *ui.Signal[string], sortDesc *ui.Signal[bool], key string) {
	if sortCol.Peek() == key {
		sortDesc.Set(!sortDesc.Peek())
		return
	}
	sortCol.Set(key)
	sortDesc.Set(true)
}

func expandToggle(total, limit int, isExp bool, expanded *ui.Signal[bool], expandPrefix string) {
	if total <= limit {
		return
	}
	lbl := fmt.Sprintf("%s (%d)", expandPrefix, total)
	if isExp {
		lbl = locales.Collapse()
	}
	ui.Row().Style(s.Width(s.Fill), s.Padding(6, 10, 0, 10)).Children(func() {
		ui.Text(lbl).Style(
			stRangeTab,
			s.FontSize(12),
			s.TextColor(colMuted),
			s.Hover(s.TextColor(colInk), s.Background(colHover)),
		).Label(lbl).OnClick(func() {
			expanded.Set(!expanded.Peek())
		})
	})
}
