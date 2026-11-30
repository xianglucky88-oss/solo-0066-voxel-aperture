package workbench

func material(stops []Stop, x float64) (vec, float64) {
	for i := 1; i < len(stops); i++ {
		a, b := stops[i-1], stops[i]
		if x <= b.Value {
			t := (x - a.Value) / (b.Value - a.Value)
			return vec{lerp(a.Color[0], b.Color[0], t), lerp(a.Color[1], b.Color[1], t), lerp(a.Color[2], b.Color[2], t)}, lerp(a.Opacity, b.Opacity, t)
		}
	}
	return vec{}, 0
}
