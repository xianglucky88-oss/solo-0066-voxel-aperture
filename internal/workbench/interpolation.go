package workbench

import "math"

func lerp(a, b, t float64) float64 { return a + (b-a)*t }
func axis(p float64, n int) (int, int, float64) {
	f := max(0, min(1, p)) * float64(n-1)
	a := int(math.Floor(f))
	return a, min(a+1, n-1), f - float64(a)
}
func (v volume) interpolate(p vec) float64 {
	x0, x1, u := axis(p.x, v.x)
	y0, y1, w := axis(p.y, v.y)
	z0, z1, t := axis(p.z, v.z)
	low := lerp(lerp(v.at(x0, y0, z0), v.at(x1, y0, z0), u), lerp(v.at(x0, y1, z0), v.at(x1, y1, z0), u), w)
	high := lerp(lerp(v.at(x0, y0, z1), v.at(x1, y0, z1), u), lerp(v.at(x0, y1, z1), v.at(x1, y1, z1), u), w)
	return lerp(low, high, t)
}
