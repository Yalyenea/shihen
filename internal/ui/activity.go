package ui

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"shihen/internal/domain"
	"shihen/internal/locales"

	"github.com/egoist/mygo/i18n"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type activityScale struct {
	days       []domain.ActivityDay
	metric     domain.ResourceMask
	total      int64
	count      int
	thresholds [3]int64
}

func activityValue(d domain.ActivityDay, m domain.ResourceMask) int64 {
	switch m {
	case domain.ActivityMonitor:
		return d.ActiveMS
	case domain.KeyboardMonitor:
		return d.Keystrokes
	default:
		return d.AITokens
	}
}

func activityNumber(v int64, m domain.ResourceMask) string {
	if m == domain.ActivityMonitor {
		return fmtDurationMS(v)
	}
	return fmtCount(v)
}

func activityStats(days []domain.ActivityDay, metric domain.ResourceMask) *activityScale {
	a := &activityScale{days: days, metric: metric}
	var values []int64
	for i, d := range days {
		v := activityValue(d, metric)
		a.total += v
		if v > 0 {
			a.count++
			if i < len(days)-1 {
				values = append(values, v)
			}
		}
	}
	slices.Sort(values)
	if n := len(values); n > 0 {
		for i := range a.thresholds {
			a.thresholds[i] = values[((i+1)*n-1)/4]
		}
	}
	return a
}

func (a *activityScale) level(v int64) int {
	if v <= 0 {
		return 0
	}
	if a.thresholds[0] == 0 {
		return 1
	}
	i, _ := slices.BinarySearch(a.thresholds[:], v)
	return i + 1
}

func activityColor(i int) s.Color {
	if i == 0 {
		return colTrack
	}
	return colTeal.Alpha([5]float32{0, .24, .46, .70, .95}[i])
}

const heatLeft, heatTop, heatGap = float32(30), float32(19), float32(3)
const heatMaxPitch = 17

type heatLayout struct {
	columns, first, offset, n int
	pitch                     float32
}

func layoutHeat(width float32, days []domain.ActivityDay, week time.Weekday, back int) heatLayout {
	if len(days) == 0 {
		return heatLayout{}
	}
	offset := (int(time.UnixMilli(days[0].StartMS).Weekday()) - int(week) + 7) % 7
	weeks := (offset + len(days) + 6) / 7
	space := width - heatLeft
	cols := max(1, min(weeks, int(space/13)))
	return heatLayout{cols, max(0, weeks-cols-back), offset, len(days), min(heatMaxPitch, max(1, space/float32(cols)))}
}

func (g heatLayout) index(col, row int) int { return (col+g.first)*7 + row - g.offset }

func (g heatLayout) hit(x, y float32) int {
	x -= heatLeft
	y -= heatTop
	if x < 0 || y < 0 || g.pitch <= heatGap {
		return -1
	}
	c, r := int(x/g.pitch), int(y/g.pitch)
	if c >= g.columns || r >= 7 || x-float32(c)*g.pitch >= g.pitch-heatGap || y-float32(r)*g.pitch >= g.pitch-heatGap {
		return -1
	}
	i := g.index(c, r)
	if i < 0 || i >= g.n {
		return -1
	}
	return i
}

func (st *appState) chooseActivityDay(d domain.ActivityDay, today bool) {
	if today || isCustomBoundsPeek(st, d) {
		st.selectPreset(domain.Today)
	} else {
		st.selectCustom(d.StartMS, d.EndMS)
	}
}

func isCustomBoundsPeek(st *appState, d domain.ActivityDay) bool {
	return st.selectedRange.Peek() == domain.Custom && st.customFromMS.Peek() == d.StartMS && st.customToMS.Peek() == d.EndMS
}

func activityHeatmap(st *appState, off domain.ResourceMask) {
	metrics := []choice[domain.ResourceMask]{{domain.ActivityMonitor, locales.Active()}, {domain.KeyboardMonitor, locales.ActivityKeys()}, {domain.AIMonitor, locales.ActivityTokens()}}
	metrics = slices.DeleteFunc(metrics, func(m choice[domain.ResourceMask]) bool { return off&m.value != 0 })
	if len(metrics) == 0 {
		return
	}
	metric := ui.NewMemo(func() domain.ResourceMask {
		if m := st.activityMetric.Get(); m&off == 0 {
			return m
		}
		return metrics[0].value
	})
	days := st.activityDays
	data := ui.NewMemo(func() *activityScale { return activityStats(days.Get(), metric.Get()) })
	ui.Show(func() bool { return len(days.Get()) > 0 }, func() {
		st.section().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Wrap(true), s.Gap(6)).Children(func() {
				ui.Text(locales.ActivityYear()).Style(stSecTitle)
				ui.Spacer()
				if len(metrics) > 1 {
					for _, m := range metrics {
						ui.Text(m.label).Style(stRangeTab, s.Padding(4, 8), s.When(func() bool { return metric.Get() == m.value }, stRangeTabActive)).Label(locales.ActivityMetric(m.label)).OnClick(func() { st.activityMetric.Set(m.value) })
					}
				} else {
					ui.Text(metrics[0].label).Style(stMuted)
				}
			})
			activityCanvas(st, data, metrics)
		})
	})
}

func activityCanvas(st *appState, data *ui.Memo[*activityScale], metrics []choice[domain.ResourceMask]) {
	ctx := ui.Current()
	locale := ctx.Locale()
	region := ctx.Region()
	months := i18n.Months(locale, i18n.Abbreviated, true)
	weekdays := i18n.Weekdays(locale, i18n.Short, true)
	hover, back := ui.NewSignal(-1), ui.NewSignal(0)
	// The rolling 365 days always span 53 week columns.
	chartWidth := s.Of(s.Width(s.Fill), s.MaxWidth(heatLeft+53*heatMaxPitch), s.AlignSelf(s.Center))
	area := ui.Box().Style(chartWidth).Label(locales.ActivityGrid()).Focusable()
	size := area.Size()
	layout := ui.NewMemo(func() heatLayout {
		return layoutHeat(size.Get().Width, data.Get().days, region.Get().FirstWeekday, back.Get())
	})
	area.Style(s.Dynamic(func() s.Attr { return s.Height(heatTop + 7*layout.Get().pitch) }))
	selected := ui.NewMemo(func() domain.Window {
		_ = data.Get()
		return domain.ResolveWindow(time.Now(), st.selectedRange.Get(), st.customFromMS.Get(), st.customToMS.Get())
	})
	tip := func() string {
		i, days := hover.Get(), data.Get().days
		if i < 0 || i >= len(days) {
			return ""
		}
		d := days[i]
		t := time.UnixMilli(d.StartMS)
		parts := []string{t.Format(time.DateOnly) + " " + weekdays[t.Weekday()]}
		for _, m := range metrics {
			value := locales.NoObservation()
			if d.Observed&m.value != 0 {
				value = activityNumber(activityValue(d, m.value), m.value)
			}
			parts = append(parts, m.label+" "+value)
		}
		return strings.Join(parts, " · ")
	}
	choose := func(i int) {
		days := data.Peek().days
		if i >= 0 && i < len(days) {
			st.chooseActivityDay(days[i], i == len(days)-1)
		}
	}
	pressed := -1
	area.Tooltip(tip).TooltipFollowsPointer().OnPointerMove(func(x, y float32) { hover.Set(layout.Peek().hit(x, y)) }).OnHover(func(in bool) {
		if !in {
			hover.Set(-1)
		}
	}).OnPointer(func(e ui.PointerEvent) {
		if e.Button != 0 {
			return
		}
		i := layout.Peek().hit(e.X, e.Y)
		switch e.Kind {
		case ui.PointerPress:
			pressed = i
			hover.Set(i)
		case ui.PointerMove:
			if i != pressed {
				pressed = -1
			}
		case ui.PointerCancel:
			pressed = -1
		case ui.PointerRelease:
			if i == pressed {
				choose(i)
			}
			pressed = -1
		}
	}).OnFocus(func(in bool) {
		if !in {
			hover.Set(-1)
		}
	}).OnKey(func(k ui.KeyEvent) bool {
		if k.Mods != 0 {
			return false
		}
		g := layout.Peek()
		i := hover.Peek()
		if i < 0 {
			i = min(g.n-1, g.index(g.columns-1, 6))
		}
		switch k.Key {
		case ui.KeyLeft:
			i -= 7
		case ui.KeyRight:
			i += 7
		case ui.KeyUp:
			i--
		case ui.KeyDown:
			i++
		case ui.KeyEnter, ui.KeySpace:
			choose(i)
			return true
		default:
			return false
		}
		i = max(0, min(i, g.n-1))
		col := (i + g.offset) / 7
		first := min(max(g.first, col-g.columns+1), col)
		back.Set(max(0, (g.n+g.offset+6)/7-g.columns-first))
		hover.Set(i)
		return true
	})
	area.Draw(func(p *ui.Painter, r ui.Rect) {
		a, g := data.Peek(), layout.Peek()
		if g.pitch <= heatGap {
			return
		}
		w := selected.Peek()
		week := int(region.Peek().FirstWeekday)
		text := func(label string, x, y float32) {
			l := p.ShapeText(label, s.Of(s.FontSize(10), s.NoWrap(true)), 60)
			p.Text(l, r.X+x, r.Y+y, p.Theme().Resolve(colMuted))
		}
		for row := range 7 {
			day := (week + row) % 7
			if day == 1 || day == 3 || day == 5 {
				text(weekdays[day], 0, heatTop+float32(row)*g.pitch+(g.pitch-15)/2)
			}
		}
		lastLabel := float32(-100)
		for col := range g.columns {
			x := heatLeft + float32(col)*g.pitch
			for row := range 7 {
				i := g.index(col, row)
				if i < 0 || i >= len(a.days) {
					continue
				}
				d := a.days[i]
				t := time.UnixMilli(d.StartMS)
				if (t.Day() == 1 || i == max(0, g.index(0, 0)) && t.Day() <= 14) && x-lastLabel >= 36 && x+27 <= r.W {
					text(months[t.Month()-1], x, 0)
					lastLabel = x
				}
				side := g.pitch - heatGap
				box := ui.Rect{X: r.X + x, Y: r.Y + heatTop + float32(row)*g.pitch, W: side, H: side}
				level := a.level(activityValue(d, a.metric))
				if i == hover.Peek() || d.StartMS <= w.FromMS && w.FromMS < d.EndMS || d.StartMS < w.ToMS && w.ToMS <= d.EndMS {
					edge := colAccent
					if i == hover.Peek() {
						edge = colInk
					}
					p.Fill(ui.Rect{X: box.X - 1, Y: box.Y - 1, W: side + 2, H: side + 2}, p.Theme().Resolve(edge), 3)
					p.Fill(box, p.Theme().Resolve(colCanvas), 2)
				}
				p.Fill(box, p.Theme().Resolve(activityColor(level)), 2)
			}
		}
	})
	ui.Effect(func() {
		data.Get()
		layout.Get()
		hover.Get()
		selected.Get()
		region.Get()
		area.Repaint()
	})
	ui.Row().Style(chartWidth, s.Wrap(true), s.Align(s.Center), s.Gap(5)).Children(func() {
		ui.Text(func() string {
			a := data.Get()
			return fmt.Sprintf(locales.ActivitySummary(), activityNumber(a.total, a.metric), a.count)
		}).Style(stMuted)
		ui.Spacer()
		ui.Show(func() bool { g := layout.Get(); return g.columns < (g.offset+g.n+6)/7 }, func() {
			shift := func(dir int) {
				g := layout.Peek()
				limit := (g.offset+g.n+6)/7 - g.columns
				back.Set(max(0, min(limit, limit-g.first+dir*max(1, g.columns-1))))
				hover.Set(-1)
			}
			ui.Box().Label(locales.OlderWeeks()).Style(stIconBtn, s.Width(24), s.Height(24)).OnClick(func() { shift(1) }).Children(func() {
				ui.Icon(icoChevronLeft).Style(stChevron)
			})
			ui.Text(func() string {
				g := layout.Get()
				days := data.Get().days
				if len(days) == 0 {
					return ""
				}
				date := func(i int) string { return time.UnixMilli(days[max(0, min(len(days)-1, i))].StartMS).Format("01/02") }
				return date(g.index(0, 0)) + " – " + date(g.index(g.columns-1, 6))
			}).Style(stSubtle)
			ui.Box().Label(locales.NewerWeeks()).Style(stIconBtn, s.Width(24), s.Height(24)).OnClick(func() { shift(-1) }).Children(func() {
				ui.Icon(icoChevronRight).Style(stChevron)
			})
		})
		ui.Text(locales.Low()).Style(stSubtle)
		for i := range 5 {
			ui.Box().Style(s.Width(10), s.Height(10), s.Radius(2), s.Background(activityColor(i))).Tooltip(func() string {
				a := data.Get()
				if i == 0 {
					return "0"
				}
				if a.thresholds[0] == 0 {
					return "> 0"
				}
				if i == 1 {
					return "≤ " + activityNumber(a.thresholds[0], a.metric)
				}
				return "> " + activityNumber(a.thresholds[i-2], a.metric)
			})
		}
		ui.Text(locales.High()).Style(stSubtle)
	})
}
