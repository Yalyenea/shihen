package ui

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"math"
	"time"

	"shihen/internal/locales"
	"shihen/internal/shot"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type ScreenshotPrefs struct {
	Plain    bool       `json:"plain,omitempty"`
	IconOnly bool       `json:"icon_only,omitempty"`
	Save     bool       `json:"save,omitempty"`
	Keys     *[2]string `json:"keys,omitempty"`
}

type ScreenshotHost struct {
	Capture        func() ([]byte, error)
	Preferences    func() ScreenshotPrefs
	SetPreferences func(ScreenshotPrefs)
	Output         func([]byte, bool) (bool, error)
}

var icoShot = ui.MustParseSVG([]byte(`<svg viewBox="0 0 20 20" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linejoin="round"><path d="M2 7Q2 5 4 5H6L7.5 3H12.5L14 5H16Q18 5 18 7V15Q18 17 16 17H4Q2 17 2 15Z"/><circle cx="10" cy="10.7" r="3.4"/></svg>`))

type screenshots struct {
	page    shotPage
	targets map[ui.Element]struct{}
	keys    [2]*ui.Signal[ui.KeyShortcut]
	take    func(bool)
}

// Keep logical groups together, including their titles and legends. A live
// list may replace its rows between captures, so track the view's lifetime.
func (ctrl *screenshots) target(el ui.Element) ui.Element {
	if ctrl != nil {
		ctrl.targets[el] = struct{}{}
		ui.OnCleanup(func() { delete(ctrl.targets, el) })
	}
	return el
}

const (
	shotInset    = 6
	minSelection = 3
)

func (ctrl *screenshots) regions(window ui.Rect) []ui.Rect {
	clip := window
	if view := ctrl.page.scroll.Bounds(); !view.Empty() {
		clip = clip.Intersect(view)
	}
	regions := make([]ui.Rect, 0, len(ctrl.targets))
	for el := range ctrl.targets {
		if r := el.Bounds().Intersect(clip); r.W >= minSelection && r.H >= minSelection {
			// Leave room around glyphs and chart strokes on the edge of a group.
			r.X, r.Y = r.X-shotInset, r.Y-shotInset
			r.W, r.H = r.W+2*shotInset, r.H+2*shotInset
			regions = append(regions, r.Intersect(clip))
		}
	}
	return regions
}

func screenshotButton(shoot *screenshots) {
	if shoot == nil {
		return
	}
	open := ui.NewSignal(false)
	trigger := toolbarIconButton(icoShot).Label(locales.ShotTitle() + "…").Tooltip(locales.ShotTitle()).OnClick(func() { open.Set(!open.Peek()) })
	ui.Popover(trigger, open, func(panel ui.Element) {
		panel.Style(s.Width(240), s.Padding(6), s.Background(colCanvas))
		for i, label := range []string{locales.ShotWindow(), locales.ShotArea()} {
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Padding(8, 6), s.Radius(8), s.Cursor(s.CursorPointer), s.Hover(s.Background(colHover))).Label(label).OnClick(func() {
				open.Set(false)
				shoot.take(i == 1)
			}).Children(func() {
				ui.Text(label).Style(stBody)
				ui.Spacer()
				if key := shoot.keys[i].Peek(); !key.IsZero() {
					ui.Text(key.String()).Style(stNum, s.Padding(4, 8), s.Radius(6), s.Background(colTrack))
				}
			})
		}
	})
}

func bindScreenshot(host *ScreenshotHost) *screenshots {
	if host == nil {
		return nil
	}
	ctrl := &screenshots{targets: make(map[ui.Element]struct{})}
	c := ui.Current()
	frozen := ui.NewSignal[*image.RGBA](nil)
	busy := false
	fail := func(err error) {
		busy = false
		c.AddToast(ui.Toast{ID: "capture", Type: "error", Title: locales.ShotError(), Description: err.Error()})
	}
	output := func(img image.Image) {
		busy = true
		prefs := host.Preferences()
		bg := c.Theme().Resolve(colCanvas)
		go func() {
			var err error
			if !prefs.Plain {
				img, err = shot.Sign(img, color.RGBA{bg.R, bg.G, bg.B, 255}, prefs.IconOnly)
			}
			var b bytes.Buffer
			if err == nil {
				err = png.Encode(&b, img)
			}
			var ok bool
			if err == nil {
				ok, err = host.Output(b.Bytes(), prefs.Save)
			}
			c.Post(func() {
				busy = false
				if err != nil {
					fail(err)
					return
				}
				if !ok {
					return
				}
				msg := locales.ShotDone()
				if prefs.Save {
					msg = locales.ShotSaved()
				}
				c.AddToast(ui.Toast{ID: "capture", Title: msg, Timeout: 1500 * time.Millisecond})
			})
		}()
	}
	shoot := func(area bool) {
		if busy || frozen.Peek() != nil {
			return
		}
		busy = true
		c.CloseToast("capture")
		bg := c.Theme().Resolve(colCanvas)
		background := color.RGBA{bg.R, bg.G, bg.B, 255}
		c.After(0, func() {
			if !area {
				img, err := ctrl.page.capture(host, background, c.Scale().Get())
				if err != nil {
					fail(err)
					return
				}
				output(img)
				return
			}
			img, err := captureImage(host, background)
			if err != nil {
				fail(err)
				return
			}
			busy = false
			frozen.Set(img)
		})
	}
	ctrl.take = shoot
	saved := host.Preferences().Keys
	for i, k := range []ui.Key{ui.KeyS, ui.KeyK} {
		key := ui.KeyShortcut{Mods: ui.Cmd, Key: k}
		if saved != nil {
			key, _ = ui.ParseKeyShortcut(saved[i])
		}
		ctrl.keys[i] = ui.NewSignal(key)
		ui.DynamicOn(ctrl.keys[i].Get, func(next ui.KeyShortcut) {
			if !next.IsZero() {
				ui.Shortcut(next.Mods, next.Key, func() { shoot(i == 1) })
			}
		})
	}
	ui.Show(func() bool { return frozen.Get() != nil }, func() {
		img := frozen.Peek()
		ui.Overlay(func() {
			ctrl.selectArea(img, func(rect image.Rectangle) {
				if frozen.Peek() == nil {
					return
				}
				frozen.Set(nil)
				if !rect.Empty() {
					output(img.SubImage(rect))
				}
			})
		})
	})
	return ctrl
}

func (ctrl *screenshots) selectArea(img *image.RGBA, done func(image.Rectangle)) {
	// Freeze the geometry with the pixels. The data underneath may update
	// or the window may resize while the user is choosing a region.
	size := ui.Current().Size().Peek()
	window := ui.Rect{W: size.Width, H: size.Height}
	targets := ctrl.regions(window)
	bitmap := ui.NewBitmap(img)
	hint := locales.ShotDrag()
	layer := ui.Box().Label(hint).Modal().Focusable().FocusRing(false).Style(
		s.Position(s.Absolute), s.Top(0), s.Left(0), s.Width(s.Fill), s.Height(s.Fill), s.Cursor(s.CursorCrosshair))
	var start, pointer ui.Point
	var selection ui.Rect
	var pressed, dragging, whole bool
	pick := func(at ui.Point) {
		previous := selection
		moveHint := (pointer.Y > window.H/2) != (at.Y > window.H/2)
		pointer = at
		selection = window
		if !whole {
			for _, r := range targets {
				if r.Contains(at) && r.W*r.H < selection.W*selection.H {
					selection = r
				}
			}
		}
		if previous != selection || moveHint {
			layer.Repaint()
		}
	}
	layer.OnKey(func(k ui.KeyEvent) bool {
		switch k.Key {
		case ui.KeyEscape:
			done(image.Rectangle{})
		case ui.KeySpace:
			if !k.Repeat && !pressed {
				whole = !whole
				pick(pointer)
			}
		default:
			return false
		}
		return true
	})
	layer.Draw(func(p *ui.Painter, r ui.Rect) {
		p.Image(bitmap, r, ui.FillBox)
		if selection != window {
			p.Fill(r, s.RGBA(10, 10, 24, .38), 0)
		}
		if !selection.Empty() {
			sx, sy := r.W/window.W, r.H/window.H
			box := ui.Rect{X: r.X + selection.X*sx, Y: r.Y + selection.Y*sy, W: selection.W * sx, H: selection.H * sy}
			if selection != window {
				p.Clip(box, 0, func() { p.Image(bitmap, r, ui.FillBox) })
			}
			p.Border(box, colAccent, 2, 0)
		}
		if !dragging {
			line := p.ShapeText(hint, s.Of(s.FontSize(12)), r.W-44)
			w, h := line.Width+24, line.Height+16
			x, y := (r.W-w)/2, r.H-h-16
			if pointer.Y > window.H/2 {
				y = 16
			}
			p.Fill(ui.Rect{X: x, Y: y, W: w, H: h}, s.RGBA(20, 20, 28, .90), 9)
			p.Text(line, x+12, y+8, s.RGB(255, 255, 255))
		}
	})
	position := func(x, y float32) ui.Point {
		b := layer.Bounds()
		return ui.Point{X: max(0, min(1, x/b.W)) * window.W, Y: max(0, min(1, y/b.H)) * window.H}
	}
	layer.OnPointerMove(func(x, y float32) {
		if !pressed {
			pick(position(x, y))
		}
	})
	layer.OnPointer(func(ev ui.PointerEvent) {
		if ev.Kind == ui.PointerCancel {
			done(image.Rectangle{})
			return
		}
		if ev.Button != 0 {
			return
		}
		at := position(ev.X, ev.Y)
		switch ev.Kind {
		case ui.PointerPress:
			start, pressed = at, true
			pick(at)
		case ui.PointerMove, ui.PointerRelease:
			if !pressed {
				return
			}
			x, y := min(start.X, at.X), min(start.Y, at.Y)
			w, h := max(start.X, at.X)-x, max(start.Y, at.Y)-y
			if dragging || max(w, h) >= minSelection {
				dragging = true
				selection = ui.Rect{X: x, Y: y, W: w, H: h}
				layer.Repaint()
			}
			if ev.Kind == ui.PointerRelease {
				pressed, dragging = false, false
				if selection.W < minSelection || selection.H < minSelection {
					pick(at)
					return
				}
				pixels := img.Bounds().Size()
				px := func(x float32) int { return int(math.Round(float64(x/window.W) * float64(pixels.X))) }
				py := func(y float32) int { return int(math.Round(float64(y/window.H) * float64(pixels.Y))) }
				done(image.Rect(px(selection.X), py(selection.Y), px(selection.X+selection.W), py(selection.Y+selection.H)))
			}
		}
	})
}
