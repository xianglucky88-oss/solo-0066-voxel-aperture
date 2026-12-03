package workbench

import "math"

// compareDemoRequest 返回 /api/compare/demo 的内置示例：
// 与 /api/demo 同一份 38³ phantom RAW，一个待测矩形 + 4 个参考矩形，
// 各自视角、Z 裁切与吸收倍率不同，像素合计 5920 ≤ 96²=9216。
// 每格的归一化误差方差为确定性的平滑场（有限非负，格间独立）。
func compareDemoRequest() CompareRequest {
	const n = 38
	data := make([]byte, 0, n*n*n)
	variances := make([]float64, n*n*n)
	for z := 0; z < n; z++ {
		zn := float64(z) / float64(n-1)
		for y := 0; y < n; y++ {
			yn := float64(y) / float64(n-1)
			for x := 0; x < n; x++ {
				xn := float64(x) / float64(n-1)
				data = append(data, phantom(xn, yn, zn))
				// 平滑、非负、有限的归一化标量误差方差场。
				pattern := 0.5 + 0.5*math.Sin(2.1*math.Pi*xn+0.7)*math.Cos(1.7*math.Pi*yn-0.3)*(0.35+0.65*zn)
				variances[(z*n+y)*n+x] = 0.0015 + 0.009*pattern
			}
		}
	}
	return CompareRequest{
		Size:       [3]int{n, n, n},
		Voxels:     data,
		Resolution: 96,
		Variances:  variances,
		Test: CompareRect{
			Name: "待测·中央窗口", X0: 30, Y0: 30, X1: 66, Y1: 66,
			Yaw: 28, Pitch: 17, Clip: 0.83, Absorption: 4.0,
		},
		References: []CompareRect{
			{Name: "参考 A·左上", X0: 10, Y0: 12, X1: 44, Y1: 46, Yaw: -24, Pitch: 10, Clip: 0.90, Absorption: 2.5},
			{Name: "参考 B·右上", X0: 52, Y0: 10, X1: 86, Y1: 44, Yaw: 64, Pitch: -12, Clip: 0.70, Absorption: 6.0},
			{Name: "参考 C·左下", X0: 12, Y0: 52, X1: 46, Y1: 86, Yaw: 150, Pitch: 25, Clip: 1.00, Absorption: 3.5},
			{Name: "参考 D·右下", X0: 54, Y0: 54, X1: 88, Y1: 88, Yaw: -70, Pitch: 40, Clip: 0.60, Absorption: 9.0},
		},
	}
}
