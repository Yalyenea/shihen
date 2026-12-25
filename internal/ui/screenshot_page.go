package ui

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"math"

	"github.com/egoist/mygo/ui"
)

type shotPage struct {
	scroll, body, toolbar, actions ui.Element
}

// Mark the last controls above the data. Bounds follow the actual layout,
// including wrapped controls, hidden monitors and the active sidebar.
func (st *appState) pageToolbar(el ui.Element) ui.Element {
	if st.shoot != nil {
		st.shoot.page.toolbar = el
	}
	return el
}

func captureImage(host *ScreenshotHost, bg color.RGBA) (*image.RGBA, error) {
	data, err := host.Capture()
	if err != nil {
		return nil, err
	}
	src, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	if opaque, ok := src.(*image.RGBA); ok && opaque.Opaque() {
		return opaque, nil
	}
	// A vibrant flyout's backing material isn't part of the rendered scene.
	img := image.NewRGBA(src.Bounds())
	draw.Draw(img, img.Bounds(), image.NewUniform(bg), image.Point{}, draw.Src)
	draw.Draw(img, img.Bounds(), src, src.Bounds().Min, draw.Over)
	return img, nil
}

// Render all tiles in one UI turn so live updates and user input can't
// change the page between them. Restore the scroll before the next paint.
func (p shotPage) capture(host *ScreenshotHost, bg color.RGBA, scale float32) (image.Image, error) {
	px := func(d float32) int { return int(math.Round(float64(d * scale))) }
	view := p.scroll.Bounds()
	if view.H == 0 {
		img, err := captureImage(host, bg)
		if err != nil {
			return nil, err
		}
		if cut := p.actions.Bounds().Y; cut > 0 {
			r := img.Bounds()
			r.Max.Y = px(cut)
			return img.SubImage(r), nil
		}
		return img, nil
	}
	body := p.body.Bounds()
	start := view.Y - body.Y
	p.scroll.Scrollbars(false)
	defer func() { p.scroll.ScrollTo(0, start); p.scroll.Scrollbars(true) }()
	top := float32(0)
	if bar := p.toolbar.Bounds(); bar.H > 0 {
		top = bar.Y + bar.H - body.Y
	}
	width, height := px(view.X+view.W)-px(view.X), px(body.H-top)
	if width <= 0 || height <= 0 || int64(width)*int64(height) > 64<<20 {
		return nil, errors.New("invalid or oversized screenshot")
	}
	dst := image.NewRGBA(image.Rect(0, 0, width, height))
	for y := 0; y < height; {
		p.scroll.ScrollTo(0, top+float32(y)/scale)
		src, err := captureImage(host, bg)
		if err != nil {
			return nil, err
		}
		// The last tile may be clamped to the bottom of the scroll view.
		from := image.Pt(px(view.X), px(p.body.Bounds().Y+top)+y)
		rows := min(height-y, px(view.Y+view.H)-from.Y)
		if rows <= 0 || from.Y < px(view.Y)-1 || !image.Rect(from.X, from.Y, from.X+width, from.Y+rows).In(src.Bounds()) {
			return nil, errors.New("page bounds changed during capture")
		}
		draw.Draw(dst, image.Rect(0, y, width, y+rows), src, from, draw.Src)
		y += rows
	}
	return dst, nil
}
