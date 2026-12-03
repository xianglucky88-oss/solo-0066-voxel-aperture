package workbench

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

func detvClose(t *testing.T, name string, got, want, tol float64) {
	t.Helper()
	if math.IsNaN(got) || math.IsInf(got, 0) || math.Abs(got-want) > tol {
		t.Fatalf("%s = %.17g，期望 %.17g（绝对容差 %g）", name, got, want, tol)
	}
}

func detvAxisCalibration(zNear, zFar float64) ([4]DetectorPoint, [4]DetectorPoint) {
	near := [4]DetectorPoint{
		{X: 0, Y: 0, Z: zNear}, // TL
		{X: 1, Y: 0, Z: zNear}, // TR
		{X: 0, Y: 1, Z: zNear}, // BL
		{X: 1, Y: 1, Z: zNear}, // BR
	}
	far := [4]DetectorPoint{
		{X: 0, Y: 0, Z: zFar},
		{X: 1, Y: 0, Z: zFar},
		{X: 0, Y: 1, Z: zFar},
		{X: 1, Y: 1, Z: zFar},
	}
	return near, far
}

func detvImages(n int, sample, dark, blank uint16) DetectorRequest {
	req := DetectorRequest{
		Width:       n,
		Height:      1,
		Q:           0,
		Attenuation: 0,
		ZMin:        0,
		ZMax:        1,
		Sample:      DetectorImage{Values: make([]uint16, n)},
		Dark:        DetectorImage{Values: make([]uint16, n)},
		Blank:       DetectorImage{Values: make([]uint16, n)},
	}
	for i := 0; i < n; i++ {
		req.Sample.Values[i] = sample
		req.Dark.Values[i] = dark
		req.Blank.Values[i] = blank
	}
	req.Near, req.Far = detvAxisCalibration(2, -1)
	return req
}

func TestDetectorQuadValidation(t *testing.T) {
	near, far := detvAxisCalibration(2, -1)
	if err := validateDetectorCalibration(DetectorRequest{Near: near, Far: far}); err != nil {
		t.Fatalf("轴对齐严格凸标定应有效：%v", err)
	}

	badNear := near
	badNear[0].Z = 1
	if err := validateDetectorCalibration(DetectorRequest{Near: badNear, Far: far}); err == nil {
		t.Fatal("近端角 Z=1 必须因不满足严格大于 1 而失败")
	}
	badFar := far
	badFar[1].Z = 0
	if err := validateDetectorCalibration(DetectorRequest{Near: near, Far: badFar}); err == nil {
		t.Fatal("远端角 Z=0 必须因不满足严格小于 0 而失败")
	}

	// Supplied BL/BR labels are swapped, making TL->TR->BR->BL a bow-tie.
	badOrder := [4]DetectorPoint{
		{X: 0, Y: 0, Z: 2},
		{X: 1, Y: 0, Z: 2},
		{X: 1, Y: 1, Z: 2}, // supplied BL but geometrically BR
		{X: 0, Y: 1, Z: 2}, // supplied BR but geometrically BL
	}
	if err := validateDetectorQuad("乱序面", badOrder); err == nil {
		t.Fatal("自交/乱序四边形必须校验失败")
	}

	collinear := [4]DetectorPoint{
		{X: 0, Y: 0, Z: 2}, {X: 1, Y: 0, Z: 2},
		{X: 2, Y: 0, Z: 2}, {X: 3, Y: 0, Z: 2},
	}
	if err := validateDetectorQuad("共线面", collinear); err == nil {
		t.Fatal("共线四点不能构成严格凸四边形")
	}

	nonPlanar := [4]DetectorPoint{
		{X: 0, Y: 0, Z: 2}, {X: 1, Y: 0, Z: 2},
		{X: 0, Y: 1, Z: 2}, {X: 1, Y: 1, Z: 2.5},
	}
	if err := validateDetectorQuad("非共面面", nonPlanar); err == nil {
		t.Fatal("非共面四角必须校验失败")
	}

	if _, err := SolveDetectorRequest(func() DetectorRequest {
		r := detvImages(1, 30000, 1000, 60000)
		r.Q = 0.7
		return r
	}()); err == nil {
		t.Fatal("q=0.7 超出 [0,0.5] 必须报错")
	}
}

func TestDetectorBilinearPixelCenter(t *testing.T) {
	q, _ := detvAxisCalibration(2, -1)
	p := detectorBilinear(q, 0.5, 0.5)
	detvClose(t, "bilinear x", p.X, 0.5, 1e-15)
	detvClose(t, "bilinear y", p.Y, 0.5, 1e-15)
	detvClose(t, "bilinear z", p.Z, 2, 1e-15)

	tl := detectorBilinear(q, 0, 0)
	if tl.X != 0 || tl.Y != 0 || tl.Z != 2 {
		t.Fatalf("左上角权重错误：%+v", tl)
	}
	br := detectorBilinear(q, 1, 1)
	if br.X != 1 || br.Y != 1 || br.Z != 2 {
		t.Fatalf("右下角权重错误：%+v", br)
	}
}

func TestDetectorConstantDensityMidpointTransmission(t *testing.T) {
	req := detvImages(1, 30000, 1000, 60000)
	req.Attenuation = 2
	req.Density = &DetectorDensity{
		X: 2, Y: 2, Z: 2,
		Values: []float64{
			0.5, 0.5, 0.5, 0.5,
			0.5, 0.5, 0.5, 0.5,
		},
	}
	res, err := SolveDetectorRequest(req)
	if err != nil {
		t.Fatal(err)
	}
	// Segment z∈[0,1] has length 1; step=.75 gives 2 midpoint subsegments,
	// total sampled dt=1. optical = 2*0.5*1 = 1.
	detvClose(t, "initial exposure", res.InitialExposure[0], math.Exp(-1), 1e-14)
	detvClose(t, "single-column forecast", res.Forecast[0], math.Exp(-1), 1e-14)
	wantCorrected := float64(30000-1000) / float64(60000-1000)
	detvClose(t, "corrected", res.Corrected[0], wantCorrected, 1e-15)
	detvClose(t, "residual", res.Residual[0], wantCorrected-math.Exp(-1), 1e-15)
	if res.Missing[0] || !res.ResidualAvailable[0] || res.MissingCount != 0 {
		t.Fatal("正常区间像素不应缺测")
	}
}

func TestDetectorRowCollectionAnalyticAndConservation(t *testing.T) {
	got := detectorCollectRow([]float64{1, 0, 0}, 0.5)
	want := []float64{0.7333333333333333, 0.2, 0.06666666666666667}
	for i := range want {
		detvClose(t, "W3 q=.5 destination", got[i], want[i], 1e-12)
	}

	if got0 := detectorCollectRow([]float64{0.2, 0.8}, 0); len(got0) != 2 || got0[0] != 0.2 || got0[1] != 0.8 {
		t.Fatalf("q=0 必须原样收集：%v", got0)
	}
	one := detectorCollectRow([]float64{0.37}, 0.5)
	if one[0] != 0.37 {
		t.Fatalf("单列不得外流：%v", one)
	}

	rng := rand.New(rand.NewSource(20261203))
	for _, q := range []float64{0, 0.01, 0.1, 0.25, 0.49, 0.5} {
		for n := 1; n <= 37; n++ {
			e := make([]float64, n)
			sumIn := 0.0
			for i := range e {
				e[i] = rng.Float64()
				sumIn += e[i]
			}
			f := detectorCollectRow(e, q)
			sumOut := 0.0
			for i, v := range f {
				if v < -1e-12 || math.IsNaN(v) {
					t.Fatalf("q=%v n=%d 预报出现非法值 %v", q, n, f)
				}
				sumOut += v
				_ = i
			}
			detvClose(t, "mass conservation", sumOut, sumIn, 1e-10*math.Max(1, sumIn))
		}
	}
}

func TestDetectorMissingPixelStillExchanges(t *testing.T) {
	req := DetectorRequest{
		Width: 2, Height: 1, Q: 0.5, Attenuation: 1,
		ZMin: 0, ZMax: 1,
		Sample: DetectorImage{Values: []uint16{30000, 30000}},
		Dark:   DetectorImage{Values: []uint16{1000, 1000}},
		Blank:  DetectorImage{Values: []uint16{1000, 60000}}, // pixel0 B<=D missing
	}
	req.Near, req.Far = detvAxisCalibration(2, -1)
	// Density varies only with X: grid x values 0 and 1, constant in Y/Z.
	vals := make([]float64, 2*2*2)
	for z := 0; z < 2; z++ {
		for y := 0; y < 2; y++ {
			vals[0+2*(y+2*z)] = 0
			vals[1+2*(y+2*z)] = 1
		}
	}
	req.Density = &DetectorDensity{X: 2, Y: 2, Z: 2, Values: vals}

	res, err := SolveDetectorRequest(req)
	if err != nil {
		t.Fatal(err)
	}
	e00 := math.Exp(-0.25)
	e01 := math.Exp(-0.75)
	detvClose(t, "initial missing-side pixel", res.InitialExposure[0], e00, 1e-13)
	detvClose(t, "initial valid-side pixel", res.InitialExposure[1], e01, 1e-13)
	wantF0 := 0.75*e00 + 0.25*e01
	wantF1 := 0.25*e00 + 0.75*e01
	detvClose(t, "missing pixel forecast receives exchange", res.Forecast[0], wantF0, 1e-12)
	detvClose(t, "valid pixel forecast exchange", res.Forecast[1], wantF1, 1e-12)
	if !res.Missing[0] || res.Missing[1] || res.MissingCount != 1 || res.AvailableCount != 1 {
		t.Fatalf("缺测掩码错误：missing=%v count=%d available=%d", res.Missing, res.MissingCount, res.AvailableCount)
	}
	if res.ResidualAvailable[0] || res.Residual[0] != 0 {
		t.Fatal("缺测像素不应有可用残差")
	}
	wantCorrected := float64(30000-1000) / float64(60000-1000)
	detvClose(t, "available residual", res.Residual[1], wantCorrected-wantF1, 1e-14)
}

func TestDetectorCorrectionBoundaryRules(t *testing.T) {
	req := detvImages(4, 30000, 1000, 50000)
	req.Q = 0
	req.Sample.Values = []uint16{30000, 30000, 999, 50001}
	req.Dark.Values = []uint16{1000, 2000, 1000, 1000}
	req.Blank.Values = []uint16{50000, 1000, 50000, 50000}
	res, err := SolveDetectorRequest(req)
	if err != nil {
		t.Fatal(err)
	}
	// i0 valid; i1 blank<=dark; i2 sample<dark; i3 sample>blank.
	wantMissing := []bool{false, true, true, true}
	for i, want := range wantMissing {
		if res.Missing[i] != want {
			t.Fatalf("pixel %d missing = %v，期望 %v", i, res.Missing[i], want)
		}
	}
	if res.MissingCount != 3 || res.AvailableCount != 1 {
		t.Fatalf("计数错误 missing=%d available=%d", res.MissingCount, res.AvailableCount)
	}
	wantT := float64(30000-1000) / float64(50000-1000)
	detvClose(t, "valid correction", res.Corrected[0], wantT, 1e-15)
	detvClose(t, "valid residual q0 no density", res.Residual[0], wantT-1, 1e-15)
}

func TestDetectorUIAssetsAndRoot(t *testing.T) {
	handler := Handler()
	for _, path := range []string{"/", "/detector.html", "/detector.js", "/detector.css", "/volume.html", "/app.js"} {
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code != http.StatusOK || rec.Body.Len() == 0 {
			t.Fatalf("%s: HTTP %d body=%d", path, rec.Code, rec.Body.Len())
		}
	}
	root := httptest.NewRecorder()
	handler.ServeHTTP(root, httptest.NewRequest(http.MethodGet, "/", nil))
	if !bytes.Contains(root.Body.Bytes(), []byte("/detector.js")) || !bytes.Contains(root.Body.Bytes(), []byte("探测器实拍与预报对照")) {
		t.Fatal("根页面应直接载入探测器对照台")
	}
	oldPage := httptest.NewRecorder()
	handler.ServeHTTP(oldPage, httptest.NewRequest(http.MethodGet, "/volume.html", nil))
	if !bytes.Contains(oldPage.Body.Bytes(), []byte("/app.js")) {
		t.Fatal("原有体绘制台页面应保留在 /volume.html")
	}
}

func TestDetectorHTTPDemoWorkflowAndInvalidError(t *testing.T) {
	handler := Handler()
	demoResp := httptest.NewRecorder()
	handler.ServeHTTP(demoResp, httptest.NewRequest(http.MethodGet, "/api/detector/demo", nil))
	if demoResp.Code != http.StatusOK {
		t.Fatalf("demo HTTP %d: %s", demoResp.Code, demoResp.Body.String())
	}
	var demo DetectorRequest
	if err := json.NewDecoder(demoResp.Body).Decode(&demo); err != nil {
		t.Fatal(err)
	}
	if demo.Width != 24 || demo.Height != 24 || len(demo.Density.Values) != 16*16*16 {
		t.Fatalf("演示请求结构异常：%dx%d density=%d", demo.Width, demo.Height, len(demo.Density.Values))
	}
	body, err := json.Marshal(demo)
	if err != nil {
		t.Fatal(err)
	}
	runResp := httptest.NewRecorder()
	handler.ServeHTTP(runResp, httptest.NewRequest(http.MethodPost, "/api/detector/run", bytes.NewReader(body)))
	if runResp.Code != http.StatusOK {
		t.Fatalf("run HTTP %d: %s", runResp.Code, runResp.Body.String())
	}
	var out DetectorResult
	if err := json.NewDecoder(runResp.Body).Decode(&out); err != nil {
		t.Fatal(err)
	}
	if out.Count != 576 || len(out.Forecast) != 576 || len(out.InitialExposure) != 576 {
		t.Fatalf("输出数组长度错误 count=%d", out.Count)
	}
	if out.MissingCount != 10 || out.AvailableCount != 566 {
		t.Fatalf("演示缺测计数错误：%d/%d", out.MissingCount, out.AvailableCount)
	}
	for i, f := range out.Forecast {
		if math.IsNaN(f) || f < 0 || f > 1+1e-12 {
			t.Fatalf("forecast[%d]=%v 超出 [0,1]", i, f)
		}
		if out.ResidualAvailable[i] {
			detvClose(t, "HTTP residual consistency", out.Residual[i], out.Corrected[i]-out.Forecast[i], 1e-12)
		} else if out.Residual[i] != 0 {
			t.Fatalf("缺测残差必须为零占位，i=%d got %v", i, out.Residual[i])
		}
	}

	bad := demo
	bad.Near[0].Z = 0.5
	badBody, _ := json.Marshal(bad)
	badResp := httptest.NewRecorder()
	handler.ServeHTTP(badResp, httptest.NewRequest(http.MethodPost, "/api/detector/run", bytes.NewReader(badBody)))
	if badResp.Code != http.StatusBadRequest {
		t.Fatalf("非法标定应返回 400，实际 %d body=%s", badResp.Code, badResp.Body.String())
	}
	var errOut map[string]any
	if err := json.Unmarshal(badResp.Body.Bytes(), &errOut); err != nil || errOut["ok"] != false || errOut["error"] == "" {
		t.Fatalf("错误响应结构异常：%s", badResp.Body.String())
	}

	// Alias route and Chinese-key wire decoding.
	aliasReq := map[string]any{
		"宽度": 2, "height": 1,
		"样品": base64.StdEncoding.EncodeToString(encodeDetectorU16LE([]uint16{30000, 30000})),
		"暗场": base64.StdEncoding.EncodeToString(encodeDetectorU16LE([]uint16{1000, 1000})),
		"空束": base64.StdEncoding.EncodeToString(encodeDetectorU16LE([]uint16{60000, 60000})),
		"近端": []any{
			map[string]any{"x": 0, "y": 0, "z": 2}, map[string]any{"x": 1, "y": 0, "z": 2},
			map[string]any{"x": 0, "y": 1, "z": 2}, map[string]any{"x": 1, "y": 1, "z": 2},
		},
		"远端": []any{
			map[string]any{"x": 0, "y": 0, "z": -1}, map[string]any{"x": 1, "y": 0, "z": -1},
			map[string]any{"x": 0, "y": 1, "z": -1}, map[string]any{"x": 1, "y": 1, "z": -1},
		},
		"q": 0, "attenuation": 0,
	}
	aliasBody, _ := json.Marshal(aliasReq)
	decoded, err := DecodeDetectorRequestJSON(aliasBody)
	if err != nil {
		t.Fatal(err)
	}
	if decoded.Width != 2 || len(decoded.Sample.Raw) != 4 {
		t.Fatalf("中文/别名解码错误：width=%d raw=%d", decoded.Width, len(decoded.Sample.Raw))
	}
	aliasResp := httptest.NewRecorder()
	handler.ServeHTTP(aliasResp, httptest.NewRequest(http.MethodPost, "/api/detector/compare", bytes.NewReader(aliasBody)))
	if aliasResp.Code != http.StatusOK {
		t.Fatalf("别名路由 HTTP %d: %s", aliasResp.Code, aliasResp.Body.String())
	}
}
