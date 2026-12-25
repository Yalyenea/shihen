package shot

import (
	"image"
	"image/color"
	"image/draw"
	"testing"
)

func TestSignaturePreservesCrop(t *testing.T) {
	bg := color.RGBA{22, 21, 28, 255}
	src := image.NewRGBA(image.Rect(50, 80, 350, 180))
	draw.Draw(src, src.Bounds(), image.NewUniform(bg), image.Point{}, draw.Src)
	for _, iconOnly := range []bool{false, true} {
		for _, tight := range []bool{false, true} {
			pixel := bg
			if tight {
				pixel = color.RGBA{254, 230, 127, 255}
			}
			src.SetRGBA(330, 179, pixel)
			got, err := Sign(src, bg, iconOnly)
			if err != nil {
				t.Fatal(err)
			}
			if got.Bounds().Dx() != 300 || (got.Bounds().Dy() > 100) != tight || got.RGBAAt(280, 99) != pixel {
				t.Fatalf("tight=%v iconOnly=%v: %v", tight, iconOnly, got.Bounds())
			}
			if got.RGBAAt(0, got.Bounds().Dy()-1) != bg {
				t.Fatal("signature changed the background")
			}
		}
	}
}
