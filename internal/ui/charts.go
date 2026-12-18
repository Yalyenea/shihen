package ui

import (
	"fmt"
	"math"
	"time"

	"shihen/internal/domain"
	"shihen/internal/locales"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/chart"
)

// slimBar renders a restrained 3.5px horizontal proportion bar (pct in 0..100).
func slimBar(pct float64, fillColor s.Color, height float32) {
	clamped := math.Max(0, math.Min(100, pct))
	ui.Box().Style(
		s.Width(s.Fill),
		s.Height(height),
		s.Radius(height/2),
		s.Background(colTrack),
		s.Overflow(s.Clip),
	).Children(func() {
		if clamped > 0 {
			ui.Box().Style(
				s.Width(s.Percent(float32(clamped))),
				s.Height(s.Fill),
				s.Radius(height/2),
				s.Background(fillColor),
			)
		}
	})
}

// sparklineSeries draws a pure floating GPU curve directly embedded on the canvas (zero lines or borders).
func sparklineSeries(
	snap *ui.Signal[*domain.Snapshot],
	label string,
	height float32,
	fixedMax float64,
	color s.Color,
	extract func(domain.SystemPoint) (float64, bool),
) {
	var area ui.Element
	area = ui.Box().Label(label).Style(
		s.Width(s.Fill),
		s.Height(height),
	).Draw(func(p *ui.Painter, r ui.Rect) {
		cur := snap.Peek()
		if cur == nil || len(cur.Recent) == 0 {
			return
		}
		pts := cur.Recent
		n := len(pts)

		vals := make([]float64, n)
		maxV := fixedMax
		valid := 0
		for i, pt := range pts {
			if v, ok := extract(pt); ok && !math.IsNaN(v) && !math.IsInf(v, 0) {
				vals[i] = v
				valid++
				if fixedMax <= 0 && v > maxV {
					maxV = v
				}
			} else {
				vals[i] = math.NaN()
			}
		}
		if valid == 0 {
			return
		}
		if maxV <= 0 {
			maxV = 1
		}
		if fixedMax <= 0 {
			maxV *= 1.15
		}

		plotRect := ui.Rect{X: r.X, Y: r.Y + 2, W: max(r.W, 1), H: max(r.H-4, 1)}
		yScale := chart.NewLinear(0, maxV)
		yScale.Clamp = true
		xs := make([]float32, n)
		ys := make([]float32, n)
		for i := range n {
			if n == 1 {
				xs[i] = 1
			} else {
				xs[i] = float32(i) / float32(n-1)
			}
			if math.IsNaN(vals[i]) {
				ys[i] = float32(math.NaN())
			} else {
				ys[i] = yScale.At(vals[i])
			}
		}

		resolved := p.Theme().Resolve(color)
		p.FillPath(chart.Area(plotRect, xs, nil, ys, chart.CurveMonotone), resolved.Alpha(0.11))
		p.StrokePath(chart.Line(plotRect, xs, ys, chart.CurveMonotone), 1.6, resolved)
	})

	ui.Effect(func() {
		snap.Get()
		area.Repaint()
	})
}

// dualSparkline draws two overlaid floating live curves directly on the canvas (zero baseline).
func dualSparkline(
	snap *ui.Signal[*domain.Snapshot],
	label string,
	height float32,
	c1, c2 s.Color,
	ext1, ext2 func(domain.SystemPoint) (float64, bool),
) {
	var area ui.Element
	area = ui.Box().Label(label).Style(
		s.Width(s.Fill),
		s.Height(height),
	).Draw(func(p *ui.Painter, r ui.Rect) {
		cur := snap.Peek()
		if cur == nil || len(cur.Recent) == 0 {
			return
		}
		pts := cur.Recent
		n := len(pts)

		v1 := make([]float64, n)
		v2 := make([]float64, n)
		maxV := 0.0
		valid := 0
		for i, pt := range pts {
			if v, ok := ext1(pt); ok && !math.IsNaN(v) && !math.IsInf(v, 0) {
				v1[i] = v
				valid++
				if v > maxV {
					maxV = v
				}
			} else {
				v1[i] = math.NaN()
			}
			if v, ok := ext2(pt); ok && !math.IsNaN(v) && !math.IsInf(v, 0) {
				v2[i] = v
				valid++
				if v > maxV {
					maxV = v
				}
			} else {
				v2[i] = math.NaN()
			}
		}
		if valid == 0 {
			return
		}
		if maxV <= 0 {
			maxV = 1
		}
		maxV *= 1.15

		plotRect := ui.Rect{X: r.X, Y: r.Y + 2, W: max(r.W, 1), H: max(r.H-4, 1)}
		yScale := chart.NewLinear(0, maxV)
		yScale.Clamp = true
		xs := make([]float32, n)
		y1 := make([]float32, n)
		y2 := make([]float32, n)
		for i := range n {
			if n == 1 {
				xs[i] = 1
			} else {
				xs[i] = float32(i) / float32(n-1)
			}
			if math.IsNaN(v1[i]) {
				y1[i] = float32(math.NaN())
			} else {
				y1[i] = yScale.At(v1[i])
			}
			if math.IsNaN(v2[i]) {
				y2[i] = float32(math.NaN())
			} else {
				y2[i] = yScale.At(v2[i])
			}
		}

		rc1 := p.Theme().Resolve(c1)
		rc2 := p.Theme().Resolve(c2)
		p.FillPath(chart.Area(plotRect, xs, nil, y1, chart.CurveMonotone), rc1.Alpha(0.1))
		p.StrokePath(chart.Line(plotRect, xs, y1, chart.CurveMonotone), 1.5, rc1)
		p.StrokePath(chart.Line(plotRect, xs, y2, chart.CurveMonotone), 1.5, rc2)
	})

	ui.Effect(func() {
		snap.Get()
		area.Repaint()
	})
}

type barDatum struct {
	Label   string
	Value   float64
	HasData bool
	Tip     string
}

// bucketBarChart draws floating soft-rounded bars directly on the canvas with zero axis lines.
func bucketBarChart(label string, height float32, bars []barDatum, fillColor s.Color) {
	if len(bars) == 0 {
		ui.Box().Style(
			s.Width(s.Fill),
			s.Height(height),
			s.Align(s.Center),
			s.Justify(s.Center),
		).Children(func() {
			ui.Text(locales.NoRangeData()).Style(stSubtle)
		})
		return
	}

	labels := make([]string, len(bars))
	maxV := 0.0
	for i, b := range bars {
		labels[i] = b.Label
		if b.HasData && b.Value > maxV {
			maxV = b.Value
		}
	}
	if maxV <= 0 {
		maxV = 1
	}

	x := chart.NewBand(labels...).Padding(0.34, 0.04)
	y := chart.NewLinear(0, maxV).Nice(3)

	allTicks := x.Ticks()
	step := max(len(allTicks)/5, 1)
	var bottomTicks []chart.Tick
	for i, tk := range allTicks {
		if i == 0 || i == len(allTicks)-1 || i%step == 0 {
			bottomTicks = append(bottomTicks, tk)
		}
	}

	tickLabel := func(side chart.Side, tick chart.Tick) {
		ui.Text(tick.Label).Style(s.NoWrap(true), s.FontSize(10), s.TextColor(colSubtle))
	}

	chart.Plot(chart.Axes{Bottom: bottomTicks, Label: tickLabel, Gap: 5}, func(area ui.Element) {
		for i, b := range bars {
			if !b.HasData {
				continue
			}
			v := b.Value
			if v == 0 {
				chart.Rect(x.Band(i), chart.Span{Lo: 0, Hi: 0.04}).
					Style(s.Radius(2), s.Background(colBarIdle)).
					Tooltip(b.Tip)
				continue
			}
			chart.Rect(x.Band(i), y.Span(0, v)).
				Style(s.Radius(3.5), s.Background(fillColor)).
				Tooltip(b.Tip)
		}
	}).Label(label).Style(s.Width(s.Fill), s.Height(height))
}

func formatAxisHour(startMS int64, multiDay bool) string {
	t := time.UnixMilli(startMS).Local()
	if multiDay {
		return t.Format("01/02")
	}
	return fmt.Sprintf("%02d", t.Hour())
}
