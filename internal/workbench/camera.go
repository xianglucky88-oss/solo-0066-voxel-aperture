package workbench

import "math"

type camera struct{ origin, right, up, forward vec }

func look(yaw, pitch float64) camera {
	a, b := yaw*math.Pi/180, pitch*math.Pi/180
	forward := vec{-math.Cos(b) * math.Sin(a), -math.Sin(b), -math.Cos(b) * math.Cos(a)}
	right := forward.cross(vec{0, 1, 0}).unit()
	up := right.cross(forward)
	return camera{vec{.5, .5, .5}.plus(forward.scale(-2)), right, up, forward}
}
func (c camera) through(x, y float64) ray {
	return ray{c.origin.plus(c.right.scale((x - .5) * 1.8)).plus(c.up.scale((.5 - y) * 1.8)), c.forward}
}
