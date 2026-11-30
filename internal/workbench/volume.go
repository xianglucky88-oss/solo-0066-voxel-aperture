package workbench

type volume struct {
	x, y, z int
	data    []byte
}

func (v volume) at(x, y, z int) float64 { return float64(v.data[(z*v.y+y)*v.x+x]) / 255 }
func (v volume) step() float64          { return .75 / float64(max(v.x, v.y, v.z)-1) }
