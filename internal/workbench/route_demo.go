package workbench

// demoRoute 给出一条位于低密区、转角平缓的可通行示例。
// 可行性由测试 TestDemoRouteFeasible 守护；调整点位时需同步该测试。
func demoRoute() routeRequest {
	const n = 38
	data := make([]byte, 0, n*n*n)
	for z := 0; z < n; z++ {
		for y := 0; y < n; y++ {
			for x := 0; x < n; x++ {
				data = append(data, phantom(float64(x)/(n-1), float64(y)/(n-1), float64(z)/(n-1)))
			}
		}
	}
	return routeRequest{
		Size:      [3]int{n, n, n},
		Voxels:    data,
		Points:    [][3]float64{{.18, .20, .12}, {.32, .18, .12}, {.50, .20, .12}, {.68, .22, .12}, {.82, .25, .14}},
		Edges:     [][2]int{{0, 1}, {1, 2}, {2, 3}, {3, 4}},
		Entry:     [3]float64{.08, .16, .12},
		Exit:      [3]float64{.92, .30, .16},
		Radius:    .03,
		Threshold: 110,
		MaxTurn:   120,
		Mode:      "composite",
		Palette: []Stop{
			{0, [3]float64{0, 0, 0}, 0},
			{.18, [3]float64{.13, .4, .58}, .02},
			{.45, [3]float64{.28, .72, .88}, .52},
			{.75, [3]float64{1, .56, .22}, .9},
			{1, [3]float64{1, .92, .72}, 1},
		},
		Density:    12,
		Clip:       .83,
		Resolution: 160,
	}
}
