package workbench

// 三投影基准点核对（crosscheck）。
//
// 输入同一块标量体数据（size + Base64 U8 voxels）、至多 12 个单位体盒坐标
// 基准点，以及三张各自带正交取景（yaw/pitch）、Z 裁切（clip）、吸收合成设置
// （palette/density/resolution）和至多 6 个未标注来源标记（连续像素坐标，
// 图左上为原点，x 向右、y 向下）的投影图。
//
// 每个点在每张图上的可见性需同时满足：
//   - 投影落在画幅内：0 <= px < resolution 且 0 <= py < resolution（含左/上边，
//     不含右/下边）；
//   - 落在闭合保留体内：0<=x,y<=1 且 0<=z<=clip（与 ray.inside 的 Z 平板一致）；
//   - 从保留体入射面沿投影射线到该点的整段，按现有吸收模式的中点取样计算的
//     透射率 T 达到用户阈值（T >= threshold）。整段都计入，不受画面合成
//     through>0.004 提前结束影响；零长度段视为全透（T=1）。
//
// 确认规则：点须在至少两张图可见，并且在每张可见图上各认领一个像素距离不超过
// tolerance 的标记；同一图内每个标记只能被一个点认领。优化为字典序：
// 先最大化确认点数，再最小化全部关联的像素距离平方和。
//
// 求解用按点推进的掩码动态规划：状态是三张图各自已占用标记的位掩码（每图至多
// 6 位）。前向 DP 保留每个状态的最优（确认数, 平方和）前缀，后向 DP 给出
// 最优后缀；在每个点的每个局部选择上用 F+B 组合判定该选择是否属于某个全局
// 最优解，进而按 (点, 图, 标记) 区分“所有最优结果共有”（common）与
// “仅部分最优结果出现”（partial），未进入任何最优解的合格关联标记为 unused。

import (
	"fmt"
	"math"
	"sort"
)

const (
	crossMaxPoints  = 12
	crossMaxMarkers = 6
	crossViewCount  = 3
	crossViewSpan   = 1.8 // 与 camera.through 的取景跨度一致
)

// CrossPoint 是单位体盒中的一个基准点坐标（0–1 归一化）。
type CrossPoint struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
	Z float64 `json:"z"`
}

// CrossMarker 是图上一个未标明来源的标记，坐标为连续像素：
// 原点在图片左上角，x 向右增大，y 向下增大。
type CrossMarker struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
}

// CrossView 是一张投影图的全部现有取景/裁切/吸收设置与标记。
type CrossView struct {
	Name       string        `json:"name,omitempty"`
	Yaw        float64       `json:"yaw"`
	Pitch      float64       `json:"pitch"`
	Clip       float64       `json:"clip"`
	Resolution int           `json:"resolution"`
	Density    float64       `json:"density"`
	Palette    []Stop        `json:"palette"`
	Markers    []CrossMarker `json:"markers"`
}

// CrosscheckRequest 是 POST /api/crosscheck/solve 的请求体。
type CrosscheckRequest struct {
	Size      [3]int       `json:"size"`
	Voxels    []byte       `json:"voxels"`    // Base64 的 U8 体素，X 最快、Y 次之、Z 最后
	Threshold float64      `json:"threshold"` // 透射率阈值（0–1），T >= threshold 才算可见
	Tolerance float64      `json:"tolerance"` // 标记认领的最大像素距离（>=0）
	Points    []CrossPoint `json:"points"`    // 1–12 个基准点
	Views     []CrossView  `json:"views"`     // 恰好三张图
}

// CrossMarkerInfo 是单个标记与点投影之间的几何关系。
type CrossMarkerInfo struct {
	Marker   int     `json:"marker"`
	MX       float64 `json:"mx"`
	MY       float64 `json:"my"`
	Distance float64 `json:"distance"`
	DistSq   float64 `json:"distanceSq"`
	Eligible bool    `json:"eligible"`
}

// CrossPointView 是一个点在一张图上的可见性分析。
type CrossPointView struct {
	View          int               `json:"view"`
	Visible       bool              `json:"visible"`
	InFrame       bool              `json:"inFrame"`
	InBody        bool              `json:"inBody"`
	Transmittance float64           `json:"transmittance"`
	ZeroLength    bool              `json:"zeroLength"`
	PX            float64           `json:"px"` // 点投影的连续像素坐标
	PY            float64           `json:"py"`
	Reason        string            `json:"reason,omitempty"`
	Markers       []CrossMarkerInfo `json:"markers"`
}

// CrossPointResult 是一个基准点的完整核对结果。
type CrossPointResult struct {
	Index        int              `json:"index"`
	X            float64          `json:"x"`
	Y            float64          `json:"y"`
	Z            float64          `json:"z"`
	VisibleCount int              `json:"visibleCount"`
	Confirmed    bool             `json:"confirmed"`
	Views        []CrossPointView `json:"views"`
}

// CrossEdge 是一条 (点, 图, 标记) 关联及其最优性分类。
// Status 取值：common（所有最优结果共有）、partial（仅部分最优结果出现）、
// unused（距离合格但未进入任何最优结果）。
type CrossEdge struct {
	Point    int     `json:"point"`
	View     int     `json:"view"`
	Marker   int     `json:"marker"`
	MX       float64 `json:"mx"`
	MY       float64 `json:"my"`
	Distance float64 `json:"distance"`
	DistSq   float64 `json:"distanceSq"`
	Status   string  `json:"status"`
}

// CrossViewImage 是一张图的渲染 PNG 与尺寸。
type CrossViewImage struct {
	Index      int    `json:"index"`
	Name       string `json:"name"`
	Resolution int    `json:"resolution"`
	Image      []byte `json:"image"` // PNG 字节，JSON 中为 Base64
}

// CrosscheckResponse 是核对结果。
type CrosscheckResponse struct {
	OK        bool   `json:"ok"`
	Kind      string `json:"kind,omitempty"` // invalid | error
	Error     string `json:"error,omitempty"`
	ElapsedMS int64  `json:"elapsedMs,omitempty"`

	Threshold float64 `json:"threshold"`
	Tolerance float64 `json:"tolerance"`

	PointCount int     `json:"pointCount"`
	Confirmed  int     `json:"confirmed"`
	Cost       float64 `json:"cost"` // 代表最优方案的关联距离平方和

	Views   []CrossViewImage   `json:"views"`
	Points  []CrossPointResult `json:"points"`
	Edges   []CrossEdge        `json:"edges"` // 全部距离合格关联（含分类）
	Common  []CrossEdge        `json:"commonEdges"`
	Partial []CrossEdge        `json:"partialEdges"`
	// Assignment 是字典序最优的一个代表方案（每条边带分类状态）。
	Assignment []CrossEdge `json:"assignment"`
}

type crossError struct {
	kind string
	msg  string
}

func (e *crossError) Error() string { return e.msg }

func crossInvalid(format string, args ...any) error {
	return &crossError{kind: "invalid", msg: fmt.Sprintf(format, args...)}
}

func crossFinite(x float64) bool { return !math.IsNaN(x) && !math.IsInf(x, 0) }

func validateCrosscheck(req *CrosscheckRequest) error {
	if len(req.Points) < 1 || len(req.Points) > crossMaxPoints {
		return crossInvalid("基准点数量需为 1–%d 个，收到 %d 个", crossMaxPoints, len(req.Points))
	}
	if len(req.Views) != crossViewCount {
		return crossInvalid("需要恰好三张投影图，收到 %d 张", len(req.Views))
	}
	for _, n := range req.Size {
		if n < 2 || n > 80 {
			return crossInvalid("体素尺寸每轴需为 2–80，收到 %v", req.Size)
		}
	}
	if len(req.Voxels) != req.Size[0]*req.Size[1]*req.Size[2] {
		return crossInvalid("体素长度 %d 与尺寸 %v 的乘积 %d 不一致", len(req.Voxels), req.Size, req.Size[0]*req.Size[1]*req.Size[2])
	}
	if !crossFinite(req.Threshold) || req.Threshold < 0 || req.Threshold > 1 {
		return crossInvalid("透射率阈值需为 0–1 之间的数，收到 %v", req.Threshold)
	}
	if !crossFinite(req.Tolerance) || req.Tolerance < 0 {
		return crossInvalid("像素容差需为非负数，收到 %v", req.Tolerance)
	}
	for j, p := range req.Points {
		if !crossFinite(p.X) || !crossFinite(p.Y) || !crossFinite(p.Z) {
			return crossInvalid("第 %d 个基准点坐标必须是有限数", j+1)
		}
	}
	for i, v := range req.Views {
		label := fmt.Sprintf("图 %d", i+1)
		if !crossFinite(v.Yaw) || v.Yaw < -360 || v.Yaw > 360 {
			return crossInvalid("%s 方位角需在 -360–360 之间", label)
		}
		if !crossFinite(v.Pitch) || v.Pitch < -85 || v.Pitch > 85 {
			return crossInvalid("%s 俯仰角需在 -85–85 之间", label)
		}
		if !crossFinite(v.Clip) || v.Clip < .05 || v.Clip > 1 {
			return crossInvalid("%s Z 轴保留比例需在 0.05–1 之间", label)
		}
		if v.Resolution < 32 || v.Resolution > 320 {
			return crossInvalid("%s 输出宽高需在 32–320 之间", label)
		}
		if !crossFinite(v.Density) || v.Density < .1 || v.Density > 30 {
			return crossInvalid("%s 吸收系数需在 0.1–30 之间", label)
		}
		if len(v.Markers) > crossMaxMarkers {
			return crossInvalid("%s 标记最多 %d 个，收到 %d 个", label, crossMaxMarkers, len(v.Markers))
		}
		for k, m := range v.Markers {
			if !crossFinite(m.X) || !crossFinite(m.Y) {
				return crossInvalid("%s 第 %d 个标记坐标必须是有限数", label, k+1)
			}
		}
		if err := validatePalette(v.Palette); err != nil {
			return crossInvalid("%s 传递函数无效：%v", label, err)
		}
	}
	return nil
}

// dot 是向量点积。
func (a vec) dot(b vec) float64 { return a.x*b.x + a.y*b.y + a.z*b.z }

// crossViewInfo 是一个点在一张图上的可见性分析。
type crossViewInfo struct {
	visible bool
	inFrame bool
	inBody  bool
	zeroLen bool
	trans   float64
	px, py  float64
	reason  string
	marks   []CrossMarkerInfo
}

// ccEdge 是一条距离合格的关联（点, 图, 标记）。
type ccEdge struct {
	id     int
	point  int
	view   int
	marker int
	mx, my float64
	dist   float64
	distSq float64
}

// ccBundle 是某个点确认时在其全部可见图上各认领一个标记的一组选择。
type ccBundle struct {
	point   int
	views   []int    // 该点可见的图（固定顺序）
	markers []int    // 每张可见图选中的标记序号
	edgeIDs []int    // 对应的全局边 id
	maskAdd [3]uint8 // 每张图新增的标记占用位
	cost    float64  // 组内距离平方和
}

func (b *ccBundle) available(used [3]uint8) bool {
	for i := 0; i < crossViewCount; i++ {
		if used[i]&b.maskAdd[i] != 0 {
			return false
		}
	}
	return true
}

type crossProblem struct {
	req      CrosscheckRequest
	vol      volume
	cams     [crossViewCount]camera
	res      [crossViewCount]int
	info     [][]crossViewInfo // [point][view]
	visViews [][]int           // 每个点可见的图
	edges    []ccEdge
	edgeID   map[[3]int]int // (point,view,marker) -> edge id
	bundles  [][]ccBundle   // 每个点的全部原始认领组合（未按占用过滤）
}

// projectPixel 把单位体盒坐标 P 按现有正交取景映射为连续像素坐标。
// 与 render.go 中 c.through((x+.5)/n,(y+.5)/n) 的像素中心约定一致：
// 连续像素 px 对应归一化 u=px/n。
func projectPixel(c camera, n int, p vec) (float64, float64) {
	rel := p.plus(c.origin.scale(-1))
	a := rel.dot(c.right) // 沿画面右方向的世界坐标偏移
	b := rel.dot(c.up)    // 沿画面上方向的世界坐标偏移
	px := float64(n) * (0.5 + a/crossViewSpan)
	py := float64(n) * (0.5 - b/crossViewSpan)
	return px, py
}

// segmentTransmittance 计算从入射参数 t0 到点参数 tEnd 的完整点前段透射率。
// 采样细分与 march 相同：步长 v.step()，段长均分为 count 段，在每段中点
// 用体数据双线性插值和现有吸收材质（palette -> opacity）取消光，
// alpha=1-exp(-density*opacity*dt)，整段透射率为 exp(-Σ density*opacity*dt)。
// 不做 composite 的 through>0.004 提前终止；零长度段返回 1（全透）。
func segmentTransmittance(v volume, r ray, palette []Stop, density, t0, tEnd float64) (float64, bool) {
	seg := tEnd - t0
	if seg <= 0 {
		return 1, true
	}
	count := int(math.Ceil(seg / v.step()))
	if count < 1 {
		count = 1
	}
	dt := seg / float64(count)
	tau := 0.0
	for i := 0; i < count; i++ {
		t := t0 + (float64(i)+0.5)*dt
		scalar := v.interpolate(r.origin.plus(r.dir.scale(t)))
		_, opacity := material(palette, scalar)
		tau += density * opacity * dt
	}
	return math.Exp(-tau), false
}

func (p *crossProblem) analyzePoint(j, i int, pt CrossPoint) crossViewInfo {
	view := p.req.Views[i]
	c := p.cams[i]
	n := p.res[i]
	pv := vec{pt.X, pt.Y, pt.Z}
	px, py := projectPixel(c, n, pv)
	info := crossViewInfo{px: px, py: py, trans: 1}

	// 画幅：含左/上边，不含右/下边。
	info.inFrame = px >= 0 && px < float64(n) && py >= 0 && py < float64(n)

	// 闭合保留体：单位盒与 Z 裁切平板 [0, clip] 的交（见 extent.go inside）。
	info.inBody = pt.X >= 0 && pt.X <= 1 && pt.Y >= 0 && pt.Y <= 1 &&
		pt.Z >= 0 && pt.Z <= view.Clip

	// 投影像素对应的射线；正交下 P 恰在该射线上。
	r := c.through(px/float64(n), py/float64(n))
	t0, _ := r.inside(view.Clip)
	tPoint := pv.plus(c.origin.scale(-1)).dot(c.forward)
	t, zero := segmentTransmittance(p.vol, r, view.Palette, view.Density, t0, tPoint)
	info.trans = t
	info.zeroLen = zero

	info.marks = make([]CrossMarkerInfo, len(view.Markers))
	for k, m := range view.Markers {
		dx, dy := px-m.X, py-m.Y
		d := math.Hypot(dx, dy)
		d2 := dx*dx + dy*dy
		info.marks[k] = CrossMarkerInfo{
			Marker: k, MX: m.X, MY: m.Y,
			Distance: d, DistSq: d2,
			Eligible: d <= p.req.Tolerance,
		}
	}

	switch {
	case !info.inFrame:
		info.reason = fmt.Sprintf("投影像素 (%.2f, %.2f) 落在画幅 %d×%d 之外（左/上含边、右/下不含边）", px, py, n, n)
	case !info.inBody:
		info.reason = fmt.Sprintf("坐标 (%.3f, %.3f, %.3f) 不在闭合保留体内（Z 保留上界 clip=%.2f）", pt.X, pt.Y, pt.Z, view.Clip)
	case t < p.req.Threshold:
		info.reason = fmt.Sprintf("点前段透射率 %.4f 低于阈值 %.4f", t, p.req.Threshold)
	}
	info.visible = info.inFrame && info.inBody && t >= p.req.Threshold
	return info
}

func buildCrossProblem(req CrosscheckRequest) (*crossProblem, error) {
	if err := validateCrosscheck(&req); err != nil {
		return nil, err
	}
	p := &crossProblem{
		req:    req,
		vol:    volume{x: req.Size[0], y: req.Size[1], z: req.Size[2], data: req.Voxels},
		edgeID: map[[3]int]int{},
	}
	for i := 0; i < crossViewCount; i++ {
		p.cams[i] = look(req.Views[i].Yaw, req.Views[i].Pitch)
		p.res[i] = req.Views[i].Resolution
	}
	m := len(req.Points)
	p.info = make([][]crossViewInfo, m)
	p.visViews = make([][]int, m)
	for j, pt := range req.Points {
		p.info[j] = make([]crossViewInfo, crossViewCount)
		for i := 0; i < crossViewCount; i++ {
			info := p.analyzePoint(j, i, pt)
			p.info[j][i] = info
			if info.visible {
				p.visViews[j] = append(p.visViews[j], i)
			}
			for k, mi := range info.marks {
				if !mi.Eligible {
					continue
				}
				id := len(p.edges)
				p.edges = append(p.edges, ccEdge{
					id: id, point: j, view: i, marker: k,
					mx: mi.MX, my: mi.MY, dist: mi.Distance, distSq: mi.DistSq,
				})
				p.edgeID[[3]int{j, i, k}] = id
			}
		}
	}

	// 每个点的确认组合：在其每张可见图的合格标记中做笛卡尔积。
	p.bundles = make([][]ccBundle, m)
	for j := 0; j < m; j++ {
		vvs := p.visViews[j]
		if len(vvs) < 2 {
			continue // 可见图不足两张，不可能确认
		}
		lists := make([][]int, len(vvs))
		feasible := true
		for r, i := range vvs {
			for k, mi := range p.info[j][i].marks {
				if mi.Eligible {
					lists[r] = append(lists[r], k)
				}
			}
			if len(lists[r]) == 0 {
				feasible = false
				break
			}
		}
		if !feasible {
			continue
		}
		var combos [][]int
		var gen func(r int, cur []int)
		gen = func(r int, cur []int) {
			if r == len(vvs) {
				combos = append(combos, append([]int(nil), cur...))
				return
			}
			for _, k := range lists[r] {
				gen(r+1, append(append([]int(nil), cur...), k))
			}
		}
		gen(0, nil)
		for _, combo := range combos {
			b := ccBundle{point: j, views: append([]int(nil), vvs...), markers: append([]int(nil), combo...)}
			for r, i := range vvs {
				k := combo[r]
				id := p.edgeID[[3]int{j, i, k}]
				b.edgeIDs = append(b.edgeIDs, id)
				b.maskAdd[i] = 1 << uint(k)
				b.cost += p.edges[id].distSq
			}
			p.bundles[j] = append(p.bundles[j], b)
		}
		// 确定性顺序：按标记序号元组排序，保证代表方案与测试可复现。
		sort.Slice(p.bundles[j], func(a, b int) bool {
			ba, bb := p.bundles[j][a], p.bundles[j][b]
			for r := range ba.markers {
				if ba.markers[r] != bb.markers[r] {
					return ba.markers[r] < bb.markers[r]
				}
			}
			return false
		})
	}
	return p, nil
}

type ccVal struct {
	count int
	cost  float64
}

func ccBetter(a, b ccVal) bool {
	if a.count != b.count {
		return a.count > b.count
	}
	return a.cost < b.cost
}

// ccCostClose 判定两个平方和是否在浮点累计误差范围内相等。
// 测试夹具使用整数像素偏移时距离平方为精确整数，不会用到容差；
// 容差仅用于任意连续坐标下对称最优解的浮点稳定性。
func ccCostClose(a, b float64) bool {
	d := math.Abs(a - b)
	scale := math.Max(1, math.Max(math.Abs(a), math.Abs(b)))
	return d <= 1e-12*scale || d <= 1e-9
}

func ccSame(a, b ccVal) bool {
	return a.count == b.count && ccCostClose(a.cost, b.cost)
}

func ccStateKey(m [3]uint8) uint64 {
	return uint64(m[0]) | uint64(m[1])<<8 | uint64(m[2])<<16
}

func ccMasksOf(key uint64) [3]uint8 {
	return [3]uint8{uint8(key), uint8(key >> 8), uint8(key >> 16)}
}

func ccAddMask(key uint64, add [3]uint8) uint64 {
	return key | uint64(add[0]) | uint64(add[1])<<8 | uint64(add[2])<<16
}

type ccBEntry struct {
	v    ccVal // 从该状态/阶段出发的后缀最优值
	skip bool
	b    *ccBundle
	next uint64
}

type crossSolution struct {
	global     ccVal
	status     []string // 每条 edge id 的分类：common/partial/unused
	repEdgeIDs []int
	repCost    float64
	confirmed  int
}

// solveCrosscheckMatching 运行前向/后向 DP 并完成全部最优结果的关联分类。
func solveCrosscheckMatching(p *crossProblem) *crossSolution {
	m := len(p.req.Points)

	// 前向 DP：F[j][state] = 处理完前 j 个点后到达 state 的最优前缀。
	F := make([]map[uint64]ccVal, m+1)
	F[0] = map[uint64]ccVal{0: {count: 0, cost: 0}}
	for j := 0; j < m; j++ {
		cur := map[uint64]ccVal{}
		put := func(key uint64, v ccVal) {
			if old, ok := cur[key]; !ok || ccBetter(v, old) {
				cur[key] = v
			}
		}
		for s, fv := range F[j] {
			put(s, fv) // 该点不确认
			used := ccMasksOf(s)
			for bi := range p.bundles[j] {
				b := &p.bundles[j][bi]
				if !b.available(used) {
					continue
				}
				ns := ccAddMask(s, b.maskAdd)
				put(ns, ccVal{count: fv.count + 1, cost: fv.cost + b.cost})
			}
		}
		F[j+1] = cur
	}

	// 后向 DP：B[j][state] = 从 state 出发处理点 j..m-1 的最优后缀与局部选择。
	B := make([]map[uint64]*ccBEntry, m+1)
	B[m] = map[uint64]*ccBEntry{}
	for key := range F[m] {
		B[m][key] = &ccBEntry{v: ccVal{0, 0}, skip: true, next: key}
	}
	for j := m - 1; j >= 0; j-- {
		Bj := map[uint64]*ccBEntry{}
		for s := range F[j] {
			used := ccMasksOf(s)
			skipSuf := B[j+1][s]
			best := skipSuf.v
			entry := &ccBEntry{v: best, skip: true, next: s}
			for bi := range p.bundles[j] {
				b := &p.bundles[j][bi]
				if !b.available(used) {
					continue
				}
				ns := ccAddMask(s, b.maskAdd)
				suf := B[j+1][ns].v
				cand := ccVal{count: 1 + suf.count, cost: b.cost + suf.cost}
				if ccBetter(cand, best) {
					best = cand
					entry = &ccBEntry{v: cand, b: b, next: ns}
				}
			}
			Bj[s] = entry
		}
		B[j] = Bj
	}

	global := B[0][0].v

	// 分类扫描：找出每个点上能参与某个全局最优解的局部选择。
	optSkip := make([]bool, m)
	optMarker := make([]map[int]map[int]bool, m) // [j][view][marker]
	for j := 0; j < m; j++ {
		optMarker[j] = map[int]map[int]bool{}
		for s, fv := range F[j] {
			used := ccMasksOf(s)
			skipSuf := B[j+1][s].v
			skipKey := ccVal{count: fv.count + skipSuf.count, cost: fv.cost + skipSuf.cost}
			if ccSame(skipKey, global) {
				optSkip[j] = true
			}
			for bi := range p.bundles[j] {
				b := &p.bundles[j][bi]
				if !b.available(used) {
					continue
				}
				ns := ccAddMask(s, b.maskAdd)
				suf := B[j+1][ns].v
				key := ccVal{count: fv.count + 1 + suf.count, cost: fv.cost + b.cost + suf.cost}
				if !ccSame(key, global) {
					continue
				}
				for r, i := range b.views {
					k := b.markers[r]
					if optMarker[j][i] == nil {
						optMarker[j][i] = map[int]bool{}
					}
					optMarker[j][i][k] = true
				}
			}
		}
	}

	status := make([]string, len(p.edges))
	for id, e := range p.edges {
		appears := optMarker[e.point][e.view] != nil && optMarker[e.point][e.view][e.marker]
		if !appears {
			status[id] = "unused"
			continue
		}
		avoidable := optSkip[e.point]
		if !avoidable {
			for k := range optMarker[e.point][e.view] {
				if k != e.marker {
					avoidable = true
					break
				}
			}
		}
		if avoidable {
			status[id] = "partial"
		} else {
			status[id] = "common"
		}
	}

	// 沿后向选择重建一个代表最优方案。
	s := uint64(0)
	sol := &crossSolution{global: global, status: status, confirmed: global.count}
	for j := 0; j < m; j++ {
		entry := B[j][s]
		if entry == nil {
			break
		}
		if entry.b != nil {
			b := entry.b
			sol.repEdgeIDs = append(sol.repEdgeIDs, b.edgeIDs...)
			sol.repCost += b.cost
		}
		s = entry.next
	}
	return sol
}

// solveCrosscheckRequest 是 HTTP 与测试共用的入口。
func solveCrosscheckRequest(req CrosscheckRequest) (*CrosscheckResponse, error) {
	p, err := buildCrossProblem(req)
	if err != nil {
		return nil, err
	}
	sol := solveCrosscheckMatching(p)

	resp := &CrosscheckResponse{
		OK:         true,
		Threshold:  req.Threshold,
		Tolerance:  req.Tolerance,
		PointCount: len(req.Points),
		Confirmed:  sol.confirmed,
		Cost:       sol.repCost,
		Views:      make([]CrossViewImage, crossViewCount),
		Points:     make([]CrossPointResult, len(req.Points)),
		Common:     []CrossEdge{},
		Partial:    []CrossEdge{},
	}

	// 渲染三张现有吸收合成图（与 /api/run 同一管线）。
	for i := 0; i < crossViewCount; i++ {
		v := req.Views[i]
		rr := request{
			Size:       req.Size,
			Voxels:     req.Voxels,
			Palette:    v.Palette,
			Mode:       "composite",
			Yaw:        v.Yaw,
			Pitch:      v.Pitch,
			Clip:       v.Clip,
			Resolution: v.Resolution,
			Density:    v.Density,
		}
		img, err := pngBytes(render(p.vol, p.cams[i], rr))
		if err != nil {
			return nil, fmt.Errorf("图 %d 渲染失败：%w", i+1, err)
		}
		resp.Views[i] = CrossViewImage{Index: i, Name: v.Name, Resolution: v.Resolution, Image: img}
	}

	for j, pt := range req.Points {
		pr := CrossPointResult{Index: j, X: pt.X, Y: pt.Y, Z: pt.Z, Views: make([]CrossPointView, crossViewCount)}
		for i := 0; i < crossViewCount; i++ {
			info := p.info[j][i]
			pv := CrossPointView{
				View: i, Visible: info.visible, InFrame: info.inFrame, InBody: info.inBody,
				Transmittance: info.trans, ZeroLength: info.zeroLen,
				PX: info.px, PY: info.py, Reason: info.reason,
				Markers: append([]CrossMarkerInfo(nil), info.marks...),
			}
			if info.visible {
				pr.VisibleCount++
			}
			pr.Views[i] = pv
		}
		pr.Confirmed = sol.pointConfirmed(j, p)
		resp.Points[j] = pr
	}

	// 关联边输出（按点、图、标记排序）。
	resp.Edges = make([]CrossEdge, 0, len(p.edges))
	for _, e := range p.edges {
		ce := CrossEdge{
			Point: e.point, View: e.view, Marker: e.marker,
			MX: e.mx, MY: e.my, Distance: e.dist, DistSq: e.distSq,
			Status: sol.status[e.id],
		}
		resp.Edges = append(resp.Edges, ce)
		switch ce.Status {
		case "common":
			resp.Common = append(resp.Common, ce)
		case "partial":
			resp.Partial = append(resp.Partial, ce)
		}
	}
	sortCrossEdges(resp.Edges)
	sortCrossEdges(resp.Common)
	sortCrossEdges(resp.Partial)

	// 代表方案的边（带分类），按点/图/标记排序。
	resp.Assignment = make([]CrossEdge, 0, len(sol.repEdgeIDs))
	for _, id := range sol.repEdgeIDs {
		e := p.edges[id]
		resp.Assignment = append(resp.Assignment, CrossEdge{
			Point: e.point, View: e.view, Marker: e.marker,
			MX: e.mx, MY: e.my, Distance: e.dist, DistSq: e.distSq,
			Status: sol.status[id],
		})
	}
	sortCrossEdges(resp.Assignment)
	return resp, nil
}

// pointConfirmed 根据代表方案中该点是否有关联判断。
func (sol *crossSolution) pointConfirmed(j int, p *crossProblem) bool {
	for _, id := range sol.repEdgeIDs {
		if p.edges[id].point == j {
			return true
		}
	}
	return false
}

func sortCrossEdges(es []CrossEdge) {
	sort.Slice(es, func(a, b int) bool {
		if es[a].Point != es[b].Point {
			return es[a].Point < es[b].Point
		}
		if es[a].View != es[b].View {
			return es[a].View < es[b].View
		}
		return es[a].Marker < es[b].Marker
	})
}
