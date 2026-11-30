package workbench

import (
	"image"
	"image/color"
	"math"
)

func section(v volume, z float64) *image.Gray {
	out := image.NewGray(image.Rect(0, 0, v.x, v.y))
	for y := 0; y < v.y; y++ {
		for x := 0; x < v.x; x++ {
			value := v.interpolate(vec{float64(x) / float64(v.x-1), 1 - float64(y)/float64(v.y-1), z})
			out.SetGray(x, y, color.Gray{uint8(math.Round(255 * value))})
		}
	}
	return out
}
