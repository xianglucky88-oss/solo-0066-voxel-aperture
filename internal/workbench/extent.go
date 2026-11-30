package workbench

import "math"

type ray struct{ origin, dir vec }

func slab(origin, d, limit float64) (float64, float64) {
	if math.Abs(d) < 1e-12 {
		if origin < 0 || origin > limit {
			return math.Inf(1), math.Inf(-1)
		}
		return math.Inf(-1), math.Inf(1)
	}
	a, b := -origin/d, (limit-origin)/d
	return min(a, b), max(a, b)
}
func (r ray) inside(clip float64) (float64, float64) {
	a, b := slab(r.origin.x, r.dir.x, 1)
	c, d := slab(r.origin.y, r.dir.y, 1)
	e, f := slab(r.origin.z, r.dir.z, clip)
	return max(0, a, c, e), min(b, d, f)
}
