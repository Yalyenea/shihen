// Package shot prepares screenshots for sharing without changing the source pixels.
package shot

import (
	"bytes"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"sync"

	"shihen/assets/icons"

	xdraw "golang.org/x/image/draw"
	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
)

var logo = sync.OnceValues(func() (image.Image, error) {
	return png.Decode(bytes.NewReader(icons.Shihen))
})
var wordmark = sync.OnceValues(func() (*opentype.Font, error) {
	return opentype.Parse(gobold.TTF)
})

// Sign uses the empty space at the lower right, extending the canvas only
// when the mark would cover content. A crop can have a nonzero origin.
func Sign(src image.Image, bg color.RGBA, iconOnly bool) (*image.RGBA, error) {
	icon, err := logo()
	if err != nil {
		return nil, err
	}
	b := src.Bounds()
	w := b.Dx()
	side := min(52, max(14, 10+w/72))
	if iconOnly {
		side = min(w*2/3, side*5/4)
	} else {
		side = min(w/5, side)
	}
	if side < 1 {
		return nil, image.ErrFormat
	}
	brand := side
	var label font.Drawer
	if !iconOnly {
		f, err := wordmark()
		if err != nil {
			return nil, err
		}
		face, err := opentype.NewFace(f, &opentype.FaceOptions{Size: float64(side) * .72, DPI: 72, Hinting: font.HintingFull})
		if err != nil {
			return nil, err
		}
		defer face.Close()
		ink := color.RGBA{116, 110, 133, 255}
		if int(bg.R)+int(bg.G)+int(bg.B) < 384 {
			ink = color.RGBA{176, 170, 194, 255}
		}
		label = font.Drawer{Face: face, Src: image.NewUniform(ink)}
		brand += side/3 + label.MeasureString("Shihen").Ceil()
	}
	x := w - brand - min(w/24, side*2)
	pad := side * 2 / 3
	need := side + 2*pad
	blank := 0
scan:
	for y := b.Max.Y - 1; y >= b.Min.Y && blank < need; y-- {
		for i := max(0, x-pad); i < w; i++ {
			if src.At(b.Min.X+i, y) != bg {
				break scan
			}
		}
		blank++
	}
	h := b.Dy() + need - blank
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(dst, image.Rect(0, 0, w, b.Dy()), src, b.Min, draw.Src)
	draw.Draw(dst, image.Rect(0, b.Dy(), w, h), image.NewUniform(bg), image.Point{}, draw.Src)
	y := h - pad - side
	box := image.Rect(x, y, x+side, y+side)
	xdraw.CatmullRom.Scale(dst, box, icon, icon.Bounds(), draw.Over, nil)
	if !iconOnly {
		label.Dst = dst
		label.Dot = fixed.P(x+side+side/3, y+(side+label.Face.Metrics().CapHeight.Round())/2)
		label.DrawString("Shihen")
	}
	return dst, nil
}
