package workbench

func projection(v volume, r ray, clip float64) vec {
	peak := -1.0
	march(v, r, clip, func(_, scalar, _ float64) bool { peak = max(peak, scalar); return true })
	if peak < 0 {
		return background
	}
	return vec{peak, peak, peak}
}
