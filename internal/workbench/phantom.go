package workbench

import "math"

func phantom(x, y, z float64) byte {
	a := math.Exp(-19 * ((x-.43)*(x-.43) + (y-.52)*(y-.52) + (z-.61)*(z-.61)))
	b := math.Exp(-102 * ((x-.67)*(x-.67) + (y-.55)*(y-.55) + (z-.58)*(z-.58)))
	c := math.Exp(-45 * ((x-.45)*(x-.45) + 2*(y-.32)*(y-.32) + (z-.28)*(z-.28)))
	return byte(math.Round(255 * min(1, .62*a+.65*b+.46*c)))
}
