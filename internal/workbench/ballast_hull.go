package workbench

import (
	"math"
	"sort"
)

// cell is one non-zero voxel of the material. Its centre is a point in
// normalized box coordinates and the cell is the box of half size `half`.
type cell struct {
	centre  vec
	density float64
}

// part is the drained solid built from the RAW grid.
type part struct {
	cells    []cell
	half     vec
	cellVol  float64
	sumRho   float64
	mass     float64 // material mass, water density set to 1
	centroid vec     // material centroid in body coordinates
	lo, hi   vec
	n        [3]int
	data     []byte
}

func buildPart(v volume) part {
	n := vec{float64(v.x), float64(v.y), float64(v.z)}
	p := part{half: vec{.5 / n.x, .5 / n.y, .5 / n.z}, n: [3]int{v.x, v.y, v.z}, data: v.data}
	p.cellVol = 8 * p.half.x * p.half.y * p.half.z
	p.lo = vec{1, 1, 1}
	moment := vec{}
	for z := 0; z < v.z; z++ {
		for y := 0; y < v.y; y++ {
			for x := 0; x < v.x; x++ {
				b := v.data[(z*v.y+y)*v.x+x]
				if b == 0 {
					continue
				}
				c := vec{(float64(x) + .5) / n.x, (float64(y) + .5) / n.y, (float64(z) + .5) / n.z}
				rho := float64(b) / 255
				p.cells = append(p.cells, cell{c, rho})
				p.sumRho += rho
				moment = moment.plus(c.scale(rho))
				p.lo = vec{min(p.lo.x, c.x-p.half.x), min(p.lo.y, c.y-p.half.y), min(p.lo.z, c.z-p.half.z)}
				p.hi = vec{max(p.hi.x, c.x+p.half.x), max(p.hi.y, c.y+p.half.y), max(p.hi.z, c.z+p.half.z)}
			}
		}
	}
	p.mass = p.sumRho * p.cellVol
	if p.sumRho > 0 {
		p.centroid = moment.scale(1 / p.sumRho)
	}
	return p
}

// contains reports whether the material occupies a normalized body point.
func (p part) contains(q vec) bool {
	x := int(math.Floor(q.x * float64(p.n[0])))
	y := int(math.Floor(q.y * float64(p.n[1])))
	z := int(math.Floor(q.z * float64(p.n[2])))
	if x < 0 || y < 0 || z < 0 || x >= p.n[0] || y >= p.n[1] || z >= p.n[2] {
		return false
	}
	return p.data[(z*p.n[1]+y)*p.n[0]+x] != 0
}

// geometry is the displaced material below one water plane, in body space.
type geometry struct {
	volume   float64
	centroid vec
}

func (p part) reach(normal vec) float64 {
	return math.Abs(normal.x)*p.half.x + math.Abs(normal.y)*p.half.y + math.Abs(normal.z)*p.half.z
}

// below accumulates displaced volume and centroid for the plane
// normal·p = level. Cells fully on one side are handled in constant time;
// cells the plane cuts use the exact clipped-box volume and centroid.
func (p part) below(normal vec, level float64) geometry {
	dots := make([]float64, len(p.cells))
	for i, c := range p.cells {
		dots[i] = normal.dot(c.centre)
	}
	return p.belowDots(dots, normal, level)
}

func (p part) belowDots(dots []float64, normal vec, level float64) geometry {
	var g geometry
	reach := p.reach(normal)
	for i, c := range p.cells {
		s := level - dots[i]
		switch {
		case s >= reach:
			g.volume += p.cellVol
			g.centroid = g.centroid.plus(c.centre.scale(p.cellVol))
		case s <= -reach:
		default:
			vol, cen := boxBelow(c.centre, p.half, normal, level)
			g.volume += vol
			g.centroid = g.centroid.plus(cen.scale(vol))
		}
	}
	if g.volume > 1e-15 {
		g.centroid = g.centroid.scale(1 / g.volume)
	} else {
		g.centroid = vec{}
	}
	return g
}

// waterlineGeom finds the lowest plane normal·p = level whose displaced
// volume reaches target, returning the plane and its displaced geometry.
func (p part) waterlineGeom(normal vec, target float64) (float64, geometry, bool) {
	if len(p.cells) == 0 || p.totalSolid() < target-1e-12 {
		return 0, geometry{}, false
	}
	dots := make([]float64, len(p.cells))
	reach := p.reach(normal)
	lo, hi := math.Inf(1), math.Inf(-1)
	for i, c := range p.cells {
		d := normal.dot(c.centre)
		dots[i] = d
		lo = min(lo, d-reach)
		hi = max(hi, d+reach)
	}
	for i := 0; i < 48; i++ {
		mid := (lo + hi) / 2
		if p.belowDots(dots, normal, mid).volume < target {
			lo = mid
		} else {
			hi = mid
		}
	}
	level := (lo + hi) / 2
	return level, p.belowDots(dots, normal, level), true
}

func (p part) totalSolid() float64 { return p.cellVol * float64(len(p.cells)) }

// boxBelow clips an axis-aligned box by the half space normal·x <= level and
// returns the volume and centroid of the remaining solid. The clipped solid
// is convex, so its volume and first moment follow from the divergence
// theorem over its outward-oriented polygonal boundary.
func boxBelow(centre, half, normal vec, level float64) (float64, vec) {
	verts := [8]vec{}
	signed := [8]float64{}
	for i := 0; i < 8; i++ {
		sx, sy, sz := 1.0, 1.0, 1.0
		if i&4 != 0 {
			sx = -1
		}
		if i&2 != 0 {
			sy = -1
		}
		if i&1 != 0 {
			sz = -1
		}
		verts[i] = vec{centre.x + sx*half.x, centre.y + sy*half.y, centre.z + sz*half.z}
		signed[i] = level - normal.dot(verts[i])
	}
	inside := 0
	for _, s := range signed {
		if s >= 0 {
			inside++
		}
	}
	if inside == 0 {
		return 0, vec{}
	}
	if inside == 8 {
		return 8 * half.x * half.y * half.z, centre
	}

	faces := [6]struct {
		idx [4]int
		n   vec
	}{
		{[4]int{0, 1, 3, 2}, vec{0, 0, -1}},
		{[4]int{4, 6, 7, 5}, vec{0, 0, 1}},
		{[4]int{0, 4, 5, 1}, vec{-1, 0, 0}},
		{[4]int{2, 3, 7, 6}, vec{1, 0, 0}},
		{[4]int{0, 2, 6, 4}, vec{0, -1, 0}},
		{[4]int{1, 5, 7, 3}, vec{0, 1, 0}},
	}
	var polys [][]vec
	var cut []vec
	for _, f := range faces {
		poly := clipPolygon(f.idx, verts, signed)
		if len(poly) >= 3 {
			polys = append(polys, poly)
		}
	}
	// Intersections of the twelve box edges with the cut plane.
	for i := 0; i < 8; i++ {
		for bit := 1; bit < 8; bit <<= 1 {
			j := i | bit
			if j == i {
				continue
			}
			if (signed[i] > 0 && signed[j] < 0) || (signed[i] < 0 && signed[j] > 0) {
				t := signed[i] / (signed[i] - signed[j])
				cut = append(cut, verts[i].plus(verts[j].minus(verts[i]).scale(t)))
			}
		}
	}
	cut = dedupe(cut)
	if len(cut) >= 3 {
		polys = append(polys, orderAround(cut, normal))
	}
	if len(polys) < 4 {
		return 0, vec{}
	}

	// The clipped solid is convex, so the average of all its vertices lies
	// strictly inside. Orienting every polygon away from that point gives a
	// consistent outward boundary, independent of face bookkeeping.
	ref := vec{}
	n := 0
	for _, poly := range polys {
		for _, p := range poly {
			ref = ref.plus(p)
			n++
		}
	}
	ref = ref.scale(1 / float64(n))

	vol, moment := 0.0, vec{}
	for _, poly := range polys {
		orient(poly, poly[0].minus(ref))
		for i := 1; i+1 < len(poly); i++ {
			a, b, c := poly[0], poly[i], poly[i+1]
			tri := a.dot(b.cross(c)) / 6
			vol += tri
			moment = moment.plus(a.plus(b).plus(c).scale(tri / 4))
		}
	}
	if vol < 1e-15 {
		return 0, vec{}
	}
	return vol, moment.scale(1 / vol)
}

// clipPolygon clips a quad face against the plane, keeping the side where the
// signed distance is non-negative.
func clipPolygon(idx [4]int, verts [8]vec, signed [8]float64) []vec {
	poly := make([]vec, 0, 5)
	for i := 0; i < 4; i++ {
		a, b := verts[idx[i]], verts[idx[(i+1)%4]]
		sa, sb := signed[idx[i]], signed[idx[(i+1)%4]]
		if sa >= 0 {
			poly = append(poly, a)
		}
		if (sa > 0 && sb < 0) || (sa < 0 && sb > 0) {
			t := sa / (sa - sb)
			poly = append(poly, a.plus(b.minus(a).scale(t)))
		}
	}
	return poly
}

// orient flips a polygon so its normal agrees with outward.
func orient(poly []vec, outward vec) {
	area := poly[1].minus(poly[0]).cross(poly[2].minus(poly[0]))
	if area.dot(outward) < 0 {
		for i, j := 0, len(poly)-1; i < j; i, j = i+1, j-1 {
			poly[i], poly[j] = poly[j], poly[i]
		}
	}
}

func dedupe(points []vec) []vec {
	out := make([]vec, 0, len(points))
	for _, q := range points {
		dup := false
		for _, r := range out {
			if q.minus(r).dot(q.minus(r)) < 1e-18 {
				dup = true
				break
			}
		}
		if !dup {
			out = append(out, q)
		}
	}
	return out
}

// orderAround sorts coplanar points into a convex ring around their centre.
func orderAround(points []vec, normal vec) []vec {
	centre := vec{}
	for _, p := range points {
		centre = centre.plus(p)
	}
	centre = centre.scale(1 / float64(len(points)))
	u := vec{1, 0, 0}
	if math.Abs(normal.x) > .9 {
		u = vec{0, 1, 0}
	}
	e1 := normal.cross(u).unit()
	e2 := normal.cross(e1)
	sort.Slice(points, func(i, j int) bool {
		a, b := points[i].minus(centre), points[j].minus(centre)
		return math.Atan2(e2.dot(a), e1.dot(a)) < math.Atan2(e2.dot(b), e1.dot(b))
	})
	return points
}

var boxCentre = vec{.5, .5, .5}
