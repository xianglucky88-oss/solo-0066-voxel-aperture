package workbench

func demo() request {
	const n = 38
	data := make([]byte, 0, n*n*n)
	for z := 0; z < n; z++ {
		for y := 0; y < n; y++ {
			for x := 0; x < n; x++ {
				data = append(data, phantom(float64(x)/(n-1), float64(y)/(n-1), float64(z)/(n-1)))
			}
		}
	}
	return request{
		Size: [3]int{n, n, n}, Voxels: data,
		Palette:    []Stop{{0, [3]float64{0, 0, 0}, 0}, {.18, [3]float64{.13, .4, .58}, .02}, {.45, [3]float64{.28, .72, .88}, .52}, {.75, [3]float64{1, .56, .22}, .9}, {1, [3]float64{1, .92, .72}, 1}},
		Mode:       "composite",
		Yaw:        28,
		Pitch:      17,
		Clip:       .83,
		Resolution: 176,
		Density:    12,
		Probe:      [2]float64{.5, .5},
		Ballast:    demoBallast(),
	}
}

// demoBallast trims the phantom at the half-height waterline. The slots sit
// in solid pockets of the phantom; the weights are explicit masses.
func demoBallast() *Ballast {
	return &Ballast{
		Waterline:   .6,
		Tilt:        15,
		Tolerance:   .012,
		MinRighting: .004,
		Slots: []Slot{
			{.3289, .3553, .2763}, {.3289, .6974, .2763},
			{.6184, .3553, .2763}, {.6184, .6974, .2763},
			{.3289, .3553, .5395}, {.3289, .6974, .5395},
			{.6184, .3553, .5395}, {.6184, .6974, .5395},
			{.4079, .5395, .2763}, {.5395, .5395, .2763},
		},
		Weights: []Weight{{.04}, {.06}, {.08}, {.10}, {.12}, {.14}, {.16}, {.18}, {.20}, {.22}},
	}
}
