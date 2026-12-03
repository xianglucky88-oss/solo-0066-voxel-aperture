package workbench

import (
	"errors"
	"image"
	"image/color"
	"math"
	"sort"
)

// PoseReport is the waterline check at one attitude.
type PoseReport struct {
	Name            string  `json:"name"`
	Axis            string  `json:"axis"`
	Angle           float64 `json:"angle"`
	Waterline       float64 `json:"waterline"`
	DisplacedVolume float64 `json:"displacedVolume"`
	Buoyancy        float64 `json:"buoyancy"`
	TotalWeight     float64 `json:"totalWeight"`
	MomentX         float64 `json:"momentX"`
	MomentY         float64 `json:"momentY"`
	AxisMoment      float64 `json:"axisMoment"`
	ForceError      float64 `json:"forceError"`
	RightingOK      bool    `json:"rightingOk"`
	Section         []byte  `json:"section"`
}

// SlotAssignment is one occupied pocket.
type SlotAssignment struct {
	Slot   int     `json:"slot"`
	X      float64 `json:"x"`
	Y      float64 `json:"y"`
	Z      float64 `json:"z"`
	Weight int     `json:"weight"`
	Mass   float64 `json:"mass"`
}

// BallastReport is the full result of the trim calibration.
type BallastReport struct {
	Feasible        bool             `json:"feasible"`
	Message         string           `json:"message,omitempty"`
	TargetWaterline float64          `json:"targetWaterline"`
	DisplacedVolume float64          `json:"displacedVolume"`
	MaterialMass    float64          `json:"materialMass"`
	BallastMass     float64          `json:"ballastMass"`
	TotalWeight     float64          `json:"totalWeight"`
	Tolerance       float64          `json:"tolerance"`
	MinRighting     float64          `json:"minRighting"`
	Tilt            float64          `json:"tilt"`
	Poses           []PoseReport     `json:"poses,omitempty"`
	Slots           []SlotAssignment `json:"slots"`
}

var (
	errNoMaterial = errors.New("浮动校样：RAW 中没有非零体素，无法建立排水外形")
)

func slotError(i int) error {
	return errors.New("浮动校样：第 " + itoa(i+1) + " 个槽位不在材料内")
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	digits := []byte{}
	for n > 0 {
		digits = append([]byte{byte('0' + n%10)}, digits...)
		n /= 10
	}
	return string(digits)
}

// poseBase holds everything about one attitude that does not depend on the
// counterweight choice.
type poseBase struct {
	name         string
	axis         int // -1 upright, 0 about X, 1 about Y
	angle        float64
	level        float64 // body-space constant normal·p = level
	planeZ       float64 // world height of the horizontal water plane
	volume       float64
	base         vec   // B*rel(world displaced centroid) - Mmat*rel(world material centroid)
	volumeCentre vec   // world displaced centroid, for the section marker
	cd           []vec // per slot: rotated offset from the box centre
}

// tiltReq is one one-sided bound on the sum of mass*coordinate for a pose.
type tiltReq struct {
	pose  int
	coord int // 0 => world Y, 1 => world X
	lower bool
	bound float64
}

type solver struct {
	part     part
	ballast  *Ballast
	b        float64 // displaced volume / buoyancy at every pose
	mmat     float64
	poses    []poseBase
	tilt     []tiltReq
	tol      float64
	minRight float64
	weights  []float64
	slots    []vec
	nodes    int
	budget   int
	maxK     int

	chosen  []int
	sumMass float64
	sumX    float64
	sumY    float64
	sumC    []float64
	found   []int
}

func rel(p vec) vec { return p.minus(boxCentre) }

func ballastSolve(r request) (*BallastReport, error) {
	b := r.Ballast
	if err := validateBallast(b); err != nil {
		return nil, err
	}
	v := volume{r.Size[0], r.Size[1], r.Size[2], r.Voxels}
	p := buildPart(v)
	if len(p.cells) == 0 {
		return nil, errNoMaterial
	}
	if idx, ok := slotsInMaterial(b, v); !ok {
		return nil, slotError(idx)
	}
	up := p.below(vec{0, 0, 1}, b.Waterline)
	if up.volume <= 1e-12 {
		return infeasibleReport(b, "目标水线未浸没任何材料，无法提供浮力。"), nil
	}
	if up.volume < p.mass-b.Tolerance {
		rep := infeasibleReport(b, "目标水线处的浮力小于材料总重，加载配重只会更重，无法平衡。")
		rep.DisplacedVolume = up.volume
		rep.MaterialMass = p.mass
		rep.TotalWeight = p.mass
		return rep, nil
	}

	s := &solver{
		part: p, ballast: b, b: up.volume, mmat: p.mass,
		tol: b.Tolerance, minRight: b.MinRighting, budget: 20_000_000,
	}
	for _, w := range b.Weights {
		s.weights = append(s.weights, w.Mass)
	}
	for _, slot := range b.Slots {
		s.slots = append(s.slots, vec{slot.X, slot.Y, slot.Z})
	}

	// Upright pose.
	s.poses = append(s.poses, poseBase{
		name: "目标水线", axis: -1, level: b.Waterline, planeZ: b.Waterline, volume: up.volume,
		base:         rel(up.centroid).scale(up.volume).minus(rel(p.centroid).scale(p.mass)),
		volumeCentre: up.centroid,
	})
	s.poses[0].cd = make([]vec, len(s.slots))
	for i, slot := range s.slots {
		s.poses[0].cd[i] = rel(slot)
	}

	// Tilted poses: keep the same displaced volume, solve the lowest plane.
	for _, axis := range []int{0, 1} {
		for _, sign := range []float64{1, -1} {
			angle := sign * b.Tilt
			bodyNormal := dirRot(axis, -angle, vec{0, 0, 1})
			level, g, ok := p.waterlineGeom(bodyNormal, up.volume)
			if !ok {
				return infeasibleReport(b, "倾转姿态下无法保持目标排水体积。"), nil
			}
			cbW := rotPoint(axis, angle, g.centroid)
			cmW := rotPoint(axis, angle, p.centroid)
			pb := poseBase{
				name: tiltName(axis, sign, b.Tilt), axis: axis, angle: angle,
				level: level, planeZ: level + .5 - bodyNormal.dot(boxCentre), volume: g.volume,
				base:         rel(cbW).scale(up.volume).minus(rel(cmW).scale(p.mass)),
				volumeCentre: cbW,
			}
			pb.cd = make([]vec, len(s.slots))
			for i, slot := range s.slots {
				pb.cd[i] = dirRot(axis, angle, rel(slot))
			}
			s.poses = append(s.poses, pb)
		}
	}
	for i := 1; i < len(s.poses); i++ {
		pb := s.poses[i]
		coord, lower, bound := tiltBound(pb, b.MinRighting)
		s.tilt = append(s.tilt, tiltReq{pose: i, coord: coord, lower: lower, bound: bound})
	}

	s.sumC = make([]float64, len(s.tilt))
	s.chosen = make([]int, len(s.slots))
	for i := range s.chosen {
		s.chosen[i] = -1
	}
	s.maxK = min(len(s.weights), len(s.slots))

	assign := s.search()
	if assign == nil {
		msg := "未找到满足平衡与回正要求的配重装法。"
		if s.nodes >= s.budget {
			msg = "搜索超出计算上限，未能确认可行的配重装法；请减少槽位或配重数量。"
		}
		rep := infeasibleReport(b, msg)
		rep.DisplacedVolume = up.volume
		rep.MaterialMass = p.mass
		rep.TotalWeight = p.mass
		return rep, nil
	}
	return s.report(assign), nil
}

func infeasibleReport(b *Ballast, msg string) *BallastReport {
	return &BallastReport{
		Feasible: false, Message: msg, TargetWaterline: b.Waterline,
		Tolerance: b.Tolerance, MinRighting: b.MinRighting, Tilt: b.Tilt,
		Slots: []SlotAssignment{},
	}
}

func tiltName(axis int, sign, tilt float64) string {
	letter := "X"
	if axis == 1 {
		letter = "Y"
	}
	if sign > 0 {
		return "绕 " + letter + " 轴 +" + fmtNum(tilt)
	}
	return "绕 " + letter + " 轴 −" + fmtNum(tilt)
}

// tiltBound turns the righting requirement into a one-sided bound on the sum
// of mass*coordinate for this pose.
//
// For roll about X by +θ, the restoring torque about X must be ≤ −minRight.
// MomentX = base.y − S, so S ≥ base.y + minRight. The other cases follow the
// same sign analysis.
func tiltBound(pb poseBase, minRight float64) (coord int, lower bool, bound float64) {
	if pb.axis == 0 {
		if pb.angle > 0 {
			return 0, true, pb.base.y + minRight
		}
		return 0, false, pb.base.y - minRight
	}
	if pb.angle > 0 {
		return 1, false, pb.base.x - minRight
	}
	return 1, true, pb.base.x + minRight
}

// search finds a feasible assignment with the fewest used weights.
func (s *solver) search() []int {
	for k := 0; k <= s.maxK; k++ {
		s.reset()
		if s.dfs(0, 0, k) {
			return s.found
		}
		if s.nodes >= s.budget {
			return nil
		}
	}
	return nil
}

func (s *solver) reset() {
	s.sumMass, s.sumX, s.sumY = 0, 0, 0
	for i := range s.sumC {
		s.sumC[i] = 0
	}
	for i := range s.chosen {
		s.chosen[i] = -1
	}
	s.found = nil
}

func (s *solver) dfs(i, used, k int) bool {
	s.nodes++
	if s.nodes > s.budget {
		return false
	}
	if used > k {
		return false
	}
	if s.ok() {
		s.found = append([]int(nil), s.chosen...)
		return true
	}
	if i >= len(s.weights) {
		return false
	}
	if used == k {
		// Every remaining weight must be skipped; nothing can change.
		return false
	}

	remaining := 0.0
	for j := i; j < len(s.weights); j++ {
		remaining += s.weights[j]
	}
	need := s.b - s.mmat
	if s.sumMass+remaining < need-s.tol {
		return false
	}
	if s.sumMass > need+s.tol {
		return false
	}

	free := make([]int, 0, len(s.chosen))
	for slot, w := range s.chosen {
		if w < 0 {
			free = append(free, slot)
		}
	}
	rest := s.weights[i:]

	// Feasibility bounds for the upright moments.
	for axis := 0; axis < 2; axis++ {
		cur, target := s.sumX, s.poses[0].base.x
		if axis == 1 {
			cur, target = s.sumY, s.poses[0].base.y
		}
		coords := make([]float64, len(free))
		for j, slot := range free {
			coords[j] = s.poses[0].cd[slot].x
			if axis == 1 {
				coords[j] = s.poses[0].cd[slot].y
			}
		}
		lo, hi := addRange(rest, coords)
		if cur+hi < target-s.tol || cur+lo > target+s.tol {
			return false
		}
	}
	// Feasibility bounds for the righting moments.
	for t, req := range s.tilt {
		coords := make([]float64, len(free))
		for j, slot := range free {
			if req.coord == 0 {
				coords[j] = s.poses[req.pose].cd[slot].y
			} else {
				coords[j] = s.poses[req.pose].cd[slot].x
			}
		}
		lo, hi := addRange(rest, coords)
		if req.lower {
			if s.sumC[t]+hi < req.bound {
				return false
			}
		} else if s.sumC[t]+lo > req.bound {
			return false
		}
	}

	if s.dfs(i+1, used, k) {
		return true
	}
	m := s.weights[i]
	for _, slot := range free {
		s.chosen[slot] = i
		s.place(slot, m, 1)
		ok := s.dfs(i+1, used+1, k)
		s.place(slot, m, -1)
		s.chosen[slot] = -1
		if ok {
			return true
		}
	}
	return false
}

func (s *solver) place(slot int, m, sign float64) {
	s.sumMass += sign * m
	s.sumX += sign * m * s.poses[0].cd[slot].x
	s.sumY += sign * m * s.poses[0].cd[slot].y
	for t, req := range s.tilt {
		v := s.poses[req.pose].cd[slot]
		if req.coord == 0 {
			s.sumC[t] += sign * m * v.y
		} else {
			s.sumC[t] += sign * m * v.x
		}
	}
}

func (s *solver) ok() bool {
	force := s.b - (s.mmat + s.sumMass)
	if math.Abs(force) > s.tol+1e-9 {
		return false
	}
	if math.Abs(s.poses[0].base.x-s.sumX) > s.tol+1e-9 {
		return false
	}
	if math.Abs(s.poses[0].base.y-s.sumY) > s.tol+1e-9 {
		return false
	}
	for t, req := range s.tilt {
		if req.lower {
			if s.sumC[t] < req.bound-1e-9 {
				return false
			}
		} else if s.sumC[t] > req.bound+1e-9 {
			return false
		}
	}
	return true
}

// addRange bounds the sum of mass*coord over every subset pairing of the
// remaining weights with free slots. Zero-occupancy slots are allowed.
func addRange(masses, coords []float64) (float64, float64) {
	ms := append([]float64(nil), masses...)
	sort.Sort(sort.Reverse(sort.Float64Slice(ms)))
	neg := []float64{}
	pos := []float64{}
	for _, c := range coords {
		if c < 0 {
			neg = append(neg, c)
		} else if c > 0 {
			pos = append(pos, c)
		}
	}
	sort.Float64s(neg)                              // most negative first
	sort.Sort(sort.Reverse(sort.Float64Slice(pos))) // largest first
	lo, hi := 0.0, 0.0
	for i := 0; i < len(ms) && i < len(neg); i++ {
		lo += ms[i] * neg[i]
	}
	for i := 0; i < len(ms) && i < len(pos); i++ {
		hi += ms[i] * pos[i]
	}
	return lo, hi
}

// report builds the final calibrated result for a feasible assignment.
func (s *solver) report(assign []int) *BallastReport {
	ballastMass := 0.0
	slots := []SlotAssignment{}
	for slot, wi := range assign {
		if wi < 0 {
			continue
		}
		m := s.weights[wi]
		ballastMass += m
		ref := s.ballast.Slots[slot]
		slots = append(slots, SlotAssignment{Slot: slot + 1, X: ref.X, Y: ref.Y, Z: ref.Z, Weight: wi + 1, Mass: m})
	}
	total := s.mmat + ballastMass
	out := &BallastReport{
		Feasible: true, TargetWaterline: s.ballast.Waterline,
		DisplacedVolume: s.b, MaterialMass: s.mmat, BallastMass: ballastMass,
		TotalWeight: total, Tolerance: s.tol, MinRighting: s.minRight, Tilt: s.ballast.Tilt,
		Slots: slots,
	}
	for _, pb := range s.poses {
		d := pb.base
		for slot, wi := range assign {
			if wi >= 0 {
				d = d.minus(pb.cd[slot].scale(s.weights[wi]))
			}
		}
		rep := PoseReport{
			Name: pb.name, Axis: axisName(pb.axis), Angle: pb.angle,
			Waterline: pb.planeZ, DisplacedVolume: pb.volume,
			Buoyancy: s.b, TotalWeight: total,
			MomentX: d.y, MomentY: -d.x, ForceError: s.b - total,
		}
		switch pb.axis {
		case 0:
			rep.AxisMoment = d.y
			rep.RightingOK = rightingOK(d.y, pb.angle, s.minRight)
		case 1:
			rep.AxisMoment = -d.x
			rep.RightingOK = rightingOK(-d.x, pb.angle, s.minRight)
		default:
			rep.RightingOK = math.Abs(d.x) <= s.tol && math.Abs(d.y) <= s.tol
		}
		rep.Section = sectionPNG(s.part, pb)
		out.Poses = append(out.Poses, rep)
	}
	return out
}

func axisName(axis int) string {
	switch axis {
	case 0:
		return "X"
	case 1:
		return "Y"
	default:
		return "Z"
	}
}

func rightingOK(moment, angle, minRight float64) bool {
	if angle > 0 {
		return moment <= -minRight+1e-9
	}
	return moment >= minRight-1e-9
}

// sectionPNG renders the waterline cross-section: the horizontal plane
// Z=level seen from above, fitted to the rotating body, with a marker at the
// centre of buoyancy.
func sectionPNG(p part, pb poseBase) []byte {
	const size = 200
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	back := color.NRGBA{16, 25, 29, 255}
	body := color.NRGBA{96, 184, 204, 255}
	edge := color.NRGBA{150, 210, 225, 255}
	mark := color.NRGBA{255, 158, 82, 255}
	x0, x1, y0, y1 := worldExtent(p, pb)
	span := max(x1-x0, y1-y0)
	if span < 1e-6 {
		span = 1
	}
	cx, cy := (x0+x1)/2, (y0+y1)/2
	scale := span * 1.08 // small margin
	for y := 0; y < size; y++ {
		wy := cy - scale*.5 + scale*(float64(y)+.5)/size
		for x := 0; x < size; x++ {
			wx := cx - scale*.5 + scale*(float64(x)+.5)/size
			q := vec{wx, wy, pb.planeZ}
			if pb.axis >= 0 {
				q = rotPoint(pb.axis, -pb.angle, q)
			}
			c := back
			if p.contains(q) {
				c = body
				step := 1.5 * scale / size
				if !p.contains(q.plus(vec{step, 0, 0})) || !p.contains(q.plus(vec{0, step, 0})) {
					c = edge
				}
			}
			img.SetNRGBA(x, y, c)
		}
	}
	px := (pb.volumeCentre.x - (cx - scale*.5)) / scale * size
	py := ((cy + scale*.5) - pb.volumeCentre.y) / scale * size
	marker(img, px, py, mark)
	data, err := pngBytes(img)
	if err != nil {
		return nil
	}
	return data
}

// worldExtent returns the XY bounding box of the rotated part.
func worldExtent(p part, pb poseBase) (x0, x1, y0, y1 float64) {
	x0, y0 = math.Inf(1), math.Inf(1)
	x1, y1 = math.Inf(-1), math.Inf(-1)
	for i := 0; i < 8; i++ {
		q := vec{p.lo.x, p.lo.y, p.lo.z}
		if i&4 != 0 {
			q.x = p.hi.x
		}
		if i&2 != 0 {
			q.y = p.hi.y
		}
		if i&1 != 0 {
			q.z = p.hi.z
		}
		if pb.axis >= 0 {
			q = rotPoint(pb.axis, pb.angle, q)
		}
		x0, x1 = min(x0, q.x), max(x1, q.x)
		y0, y1 = min(y0, q.y), max(y1, q.y)
	}
	return
}

func marker(img *image.NRGBA, cx, cy float64, c color.NRGBA) {
	x, y := int(cx), int(cy)
	for d := -3; d <= 3; d++ {
		for _, p := range [][2]int{{x + d, y}, {x, y + d}} {
			if p[0] >= 0 && p[1] >= 0 && p[0] < img.Bounds().Dx() && p[1] < img.Bounds().Dy() {
				img.SetNRGBA(p[0], p[1], c)
			}
		}
	}
}

// dirRot rotates a direction (no translation) about X or Y.
func dirRot(axis int, angle float64, d vec) vec {
	a := angle * math.Pi / 180
	c, s := math.Cos(a), math.Sin(a)
	if axis == 0 {
		return vec{d.x, c*d.y - s*d.z, s*d.y + c*d.z}
	}
	return vec{c*d.x + s*d.z, d.y, -s*d.x + c*d.z}
}

// rotPoint rotates a point about the box centre.
func rotPoint(axis int, angle float64, p vec) vec {
	return dirRot(axis, angle, rel(p)).plus(boxCentre)
}

func fmtNum(f float64) string {
	neg := f < 0
	if neg {
		f = -f
	}
	n := int(math.Round(f * 100))
	s := itoa(n/100) + "." + pad2(n%100)
	return s
}

func pad2(n int) string {
	if n < 10 {
		return "0" + itoa(n)
	}
	return itoa(n)
}
