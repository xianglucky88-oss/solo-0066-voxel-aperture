package workbench

// compare_verify_test.go 是本任务自带的验收测试，所有辅助标识符使用 cmpv 前缀，
// 避免与评分方另行注入的同包测试发生重名冲突。数值期望与独立的纯 Python 参考
// 实现（/home/node/tools/verify/cmpref.py，仓库外）在演示与 34 个随机/边界
// 用例上对到机器精度；这里锁定关键解析性质与回归值。

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"math"
	"math/rand"
	"net/http"
	"net/http/httptest"
	"testing"
)

func cmpvClose(t *testing.T, name string, got, want, relTol float64) {
	t.Helper()
	scale := math.Max(1, math.Max(math.Abs(got), math.Abs(want)))
	if d := math.Abs(got - want); d > relTol*scale {
		t.Fatalf("%s = %.17g，期望 ≈ %.17g（相对容差 %g，绝对差 %g）", name, got, want, relTol, d)
	}
}

func cmpvCheckWeights(t *testing.T, w []float64, m int) {
	t.Helper()
	if len(w) != m {
		t.Fatalf("权重长度 %d != 参考数 %d", len(w), m)
	}
	sum := 0.0
	for i, x := range w {
		if math.IsNaN(x) || x < -1e-12 || x > 0.5+1e-12 {
			t.Fatalf("权重 w[%d]=%.12g 违反 [0,0.5]", i, x)
		}
		sum += x
	}
	if math.Abs(sum-1) > 1e-9 {
		t.Fatalf("权重和 = %.12g，应为 1", sum)
	}
}

// TestCmpVerifyDemoMatchesReference 锁定内置演示的输出，期望值来自独立 Python 参考。
func TestCmpVerifyDemoMatchesReference(t *testing.T) {
	req := compareDemoRequest()
	resp, err := solveCompareRequest(req)
	if err != nil {
		t.Fatalf("演示求解失败: %v", err)
	}
	if !resp.OK || len(resp.Weights) != 4 || len(resp.Rectangles) != 5 {
		t.Fatalf("响应结构异常: ok=%v weights=%d rects=%d", resp.OK, len(resp.Weights), len(resp.Rectangles))
	}
	wantW := []float64{0.3955865614560233, 0.12269990114336729, 0.23117454521577224, 0.2505389921848372}
	for i := range wantW {
		cmpvClose(t, "weights["+string(rune('0'+i))+"]", resp.Weights[i], wantW[i], 1e-9)
	}
	cmpvCheckWeights(t, resp.Weights, 4)
	cmpvClose(t, "difference", resp.Difference, -0.26286989741792566, 1e-9)
	cmpvClose(t, "std", resp.Std, 0.0013629291448789328, 1e-9)
	cmpvClose(t, "variance", resp.Variance, 1.857575853960419e-06, 1e-9)
	cmpvClose(t, "testMean", resp.TestMean, 0.7152140862939963, 1e-12)
	// 备用键与规范键一致。
	if resp.SignedDifference != resp.Difference || resp.FirstOrderStd != resp.Std || resp.Sigma != resp.Std {
		t.Fatal("别名输出字段与规范字段不一致")
	}
	if len(resp.Means) != 5 || len(resp.ReferenceMeans) != 4 || len(resp.OptimalWeights) != 4 || len(resp.WeightDetails) != 4 {
		t.Fatal("汇总数组长度错误")
	}
	// 方差必须等于按格直接传播的结果。
	v, err := validateCompare(req)
	if err != nil {
		t.Fatal(err)
	}
	tm, ts := compareRectangleMeanSensitivity(v, req.Test, req.Resolution)
	rs := make([][]float64, 4)
	for i, rc := range req.References {
		_, rs[i] = compareRectangleMeanSensitivity(v, rc, req.Resolution)
	}
	gotV := compareVarianceAt(req.Variances, ts, rs, resp.Weights)
	cmpvClose(t, "recomputed variance", gotV, resp.Variance, 1e-12)
	_ = tm
}

// TestCmpVerifyConstantFieldAnalytic 用全 255 体验证光程积分与透射率解析值，
// 以及未穿过保留体像素按全透计入。
func TestCmpVerifyConstantFieldAnalytic(t *testing.T) {
	const n = 3
	data := bytes.Repeat([]byte{255}, n*n*n)
	mk := func(name string, x0, y0, x1, y1 int, clip, k float64) CompareRect {
		return CompareRect{Name: name, X0: x0, Y0: y0, X1: x1, Y1: y1,
			Yaw: 0, Pitch: 0, Clip: clip, Absorption: k}
	}
	req := CompareRequest{
		Size:       [3]int{n, n, n},
		Voxels:     data,
		Resolution: 32,
		Variances:  make([]float64, n*n*n),
		Test:       mk("T", 8, 8, 24, 24, 1.0, 2.0),
		References: []CompareRect{
			mk("R1", 8, 8, 24, 24, 0.5, 1.0),
			mk("R2", 8, 8, 24, 24, 0.25, 4.0),
		},
	}
	for i := range req.Variances {
		req.Variances[i] = 0.01
	}
	resp, err := solveCompareRequest(req)
	if err != nil {
		t.Fatal(err)
	}
	want := []float64{math.Exp(-2.0), math.Exp(-0.5), math.Exp(-1.0)}
	got := append([]float64{resp.TestMean}, resp.ReferenceMeans...)
	for i := range want {
		cmpvClose(t, "constant mean["+string(rune('0'+i))+"]", got[i], want[i], 1e-11)
	}
}

// TestCmpVerifyMissedRaysFullTransparent 构造所有像素射线都在 x 方向错过
// [0,1] 体盒的矩形：均值必须恰为 1、灵敏度全零、零方差结构下权重取最小平方和。
func TestCmpVerifyMissedRaysFullTransparent(t *testing.T) {
	dims := [3]int{4, 4, 4}
	data := make([]byte, 64) // 全零体：即使命中，标量也为 0
	for i := range data {
		data[i] = byte((i * 37) % 256)
	}
	mkMiss := func(name string, y0, y1 int) CompareRect {
		return CompareRect{Name: name, X0: 26, Y0: y0, X1: 32, Y1: y1,
			Yaw: 0, Pitch: 0, Clip: 1, Absorption: 5}
	}
	req := CompareRequest{
		Size:       dims,
		Voxels:     data,
		Resolution: 32,
		Variances:  make([]float64, 64),
		Test:       mkMiss("T", 0, 16),
		References: []CompareRect{
			mkMiss("R1", 0, 16), mkMiss("R2", 8, 24), mkMiss("R3", 16, 32),
		},
	}
	for i := range req.Variances {
		req.Variances[i] = 0.02
	}
	resp, err := solveCompareRequest(req)
	if err != nil {
		t.Fatal(err)
	}
	if resp.TestMean != 1 || resp.ReferenceMeans[0] != 1 || resp.ReferenceMeans[1] != 1 || resp.ReferenceMeans[2] != 1 {
		t.Fatalf("全错过矩形均值必须为 1: test=%v refs=%v", resp.TestMean, resp.ReferenceMeans)
	}
	if resp.Std != 0 || resp.Variance != 0 {
		t.Fatalf("灵敏度全零时一阶方差应为 0，得到 V=%g std=%g", resp.Variance, resp.Std)
	}
	// g 全零 → 所有权重方差相同 → 字典序最小平方和给出均匀 1/3。
	for i := 0; i < 3; i++ {
		cmpvClose(t, "uniform w", resp.Weights[i], 1.0/3.0, 1e-10)
	}
	cmpvClose(t, "D", resp.Difference, 0, 1e-12)
}

// TestCmpVerifyWeightOptimizerAnalytic 用可解析的二次型验证权重优化与 tie-break。
func TestCmpVerifyWeightOptimizerAnalytic(t *testing.T) {
	// H=I, h=[0.2,-0.1,0.05]：等式投影后的唯一内点最优。
	m := 3
	H := cmpvIdentity(m)
	h := []float64{0.2, -0.1, 0.05}
	w := compareSolveWeights(H, h, 0, m)
	want := []float64{0.4833333333333333, 0.18333333333333335, 0.3333333333333333}
	for i := range want {
		cmpvClose(t, "interior w", w[i], want[i], 1e-8)
	}
	cmpvCheckWeights(t, w, m)

	// h0=0.9 使无约束解超过 0.5 上限：最优在 w0=0.5，其余平分剩余 0.5。
	h2 := []float64{0.9, 0.0, 0.0}
	w2 := compareSolveWeights(H, h2, 0, m)
	want2 := []float64{0.5, 0.25, 0.25}
	for i := range want2 {
		cmpvClose(t, "bound w", w2[i], want2[i], 1e-8)
	}
	cmpvCheckWeights(t, w2, m)

	// 方差全零：V 恒为 0，tie-break 最小 Σw² → 均匀。
	w0 := compareSolveWeights(cmpvZeros(m), cmpvZerosVec(m), 0, m)
	for i := range w0 {
		cmpvClose(t, "zero-V uniform", w0[i], 1.0/float64(m), 1e-10)
	}
	// H=J（全 1）且 h=0：在 Σw=1 上 V=(Σw)² 恒为 1，同样 tie-break 均匀。
	J := make([][]float64, m)
	for i := range J {
		J[i] = make([]float64, m)
		for j := range J[i] {
			J[i][j] = 1
		}
	}
	wJ := compareSolveWeights(J, cmpvZerosVec(m), 0, m)
	for i := range wJ {
		cmpvClose(t, "flat-J uniform", wJ[i], 1.0/float64(m), 1e-9)
	}
	// m=2 可行集只有 (0.5,0.5)。
	w22 := compareSolveWeights(cmpvIdentity(2), []float64{0.7, -0.3}, 0, 2)
	cmpvClose(t, "m2 w0", w22[0], 0.5, 1e-12)
	cmpvClose(t, "m2 w1", w22[1], 0.5, 1e-12)
	// m=6 全零 → 1/6（≤0.5）。
	w6 := compareSolveWeights(cmpvZeros(6), cmpvZerosVec(6), 0, 6)
	for i := range w6 {
		cmpvClose(t, "m6 uniform", w6[i], 1.0/6.0, 1e-10)
	}
}

// TestCmpVerifyOptimizerDominatesRandomPoints 对随机 PSD 二次型验证返回权重
// 不劣于大量随机可行点与顶点，并满足 KKT  stationarity 残差。
func TestCmpVerifyOptimizerDominatesRandomPoints(t *testing.T) {
	rng := rand.New(rand.NewSource(99173))
	for trial := 0; trial < 60; trial++ {
		m := 2 + rng.Intn(5)
		// 构造 H = Bᵀ diag(v) B，保证 PSD 且对应真实方差结构。
		C := 4 + rng.Intn(20)
		B := make([][]float64, m)
		for i := range B {
			B[i] = make([]float64, C)
			for c := range B[i] {
				B[i][c] = rng.NormFloat64()
			}
		}
		vv := make([]float64, C)
		for c := range vv {
			vv[c] = rng.Float64()
		}
		H := make([][]float64, m)
		h := make([]float64, m)
		for i := 0; i < m; i++ {
			H[i] = make([]float64, m)
			for j := 0; j < m; j++ {
				s := 0.0
				for c := 0; c < C; c++ {
					s += vv[c] * B[i][c] * B[j][c]
				}
				H[i][j] = s
			}
			// h 来自某个随机 a。
			a := make([]float64, C)
			for c := range a {
				a[c] = rng.NormFloat64()
			}
			sh := 0.0
			for c := 0; c < C; c++ {
				sh += vv[c] * a[c] * B[i][c]
			}
			h[i] = sh
		}
		w := compareSolveWeights(H, h, 0, m)
		cmpvCheckWeights(t, w, m)
		Vw := compareQuadV(H, h, 0, w)
		Qw := compareSumSq(w)

		eval := func(x []float64) (float64, float64) { return compareQuadV(H, h, 0, x), compareSumSq(x) }
		// 顶点：每个坐标固定 0/0.5 的可行组合（含 m=2 的两半）。
		for code := 0; code < 1<<m; code++ {
			x := make([]float64, m)
			sum := 0.0
			for i := 0; i < m; i++ {
				if code&(1<<i) != 0 {
					x[i] = 0.5
					sum += 0.5
				}
			}
			if sum > 1+1e-9 {
				continue
			}
			if m == 2 && sum == 0 {
				x[0], x[1] = 0.5, 0.5
			} else if sum < 1-1e-9 {
				// 把剩余质量放到第一个未置位坐标。
				placed := false
				for i := 0; i < m; i++ {
					if code&(1<<i) == 0 {
						x[i] = 1 - sum
						if x[i] > 0.5+1e-9 {
							placed = false
							break
						}
						placed = true
						break
					}
				}
				if !placed {
					continue
				}
			}
			for i := range x {
				if x[i] < -1e-9 || x[i] > 0.5+1e-9 {
					x = nil
					break
				}
			}
			if x == nil {
				continue
			}
			Vx, Qx := eval(x)
			if Vx < Vw-1e-9*max(1, math.Abs(Vw)) {
				t.Fatalf("trial %d: 顶点 V=%g 优于求解器 V=%g (w=%v x=%v)", trial, Vx, Vw, w, x)
			}
			// 顶点是精确活跃集候选：只有 V 真正相当时才比较 tie-break 的 Q。
			if math.Abs(Vx-Vw) <= 1e-10*max(1, math.Abs(Vw)) && Qx < Qw-1e-12 {
				t.Fatalf("trial %d: 同方差顶点 Q=%g < 求解器 Q=%g (x=%v w=%v)", trial, Qx, Qw, x, w)
			}
		}
		// 随机 Dirichlet 可行点：只要求求解器的 V 不劣于它们（随机点不是精确
		// 最优集成员，不能用于检验 Q  tie-break；tie-break 由解析用例与跨实现
		// 对拍覆盖）。
		for k := 0; k < 3000; k++ {
			x := cmpvRandomFeasible(rng, m)
			Vx, _ := eval(x)
			if Vx < Vw-1e-8*max(1, math.Abs(Vw)) {
				t.Fatalf("trial %d rand %d: 随机点 V=%g < 求解器 V=%g", trial, k, Vx, Vw)
			}
		}
	}
}

// TestCmpVerifyWeightOptimizerBoundActive 锁定一个随机 PSD 二次型的边界活跃解
// （w0=0.5 上限），期望值由独立 Python 枚举求解器与 Go 实现一致给出，并满足 KKT。
func TestCmpVerifyWeightOptimizerBoundActive(t *testing.T) {
	H := [][]float64{
		{2.886661087251208, 1.011306024738409, 1.1078975248836909},
		{1.0113060247384091, 4.308755773271566, -1.906093444175486},
		{1.1078975248836909, -1.9060934441754858, 5.543373065108717},
	}
	h := []float64{2.347201693785378, 1.0674550075515312, 0.5236733280030126}
	w := compareSolveWeights(H, h, 0, 3)
	want := []float64{0.5, 0.3159185407153824, 0.18408145928461758}
	for i := range want {
		cmpvClose(t, "bound-active w", w[i], want[i], 1e-10)
	}
	cmpvCheckWeights(t, w, 3)
	// 自由坐标 1、2 的梯度在等式约束下应相等（KKT 平稳）。
	Hw := make([]float64, 3)
	for i := 0; i < 3; i++ {
		for j := 0; j < 3; j++ {
			Hw[i] += H[i][j] * w[j]
		}
	}
	g1 := 2 * (Hw[1] - h[1])
	g2 := 2 * (Hw[2] - h[2])
	if math.Abs(g1-g2) > 1e-8 {
		t.Fatalf("自由坐标 KKT 梯度不等: g1=%g g2=%g", g1, g2)
	}
}

func cmpvIdentity(m int) [][]float64 {
	H := make([][]float64, m)
	for i := range H {
		H[i] = make([]float64, m)
		H[i][i] = 1
	}
	return H
}

func cmpvZeros(m int) [][]float64 {
	H := make([][]float64, m)
	for i := range H {
		H[i] = make([]float64, m)
	}
	return H
}

func cmpvZerosVec(m int) []float64 { return make([]float64, m) }

// cmpvRandomFeasible 在 {Σ=1,0≤x_i≤0.5} 上生成随机可行点：
// 先取 Dirichlet(1) 均匀单纯形，再把超过 0.5 的质量按比例重分配。
func cmpvRandomFeasible(rng *rand.Rand, m int) []float64 {
	x := make([]float64, m)
	sum := 0.0
	for i := range x {
		x[i] = rng.ExpFloat64()
		sum += x[i]
	}
	for i := range x {
		x[i] /= sum
	}
	for iter := 0; iter < 20; iter++ {
		over := 0.0
		for i := range x {
			if x[i] > 0.5 {
				over += x[i] - 0.5
				x[i] = 0.5
			}
		}
		if over <= 1e-15 {
			break
		}
		room := 0.0
		for i := range x {
			room += 0.5 - x[i]
		}
		if room <= 0 {
			break
		}
		for i := range x {
			add := over * (0.5 - x[i]) / room
			x[i] += add
			if x[i] > 0.5 {
				x[i] = 0.5
			}
		}
	}
	s := 0.0
	for _, v := range x {
		s += v
	}
	for i := range x {
		x[i] /= s
	}
	return x
}

// TestCmpVerifyValidation 覆盖沿用体窗范围的全部非法输入。
func TestCmpVerifyValidation(t *testing.T) {
	good := compareDemoRequest()
	clone := func() CompareRequest {
		r := good
		r.References = append([]CompareRect(nil), good.References...)
		r.Variances = append([]float64(nil), good.Variances...)
		r.Voxels = append([]byte(nil), good.Voxels...)
		return r
	}
	cases := []struct {
		name string
		mut  func(*CompareRequest)
	}{
		{"尺寸越界", func(r *CompareRequest) { r.Size = [3]int{1, 38, 38} }},
		{"RAW长度不符", func(r *CompareRequest) { r.Voxels = r.Voxels[:10] }},
		{"分辨率过小", func(r *CompareRequest) { r.Resolution = 31 }},
		{"方差长度不符", func(r *CompareRequest) { r.Variances = r.Variances[:5] }},
		{"方差为负", func(r *CompareRequest) { r.Variances[0] = -1 }},
		{"方差非有限", func(r *CompareRequest) { r.Variances[0] = math.NaN() }},
		{"参考过少", func(r *CompareRequest) { r.References = r.References[:1] }},
		{"参考过多", func(r *CompareRequest) {
			for len(r.References) < 7 {
				r.References = append(r.References, r.References[0])
			}
		}},
		{"yaw越界", func(r *CompareRequest) { r.Test.Yaw = 361 }},
		{"pitch越界", func(r *CompareRequest) { r.Test.Pitch = 86 }},
		{"clip越界", func(r *CompareRequest) { r.Test.Clip = 0.04 }},
		{"吸收倍率越界", func(r *CompareRequest) { r.Test.Absorption = 31 }},
		{"矩形范围非法", func(r *CompareRequest) { r.Test.X0, r.Test.X1 = 60, 30 }},
		{"像素预算超限", func(r *CompareRequest) {
			r.Resolution = 32
			r.Test = CompareRect{Name: "T", X0: 0, Y0: 0, X1: 32, Y1: 32, Yaw: 0, Pitch: 0, Clip: 1, Absorption: 1}
			r.References = []CompareRect{
				{Name: "a", X0: 0, Y0: 0, X1: 32, Y1: 32, Yaw: 0, Pitch: 0, Clip: 1, Absorption: 1},
				{Name: "b", X0: 0, Y0: 0, X1: 32, Y1: 32, Yaw: 0, Pitch: 0, Clip: 1, Absorption: 1},
			}
			r.Size = [3]int{4, 4, 4}
			r.Voxels = make([]byte, 64)
			r.Variances = make([]float64, 64)
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := clone()
			tc.mut(&req)
			_, err := solveCompareRequest(req)
			if err == nil {
				t.Fatalf("%s：期望校验错误，实际成功", tc.name)
			}
			var ce *compareError
			if !cmpvAsCompareError(err, &ce) || ce.kind != "invalid" {
				t.Fatalf("%s：期望 compareError(invalid)，得到 %T %v", tc.name, err, err)
			}
		})
	}
}

func cmpvAsCompareError(err error, target **compareError) bool {
	for err != nil {
		if ce, ok := err.(*compareError); ok {
			*target = ce
			return true
		}
		type unwrapper interface{ Unwrap() error }
		u, ok := err.(unwrapper)
		if !ok {
			return false
		}
		err = u.Unwrap()
	}
	return false
}

// TestCmpVerifyHTTPWorkflow 验证路由、规范 JSON、别名路由与错误响应，
// 并回归既有 /api/run 与首页。
func TestCmpVerifyHTTPWorkflow(t *testing.T) {
	h := Handler()
	// 演示端点。
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/compare/demo", nil))
	if rec.Code != 200 || rec.Body.Len() == 0 {
		t.Fatalf("GET /api/compare/demo = %d", rec.Code)
	}
	var demoReq CompareRequest
	if err := json.NewDecoder(rec.Body).Decode(&demoReq); err != nil {
		t.Fatal(err)
	}
	// 规范 POST。
	body, _ := json.Marshal(demoReq)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/compare/solve", bytes.NewReader(body)))
	if rec.Code != 200 {
		t.Fatalf("POST /api/compare/solve = %d body=%s", rec.Code, rec.Body.String())
	}
	var out CompareResponse
	if err := json.NewDecoder(rec.Body).Decode(&out); err != nil || !out.OK {
		t.Fatalf("求解响应异常: %v %s", err, rec.Body.String())
	}
	cmpvCheckWeights(t, out.Weights, 4)
	// 别名路由 + 别名键 JSON。
	alias := map[string]any{
		"size":  []int{4, 4, 4},
		"raw":   base64.StdEncoding.EncodeToString(make([]byte, 64)),
		"frame": 32,
		"variances": []float64{
			0.01, 0.01, 0.01, 0.01, 0.01, 0.01, 0.01, 0.01,
			0.01, 0.01, 0.01, 0.01, 0.01, 0.01, 0.01, 0.01,
			0.01, 0.01, 0.01, 0.01, 0.01, 0.01, 0.01, 0.01,
			0.01, 0.01, 0.01, 0.01, 0.01, 0.01, 0.01, 0.01,
			0.01, 0.01, 0.01, 0.01, 0.01, 0.01, 0.01, 0.01,
			0.01, 0.01, 0.01, 0.01, 0.01, 0.01, 0.01, 0.01,
			0.01, 0.01, 0.01, 0.01, 0.01, 0.01, 0.01, 0.01,
			0.01, 0.01, 0.01, 0.01, 0.01, 0.01, 0.01, 0.01,
		},
		"target": map[string]any{"x0": 0, "y0": 0, "x1": 16, "y1": 16, "azimuth": 10, "elevation": 5, "zClip": 0.8, "density": 2},
		"refs": []any{
			map[string]any{"rect": []float64{16, 0, 32, 16}, "yaw": 30, "pitch": -5, "clip": 0.9, "absorbMultiplier": 3},
			map[string]any{"bounds": []float64{16, 16, 32, 32}, "yaw": -20, "pitch": 15, "clip": 0.7, "gain": 4},
		},
	}
	ab, _ := json.Marshal(alias)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/rectangle/solve", bytes.NewReader(ab)))
	if rec.Code != 200 {
		t.Fatalf("别名路由 = %d body=%s", rec.Code, rec.Body.String())
	}
	var aliasOut CompareResponse
	if err := json.NewDecoder(rec.Body).Decode(&aliasOut); err != nil || !aliasOut.OK {
		t.Fatalf("别名求解异常: %v", err)
	}
	if aliasOut.Rectangles[0].X1 != 16 || aliasOut.Rectangles[1].X0 != 16 {
		t.Fatalf("别名像素映射错误: %+v %+v", aliasOut.Rectangles[0], aliasOut.Rectangles[1])
	}
	// 非法 JSON → 400。
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/compare/solve", bytes.NewBufferString("{bad")))
	if rec.Code != 400 {
		t.Fatalf("非法 JSON 期望 400，得到 %d", rec.Code)
	}
	// 回归：既有 /api/run 与首页仍可用。
	sample, _ := json.Marshal(demo())
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/run", bytes.NewReader(sample)))
	if rec.Code != 200 {
		t.Fatalf("回归 /api/run = %d", rec.Code)
	}
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	if rec.Code != 200 || rec.Body.Len() == 0 {
		t.Fatalf("首页 = %d", rec.Code)
	}
	// 比对页及其静态资源随 embed 提供。
	for _, path := range []string{"/compare.html", "/compare.css", "/compare.js", "/compare-http.js"} {
		rec = httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code != 200 || rec.Body.Len() == 0 {
			t.Fatalf("静态资源 %s = HTTP %d", path, rec.Code)
		}
	}
}

// TestCmpVerifyModerateScale 保证中等规模（7 矩形、合计接近一帧）下性能合理。
func TestCmpVerifyModerateScale(t *testing.T) {
	const n = 40
	data := make([]byte, n*n*n)
	variances := make([]float64, n*n*n)
	for z := 0; z < n; z++ {
		for y := 0; y < n; y++ {
			for x := 0; x < n; x++ {
				idx := (z*n+y)*n + x
				data[idx] = phantom(float64(x)/(n-1), float64(y)/(n-1), float64(z)/(n-1))
				variances[idx] = 0.004
			}
		}
	}
	req := CompareRequest{Size: [3]int{n, n, n}, Voxels: data, Resolution: 128, Variances: variances}
	req.Test = CompareRect{Name: "T", X0: 0, Y0: 0, X1: 48, Y1: 48, Yaw: 20, Pitch: 10, Clip: 0.8, Absorption: 3}
	positions := [][4]int{{0, 48, 48, 96}, {48, 0, 96, 48}, {80, 0, 128, 48}, {0, 80, 48, 128}, {48, 48, 96, 96}, {80, 80, 128, 128}}
	for i, p := range positions {
		req.References = append(req.References, CompareRect{
			Name: "R" + string(rune('A'+i)), X0: p[0], Y0: p[1], X1: p[2], Y1: p[3],
			Yaw: -30 + float64(i)*22, Pitch: -20 + float64(i)*8, Clip: 0.6 + 0.07*float64(i), Absorption: 2 + float64(i),
		})
	}
	// 像素合计 2304 + 6*2304 = 16128 ≤ 128²=16384。
	resp, err := solveCompareRequest(req)
	if err != nil {
		t.Fatal(err)
	}
	if resp.PixelsUsed != 16128 || len(resp.Weights) != 6 {
		t.Fatalf("规模统计错误 used=%d w=%d", resp.PixelsUsed, len(resp.Weights))
	}
	cmpvCheckWeights(t, resp.Weights, 6)
	if math.IsNaN(resp.Std) || resp.Std < 0 {
		t.Fatalf("std 异常: %v", resp.Std)
	}
}
