package workbench

import (
	"bytes"
	"encoding/json"
	"image/png"
	"math/rand"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"
)

// bruteForceShadow 是小规模独立参考实现：枚举 RAW 非零格的全部子集，
// 检查底座、六邻接连通与两面投影，返回最小保留数（无解返回 -1）。
func bruteForceShadow(req ShadowRequest) int {
	X, Y, Z := req.X, req.Y, req.Z
	nv := X * Y * Z
	var avail []int
	for i, b := range req.Raw {
		if b != 0 {
			avail = append(avail, i)
		}
	}
	baseIdx := shadowIndex(req.Base.X, req.Base.Y, 0, X, Y)
	best := -1
	for mask := 0; mask < 1<<len(avail); mask++ {
		sel := make([]bool, nv)
		cost := 0
		hasBase := false
		for k, idx := range avail {
			if mask&(1<<k) != 0 {
				sel[idx] = true
				cost++
				if idx == baseIdx {
					hasBase = true
				}
			}
		}
		if !hasBase {
			continue
		}
		// 连通性
		seen := make([]bool, nv)
		q := []int{baseIdx}
		seen[baseIdx] = true
		reached := 0
		for len(q) > 0 {
			u := q[0]
			q = q[1:]
			if sel[u] {
				reached++
			}
			for _, v := range shadowFaceNeighbors(u, X, Y, Z) {
				if sel[v] && !seen[v] {
					seen[v] = true
					q = append(q, v)
				}
			}
		}
		if reached != cost {
			continue
		}
		// 投影
		ok := true
		for top := 0; top < Z && ok; top++ {
			z := Z - 1 - top
			for x := 0; x < X; x++ {
				black := false
				for y := 0; y < Y; y++ {
					if sel[shadowIndex(x, y, z, X, Y)] {
						black = true
						break
					}
				}
				want := req.XZTop[top][x] == '1'
				if black != want {
					ok = false
					break
				}
			}
			if ok {
				for y := 0; y < Y; y++ {
					black := false
					for x := 0; x < X; x++ {
						if sel[shadowIndex(x, y, z, X, Y)] {
							black = true
							break
						}
					}
					want := req.YZTop[top][y] == '1'
					if black != want {
						ok = false
						break
					}
				}
			}
		}
		if ok && (best == -1 || cost < best) {
			best = cost
		}
	}
	return best
}

func randomShadowRequest(rng *rand.Rand, X, Y, Z int) ShadowRequest {
	nv := X * Y * Z
	raw := make([]byte, nv)
	for i := range raw {
		if rng.Intn(3) != 0 { // 约 2/3 非零
			raw[i] = byte(1 + rng.Intn(255))
		}
	}
	// 保证底座格非零
	base := ShadowBase{X: rng.Intn(X), Y: rng.Intn(Y)}
	raw[shadowIndex(base.X, base.Y, 0, X, Y)] = 1
	xz := make([]string, Z)
	yz := make([]string, Z)
	for z := 0; z < Z; z++ {
		rowX := make([]byte, X)
		rowY := make([]byte, Y)
		for i := range rowX {
			if rng.Intn(2) == 0 {
				rowX[i] = '1'
			} else {
				rowX[i] = '0'
			}
		}
		for i := range rowY {
			if rng.Intn(2) == 0 {
				rowY[i] = '1'
			} else {
				rowY[i] = '0'
			}
		}
		xz[Z-1-z] = string(rowX) // 字符串按顶行序填充：z=Z-1 放在下标 0
		yz[Z-1-z] = string(rowY)
	}
	return ShadowRequest{X: X, Y: Y, Z: Z, Raw: raw, Base: base, XZTop: xz, YZTop: yz}
}

func TestShadowMatchesBruteForce(t *testing.T) {
	rng := rand.New(rand.NewSource(20261203))
	cases := 0
	for _, dims := range [][3]int{{1, 1, 1}, {1, 2, 2}, {2, 1, 3}, {2, 2, 2}, {2, 2, 3}, {1, 3, 2}, {3, 1, 2}} {
		X, Y, Z := dims[0], dims[1], dims[2]
		for trial := 0; trial < 120; trial++ {
			req := randomShadowRequest(rng, X, Y, Z)
			want := bruteForceShadow(req)
			got, err := solveShadowRequest(req)
			if want == -1 {
				if err == nil {
					t.Fatalf("dims=%v trial=%d: brute force 无解但求解器返回 cost=%d\nreq=%+v", dims, trial, got.Cost, req)
				}
				if se, ok := err.(*shadowError); !ok || se.kind != "infeasible" {
					t.Fatalf("dims=%v trial=%d: 期望 infeasible 错误，得到 %v", dims, trial, err)
				}
				continue
			}
			if err != nil {
				t.Fatalf("dims=%v trial=%d: brute 最优=%d 但求解器报错: %v\nreq=%+v", dims, trial, want, err, req)
			}
			if got.Cost != want {
				t.Fatalf("dims=%v trial=%d: 求解器 cost=%d，暴力最优=%d\nreq=%+v resp=%+v", dims, trial, got.Cost, want, req, got)
			}
			if len(got.Raw) != X*Y*Z {
				t.Fatalf("RAW 长度错误")
			}
			ones := 0
			for _, b := range got.Raw {
				if b == 255 {
					ones++
				} else if b != 0 {
					t.Fatalf("RAW 出现非 0/255 值 %d", b)
				}
			}
			if ones != got.Cost {
				t.Fatalf("RAW 中 255 数量 %d != cost %d", ones, got.Cost)
			}
		}
		cases++
	}
	if cases == 0 {
		t.Fatal("no cases")
	}
}

func TestShadowHandCases(t *testing.T) {
	// 单格：唯一解。
	req := ShadowRequest{
		X: 1, Y: 1, Z: 1,
		Raw:   []byte{7},
		Base:  ShadowBase{X: 0, Y: 0},
		XZTop: []string{"1"},
		YZTop: []string{"1"},
	}
	got, err := solveShadowRequest(req)
	if err != nil || got.Cost != 1 {
		t.Fatalf("单格用例: got=%+v err=%v", got, err)
	}
	if got.Raw[0] != 255 || got.XZTop[0] != "1" || got.YZTop[0] != "1" {
		t.Fatalf("单格输出错误: %+v", got)
	}

	// 底座投影为白 → 无解。
	bad := req
	bad.XZTop = []string{"0"}
	if _, err := solveShadowRequest(bad); err == nil {
		t.Fatal("底座与白屏矛盾时应无解")
	}

	// RAW 底座为零 → 无解。
	noraw := req
	noraw.Raw = []byte{0}
	if _, err := solveShadowRequest(noraw); err == nil {
		t.Fatal("RAW 底座为零时应无解")
	}

	// 4x4x1 层内连通覆盖：全部黑影时最少 4 格（一行/一列覆盖），
	// 且必须包含底座 (0,0) 并层内连通 → 至少需要把 4 个覆盖格连起来。
	// 构造全黑 XZ/YZ，RAW 全 1，底座 (0,0)。
	full := ShadowRequest{
		X: 4, Y: 4, Z: 1,
		Raw:   make([]byte, 16),
		Base:  ShadowBase{X: 0, Y: 0},
		XZTop: []string{"1111"},
		YZTop: []string{"1111"},
	}
	for i := range full.Raw {
		full.Raw[i] = 1
	}
	got, err = solveShadowRequest(full)
	if err != nil {
		t.Fatal(err)
	}
	// 覆盖 4 行 4 列至少 4 格；含底座且连通的 4 格只能是…4 格覆盖 4 行 4 列
	// 必须是置换（每行每列恰一格），置换点在 4x4 网格中不可能四连通（除非…），
	// 所以需要额外连接格；这里只断言最优值在合理区间且方案通过校验。
	if got.Cost < 4 || got.Cost > 12 {
		t.Fatalf("单层全黑 cost=%d 超出预期", got.Cost)
	}
	if err := verifySolution(mustProblem(t, full), masksFromResponse(got)); err != nil {
		t.Fatal(err)
	}
}

func mustProblem(t *testing.T, req ShadowRequest) *shadowProblem {
	t.Helper()
	p, err := buildShadowProblem(req)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func masksFromResponse(resp *ShadowResponse) []uint16 {
	X, Z := resp.X, resp.Z
	masks := make([]uint16, Z)
	for _, v := range resp.Voxels {
		masks[v.Z] |= uint16(1) << (v.X + X*v.Y)
	}
	return masks
}

func TestShadowHTTPWorkflow(t *testing.T) {
	handler := Handler()
	// demo 嵌入 JSON 必须可解析且可求解。
	var demoReq ShadowRequest
	if err := json.Unmarshal(shadowDemoJSON, &demoReq); err != nil {
		t.Fatalf("shadow_demo.json 无效: %v", err)
	}
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/shadow/demo", nil))
	if rec.Code != 200 || rec.Body.Len() == 0 {
		t.Fatalf("demo HTTP %d", rec.Code)
	}
	body, _ := json.Marshal(demoReq)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/shadow/solve", bytes.NewReader(body)))
	if rec.Code != 200 {
		t.Fatalf("solve HTTP %d %s", rec.Code, rec.Body.String())
	}
	var out ShadowResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if !out.OK || out.Cost <= 0 || len(out.Raw) != out.X*out.Y*out.Z {
		t.Fatalf("demo 求解响应异常: %+v", out)
	}
	// 页面资源可访问。
	for _, path := range []string{"/exhibit.html", "/exhibit.js", "/exhibit.css"} {
		r := httptest.NewRecorder()
		handler.ServeHTTP(r, httptest.NewRequest(http.MethodGet, path, nil))
		if r.Code != 200 || r.Body.Len() == 0 {
			t.Fatalf("%s: HTTP %d", path, r.Code)
		}
	}
}

// pngRowsTopFirst 按前端同样的阈值规则把黑白 PNG 解析为顶行在前的 0/1 行。
func pngRowsTopFirst(t *testing.T, path string, wantW, wantH int) []string {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	img, err := png.Decode(f)
	if err != nil {
		t.Fatal(err)
	}
	bounds := img.Bounds()
	if bounds.Dx() != wantW || bounds.Dy() != wantH {
		t.Fatalf("%s 尺寸 %dx%d，应为 %dx%d", path, bounds.Dx(), bounds.Dy(), wantW, wantH)
	}
	rows := make([]string, wantH)
	for py := 0; py < wantH; py++ {
		var row []byte
		for px := 0; px < wantW; px++ {
			r, g, b, _ := img.At(bounds.Min.X+px, bounds.Min.Y+py).RGBA()
			lum := (r + g + b) / 3
			if lum < 32768 {
				row = append(row, '1')
			} else {
				row = append(row, '0')
			}
		}
		rows[py] = string(row)
	}
	return rows
}

func TestShadowPNGFixturesMatchDemo(t *testing.T) {
	var demoReq ShadowRequest
	if err := json.Unmarshal(shadowDemoJSON, &demoReq); err != nil {
		t.Fatal(err)
	}
	xz := pngRowsTopFirst(t, "testdata/shadow/demo-xz.png", demoReq.X, demoReq.Z)
	yz := pngRowsTopFirst(t, "testdata/shadow/demo-yz.png", demoReq.Y, demoReq.Z)
	if !equalStringSlices(xz, demoReq.XZTop) {
		t.Fatalf("XZ PNG 行序与 demo 不一致:\nPNG=%v\nJSON=%v", xz, demoReq.XZTop)
	}
	if !equalStringSlices(yz, demoReq.YZTop) {
		t.Fatalf("YZ PNG 行序与 demo 不一致:\nPNG=%v\nJSON=%v", yz, demoReq.YZTop)
	}
	rawFixture, err := os.ReadFile("testdata/shadow/demo.raw")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(rawFixture, demoReq.Raw) {
		t.Fatal("testdata/demo.raw 与 demo JSON 的 RAW 不一致")
	}
}

func equalStringSlices(a, b []string) bool {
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

func TestShadowHTTPInfeasible(t *testing.T) {
	handler := Handler()
	req := ShadowRequest{
		X: 1, Y: 1, Z: 1,
		Raw:   []byte{1},
		Base:  ShadowBase{X: 0, Y: 0},
		XZTop: []string{"0"}, // 底座投影格为白 → 矛盾
		YZTop: []string{"1"},
	}
	body, _ := json.Marshal(req)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/shadow/solve", bytes.NewReader(body)))
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("无解应返回 422，实际 %d：%s", rec.Code, rec.Body.String())
	}
	var out ShadowResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if out.OK || out.Kind != "infeasible" || out.Error == "" {
		t.Fatalf("无解响应异常: %+v", out)
	}
	// 非法尺寸 → 400。
	bad := `{"x":9,"y":1,"z":1,"raw":"AQ==","base":{"x":0,"y":0},"xzTop":["1"],"yzTop":["1"]}`
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/shadow/solve", bytes.NewBufferString(bad)))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("非法输入应 400，实际 %d", rec.Code)
	}
}

func BenchmarkShadowWorstCase(b *testing.B) {
	req := ShadowRequest{
		X: 4, Y: 4, Z: 8,
		Raw:   make([]byte, 4*4*8),
		Base:  ShadowBase{X: 0, Y: 0},
		XZTop: []string{},
		YZTop: []string{},
	}
	for i := range req.Raw {
		req.Raw[i] = 1
	}
	for z := 0; z < 8; z++ {
		req.XZTop = append(req.XZTop, "1111")
		req.YZTop = append(req.YZTop, "1111")
	}
	// 上面按 z 递增追加会让顶行序颠倒；求解器只关心行序约定，
	// 全黑情况下无差异。
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		resp, err := solveShadowRequest(req)
		if err != nil {
			b.Fatal(err)
		}
		b.Logf("cost=%d elapsed-check", resp.Cost)
	}
}

func TestShadowWorstCaseTiming(t *testing.T) {
	req := ShadowRequest{
		X: 4, Y: 4, Z: 8,
		Raw:   make([]byte, 128),
		Base:  ShadowBase{X: 0, Y: 0},
		XZTop: make([]string, 8),
		YZTop: make([]string, 8),
	}
	for i := range req.Raw {
		req.Raw[i] = 1
	}
	for i := 0; i < 8; i++ {
		req.XZTop[i] = "1111"
		req.YZTop[i] = "1111"
	}
	start := time.Now()
	resp, err := solveShadowRequest(req)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("worst case 4x4x8 all-black cost=%d time=%s raw255=%d", resp.Cost, time.Since(start), count255(resp.Raw))
}

func count255(b []byte) int {
	n := 0
	for _, v := range b {
		if v == 255 {
			n++
		}
	}
	return n
}
