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

func drawProgressRing(p *ui.Painter, r ui.Rect, pct float64, stroke float32, color s.Color) {
	x, y := r.X+r.W/2, r.Y+r.H/2
	path := new(ui.Path).Circle(x, y, (min(r.W, r.H)-stroke)/2-0.5)
	p.StrokePath(path, stroke, colTrack)
	if pct > 0 {
		p.Transform(ui.Rotation(-90).Around(x, y), func() {
			p.StrokePath(path.Cap(ui.RoundCap).Trim(0, float32(min(pct, 100)/100)), stroke, color)
		})
	}
}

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

type liveSeries struct {
	color s.Color
	value func(*domain.SystemPoint) *float64
}

var (
	cpuUsage  = liveSeries{colAccent, ptCPU}
	gpuUsage  = liveSeries{colTeal, ptGPU}
	ramUsage  = liveSeries{colCyan, ptMemPct}
	cpuSystem = liveSeries{colRose, func(p *domain.SystemPoint) *float64 { return p.CPUSysPct }}
	diskRead  = liveSeries{colAccent, func(p *domain.SystemPoint) *float64 { return p.ReadBPS }}
	diskWrite = liveSeries{colRose, func(p *domain.SystemPoint) *float64 { return p.WriteBPS }}
	netDown   = liveSeries{colCyan, func(p *domain.SystemPoint) *float64 { return p.RxBPS }}
	netUp     = liveSeries{colAmber, func(p *domain.SystemPoint) *float64 { return p.TxBPS }}
)

type livePlot struct {
	read     func(*domain.Snapshot) []domain.SystemPoint
	height   s.Attr
	fixedMax float64
	grid     bool
}

func (plot livePlot) draw(snap *ui.Signal[*domain.Snapshot], label string, series ...liveSeries) {
	area := ui.Box().Label(label).Style(s.Width(s.Fill), plot.height).Draw(func(p *ui.Painter, r ui.Rect) {
		r.Y += 2
		r.H = max(1, r.H-4)
		if plot.grid {
			grid := p.Theme().Resolve(colInk).Alpha(.065)
			for i := 1; i <= 4; i++ {
				y := r.Y + r.H*float32(i)/4
				p.Line(r.X, y, r.X+r.W, y, 1, grid)
			}
		}
		cur := snap.Peek()
		if cur == nil {
			return
		}
		pts := cur.Recent
		if plot.read != nil {
			pts = plot.read(cur)
		}
		if len(pts) == 0 {
			return
		}
		ceiling := plot.fixedMax
		if ceiling <= 0 {
			for _, line := range series {
				for i := range pts {
					if v := line.value(&pts[i]); v != nil && *v > ceiling && !math.IsInf(*v, 0) {
						ceiling = *v
					}
				}
			}
			ceiling = max(1, ceiling*1.15)
		}
		scale := chart.NewLinear(0, ceiling)
		scale.Clamp = true
		xs := make([]float32, 0, len(pts))
		ys := make([]float32, 0, len(pts))
		gap := float32(math.NaN())
		for j, line := range series {
			xs, ys = xs[:0], ys[:0]
			for i := range pts {
				pt := &pts[i]
				x := float32(1)
				if plot.grid {
					// Use wall time so different resources stay aligned through
					// a short gap in sampling or after resuming from sleep.
					x = 1 - float32(cur.AsOfMS-pt.AtMS)/float32(domain.RecentSpan.Milliseconds())
					if i > 0 && pt.AtMS-pts[i-1].AtMS > pt.Refresh.MaxGap().Milliseconds() {
						xs, ys = append(xs, gap), append(ys, gap)
					}
				} else if len(pts) > 1 {
					x = float32(i) / float32(len(pts)-1)
				}
				y := gap
				if v := line.value(pt); v != nil && !math.IsNaN(*v) && !math.IsInf(*v, 0) {
					y = scale.At(*v)
				}
				xs, ys = append(xs, min(1, max(0, x))), append(ys, y)
			}
			color := p.Theme().Resolve(line.color)
			if j == 0 {
				fill := chart.Area(r, xs, nil, ys, chart.CurveMonotone)
				if plot.grid {
					p.FillPathGradient(fill, ui.LinearGradient{From: color.Alpha(.22), To: color.Alpha(.015), Angle: 180})
				} else {
					p.FillPath(fill, color.Alpha(.11))
				}
			}
			p.StrokePath(chart.Line(r, xs, ys, chart.CurveMonotone), 1.6, color)
			if i := len(xs) - 1; plot.grid && !math.IsNaN(float64(ys[i])) {
				p.Fill(ui.Rect{X: chart.X(r, xs[i]) - 2.5, Y: chart.Y(r, ys[i]) - 2.5, W: 5, H: 5}, color, 2.5)
			}
		}
	})
	ui.Effect(func() { snap.Get(); area.Repaint() })
}

type barDatum struct {
	Break   bool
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
	minV, maxV := 0.0, 0.0
	for i, b := range bars {
		labels[i] = b.Label
		if b.HasData {
			minV, maxV = min(minV, b.Value), max(maxV, b.Value)
		}
	}
	if minV == maxV {
		maxV = 1
	}

	x := chart.NewBand(labels...).Padding(0.34, 0.04)
	y := chart.NewLinear(minV, maxV).Nice(3)
	zero := min(max(y.At(0)-.02, 0), .96)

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
				chart.Rect(x.Band(i), chart.Span{Lo: zero, Hi: zero + .04}).
					Style(s.Radius(2), s.Background(colBarIdle)).
					Tooltip(b.Tip)
				continue
			}
			color := fillColor
			if v < 0 {
				color = colAmber
			}
			chart.Rect(x.Band(i), y.Span(min(0, v), max(0, v))).
				Style(s.Radius(3.5), s.Background(color)).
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
