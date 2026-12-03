package workbench

import (
	"container/heap"
	"fmt"
	"math"
	"sort"
)

// routeRequest 是球形探头路线规划与沿程浏览的完整输入。
type routeRequest struct {
	Size       [3]int       `json:"size"`
	Voxels     []byte       `json:"voxels"`
	Points     [][3]float64 `json:"points"`
	Edges      [][2]int     `json:"edges"`
	Entry      [3]float64   `json:"entry"`
	Exit       [3]float64   `json:"exit"`
	Radius     float64      `json:"radius"`
	Threshold  int          `json:"threshold"`
	MaxTurn    float64      `json:"maxTurn"`
	Mode       string       `json:"mode"`
	Palette    []Stop       `json:"palette"`
	Density    float64      `json:"density"`
	Clip       float64      `json:"clip"`
	Resolution int          `json:"resolution"`
}

// frameRequest 在路线输入之上附加浏览里程与可选拾取像素。
type frameRequest struct {
	routeRequest
	Mileage float64 `json:"mileage"`
	Pixel   *[2]int `json:"pixel,omitempty"`
}

type pathNode struct {
	Role    string     `json:"role"`
	Index   int        `json:"index"`
	Point   [3]float64 `json:"point"`
	Mileage float64    `json:"mileage"`
}

type segmentInfo struct {
	Start        [3]float64 `json:"start"`
	End          [3]float64 `json:"end"`
	StartMileage float64    `json:"startMileage"`
	Length       float64    `json:"length"`
}

type routeResult struct {
	Feasible bool          `json:"feasible"`
	Reason   string        `json:"reason,omitempty"`
	Length   float64       `json:"length"`
	Sequence []int         `json:"sequence"`
	Path     []pathNode    `json:"path"`
	Segments []segmentInfo `json:"segments"`
	Radius   float64       `json:"radius"`
	MaxTurn  float64       `json:"maxTurn"`
}

type frameResult struct {
	Render   []byte     `json:"render,omitempty"`
	Samples  []Sample   `json:"samples"`
	Mileage  float64    `json:"mileage"`
	Position [3]float64 `json:"position"`
	Forward  [3]float64 `json:"forward"`
	Up       [3]float64 `json:"up"`
	Near     float64    `json:"near"`
	Range    [2]float64 `json:"range"`
	Picked   bool       `json:"picked"`
}

func asVec(p [3]float64) vec { return vec{p[0], p[1], p[2]} }
func asPoint(v vec) [3]float64 {
	return [3]float64{v.x, v.y, v.z}
}

func finiteVec(p [3]float64) bool {
	for _, c := range p {
		if math.IsNaN(c) || math.IsInf(c, 0) {
			return false
		}
	}
	return true
}

func samePoint(a, b [3]float64) bool {
	for k := 0; k < 3; k++ {
		if math.Abs(a[k]-b[k]) > eps {
			return false
		}
	}
	return true
}

func validateRoute(r routeRequest) error {
	for _, n := range r.Size {
		if n < 2 || n > 80 {
			return fmt.Errorf("体素尺寸每轴需为 2–80")
		}
	}
	if len(r.Voxels) != r.Size[0]*r.Size[1]*r.Size[2] {
		return fmt.Errorf("体素长度与尺寸不一致")
	}
	if r.Threshold < 0 || r.Threshold > 255 {
		return fmt.Errorf("障碍字节阈值需为 0–255")
	}
	if !(r.Radius > 0 && r.Radius < 0.5) {
		return fmt.Errorf("球半径需满足 0 < 半径 < 0.5")
	}
	if r.MaxTurn < 0 || r.MaxTurn >= 180 {
		return fmt.Errorf("最大转角需在 [0,180) 度内")
	}
	if r.Clip < .05 || r.Clip > 1 || r.Resolution < 32 || r.Resolution > 320 || r.Density < .1 || r.Density > 30 {
		return fmt.Errorf("浏览渲染参数超出范围")
	}
	if r.Mode != "composite" && r.Mode != "max" {
		return fmt.Errorf("投影模式仅支持 composite 或 max")
	}
	if err := validatePalette(r.Palette); err != nil {
		return err
	}
	coords := append([][3]float64{r.Entry, r.Exit}, r.Points...)
	for _, p := range coords {
		if !finiteVec(p) {
			return fmt.Errorf("坐标必须为有限数值")
		}
		for _, c := range p {
			if c < 0 || c > 1 {
				return fmt.Errorf("坐标必须落在单位体盒 [0,1] 内")
			}
		}
	}
	if samePoint(r.Entry, r.Exit) {
		return fmt.Errorf("入口与出口坐标重合")
	}
	for i, p := range r.Points {
		if samePoint(p, r.Entry) {
			return fmt.Errorf("入口与第 %d 个通行点坐标重合", i+1)
		}
		if samePoint(p, r.Exit) {
			return fmt.Errorf("出口与第 %d 个通行点坐标重合", i+1)
		}
		for j := 0; j < i; j++ {
			if samePoint(p, r.Points[j]) {
				return fmt.Errorf("第 %d、%d 个通行点坐标重合", j+1, i+1)
			}
		}
	}
	n := len(r.Points)
	seen := map[[2]int]bool{}
	for k, e := range r.Edges {
		if e[0] < 0 || e[0] >= n || e[1] < 0 || e[1] >= n {
			return fmt.Errorf("第 %d 条边的端点序号越界", k+1)
		}
		if e[0] == e[1] || samePoint(r.Points[e[0]], r.Points[e[1]]) {
			return fmt.Errorf("第 %d 条边的两端坐标重合", k+1)
		}
		if seen[e] {
			return fmt.Errorf("第 %d 条边重复定义", k+1)
		}
		seen[e] = true
	}
	if n == 0 && len(r.Edges) > 0 {
		return fmt.Errorf("没有通行点时不能定义边")
	}
	return nil
}

// 原生格边界：相邻中心取中点，外缘到体盒边。
func cellMin(i, n int) float64 {
	if i == 0 {
		return 0
	}
	return (float64(i) - .5) / float64(n-1)
}

func cellMax(i, n int) float64 {
	if i == n-1 {
		return 1
	}
	return (float64(i) + .5) / float64(n-1)
}

// 与扩张后包围盒 [p0,p1] 相交的格号区间。
func cellRange(n int, p0, p1 float64) (int, int) {
	lo := int(math.Ceil(p0*float64(n-1) - .5))
	hi := int(math.Floor(p1*float64(n-1) + .5))
	return max(0, lo), min(n-1, hi)
}

func clamp01(x float64) float64 { return max(0, min(1, x)) }

// 线段 a-b 到轴对齐盒 [lo,hi] 的最短距离平方（解析分段，无采样）。
func segmentBoxDistance2(a, b, lo, hi vec) float64 {
	d := b.minus(a)
	best := math.Inf(1)
	consider := func(t float64) {
		t = clamp01(t)
		q := a.plus(d.scale(t))
		dx := max(lo.x-q.x, 0, q.x-hi.x)
		dy := max(lo.y-q.y, 0, q.y-hi.y)
		dz := max(lo.z-q.z, 0, q.z-hi.z)
		best = min(best, dx*dx+dy*dy+dz*dz)
	}
	consider(0)
	consider(1)
	constraints := [][2]float64{
		{lo.x - a.x, d.x}, {hi.x - a.x, d.x},
		{lo.y - a.y, d.y}, {hi.y - a.y, d.y},
		{lo.z - a.z, d.z}, {hi.z - a.z, d.z},
	}
	for _, c := range constraints {
		if math.Abs(c[1]) > eps {
			consider(c[0] / c[1])
		}
	}
	return best
}

type routeWorld struct {
	req   routeRequest
	solid []bool
}

func newRouteWorld(r routeRequest) *routeWorld {
	solid := make([]bool, len(r.Voxels))
	for i, v := range r.Voxels {
		solid[i] = int(v) >= r.Threshold
	}
	return &routeWorld{req: r, solid: solid}
}

func (w *routeWorld) isSolid(x, y, z int) bool {
	return w.solid[(z*w.req.Size[1]+y)*w.req.Size[0]+x]
}

// clear 判断球沿 a→b 全程是否不碰实体格与体盒外缘（相切即碰撞）。
func (w *routeWorld) clear(a, b vec) bool {
	radius := w.req.Radius
	for _, p := range []vec{a, b} {
		if p.x <= radius+eps || p.x >= 1-radius-eps ||
			p.y <= radius+eps || p.y >= 1-radius-eps ||
			p.z <= radius+eps || p.z >= 1-radius-eps {
			return false
		}
	}
	nx, ny, nz := w.req.Size[0], w.req.Size[1], w.req.Size[2]
	x0, x1 := cellRange(nx, min(a.x, b.x)-radius, max(a.x, b.x)+radius)
	y0, y1 := cellRange(ny, min(a.y, b.y)-radius, max(a.y, b.y)+radius)
	z0, z1 := cellRange(nz, min(a.z, b.z)-radius, max(a.z, b.z)+radius)
	limit := radius*radius + eps
	for z := z0; z <= z1; z++ {
		for y := y0; y <= y1; y++ {
			for x := x0; x <= x1; x++ {
				if !w.isSolid(x, y, z) {
					continue
				}
				lo := vec{cellMin(x, nx), cellMin(y, ny), cellMin(z, nz)}
				hi := vec{cellMax(x, nx), cellMax(y, ny), cellMax(z, nz)}
				if segmentBoxDistance2(a, b, lo, hi) <= limit {
					return false
				}
			}
		}
	}
	return true
}

func turnDegrees(a, b vec) float64 {
	cos := clamp01(a.dot(b) / (a.norm() * b.norm()))
	cos = max(-1, min(1, cos))
	return math.Acos(cos) * 180 / math.Pi
}

func lexLess(a, b []int) bool {
	for k := 0; k < len(a) && k < len(b); k++ {
		if a[k] != b[k] {
			return a[k] < b[k]
		}
	}
	return len(a) < len(b)
}

type routeItem struct {
	key  int
	cost float64
	seq  []int
}

type routeHeap []routeItem

func (h routeHeap) Len() int           { return len(h) }
func (h routeHeap) Less(i, j int) bool { return h[i].cost < h[j].cost }
func (h routeHeap) Swap(i, j int)      { h[i], h[j] = h[j], h[i] }
func (h *routeHeap) Push(x any)        { *h = append(*h, x.(routeItem)) }
func (h *routeHeap) Pop() any {
	old := *h
	item := old[len(old)-1]
	*h = old[:len(old)-1]
	return item
}

// planRoute 执行带转角约束的最短路搜索，等长时取序号序列字典序最早者。
func planRoute(r routeRequest) routeResult {
	w := newRouteWorld(r)
	n := len(r.Points)
	entry, exit := asVec(r.Entry), asVec(r.Exit)
	pv := make([]vec, n)
	for i, p := range r.Points {
		pv[i] = asVec(p)
	}

	adj := make([][]int, n)
	edgeOK := map[[2]int]bool{}
	for _, e := range r.Edges {
		adj[e[0]] = append(adj[e[0]], e[1])
	}
	for i := range adj {
		sort.Ints(adj[i])
	}
	for _, e := range r.Edges {
		edgeOK[e] = w.clear(pv[e[0]], pv[e[1]])
	}
	entryOK := make([]bool, n)
	exitOK := make([]bool, n)
	for i := 0; i < n; i++ {
		entryOK[i] = w.clear(entry, pv[i])
		exitOK[i] = w.clear(pv[i], exit)
	}

	build := func(seq []int) routeResult {
		segments := []segmentInfo{}
		mileage := 0.0
		prev := entry
		for _, idx := range seq {
			cur := pv[idx]
			length := cur.minus(prev).norm()
			segments = append(segments, segmentInfo{asPoint(prev), asPoint(cur), mileage, length})
			mileage += length
			prev = cur
		}
		length := exit.minus(prev).norm()
		segments = append(segments, segmentInfo{asPoint(prev), asPoint(exit), mileage, length})
		mileage += length

		path := []pathNode{{Role: "entry", Index: -1, Point: r.Entry, Mileage: 0}}
		d := 0.0
		for k, idx := range seq {
			d += segments[k].Length
			path = append(path, pathNode{Role: "point", Index: idx, Point: r.Points[idx], Mileage: d})
		}
		path = append(path, pathNode{Role: "exit", Index: -1, Point: r.Exit, Mileage: mileage})
		return routeResult{
			Feasible: true, Length: mileage, Sequence: append([]int{}, seq...),
			Path: path, Segments: segments, Radius: r.Radius, MaxTurn: r.MaxTurn,
		}
	}

	if n == 0 {
		if w.clear(entry, exit) {
			return build(nil)
		}
		return routeResult{Feasible: false, Reason: "入口到出口的直达线段无法让球体无碰撞通过"}
	}

	bestCost := map[int]float64{}
	bestSeq := map[int][]int{}
	h := &routeHeap{}
	heap.Init(h)
	for i := 0; i < n; i++ {
		if !entryOK[i] {
			continue
		}
		key := i // prev = -1 编码为 (0)*n+i
		cost := pv[i].minus(entry).norm()
		seq := []int{i}
		bestCost[key] = cost
		bestSeq[key] = seq
		heap.Push(h, routeItem{key, cost, seq})
	}

	stateKey := func(prev, node int) int { return (prev+1)*n + node }

	var goalSeq []int
	goalCost := math.Inf(1)
	considerGoal := func(seq []int, cost float64) {
		i := seq[len(seq)-1]
		if !exitOK[i] {
			return
		}
		if len(seq) > 1 {
			incoming := pv[i].minus(pv[seq[len(seq)-2]])
			outgoing := exit.minus(pv[i])
			if turnDegrees(incoming, outgoing) > r.MaxTurn+1e-9 {
				return
			}
		}
		total := cost + exit.minus(pv[i]).norm()
		tol := eps * max(1, math.Abs(total))
		if total < goalCost-tol || (math.Abs(total-goalCost) <= tol && lexLess(seq, goalSeq)) {
			goalCost = total
			goalSeq = append([]int{}, seq...)
		}
	}

	for h.Len() > 0 {
		item := heap.Pop(h).(routeItem)
		if cur, ok := bestCost[item.key]; !ok || item.cost > cur+eps*max(1, math.Abs(cur)) {
			continue
		}
		seq := item.seq
		i := item.key % n
		considerGoal(seq, item.cost)
		visited := map[int]bool{}
		for _, idx := range seq {
			visited[idx] = true
		}
		for _, j := range adj[i] {
			if visited[j] {
				continue // 正权重最短路不会重复经过同一通行点。
			}
			if !edgeOK[[2]int{i, j}] {
				continue
			}
			prev := entry
			if len(seq) > 1 {
				prev = pv[seq[len(seq)-2]]
			}
			incoming := pv[i].minus(prev)
			outgoing := pv[j].minus(pv[i])
			if turnDegrees(incoming, outgoing) > r.MaxTurn+1e-9 {
				continue
			}
			ncost := item.cost + outgoing.norm()
			nseq := append(append([]int{}, seq...), j)
			key := stateKey(i, j)
			tol := eps * max(1, math.Abs(ncost))
			if old, ok := bestCost[key]; !ok || ncost < old-tol ||
				(math.Abs(ncost-old) <= tol && lexLess(nseq, bestSeq[key])) {
				bestCost[key] = ncost
				bestSeq[key] = nseq
				heap.Push(h, routeItem{key, ncost, nseq})
			}
		}
	}

	if goalSeq != nil {
		return build(goalSeq)
	}
	if !anyEntry(entryOK) {
		return routeResult{Feasible: false, Reason: "入口无法无碰撞连接到任何通行点（球体与实体格或体盒外缘相切/相交）"}
	}
	if !anyExit(exitOK) {
		return routeResult{Feasible: false, Reason: "任何通行点都无法无碰撞连接到出口（球体与实体格或体盒外缘相切/相交）"}
	}
	return routeResult{Feasible: false, Reason: "在碰撞间隙与最大转角约束下不存在可行路线"}
}

func anyEntry(ok []bool) bool {
	for _, v := range ok {
		if v {
			return true
		}
	}
	return false
}

func anyExit(ok []bool) bool {
	for _, v := range ok {
		if v {
			return true
		}
	}
	return false
}
