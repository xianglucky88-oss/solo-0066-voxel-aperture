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
	return request{Size: [3]int{n, n, n}, Voxels: data, Palette: []Stop{{0, [3]float64{0, 0, 0}, 0}, {.18, [3]float64{.13, .4, .58}, .02}, {.45, [3]float64{.28, .72, .88}, .52}, {.75, [3]float64{1, .56, .22}, .9}, {1, [3]float64{1, .92, .72}, 1}}, Mode: "composite", Yaw: 28, Pitch: 17, Clip: .83, Resolution: 176, Density: 12, Probe: [2]float64{.5, .5}}
}
