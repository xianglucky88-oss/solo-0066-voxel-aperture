package workbench

import "math"

var background = vec{.035, .055, .07}

func composite(v volume, r ray, p request) vec {
	total := vec{}
	through := 1.0
	march(v, r, p.Clip, func(_ float64, scalar, dt float64) bool {
		rgb, opacity := material(p.Palette, scalar)
		alpha := 1 - math.Exp(-p.Density*opacity*dt)
		total = total.plus(rgb.scale(through * alpha))
		through *= 1 - alpha
		return through > .004
	})
	return total.plus(background.scale(through))
}
