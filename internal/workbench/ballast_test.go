package workbench

import (
	"math"
	"testing"
)

// solidBlock returns a request with a solid box of voxels.
func solidBlock(nx, ny, nz int, density byte) volume {
	data := make([]byte, nx*ny*nz)
	for i := range data {
		data[i] = density
	}
	return volume{nx, ny, nz, data}
}

func TestPartVolumeAndTiltLowestPlane(t *testing.T) {
	v := solidBlock(8, 8, 8, 255)
	p := buildPart(v)
	if math.Abs(p.mass-1) > 1e-9 {
		t.Fatalf("unit cube mass %v", p.mass)
	}
	// Upright displacement at the mid plane must be half the cube.
	half := p.below(vec{0, 0, 1}, .5)
	if math.Abs(half.volume-.5) > 1e-9 {
		t.Fatalf("half displacement %v", half.volume)
	}
	// A 45-degree plane through the centre displaces half the cube too.
	inv := math.Sqrt2 / 2
	norm := vec{0, inv, inv}
	_, g, ok := p.waterlineGeom(norm, .5)
	if !ok {
		t.Fatal("waterline not found")
	}
	if math.Abs(g.volume-.5) > 1e-6 {
		t.Fatalf("tilted displacement %v", g.volume)
	}
}

func TestBoxBelowMatchesMonteCarlo(t *testing.T) {
	centre := vec{.3, .4, .5}
	half := vec{.05, .06, .07}
	normal := vec{.3, -.5, .8}.unit()
	level := normal.dot(centre) + .01
	vol, cen := boxBelow(centre, half, normal, level)
	// Deterministic stratified estimate.
	const step = 60
	inside, sumX, sumY, sumZ := 0, 0.0, 0.0, 0.0
	for i := 0; i < step; i++ {
		for j := 0; j < step; j++ {
			for k := 0; k < step; k++ {
				p := vec{
					centre.x - half.x + 2*half.x*(float64(i)+.5)/step,
					centre.y - half.y + 2*half.y*(float64(j)+.5)/step,
					centre.z - half.z + 2*half.z*(float64(k)+.5)/step,
				}
				if normal.dot(p) <= level {
					inside++
					sumX += p.x
					sumY += p.y
					sumZ += p.z
				}
			}
		}
	}
	boxVol := 8 * half.x * half.y * half.z
	sampleVol := boxVol * float64(inside) / (step * step * step)
	if math.Abs(vol-sampleVol) > 1e-4 {
		t.Fatalf("volume %v vs sampled %v", vol, sampleVol)
	}
	sampled := vec{sumX, sumY, sumZ}.scale(1 / float64(inside))
	if cen.minus(sampled).length() > 5e-3 {
		t.Fatalf("centroid %v vs sampled %v", cen, sampled)
	}
}

func TestBallastFindsFeasibleTrim(t *testing.T) {
	// A uniform block lighter than water: at the half-height waterline it
	// needs ballast equal to the deficit, and the low waterline gives the
	// small restoring torque the minimum expects.
	n := 8
	data := make([]byte, n*n*n)
	for i := range data {
		data[i] = 97
	}
	r := request{Size: [3]int{n, n, n}, Voxels: data, Ballast: &Ballast{
		Waterline:   .5,
		Tilt:        20,
		Tolerance:   .02,
		MinRighting: .0003,
		Slots: []Slot{
			{.2, .2, .1}, {.8, .2, .1}, {.2, .8, .1}, {.8, .8, .1},
			{.2, .2, .9}, {.8, .2, .9}, {.2, .8, .9}, {.8, .8, .9},
		},
		Weights: []Weight{{.03}, {.03}, {.03}, {.03}},
	}}
	rep, err := ballastSolve(r)
	if err != nil {
		t.Fatal(err)
	}
	if !rep.Feasible {
		t.Fatalf("infeasible: %s", rep.Message)
	}
	if len(rep.Slots) == 0 {
		t.Fatal("no weights used")
	}
	if math.Abs(rep.DisplacedVolume-rep.TotalWeight) > rep.Tolerance {
		t.Fatalf("force imbalance: %v vs %v", rep.DisplacedVolume, rep.TotalWeight)
	}
	for _, pose := range rep.Poses {
		if !pose.RightingOK {
			t.Fatalf("pose %s not righting: %v", pose.Name, pose.AxisMoment)
		}
	}
	// Each slot holds at most one weight and each weight is used at most once.
	seen := map[int]bool{}
	for _, a := range rep.Slots {
		if seen[a.Slot] || seen[a.Weight] {
			t.Fatalf("reused slot or weight: %+v", a)
		}
		seen[a.Slot], seen[a.Weight] = true, true
	}
}

func TestBallastInfeasibleMessage(t *testing.T) {
	n := 4
	vo := solidBlock(n, n, n, 255)
	r := request{Size: [3]int{n, n, n}, Voxels: vo.data, Ballast: &Ballast{
		Waterline:   .5,
		Tilt:        30,
		Tolerance:   .0001,
		MinRighting: 10,
		Slots:       []Slot{{.5, .5, .5}},
		Weights:     []Weight{{.001}},
	}}
	rep, err := ballastSolve(r)
	if err != nil {
		t.Fatal(err)
	}
	if rep.Feasible || rep.Message == "" {
		t.Fatalf("expected infeasible with message, got %+v", rep)
	}
}

func TestSlotOutsideMaterialRejected(t *testing.T) {
	n := 3
	data := make([]byte, n*n*n)
	data[0] = 255 // only voxel (0,0,0) solid
	r := request{Size: [3]int{n, n, n}, Voxels: data, Ballast: &Ballast{
		Waterline: .5, Tilt: 10, Tolerance: .1, MinRighting: .01,
		Slots: []Slot{{.9, .9, .9}}, Weights: []Weight{{.01}},
	}}
	if _, err := ballastSolve(r); err == nil {
		t.Fatal("expected slot-outside-material error")
	}
}

func TestRotationRoundTrip(t *testing.T) {
	for _, axis := range []int{0, 1} {
		for _, a := range []float64{12, 45, 80, -33} {
			p := vec{.2, .7, .4}
			q := rotPoint(axis, a, p)
			back := rotPoint(axis, -a, q)
			if back.minus(p).length() > 1e-12 {
				t.Fatalf("axis %d angle %v: %v -> %v -> %v", axis, a, p, q, back)
			}
		}
	}
}

// TestBallastReportMatchesGeometry independently recomputes the reported
// equilibrium from the part geometry and the chosen slots.
func TestBallastReportMatchesGeometry(t *testing.T) {
	r := demo()
	rep, err := ballastSolve(r)
	if err != nil || !rep.Feasible {
		t.Fatalf("solve: %v %+v", err, rep)
	}
	v := volume{r.Size[0], r.Size[1], r.Size[2], r.Voxels}
	p := buildPart(v)
	total := p.mass + rep.BallastMass
	for _, pose := range rep.Poses {
		normal := vec{0, 0, 1}
		level := pose.Waterline
		if pose.Axis != "Z" {
			angle := pose.Angle
			axis := 0
			if pose.Axis == "Y" {
				axis = 1
			}
			// The report's waterline is the world height; convert to the body plane.
			normal = dirRot(axis, -angle, vec{0, 0, 1})
			level = pose.Waterline - .5 + normal.dot(boxCentre)
		}
		g := p.below(normal, level)
		if math.Abs(g.volume-total) > rep.Tolerance+1e-6 {
			t.Fatalf("%s: recomputed volume %v vs weight %v", pose.Name, g.volume, total)
		}
		// Moments about the box centre: buoyancy minus material minus ballast.
		axis := -1
		if pose.Axis == "X" {
			axis = 0
		} else if pose.Axis == "Y" {
			axis = 1
		}
		cb := g.centroid
		cm := p.centroid
		if axis >= 0 {
			cb = rotPoint(axis, pose.Angle, g.centroid)
			cm = rotPoint(axis, pose.Angle, p.centroid)
		}
		m := rel(cb).scale(g.volume).minus(rel(cm).scale(p.mass))
		for _, s := range rep.Slots {
			pt := vec{s.X, s.Y, s.Z}
			if axis >= 0 {
				pt = rotPoint(axis, pose.Angle, pt)
			}
			m = m.minus(rel(pt).scale(s.Mass))
		}
		if math.Abs(m.y-pose.MomentX) > 1e-6 || math.Abs(-m.x-pose.MomentY) > 1e-6 {
			t.Fatalf("%s: moments differ: recomputed (%v,%v) vs reported (%v,%v)", pose.Name, m.y, -m.x, pose.MomentX, pose.MomentY)
		}
	}
}

// TestBallastMinimality brute-forces small instances and compares the number
// of weights the solver uses.
func TestBallastMinimality(t *testing.T) {
	for _, trial := range []struct {
		n         int
		byteVal   byte
		tol, minR float64
		slots     []Slot
		weights   []Weight
	}{
		{8, 97, .02, .0003, []Slot{
			{.2, .2, .1}, {.8, .2, .1}, {.2, .8, .1}, {.8, .8, .1},
			{.2, .2, .9}, {.8, .2, .9}, {.2, .8, .9}, {.8, .8, .9},
		}, []Weight{{.03}, {.03}, {.03}, {.03}}},
		{6, 60, .01, .0002, []Slot{
			{.2, .5, .2}, {.8, .5, .2}, {.5, .2, .2}, {.5, .8, .2},
			{.2, .5, .8}, {.8, .5, .8}, {.5, .2, .8}, {.5, .8, .8}, {.5, .5, .5},
		}, []Weight{{.02}, {.04}, {.06}, {.08}, {.1}}},
	} {
		n := trial.n
		vo := solidBlock(n, n, n, trial.byteVal)
		r := request{Size: [3]int{n, n, n}, Voxels: vo.data, Ballast: &Ballast{
			Waterline: .5, Tilt: 15, Tolerance: trial.tol, MinRighting: trial.minR,
			Slots: trial.slots, Weights: trial.weights,
		}}
		rep, err := ballastSolve(r)
		if err != nil {
			t.Fatal(err)
		}
		want := bruteMinCount(r)
		if rep.Feasible != (want > 0) {
			t.Fatalf("n=%d feasible %v but brute min %d (%s)", n, rep.Feasible, want, rep.Message)
		}
		if rep.Feasible && len(rep.Slots) != want {
			t.Fatalf("n=%d solver used %d weights, brute minimum %d", n, len(rep.Slots), want)
		}
	}
}

// bruteMinCount exhaustively tries subsets with the fewest weights, using the
// solver's own pose evaluation but forcing every slot permutation.
func bruteMinCount(r request) int {
	b := r.Ballast
	vo := volume{r.Size[0], r.Size[1], r.Size[2], r.Voxels}
	p := buildPart(vo)
	up := p.below(vec{0, 0, 1}, b.Waterline)
	if up.volume < p.mass-b.Tolerance {
		return 0
	}
	type pose struct {
		cd    []vec
		base  vec
		axis  int
		angle float64
	}
	poses := []pose{{cd: nil, base: rel(up.centroid).scale(up.volume).minus(rel(p.centroid).scale(p.mass)), axis: -1}}
	for _, axis := range []int{0, 1} {
		for _, sign := range []float64{1, -1} {
			angle := sign * b.Tilt
			nb := dirRot(axis, -angle, vec{0, 0, 1})
			_, g, ok := p.waterlineGeom(nb, up.volume)
			if !ok {
				return 0
			}
			cbW := rotPoint(axis, angle, g.centroid)
			cm := rotPoint(axis, angle, p.centroid)
			pos := pose{base: rel(cbW).scale(up.volume).minus(rel(cm).scale(p.mass)), axis: axis, angle: angle}
			for _, s := range b.Slots {
				pos.cd = append(pos.cd, dirRot(axis, angle, rel(vec{s.X, s.Y, s.Z})))
			}
			poses = append(poses, pos)
		}
	}
	for _, s := range b.Slots {
		poses[0].cd = append(poses[0].cd, rel(vec{s.X, s.Y, s.Z}))
	}
	feasible := func(chosen []int) bool {
		mass := 0.0
		sumX, sumY := 0.0, 0.0
		for slot, wi := range chosen {
			if wi < 0 {
				continue
			}
			mass += b.Weights[wi].Mass
			sumX += b.Weights[wi].Mass * poses[0].cd[slot].x
			sumY += b.Weights[wi].Mass * poses[0].cd[slot].y
		}
		if math.Abs(up.volume-(p.mass+mass)) > b.Tolerance+1e-9 {
			return false
		}
		if math.Abs(poses[0].base.x-sumX) > b.Tolerance+1e-9 || math.Abs(poses[0].base.y-sumY) > b.Tolerance+1e-9 {
			return false
		}
		for _, pos := range poses[1:] {
			s := 0.0
			for slot, wi := range chosen {
				if wi < 0 {
					continue
				}
				c := pos.cd[slot].y
				if pos.axis == 1 {
					c = pos.cd[slot].x
				}
				s += b.Weights[wi].Mass * c
			}
			var moment float64
			if pos.axis == 0 {
				moment = pos.base.y - s
			} else {
				moment = -(pos.base.x - s)
			}
			if pos.angle > 0 && moment > -b.MinRighting+1e-9 {
				return false
			}
			if pos.angle < 0 && moment < b.MinRighting-1e-9 {
				return false
			}
		}
		return true
	}
	chosen := make([]int, len(b.Slots))
	for i := range chosen {
		chosen[i] = -1
	}
	var rec func(i, used, k int) bool
	rec = func(i, used, k int) bool {
		if feasible(chosen) {
			return true
		}
		if i >= len(b.Weights) || used == k {
			return false
		}
		for slot := 0; slot < len(chosen); slot++ {
			if chosen[slot] >= 0 {
				continue
			}
			chosen[slot] = i
			if rec(i+1, used+1, k) {
				return true
			}
			chosen[slot] = -1
		}
		return rec(i+1, used, k)
	}
	for k := 1; k <= min(len(b.Weights), len(b.Slots)); k++ {
		for i := range chosen {
			chosen[i] = -1
		}
		if rec(0, 0, k) {
			return k
		}
	}
	return 0
}
