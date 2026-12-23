package appid

import "image"

// filled reports whether the visible part of an icon spans most of its
// canvas. For a program without a large icon the shell can draw the small
// one into a corner of the size it was asked for.
func filled(img *image.RGBA) bool {
	b := img.Bounds()
	var seen image.Rectangle
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			if img.RGBAAt(x, y).A > 8 {
				seen = seen.Union(image.Rect(x, y, x+1, y+1))
			}
		}
	}
	return 2*max(seen.Dx(), seen.Dy()) > max(b.Dx(), b.Dy())
}
