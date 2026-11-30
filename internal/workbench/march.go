package workbench

import "math"

func march(v volume, r ray, clip float64, consume func(float64, float64, float64) bool) {
	start, end := r.inside(clip)
	if start >= end {
		return
	}
	count := int(math.Ceil((end - start) / v.step()))
	dt := (end - start) / float64(count)
	for i := 0; i < count; i++ {
		t := start + (float64(i)+.5)*dt
		if !consume(t, v.interpolate(r.origin.plus(r.dir.scale(t))), dt) {
			break
		}
	}
}
