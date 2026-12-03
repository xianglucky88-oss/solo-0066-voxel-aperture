package workbench

// shell.go 构建实体外壳：只保留与外界连通空气共享面的格面。
// 面的编码：face = 体素线性索引*6 + 法向序号（0..5，依次为 -X,+X,-Y,+Y,-Z,+Z）。

// face 描述一个外露格面：所属实心格坐标 v 与外法向 n。
type face struct {
	v [3]int
	n [3]int
}

var faceNormals = [6][3]int{
	{-1, 0, 0}, {1, 0, 0},
	{0, -1, 0}, {0, 1, 0},
	{0, 0, -1}, {0, 0, 1},
}

var normalIndex = func() map[[3]int]int {
	m := make(map[[3]int]int, 6)
	for i, n := range faceNormals {
		m[n] = i
	}
	return m
}()

// solidShell 对体素做外部空气泛洪，返回所有与外界连通空气相接的实心格面。
func solidShell(v volume) []face {
	xn, yn, zn := v.x, v.y, v.z
	solid := func(x, y, z int) bool {
		if x < 0 || y < 0 || z < 0 || x >= xn || y >= yn || z >= zn {
			return false
		}
		return v.data[(z*yn+y)*xn+x] != 0
	}
	// 空气格（含越界）泛洪标记。
	air := make([]bool, (xn+2)*(yn+2)*(zn+2))
	idx := func(x, y, z int) int {
		return ((z+1)*(yn+2)+(y+1))*(xn+2) + (x + 1)
	}
	queue := make([][3]int, 0, 64)
	for x := -1; x <= xn; x++ {
		for y := -1; y <= yn; y++ {
			for z := -1; z <= zn; z++ {
				if x >= 0 && x < xn && y >= 0 && y < yn && z >= 0 && z < zn {
					continue
				}
				air[idx(x, y, z)] = true
				queue = append(queue, [3]int{x, y, z})
			}
		}
	}
	dirs := faceNormals
	for head := 0; head < len(queue); head++ {
		p := queue[head]
		for _, d := range dirs {
			q := [3]int{p[0] + d[0], p[1] + d[1], p[2] + d[2]}
			if q[0] < -1 || q[1] < -1 || q[2] < -1 || q[0] > xn || q[1] > yn || q[2] > zn {
				continue
			}
			if solid(q[0], q[1], q[2]) || air[idx(q[0], q[1], q[2])] {
				continue
			}
			air[idx(q[0], q[1], q[2])] = true
			queue = append(queue, q)
		}
	}
	var out []face
	for z := 0; z < zn; z++ {
		for y := 0; y < yn; y++ {
			for x := 0; x < xn; x++ {
				if !solid(x, y, z) {
					continue
				}
				for i, n := range dirs {
					nb := [3]int{x + n[0], y + n[1], z + n[2]}
					if nb[0] >= 0 && nb[0] < xn && nb[1] >= 0 && nb[1] < yn && nb[2] >= 0 && nb[2] < zn && solid(nb[0], nb[1], nb[2]) {
						continue
					}
					// 越界空气一定与外界连通；内部空腔需查泛洪标记。
					if nb[0] >= 0 && nb[0] < xn && nb[1] >= 0 && nb[1] < yn && nb[2] >= 0 && nb[2] < zn && !air[idx(nb[0], nb[1], nb[2])] {
						continue
					}
					out = append(out, face{v: [3]int{x, y, z}, n: faceNormals[i]})
				}
			}
		}
	}
	return out
}

// edgeKey 用两个整数端点编码一条单位棱（排序保证唯一）。
type edgeKey struct{ a, b uint64 }

func cornerKey(p [3]int) uint64 {
	// 坐标平移到非负后打包，x/y/z 各留 9 位足够覆盖 80+2。
	return uint64(uint32(p[0]+2)) | uint64(uint32(p[1]+2))<<9 | uint64(uint32(p[2]+2))<<18
}

func faceEdges(f face) [4]edgeKey {
	corners := faceCorners(f)
	var edges [4]edgeKey
	for i := 0; i < 4; i++ {
		a, b := cornerKey(corners[i]), cornerKey(corners[(i+1)%4])
		if a > b {
			a, b = b, a
		}
		edges[i] = edgeKey{a, b}
	}
	return edges
}

// faceCorners 按环绕顺序返回面的四个角点坐标。
func faceCorners(f face) [4][3]int {
	var u, w [3]int
	switch {
	case f.n[0] != 0:
		u, w = [3]int{0, 1, 0}, [3]int{0, 0, 1}
	case f.n[1] != 0:
		u, w = [3]int{1, 0, 0}, [3]int{0, 0, 1}
	default:
		u, w = [3]int{1, 0, 0}, [3]int{0, 1, 0}
	}
	base := [3]int{f.v[0] + b2i(f.n[0] > 0), f.v[1] + b2i(f.n[1] > 0), f.v[2] + b2i(f.n[2] > 0)}
	return [4][3]int{
		base,
		{base[0] + u[0], base[1] + u[1], base[2] + u[2]},
		{base[0] + u[0] + w[0], base[1] + u[1] + w[1], base[2] + u[2] + w[2]},
		{base[0] + w[0], base[1] + w[1], base[2] + w[2]},
	}
}

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}

// faceTopology 提供面的邻接查询，用于按共边折痕枚举贴装。
type faceTopology struct {
	faces   []face
	solid   map[[3]int]bool
	byEdge  map[edgeKey][]int
	edgeSet [][]edgeKey // 每个面的四条棱
}

func buildTopology(v volume, faces []face) *faceTopology {
	t := &faceTopology{
		faces:   faces,
		solid:   make(map[[3]int]bool, len(faces)),
		byEdge:  make(map[edgeKey][]int, len(faces)*2),
		edgeSet: make([][]edgeKey, len(faces)),
	}
	for z := 0; z < v.z; z++ {
		for y := 0; y < v.y; y++ {
			for x := 0; x < v.x; x++ {
				if v.data[(z*v.y+y)*v.x+x] != 0 {
					t.solid[[3]int{x, y, z}] = true
				}
			}
		}
	}
	for i, f := range faces {
		edges := faceEdges(f)
		t.edgeSet[i] = edges[:]
		for _, e := range edges {
			t.byEdge[e] = append(t.byEdge[e], i)
		}
	}
	return t
}

// neighbor 沿面 fi 的第 edge 条棱，按折法 fold（平直/直角印刷在外/直角印刷在内）
// 返回相邻外露面序号；不存在或不符合该折法时返回 -1。
func (t *faceTopology) neighbor(fi, edge, fold int) int {
	e := t.edgeSet[fi][edge]
	f := t.faces[fi]
	switch fold {
	case foldFlat:
		// 平直折：沿棱存在共面（同法向、不同体素）的外露邻面。
		for _, j := range t.byEdge[e] {
			if j != fi && t.faces[j].n == f.n && t.faces[j].v != f.v {
				return j
			}
		}
		return -1
	case foldOuter, foldInner:
		convex := t.convexEdge(e, f)
		if fold == foldOuter && !convex {
			return -1
		}
		if fold == foldInner && convex {
			return -1
		}
		for _, j := range t.byEdge[e] {
			if j != fi && t.faces[j].n != f.n {
				return j
			}
		}
		return -1
	}
	return -1
}

// convexEdge 判断棱 e（属于面 f）是凸棱还是凹棱：
// 取棱横截面的四格，实心格数为 1 是凸棱，为 3 是凹棱，为 2（对角）两者都不是。
func (t *faceTopology) convexEdge(e edgeKey, f face) bool {
	a := decodeCorner(e.a)
	b := decodeCorner(e.b)
	axis := [3]int{b[0] - a[0], b[1] - a[1], b[2] - a[2]} // 单位方向（分量 0/±1）
	other := cross3(f.n, axis)                            // 面内垂直于棱的切向
	// 棱中点 m 为半整数坐标（值为 2 倍）。横截面四格为
	// m ± (f.n+other)、m ± (f.n-other)，各分量除以 2 取整。
	m := [3]int{a[0] + b[0], a[1] + b[1], a[2] + b[2]}
	floorDiv2 := func(x int) int {
		if x >= 0 {
			return x / 2
		}
		return -((-x + 1) / 2)
	}
	cell := func(sn, so int) [3]int {
		return [3]int{
			floorDiv2(m[0] + sn*f.n[0] + so*other[0]),
			floorDiv2(m[1] + sn*f.n[1] + so*other[1]),
			floorDiv2(m[2] + sn*f.n[2] + so*other[2]),
		}
	}
	cells := [4][3]int{cell(1, 1), cell(1, -1), cell(-1, 1), cell(-1, -1)}
	solidCount := 0
	for _, c := range cells {
		if t.solid[c] {
			solidCount++
		}
	}
	return solidCount == 1
}

func decodeCorner(k uint64) [3]int {
	return [3]int{int(k&0x1ff) - 2, int((k>>9)&0x1ff) - 2, int((k>>18)&0x1ff) - 2}
}

// reaches 判断 target 是否为 fi 在指定折法下、沿任意一条棱可达的相邻外露面。
func (t *faceTopology) reaches(fi, target, fold int) bool {
	for e := 0; e < 4; e++ {
		if t.neighbor(fi, e, fold) == target {
			return true
		}
	}
	return false
}

func cross3(a, b [3]int) [3]int {
	return [3]int{
		a[1]*b[2] - a[2]*b[1],
		a[2]*b[0] - a[0]*b[2],
		a[0]*b[1] - a[1]*b[0],
	}
}
