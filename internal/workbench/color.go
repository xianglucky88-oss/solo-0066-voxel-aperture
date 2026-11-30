package workbench

import (
	"image/color"
	"math"
)

func toColor(v vec) color.NRGBA {
	u8 := func(x float64) uint8 { return uint8(math.Round(255 * max(0, min(1, x)))) }
	return color.NRGBA{R: u8(v.x), G: u8(v.y), B: u8(v.z), A: 255}
}
