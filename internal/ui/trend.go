package ui

import (
	"fmt"
	"math"
	"strings"
	"time"

	"shihen/internal/domain"
	"shihen/internal/locales"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/chart"
)

type trendLine struct {
	name   string
	color  s.Color
	points []barDatum
	curve  bool
}

// Each point represents one complete display bucket. Missing observations leave
// a gap instead of connecting distant readings or drawing a fictitious zero.
func trendChart(label string, slots []domain.Bucket, lines []trendLine, ceiling float64, format func(float64) string) {
	if len(slots) == 0 || len(lines) == 0 {
		return
	}
	var peak float64
	for _, line := range lines {
		for _, v := range line.points {
			if v.HasData {
				peak = max(peak, v.Value)
			}
		}
	}
	if ceiling <= 0 {
		ceiling = max(1, peak)
	}
	n := len(slots)
	labelAt := func(i int) string {
		t := time.UnixMilli(slots[i].StartMS)
		if slots[n-1].EndMS-slots[0].StartMS > 36*3600000 {
			return t.Format("01/02")
		}
		return t.Format("15:04")
	}
	hover := ui.NewSignal(-1)
	ui.Column().Style(s.Width(s.Fill), s.Gap(7)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Gap(12)).Children(func() {
			for _, line := range lines {
				legendItem(line.name, "", line.color)
			}
			ui.Spacer()
			ui.Text(format(ceiling)).Style(stSubtle)
		})
		var indices []int
		if lines[0].curve && slots[n-1].EndMS-slots[0].StartMS > 36*3600000 {
			// Anchor dates at midnight even when each day has many readings.
			for i := range slots {
				if i == 0 || time.UnixMilli(slots[i].StartMS).YearDay() != time.UnixMilli(slots[i-1].StartMS).YearDay() {
					indices = append(indices, i)
				}
			}
		}
		count := n
		if len(indices) > 0 {
			count = len(indices)
		}
		var ticks []chart.Tick
		for j := range min(count, 5) {
			i := j * (count - 1) / max(1, min(count, 5)-1)
			if len(indices) > 0 {
				i = indices[i]
			}
			at := float32(i) / float32(max(1, n-1))
			if n == 1 {
				at = .5
			}
			ticks = append(ticks, chart.Tick{At: at, Label: labelAt(i)})
		}
		chart.Plot(chart.Axes{Bottom: ticks, Gap: 6, Label: func(_ chart.Side, t chart.Tick) {
			ui.Text(t.Label).Style(stSubtle, s.NoWrap(true))
		}}, func(area ui.Element) {
			area.Draw(func(p *ui.Painter, r ui.Rect) {
				r.Y += 4
				r.H -= 8
				x := func(i int) float32 {
					if n == 1 {
						return r.X + r.W/2
					}
					return r.X + r.W*float32(i)/float32(n-1)
				}
				for j := range 5 {
					y := r.Y + r.H*float32(j)/4
					p.Line(r.X, y, r.X+r.W, y, 1, colTrack)
				}
				sel := hover.Peek()
				if sel >= 0 && sel < n {
					p.Line(x(sel), r.Y, x(sel), r.Y+r.H, 1, colSubtle)
				}
				for _, line := range lines {
					path := new(ui.Path).Cap(ui.RoundCap)
					previous := -1
					var prevX, prevY float32
					var bridges ui.Path
					if line.curve {
						bridges.Dash(0, 3, 3)
					}
					for i, v := range line.points {
						if !v.HasData {
							continue
						}
						connected := previous >= 0 && previous == i-1
						px, py := x(i), r.Y+r.H*(1-float32(min(1, max(0, v.Value/ceiling))))
						switch {
						case line.curve && previous >= 0:
							// Keep interpolated values between samples. A reset jumps
							// to the new level, while a dotted span marks missing data.
							switch {
							case v.Break:
								bridges.MoveTo(prevX, prevY).LineTo(px, prevY).LineTo(px, py)
								path.MoveTo(px, py)
							case !connected:
								bridges.MoveTo(prevX, prevY).LineTo(px, py)
								path.MoveTo(px, py)
							default:
								dx := (px - prevX) / 3
								scale := -r.H / float32(ceiling) / 3
								path.CubeTo(prevX+dx, prevY+scale*trendSlope(line.points, i-1), px-dx, py-scale*trendSlope(line.points, i), px, py)
							}
						case connected && !v.Break:
							path.LineTo(px, py)
						default:
							path.MoveTo(px, py)
						}
						previous, prevX, prevY = i, px, py
						rad := float32(2.2)
						if sel == i {
							rad = 4
						}
						if sel == i || !connected || i == n-1 || v.Break || !line.points[i+1].HasData || !line.curve && n <= 64 {
							p.Fill(ui.Rect{X: px - rad, Y: py - rad, W: 2 * rad, H: 2 * rad}, line.color, rad)
						}
					}
					if line.curve {
						p.StrokePath(&bridges, 1.3, p.Theme().Resolve(line.color).Alpha(.58))
					}
					p.StrokePath(path, 1.8, line.color)
				}
			})
			area.OnPointerMove(func(x, y float32) {
				hover.Set(int(math.Round(float64(min(1, max(0, x/max(1, area.Bounds().W)))) * float64(n-1))))
			}).OnHover(func(in bool) {
				if !in {
					hover.Set(-1)
				}
			}).TooltipFollowsPointer().Tooltip(func() string {
				i := hover.Get()
				if i < 0 || i >= n {
					return ""
				}
				parts := []string{time.UnixMilli(slots[i].StartMS).Format("01/02 15:04")}
				for _, line := range lines {
					v := line.points[i]
					text := locales.NoObservation()
					if v.HasData {
						text = v.Tip
						if text == "" {
							text = format(v.Value)
						}
					}
					parts = append(parts, line.name+"  "+text)
				}
				return strings.Join(parts, "\n")
			})
			ui.Effect(func() { hover.Get(); area.Repaint() })
		}).Label(label).Style(s.Width(s.Fill), s.Height(137))
	})
}

// Monotone cubic interpolation on equally spaced buckets. Flatten extrema
// and reset boundaries so the curve cannot overshoot observed percentages.
func trendSlope(points []barDatum, i int) float32 {
	if i <= 0 || i+1 >= len(points) || points[i].Break || points[i+1].Break || !points[i-1].HasData || !points[i+1].HasData {
		return 0
	}
	a, b := points[i].Value-points[i-1].Value, points[i+1].Value-points[i].Value
	if a*b <= 0 {
		return 0
	}
	return float32(2 * a * b / (a + b))
}

func trendSlots(h *domain.History) []domain.Bucket {
	if h.Window.Daily() && len(h.Days) > 0 {
		return h.Days
	}
	if len(h.AIIntervals) > 0 {
		return h.AIIntervals
	}
	return h.Hours
}

func percentTrend(v float64) string { return fmt.Sprintf("%.1f%%", v) }
