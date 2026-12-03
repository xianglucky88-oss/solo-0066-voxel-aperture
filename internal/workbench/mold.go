package workbench

// 条形展件 · 两片直抽模求解器（X-Z 格网）。
//
// 模型约定（与任务描述逐句对应）：
//
//   - 坯料是 X×Z 的 U8 二值/标量 RAW，格序 X 最快：index = x + X*z，
//     X 最多 4 格、Z 最多 6 格。字节值达到正阈值 Threshold 的格是“原件” P。
//   - 按 X-/X+/Z-/Z+ 四个方向各自指定的非负整格余量，把每个原件格外扩成
//     轴对齐矩形，取所有矩形的并集（即方向化膨胀）作为模腔 C。
//   - 模腔为空，或模腔到达坯料任意外缘（x=0、x=X-1、z=0、z=Z-1）时不出方案。
//   - 其余格 R=G\\C 必须恰好分给一侧半模：owner=0 为低 Z 半模（沿 -Z 抽出），
//     owner=1 为高 Z 半模（沿 +Z 抽出）。最低 Z 层 z=0 全部归低 Z 半模，
//     最高 Z 层 z=Z-1 全部归高 Z 半模。
//   - 直抽可行性：低半模每个格沿 -Z 逐格平移出坯料，沿途不得遇到模腔 C 或
//     高半模的格；高半模对称地沿 +Z 检查 C 与低半模。两半初始贴合（共边）允许。
//   - 接缝：模腔壁面是 C 与 R 之间的单位格边（每条壁面由其 R 侧格所属半模承托）。
//     在 X-Z 格网中，于同一格点相接的每一对腔壁面即“一对共边腔壁面”
//     （对应三维体素中共享一条格边的两个腔壁面）；若两面由不同半模承托，
//     该对计一道分模接缝。用户标出的禁缝格边不得出现在任何接缝对中。
//   - 目标：接缝对数最少；并列时按 RAW 格序扫描所有受配格，第一个分配不同的
//     格优先分给低 Z 半模（字典序 A<B）。
//
// 由于 X≤4、Z≤6，可解实例中自由格至多 15 个（24 格减去至少 1 个内腔格与
// 两层共 2X 个强制锚点格），求解器直接枚举全部锚点外分配，给出全局最优与
// 精确并列裁决；mold_test.go 中另有独立暴力预言机对照随机实例。

import (
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"
)

const (
	moldMaxX      = 4
	moldMaxZ      = 6
	moldMaxMargin = 64
)

// MoldPoint 是 X-Z 格网中的格坐标（格索引，不是像素）。
type MoldPoint struct {
	X int `json:"x"`
	Z int `json:"z"`
}

// MoldCell 是一个格的坐标。
type MoldCell struct {
	X int `json:"x"`
	Z int `json:"z"`
}

// MoldEdge 标识 X-Z 格网上的一条单位格边。
//
//	Dir="H"：沿 X 方向的横边，位于 Z 边界 B=k（0..Z，k=0 为坯料底边、
//	         k=Z 为顶边），段覆盖第 A=a 列（x∈[a,a+1]）。
//	Dir="V"：沿 Z 方向的竖边，位于 X 边界 B=i（0..X），段覆盖第 A=a 行
//	         （z∈[a,a+1]）。
type MoldEdge struct {
	Dir string `json:"dir"`
	A   int    `json:"a"`
	B   int    `json:"b"`
}

// Key 返回边的稳定字符串标识，用于禁缝集合与诊断。
func (e MoldEdge) Key() string { return e.Dir + ":" + strconv.Itoa(e.A) + ":" + strconv.Itoa(e.B) }

// String 给出可读坐标，如 H(x=1,z边界=5) / V(z=3,x边界=1)。
func (e MoldEdge) String() string {
	if e.Dir == "H" {
		return fmt.Sprintf("横边(x=%d..%d, Z边界=%d)", e.A, e.A+1, e.B)
	}
	return fmt.Sprintf("竖边(Z=%d..%d, X边界=%d)", e.A, e.A+1, e.B)
}

// UnmarshalJSON 同时接受对象形式 {"dir":"H","a":0,"b":1} 与紧凑字符串 "H:0:1"。
func (e *MoldEdge) UnmarshalJSON(data []byte) error {
	var s string
	if err := json.Unmarshal(data, &s); err == nil {
		parts := strings.Split(s, ":")
		if len(parts) != 3 {
			return fmt.Errorf("格边标识 %q 应为 H:a:b 或 V:a:b", s)
		}
		dir := strings.ToUpper(parts[0])
		if dir != "H" && dir != "V" {
			return fmt.Errorf("格边方向 %q 只能是 H（横边）或 V（竖边）", parts[0])
		}
		a, err1 := strconv.Atoi(parts[1])
		b, err2 := strconv.Atoi(parts[2])
		if err1 != nil || err2 != nil {
			return fmt.Errorf("格边标识 %q 的坐标必须是整数", s)
		}
		e.Dir, e.A, e.B = dir, a, b
		return nil
	}
	var obj struct {
		Dir string `json:"dir"`
		A   int    `json:"a"`
		B   int    `json:"b"`
	}
	if err := json.Unmarshal(data, &obj); err != nil {
		return err
	}
	obj.Dir = strings.ToUpper(obj.Dir)
	if obj.Dir != "H" && obj.Dir != "V" {
		return fmt.Errorf("格边 dir 只能是 \"H\" 或 \"V\"，收到 %q", obj.Dir)
	}
	e.Dir, e.A, e.B = obj.Dir, obj.A, obj.B
	return nil
}

// MoldMargin 是各轴正反两侧的非负整格外扩余量。
type MoldMargin struct {
	XNeg int `json:"xNeg"` // 向 -X
	XPos int `json:"xPos"` // 向 +X
	ZNeg int `json:"zNeg"` // 向 -Z（低 Z 侧）
	ZPos int `json:"zPos"` // 向 +Z（高 Z 侧）
}

// MoldRequest 是 /api/mold/solve 的输入，也是 /api/mold/verify 的当前模腔参数。
type MoldRequest struct {
	X         int        `json:"x"`
	Z         int        `json:"z"`
	Raw       []byte     `json:"raw"` // 长度 X*Z，X 最快；JSON 中为 Base64
	Threshold int        `json:"threshold"`
	Margin    MoldMargin `json:"margin"`
	Forbidden []MoldEdge `json:"forbidden"`
}

// MoldSeam 是一道接缝：同一格点相接、由不同半模承托的一对腔壁面。
type MoldSeam struct {
	Vertex MoldPoint `json:"vertex"` // 交汇格点 (x边界 i, z边界 k)
	Face1  MoldEdge  `json:"face1"`
	Face2  MoldEdge  `json:"face2"`
	Half1  int       `json:"half1"` // 壁面 1 的承托半模：0=低Z(-Z)，1=高Z(+Z)
	Half2  int       `json:"half2"`
}

// MoldPullEvent 描述一次直抽碰撞的定位。
type MoldPullEvent struct {
	Side        int      `json:"side"`        // 0=低Z半模(-Z)，1=高Z半模(+Z)
	Cell        MoldCell `json:"cell"`        // 抽移半模上的受阻格
	Blocker     MoldCell `json:"blocker"`     // 沿途阻挡格（模腔或另一半）
	BlockerKind string   `json:"blockerKind"` // "cavity" | "other-half"
	Step        int      `json:"step"`        // 平移步数
}

// MoldFinding 是外部实物验件的一类缺陷定位。
type MoldFinding struct {
	Kind    string          `json:"kind"` // missing|intrusion|overlap|pull|forbidden
	Title   string          `json:"title"`
	Message string          `json:"message"`
	Cells   []MoldCell      `json:"cells,omitempty"`
	Edges   []MoldEdge      `json:"edges,omitempty"`
	Seams   []MoldSeam      `json:"seams,omitempty"`
	Events  []MoldPullEvent `json:"events,omitempty"`
	Details []string        `json:"details,omitempty"`
}

// MoldResponse 是求解结果；无解或非法时 OK=false。
type MoldResponse struct {
	OK        bool       `json:"ok"`
	Kind      string     `json:"kind,omitempty"` // invalid | infeasible
	Error     string     `json:"error,omitempty"`
	X         int        `json:"x"`
	Z         int        `json:"z"`
	Threshold int        `json:"threshold"`
	Margin    MoldMargin `json:"margin"`

	Original    []MoldCell `json:"original"` // 达到阈值的原件格 P
	Cavity      []MoldCell `json:"cavity"`   // 模腔格 C
	CavityCount int        `json:"cavityCount"`
	Forbidden   []MoldEdge `json:"forbidden"`
	ForbiddenOK bool       `json:"forbiddenOK"` // 所选方案在全部禁缝边上无接缝

	SeamCount  int         `json:"seamCount"`
	Seams      []MoldSeam  `json:"seams"`
	SeamEdges  []MoldEdge  `json:"seamEdges"`  // 接缝对涉及的全部格边（用于高亮）
	SeamPoints []MoldPoint `json:"seamPoints"` // 接缝交汇格点（去重）

	// Assignment 按 RAW 格序（index=x+X*z）给出每格归属：-1=模腔，0=低Z半模，1=高Z半模。
	Assignment []int      `json:"assignment"`
	LowCells   []MoldCell `json:"lowCells"`
	HighCells  []MoldCell `json:"highCells"`
	LowRaw     []byte     `json:"lowRaw"` // 同尺寸二值 RAW：255=料，0=空
	HighRaw    []byte     `json:"highRaw"`
	PullOK     bool       `json:"pullOK"`

	Enumerated int   `json:"enumerated"` // 枚举的候选分配数
	ElapsedMS  int64 `json:"elapsedMs"`
}

// MoldVerifyRequest 在外载入一对同规格半模 RAW。
type MoldVerifyRequest struct {
	MoldRequest
	LowRaw  []byte `json:"lowRaw"`  // 低 Z 半模（沿 -Z 抽）
	HighRaw []byte `json:"highRaw"` // 高 Z 半模（沿 +Z 抽）
}

// MoldVerifyResponse 是外部实物验件结果。
type MoldVerifyResponse struct {
	OK                bool           `json:"ok"`
	Error             string         `json:"error,omitempty"`
	Kind              string         `json:"kind,omitempty"`
	X                 int            `json:"x"`
	Z                 int            `json:"z"`
	Accepted          bool           `json:"accepted"`
	SeamCount         int            `json:"seamCount"`
	OptimalSeamCount  int            `json:"optimalSeamCount"`
	SeamsMore         bool           `json:"seamsMore"`
	Seams             []MoldSeam     `json:"seams"`
	SeamEdges         []MoldEdge     `json:"seamEdges"`
	SeamPoints        []MoldPoint    `json:"seamPoints"`
	Assignment        []int          `json:"assignment"` // 无歧义归属：-1 腔/缺失/重叠，0/1 半模
	Summary           map[string]int `json:"summary"`
	Findings          []MoldFinding  `json:"findings"`
	LowMaterialCount  int            `json:"lowMaterialCount"`
	HighMaterialCount int            `json:"highMaterialCount"`
}

type moldError struct {
	kind string // invalid | infeasible
	msg  string
}

func (e *moldError) Error() string { return e.msg }

func moldInvalid(format string, args ...any) error {
	return &moldError{kind: "invalid", msg: fmt.Sprintf(format, args...)}
}

func moldInfeasible(format string, args ...any) error {
	return &moldError{kind: "infeasible", msg: fmt.Sprintf(format, args...)}
}

func moldIndex(x, z, X int) int { return x + X*z }

// moldProblem 是校验后的求解上下文。
type moldProblem struct {
	req       MoldRequest
	x, z, n   int
	threshold int
	margin    MoldMargin

	original []bool // P
	cavity   []bool // C
	cCells   []MoldCell

	rOrder     []int // 所有非腔格的 RAW 索引，升序
	anchorLow  []int // z=0 层的 R 索引（强制 0）
	anchorHigh []int // z=Z-1 层的 R 索引（强制 1）
	free       []int // 其余 R 索引（枚举变量）

	forbidden map[string]MoldEdge
}

func buildMoldProblem(req MoldRequest) (*moldProblem, error) {
	if req.X < 1 || req.X > moldMaxX {
		return nil, moldInvalid("X 必须在 1–%d 格之间，收到 %d", moldMaxX, req.X)
	}
	if req.Z < 1 || req.Z > moldMaxZ {
		return nil, moldInvalid("Z 必须在 1–%d 格之间，收到 %d", moldMaxZ, req.Z)
	}
	want := req.X * req.Z
	if len(req.Raw) != want {
		return nil, moldInvalid("RAW 长度为 %d 字节，应为 X×Z=%d 字节（X 最快格序）", len(req.Raw), want)
	}
	th := req.Threshold
	if th == 0 {
		th = 1 // 页面默认“非零阈值”=1，即所有非零字节都是原件
	}
	if th < 1 || th > 255 {
		return nil, moldInvalid("阈值必须是 1–255 的非负整数，收到 %d", req.Threshold)
	}
	m := req.Margin
	if m.XNeg < 0 || m.XPos < 0 || m.ZNeg < 0 || m.ZPos < 0 {
		return nil, moldInvalid("各轴正反两侧余量必须是非负整数")
	}
	if m.XNeg > moldMaxMargin || m.XPos > moldMaxMargin || m.ZNeg > moldMaxMargin || m.ZPos > moldMaxMargin {
		return nil, moldInvalid("单侧余量不能超过 %d 格", moldMaxMargin)
	}
	fb := make(map[string]MoldEdge, len(req.Forbidden))
	for _, e := range req.Forbidden {
		if err := validateMoldEdge(e, req.X, req.Z); err != nil {
			return nil, moldInvalid("%s", err.Error())
		}
		fb[e.Key()] = e
	}

	p := &moldProblem{req: req, x: req.X, z: req.Z, n: want, threshold: th, margin: m, forbidden: fb}
	p.original = make([]bool, want)
	for i, v := range req.Raw {
		if int(v) >= th {
			p.original[i] = true
		}
	}
	hasOriginal := false
	for _, ok := range p.original {
		if ok {
			hasOriginal = true
			break
		}
	}
	if !hasOriginal {
		return nil, moldInfeasible("原件为空：RAW 中没有任何格达到非零阈值 %d，外扩后模腔为空。按规则模腔为空时不出方案，请降低阈值或检查 RAW。", th)
	}

	// 方向化余量外扩：C = ⋃_{p∈P} [p.x-xNeg, p.x+xPos] × [p.z-zNeg, p.z+zPos]，裁剪到格网。
	p.cavity = make([]bool, want)
	for cz := 0; cz < p.z; cz++ {
		for cx := 0; cx < p.x; cx++ {
			for pz := 0; pz < p.z; pz++ {
				for px := 0; px < p.x; px++ {
					if !p.original[moldIndex(px, pz, p.x)] {
						continue
					}
					if cx >= px-m.XNeg && cx <= px+m.XPos &&
						cz >= pz-m.ZNeg && cz <= pz+m.ZPos {
						p.cavity[moldIndex(cx, cz, p.x)] = true
						goto nextCell
					}
				}
			}
		nextCell:
		}
	}
	for i, c := range p.cavity {
		if c {
			x, z := i%p.x, i/p.x
			p.cCells = append(p.cCells, MoldCell{X: x, Z: z})
		}
	}
	if len(p.cCells) == 0 {
		return nil, moldInfeasible("模腔为空：余量外扩后没有得到任何模腔格，按规则不出方案。")
	}

	// 模腔到达坯料外缘 → 不出方案，并给出具体侧边。
	sides := touchedSideNames(p.cCells, p.x, p.z)
	if len(sides) > 0 {
		return nil, moldInfeasible("模腔到达坯料外缘（触及 %s）：模腔必须完整包在坯料内部，两片直抽模才能围成封闭腔，按规则不出方案。请减小对应方向余量或改用更大的坯料 RAW。", strings.Join(sides, "、"))
	}

	for i := 0; i < p.n; i++ {
		if p.cavity[i] {
			continue
		}
		p.rOrder = append(p.rOrder, i)
		z := i / p.x
		switch z {
		case 0:
			p.anchorLow = append(p.anchorLow, i)
		case p.z - 1:
			p.anchorHigh = append(p.anchorHigh, i)
		default:
			p.free = append(p.free, i)
		}
	}
	return p, nil
}

func touchedSideNames(cells []MoldCell, X, Z int) []string {
	seen := map[string]bool{}
	var out []string
	add := func(s string) {
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	for _, c := range cells {
		if c.X == 0 {
			add("-X 侧外缘（x=0）")
		}
		if c.X == X-1 {
			add(fmt.Sprintf("+X 侧外缘（x=%d）", X-1))
		}
		if c.Z == 0 {
			add("-Z 侧外缘（z=0，最低 Z 层）")
		}
		if c.Z == Z-1 {
			add(fmt.Sprintf("+Z 侧外缘（z=%d，最高 Z 层）", Z-1))
		}
	}
	return out
}

func validateMoldEdge(e MoldEdge, X, Z int) error {
	switch e.Dir {
	case "H":
		if e.A < 0 || e.A >= X {
			return moldInvalid("横边 %s 的段列 a=%d 超出 0..%d", e.Key(), e.A, X-1)
		}
		if e.B < 0 || e.B > Z {
			return moldInvalid("横边 %s 的 Z 边界 b=%d 超出 0..%d", e.Key(), e.B, Z)
		}
	case "V":
		if e.A < 0 || e.A >= Z {
			return moldInvalid("竖边 %s 的段行 a=%d 超出 0..%d", e.Key(), e.A, Z-1)
		}
		if e.B < 0 || e.B > X {
			return moldInvalid("竖边 %s 的 X 边界 b=%d 超出 0..%d", e.Key(), e.B, X)
		}
	default:
		return moldInvalid("格边方向必须是 H 或 V，收到 %q", e.Dir)
	}
	return nil
}

// ownerOfCandidate 由枚举掩码构造完整归属数组：-1 模腔，0 低半模，1 高半模。
// 锚点层固定；free[k] 对应掩码第 k 位（0=低，1=高）。
func (p *moldProblem) ownerOf(mask int) []int {
	owner := make([]int, p.n)
	for i := range owner {
		if p.cavity[i] {
			owner[i] = -1
		} else {
			owner[i] = -2 // 未赋值（不应残留）
		}
	}
	for _, i := range p.anchorLow {
		owner[i] = 0
	}
	for _, i := range p.anchorHigh {
		owner[i] = 1
	}
	for k, i := range p.free {
		if mask>>k&1 == 0 {
			owner[i] = 0
		} else {
			owner[i] = 1
		}
	}
	return owner
}

// pullConflicts 检查归属方案的直抽碰撞，返回全部受阻事件。
// owner 中 -1 表示模腔；其余 0/1 为两半。
func pullConflicts(owner []int, cavity []bool, X, Z int) []MoldPullEvent {
	var events []MoldPullEvent
	for i, side := range owner {
		if side != 0 && side != 1 {
			continue
		}
		x, z := i%X, i/X
		if side == 0 {
			// 低 Z 半模沿 -Z：z -> z-step。
			for step := 1; ; step++ {
				nz := z - step
				if nz < 0 {
					break
				}
				j := moldIndex(x, nz, X)
				if cavity[j] {
					events = append(events, MoldPullEvent{Side: 0, Cell: MoldCell{X: x, Z: z}, Blocker: MoldCell{X: x, Z: nz}, BlockerKind: "cavity", Step: step})
					break
				}
				if owner[j] == 1 {
					events = append(events, MoldPullEvent{Side: 0, Cell: MoldCell{X: x, Z: z}, Blocker: MoldCell{X: x, Z: nz}, BlockerKind: "other-half", Step: step})
					break
				}
			}
		} else {
			// 高 Z 半模沿 +Z。
			for step := 1; ; step++ {
				nz := z + step
				if nz >= Z {
					break
				}
				j := moldIndex(x, nz, X)
				if cavity[j] {
					events = append(events, MoldPullEvent{Side: 1, Cell: MoldCell{X: x, Z: z}, Blocker: MoldCell{X: x, Z: nz}, BlockerKind: "cavity", Step: step})
					break
				}
				if owner[j] == 0 {
					events = append(events, MoldPullEvent{Side: 1, Cell: MoldCell{X: x, Z: z}, Blocker: MoldCell{X: x, Z: nz}, BlockerKind: "other-half", Step: step})
					break
				}
			}
		}
	}
	return events
}

// materialPullConflicts 用于外部 RAW：直接用两半的料格集合做扫掠检查，
// 重叠格、缺料格等缺陷不影响路径碰撞的定位。
func materialPullConflicts(low, high, cavity []bool, X, Z int) []MoldPullEvent {
	var events []MoldPullEvent
	add := func(side int, x, z, nz int, blockerCavity bool) {
		kind := "other-half"
		if blockerCavity {
			kind = "cavity"
		}
		events = append(events, MoldPullEvent{
			Side: side, Cell: MoldCell{X: x, Z: z},
			Blocker: MoldCell{X: x, Z: nz}, BlockerKind: kind,
			Step: absInt(z - nz),
		})
	}
	for i := 0; i < X*Z; i++ {
		x, z := i%X, i/X
		if low[i] {
			for nz := z - 1; nz >= 0; nz-- {
				j := moldIndex(x, nz, X)
				if cavity[j] || high[j] {
					add(0, x, z, nz, cavity[j])
					break
				}
			}
		}
		if high[i] {
			for nz := z + 1; nz < Z; nz++ {
				j := moldIndex(x, nz, X)
				if cavity[j] || low[j] {
					add(1, x, z, nz, cavity[j])
					break
				}
			}
		}
	}
	// 去重（同一 侧/移动格/阻挡格 只留一条）。
	seen := map[string]bool{}
	out := make([]MoldPullEvent, 0, len(events))
	for _, ev := range events {
		k := fmt.Sprintf("%d|%d,%d|%d,%d|%d", ev.Side, ev.Cell.X, ev.Cell.Z, ev.Blocker.X, ev.Blocker.Z, ev.Step)
		if seen[k] {
			continue
		}
		seen[k] = true
		out = append(out, ev)
	}
	return out
}

func absInt(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

// wallFaceAtH 返回横边 H(a,k) 是否为 C/R 腔壁面及其承托半模。
// 可解实例的模腔严格在内缘之内，壁面两侧都是格网内的格。
func wallFaceAtH(a, k int, owner []int, cavity []bool, X, Z int) (MoldEdge, int, bool) {
	e := MoldEdge{Dir: "H", A: a, B: k}
	if k <= 0 || k >= Z {
		return e, -1, false // 坯料外缘线，不可能是封闭模腔的内壁
	}
	below := moldIndex(a, k-1, X)
	above := moldIndex(a, k, X)
	if cavity[below] && !cavity[above] {
		return e, owner[above], owner[above] == 0 || owner[above] == 1
	}
	if !cavity[below] && cavity[above] {
		return e, owner[below], owner[below] == 0 || owner[below] == 1
	}
	return e, -1, false
}

// wallFaceAtV 返回竖边 V(a=rowZ, b=i X边界) 的腔壁面信息。
func wallFaceAtV(rowZ, i int, owner []int, cavity []bool, X, Z int) (MoldEdge, int, bool) {
	e := MoldEdge{Dir: "V", A: rowZ, B: i}
	if i <= 0 || i >= X {
		return e, -1, false // 坯料外缘线
	}
	left := moldIndex(i-1, rowZ, X)
	right := moldIndex(i, rowZ, X)
	if cavity[left] && !cavity[right] {
		return e, owner[right], owner[right] == 0 || owner[right] == 1
	}
	if !cavity[left] && cavity[right] {
		return e, owner[left], owner[left] == 0 || owner[left] == 1
	}
	return e, -1, false
}

// scoreSeams 枚举所有格点处相接的腔壁面 prime 对，返回接缝明细。
func scoreSeams(owner []int, cavity []bool, X, Z int) []MoldSeam {
	var seams []MoldSeam
	for k := 0; k <= Z; k++ {
		for i := 0; i <= X; i++ {
			type face struct {
				edge   MoldEdge
				backer int
			}
			var faces []face
			if i > 0 {
				if e, b, ok := wallFaceAtH(i-1, k, owner, cavity, X, Z); ok {
					faces = append(faces, face{e, b})
				}
			}
			if i < X {
				if e, b, ok := wallFaceAtH(i, k, owner, cavity, X, Z); ok {
					faces = append(faces, face{e, b})
				}
			}
			if k > 0 {
				if e, b, ok := wallFaceAtV(k-1, i, owner, cavity, X, Z); ok {
					faces = append(faces, face{e, b})
				}
			}
			if k < Z {
				if e, b, ok := wallFaceAtV(k, i, owner, cavity, X, Z); ok {
					faces = append(faces, face{e, b})
				}
			}
			for a := 0; a < len(faces); a++ {
				for b := a + 1; b < len(faces); b++ {
					if faces[a].backer == faces[b].backer {
						continue
					}
					seams = append(seams, MoldSeam{
						Vertex: MoldPoint{X: i, Z: k},
						Face1:  faces[a].edge,
						Face2:  faces[b].edge,
						Half1:  faces[a].backer,
						Half2:  faces[b].backer,
					})
				}
			}
		}
	}
	return seams
}

// seamHitsForbidden 返回接缝对中是否有任一面落在禁缝边上。
func seamHitsForbidden(s MoldSeam, fb map[string]MoldEdge) bool {
	_, ok1 := fb[s.Face1.Key()]
	_, ok2 := fb[s.Face2.Key()]
	return ok1 || ok2
}

// lexOwnerLess 按 RAW 格序比较两个完整归属：首个受配格不同处，owner=0（低Z）优先。
func lexOwnerLess(a, b []int, rOrder []int) bool {
	for _, i := range rOrder {
		if a[i] != b[i] {
			return a[i] == 0 // 0 比 1 优先
		}
	}
	return false
}

// solveMold 执行精确枚举求最优方案。
func solveMold(req MoldRequest) (*MoldResponse, error) {
	p, err := buildMoldProblem(req)
	if err != nil {
		return nil, err
	}
	return p.solve()
}

func (p *moldProblem) solve() (*MoldResponse, error) {
	k := len(p.free)
	total := 1 << k
	var (
		bestOwner  []int
		bestSeams  []MoldSeam
		bestCount  = -1
		pullValid  int
		enumerated int
	)
	for mask := 0; mask < total; mask++ {
		enumerated++
		owner := p.ownerOf(mask)
		if events := pullConflicts(owner, p.cavity, p.x, p.z); len(events) > 0 {
			continue
		}
		pullValid++
		seams := scoreSeams(owner, p.cavity, p.x, p.z)
		hitsForbidden := false
		for _, s := range seams {
			if seamHitsForbidden(s, p.forbidden) {
				hitsForbidden = true
				break
			}
		}
		if hitsForbidden {
			continue
		}
		cnt := len(seams)
		if bestCount == -1 || cnt < bestCount || (cnt == bestCount && lexOwnerLess(owner, bestOwner, p.rOrder)) {
			bestCount = cnt
			bestSeams = seams
			bestOwner = owner
		}
	}

	if bestOwner == nil {
		if pullValid == 0 {
			return nil, moldInfeasible("%s", p.summarizePullImpossible())
		}
		return nil, moldInfeasible("不存在满足全部约束的分配：所有可直抽方案都会在用户标出的禁缝格边（%s）上产生分模接缝，禁缝约束下无方案。请调整禁缝格边或余量后重试。", p.forbiddenNames())
	}

	resp := &MoldResponse{
		OK: true, X: p.x, Z: p.z, Threshold: p.threshold, Margin: p.margin,
		Original:    append([]MoldCell(nil), p.cellsOf(p.original)...),
		Cavity:      append([]MoldCell(nil), p.cCells...),
		CavityCount: len(p.cCells),
		Forbidden:   append([]MoldEdge(nil), p.req.Forbidden...),
		ForbiddenOK: true,
		SeamCount:   bestCount,
		Seams:       bestSeams,
		Assignment:  append([]int(nil), bestOwner...),
		PullOK:      true,
		Enumerated:  enumerated,
	}
	resp.LowRaw = make([]byte, p.n)
	resp.HighRaw = make([]byte, p.n)
	for i, own := range bestOwner {
		c := MoldCell{X: i % p.x, Z: i / p.x}
		switch own {
		case 0:
			resp.LowRaw[i] = 255
			resp.LowCells = append(resp.LowCells, c)
		case 1:
			resp.HighRaw[i] = 255
			resp.HighCells = append(resp.HighCells, c)
		}
	}
	resp.seamEdgesAndPoints(bestSeams)
	return resp, nil
}

func (p *moldProblem) cellsOf(mask []bool) []MoldCell {
	var out []MoldCell
	for i, ok := range mask {
		if ok {
			out = append(out, MoldCell{X: i % p.x, Z: i / p.x})
		}
	}
	return out
}

func (r *MoldResponse) seamEdgesAndPoints(seams []MoldSeam) {
	edgeSeen := map[string]MoldEdge{}
	pointSeen := map[MoldPoint]bool{}
	for _, s := range seams {
		edgeSeen[s.Face1.Key()] = s.Face1
		edgeSeen[s.Face2.Key()] = s.Face2
		pointSeen[s.Vertex] = true
		r.SeamPoints = append(r.SeamPoints, s.Vertex)
	}
	edges := make([]MoldEdge, 0, len(edgeSeen))
	for _, e := range edgeSeen {
		edges = append(edges, e)
	}
	sort.Slice(edges, func(i, j int) bool { return edges[i].Key() < edges[j].Key() })
	r.SeamEdges = edges
	pts := r.SeamPoints
	sort.Slice(pts, func(i, j int) bool {
		if pts[i].Z != pts[j].Z {
			return pts[i].Z < pts[j].Z
		}
		return pts[i].X < pts[j].X
	})
	r.SeamPoints = pts
	if r.Seams == nil {
		r.Seams = []MoldSeam{}
	}
}

func (p *moldProblem) forbiddenNames() string {
	if len(p.req.Forbidden) == 0 {
		return "（未标出）"
	}
	names := make([]string, 0, len(p.req.Forbidden))
	for _, e := range p.req.Forbidden {
		names = append(names, e.Key())
	}
	sort.Strings(names)
	return strings.Join(names, "、")
}

// summarizePullImpossible 找出使任何分配都无法直抽的列结构：
// 同一 x 列内模腔 z 集合不连续（中间夹着非腔格）时，夹格无论归哪一半都会撞腔。
func (p *moldProblem) summarizePullImpossible() string {
	for x := 0; x < p.x; x++ {
		var cz []int
		for z := 0; z < p.z; z++ {
			if p.cavity[moldIndex(x, z, p.x)] {
				cz = append(cz, z)
			}
		}
		if len(cz) < 2 {
			continue
		}
		for t := 1; t < len(cz); t++ {
			if cz[t] != cz[t-1]+1 {
				gapZ := cz[t-1] + 1
				return fmt.Sprintf("直抽无解：第 %d 列（x=%d）的模腔在 z=%d 与 z=%d 之间夹有非腔格 z=%d（及可能更多）。该夹格若归低 Z 半模，沿 -Z 抽出会撞上下方模腔；若归高 Z 半模，沿 +Z 抽出会撞上上方模腔，因此任何两半分配都无法通过直抽校验。请调整余量使每列模腔连续，或修改原件。",
					x+1, x, cz[t-1], cz[t], gapZ)
			}
		}
	}
	return "直抽无解：存在格的分配使某一半沿 ±Z 抽出时必然侵入模腔或另一半，枚举全部候选后没有任何方案满足直抽约束。"
}

// verifyExternal 校验外部制作的一对同规格半模 RAW。
func verifyExternal(req MoldVerifyRequest) (*MoldVerifyResponse, error) {
	p, err := buildMoldProblem(req.MoldRequest)
	if err != nil {
		return nil, err
	}
	if len(req.LowRaw) != p.n || len(req.HighRaw) != p.n {
		return nil, moldInvalid("外部半模 RAW 长度分别为 %d、%d 字节，必须与当前 X×Z=%d×%d 同规格（共 %d 字节，X 最快格序）",
			len(req.LowRaw), len(req.HighRaw), p.x, p.z, p.n)
	}
	low := make([]bool, p.n)
	high := make([]bool, p.n)
	for i, b := range req.LowRaw {
		low[i] = b != 0
	}
	for i, b := range req.HighRaw {
		high[i] = b != 0
	}

	resp := &MoldVerifyResponse{
		OK: true, X: p.x, Z: p.z,
		Summary:  map[string]int{},
		Seams:    []MoldSeam{},
		Findings: []MoldFinding{},
	}

	var missing, intrusion, overlap []MoldCell
	for i := 0; i < p.n; i++ {
		c := MoldCell{X: i % p.x, Z: i / p.x}
		switch {
		case p.cavity[i]:
			if low[i] || high[i] {
				intrusion = append(intrusion, c)
			}
		default:
			if !low[i] && !high[i] {
				missing = append(missing, c)
			}
		}
		if low[i] && high[i] {
			overlap = append(overlap, c)
		}
		if low[i] {
			resp.LowMaterialCount++
		}
		if high[i] {
			resp.HighMaterialCount++
		}
	}

	// 无歧义归属用于接缝计算：恰好一侧有料的 R 格。
	owner := make([]int, p.n)
	respAssignment := make([]int, p.n)
	for i := range owner {
		owner[i] = -1
		respAssignment[i] = -1
		if p.cavity[i] {
			continue
		}
		switch {
		case low[i] && !high[i]:
			owner[i] = 0
			respAssignment[i] = 0
		case high[i] && !low[i]:
			owner[i] = 1
			respAssignment[i] = 1
		default:
			owner[i] = -2 // 缺料或重叠，缺陷已记录；对外统一记为 -1
		}
	}
	resp.Assignment = respAssignment

	seams := scoreSeams(owner, p.cavity, p.x, p.z)
	resp.SeamCount = len(seams)
	resp.Seams = seams
	resp.seamEdgesAndPointsPublic(seams)

	var forbiddenSeams []MoldSeam
	for _, s := range seams {
		if seamHitsForbidden(s, p.forbidden) {
			forbiddenSeams = append(forbiddenSeams, s)
		}
	}

	events := materialPullConflicts(low, high, p.cavity, p.x, p.z)

	if len(missing) > 0 {
		resp.Findings = append(resp.Findings, MoldFinding{
			Kind: "missing", Title: "缺料",
			Message: fmt.Sprintf("有 %d 个应属模座的非腔格在两半 RAW 中都没有料（255）：外部实物缺料，不能围成完整模腔。", len(missing)),
			Cells:   missing,
		})
		resp.Summary["missing"] = len(missing)
	}
	if len(intrusion) > 0 {
		resp.Findings = append(resp.Findings, MoldFinding{
			Kind: "intrusion", Title: "侵入模腔",
			Message: fmt.Sprintf("有 %d 个模腔格（C）被半模 RAW 写成 255：合模后模料侵入成品腔。", len(intrusion)),
			Cells:   intrusion,
		})
		resp.Summary["intrusion"] = len(intrusion)
	}
	if len(overlap) > 0 {
		resp.Findings = append(resp.Findings, MoldFinding{
			Kind: "overlap", Title: "两半重叠",
			Message: fmt.Sprintf("有 %d 个格在低 Z 与高 Z 两半 RAW 中同时为 255：两半材料重叠，分区不互斥。", len(overlap)),
			Cells:   overlap,
		})
		resp.Summary["overlap"] = len(overlap)
	}
	if len(events) > 0 {
		cellSet := map[MoldCell]bool{}
		var cells []MoldCell
		for _, ev := range events {
			if !cellSet[ev.Cell] {
				cellSet[ev.Cell] = true
				cells = append(cells, ev.Cell)
			}
		}
		details := make([]string, 0, len(events))
		for _, ev := range events {
			side := "低Z半模(-Z)"
			if ev.Side == 1 {
				side = "高Z半模(+Z)"
			}
			what := "模腔"
			if ev.BlockerKind == "other-half" {
				what = "另一半半模"
			}
			details = append(details, fmt.Sprintf("%s格(%d,%d)平移 %d 步后撞上%s格(%d,%d)",
				side, ev.Cell.X, ev.Cell.Z, ev.Step, what, ev.Blocker.X, ev.Blocker.Z))
		}
		resp.Findings = append(resp.Findings, MoldFinding{
			Kind: "pull", Title: "抽离受阻",
			Message: fmt.Sprintf("直抽路径上发现 %d 处碰撞（去重受阻格 %d 个）：半模沿 ±Z 抽出时会侵入模腔或另一半。", len(events), len(cells)),
			Cells:   cells, Events: events, Details: details,
		})
		resp.Summary["pull"] = len(events)
	}
	if len(forbiddenSeams) > 0 {
		edgeSet := map[string]MoldEdge{}
		for _, s := range forbiddenSeams {
			edgeSet[s.Face1.Key()] = s.Face1
			edgeSet[s.Face2.Key()] = s.Face2
		}
		edges := make([]MoldEdge, 0, len(edgeSet))
		for _, e := range edgeSet {
			edges = append(edges, e)
		}
		sort.Slice(edges, func(i, j int) bool { return edges[i].Key() < edges[j].Key() })
		resp.Findings = append(resp.Findings, MoldFinding{
			Kind: "forbidden", Title: "禁缝上的接缝",
			Message: fmt.Sprintf("有 %d 道接缝对落在用户标出的禁缝格边上，违反禁缝要求。", len(forbiddenSeams)),
			Edges:   edges, Seams: forbiddenSeams,
		})
		resp.Summary["forbidden"] = len(forbiddenSeams)
	}

	// 与当前参数下的最优方案对比：合格实物允许接缝更多。
	if best, err := p.solve(); err == nil {
		resp.OptimalSeamCount = best.SeamCount
		resp.SeamsMore = resp.SeamCount > best.SeamCount
	} else {
		resp.OptimalSeamCount = -1
	}

	resp.Accepted = len(resp.Findings) == 0
	return resp, nil
}

func (r *MoldVerifyResponse) seamEdgesAndPointsPublic(seams []MoldSeam) {
	edgeSeen := map[string]MoldEdge{}
	pointSeen := map[MoldPoint]bool{}
	for _, s := range seams {
		edgeSeen[s.Face1.Key()] = s.Face1
		edgeSeen[s.Face2.Key()] = s.Face2
		pointSeen[s.Vertex] = true
	}
	edges := make([]MoldEdge, 0, len(edgeSeen))
	for _, e := range edgeSeen {
		edges = append(edges, e)
	}
	sort.Slice(edges, func(i, j int) bool { return edges[i].Key() < edges[j].Key() })
	r.SeamEdges = edges
	for pt := range pointSeen {
		r.SeamPoints = append(r.SeamPoints, pt)
	}
	sort.Slice(r.SeamPoints, func(i, j int) bool {
		if r.SeamPoints[i].Z != r.SeamPoints[j].Z {
			return r.SeamPoints[i].Z < r.SeamPoints[j].Z
		}
		return r.SeamPoints[i].X < r.SeamPoints[j].X
	})
}
