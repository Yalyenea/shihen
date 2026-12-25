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
	page shotPage
	keys [2]*ui.Signal[ui.KeyShortcut]
	take func(bool)
}

func screenshotButton(shoot *screenshots) {
	if shoot == nil {
		return
	}
	open := ui.NewSignal(false)
	trigger := ui.Box().Style(stIconBtn, s.Width(28), s.Height(26)).Label(locales.ShotTitle() + "…").Tooltip(locales.ShotTitle()).OnClick(func() { open.Set(!open.Peek()) })
	trigger.Children(func() { ui.Icon(icoShot).Style(s.Width(17), s.Height(17)) })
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
	ctrl := &screenshots{}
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
			selectArea(img, func(rect image.Rectangle) {
				frozen.Set(nil)
				if !rect.Empty() {
					output(img.SubImage(rect))
				}
			})
		})
	})
	return ctrl
}

func selectArea(img *image.RGBA, done func(image.Rectangle)) {
	bitmap := ui.NewBitmap(img)
	var start ui.Point
	var selection ui.Rect
	hint := locales.ShotDrag()
	layer := ui.Box().Label(hint).Modal().Style(s.Position(s.Absolute), s.Top(0), s.Left(0), s.Width(s.Fill), s.Height(s.Fill), s.Cursor(s.CursorCrosshair))
	layer.Children(func() {
		ui.Shortcut(0, ui.KeyEscape, func() { done(image.Rectangle{}) })
	})
	layer.Draw(func(p *ui.Painter, r ui.Rect) {
		p.Image(bitmap, r, ui.FillBox)
		p.Fill(r, s.RGBA(10, 10, 24, .38), 0)
		if selection.W > 0 && selection.H > 0 {
			p.Clip(selection, 0, func() { p.Image(bitmap, r, ui.FillBox) })
			p.Border(selection, s.RGB(255, 255, 255), 1, 0)
		} else {
			line := p.ShapeText(hint, s.Of(s.FontSize(13), s.TextAlign(s.Center)), 260)
			p.Fill(ui.Rect{X: (r.W - 270) / 2, Y: r.H - 60, W: 270, H: 34}, s.RGBA(20, 20, 28, .86), 10)
			p.Text(line, (r.W-260)/2, r.H-51, s.RGB(255, 255, 255))
		}
	})
	layer.OnPointer(func(ev ui.PointerEvent) {
		b := layer.Bounds()
		at := ui.Point{X: max(0, min(b.W, ev.X)), Y: max(0, min(b.H, ev.Y))}
		switch ev.Kind {
		case ui.PointerPress:
			start = at
		case ui.PointerCancel:
			done(image.Rectangle{})
			return
		case ui.PointerMove, ui.PointerRelease:
			selection = ui.Rect{X: min(start.X, at.X), Y: min(start.Y, at.Y), W: max(start.X, at.X) - min(start.X, at.X), H: max(start.Y, at.Y) - min(start.Y, at.Y)}
			if ev.Kind == ui.PointerRelease && selection.W >= 3 && selection.H >= 3 {
				size := img.Bounds().Size()
				toPixel := func(pt ui.Point) image.Point {
					return image.Pt(int(math.Round(float64(pt.X/b.W)*float64(size.X))), int(math.Round(float64(pt.Y/b.H)*float64(size.Y))))
				}
				done(image.Rectangle{Min: toPixel(start), Max: toPixel(at)}.Canon())
				return
			}
		}
		layer.Repaint()
	})
}
