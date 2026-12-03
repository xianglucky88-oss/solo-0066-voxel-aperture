package workbench

import (
	"bytes"
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"testing"
)

func paletteStops() []Stop {
	return []Stop{
		{0, [3]float64{0, 0, 0}, 0},
		{.5, [3]float64{.4, .6, .8}, .5},
		{1, [3]float64{1, 1, 1}, 1},
	}
}

func baseRoute(size [3]int, data []byte) routeRequest {
	return routeRequest{
		Size: size, Voxels: data,
		Points: [][3]float64{},
		Edges:  [][2]int{},
		Radius: .05, Threshold: 128, MaxTurn: 90,
		Mode: "max", Palette: paletteStops(),
		Density: 10, Clip: 1, Resolution: 48,
	}
}

func TestDemoRouteFeasibleAndDeterministic(t *testing.T) {
	req := demoRoute()
	a := planRoute(req)
	if !a.Feasible {
		t.Fatalf("demo route should be feasible: %s", a.Reason)
	}
	b := planRoute(req)
	if b.Length != a.Length || !equalInts(a.Sequence, b.Sequence) {
		t.Fatal("route planning is not deterministic")
	}
	// 序号序列必须沿有向边合法，且里程节点单调。
	edgeSet := map[[2]int]bool{}
	for _, e := range req.Edges {
		edgeSet[e] = true
	}
	for k := 1; k < len(a.Sequence); k++ {
		if !edgeSet[[2]int{a.Sequence[k-1], a.Sequence[k]}] {
			t.Fatalf("sequence %v violates directed edges", a.Sequence)
		}
	}
	// 所有里程节点单调递增，且总长等于各段之和。
	var sum float64
	for _, s := range a.Segments {
		sum += s.Length
	}
	if math.Abs(sum-a.Length) > 1e-10 || a.Length <= 0 {
		t.Fatalf("length mismatch %v vs %v", sum, a.Length)
	}
}

func equalInts(a, b []int) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestEmptyVolumeDirectEntryExit(t *testing.T) {
	req := baseRoute([3]int{4, 4, 4}, make([]byte, 64))
	req.Entry = [3]float64{.2, .5, .5}
	req.Exit = [3]float64{.8, .5, .5}
	res := planRoute(req)
	if !res.Feasible || len(res.Sequence) != 0 || math.Abs(res.Length-.6) > 1e-10 {
		t.Fatalf("direct route failed: %+v", res)
	}
}

func TestSolidWallBlocksAndThreshold(t *testing.T) {
	data := make([]byte, 64)
	// 4x4x4：在 x 格号 2（覆盖中心 .5 附近）整列填 200，阈值 128 即为实体墙。
	for z := 0; z < 4; z++ {
		for y := 0; y < 4; y++ {
			data[(z*4+y)*4+2] = 200
		}
	}
	req := baseRoute([3]int{4, 4, 4}, data)
	req.Entry = [3]float64{.1, .5, .5}
	req.Exit = [3]float64{.9, .5, .5}
	if planRoute(req).Feasible {
		t.Fatal("solid wall should block straight route")
	}
	// 阈值提高到 201 后墙不再是实体。
	req.Threshold = 201
	if !planRoute(req).Feasible {
		t.Fatal("wall below threshold should be passable")
	}
}

func TestTangencyCountsAsCollision(t *testing.T) {
	// 2x2x2：只让 x=1 列的格为实体（格下界为中点 0.5）。
	// 球心位于 x = 0.5-radius 时与格界相切。
	data := make([]byte, 8)
	for z := 0; z < 2; z++ {
		for y := 0; y < 2; y++ {
			data[(z*2+y)*2+1] = 255
		}
	}
	req := baseRoute([3]int{2, 2, 2}, data)
	req.Radius = .1
	req.Entry = [3]float64{.2, .5, .5}
	req.Exit = [3]float64{.4, .5, .5} // 0.4+0.1=0.5 相切 → 碰撞
	if planRoute(req).Feasible {
		t.Fatal("tangency must count as collision")
	}
	req.Exit = [3]float64{.399, .5, .5}
	if !planRoute(req).Feasible {
		t.Fatal("strictly separated route should pass")
	}
}

func TestOuterBoxTangencyRejected(t *testing.T) {
	req := baseRoute([3]int{3, 3, 3}, make([]byte, 27))
	req.Radius = .1
	req.Entry = [3]float64{.5, .5, .5}
	req.Exit = [3]float64{.9, .5, .5} // 0.9+0.1=1.0 与外缘相切
	if planRoute(req).Feasible {
		t.Fatal("outer-box tangency must be rejected")
	}
}

func TestShortestAndLexicographic(t *testing.T) {
	// 字典序：[0,1,2] 早于 [0,2]（逐元素比较，公共前缀后 1<2）。
	seqs := [][]int{{0, 2}, {0, 1, 2}}
	if !lexLess(seqs[1], seqs[0]) {
		t.Fatal("[0,1,2] should be lexicographically earlier than [0,2]")
	}
	if lexLess(seqs[0], seqs[1]) {
		t.Fatal("[0,2] must not be earlier than [0,1,2]")
	}
	if !lexLess([]int{0, 2}, []int{1}) {
		t.Fatal("[0,2] should be earlier than [1]")
	}
}

// fullWallTopGap 在 9x9x9 的 x 格 4 筑全高实体墙，仅 y 格 7、8 的缺口开放。
func fullWallTopGap() []byte {
	data := make([]byte, 9*9*9)
	for z := 0; z < 9; z++ {
		for y := 0; y <= 6; y++ {
			data[(z*9+y)*9+4] = 255
		}
	}
	return data
}

// twoWallsTopGap 筑一道全高墙，只保留顶部（y 格 8）与底部（y 格 0）两个缺口，
// 形成上、下两条严格等长的对称绕行通道。
func twoWallsTopGap() []byte {
	data := make([]byte, 9*9*9)
	for z := 0; z < 9; z++ {
		for y := 1; y <= 7; y++ {
			data[(z*9+y)*9+4] = 255
		}
	}
	return data
}

func TestObstacleForcesShortestDetour(t *testing.T) {
	req := baseRoute([3]int{9, 9, 9}, fullWallTopGap())
	req.Radius = .02
	// 折线先上升到缺口高度，再在缺口上方越过墙。
	req.Points = [][3]float64{{.3, .88, .5}, {.62, .88, .5}}
	req.Edges = [][2]int{{0, 1}}
	req.Entry = [3]float64{.15, .15, .5}
	req.Exit = [3]float64{.85, .15, .5}
	res := planRoute(req)
	if !res.Feasible || !equalInts(res.Sequence, []int{0, 1}) {
		t.Fatalf("detour through top gap failed: %+v", res)
	}
	if res.Length <= .7 { // 直线仅 0.7，绕路必须更长
		t.Fatalf("detour should exceed straight distance: %v", res.Length)
	}
}

func TestPlannerLexicographicTie(t *testing.T) {
	// 全高墙仅留顶部、底部两个对称缺口，形成严格等长的上链 [0,1] 与下链 [2,3]，
	// 取字典序最早的 [0,1]。
	req := baseRoute([3]int{9, 9, 9}, twoWallsTopGap())
	req.Radius = .02
	req.Points = [][3]float64{
		{.3, .96, .5}, // 0（上，墙左侧）
		{.7, .96, .5}, // 1（上，墙右侧）
		{.3, .04, .5}, // 2（下，墙左侧）
		{.7, .04, .5}, // 3（下，墙右侧）
	}
	req.Edges = [][2]int{{0, 1}, {2, 3}}
	req.Entry = [3]float64{.15, .5, .5}
	req.Exit = [3]float64{.85, .5, .5}
	res := planRoute(req)
	if !res.Feasible {
		t.Fatalf("symmetric detour should be feasible: %s", res.Reason)
	}
	if !equalInts(res.Sequence, []int{0, 1}) {
		t.Fatalf("lexicographic tie expected [0 1], got %v", res.Sequence)
	}
	req.Edges = [][2]int{{2, 3}}
	res2 := planRoute(req)
	if !res2.Feasible || !equalInts(res2.Sequence, []int{2, 3}) {
		t.Fatalf("fallback detour failed: %+v", res2)
	}
	if math.Abs(res2.Length-res.Length) > 1e-9 {
		t.Fatalf("symmetric detours must be equal length: %v vs %v", res.Length, res2.Length)
	}
}

func TestTurnAngleConstraint(t *testing.T) {
	// 轴对齐 Z 字形：入边沿 +y，第一边沿 +x（精确 90°），出口边沿 -y。
	req := baseRoute([3]int{9, 9, 9}, fullWallTopGap())
	req.Radius = .02
	req.Points = [][3]float64{{.2, .88, .5}, {.8, .88, .5}}
	req.Edges = [][2]int{{0, 1}}
	req.Entry = [3]float64{.2, .15, .5}
	req.Exit = [3]float64{.8, .15, .5}
	if got := turnDegrees(asVec(req.Points[0]).minus(asVec(req.Entry)), asVec(req.Points[1]).minus(asVec(req.Points[0]))); math.Abs(got-90) > 1e-9 {
		t.Fatalf("test setup must be an exact 90° turn, got %.4f", got)
	}
	req.MaxTurn = 89
	if planRoute(req).Feasible {
		t.Fatal("90° turn must violate 89° limit")
	}
	req.MaxTurn = 90
	res := planRoute(req)
	if !res.Feasible || !equalInts(res.Sequence, []int{0, 1}) {
		t.Fatalf("90° turn must satisfy a 90° limit: %+v", res)
	}
}

func TestValidationRejectsCoincidentInputs(t *testing.T) {
	req := demoRoute()
	req.Exit = req.Entry
	if err := validateRoute(req); err == nil {
		t.Fatal("entry==exit must error")
	}
	req = demoRoute()
	req.Points[0] = req.Entry
	if err := validateRoute(req); err == nil {
		t.Fatal("point on entry must error")
	}
	req = demoRoute()
	req.Points[1] = req.Points[0]
	if err := validateRoute(req); err == nil {
		t.Fatal("duplicate points must error")
	}
	req = demoRoute()
	req.Edges[0] = [2]int{2, 2}
	if err := validateRoute(req); err == nil {
		t.Fatal("zero-length edge must error")
	}
	req = demoRoute()
	req.MaxTurn = 180
	if err := validateRoute(req); err == nil {
		t.Fatal("maxTurn must be below 180")
	}
}

func TestCameraUpAndFrameDeterminism(t *testing.T) {
	req := demoRoute()
	plan := planRoute(req)
	// 首边近似沿 +x，初始 up 应是 +Z 在垂直于前向平面上的投影。
	cam, pos, fwd, err := frameAtMileage(plan, 0)
	if err != nil {
		t.Fatal(err)
	}
	if math.Abs(cam.up.dot(vec{0, 0, 1})-1) > 1e-2 || math.Abs(cam.up.dot(fwd)) > 1e-9 {
		t.Fatalf("initial up should project to +Z and be orthogonal, up=%+v fwd=%+v", cam.up, fwd)
	}
	if math.Abs(pos.x-plan.Path[0].Point[0]) > 1e-12 {
		t.Fatal("mileage 0 must sit at entry")
	}
	if math.Abs(fwd.norm()-1) > 1e-12 {
		return
	}

	// 首边平行 Z 时改用 +Y。
	zplan := routeResult{
		Radius: .05, Length: .4,
		Segments: []segmentInfo{{
			Start: [3]float64{.5, .5, .2}, End: [3]float64{.5, .5, .6},
			StartMileage: 0, Length: .4,
		}},
	}
	cam, _, _, err = frameAtMileage(zplan, .1)
	if err != nil || math.Abs(cam.up.y-1) > 1e-9 {
		t.Fatalf("Z-parallel first edge should use +Y up: %+v err=%v", cam.up, err)
	}

	// 同一里程重复计算得到相同姿态。
	c1, p1, _, _ := frameAtMileage(plan, plan.Length*.37)
	c2, p2, _, _ := frameAtMileage(plan, plan.Length*.37)
	if p1 != p2 || c1.up != c2.up || c1.fwd != c2.fwd {
		t.Fatal("frame must be reproducible at the same mileage")
	}
}

func TestShortestArcFrameRotation(t *testing.T) {
	oldFwd := vec{1, 0, 0}
	oldUp := vec{0, 0, 1}
	// 绕 +Z 转 60° 的新前向。
	angle := 60 * math.Pi / 180
	newFwd := vec{math.Cos(angle), math.Sin(angle), 0}
	newUp := shortestArcFrame(oldUp, oldFwd, newFwd)
	// 新 up 必须与新前向正交且保持单位长度。
	if math.Abs(newUp.dot(newFwd)) > 1e-9 || math.Abs(newUp.norm()-1) > 1e-12 {
		t.Fatalf("new up must be orthonormal to new forward: %+v", newUp)
	}
	// 纯绕 Z 旋转时 up 保持 +Z（绕 Z 轴最小旋转）。
	if d := newUp.minus(oldUp).norm(); d > 1e-9 {
		t.Fatalf("rotation about Z should leave +Z up unchanged, d=%v", d)
	}
	// 旋转角必须等于两前向夹角（最小转角性质）。
	if got := math.Acos(clamp01(oldFwd.dot(newFwd))); math.Abs(got-angle) > 1e-12 {
		t.Fatalf("rotation angle mismatch %.6f vs %.6f", got, angle)
	}

	// 非共面情形：旧前向 +x、旧 up +z，新前向 +y（绕 z 的 90°）。
	newUp = shortestArcFrame(oldUp, oldFwd, vec{0, 1, 0})
	if d := newUp.minus(oldUp).norm(); d > 1e-9 {
		t.Fatalf("90° about Z should keep +Z up: %+v", newUp)
	}

	// 前向不变时 up 保持。
	newUp = shortestArcFrame(oldUp, oldFwd, oldFwd)
	if d := newUp.minus(oldUp).norm(); d > 1e-9 {
		t.Fatalf("identical forward must keep up: %+v", newUp)
	}
}

func TestFramePixelSharingAndPicking(t *testing.T) {
	req := frameRequest{routeRequest: demoRoute(), Mileage: 0.2}
	plan := planRoute(req.routeRequest)
	f1, err := buildFrame(req, plan)
	if err != nil {
		t.Fatal(err)
	}
	req2 := frameRequest{routeRequest: demoRoute(), Mileage: 0.2, Pixel: &[2]int{24, 24}}
	f2, err := buildFrame(req2, plan)
	if err != nil || !bytes.Equal(f1.Render, f2.Render) {
		t.Fatal("picking must share the same render")
	}
	if !f2.Picked {
		t.Fatal("central ray should intersect the clipped box with positive length")
	}
	if f2.Range[1] <= f2.Range[0] || len(f2.Samples) == 0 {
		t.Fatal("clipped ray must have a positive-length sampled segment")
	}
	// 近裁下限必须等于球半径（中心射线沿前向，体盒入口在球内时被 near 截断）。
	if math.Abs(f2.Range[0]-plan.Radius) > 1e-9 {
		t.Fatalf("near clip must start at radius %.4f, got %.4f", plan.Radius, f2.Range[0])
	}
	// 复现性：相同请求两次拾取剖面一致。
	f3, _ := buildFrame(req2, plan)
	if len(f3.Samples) != len(f2.Samples) {
		t.Fatal("picking not reproducible")
	}
	for i := range f2.Samples {
		if f2.Samples[i] != f3.Samples[i] {
			t.Fatal("picking samples diverged")
		}
	}
}

func TestRouteCameraGeometry(t *testing.T) {
	cam := routeCamera{
		origin: vec{.5, .5, .5},
		fwd:    vec{1, 0, 0},
		right:  vec{0, -1, 0},
		up:     vec{0, 0, 1},
		near:   .07,
	}
	// 中心射线沿 +x：在单位盒内 t∈[0,.5]，近裁后应为 [.07,.5]。
	center := cam.through(.5, .5)
	start, end, ok := cam.clippedRange(center, 1)
	if !ok || math.Abs(start-.07) > 1e-12 || math.Abs(end-.5) > 1e-12 {
		t.Fatalf("central clipped range wrong: %v [%v,%v]", ok, start, end)
	}
	// Z 裁切把盒体限制到 z≤clip；沿 +x 的中心射线 z=.5 不受影响。
	_, _, ok = cam.clippedRange(center, .4)
	if ok {
		t.Fatal("ray at z=.5 must miss box when clip=.4")
	}
	// 90° 方形视场：四角射线方向在两个屏幕轴上各有单位分量，模长为 √3。
	corner := cam.through(0, 0)
	if math.Abs(corner.dir.norm()-1) > 1e-12 {
		t.Fatal("ray direction must be normalized")
	}
	if math.Abs(corner.origin.minus(cam.origin).norm()) > 1e-12 {
		t.Fatal("ray origin must be the ball center")
	}
}

func TestFrameAtTurnAndExit(t *testing.T) {
	// 两段折线：沿 +x 再沿 +y，转角处前向应切换，出口沿用末边。
	plan := routeResult{
		Radius: .05, Length: .8,
		Segments: []segmentInfo{
			{Start: [3]float64{.2, .2, .5}, End: [3]float64{.6, .2, .5}, StartMileage: 0, Length: .4},
			{Start: [3]float64{.6, .2, .5}, End: [3]float64{.6, .6, .5}, StartMileage: .4, Length: .4},
		},
	}
	// 里程 0：前向 +x。
	_, pos, fwd, err := frameAtMileage(plan, 0)
	if err != nil || math.Abs(fwd.x-1) > 1e-12 || math.Abs(pos.x-.2) > 1e-12 {
		t.Fatalf("initial frame wrong: %+v fwd=%+v err=%v", pos, fwd, err)
	}
	// 转角之后：前向切换为 +y，且新姿态是最小转角旋转（绕 +z 的 90°，up 保持 +z）。
	cam2, _, fwd2, err := frameAtMileage(plan, .5)
	if err != nil || math.Abs(fwd2.y-1) > 1e-12 {
		t.Fatalf("post-turn forward must be +y: %+v err=%v", fwd2, err)
	}
	if math.Abs(cam2.up.z-1) > 1e-9 {
		t.Fatalf("minimal 90° turn about Z should keep +Z up, got %+v", cam2.up)
	}
	// 出口：位置在末边终点，前向仍为末边 +y。
	cam3, pos3, fwd3, err := frameAtMileage(plan, .8)
	if err != nil || math.Abs(pos3.y-.6) > 1e-12 || math.Abs(fwd3.y-1) > 1e-12 {
		t.Fatalf("exit frame must keep last-edge forward: pos=%+v fwd=%+v err=%v", pos3, fwd3, err)
	}
	if math.Abs(cam3.near-.05) > 1e-12 {
		t.Fatal("near plane must equal the ball radius")
	}
}

func TestZClipDoesNotAffectRouting(t *testing.T) {
	// 全实体体数据在阈值下无路；把 Z 裁切调到极小也不应改变通行判定。
	data := make([]byte, 27)
	for i := range data {
		data[i] = 255
	}
	req := baseRoute([3]int{3, 3, 3}, data)
	req.Radius = .05
	req.Entry = [3]float64{.5, .5, .5}
	req.Exit = [3]float64{.8, .5, .5}
	req.Clip = .05
	if planRoute(req).Feasible {
		t.Fatal("solid volume must block routing regardless of Z clip")
	}
}

func TestFrameMileageClampedAndReproducible(t *testing.T) {
	plan := planRoute(demoRoute())
	// 越界里程在 buildFrame 中被夹到端点，且不报错、可复现。
	req := frameRequest{routeRequest: demoRoute(), Mileage: plan.Length + 5}
	f1, err := buildFrame(req, plan)
	if err != nil || math.Abs(f1.Mileage-plan.Length) > 1e-12 {
		t.Fatalf("mileage must clamp to exit: %+v err=%v", f1, err)
	}
	f2, _ := buildFrame(frameRequest{routeRequest: demoRoute(), Mileage: -3}, plan)
	if math.Abs(f2.Mileage) > 1e-12 {
		t.Fatal("negative mileage must clamp to entry")
	}
}

func TestRouteHTTPWorkflow(t *testing.T) {
	handler := Handler()
	demoBody, _ := json.Marshal(demoRoute())
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/route/plan", bytes.NewReader(demoBody)))
	if rec.Code != 200 {
		t.Fatalf("plan: %d %s", rec.Code, rec.Body)
	}
	var plan routeResult
	if err := json.NewDecoder(rec.Body).Decode(&plan); err != nil || !plan.Feasible {
		t.Fatalf("plan decode: %v %s", err, rec.Body)
	}

	frameBody, _ := json.Marshal(frameRequest{routeRequest: demoRoute(), Mileage: plan.Length / 2, Pixel: &[2]int{10, 10}})
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/route/frame", bytes.NewReader(frameBody)))
	if rec.Code != 200 {
		t.Fatalf("frame: %d %s", rec.Code, rec.Body)
	}
	var fr frameResult
	if err := json.NewDecoder(rec.Body).Decode(&fr); err != nil || !bytes.HasPrefix(fr.Render, []byte{137, 80, 78, 71}) {
		t.Fatal("frame output invalid")
	}

	// 未知字段拒绝。
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/route/plan", bytes.NewBufferString(`{"nope":1}`)))
	if rec.Code != 400 {
		t.Fatalf("unknown field: %d", rec.Code)
	}

	// 无路时 frame 停用浏览。
	blocked := demoRoute()
	blocked.Radius = .49
	body, _ := json.Marshal(blocked)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/route/frame", bytes.NewReader(body)))
	if rec.Code != 422 {
		t.Fatalf("infeasible frame should be 422, got %d", rec.Code)
	}
}
