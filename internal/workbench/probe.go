package workbench

type Sample struct {
	Distance float64 `json:"distance"`
	Value    float64 `json:"value"`
}

func probe(v volume, r ray, clip float64) []Sample {
	samples := []Sample{}
	march(v, r, clip, func(t, value, _ float64) bool { samples = append(samples, Sample{t, value}); return true })
	return samples
}
