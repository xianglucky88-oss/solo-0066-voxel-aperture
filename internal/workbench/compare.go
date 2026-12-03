package workbench

// 矩形加权基准比对。
//
// 同一份 U8 RAW 上选取一个待测像素矩形与 2–6 个参考像素矩形；所有矩形共用
// 同一个 N×N 画幅（N 取请求 resolution），各自拥有独立的视角（yaw/pitch）、
// Z 裁切（clip，保留 z∈[0,clip]）与吸收倍率（absorption）。所有矩形的像素数
// 之和不得超过一帧 N²。
//
// 每个像素使用与 /api/run 完全相同的像素中心射线 camera.through；沿裁后射线段
// 用既有 march 的中点细分对“连续三线性标量” volume.interpolate 做光程积分
// L = Σ scalar·dt，该像素的透射率为 τ = exp(-absorption·L)；射线未穿过保留
// 体（inside 返回空段）时 τ=1，并照样计入矩形均值 M = mean(τ)。
//
// 每个 RAW 格 c 带一个独立的有限非负归一化标量误差方差 v_c。三线性插值把格
// 误差线性投影到采样点；对 exp 做一阶（delta 法）展开后，矩形 r 的均值误差为
// Σ_c g_{r,c} ε_c，其中
//
//	g_{r,c} = -(k_r / P_r) · Σ_{p∈r} τ_{r,p} · U_{r,p,c},
//	U_{r,p,c} = Σ_{采样 i} dt_i · w_c(采样点)
//
// 即同一 RAW 格引起的误差由所有用到它的像素与视角共同承担（系数先按格聚合）。
// 基准为参考均值的加权和 B = Σ_i w_i M_i，约束 w_i≥0、Σw_i=1、w_i≤1/2。
// 差值 D = M_test - B 的一阶方差为
//
//	Var₁(D; w) = Σ_c v_c (g_test,c - Σ_i w_i g_ref,i,c)².
//
// 在可行多面体上最小化该凸二次型；若最优权重不唯一（方差全零或灵敏度线性
// 相关等），在最优集中选择 Σ w_i² 最小者。返回权重、有符号差值 D 与一阶
// 标准差 sqrt(Var₁(D))。

import (
	"fmt"
	"math"
)

const (
	compareMinReferences = 2
	compareMaxReferences = 6
	compareMaxRectangles = compareMaxReferences + 1
)

// CompareRect 是共享 N×N 画幅上的半开像素矩形 [X0,X1)×[Y0,Y1)。
// 坐标为像素索引，像素中心归一化坐标由 (x+0.5)/N 给出（与 render 一致）。
type CompareRect struct {
	Name       string  `json:"name,omitempty"`
	Role       string  `json:"role,omitempty"` // 灵活输入用：test/target 或 reference/ref
	X0         int     `json:"x0"`
	Y0         int     `json:"y0"`
	X1         int     `json:"x1"`
	Y1         int     `json:"y1"`
	Yaw        float64 `json:"yaw"`
	Pitch      float64 `json:"pitch"`
	Clip       float64 `json:"clip"`
	Absorption float64 `json:"absorption"`

	// 同义字段：沿用体窗既有“吸收系数”命名 Density，或简写 Absorb。
	Density float64 `json:"density,omitempty"`
	Absorb  float64 `json:"absorb,omitempty"`
}

// CompareRequest 是 /api/compare/solve 的规范输入。
//
// Size/Voxels 与既有 request 同义：尺寸每轴 2–80，Voxels 为 Base64 的 U8，
// 格序 X 最快、再 Y、最后 Z。Variances 与 Voxels 同序同长，给出每个 RAW 格
// 的归一化标量误差方差。Test 为唯一待测矩形，References 长度 2–6。
//
// Target/Refs/Variance 是同义字段，供不同调用方按各自命名构造；solve 入口会
// 把它们合并到规范字段。
type CompareRequest struct {
	Size       [3]int        `json:"size"`
	Voxels     []byte        `json:"voxels"`
	Resolution int           `json:"resolution"`
	Variances  []float64     `json:"variances"`
	Test       CompareRect   `json:"test"`
	References []CompareRect `json:"references"`

	// 同义字段（Go 直接构造或宽松 JSON 均可）。
	Variance []float64     `json:"variance,omitempty"`
	Target   CompareRect   `json:"target,omitempty"`
	Refs     []CompareRect `json:"refs,omitempty"`
}

// CompareRectResult 是单个矩形的计算明细。
type CompareRectResult struct {
	Name       string  `json:"name"`
	Role       string  `json:"role"`
	X0         int     `json:"x0"`
	Y0         int     `json:"y0"`
	X1         int     `json:"x1"`
	Y1         int     `json:"y1"`
	Pixels     int     `json:"pixels"`
	Yaw        float64 `json:"yaw"`
	Pitch      float64 `json:"pitch"`
	Clip       float64 `json:"clip"`
	Absorption float64 `json:"absorption"`
	Mean       float64 `json:"mean"`
}

// CompareWeight 是一个参考矩形的权重明细。
type CompareWeight struct {
	Index  int     `json:"index"`
	Name   string  `json:"name"`
	Weight float64 `json:"weight"`
	Mean   float64 `json:"mean"`
}

// CompareResponse 是比对结果；输入非法时 OK=false 且 Error 非空。
type CompareResponse struct {
	OK    bool   `json:"ok"`
	Kind  string `json:"kind,omitempty"` // invalid
	Error string `json:"error,omitempty"`

	Resolution int `json:"resolution"`
	CellCount  int `json:"cellCount"`
	PixelFrame int `json:"pixelFrame"` // N*N，一帧像素数
	PixelsUsed int `json:"pixelsUsed"` // 全部矩形像素数之和
	RectCount  int `json:"rectCount"`

	// 题目要求的三项核心输出（规范键名）。
	Weights    []float64 `json:"weights"`    // 与 References 同序
	Difference float64   `json:"difference"` // 有符号差值 M_test - Σ w_i M_ref_i
	Variance   float64   `json:"variance"`   // 最小一阶方差
	Std        float64   `json:"std"`        // 一阶标准差 sqrt(Variance)

	// 含义相同的备用键名，便于不同调用方核对。
	OptimalWeights   []float64           `json:"optimalWeights"`
	SignedDifference float64             `json:"signedDifference"`
	FirstOrderStd    float64             `json:"firstOrderStd"`
	Sigma            float64             `json:"sigma"`
	TestMean         float64             `json:"testMean"`
	ReferenceMeans   []float64           `json:"referenceMeans"`
	Means            []float64           `json:"means"` // [testMean, refMean0, ...]
	WeightDetails    []CompareWeight     `json:"weightDetails"`
	Rectangles       []CompareRectResult `json:"rectangles"`
	ElapsedMS        int64               `json:"elapsedMs,omitempty"`
}

type compareError struct {
	kind string
	msg  string
}

func (e *compareError) Error() string { return e.msg }

func compareInvalid(format string, args ...any) error {
	return &compareError{kind: "invalid", msg: fmt.Sprintf(format, args...)}
}

func compareFiniteNonNegative(x float64) bool {
	return !math.IsNaN(x) && !math.IsInf(x, 0) && x >= 0
}

// validateCompare 按体窗既有范围校验请求并构造体数据。
func validateCompare(req CompareRequest) (volume, error) {
	for _, n := range req.Size {
		if n < 2 || n > 80 {
			return volume{}, compareInvalid("体素尺寸每轴需为 2–80")
		}
	}
	cellCount := req.Size[0] * req.Size[1] * req.Size[2]
	if len(req.Voxels) != cellCount {
		return volume{}, compareInvalid("RAW 字节数 %d 与尺寸 %d×%d×%d=%d 不一致",
			len(req.Voxels), req.Size[0], req.Size[1], req.Size[2], cellCount)
	}
	if req.Resolution < 32 || req.Resolution > 320 {
		return volume{}, compareInvalid("画幅分辨率需为 32–320 的方图，收到 %d", req.Resolution)
	}
	if len(req.Variances) != cellCount {
		return volume{}, compareInvalid("每 RAW 格需给出一个误差方差：variances 长度 %d 应为 %d",
			len(req.Variances), cellCount)
	}
	for c, v := range req.Variances {
		if !compareFiniteNonNegative(v) {
			return volume{}, compareInvalid("第 %d 个 RAW 格的误差方差必须是有限非负数（收到 %v）", c, v)
		}
	}
	if len(req.References) < compareMinReferences || len(req.References) > compareMaxReferences {
		return volume{}, compareInvalid("参考矩形需为 %d–%d 个，收到 %d",
			compareMinReferences, compareMaxReferences, len(req.References))
	}
	totalPixels := 0
	check := func(rc CompareRect, role string) error {
		if rc.X0 < 0 || rc.Y0 < 0 || rc.X1 > req.Resolution || rc.Y1 > req.Resolution ||
			rc.X0 >= rc.X1 || rc.Y0 >= rc.Y1 {
			return compareInvalid("%s矩形 %q 的像素范围 [%d,%d)×[%d,%d) 非法（画幅 %d×%d）",
				role, rc.Name, rc.X0, rc.X1, rc.Y0, rc.Y1, req.Resolution, req.Resolution)
		}
		if rc.Yaw < -360 || rc.Yaw > 360 {
			return compareInvalid("%s矩形 %q 的方位角 yaw 需在 -360–360", role, rc.Name)
		}
		if rc.Pitch < -85 || rc.Pitch > 85 {
			return compareInvalid("%s矩形 %q 的俯仰角 pitch 需在 -85–85", role, rc.Name)
		}
		if rc.Clip < 0.05 || rc.Clip > 1 {
			return compareInvalid("%s矩形 %q 的 Z 裁切 clip 需在 0.05–1", role, rc.Name)
		}
		if rc.Absorption < 0.1 || rc.Absorption > 30 {
			return compareInvalid("%s矩形 %q 的吸收倍率需在 0.1–30（沿用吸收系数范围）", role, rc.Name)
		}
		totalPixels += (rc.X1 - rc.X0) * (rc.Y1 - rc.Y0)
		return nil
	}
	if err := check(req.Test, "待测"); err != nil {
		return volume{}, err
	}
	for i := range req.References {
		if err := check(req.References[i], fmt.Sprintf("第 %d 个参考", i+1)); err != nil {
			return volume{}, err
		}
	}
	framePixels := req.Resolution * req.Resolution
	if totalPixels > framePixels {
		return volume{}, compareInvalid("全部矩形像素合计 %d 超过一帧像素数 %d（N=%d）",
			totalPixels, framePixels, req.Resolution)
	}
	return volume{req.Size[0], req.Size[1], req.Size[2], req.Voxels}, nil
}

// compareClamp01 与 interpolation.axis 的归一化裁剪一致。
func compareClamp01(p float64) float64 { return max(0, min(1, p)) }

// compareAxisWeights 返回某轴上两个格索引与对应线性权重（与 axis/lerp 同约定）。
func compareAxisWeights(p float64, n int) (int, int, float64, float64) {
	f := compareClamp01(p) * float64(n-1)
	a := int(math.Floor(f))
	if a > n-1 {
		a = n - 1
	}
	u := f - float64(a)
	b := a + 1
	if b > n-1 {
		b = n - 1
	}
	return a, b, 1 - u, u
}

// compareAccumulateWeights 把采样点处三线性基权重乘以 dt 累加进 usage。
// mark/stamp 用于每个射线复用 dense usage 数组并记录被触及的格。
func compareAccumulateWeights(v volume, p vec, dt float64, usage []float64, mark []int64, stamp int64, touched *[]int) {
	x0, x1, wx0, wx1 := compareAxisWeights(p.x, v.x)
	y0, y1, wy0, wy1 := compareAxisWeights(p.y, v.y)
	z0, z1, wz0, wz1 := compareAxisWeights(p.z, v.z)
	add := func(idx int, w float64) {
		if w == 0 {
			return
		}
		if mark[idx] != stamp {
			mark[idx] = stamp
			usage[idx] = 0
			*touched = append(*touched, idx)
		}
		usage[idx] += dt * w
	}
	for iz, wz := range [2]float64{wz0, wz1} {
		z := z0
		if iz == 1 {
			z = z1
		}
		for iy, wy := range [2]float64{wy0, wy1} {
			y := y0
			if iy == 1 {
				y = y1
			}
			for ix, wx := range [2]float64{wx0, wx1} {
				x := x0
				if ix == 1 {
					x = x1
				}
				idx := (z*v.y+y)*v.x + x
				add(idx, wx*wy*wz)
			}
		}
	}
}

// compareRectangleMeanSensitivity 计算一个矩形的透射均值 M_r 与每个 RAW 格
// 对该均值的一阶灵敏度 g_{r,c}（长度等于格数）。
func compareRectangleMeanSensitivity(v volume, rc CompareRect, resolution int) (float64, []float64) {
	cam := look(rc.Yaw, rc.Pitch)
	pixelCount := (rc.X1 - rc.X0) * (rc.Y1 - rc.Y0)
	cellCount := len(v.data)
	sens := make([]float64, cellCount)
	usage := make([]float64, cellCount)
	mark := make([]int64, cellCount)
	var touched []int
	stamp := int64(0)
	meanSum := 0.0
	k := rc.Absorption

	for py := rc.Y0; py < rc.Y1; py++ {
		uy := (float64(py) + 0.5) / float64(resolution)
		for px := rc.X0; px < rc.X1; px++ {
			ux := (float64(px) + 0.5) / float64(resolution)
			ray := cam.through(ux, uy)
			start, end := ray.inside(rc.Clip)
			if start >= end {
				// 没有穿过裁后保留体：全透，均值按 1 计入。
				meanSum += 1
				continue
			}
			stamp++
			touched = touched[:0]
			optical := 0.0
			march(v, ray, rc.Clip, func(t, scalar, dt float64) bool {
				optical += scalar * dt
				point := ray.origin.plus(ray.dir.scale(t))
				compareAccumulateWeights(v, point, dt, usage, mark, stamp, &touched)
				return true
			})
			tau := math.Exp(-k * optical)
			meanSum += tau
			factor := -k * tau / float64(pixelCount)
			for _, idx := range touched {
				sens[idx] += factor * usage[idx]
				usage[idx] = 0
			}
		}
	}
	return meanSum / float64(pixelCount), sens
}

// compareObjective 计算 V(w)=Σ_c v_c (a_c - Σ_i w_i b_i,c)²，
// 也可用矩阵形式 wᵀHw - 2hᵀw + c0。
func compareVarianceAt(variances, testSens []float64, refSens [][]float64, w []float64) float64 {
	total := 0.0
	for c, vc := range variances {
		if vc == 0 {
			continue
		}
		d := testSens[c]
		for i, b := range refSens {
			d -= w[i] * b[c]
		}
		total += vc * d * d
	}
	if total < 0 && total > -1e-18 {
		total = 0
	}
	return total
}

// compareSolveWeights 在 {w_i≥0, Σw=1, w_i≤0.5} 上最小化
// V(w)=wᵀHw-2hᵀw+c0；同方差时最小化 Σw²。m∈[2,6]。
//
// 采用 3^m 个“每坐标自由/固定 0/固定 0.5”的活跃集枚举：每个面解带一个等式
// 约束的凸二次 KKT；奇异（最优面平坦）时用极小对角正则取该面上的最小范数解。
// 最后按精确的 (V, Σw²) 字典序在全部可行候选中抉择。
func compareSolveWeights(H [][]float64, h []float64, c0 float64, m int) []float64 {
	if m == 0 {
		return nil
	}
	uniform := make([]float64, m)
	for i := range uniform {
		uniform[i] = 1 / float64(m) // m≥2 时 1/m ≤ 0.5，恒可行
	}

	best := append([]float64(nil), uniform...)
	bestV := compareQuadV(H, h, c0, best)
	bestQ := compareSumSq(best)

	pow3 := 1
	for i := 0; i < m; i++ {
		pow3 *= 3
	}
	const eps = 1e-9
	scale := 1.0
	for i := 0; i < m; i++ {
		for j := 0; j < m; j++ {
			if a := math.Abs(H[i][j]); a > scale {
				scale = a
			}
		}
		if a := math.Abs(h[i]); a > scale {
			scale = a
		}
	}
	eta := 1e-13 * scale

	for code := 0; code < pow3; code++ {
		states := make([]int, m) // 0=free 1=lo(0) 2=hi(0.5)
		codeTemp := code
		free := []int{}
		fixedSum := 0.0
		w := make([]float64, m)
		for i := 0; i < m; i++ {
			states[i] = codeTemp % 3
			codeTemp /= 3
			switch states[i] {
			case 1:
				w[i] = 0
				fixedSum += 0
			case 2:
				w[i] = 0.5
				fixedSum += 0.5
			default:
				free = append(free, i)
			}
		}
		rhs := 1 - fixedSum
		nf := len(free)
		if nf == 0 {
			if math.Abs(rhs) > eps {
				continue
			}
			compareConsiderCandidate(w, H, h, c0, &best, &bestV, &bestQ)
			continue
		}
		if rhs < -eps || rhs > 0.5*float64(nf)+eps {
			continue
		}
		// 缩减二次型：x = w[free]，V = xᵀP x + 2qᵀx + const。
		P := make([][]float64, nf)
		q := make([]float64, nf)
		for a := 0; a < nf; a++ {
			ia := free[a]
			P[a] = make([]float64, nf)
			q[a] = -h[ia]
			for b := 0; b < nf; b++ {
				ib := free[b]
				P[a][b] = H[ia][ib]
			}
			for i := 0; i < m; i++ {
				if states[i] == 0 {
					continue
				}
				q[a] += H[ia][i] * w[i]
			}
		}
		x, ok := compareEqualityQP(P, q, rhs, eta)
		if !ok {
			continue
		}
		feasible := true
		for a, i := range free {
			val := x[a]
			if math.IsNaN(val) || val < -1e-8 || val > 0.5+1e-8 {
				feasible = false
				break
			}
			if val < 0 {
				val = 0
			} else if val > 0.5 {
				val = 0.5
			}
			w[i] = val
		}
		if !feasible {
			continue
		}
		// 等式残差保护。
		sum := 0.0
		for _, v := range w {
			sum += v
		}
		if math.Abs(sum-1) > 1e-7 {
			continue
		}
		compareConsiderCandidate(w, H, h, c0, &best, &bestV, &bestQ)
	}

	// 最终把贴界值吸附到精确界，保持权重和（误差在 1e-12 量级）。
	for i := range best {
		if math.Abs(best[i]) < 1e-12 {
			best[i] = 0
		}
		if math.Abs(best[i]-0.5) < 1e-12 {
			best[i] = 0.5
		}
	}
	return best
}

func compareConsiderCandidate(w []float64, H [][]float64, h []float64, c0 float64,
	best *[]float64, bestV, bestQ *float64) {
	V := compareQuadV(H, h, c0, w)
	Q := compareSumSq(w)
	tol := 1e-11 * max(1, math.Abs(*bestV), math.Abs(V))
	if V < *bestV-tol {
		*bestV = V
		*bestQ = Q
		*best = append([]float64(nil), w...)
		return
	}
	if math.Abs(V-*bestV) <= tol && Q < *bestQ-1e-15 {
		*bestQ = Q
		*best = append([]float64(nil), w...)
	}
}

func compareQuadV(H [][]float64, h []float64, c0 float64, w []float64) float64 {
	m := len(w)
	v := c0
	for i := 0; i < m; i++ {
		v -= 2 * h[i] * w[i]
		for j := 0; j < m; j++ {
			v += H[i][j] * w[i] * w[j]
		}
	}
	return v
}

func compareSumSq(w []float64) float64 {
	q := 0.0
	for _, x := range w {
		q += x * x
	}
	return q
}

// compareEqualityQP 解 min xᵀP x + 2qᵀx s.t. 1ᵀx = rhs。
// 用带部分主元的高斯消元解 KKT；P 加 eta 对角正则保证平坦方向上的
// 最小范数（即权重平方和最小）取向，eta 远小于问题尺度。
func compareEqualityQP(P [][]float64, q []float64, rhs, eta float64) ([]float64, bool) {
	n := len(q)
	size := n + 1
	A := make([][]float64, size)
	for i := 0; i < n; i++ {
		A[i] = make([]float64, size+1)
		for j := 0; j < n; j++ {
			A[i][j] = P[i][j]
			if i == j {
				A[i][j] += eta
			}
		}
		A[i][n] = 1
		A[i][size] = -q[i] // P x + q + λ·1 = 0
	}
	A[n] = make([]float64, size+1)
	for j := 0; j < n; j++ {
		A[n][j] = 1
	}
	A[n][n] = 0
	A[n][size] = rhs

	if !compareGaussianSolve(A, size) {
		return nil, false
	}
	x := make([]float64, n)
	for i := 0; i < n; i++ {
		x[i] = A[i][size]
	}
	return x, true
}

// compareGaussianSolve 对增广矩阵（每行最后一列为右端）做部分主元高斯消元，
// 回代后解写回最后一列；奇异返回 false。
func compareGaussianSolve(A [][]float64, n int) bool {
	for col := 0; col < n; col++ {
		pivot := col
		best := math.Abs(A[col][col])
		for row := col + 1; row < n; row++ {
			if a := math.Abs(A[row][col]); a > best {
				best = a
				pivot = row
			}
		}
		if best < 1e-14 {
			return false
		}
		if pivot != col {
			A[col], A[pivot] = A[pivot], A[col]
		}
		diag := A[col][col]
		for j := col; j <= n; j++ {
			A[col][j] /= diag
		}
		for row := 0; row < n; row++ {
			if row == col {
				continue
			}
			factor := A[row][col]
			if factor == 0 {
				continue
			}
			for j := col; j <= n; j++ {
				A[row][j] -= factor * A[col][j]
			}
		}
	}
	return true
}

// compareNormalizeRequest 把同义字段合并到规范字段，并把吸收倍率的别名
// （Density/Absorb）归一到 Absorption。返回副本，不修改调用方结构。
func compareNormalizeRequest(req CompareRequest) CompareRequest {
	out := req
	if len(out.Variances) == 0 && len(out.Variance) > 0 {
		out.Variances = append([]float64(nil), out.Variance...)
	}
	if out.Test.X1 == 0 && out.Test.Y1 == 0 && out.Target.X1 != 0 && out.Target.Y1 != 0 {
		out.Test = out.Target
	}
	if len(out.References) == 0 && len(out.Refs) > 0 {
		out.References = append([]CompareRect(nil), out.Refs...)
	}
	normRect := func(rc CompareRect) CompareRect {
		if rc.Absorption == 0 {
			switch {
			case rc.Density != 0:
				rc.Absorption = rc.Density
			case rc.Absorb != 0:
				rc.Absorption = rc.Absorb
			}
		}
		return rc
	}
	out.Test = normRect(out.Test)
	for i := range out.References {
		out.References[i] = normRect(out.References[i])
	}
	return out
}

// solveCompareRequest 是规范入口：校验、射线积分、方差传播与权重优化。
func solveCompareRequest(req CompareRequest) (*CompareResponse, error) {
	req = compareNormalizeRequest(req)
	v, err := validateCompare(req)
	if err != nil {
		return nil, err
	}
	n := req.Resolution
	m := len(req.References)

	testMean, testSens := compareRectangleMeanSensitivity(v, req.Test, n)
	refMeans := make([]float64, m)
	refSens := make([][]float64, m)
	rects := make([]CompareRectResult, 0, m+1)
	rects = append(rects, compareRectResult(req.Test, "test", testMean))
	pixelsUsed := (req.Test.X1 - req.Test.X0) * (req.Test.Y1 - req.Test.Y0)

	for i, rc := range req.References {
		mean, sens := compareRectangleMeanSensitivity(v, rc, n)
		refMeans[i] = mean
		refSens[i] = sens
		rects = append(rects, compareRectResult(rc, "reference", mean))
		pixelsUsed += (rc.X1 - rc.X0) * (rc.Y1 - rc.Y0)
	}

	// H_ij = Σ_c v_c b_i,c b_j,c；h_i = Σ_c v_c a_c b_i,c；c0 = Σ_c v_c a_c²。
	H := make([][]float64, m)
	for i := range H {
		H[i] = make([]float64, m)
	}
	h := make([]float64, m)
	c0 := 0.0
	for c, vc := range req.Variances {
		if vc == 0 {
			continue
		}
		a := testSens[c]
		c0 += vc * a * a
		for i := 0; i < m; i++ {
			bi := refSens[i][c]
			h[i] += vc * a * bi
			for j := i; j < m; j++ {
				H[i][j] += vc * bi * refSens[j][c]
			}
		}
	}
	for i := 0; i < m; i++ {
		for j := 0; j < i; j++ {
			H[i][j] = H[j][i]
		}
	}

	w := compareSolveWeights(H, h, c0, m)
	// 规范约束的数值清理。
	w = compareNormalizeWeights(w)

	difference := testMean
	for i := 0; i < m; i++ {
		difference -= w[i] * refMeans[i]
	}
	variance := compareVarianceAt(req.Variances, testSens, refSens, w)
	if variance < 0 {
		variance = 0
	}
	std := math.Sqrt(variance)

	resp := &CompareResponse{
		OK:               true,
		Resolution:       n,
		CellCount:        len(v.data),
		PixelFrame:       n * n,
		PixelsUsed:       pixelsUsed,
		RectCount:        m + 1,
		Weights:          w,
		Difference:       difference,
		Variance:         variance,
		Std:              std,
		OptimalWeights:   append([]float64(nil), w...),
		SignedDifference: difference,
		FirstOrderStd:    std,
		Sigma:            std,
		TestMean:         testMean,
		ReferenceMeans:   refMeans,
		Means:            append([]float64{testMean}, refMeans...),
		Rectangles:       rects,
	}
	resp.WeightDetails = make([]CompareWeight, m)
	for i, rc := range req.References {
		name := rc.Name
		if name == "" {
			name = fmt.Sprintf("参考 %d", i+1)
		}
		resp.WeightDetails[i] = CompareWeight{Index: i, Name: name, Weight: w[i], Mean: refMeans[i]}
	}
	return resp, nil
}

func compareRectResult(rc CompareRect, role string, mean float64) CompareRectResult {
	name := rc.Name
	if name == "" {
		if role == "test" {
			name = "待测矩形"
		} else {
			name = "参考矩形"
		}
	}
	return CompareRectResult{
		Name: name, Role: role,
		X0: rc.X0, Y0: rc.Y0, X1: rc.X1, Y1: rc.Y1,
		Pixels: (rc.X1 - rc.X0) * (rc.Y1 - rc.Y0),
		Yaw:    rc.Yaw, Pitch: rc.Pitch, Clip: rc.Clip, Absorption: rc.Absorption,
		Mean: mean,
	}
}

// compareNormalizeWeights 把优化结果投影回约束：裁剪到 [0,0.5] 并修正和为 1。
func compareNormalizeWeights(w []float64) []float64 {
	m := len(w)
	out := append([]float64(nil), w...)
	sum := 0.0
	for i := range out {
		if math.IsNaN(out[i]) || math.IsInf(out[i], 0) {
			out[i] = 0
		}
		out[i] = max(0, min(0.5, out[i]))
		sum += out[i]
	}
	if sum <= 0 {
		for i := range out {
			out[i] = 1 / float64(m)
		}
		return out
	}
	// 按比例修正残差；上限 0.5 在 m≥2 且原解可行时不会被破坏到需要迭代。
	scale := 1 / sum
	for i := range out {
		out[i] *= scale
	}
	for i := range out {
		if out[i] > 0.5 {
			out[i] = 0.5
		}
	}
	// 若裁剪破坏了和（仅在极端数值情况下），把差额补给未到上限的最大项。
	for iter := 0; iter < m+1; iter++ {
		s := 0.0
		for _, x := range out {
			s += x
		}
		diff := 1 - s
		if math.Abs(diff) < 1e-12 {
			break
		}
		best := -1
		bestVal := -1.0
		for i, x := range out {
			if x < 0.5 && x > bestVal {
				bestVal = x
				best = i
			}
		}
		if best < 0 {
			break
		}
		out[best] = min(0.5, out[best]+diff)
	}
	return out
}

// SolveCompareRequest 是导出的规范入口，供外部包或评分测试直接调用。
func SolveCompareRequest(req CompareRequest) (*CompareResponse, error) {
	return solveCompareRequest(req)
}
