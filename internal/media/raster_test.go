package media

import (
	"image"
	"image/color"
	"testing"
)

func TestRaster(t *testing.T) {
	for input, want := range map[string]string{
		"GIF89a": "image/gif", "\x89PNG\r\n\x1a\n": "image/png", "\x00\x00\x00\x20ftypavif": "image/avif", "<svg></svg>": "", "<html>": "", "": ""} {
		if got := Raster([]byte(input)); got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
}

func TestSquare(t *testing.T) {
	src := image.NewNRGBA(image.Rect(0, 0, 600, 300))
	for y := 0; y < 300; y++ {
		for x := 0; x < 600; x++ {
			if x >= 150 && x < 450 {
				src.SetNRGBA(x, y, color.NRGBA{200, 10, 10, 255})
			}
		}
	}
	out := Square(src, 256)
	if out.Bounds().Dx() != 256 || out.Bounds().Dy() != 256 || out.NRGBAAt(0, 0) != (color.NRGBA{200, 10, 10, 255}) || out.NRGBAAt(255, 255) != (color.NRGBA{200, 10, 10, 255}) {
		t.Fatal(out.Bounds(), out.NRGBAAt(0, 0))
	}
	if small := Square(image.NewNRGBA(image.Rect(0, 0, 40, 64)), 256); small.Bounds().Dx() != 40 {
		t.Fatal("upscaled")
	}
}
