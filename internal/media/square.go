package media

import (
	"image"
	"image/color"
)

// Square crops the centre square of src and scales it down to at most size
// pixels a side, averaging the source pixels each target pixel covers.
func Square(src image.Image, size int) *image.NRGBA {
	b := src.Bounds()
	side := min(b.Dx(), b.Dy())
	x0, y0 := b.Min.X+(b.Dx()-side)/2, b.Min.Y+(b.Dy()-side)/2
	n := min(side, size)
	out := image.NewNRGBA(image.Rect(0, 0, n, n))
	for y := 0; y < n; y++ {
		sy0, sy1 := y0+y*side/n, y0+(y+1)*side/n
		for x := 0; x < n; x++ {
			sx0, sx1 := x0+x*side/n, x0+(x+1)*side/n
			var r, g, bl, a, count uint64
			for sy := sy0; sy < max(sy1, sy0+1); sy++ {
				for sx := sx0; sx < max(sx1, sx0+1); sx++ {
					c := color.NRGBAModel.Convert(src.At(sx, sy)).(color.NRGBA)
					// Weight colour by alpha so transparent edges do not darken.
					r += uint64(c.R) * uint64(c.A)
					g += uint64(c.G) * uint64(c.A)
					bl += uint64(c.B) * uint64(c.A)
					a += uint64(c.A)
					count++
				}
			}
			px := color.NRGBA{A: uint8(a / count)}
			if a > 0 {
				px.R, px.G, px.B = uint8(r/a), uint8(g/a), uint8(bl/a)
			}
			out.SetNRGBA(x, y, px)
		}
	}
	return out
}
