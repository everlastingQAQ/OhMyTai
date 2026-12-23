package appid

import (
	"image"
	"image/color"
	"image/draw"
	"testing"
)

func TestSmallIconInLargeCanvas(t *testing.T) {
	for _, c := range []struct {
		name  string
		paint image.Rectangle
		alpha uint8
		want  bool
	}{
		{"whole canvas", image.Rect(0, 0, 96, 96), 255, true},
		{"usual margin", image.Rect(12, 12, 84, 84), 255, true},
		{"narrow picture", image.Rect(38, 4, 58, 92), 255, true},
		{"48 of 256 in a corner", image.Rect(0, 0, 18, 18), 255, false},
		{"48 of 96 in a corner", image.Rect(0, 0, 48, 48), 255, false},
		{"small in the middle", image.Rect(36, 36, 60, 60), 255, false},
		{"nothing", image.Rectangle{}, 255, false},
		{"barely there", image.Rect(0, 0, 96, 96), 4, false},
	} {
		img := image.NewRGBA(image.Rect(0, 0, 96, 96))
		draw.Draw(img, c.paint, image.NewUniform(color.NRGBA{40, 90, 200, c.alpha}), image.Point{}, draw.Src)
		if filled(img) != c.want {
			t.Errorf("%s: filled = %v", c.name, !c.want)
		}
	}
}
