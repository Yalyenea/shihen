package ui

import (
	"math"
	"time"

	"shihen/internal/domain"
	"shihen/internal/locales"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Store the choice, not a resolved window: relative presets keep rolling.
type rangeSelection struct {
	preset       domain.Range
	fromMS, toMS int64
}

func (st *rangeState) selection() rangeSelection {
	return rangeSelection{st.selectedRange.Peek(), st.customFromMS.Peek(), st.customToMS.Peek()}
}

func (st *windowState) setSeparateRanges(on bool) {
	if !on {
		st.pageRanges = nil
		return
	}
	current := st.selection()
	st.pageRanges = map[string]rangeSelection{
		PageOverview: current, PageApps: current, PageAI: current, PageKeys: current, PageSystem: current,
	}
}

func (st *windowState) switchPageRange(page, previous string) {
	if st.pageRanges == nil || previous == "" {
		return
	}
	current := st.selection()
	// Settings uses its own export picker. Keep the last history range active there.
	if previous != PageSettings {
		st.pageRanges[previous] = current
	}
	next, ok := st.pageRanges[page]
	if !ok || next == current {
		return
	}
	if next.preset == domain.Custom {
		st.selectCustom(next.fromMS, next.toMS)
	} else {
		st.selectPreset(next.preset)
	}
}

type rangePreset struct {
	Range domain.Range
	Label string
}

func rangePresets() []rangePreset {
	return []rangePreset{
		{Range: domain.Today, Label: locales.DayOne()},
		{Range: domain.Days3, Label: locales.DaysThree()},
		{Range: domain.Days7, Label: locales.WeekOne()},
		{Range: domain.Days14, Label: locales.WeeksTwo()},
		{Range: domain.Days30, Label: locales.DaysThirty()},
		{Range: domain.Days90, Label: locales.DaysNinety()},
		{Range: domain.AllTime, Label: locales.AllTime()},
	}
}

func localDayStart(t time.Time) time.Time {
	return domain.DayStart(t.Local(), 0)
}

func daySpanCount(start, end time.Time) int {
	return max(int(math.Round(end.Sub(start).Hours()/24)), 1)
}

func presetForDays(days int) (domain.Range, bool) {
	for _, p := range rangePresets() {
		if int(p.Range) == days {
			return p.Range, true
		}
	}
	return 0, false
}

func yesterdayBounds(now time.Time) (int64, int64) {
	today := localDayStart(now)
	return domain.DayStart(today, -1).UnixMilli(), today.UnixMilli()
}

func thisMonthBounds(now time.Time) (int64, int64) {
	today := localDayStart(now)
	monthStart := domain.DayStart(today, 1-today.Day())
	return monthStart.UnixMilli(), domain.DayStart(today, 1).UnixMilli()
}

func isCustomBounds(st *rangeState, fromMS, toMS int64) bool {
	return st.selectedRange.Get() == domain.Custom &&
		st.customFromMS.Get() == fromMS &&
		st.customToMS.Get() == toMS
}

func canStepForward(st *rangeState) bool {
	if st.selectedRange.Get() != domain.Custom {
		return false
	}
	to := st.customToMS.Get()
	if to <= 0 {
		return false
	}
	tomorrow := domain.DayStart(time.Now(), 1).UnixMilli()
	return to < tomorrow
}

func isHourlyPeriod(from, to int64) bool {
	return to-from == (24*time.Hour).Milliseconds() && localDayStart(time.UnixMilli(from)).UnixMilli() != from
}

func stepRange(st *rangeState, dir int) {
	now := time.Now()
	today := localDayStart(now)
	tomorrow := domain.DayStart(today, 1)

	if st.selectedRange.Peek() == domain.Last24Hours {
		if dir < 0 {
			st.selectCustom(now.Add(-48*time.Hour).UnixMilli(), now.Add(-24*time.Hour).UnixMilli())
		}
		return
	}
	var start, end time.Time
	var days int
	if st.selectedRange.Peek() == domain.Custom {
		fromMS := st.customFromMS.Peek()
		toMS := st.customToMS.Peek()
		if isHourlyPeriod(fromMS, toMS) {
			step := int64(dir) * (toMS - fromMS)
			if dir > 0 && toMS+step > now.Add(-24*time.Hour).UnixMilli() {
				st.selectPreset(domain.Last24Hours)
			} else {
				st.selectCustom(fromMS+step, toMS+step)
			}
			return
		}
		if fromMS > 0 && toMS > fromMS {
			start = localDayStart(time.UnixMilli(fromMS))
			end = domain.DayStart(time.UnixMilli(toMS-1), 1)
			days = daySpanCount(start, end)
		}
	}
	if days == 0 {
		r := int(st.selectedRange.Peek())
		if r <= 0 {
			r = 1
		}
		days = r
		end = tomorrow
		start = domain.DayStart(today, 1-days)
	}

	if dir < 0 {
		newEnd := start
		newStart := domain.DayStart(start, -days)
		st.selectCustom(newStart.UnixMilli(), newEnd.UnixMilli())
		return
	}

	if !end.Before(tomorrow) {
		return
	}
	newStart := end
	newEnd := domain.DayStart(end, days)
	if !newEnd.Before(tomorrow) {
		if preset, ok := presetForDays(days); ok {
			st.selectPreset(preset)
			return
		}
		newEnd = tomorrow
		newStart = domain.DayStart(tomorrow, -days)
	}
	st.selectCustom(newStart.UnixMilli(), newEnd.UnixMilli())
}

// rangePicker renders compact period-stepping controls beside a borderless dropdown trigger
// with quick presets (including 昨天 and 本月) and a custom date-range calendar popover.
func rangePicker(st *rangeState) {
	open := ui.NewSignal(false)
	customMode := ui.NewSignal(false)
	calRange := ui.NewSignal(ui.DateRange{})
	invalid := ui.NewSignal(false)

	var trigger ui.Element
	ui.Row().Style(s.Gap(2), s.Align(s.Center)).Children(func() {
		ui.Box().Style(
			s.Width(24),
			s.Height(26),
			s.Radius(7),
			s.Align(s.Center),
			s.Justify(s.Center),
			s.Dynamic(func() s.Attr {
				if st.selectedRange.Get() != domain.AllTime {
					return s.Of(
						s.TextColor(colMuted),
						s.Cursor(s.CursorPointer),
						s.Hover(s.Background(colHover), s.TextColor(colInk)),
					)
				}
				return s.TextColor(colBarIdle)
			}),
		).Disabled(func() bool { return st.selectedRange.Get() == domain.AllTime }).Label(locales.PreviousPeriod()).Tooltip(locales.PreviousPeriod()).OnClick(func() {
			open.Set(false)
			stepRange(st, -1)
		}).Children(func() {
			ui.Icon(icoChevronLeft).Style(stChevron)
		})

		trigger = ui.Row().Style(
			s.Padding(5, 10),
			s.Radius(8),
			s.Gap(5),
			s.Align(s.Center),
			s.TextColor(colMuted),
			s.Cursor(s.CursorPointer),
			s.Hover(s.Background(colHover), s.TextColor(colInk)),
			s.When(open, s.Background(colActiveBg), s.TextColor(colInk)),
		).Label(locales.DateRange()).OnClick(func() {
			next := !open.Peek()
			if next {
				customMode.Set(false)
			}
			open.Set(next)
		}).Children(func() {
			ui.Icon(icoCalendar).Style(stPickerIcon)
			ui.Text(st.rangeLabel).Style(s.FontSize(12), s.FontWeight(s.Medium), s.NoWrap(true))
		})

		ui.Box().Style(
			s.Width(24),
			s.Height(26),
			s.Radius(7),
			s.Align(s.Center),
			s.Justify(s.Center),
			s.Dynamic(func() s.Attr {
				if canStepForward(st) {
					return s.Of(
						s.TextColor(colMuted),
						s.Cursor(s.CursorPointer),
						s.Hover(s.Background(colHover), s.TextColor(colInk)),
					)
				}
				return s.TextColor(colBarIdle)
			}),
		).Label(locales.NextPeriod()).Tooltip(locales.NextPeriod()).OnClick(func() {
			open.Set(false)
			stepRange(st, 1)
		}).Children(func() {
			ui.Icon(icoChevronRight).Style(stChevron)
		})
	})

	ui.Popover(trigger, open, func(panel ui.Element) {
		panel.Style(
			s.Background(colCanvas),
			s.BorderWidth(0),
			s.Radius(12),
			s.Padding(6),
			s.Shadow(s.BoxShadow{Y: 8, Blur: 24, Color: s.RGBA(0, 0, 0, 0.14)}),
		)

		ui.Show(customMode, func() {
			// Custom date range calendar view.
			ui.Column().Style(s.Padding(6), s.Gap(10)).Children(func() {
				ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
					ui.Row().Label(locales.Back()).Style(s.Gap(3), s.Align(s.Center),
						s.FontSize(12),
						s.FontWeight(s.Medium),
						s.TextColor(colMuted),
						s.Padding(3, 6),
						s.Radius(6),
						s.Cursor(s.CursorPointer),
						s.Hover(s.Background(colHover), s.TextColor(colInk)),
					).OnClick(func() { customMode.Set(false) }).Children(func() {
						ui.Icon(icoChevronLeft).Style(stChevron)
						ui.Text(locales.Back())
					})
					ui.Spacer()
					ui.Text(locales.CustomPeriod()).Style(s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(colInk))
					ui.Spacer()
				})

				ui.Show(invalid, func() { ui.Text(locales.InvalidFuture()).Style(stMuted, s.TextColor(colRose)) })
				ui.RangeCalendar(calRange).OnChoose(func(dr ui.DateRange) {
					if dr.IsZero() {
						return
					}
					start := domain.DayStart(dr.Start, 0)
					end := domain.DayStart(dr.End, 1)
					today := localDayStart(time.Now())
					if start.After(today) || end.After(domain.DayStart(today, 1)) {
						invalid.Set(true)
						calRange.Set(ui.DateRange{Start: today, End: today})
						return
					}
					st.selectCustom(start.UnixMilli(), end.UnixMilli())
					open.Set(false)
					customMode.Set(false)
				}).Label(locales.CustomRange())
			})
		}, func() {
			menuRow := func(label string, active func() bool, onClick func()) {
				ui.Row().Style(
					s.Width(s.Fill),
					s.Padding(7, 10),
					s.Radius(8),
					s.Align(s.Center),
					s.TextColor(colMuted),
					s.Cursor(s.CursorPointer),
					s.Hover(s.Background(colHover), s.TextColor(colInk)),
					s.When(active, s.Background(colActiveBg), s.TextColor(colInk), s.FontWeight(s.Semibold)),
				).Label(label).OnClick(onClick).Children(func() {
					ui.Text(label).Style(s.FontSize(12), s.NoWrap(true), s.Grow(1))
				})
			}

			// Preset dropdown menu.
			ui.Column().Style(s.Width(144), s.Gap(2)).Children(func() {
				menuRow(locales.DayOne(), func() bool { return st.selectedRange.Get() == domain.Today }, func() {
					st.selectPreset(domain.Today)
					open.Set(false)
				})
				menuRow(locales.Last24Hours(), func() bool { return st.selectedRange.Get() == domain.Last24Hours }, func() {
					st.selectPreset(domain.Last24Hours)
					open.Set(false)
				})
				menuRow(locales.Yesterday(), func() bool {
					f, t := yesterdayBounds(time.Now())
					return isCustomBounds(st, f, t)
				}, func() {
					f, t := yesterdayBounds(time.Now())
					st.selectCustom(f, t)
					open.Set(false)
				})
				for _, p := range rangePresets()[1:4] {
					pr := p
					menuRow(pr.Label, func() bool { return st.selectedRange.Get() == pr.Range }, func() {
						st.selectPreset(pr.Range)
						open.Set(false)
					})
				}
				menuRow(locales.ThisMonth(), func() bool {
					f, t := thisMonthBounds(time.Now())
					return isCustomBounds(st, f, t)
				}, func() {
					f, t := thisMonthBounds(time.Now())
					st.selectCustom(f, t)
					open.Set(false)
				})
				for _, p := range rangePresets()[4:] {
					pr := p
					menuRow(pr.Label, func() bool { return st.selectedRange.Get() == pr.Range }, func() {
						st.selectPreset(pr.Range)
						open.Set(false)
					})
				}

				ui.Row().Style(
					s.Width(s.Fill),
					s.Padding(7, 10),
					s.Radius(8),
					s.Align(s.Center),
					s.TextColor(colMuted),
					s.Cursor(s.CursorPointer),
					s.Hover(s.Background(colHover), s.TextColor(colInk)),
					s.When(func() bool {
						if st.selectedRange.Get() != domain.Custom {
							return false
						}
						now := time.Now()
						yf, yt := yesterdayBounds(now)
						mf, mt := thisMonthBounds(now)
						return !isCustomBounds(st, yf, yt) && !isCustomBounds(st, mf, mt)
					}, s.Background(colActiveBg), s.TextColor(colInk), s.FontWeight(s.Semibold)),
				).Label(locales.MoreRanges()).OnClick(func() {
					now := time.Now()
					if st.selectedRange.Peek() == domain.Custom {
						fromMS := st.customFromMS.Peek()
						toMS := st.customToMS.Peek()
						if fromMS > 0 && toMS > fromMS {
							calRange.Set(ui.DateRange{
								Start: time.UnixMilli(fromMS).Local(),
								End:   time.UnixMilli(toMS - 1).Local(),
							})
						}
					}
					if calRange.Peek().IsZero() {
						calRange.Set(ui.DateRange{Start: now.AddDate(0, 0, -6), End: now})
					}
					invalid.Set(false)
					customMode.Set(true)
				}).Children(func() {
					ui.Text(locales.More()).Style(s.FontSize(12), s.NoWrap(true), s.Grow(1))
					ui.Icon(icoChevronRight).Style(stChevron, s.TextColor(colSubtle))
				})
			})
		})
	}, ui.Placement{Side: ui.SideBottom, Align: s.End, Offset: 6})
}
