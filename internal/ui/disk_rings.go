package ui

import (
	"fmt"
	"math"
	"path/filepath"
	"slices"

	"shihen/internal/diskinfo"
	"shihen/internal/locales"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

var diskColors = []s.Color{
	s.LightDark(s.Hex("#6551a3"), s.Hex("#b7a2ff")),
	s.LightDark(s.Hex("#478fa0"), s.Hex("#73c2ce")),
	s.LightDark(s.Hex("#9677bd"), s.Hex("#d1a4e7")),
	s.LightDark(s.Hex("#577dc0"), s.Hex("#8fb7f1")),
	s.LightDark(s.Hex("#d18476"), s.Hex("#eaa08f")),
	s.LightDark(s.Hex("#5aab99"), s.Hex("#8bd7be")),
	s.LightDark(s.Hex("#948bc3"), s.Hex("#a69bde")),
	s.LightDark(s.Hex("#cc995e"), s.Hex("#e8bb87")),
	s.LightDark(s.Hex("#a35982"), s.Hex("#e58ab3")),
	s.LightDark(s.Hex("#68879e"), s.Hex("#89a8bd")),
}

type ringPoint struct{ x, y, at, nx, ny float32 }

// Nest the outer contour of assets/icons/Shihen.svg around the readout.
// Matching arc lengths keep each subtree aligned across all three rings.
var logoRings = func() [3][]ringPoint {
	outline := logoCurve(79, 29, 66, 9, 35, 9, 21, 32, 6, 58, 25, 91, 52, 86, 74, 82, 92, 60, 85, 42)
	var rings [3][]ringPoint
	for i, scale := range [...]float32{1, .78, .56} {
		for _, p := range outline {
			rings[i] = append(rings[i], ringPoint{50 + (p.x-51)*scale, 50 + (p.y-50)*scale, p.at, p.nx, p.ny})
		}
	}
	return rings
}()

func logoCurve(x, y float32, controls ...float32) []ringPoint {
	points := []ringPoint{{x: x, y: y}}
	var length float32
	for len(controls) > 0 {
		for i := 1; i <= 40; i++ {
			t := float32(i) / 40
			u := 1 - t
			bx := u*u*u*x + 3*u*u*t*controls[0] + 3*u*t*t*controls[2] + t*t*t*controls[4]
			by := u*u*u*y + 3*u*u*t*controls[1] + 3*u*t*t*controls[3] + t*t*t*controls[5]
			last := points[len(points)-1]
			length += float32(math.Hypot(float64(bx-last.x), float64(by-last.y)))
			points = append(points, ringPoint{x: bx, y: by, at: length})
		}
		x, y = controls[4], controls[5]
		controls = controls[6:]
	}
	for i := range points {
		points[i].at /= length
		a, b := points[max(0, i-1)], points[min(len(points)-1, i+1)]
		dx, dy := b.x-a.x, b.y-a.y
		d := float32(math.Hypot(float64(dx), float64(dy)))
		points[i].nx, points[i].ny = -dy/d, dx/d
	}
	return points
}

type diskSegment struct {
	from, to float32
	color    s.Color
	trail    []*diskinfo.Node
}
type diskRings [3][]diskSegment

var minRingFraction = [...]float32{.008, .012, .017}

func directoryRings(root *diskinfo.Node) diskRings {
	var rings diskRings
	var add func(*diskinfo.Node, float32, []*diskinfo.Node, s.Color)
	add = func(n *diskinfo.Node, start float32, trail []*diskinfo.Node, color s.Color) {
		depth := len(trail)
		if depth == len(rings) {
			return
		}
		if depth > 0 && bundleContents(n) {
			n = &n.Children[0]
		}
		end := start + float32(n.Bytes)/float32(root.Bytes)
		for i := range n.Children {
			c := &n.Children[i]
			span := float32(c.Bytes) / float32(root.Bytes)
			// Smaller slices would be less than a few pixels. Keep them in the list.
			if span < minRingFraction[depth] {
				break
			}
			if depth == 0 {
				color = diskColors[i%len(diskColors)]
			}
			path := append(trail[:depth:depth], c)
			rings[depth] = append(rings[depth], diskSegment{start, start + span, color, path})
			add(c, start, path, color)
			start += span
		}
		if depth > 0 && end-start > .003 {
			rings[depth] = append(rings[depth], diskSegment{start, end, color, trail})
		}
	}
	add(root, 0, nil, s.Color{})
	return rings
}

func (rings diskRings) hit(x, y, width float32) *diskSegment {
	if width <= 0 {
		return nil
	}
	x, y = x/width*86+7, y/width*86+7
	best := float32(13)
	depth := -1
	var at float32
	// Project onto the stroke instead of snapping to a sample. On a large
	// chart, adjacent samples can be several pixels apart.
	for d, points := range logoRings {
		for i, b := range points[1:] {
			a := points[i]
			dx, dy := b.x-a.x, b.y-a.y
			t := min(1, max(0, ((x-a.x)*dx+(y-a.y)*dy)/(dx*dx+dy*dy)))
			ex, ey := a.x+t*dx-x, a.y+t*dy-y
			if dist := ex*ex + ey*ey; dist < best {
				best, depth, at = dist, d, a.at+t*(b.at-a.at)
			}
		}
	}
	if depth >= 0 {
		for i := range rings[depth] {
			seg := &rings[depth][i]
			if at >= seg.from && at <= seg.to {
				return seg
			}
		}
	}
	return nil
}

// Build both edges from the same normals. Trimming thick strokes at
// independent tangents produces spikes where very short arcs meet.
func ringBand(path *ui.Path, r ui.Rect, points []ringPoint, from, to float32) {
	k := r.W / 86
	edge := func(p ringPoint, side float32) (float32, float32) {
		return r.X + (p.x-7+side*p.nx)*k, r.Y + (p.y-7+side*p.ny)*k
	}
	at := func(f float32) (int, ringPoint) {
		i := 1
		for i < len(points)-1 && points[i].at < f {
			i++
		}
		a, b := points[i-1], points[i]
		u := (f - a.at) / (b.at - a.at)
		return i, ringPoint{x: a.x + u*(b.x-a.x), y: a.y + u*(b.y-a.y), nx: a.nx + u*(b.nx-a.nx), ny: a.ny + u*(b.ny-a.ny)}
	}
	left, a := at(from)
	right, b := at(to)
	path.Reset()
	path.MoveTo(edge(a, 2.9))
	for _, pt := range points[left:right] {
		path.LineTo(edge(pt, 2.9))
	}
	path.LineTo(edge(b, 2.9))
	path.LineTo(edge(b, -2.9))
	for i := right - 1; i >= left; i-- {
		path.LineTo(edge(points[i], -2.9))
	}
	path.LineTo(edge(a, -2.9))
	path.Close()
}

func (rings diskRings) draw(p *ui.Painter, r ui.Rect, hover *diskinfo.Node) {
	if r.W <= 0 {
		return
	}
	k := r.W / 86
	bg := p.Theme().Resolve(colCanvas)
	track := p.Theme().Resolve(diskColors[0]).Mix(bg, .88)
	var band ui.Path
	for depth, points := range logoRings {
		var path ui.Path
		for i, pt := range points {
			x, y := r.X+(pt.x-7)*k, r.Y+(pt.y-7)*k
			if i == 0 {
				path.MoveTo(x, y)
			} else {
				path.LineTo(x, y)
			}
		}
		width := 5.8 * k
		p.StrokePath(&path, width, track)
		for _, seg := range rings[depth] {
			color := p.Theme().Resolve(seg.color)
			if len(seg.trail) == 0 {
				if seg.to > 0 {
					p.StrokePathGradient(path.Trim(0, seg.to), width, ui.LinearGradient{From: color.Mix(bg, .25), To: color, Angle: 140})
				}
				continue
			}
			fade := float32(depth) * .17
			if len(seg.trail) <= depth {
				fade += .24
			}
			if hover != nil && !slices.Contains(seg.trail, hover) {
				fade += .34
			}
			color = color.Mix(bg, min(fade, .80))
			gap := float32(.58) / r.W
			if seg.to-seg.from <= 2*gap {
				continue
			}
			start := seg.from + gap
			if seg.from == 0 {
				start = 0
				p.Fill(ui.Rect{X: r.X + (points[0].x-7)*k - width/2, Y: r.Y + (points[0].y-7)*k - width/2, W: width, H: width}, color, width/2)
			}
			ringBand(&band, r, points, start, seg.to-gap)
			p.FillPath(&band, color)
		}
	}
}

func ringLabel(p *ui.Painter, r ui.Rect, title, value string) {
	if r.W <= 0 {
		return
	}
	size := min(36, r.W*.065)
	draw := func(str string, y, font float32, weight s.Weight, color s.Color) {
		layout := p.ShapeText(str, s.Of(s.FontSize(font), s.FontWeight(weight), s.SingleLine(true)), r.W*.32)
		p.Text(layout, r.X+(r.W-layout.Width)/2, r.Y+(r.H-layout.Height)/2+y, p.Theme().Resolve(color))
	}
	draw(title, -size*.65, min(14, size*.49), s.Medium, colMuted)
	draw(value, size*.26, size, s.Semibold, colInk)
}

// Base the split on the actual content width, including sidebar changes.
// Stack the details below the chart when the two would crowd each other.
func diskRingLayout(chart func(ui.Element), details func(ui.Element)) {
	const headerHeight, detailWidth = 204, 338
	const gap, minDiameter = 20, 330
	window := ui.Current().Size()
	row := ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(gap))
	size := row.Size()
	stacked := func() bool { return size.Get().Width < minDiameter+gap+detailWidth }
	row.Style(s.When(stacked, s.Direction(s.Vertical), s.Gap(12))).Children(func() {
		area := ui.Box().Style(s.NoShrink(true), s.Cursor(s.CursorPointer), s.Dynamic(func() s.Attr {
			w := size.Get().Width
			diameter := min(w, max(minDiameter, window.Get().Height-headerHeight))
			if !stacked() {
				diameter = min(diameter, w-detailWidth-gap, w*.62)
			}
			return s.Of(s.Width(diameter), s.Height(diameter))
		}))
		chart(area)
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.When(stacked, s.Width(s.Fill), s.Grow(0))).Children(func() { details(area) })
	})
}

func directoryChart(area ui.Element, root *diskinfo.Node, hover *ui.Signal[*diskinfo.Node], open func([]*diskinfo.Node), size func(int64) string) {
	rings := directoryRings(root)
	area.Label(locales.DriveUsage())
	hit := func(x, y float32) *diskSegment { return rings.hit(x, y, area.Bounds().W) }
	var pressed *diskSegment
	area.OnPointerMove(func(x, y float32) {
		if seg := hit(x, y); seg != nil {
			hover.Set(seg.trail[len(seg.trail)-1])
		} else {
			hover.Set(nil)
		}
	}).OnHover(func(in bool) {
		if !in {
			hover.Set(nil)
		}
	}).OnPointer(func(e ui.PointerEvent) {
		if e.Button != 0 {
			return
		}
		switch e.Kind {
		case ui.PointerPress:
			pressed = hit(e.X, e.Y)
		case ui.PointerRelease:
			if pressed != nil && pressed == hit(e.X, e.Y) {
				open(pressed.trail)
			}
			pressed = nil
		case ui.PointerCancel:
			pressed = nil
		}
	}).TooltipFollowsPointer().Tooltip(func() string {
		if n := hover.Get(); n != nil {
			return fmt.Sprintf("%s · %s · %.1f%%", diskName(n), size(n.Bytes), 100*float64(n.Bytes)/float64(root.Bytes))
		}
		return locales.DriveScanHint()
	}).Draw(func(p *ui.Painter, r ui.Rect) {
		selected := hover.Peek()
		rings.draw(p, r, selected)
		title, value := filepath.Base(root.Name), root.Bytes
		if selected != nil {
			title, value = diskName(selected), selected.Bytes
		}
		ringLabel(p, r, title, size(value))
	})
	ui.Effect(func() { hover.Get(); area.Repaint() })
}
