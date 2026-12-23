package main

import (
	"image"
	"image/color"
	"math"
)

// logo draws the app's icon at size px: the mark of the page's top bar (logo
// in frontend/src/ui/icons.ts, half a sun over the horizon) on a rounded tile
// in the page's main colour, so it shows on light and dark taskbars alike.
// Coordinates are those of the 28-unit mark; 8x8 supersampling.
func logo(size int) image.Image {
	const (
		tileMin, tileMax, tileR = 1.0, 27.0, 6.5
		sunX, sunR              = 14.0, 7.5
		lineMin, lineMax        = 5.5, 22.5
		ss                      = 8
	)
	// Small sizes have no pixel to spare for a margin.
	origin, span := 0.0, 28.0
	if size < 32 {
		origin, span = tileMin, tileMax-tileMin
	}
	unit := span / float64(size)
	// Straight edges sit on whole pixels, so 16 px stays crisp.
	snap := func(v float64) float64 { return math.Round((v-origin)/unit)*unit + origin }
	base, top, bottom := snap(17), snap(19.5), snap(21.7)
	lineY, lineR := (top+bottom)/2, (bottom-top)/2

	inTile := func(x, y float64) bool {
		dx := math.Max(math.Abs(x-14)-(tileMax-14-tileR), 0)
		dy := math.Max(math.Abs(y-14)-(tileMax-14-tileR), 0)
		return math.Hypot(dx, dy) <= tileR
	}
	sky := func(y float64) [3]float64 {
		t := (y - tileMin) / (tileMax - tileMin)
		from, to := [3]float64{0x4C, 0x93, 0xAB}, [3]float64{0x2F, 0x6C, 0x82}
		return [3]float64{from[0] + (to[0]-from[0])*t, from[1] + (to[1]-from[1])*t, from[2] + (to[2]-from[2])*t}
	}
	sun, light := [3]float64{0xFF, 0xD8, 0x8F}, [3]float64{0xFF, 0xFD, 0xF4}

	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	for py := 0; py < size; py++ {
		for px := 0; px < size; px++ {
			var r, g, b, a float64
			for sy := 0; sy < ss; sy++ {
				for sx := 0; sx < ss; sx++ {
					x := origin + (float64(px)+(float64(sx)+0.5)/ss)*unit
					y := origin + (float64(py)+(float64(sy)+0.5)/ss)*unit
					if !inTile(x, y) {
						continue
					}
					c := sky(y)
					if y <= base && math.Hypot(x-sunX, y-base) <= sunR {
						c = sun
					} else if math.Hypot(math.Max(math.Abs(x-14)-(lineMax-lineMin)/2+lineR, 0), y-lineY) <= lineR {
						c = light
					}
					r, g, b, a = r+c[0], g+c[1], b+c[2], a+1
				}
			}
			if a > 0 {
				img.SetNRGBA(px, py, color.NRGBA{R: uint8(r / a), G: uint8(g / a), B: uint8(b / a), A: uint8(255 * a / (ss * ss))})
			}
		}
	}
	return img
}
