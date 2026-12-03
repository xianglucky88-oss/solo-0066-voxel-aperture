package workbench

import (
	"bytes"
	"encoding/json"
	"math"
	"math/rand"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// ---------- 可见性几何与透射率的手工用例 ----------

func crossHandRequest() CrosscheckRequest {
	pal := []Stop{
		{Value: 0, Color: [3]float64{0, 0, 0}, Opacity: 0},
		{Value: 1, Color: [3]float64{1, 1, 1}, Opacity: 1},
	}
	views := make([]CrossView, 3)
	angles := [][2]float64{{0, 0}, {90, 0}, {0, 85}}
	for i := 0; i < 3; i++ {
		views[i] = CrossView{
			Name:       "V",
			Yaw:        angles[i][0],
			Pitch:      angles[i][1],
			Clip:       1,
			Resolution: 100,
			Density:    2,
			Palette:    pal,
			Markers:    []CrossMarker{},
		}
	}
	return CrosscheckRequest{
		Size: [3]int{2, 2, 2}, Voxels: []byte{0, 0, 0, 0, 255, 255, 255, 255},
		Threshold: 0.5, Tolerance: 8,
		Points: []CrossPoint{{X: .5, Y: .5, Z: .5}},
		Views:  views,
	}
}

func TestCrosscheckFrameEdges(t *testing.T) {
	req := crossHandRequest()
	p, err := buildCrossProblem(req)
	if err != nil {
		t.Fatal(err)
	}
	c := p.cams[0] // yaw=0,pitch=0,n=100：px=100*(.5+(x-.5)/1.8)，py=100*(.5-(y-.5)/1.8)
	n := 100
	cases := []struct {
		name      string
		pt        CrossPoint
		wantFrame bool
		wantPX    float64
		wantPY    float64
	}{
		{"左边 x=-0.4 恰为 px=0（含）", CrossPoint{X: -.4, Y: .5, Z: .5}, true, 0, 50},
		{"右边 x=1.4 恰为 px=100（不含）", CrossPoint{X: 1.4, Y: .5, Z: .5}, false, 100, 50},
		{"上边 y=1.4 恰为 py=0（含）", CrossPoint{X: .5, Y: 1.4, Z: .5}, true, 50, 0},
		{"下边 y=-0.4 恰为 py=100（不含）", CrossPoint{X: .5, Y: -.4, Z: .5}, false, 50, 100},
		{"盒内中心投影到 (50,50)", CrossPoint{X: .5, Y: .5, Z: .5}, true, 50, 50},
	}
	for _, tc := range cases {
		info := p.analyzePoint(0, 0, tc.pt)
		if info.inFrame != tc.wantFrame {
			t.Errorf("%s: inFrame=%v，期望 %v（px=%.6f py=%.6f）", tc.name, info.inFrame, tc.wantFrame, info.px, info.py)
		}
		if math.Abs(info.px-tc.wantPX) > 1e-9 || math.Abs(info.py-tc.wantPY) > 1e-9 {
			t.Errorf("%s: 投影=(%.9f,%.9f)，期望 (%.9f,%.9f)", tc.name, info.px, info.py, tc.wantPX, tc.wantPY)
		}
	}
	// 投影映射必须与现有 camera.through 的像素中心约定一致。
	pt := CrossPoint{X: .37, Y: .62, Z: .8}
	px, py := projectPixel(c, n, vec{pt.X, pt.Y, pt.Z})
	r := c.through(px/float64(n), py/float64(n))
	tp := vec{pt.X, pt.Y, pt.Z}.plus(c.origin.scale(-1)).dot(c.forward)
	got := r.origin.plus(r.dir.scale(tp))
	if math.Abs(got.x-pt.X) > 1e-9 || math.Abs(got.y-pt.Y) > 1e-9 || math.Abs(got.z-pt.Z) > 1e-9 {
		t.Fatalf("投射线未穿过点：%+v vs %+v", got, pt)
	}
}

func TestCrosscheckClosedBodyAndZeroLength(t *testing.T) {
	req := crossHandRequest()
	req.Views[0].Clip = .95
	p, err := buildCrossProblem(req)
	if err != nil {
		t.Fatal(err)
	}
	// 点恰在 Z 裁切闭合面上：z=clip=0.95，入射参数等于点参数 -> 零长度全透。
	onClip := CrossPoint{X: .5, Y: .5, Z: .95}
	info := p.analyzePoint(0, 0, onClip)
	if !info.inBody {
		t.Fatal("z=clip 属于闭合保留体，inBody 应为 true")
	}
	if !info.zeroLen || info.trans != 1 {
		t.Fatalf("裁切面上的点应零长度全透：zero=%v T=%.12f", info.zeroLen, info.trans)
	}
	if !info.visible {
		t.Fatalf("零长度 T=1 且阈值 %.2f，应可见；reason=%s", req.Threshold, info.reason)
	}
	// z=clip+epsilon 落在保留体外。
	above := CrossPoint{X: .5, Y: .5, Z: .9500001}
	info2 := p.analyzePoint(0, 0, above)
	if info2.inBody || info2.visible {
		t.Fatalf("z>clip 应不在闭合保留体且不可见：inBody=%v vis=%v", info2.inBody, info2.visible)
	}
	// 单位盒边界 x=0/x=1 含在闭合体内。
	for _, z := range []float64{0, .5, .95} {
		for _, x := range []float64{0.0, 1.0} {
			inf := p.analyzePoint(0, 0, CrossPoint{X: x, Y: .5, Z: z})
			if !inf.inBody {
				t.Fatalf("盒边界 x=%v z=%v 应在闭合体内", x, z)
			}
		}
	}
}

func TestCrosscheckTransmittanceMidpointReference(t *testing.T) {
	// 全体素为 255（标量 1），传递函数在 0/1 处不透明度 0/1：
	// 任意中点取样 opacity=1，整段透射率 = exp(-density * 段长)。
	v := volume{x: 4, y: 4, z: 4, data: bytes.Repeat([]byte{255}, 64)}
	pal := []Stop{{Value: 0, Color: [3]float64{}, Opacity: 0}, {Value: 1, Color: [3]float64{1, 1, 1}, Opacity: 1}}
	c := look(0, 0) // 射线沿 -Z，原点 (.5,.5,2.5)
	r := c.through(.5, .5)
	clip := 1.0
	t0, _ := r.inside(clip) // z=1 入射面 t=1.5
	if math.Abs(t0-1.5) > 1e-12 {
		t.Fatalf("入口 t0=%v，期望 1.5", t0)
	}
	// 点 P=(.5,.5,.5)：tEnd=2.0，段长 0.5。
	tEnd := 2.0
	T, zero := segmentTransmittance(v, r, pal, 2, t0, tEnd)
	if zero {
		t.Fatal("段长非零")
	}
	want := math.Exp(-2 * 0.5) // exp(-1)
	if math.Abs(T-want) > 1e-12 {
		t.Fatalf("均匀吸收段 T=%.12f，期望 %.12f", T, want)
	}
	// 高吸收：整段计入（合成会在 through<=.004 提前结束，但透射率仍取完整段）。
	Tdeep, _ := segmentTransmittance(v, r, pal, 30, t0, tEnd)
	wantDeep := math.Exp(-30 * 0.5)
	if math.Abs(Tdeep-wantDeep) > 1e-15*max(1, wantDeep) {
		t.Fatalf("高吸收整段 T=%.3e，期望 %.3e", Tdeep, wantDeep)
	}
	// 零长度。
	if T0, z := segmentTransmittance(v, r, pal, 10, 2.0, 2.0); !z || T0 != 1 {
		t.Fatalf("零长度应全透：T=%v zero=%v", T0, z)
	}
	// 阈值门控集成：T=exp(-1)≈.368，阈值 .5 不可见、.3 可见。
	req := crossHandRequest()
	req.Threshold = .5
	req.Points = []CrossPoint{{X: .5, Y: .5, Z: .5}}
	prob, err := buildCrossProblem(req)
	if err != nil {
		t.Fatal(err)
	}
	info := prob.info[0][0] // V0 density=2, clip=1, 2³ 全 255 下半段
	if info.visible {
		t.Fatalf("T=%.4f < 0.5 应不可见", info.trans)
	}
	req.Threshold = .3
	prob2, err := buildCrossProblem(req)
	if err != nil {
		t.Fatal(err)
	}
	if !prob2.info[0][0].visible {
		t.Fatalf("T=%.4f >= 0.3 应可见", prob2.info[0][0].trans)
	}
}

// ---------- 暴力枚举对照 ----------

type bruteSol struct {
	count int
	cost  float64
	edges []int
}

// bruteForceCrosscheck 独立枚举每个点“跳过/确认并选择一个组合”的全部方案，
// 求字典序最优并统计每条边在最优集合中的出现情况。
func bruteForceCrosscheck(p *crossProblem) []bruteSol {
	m := len(p.req.Points)
	var sols []bruteSol
	var dfs func(j int, used [3]uint8, count int, cost float64, edges []int)
	dfs = func(j int, used [3]uint8, count int, cost float64, edges []int) {
		if j == m {
			sols = append(sols, bruteSol{count: count, cost: cost, edges: append([]int(nil), edges...)})
			return
		}
		dfs(j+1, used, count, cost, edges) // 不确认
		for bi := range p.bundles[j] {
			b := &p.bundles[j][bi]
			if !b.available(used) {
				continue
			}
			nu := used
			for i := 0; i < crossViewCount; i++ {
				nu[i] |= b.maskAdd[i]
			}
			ne := append(append([]int(nil), edges...), b.edgeIDs...)
			dfs(j+1, nu, count+1, cost+b.cost, ne)
		}
	}
	dfs(0, [3]uint8{}, 0, 0, nil)
	return sols
}

func bruteClassification(p *crossProblem) (bestCount int, bestCost float64, status []string) {
	sols := bruteForceCrosscheck(p)
	bestCount = -1
	for _, s := range sols {
		if s.count > bestCount {
			bestCount = s.count
		}
	}
	bestCost = math.Inf(1)
	for _, s := range sols {
		if s.count == bestCount && s.cost < bestCost {
			bestCost = s.cost
		}
	}
	optimal := 0
	inAll := make([]bool, len(p.edges))
	inAny := make([]bool, len(p.edges))
	for _, s := range sols {
		if s.count != bestCount || !ccCostClose(s.cost, bestCost) {
			continue
		}
		optimal++
		seen := map[int]bool{}
		for _, id := range s.edges {
			inAny[id] = true
			seen[id] = true
		}
		if optimal == 1 {
			for id := range inAll {
				inAll[id] = true
			}
			for id := 0; id < len(p.edges); id++ {
				inAll[id] = seen[id]
			}
		} else {
			for id := 0; id < len(p.edges); id++ {
				inAll[id] = inAll[id] && seen[id]
			}
		}
	}
	status = make([]string, len(p.edges))
	for id := range p.edges {
		switch {
		case !inAny[id]:
			status[id] = "unused"
		case optimal > 0 && inAll[id]:
			status[id] = "common"
		default:
			status[id] = "partial"
		}
	}
	return bestCount, bestCost, status
}

func randomCrosscheckRequest(rng *rand.Rand) CrosscheckRequest {
	n := [3]int{4, 4, 4}
	vox := make([]byte, 64)
	for i := range vox {
		vox[i] = byte(rng.Intn(256))
	}
	pal := []Stop{
		{Value: 0, Color: [3]float64{rng.Float64(), rng.Float64(), rng.Float64()}, Opacity: rng.Float64() * .3},
		{Value: .5, Color: [3]float64{rng.Float64(), rng.Float64(), rng.Float64()}, Opacity: .3 + rng.Float64()*.7},
		{Value: 1, Color: [3]float64{rng.Float64(), rng.Float64(), rng.Float64()}, Opacity: rng.Float64()},
	}
	res := []int{32, 64, 96, 128}[rng.Intn(4)]
	tols := []float64{2, 4, 8, 15, 40, 10000}
	req := CrosscheckRequest{
		Size: n, Voxels: vox,
		Threshold: rng.Float64() * .6,
		Tolerance: tols[rng.Intn(len(tols))],
		Points:    make([]CrossPoint, 1+rng.Intn(5)),
		Views:     make([]CrossView, 3),
	}
	for j := range req.Points {
		req.Points[j] = CrossPoint{X: rng.Float64(), Y: rng.Float64(), Z: rng.Float64()}
	}
	clips := []float64{.3, .5, .7, .9, 1}
	for i := 0; i < 3; i++ {
		markers := make([]CrossMarker, rng.Intn(4))
		for k := range markers {
			markers[k] = CrossMarker{X: rng.Float64() * float64(res), Y: rng.Float64() * float64(res)}
		}
		req.Views[i] = CrossView{
			Name: "r", Yaw: rng.Float64()*360 - 180, Pitch: rng.Float64()*160 - 80,
			Clip: clips[rng.Intn(len(clips))], Resolution: res, Density: .1 + rng.Float64()*29.9,
			Palette: pal, Markers: markers,
		}
	}
	return req
}

func TestCrosscheckMatchingMatchesBruteForce(t *testing.T) {
	rng := rand.New(rand.NewSource(20261203))
	for trial := 0; trial < 240; trial++ {
		req := randomCrosscheckRequest(rng)
		p, err := buildCrossProblem(req)
		if err != nil {
			t.Fatalf("trial %d: 随机请求应合法：%v", trial, err)
		}
		sol := solveCrosscheckMatching(p)
		bc, bcost, bstatus := bruteClassification(p)
		if sol.confirmed != bc {
			t.Fatalf("trial %d: 确认数 DP=%d 暴力=%d\nreq=%+v", trial, sol.confirmed, bc, req)
		}
		if !ccCostClose(sol.repCost, bcost) {
			t.Fatalf("trial %d: 代表代价 DP=%.12f 暴力最优=%.12f", trial, sol.repCost, bcost)
		}
		if len(sol.status) != len(bstatus) {
			t.Fatalf("trial %d: 边数不一致", trial)
		}
		for id := range p.edges {
			if sol.status[id] != bstatus[id] {
				t.Fatalf("trial %d edge %d (P%d V%d M%d): DP=%s 暴力=%s\nreq=%+v",
					trial, id, p.edges[id].point, p.edges[id].view, p.edges[id].marker,
					sol.status[id], bstatus[id], req)
			}
		}
		// 代表方案必须确实是一个最优方案：其边集分类自洽且代价等于最优。
		repCost := 0.0
		repSet := map[[3]int]bool{}
		for _, id := range sol.repEdgeIDs {
			repCost += p.edges[id].distSq
			e := p.edges[id]
			repSet[[3]int{e.point, e.view, e.marker}] = true
		}
		if !ccCostClose(repCost, bcost) {
			t.Fatalf("trial %d: 重建代表方案代价 %.12f != 暴力最优 %.12f", trial, repCost, bcost)
		}
		for id, st := range sol.status {
			if st == "common" {
				e := p.edges[id]
				if !repSet[[3]int{e.point, e.view, e.marker}] {
					t.Fatalf("trial %d: common 边 P%d V%d M%d 不在代表方案中", trial, e.point, e.view, e.marker)
				}
			}
		}
	}
}

// ---------- 内置示例与 HTTP 工作流 ----------

func TestCrosscheckDemoFixture(t *testing.T) {
	var demoReq CrosscheckRequest
	if err := json.Unmarshal(crosscheckDemoJSON, &demoReq); err != nil {
		t.Fatalf("crosscheck_demo.json 无效：%v", err)
	}
	if len(demoReq.Points) != 6 || len(demoReq.Views) != 3 {
		t.Fatalf("demo 结构异常：points=%d views=%d", len(demoReq.Points), len(demoReq.Views))
	}
	handler := Handler()
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/crosscheck/demo", nil))
	if rec.Code != 200 || !bytes.Equal(rec.Body.Bytes(), crosscheckDemoJSON) {
		t.Fatalf("demo HTTP %d bodyLen=%d", rec.Code, rec.Body.Len())
	}

	body, _ := json.Marshal(demoReq)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/crosscheck/solve", bytes.NewReader(body)))
	if rec.Code != 200 {
		t.Fatalf("solve HTTP %d %s", rec.Code, rec.Body.String())
	}
	var out CrosscheckResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if !out.OK {
		t.Fatalf("demo 求解失败：%s", out.Error)
	}
	if out.Confirmed != 5 || out.PointCount != 6 {
		t.Fatalf("demo 应确认 5/6 个点，实际 %d/%d", out.Confirmed, out.PointCount)
	}
	if len(out.Partial) != 4 || len(out.Common) != 12 {
		t.Fatalf("demo 分类数量异常：common=%d partial=%d edges=%d", len(out.Common), len(out.Partial), len(out.Edges))
	}
	// 四条 partial 必须正是共线视图 V2 上 P0/P3 与 M2/M3 的对称互换。
	wantPartial := map[[3]int]bool{
		{0, 2, 2}: true, {0, 2, 3}: true, {3, 2, 2}: true, {3, 2, 3}: true,
	}
	if len(out.Partial) != len(wantPartial) {
		t.Fatalf("partial 数量 %d", len(out.Partial))
	}
	for _, e := range out.Partial {
		if !wantPartial[[3]int{e.Point, e.View, e.Marker}] {
			t.Fatalf("意外 partial 关联 P%d V%d M%d", e.Point, e.View, e.Marker)
		}
	}
	// 所有 common 边都必须出现在代表方案中；代表方案含 14 条关联。
	repSet := map[[3]int]CrossEdge{}
	for _, e := range out.Assignment {
		repSet[[3]int{e.Point, e.View, e.Marker}] = e
	}
	if len(out.Assignment) != 14 {
		t.Fatalf("代表方案应有 14 条关联，实际 %d", len(out.Assignment))
	}
	for _, e := range out.Common {
		if _, ok := repSet[[3]int{e.Point, e.View, e.Marker}]; !ok {
			t.Fatalf("common 关联 P%d V%d M%d 未进入代表方案", e.Point, e.View, e.Marker)
		}
	}
	// 三张渲染图均为 PNG。
	if len(out.Views) != 3 {
		t.Fatalf("应返回三张图，实际 %d", len(out.Views))
	}
	for i, v := range out.Views {
		if !bytes.HasPrefix(v.Image, []byte{137, 80, 78, 71}) {
			t.Fatalf("视图 %d 输出不是 PNG", i)
		}
		if v.Resolution != 160 {
			t.Fatalf("视图 %d 分辨率 %d", i, v.Resolution)
		}
	}
	// P5 只在 V2 可见，不能确认；P4 在 V1 被 Z 裁切排除。
	for _, pr := range out.Points {
		if pr.Index == 5 && pr.Confirmed {
			t.Fatal("P5 仅一张图可见，不应确认")
		}
		if pr.Index == 4 && pr.Views[1].Visible {
			t.Fatal("P4 z=0.82 超出 V1 clip=0.70，应不可见")
		}
	}
	// 页面资源可访问。
	for _, path := range []string{"/crosscheck.html", "/crosscheck.js", "/crosscheck.css"} {
		r := httptest.NewRecorder()
		handler.ServeHTTP(r, httptest.NewRequest(http.MethodGet, path, nil))
		if r.Code != 200 || r.Body.Len() == 0 {
			t.Fatalf("%s: HTTP %d len=%d", path, r.Code, r.Body.Len())
		}
	}
}

func TestCrosscheckHTTPValidation(t *testing.T) {
	handler := Handler()
	post := func(body string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/crosscheck/solve", bytes.NewBufferString(body)))
		return rec
	}
	// 未知字段 -> 400。
	if rec := post(`{"size":[2,2,2],"voxels":"AAAA","threshold":0.5,"tolerance":8,"points":[{"x":.5,"y":.5,"z":.5}],"views":[],"bogus":1}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("未知字段应 400，实际 %d: %s", rec.Code, rec.Body.String())
	}
	// 视图数不为 3 -> 400。
	bad := crossHandRequest()
	bad.Views = bad.Views[:2]
	body, _ := json.Marshal(bad)
	if rec := post(string(body)); rec.Code != http.StatusBadRequest {
		t.Fatalf("两张图应 400，实际 %d: %s", rec.Code, rec.Body.String())
	}
	// 阈值越界 -> 400。
	bad2 := crossHandRequest()
	bad2.Threshold = 1.5
	body2, _ := json.Marshal(bad2)
	if rec := post(string(body2)); rec.Code != http.StatusBadRequest {
		t.Fatalf("阈值越界应 400，实际 %d", rec.Code)
	}
	// 标记超过 6 个 -> 400。
	bad3 := crossHandRequest()
	for k := 0; k < 7; k++ {
		bad3.Views[0].Markers = append(bad3.Views[0].Markers, CrossMarker{X: 1, Y: 1})
	}
	body3, _ := json.Marshal(bad3)
	if rec := post(string(body3)); rec.Code != http.StatusBadRequest {
		t.Fatalf("标记超限应 400，实际 %d", rec.Code)
	}
	// 合法最小请求 -> 200；单点即使在多图可见，也只在图 1 有标记，
	// 无法在“每张可见图”都认领，因此 confirmed=0。
	ok := crossHandRequest()
	ok.Views[0].Markers = []CrossMarker{{X: 50, Y: 50}}
	bodyOK, _ := json.Marshal(ok)
	rec := post(string(bodyOK))
	if rec.Code != http.StatusOK {
		t.Fatalf("合法请求应 200，实际 %d: %s", rec.Code, rec.Body.String())
	}
	var out CrosscheckResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if out.Confirmed != 0 {
		t.Fatalf("单个点不可能确认，实际 confirmed=%d", out.Confirmed)
	}
	// 没有共有/部分关联时，JSON 必须是空数组而非 null（前端按数组消费）。
	bodyText := rec.Body.String()
	if !strings.Contains(bodyText, `"commonEdges":[]`) || !strings.Contains(bodyText, `"partialEdges":[]`) {
		t.Fatalf("空关联列表应序列化为 []，响应片段：%s", bodyText[:min(len(bodyText), 400)])
	}
}

// TestCrosscheckWorstCaseScale 覆盖上限规模：12 点 × 3 图 × 每图 6 标记、
// 320px 方图、容差足够大使所有标记合格。每图仅 6 个标记，故最多确认 6 点；
// DP 的状态空间与分类扫描必须在 HTTP 超时量级内完成。
func TestCrosscheckWorstCaseScale(t *testing.T) {
	pal := []Stop{
		{Value: 0, Color: [3]float64{0, 0, 0}, Opacity: 0},
		{Value: 1, Color: [3]float64{1, 1, 1}, Opacity: 1},
	}
	req := CrosscheckRequest{
		Size:      [3]int{4, 4, 4},
		Voxels:    make([]byte, 64),
		Threshold: 0,
		Tolerance: 1e9,
		Points:    make([]CrossPoint, crossMaxPoints),
		Views:     make([]CrossView, crossViewCount),
	}
	for j := range req.Points {
		req.Points[j] = CrossPoint{X: 0.08 + float64(j%11)*0.08, Y: 0.2 + float64(j%3)*0.1, Z: 0.3 + float64(j%4)*0.12}
	}
	for i := range req.Views {
		markers := make([]CrossMarker, crossMaxMarkers)
		for k := range markers {
			markers[k] = CrossMarker{X: 24 + float64(k)*48, Y: 36 + float64((k+i)%5)*52}
		}
		req.Views[i] = CrossView{
			Name:       "scale",
			Yaw:        -25 + float64(i)*30,
			Pitch:      5 + float64(i)*12,
			Clip:       1,
			Resolution: 320,
			Density:    1,
			Palette:    pal,
			Markers:    markers,
		}
	}
	start := time.Now()
	resp, err := solveCrosscheckRequest(req)
	elapsed := time.Since(start)
	if err != nil {
		t.Fatal(err)
	}
	if resp.Confirmed != crossMaxMarkers {
		t.Fatalf("每图 6 标记应为确认数上界 6，实际 %d", resp.Confirmed)
	}
	if len(resp.Assignment) != crossMaxMarkers*crossViewCount {
		t.Fatalf("6 个确认点各认领 3 图，代表方案应有 %d 条关联，实际 %d", crossMaxMarkers*crossViewCount, len(resp.Assignment))
	}
	t.Logf("worst-case 12x3x6 @320px: %s, edges=%d common=%d partial=%d", elapsed, len(resp.Edges), len(resp.Common), len(resp.Partial))
	if elapsed > 10*time.Second {
		t.Fatalf("上限规模耗时过长：%s", elapsed)
	}
}
