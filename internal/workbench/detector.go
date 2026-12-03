package workbench

import (
	"fmt"
	"math"
	"strings"
)

// DetectorPoint is a calibration corner in the normalized world coordinate
// system used by the volume workbench. Z is the beam axis: the proximal face
// is on the Z>1 side and the distal face on the Z<0 side.
type DetectorPoint struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
	Z float64 `json:"z"`
}

// DetectorImage is one row-major, same-size 16-bit detector image.
//
// Raw contains the original little/big-endian bytes supplied through JSON or
// a file upload. Values is the decoded pixel array and is preferred when the
// caller constructs the request directly in Go.
type DetectorImage struct {
	Values []uint16 `json:"values,omitempty"`
	Raw    []byte   `json:"raw,omitempty"`
	Endian string   `json:"endian,omitempty"`
}

// DetectorRequest is the canonical request for the detector comparison.
//
// Near/Far each contain four corners in the caller's declared order:
// top-left, top-right, bottom-left, bottom-right. The convexity check uses
// the required cyclic order TL -> TR -> BR -> BL internally.
type DetectorRequest struct {
	Width  int `json:"width"`
	Height int `json:"height"`
	// ImageEndian is "little" (default) or "big" for Raw uint16 images.
	ImageEndian string `json:"imageEndian,omitempty"`

	Sample DetectorImage `json:"sample"`
	Dark   DetectorImage `json:"dark"`
	Blank  DetectorImage `json:"blank"`

	Near [4]DetectorPoint `json:"near"`
	Far  [4]DetectorPoint `json:"far"`

	// Q is the horizontal transfer probability parameter in [0,0.5].
	Q float64 `json:"q"`
	// Attenuation is the scalar k in mu = k * density.
	Attenuation float64 `json:"attenuation"`

	Density *DetectorDensity `json:"density,omitempty"`

	// ZMin/ZMax define the Z crop. The default crop is [0,1]. A scalar clip
	// alias supplied by the wire layer means [0, clip].
	ZMin float64 `json:"zMin"`
	ZMax float64 `json:"zMax"`
}

// DetectorDensity is an optional scalar density grid. Values are already in
// density units; integer RAW inputs are normalized to [0,1] by the wire
// decoder. Grid order is X fastest, then Y, then Z.
type DetectorDensity struct {
	X      int       `json:"x"`
	Y      int       `json:"y"`
	Z      int       `json:"z"`
	Values []float64 `json:"values"`
}

// DetectorResult contains both machine-readable arrays and presentation
// statistics. All pixel arrays are row-major with index y*Width+x.
type DetectorResult struct {
	OK    bool   `json:"ok"`
	Kind  string `json:"kind,omitempty"`
	Error string `json:"error,omitempty"`

	Width       int     `json:"width"`
	Height      int     `json:"height"`
	Count       int     `json:"count"`
	Q           float64 `json:"q"`
	Attenuation float64 `json:"attenuation"`
	ZMin        float64 `json:"zMin"`
	ZMax        float64 `json:"zMax"`

	// InitialExposure is E0 before the horizontal collection exchange.
	InitialExposure []float64 `json:"initialExposure"`
	// Forecast is the final collected forecast after the absorbing exchange.
	Forecast []float64 `json:"forecast"`
	// Corrected is (Sample-Dark)/(Blank-Dark) for available pixels and zero
	// for missing pixels; Missing is the authoritative mask.
	Corrected []float64 `json:"corrected"`
	Missing   []bool    `json:"missing"`
	// Residual is Corrected-Forecast for available pixels and zero otherwise.
	Residual          []float64 `json:"residual"`
	ResidualAvailable []bool    `json:"residualAvailable"`

	MissingCount   int     `json:"missingCount"`
	AvailableCount int     `json:"availableCount"`
	InitialMin     float64 `json:"initialMin"`
	InitialMax     float64 `json:"initialMax"`
	ForecastMin    float64 `json:"forecastMin"`
	ForecastMax    float64 `json:"forecastMax"`
	CorrectedMin   float64 `json:"correctedMin"`
	CorrectedMax   float64 `json:"correctedMax"`
	ResidualMin    float64 `json:"residualMin"`
	ResidualMax    float64 `json:"residualMax"`

	// Geometry is returned so the UI/debugger can inspect the exact rays.
	NearPoints []DetectorPoint `json:"nearPoints,omitempty"`
	FarPoints  []DetectorPoint `json:"farPoints,omitempty"`
	RayA       []DetectorPoint `json:"rayCropStart,omitempty"`
	RayB       []DetectorPoint `json:"rayCropEnd,omitempty"`

	ElapsedMS int64 `json:"elapsedMs,omitempty"`
}

type detectorError struct {
	kind string
	msg  string
}

func (e *detectorError) Error() string { return e.msg }

func detectorInvalid(format string, args ...any) error {
	return &detectorError{kind: "invalid", msg: fmt.Sprintf(format, args...)}
}

func detectorFiniteFloat(x float64) bool {
	return !math.IsNaN(x) && !math.IsInf(x, 0)
}

func detectorFinite(p DetectorPoint) bool {
	return detectorFiniteFloat(p.X) && detectorFiniteFloat(p.Y) && detectorFiniteFloat(p.Z)
}

type d3 struct{ x, y, z float64 }

func d3From(p DetectorPoint) d3 { return d3{p.X, p.Y, p.Z} }
func (a d3) sub(b d3) d3        { return d3{a.x - b.x, a.y - b.y, a.z - b.z} }
func (a d3) add(b d3) d3        { return d3{a.x + b.x, a.y + b.y, a.z + b.z} }
func (a d3) scale(f float64) d3 { return d3{a.x * f, a.y * f, a.z * f} }
func (a d3) dot(b d3) float64   { return a.x*b.x + a.y*b.y + a.z*b.z }
func (a d3) cross(b d3) d3 {
	return d3{
		a.y*b.z - a.z*b.y,
		a.z*b.x - a.x*b.z,
		a.x*b.y - a.y*b.x,
	}
}
func (a d3) norm() float64 { return math.Sqrt(a.dot(a)) }

// validateDetectorQuad checks the four supplied corners as TL, TR, BL, BR.
// The required traversal is TL -> TR -> BR -> BL and must be a strictly
// convex, non-degenerate planar quadrilateral.
func validateDetectorQuad(name string, q [4]DetectorPoint) error {
	for i, p := range q {
		if !detectorFinite(p) {
			return detectorInvalid("%s第 %d 个角点包含非有限坐标", name, i+1)
		}
	}

	// Sequence in required cyclic traversal: TL(q0), TR(q1), BR(q3), BL(q2).
	order := [4]int{0, 1, 3, 2}
	p := [4]d3{d3From(q[order[0]]), d3From(q[order[1]]), d3From(q[order[2]]), d3From(q[order[3]])}
	edge := [4]d3{
		p[1].sub(p[0]), // TL -> TR
		p[2].sub(p[1]), // TR -> BR
		p[3].sub(p[2]), // BR -> BL
		p[0].sub(p[3]), // BL -> TL
	}
	scale := 0.0
	for _, e := range edge {
		scale = math.Max(scale, e.norm())
	}
	if scale == 0 {
		return detectorInvalid("%s四边形所有边长度均为零，不是严格凸四边形", name)
	}
	lengthTol := 1e-12 * scale
	for i, e := range edge {
		if e.norm() <= lengthTol {
			return detectorInvalid("%s四边形存在重合或零长度边（第 %d 条边），不是严格凸四边形", name, i+1)
		}
	}

	turn0 := edge[0].cross(edge[1])
	turnScale := turn0.norm()
	if turnScale <= 1e-12*scale*scale {
		return detectorInvalid("%s四点共线或三角形退化，不能构成严格凸四边形", name)
	}
	normal := turn0.scale(1 / turnScale)

	// Coplanarity of the fourth cyclic point with the plane through the first
	// three traversal points.
	planeDistance := p[3].sub(p[0]).dot(normal)
	if math.Abs(planeDistance) > 1e-8*scale {
		return detectorInvalid("%s四角不共面（平面偏差 %g，尺度 %g）", name, planeDistance, scale)
	}

	// Every turn must have the same nonzero orientation. A bow-tie/self
	// intersecting ordering produces mixed signs; collinear turns produce
	// zero.
	turnTol := 1e-10 * scale * scale
	firstSign := 0.0
	for i := 0; i < 4; i++ {
		turn := edge[i].cross(edge[(i+1)%4])
		signed := turn.dot(normal)
		if math.Abs(signed) <= turnTol {
			return detectorInvalid("%s在第 %d 个顶点处出现共线/零转角，必须严格凸", name, i+1)
		}
		if firstSign == 0 {
			firstSign = signed
		} else if signed*firstSign <= 0 {
			return detectorInvalid("%s绕行方向发生反转，TL→TR→BR→BL 不是严格凸四边形", name)
		}
	}
	return nil
}

func validateDetectorCalibration(req DetectorRequest) error {
	if err := validateDetectorQuad("近端标定面", req.Near); err != nil {
		return err
	}
	if err := validateDetectorQuad("远端标定面", req.Far); err != nil {
		return err
	}
	for i, p := range req.Near {
		if p.Z <= 1 {
			return detectorInvalid("近端标定第 %d 个角的 Z=%g 不满足全大于 1", i+1, p.Z)
		}
	}
	for i, p := range req.Far {
		if p.Z >= 0 {
			return detectorInvalid("远端标定第 %d 个角的 Z=%g 不满足全小于 0", i+1, p.Z)
		}
	}
	return nil
}

// detectorBilinear maps normalized detector coordinates u (left→right) and
// v (top→bottom) through a face whose array order is TL, TR, BL, BR.
func detectorBilinear(q [4]DetectorPoint, u, v float64) DetectorPoint {
	w00 := (1 - u) * (1 - v) // TL
	w10 := u * (1 - v)       // TR
	w01 := (1 - u) * v       // BL
	w11 := u * v             // BR
	x := w00*q[0].X + w10*q[1].X + w01*q[2].X + w11*q[3].X
	y := w00*q[0].Y + w10*q[1].Y + w01*q[2].Y + w11*q[3].Y
	z := w00*q[0].Z + w10*q[1].Z + w01*q[2].Z + w11*q[3].Z
	return DetectorPoint{X: x, Y: y, Z: z}
}

// DetectorDensity.sample uses the same clamped trilinear convention as
// volume.interpolate: normalized coordinates in [0,1] map to grid index
// positions p*(n-1).
func (g *DetectorDensity) sample(p DetectorPoint) float64 {
	if g == nil || len(g.Values) == 0 || g.X <= 0 || g.Y <= 0 || g.Z <= 0 {
		return 0
	}
	axis := func(pv float64, n int) (int, int, float64) {
		f := math.Max(0, math.Min(1, pv)) * float64(n-1)
		a := int(math.Floor(f))
		if a > n-1 {
			a = n - 1
		}
		if a < 0 {
			a = 0
		}
		b := a + 1
		if b > n-1 {
			b = n - 1
		}
		return a, b, f - float64(a)
	}
	x0, x1, u := axis(p.X, g.X)
	y0, y1, v := axis(p.Y, g.Y)
	z0, z1, w := axis(p.Z, g.Z)
	at := func(x, y, z int) float64 {
		return g.Values[x+g.X*(y+g.Y*z)]
	}
	low := lerp(lerp(at(x0, y0, z0), at(x1, y0, z0), u),
		lerp(at(x0, y1, z0), at(x1, y1, z0), u), v)
	high := lerp(lerp(at(x0, y0, z1), at(x1, y0, z1), u),
		lerp(at(x0, y1, z1), at(x1, y1, z1), u), v)
	return lerp(low, high, w)
}

// step mirrors volume.step: the original midpoint subdivision uses
// 0.75/max(dimension-1) normalized-coordinate distance.
func (g *DetectorDensity) step() float64 {
	if g == nil {
		return 0
	}
	m := max(g.X, max(g.Y, g.Z))
	if m <= 1 {
		return 1
	}
	return 0.75 / float64(m-1)
}

// detectorCropSegment returns the positive segment of the near→far line
// inside Z∈[zMin,zMax], represented by its two endpoints. If no positive
// segment exists, ok=false and the caller treats the ray as empty (tau=1).
func detectorCropSegment(near, far DetectorPoint, zMin, zMax float64) (DetectorPoint, DetectorPoint, bool) {
	d := d3From(far).sub(d3From(near))
	if math.Abs(d.z) < 1e-14 {
		z := near.Z
		if z < zMin || z > zMax {
			return DetectorPoint{}, DetectorPoint{}, false
		}
		// Parallel to the Z crop but already inside: use the supplied line
		// segment's intersection with the crop's projection; there is no Z
		// boundary to trim. This case cannot occur for valid mandated
		// calibrations with the default crop.
		return near, far, true
	}
	tAt := func(z float64) float64 { return (z - near.Z) / d.z }
	tA := tAt(zMin)
	tB := tAt(zMax)
	tLo := math.Max(0, math.Min(tA, tB))
	tHi := math.Min(1, math.Max(tA, tB))
	if tHi <= tLo+1e-12 {
		return DetectorPoint{}, DetectorPoint{}, false
	}
	a := d3From(near).add(d.scale(tLo))
	b := d3From(near).add(d.scale(tHi))
	return DetectorPoint{a.x, a.y, a.z}, DetectorPoint{b.x, b.y, b.z}, true
}

// detectorInitialExposure integrates mu=k*rho with the same midpoint rule as
// march: ceil(length/step) equal subsegments, sample at each midpoint, and
// tau=exp(-Σ k rho dt). An empty/missing density ray is exactly 1.
func detectorInitialExposure(a, b DetectorPoint, density *DetectorDensity, k float64) float64 {
	if density == nil || len(density.Values) == 0 || k == 0 {
		return 1
	}
	delta := d3From(b).sub(d3From(a))
	length := delta.norm()
	if length <= 1e-15 {
		return 1
	}
	step := density.step()
	count := int(math.Ceil(length / step))
	if count < 1 {
		count = 1
	}
	dt := length / float64(count)
	optical := 0.0
	for i := 0; i < count; i++ {
		t := (float64(i) + 0.5) / float64(count)
		p := DetectorPoint{
			X: a.X + delta.x*t,
			Y: a.Y + delta.y*t,
			Z: a.Z + delta.z*t,
		}
		rho := density.sample(p)
		if rho < 0 {
			rho = 0
		}
		optical += k * rho * dt
	}
	tau := math.Exp(-optical)
	if math.IsNaN(tau) {
		return 1
	}
	return math.Max(0, math.Min(1, tau))
}

// detectorCollectRow solves the final absorbing collection distribution for
// one row. Let K be the surviving-transfer operator: each legal left/right
// move has probability q/2; an out-of-row move adds that share to the current
// pixel's self-loop. Collection at every visit is c=1-q. If u^(0)=E, the
// expected collected vector is F=c (I-K)^-1 E. The banded system is solved
// with Thomas elimination to machine precision.
func detectorCollectRow(e []float64, q float64) []float64 {
	n := len(e)
	out := make([]float64, n)
	if n == 0 {
		return out
	}
	if q == 0 {
		copy(out, e)
		return out
	}
	c := 1 - q
	if n == 1 {
		// Both horizontal directions are outside a one-pixel row. Both q/2
		// shares remain in place, so M=1-q=c and F=c*M^-1*E=E.
		out[0] = e[0]
		return out
	}

	diag := make([]float64, n)
	low := make([]float64, n) // low[i] = M[i][i-1]
	up := make([]float64, n)  // up[i] = M[i][i+1]
	for i := 0; i < n; i++ {
		diag[i] = 1
		if i > 0 {
			low[i] = -q / 2
		}
		if i+1 < n {
			up[i] = -q / 2
		}
		// Out-of-bounds transfer shares stay at the source pixel.
		if i == 0 {
			diag[i] -= q / 2
		}
		if i == n-1 {
			diag[i] -= q / 2
		}
	}

	cp := make([]float64, n)
	dp := make([]float64, n)
	cp[0] = up[0] / diag[0]
	dp[0] = e[0] / diag[0]
	for i := 1; i < n; i++ {
		denom := diag[i] - low[i]*cp[i-1]
		if i+1 < n {
			cp[i] = up[i] / denom
		}
		dp[i] = (e[i] - low[i]*dp[i-1]) / denom
	}
	x := make([]float64, n)
	x[n-1] = dp[n-1]
	for i := n - 2; i >= 0; i-- {
		x[i] = dp[i] - cp[i]*x[i+1]
	}
	for i := range out {
		out[i] = c * x[i]
		if math.IsNaN(out[i]) || math.IsInf(out[i], 0) {
			// Defensive: valid q guarantees a nonsingular M.
			out[i] = e[i]
		}
	}
	return out
}

func detectorDecodeImage(im DetectorImage, endian string) ([]uint16, error) {
	if len(im.Values) > 0 {
		return append([]uint16(nil), im.Values...), nil
	}
	raw := im.Raw
	if len(raw) == 0 {
		return nil, nil
	}
	if len(raw)%2 != 0 {
		return nil, detectorInvalid("16 位图像字节数为奇数（%d），无法按 uint16 行存放解析", len(raw))
	}
	if endian == "" {
		endian = im.Endian
	}
	if endian == "" {
		endian = "little"
	}
	out := make([]uint16, len(raw)/2)
	for i := range out {
		b0, b1 := raw[2*i], raw[2*i+1]
		if strings.EqualFold(endian, "big") || strings.EqualFold(endian, "be") ||
			strings.EqualFold(endian, "big-endian") || strings.EqualFold(endian, "msb") {
			out[i] = uint16(b0)<<8 | uint16(b1)
		} else {
			out[i] = uint16(b1)<<8 | uint16(b0)
		}
	}
	return out, nil
}

// SolveDetectorRequest validates the request and computes the complete
// comparison. It is the canonical Go entry point used by HTTP, CLI and tests.
func SolveDetectorRequest(req DetectorRequest) (*DetectorResult, error) {
	if req.Width <= 0 || req.Height <= 0 {
		return nil, detectorInvalid("图像宽高必须为正整数，收到 width=%d height=%d", req.Width, req.Height)
	}
	const maxSide = 16384
	if req.Width > maxSide || req.Height > maxSide {
		return nil, detectorInvalid("图像边长超过支持上限 %d", maxSide)
	}
	n := req.Width * req.Height
	if n > 64<<20 {
		return nil, detectorInvalid("图像像素数 %d 超过支持上限", n)
	}
	if math.IsNaN(req.Q) || math.IsInf(req.Q, 0) || req.Q < 0 || req.Q > 0.5 {
		return nil, detectorInvalid("交换概率 q 必须位于 [0,0.5]，收到 %v", req.Q)
	}
	if math.IsNaN(req.Attenuation) || math.IsInf(req.Attenuation, 0) || req.Attenuation < 0 {
		return nil, detectorInvalid("衰减标量必须是有限非负数，收到 %v", req.Attenuation)
	}
	if req.ZMin == 0 && req.ZMax == 0 {
		req.ZMin, req.ZMax = 0, 1
	}
	if !detectorFiniteFloat(req.ZMin) || !detectorFiniteFloat(req.ZMax) || req.ZMax <= req.ZMin {
		return nil, detectorInvalid("Z 裁切区间非法：zMin=%v zMax=%v", req.ZMin, req.ZMax)
	}
	if err := validateDetectorCalibration(req); err != nil {
		return nil, err
	}
	if req.Density != nil {
		g := req.Density
		if g.X <= 0 || g.Y <= 0 || g.Z <= 0 || len(g.Values) != g.X*g.Y*g.Z {
			return nil, detectorInvalid("密度网格尺寸与数值长度不一致：%d×%d×%d，数值 %d", g.X, g.Y, g.Z, len(g.Values))
		}
		for i, v := range g.Values {
			if !detectorFiniteFloat(v) || v < 0 {
				return nil, detectorInvalid("密度第 %d 项必须是有限非负数（收到 %v）", i, v)
			}
		}
	}

	sample, err := detectorDecodeImage(req.Sample, req.ImageEndian)
	if err != nil {
		return nil, err
	}
	dark, err := detectorDecodeImage(req.Dark, req.ImageEndian)
	if err != nil {
		return nil, err
	}
	blank, err := detectorDecodeImage(req.Blank, req.ImageEndian)
	if err != nil {
		return nil, err
	}
	if len(sample) != n || len(dark) != n || len(blank) != n {
		return nil, detectorInvalid("三张 16 位图像必须与 %d×%d=%d 像素同尺寸：样品 %d、暗场 %d、空束 %d",
			req.Width, req.Height, n, len(sample), len(dark), len(blank))
	}

	res := &DetectorResult{
		OK: true, Width: req.Width, Height: req.Height, Count: n,
		Q: req.Q, Attenuation: req.Attenuation, ZMin: req.ZMin, ZMax: req.ZMax,
		InitialExposure: make([]float64, n), Forecast: make([]float64, n),
		Corrected: make([]float64, n), Missing: make([]bool, n),
		Residual: make([]float64, n), ResidualAvailable: make([]bool, n),
		NearPoints: append([]DetectorPoint(nil), req.Near[0], req.Near[1], req.Near[2], req.Near[3]),
		FarPoints:  append([]DetectorPoint(nil), req.Far[0], req.Far[1], req.Far[2], req.Far[3]),
		RayA:       make([]DetectorPoint, n), RayB: make([]DetectorPoint, n),
	}

	// Initial exposure for every detector pixel center.
	for y := 0; y < req.Height; y++ {
		v := (float64(y) + 0.5) / float64(req.Height)
		rowStart := y * req.Width
		for x := 0; x < req.Width; x++ {
			u := (float64(x) + 0.5) / float64(req.Width)
			nearP := detectorBilinear(req.Near, u, v)
			farP := detectorBilinear(req.Far, u, v)
			i := rowStart + x
			a, b, ok := detectorCropSegment(nearP, farP, req.ZMin, req.ZMax)
			if !ok {
				res.InitialExposure[i] = 1
				res.RayA[i] = nearP
				res.RayB[i] = farP
				continue
			}
			res.RayA[i] = a
			res.RayB[i] = b
			res.InitialExposure[i] = detectorInitialExposure(a, b, req.Density, req.Attenuation)
		}
	}

	// Horizontal exchange is independent per row and never mixes rows.
	for y := 0; y < req.Height; y++ {
		start := y * req.Width
		row := res.InitialExposure[start : start+req.Width]
		collected := detectorCollectRow(row, req.Q)
		copy(res.Forecast[start:start+req.Width], collected)
	}

	// Detector correction and missing mask. Missing pixels still have their
	// forecast values because exchange was computed for the full frame.
	for i := 0; i < n; i++ {
		s, d, b := float64(sample[i]), float64(dark[i]), float64(blank[i])
		if b <= d || s < math.Min(d, b) || s > math.Max(d, b) {
			res.Missing[i] = true
			res.MissingCount++
			continue
		}
		corrected := (s - d) / (b - d)
		// Integer/rational arithmetic is exact enough; guard only NaN.
		if math.IsNaN(corrected) || math.IsInf(corrected, 0) {
			res.Missing[i] = true
			res.MissingCount++
			continue
		}
		res.Corrected[i] = corrected
		res.ResidualAvailable[i] = true
		res.AvailableCount++
		res.Residual[i] = corrected - res.Forecast[i]
	}

	setDetectorStats(res)
	return res, nil
}

func setDetectorStats(r *DetectorResult) {
	r.InitialMin, r.InitialMax = detectorMinMax(r.InitialExposure)
	r.ForecastMin, r.ForecastMax = detectorMinMax(r.Forecast)
	r.CorrectedMin, r.CorrectedMax = detectorMinMaxIf(r.Corrected, r.ResidualAvailable)
	r.ResidualMin, r.ResidualMax = detectorMinMaxIf(r.Residual, r.ResidualAvailable)
	if r.AvailableCount == 0 {
		r.CorrectedMin, r.CorrectedMax = 0, 0
		r.ResidualMin, r.ResidualMax = 0, 0
	}
}

func detectorMinMax(xs []float64) (lo, hi float64) {
	if len(xs) == 0 {
		return 0, 0
	}
	lo, hi = xs[0], xs[0]
	for _, x := range xs[1:] {
		if x < lo {
			lo = x
		}
		if x > hi {
			hi = x
		}
	}
	return
}

func detectorMinMaxIf(xs []float64, mask []bool) (lo, hi float64) {
	started := false
	for i, x := range xs {
		if i >= len(mask) || !mask[i] {
			continue
		}
		if !started {
			lo, hi = x, x
			started = true
		} else {
			lo = math.Min(lo, x)
			hi = math.Max(hi, x)
		}
	}
	if !started {
		return 0, 0
	}
	return
}

// DetectorProbe is the exact point query used by the UI and can also be used
// by API clients that prefer one pixel at a time.
type DetectorProbe struct {
	X           int     `json:"x"`
	Y           int     `json:"y"`
	Index       int     `json:"index"`
	Sample      uint16  `json:"sample"`
	Dark        uint16  `json:"dark"`
	Blank       uint16  `json:"blank"`
	Initial     float64 `json:"initialExposure"`
	Forecast    float64 `json:"forecast"`
	Corrected   float64 `json:"corrected"`
	Residual    float64 `json:"residual"`
	Missing     bool    `json:"missing"`
	HasResidual bool    `json:"hasResidual"`
}

func DetectorPointProbe(req DetectorRequest, res *DetectorResult, x, y int) (*DetectorProbe, error) {
	if x < 0 || y < 0 || x >= req.Width || y >= req.Height {
		return nil, detectorInvalid("点取坐标 (%d,%d) 超出 %d×%d 画面", x, y, req.Width, req.Height)
	}
	// Decode once through the same path to avoid duplicate image handling in
	// HTTP callers; this helper is primarily for direct Go consumers.
	sample, err := detectorDecodeImage(req.Sample, req.ImageEndian)
	if err != nil {
		return nil, err
	}
	dark, err := detectorDecodeImage(req.Dark, req.ImageEndian)
	if err != nil {
		return nil, err
	}
	blank, err := detectorDecodeImage(req.Blank, req.ImageEndian)
	if err != nil {
		return nil, err
	}
	i := y*req.Width + x
	p := &DetectorProbe{
		X: x, Y: y, Index: i,
		Sample: sample[i], Dark: dark[i], Blank: blank[i],
		Initial: res.InitialExposure[i], Forecast: res.Forecast[i],
		Corrected: res.Corrected[i], Residual: res.Residual[i],
		Missing: res.Missing[i], HasResidual: res.ResidualAvailable[i],
	}
	return p, nil
}
