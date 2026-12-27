package ui

import (
	"cmp"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"shihen/internal/domain"
	"shihen/internal/locales"
	"shihen/internal/remote"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/chart"
)

type deviceSeries struct {
	id, name string
	color    s.Color
	points   []domain.SystemPoint
}

func comparisonValue(p *domain.SystemPoint, kind domain.ResourceMask) *float64 {
	switch kind {
	case domain.CPU:
		return p.CPUPct
	case domain.GPU:
		return p.GPUPct
	case domain.Memory:
		return ptMemPct(p)
	case domain.Disk:
		if p.ReadBPS != nil && p.WriteBPS != nil {
			return new(*p.ReadBPS + *p.WriteBPS)
		}
	case domain.Network:
		if p.RxBPS != nil && p.TxBPS != nil {
			return new(*p.RxBPS + *p.TxBPS)
		}
	}
	return nil
}

type devicePlot struct {
	lines      []deviceSeries
	kind       domain.ResourceMask
	start, end int64
	ceiling    float64
}

func comparisonPlot(v *remote.View, rows []remote.Device, kind domain.ResourceMask, now int64) *devicePlot {
	plot := &devicePlot{kind: kind, start: now - 10000, end: now}
	for i, d := range rows {
		r := deviceRow(v, d.ID)
		if len(r.Recent) == 0 {
			continue
		}
		plot.lines = append(plot.lines, deviceSeries{d.ID, deviceName(r), deviceColor(i), r.Recent})
		// Don't let older local samples compress a newly connected remote
		// device's entire trace against the right edge.
		if d.ID != remote.LocalID {
			plot.start = min(plot.start, r.Recent[0].AtMS)
		}
	}
	plot.start = max(plot.start, now-domain.RecentSpan.Milliseconds())
	for _, line := range plot.lines {
		for j := range line.points {
			p := &line.points[j]
			if p.AtMS < plot.start {
				continue
			}
			if value := comparisonValue(p, kind); value != nil {
				plot.ceiling = max(plot.ceiling, *value)
			}
		}
	}
	if kind == domain.Disk || kind == domain.Network {
		plot.ceiling = max(1, plot.ceiling*1.1)
	} else {
		plot.ceiling = min(100, max(10, 10*math.Ceil(plot.ceiling/10)))
	}
	return plot
}

func (plot *devicePlot) format(v float64) string {
	if plot.kind == domain.Disk || plot.kind == domain.Network {
		return fmtRateBPS(&v)
	}
	return percentTrend(v)
}

func (plot *devicePlot) at(x float32) int64 {
	return plot.start + int64(float64(x)*float64(plot.end-plot.start))
}

func (line deviceSeries) valueAt(at int64, kind domain.ResourceMask) *float64 {
	i, _ := slices.BinarySearchFunc(line.points, at, func(p domain.SystemPoint, ms int64) int { return cmp.Compare(p.AtMS, ms) })
	if i > 0 && (i == len(line.points) || at-line.points[i-1].AtMS <= line.points[i].AtMS-at) {
		i--
	}
	if i == len(line.points) {
		return nil
	}
	p := &line.points[i]
	if max(p.AtMS-at, at-p.AtMS) > p.Refresh.Duration().Milliseconds() {
		return nil
	}
	return comparisonValue(p, kind)
}

func (plot *devicePlot) tooltip(x float32) string {
	if x < 0 {
		// The native tooltip must have a label on pointer entry, before
		// the first move supplies the actual position.
		return locales.DeviceCompareTitle()
	}
	at := plot.at(x)
	type reading struct {
		name  string
		value float64
	}
	values := make([]reading, 0, len(plot.lines))
	for _, line := range plot.lines {
		value := -1.0
		if p := line.valueAt(at, plot.kind); p != nil {
			value = *p
		}
		values = append(values, reading{line.name, value})
	}
	const limit = 10
	if len(values) > limit {
		slices.SortStableFunc(values, func(a, b reading) int { return cmp.Compare(b.value, a.value) })
	}
	parts := []string{time.UnixMilli(at).Format("15:04:05")}
	for _, v := range values[:min(limit, len(values))] {
		text := "—"
		if v.value >= 0 {
			text = plot.format(v.value)
		}
		parts = append(parts, shortDeviceName(v.name, 22)+"  "+text)
	}
	if len(values) > limit {
		parts = append(parts, "+"+strconv.Itoa(len(values)-limit))
	}
	return strings.Join(parts, "\n")
}

func (plot *devicePlot) draw(p *ui.Painter, r ui.Rect, focus string, cursor float32) {
	r.Y += 4
	r.H -= 8
	for i := range 5 {
		y := chart.Y(r, float32(i)/4)
		p.Line(r.X, y, r.X+r.W, y, 1, colTrack)
	}
	if cursor >= 0 {
		x := chart.X(r, cursor)
		p.Line(x, r.Y, x, r.Y+r.H, 1, colMuted.Alpha(.5))
	}
	for _, line := range plot.lines {
		color := line.color
		thickness := float32(1.8)
		if focus != "" && focus != remote.TotalID {
			if focus == line.id {
				thickness = 2.6
			} else {
				color = color.Alpha(.22)
			}
		}
		path := new(ui.Path).Cap(ui.RoundCap)
		var last int64
		for i := range line.points {
			pt := &line.points[i]
			value := comparisonValue(pt, plot.kind)
			if value == nil || pt.AtMS < plot.start {
				last = 0
				continue
			}
			x := chart.X(r, float32(pt.AtMS-plot.start)/float32(plot.end-plot.start))
			y := chart.Y(r, float32(*value/plot.ceiling))
			if last == 0 || pt.AtMS-last > pt.Refresh.MaxGap().Milliseconds() {
				path.MoveTo(x, y)
			} else {
				path.LineTo(x, y)
			}
			last = pt.AtMS
			if i == len(line.points)-1 {
				p.Fill(ui.Rect{X: x - 3, Y: y - 3, W: 6, H: 6}, color, 3)
			}
		}
		p.StrokePath(path, thickness, color)
	}
}

func deviceComparison(st *appState, rows []remote.Device, visibleRows func() int, metric *ui.Signal[domain.ResourceMask], hover *ui.Signal[string]) {
	size := ui.Current().Size()
	width := settingsWidth(st)
	cursor := ui.NewSignal(float32(-1))
	data := ui.NewMemo(func() *devicePlot {
		return comparisonPlot(st.devices.Get(), rows, metric.Get(), time.Now().UnixMilli())
	})
	st.section().Style(s.Width(s.Fill), s.Gap(12)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(12), s.Wrap(true)).Children(func() {
			ui.Text(locales.DeviceCompareTitle()).Style(stSecTitle)
			pageTabs(metric, deviceMetrics()...)
			ui.Spacer()
			ui.Show(func() bool { return width() > 700 }, func() {
				ui.Text(locales.LiveWindow()).Style(stSubtle)
			})
		})
		height := s.Dynamic(func() s.Attr {
			reserved := float32(290 + (min(len(rows), visibleRows())+1)*st.deviceRowStep(width()))
			if width() < 780 {
				reserved -= 48
			}
			return s.Height(min(368, max(112, size.Get().Height-reserved)))
		})
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Stretch), s.Gap(10), height).Children(func() {
			ui.Column().Style(s.Justify(s.SpaceBetween), s.Align(s.End), s.MinWidth(38)).Children(func() {
				for _, fraction := range []float64{1, .5, 0} {
					ui.Text(func() string {
						p := data.Get()
						if fraction == 0 {
							return "0"
						}
						v := p.ceiling * fraction
						if p.kind == domain.Network || p.kind == domain.Disk {
							return fmtRateBPS(&v)
						}
						return fmtShortPct(&v)
					}).Style(stSubtle, s.NoWrap(true))
				}
			})
			area := ui.Box().Style(s.Grow(1), s.MinWidth(0), s.Height(s.Fill)).Label(locales.DeviceCompareTitle()).Draw(func(p *ui.Painter, r ui.Rect) {
				data.Peek().draw(p, r, hover.Peek(), cursor.Peek())
			})
			area.OnPointerMove(func(x, y float32) { cursor.Set(max(0, min(1, x/max(1, area.Bounds().W)))) }).OnHover(func(in bool) {
				if !in {
					cursor.Set(-1)
				}
			}).
				TooltipFollowsPointer().Tooltip(func() string { return data.Get().tooltip(cursor.Get()) })
			ui.Effect(func() { data.Get(); hover.Get(); cursor.Get(); area.Repaint() })
		})
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween), s.Padding(0, 0, 0, 28)).Children(func() {
			for i := range 5 {
				ui.Show(func() bool { return i%2 == 0 || width() > 600 }, func() {
					ui.Text(func() string { return time.UnixMilli(data.Get().at(float32(i) / 4)).Format("15:04:05") }).Style(stSubtle)
				})
			}
		})
	})
}
