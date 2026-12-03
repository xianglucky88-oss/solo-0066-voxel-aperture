package workbench

// 镂空展品 · 双屏影子求解器。
//
// 给定 X×Y×Z 的 RAW 坯料（每字节非零表示该格可用）、指定的最低层底座格，
// 以及沿 Y 方向得到的 XZ 屏图案与沿 X 方向得到的 YZ 屏图案（顶行对应最高 Z），
// 在“只保留 RAW 非零格、底座必留、所有保留格经共面（六邻接）连到底座”的
// 约束下，求让两面屏逐格吻合且保留格数最少的成品。
//
// 求解使用按 Z 层推进的精确动态规划：
//   - 每一层是一个 X×Y（至多 4×4=16 格）的掩码；枚举该层所有落在可用格内、
//     且覆盖本层两块屏所需行/列的掩码作为候选图案。
//   - 状态 (S,R)：S 是本层选中格掩码；R 是 S 中已与底座连通（经由已处理的
//     下层）的那些连通分量的并。
//   - 转移到上一层图案 T 时：若 S 中某个尚未扎根的连通分量在 T 中没有同坐标
//     竖接格，则该分量以后再也无法连回底座，直接丢弃（孤儿规则）；T 的分量若
//     与 R 相交，则在新状态中扎根。
//   - 顶层要求 R==S。配合孤儿规则，接受的序列对应整个保留集合连通；按代价
//     （保留格数）取最小值并保存父指针以重建方案。

import (
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
)

const (
	shadowMaxX = 4
	shadowMaxY = 4
	shadowMaxZ = 8
)

// ShadowBase 是最低层（z=0）中被指定为必须保留的底座格坐标。
type ShadowBase struct {
	X int `json:"x"`
	Y int `json:"y"`
}

// ShadowRequest 是 /api/shadow/solve 的输入。
//
// XZTop / YZTop 各有 Z 个字符串，按 PNG 行序排列：第 0 行是画面顶行，
// 对应最高层 z=Z-1；每个字符串长度分别为 X / Y，字符 '1' 表示黑影（列中有料），
// '0' 表示白影。
//
// Raw 长度必须为 X*Y*Z，格序为 X 最快、其次 Y、最后 Z：
// index = x + X*(y + Y*z)。非零字节表示坯料中该格可用。
type ShadowRequest struct {
	X     int        `json:"x"`
	Y     int        `json:"y"`
	Z     int        `json:"z"`
	Raw   []byte     `json:"raw"`
	Base  ShadowBase `json:"base"`
	XZTop []string   `json:"xzTop"`
	YZTop []string   `json:"yzTop"`
}

// ShadowVoxel 是成品中一个保留格的坐标。
type ShadowVoxel struct {
	X int `json:"x"`
	Y int `json:"y"`
	Z int `json:"z"`
}

// ShadowResponse 是求解结果；无解或输入非法时 Error 非空且 OK=false。
type ShadowResponse struct {
	OK        bool          `json:"ok"`
	Kind      string        `json:"kind,omitempty"` // invalid | infeasible
	Error     string        `json:"error,omitempty"`
	Cost      int           `json:"cost"`
	X         int           `json:"x"`
	Y         int           `json:"y"`
	Z         int           `json:"z"`
	Base      ShadowBase    `json:"base"`
	Voxels    []ShadowVoxel `json:"voxels"`
	Raw       []byte        `json:"raw"`
	XZTop     []string      `json:"xzTop"`
	YZTop     []string      `json:"yzTop"`
	RawUsed   int           `json:"rawUsed"`
	ElapsedMS int64         `json:"elapsedMs"`
}

type shadowError struct {
	kind string
	msg  string
}

func (e *shadowError) Error() string { return e.msg }

func shadowInvalid(format string, args ...any) error {
	return &shadowError{kind: "invalid", msg: fmt.Sprintf(format, args...)}
}

func shadowInfeasible(format string, args ...any) error {
	return &shadowError{kind: "infeasible", msg: fmt.Sprintf(format, args...)}
}

type shadowPattern struct {
	mask  uint16 // 层内位 p = x + X*y
	cost  int
	comps []uint16
}

type shadowProblem struct {
	x, y, z int
	raw     []byte

	baseCoord ShadowBase
	baseIdx   int
	baseBit   uint16

	// targetX[z]：XZ 屏在 z 层上为黑的 x 位掩码；targetY[z]：YZ 屏为黑的 y 位。
	targetX []uint16
	targetY []uint16

	// allowed[z]：该层真正可以保留的格（RAW 非零且两块屏对应格均为黑）。
	allowed []uint16

	patterns [][]shadowPattern
	minCover []int

	// baseComp[v]：与底座在可用格三维邻接图中同属一个连通分量。
	baseComp []bool
}

func shadowIndex(x, y, z, X, Y int) int { return x + X*(y+Y*z) }

// layerComponents 返回掩码在 X×Y 层内按共面邻接划分的连通分量掩码。
func layerComponents(mask uint16, X, Y int) []uint16 {
	var comps []uint16
	seen := uint16(0)
	total := X * Y
	for p := 0; p < total; p++ {
		bit := uint16(1) << p
		if mask&bit == 0 || seen&bit != 0 {
			continue
		}
		comp := uint16(0)
		stack := []int{p}
		seen |= bit
		for len(stack) > 0 {
			u := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			comp |= uint16(1) << u
			ux, uy := u%X, u/X
			if ux > 0 {
				v := u - 1
				b := uint16(1) << v
				if mask&b != 0 && seen&b == 0 {
					seen |= b
					stack = append(stack, v)
				}
			}
			if ux+1 < X {
				v := u + 1
				b := uint16(1) << v
				if mask&b != 0 && seen&b == 0 {
					seen |= b
					stack = append(stack, v)
				}
			}
			if uy > 0 {
				v := u - X
				b := uint16(1) << v
				if mask&b != 0 && seen&b == 0 {
					seen |= b
					stack = append(stack, v)
				}
			}
			if uy+1 < Y {
				v := u + X
				b := uint16(1) << v
				if mask&b != 0 && seen&b == 0 {
					seen |= b
					stack = append(stack, v)
				}
			}
		}
		comps = append(comps, comp)
	}
	return comps
}

// decodeTopRows 把顶行在前的 '0'/'1' 字符串行转换为按 z 索引的位掩码。
func decodeTopRows(rows []string, Z, width int, name string) ([]uint16, error) {
	if len(rows) != Z {
		return nil, shadowInvalid("%s 需要 %d 行（对应 Z=%d 层），实际收到 %d 行", name, Z, Z, len(rows))
	}
	out := make([]uint16, Z)
	for top := 0; top < Z; top++ {
		row := rows[top]
		if len(row) != width {
			return nil, shadowInvalid("%s 第 %d 行宽度为 %d，应为 %d（逐格对应）", name, top+1, len(row), width)
		}
		z := Z - 1 - top // 顶行对应最高 Z
		var mask uint16
		for i, r := range row {
			switch r {
			case '1':
				mask |= uint16(1) << i
			case '0':
			default:
				return nil, shadowInvalid("%s 第 %d 行含非法字符 %q（只允许 0/1）", name, top+1, string(r))
			}
		}
		out[z] = mask
	}
	return out, nil
}

func buildShadowProblem(req ShadowRequest) (*shadowProblem, error) {
	if req.X < 1 || req.X > shadowMaxX {
		return nil, shadowInvalid("X 必须在 1–%d 之间，收到 %d", shadowMaxX, req.X)
	}
	if req.Y < 1 || req.Y > shadowMaxY {
		return nil, shadowInvalid("Y 必须在 1–%d 之间，收到 %d", shadowMaxY, req.Y)
	}
	if req.Z < 1 || req.Z > shadowMaxZ {
		return nil, shadowInvalid("Z 必须在 1–%d 之间，收到 %d", shadowMaxZ, req.Z)
	}
	if len(req.Raw) != req.X*req.Y*req.Z {
		return nil, shadowInvalid("RAW 长度为 %d 字节，应为 X*Y*Z=%d 字节", len(req.Raw), req.X*req.Y*req.Z)
	}
	if req.Base.X < 0 || req.Base.X >= req.X || req.Base.Y < 0 || req.Base.Y >= req.Y {
		return nil, shadowInvalid("底座坐标 (%d,%d) 超出 X×Y 范围", req.Base.X, req.Base.Y)
	}
	tx, err := decodeTopRows(req.XZTop, req.Z, req.X, "XZ 屏（沿 Y 照向）")
	if err != nil {
		return nil, err
	}
	ty, err := decodeTopRows(req.YZTop, req.Z, req.Y, "YZ 屏（沿 X 照向）")
	if err != nil {
		return nil, err
	}

	p := &shadowProblem{
		x: req.X, y: req.Y, z: req.Z, raw: req.Raw,
		baseCoord: req.Base,
		baseIdx:   shadowIndex(req.Base.X, req.Base.Y, 0, req.X, req.Y),
		targetX:   tx, targetY: ty,
	}
	p.baseBit = uint16(1) << (req.Base.X + req.X*req.Base.Y)

	baseRaw := req.Raw[p.baseIdx]
	if baseRaw == 0 {
		return nil, shadowInfeasible("指定底座格 (x=%d, y=%d, z=0) 在 RAW 坯料中为 0：坯料在该格没有料，不能作为必须保留的底座",
			req.Base.X+1, req.Base.Y+1)
	}

	p.allowed = make([]uint16, p.z)
	for z := 0; z < p.z; z++ {
		var mask uint16
		for y := 0; y < p.y; y++ {
			for x := 0; x < p.x; x++ {
				idx := shadowIndex(x, y, z, p.x, p.y)
				if p.raw[idx] == 0 {
					continue
				}
				if p.targetX[z]&(uint16(1)<<x) == 0 {
					continue // XZ 对应格为白：该列不允许有料
				}
				if p.targetY[z]&(uint16(1)<<y) == 0 {
					continue // YZ 对应格为白
				}
				mask |= uint16(1) << (x + p.x*y)
			}
		}
		p.allowed[z] = mask
	}

	if p.allowed[0]&p.baseBit == 0 {
		// 底座 RAW 非零，但被某一面屏的白影禁止。
		if p.targetX[0]&(uint16(1)<<p.baseCoord.X) == 0 {
			return nil, shadowInfeasible("底座 (x=%d, y=%d, z=0) 在 XZ 屏最低一行（画面最底行）对应格为白：保留底座就会在该格投出黑影，与样张矛盾",
				p.baseCoord.X+1, p.baseCoord.Y+1)
		}
		return nil, shadowInfeasible("底座 (x=%d, y=%d, z=0) 在 YZ 屏最低一行（画面最底行）对应格为白：保留底座就会在该格投出黑影，与样张矛盾",
			p.baseCoord.X+1, p.baseCoord.Y+1)
	}

	// 枚举每层候选图案。
	p.patterns = make([][]shadowPattern, p.z)
	p.minCover = make([]int, p.z)
	for z := 0; z < p.z; z++ {
		var list []shadowPattern
		best := math.MaxInt
		m := p.allowed[z]
		for {
			if coversLayer(m, p.targetX[z], p.targetY[z], p.x, p.y) {
				cost := popcount16(m)
				list = append(list, shadowPattern{mask: m, cost: cost, comps: layerComponents(m, p.x, p.y)})
				if cost < best {
					best = cost
				}
			}
			if m == 0 {
				break
			}
			m = (m - 1) & p.allowed[z]
		}
		if len(list) == 0 {
			return nil, shadowInfeasible("第 %d 层（z=%d）的黑影行列在 RAW 坯料中找不到任何可覆盖的格：两面样张无法同时满足", z+1, z)
		}
		sort.Slice(list, func(i, j int) bool {
			if list[i].cost != list[j].cost {
				return list[i].cost < list[j].cost
			}
			return list[i].mask < list[j].mask
		})
		p.patterns[z] = list
		p.minCover[z] = best
	}

	// 三维可用格图上从底座做 BFS，得到底座所在连通分量。
	nv := p.x * p.y * p.z
	alive := make([]bool, nv)
	for z := 0; z < p.z; z++ {
		for y := 0; y < p.y; y++ {
			for x := 0; x < p.x; x++ {
				if p.allowed[z]&(uint16(1)<<(x+p.x*y)) != 0 {
					alive[shadowIndex(x, y, z, p.x, p.y)] = true
				}
			}
		}
	}
	p.baseComp = make([]bool, nv)
	queue := []int{p.baseIdx}
	p.baseComp[p.baseIdx] = true
	for len(queue) > 0 {
		u := queue[0]
		queue = queue[1:]
		for _, v := range shadowFaceNeighbors(u, p.x, p.y, p.z) {
			if alive[v] && !p.baseComp[v] {
				p.baseComp[v] = true
				queue = append(queue, v)
			}
		}
	}

	// 必要条件：每个必须为黑的屏格，至少有一个可保留的入射格位于底座连通分量内。
	for z := 0; z < p.z; z++ {
		for x := 0; x < p.x; x++ {
			if p.targetX[z]&(uint16(1)<<x) == 0 {
				continue
			}
			found := false
			for y := 0; y < p.y; y++ {
				if p.baseComp[shadowIndex(x, y, z, p.x, p.y)] {
					found = true
					break
				}
			}
			if !found {
				return nil, shadowInfeasible("XZ 屏第 %d 行（自顶向下，对应 z=%d）第 %d 列的黑影无法连到底座：该列所有可用坯料格都与底座不共面连通",
					p.z-z, z, x+1)
			}
		}
		for y := 0; y < p.y; y++ {
			if p.targetY[z]&(uint16(1)<<y) == 0 {
				continue
			}
			found := false
			for x := 0; x < p.x; x++ {
				if p.baseComp[shadowIndex(x, y, z, p.x, p.y)] {
					found = true
					break
				}
			}
			if !found {
				return nil, shadowInfeasible("YZ 屏第 %d 行（自顶向下，对应 z=%d）第 %d 列的黑影无法连到底座：该列所有可用坯料格都与底座不共面连通",
					p.z-z, z, y+1)
			}
		}
	}
	return p, nil
}

func popcount16(m uint16) int {
	c := 0
	for m != 0 {
		c++
		m &= m - 1
	}
	return c
}

func coversLayer(mask, tx, ty uint16, X, Y int) bool {
	var gotX, gotY uint16
	for p := 0; p < X*Y; p++ {
		if mask&(uint16(1)<<p) == 0 {
			continue
		}
		x, y := p%X, p/X
		gotX |= uint16(1) << x
		gotY |= uint16(1) << y
	}
	return gotX == tx && gotY == ty
}

// shadowFaceNeighbors 返回全局格序下与 u 共面相邻的格索引（不检查越界外的图状态）。
func shadowFaceNeighbors(u, X, Y, Z int) []int {
	z := u / (X * Y)
	rem := u % (X * Y)
	y := rem / X
	x := rem % X
	var out []int
	if x > 0 {
		out = append(out, u-1)
	}
	if x+1 < X {
		out = append(out, u+1)
	}
	if y > 0 {
		out = append(out, u-X)
	}
	if y+1 < Y {
		out = append(out, u+X)
	}
	if z > 0 {
		out = append(out, u-X*Y)
	}
	if z+1 < Z {
		out = append(out, u+X*Y)
	}
	return out
}

// shadowParent 记录某层状态由上一层哪个状态、以哪一个本层图案转移而来。
type shadowParent struct {
	prev uint32
}

func shadowStateKey(S, R uint16) uint32 { return uint32(S) | uint32(R)<<16 }

type shadowStateEntry struct {
	R uint16
	c int
	k uint32
}

// paretoPruneStates 对同一当前层图案 S 的状态做支配剪枝：
// 若状态 A 的扎根掩码 RA ⊇ RB 且代价 cA ≤ cB，则 B 的孤儿义务更多、
// 扎根传播更弱且代价更高，任意 B 可延续的图案序列对 A 同样可行，故 B 可弃。
func paretoPruneStates(dp map[uint32]int) map[uint32]int {
	byS := make(map[uint16][]shadowStateEntry)
	for k, c := range dp {
		S := uint16(k)
		R := uint16(k >> 16)
		byS[S] = append(byS[S], shadowStateEntry{R: R, c: c, k: k})
	}
	out := make(map[uint32]int, len(dp))
	for _, states := range byS {
		// 代价升序：先保留的状态代价不高于后续状态。
		for i := 0; i < len(states); i++ {
			for j := i + 1; j < len(states); j++ {
				if states[j].c < states[i].c {
					states[i], states[j] = states[j], states[i]
				}
			}
		}
		kept := make([]shadowStateEntry, 0, len(states))
		for _, st := range states {
			dominated := false
			for _, kp := range kept {
				if kp.c <= st.c && (kp.R&st.R) == st.R { // kp.R 包含 st.R
					dominated = true
					break
				}
			}
			if !dominated {
				kept = append(kept, st)
			}
		}
		for _, st := range kept {
			out[st.k] = st.c
		}
	}
	return out
}

// reconstructMasks 沿父指针从最后一层的终态键重建每层掩码。
func reconstructMasks(parents []map[uint32]shadowParent, finalKey uint32, z int) []uint16 {
	masks := make([]uint16, z)
	key := finalKey
	for layer := z - 1; layer >= 1; layer-- {
		masks[layer] = uint16(key)
		pi := parents[layer][key]
		key = pi.prev
	}
	masks[0] = uint16(key)
	return masks
}

// cappedFeasible 在总用料不超过 budget 的前提下运行精确层 DP；
// 一旦在最高层遇到 R==S 的连通终态即重建并返回。budget 剪枝使用
// “各层独立最小覆盖代价之和”作为剩余下界，不会漏掉任何可行解。
func cappedFeasible(p *shadowProblem, budget int) ([]uint16, bool) {
	minTail := make([]int, p.z+1)
	for z := p.z - 1; z >= 0; z-- {
		minTail[z] = minTail[z+1] + p.minCover[z]
	}

	dp := make(map[uint32]int)
	for _, pat := range p.patterns[0] {
		if pat.mask&p.baseBit == 0 {
			continue
		}
		if pat.cost+minTail[1] > budget {
			continue
		}
		R := uint16(0)
		for _, c := range pat.comps {
			if c&p.baseBit != 0 {
				R = c
				break
			}
		}
		key := shadowStateKey(pat.mask, R)
		if old, ok := dp[key]; !ok || pat.cost < old {
			dp[key] = pat.cost
		}
	}
	if len(dp) == 0 {
		return nil, false
	}
	if p.z == 1 {
		var bestKey uint32
		bestCost := math.MaxInt
		for key, c := range dp {
			if uint16(key) == uint16(key>>16) && c < bestCost {
				bestCost, bestKey = c, key
			}
		}
		if bestCost != math.MaxInt && bestCost <= budget {
			return reconstructMasks(nil, bestKey, 1), true
		}
		return nil, false
	}

	parents := make([]map[uint32]shadowParent, p.z)
	parents[0] = map[uint32]shadowParent{}

	for z := 1; z < p.z; z++ {
		dp = paretoPruneStates(dp)
		cur := make(map[uint32]int)
		par := make(map[uint32]shadowParent)
		lastLayer := z == p.z-1
		for key, c := range dp {
			S := uint16(key)
			R := uint16(key >> 16)
			ucomps := layerComponents(S&^R, p.x, p.y)
			// 按代价升序的图案：超过预算上限的图案无需展开。
			limit := budget - c - minTail[z+1]
			for _, pat := range p.patterns[z] {
				if pat.cost > limit {
					break // patterns 已按 cost 升序排列
				}
				T := pat.mask
				orphanOK := true
				for _, uc := range ucomps {
					if uc&T == 0 {
						orphanOK = false
						break
					}
				}
				if !orphanOK {
					continue
				}
				Rn := uint16(0)
				for _, tc := range pat.comps {
					if tc&R != 0 {
						Rn |= tc
					}
				}
				nkey := shadowStateKey(T, Rn)
				nc := c + pat.cost
				if old, exists := cur[nkey]; !exists || nc < old {
					cur[nkey] = nc
					par[nkey] = shadowParent{prev: key}
					if lastLayer && Rn == T {
						parents[z] = par
						return reconstructMasks(parents, nkey, p.z), true
					}
				}
			}
		}
		parents[z] = par
		dp = cur
		if len(dp) == 0 {
			return nil, false
		}
	}
	return nil, false
}

// solveShadow 用逐预算递增的精确 DP 求最优用料：下界为各层独立最小覆盖之和，
// 上界为贪心连通覆盖；第一个存在可行解的预算即最优值。
func solveShadow(p *shadowProblem) (masks []uint16, cost int, err error) {
	_, greedyCost, gerr := greedyConnectedCover(p)
	if gerr != nil {
		return nil, 0, gerr
	}
	lb := 0
	for _, mc := range p.minCover {
		lb += mc
	}
	for budget := lb; budget <= greedyCost; budget++ {
		if m, ok := cappedFeasible(p, budget); ok {
			c := 0
			for _, mz := range m {
				c += popcount16(mz)
			}
			return m, c, nil
		}
	}
	// 理论上贪心解保证 budget=greedyCost 可行；走到这里说明内部不一致。
	return nil, 0, shadowInfeasible("不存在同时满足两面影子、底座与连通要求的成品：两张样张无法同时满足")
}

// selectedToLayerMasks 把全局选中布尔数组转成每层掩码。
func selectedToLayerMasks(p *shadowProblem, sel []bool) []uint16 {
	masks := make([]uint16, p.z)
	for z := 0; z < p.z; z++ {
		var m uint16
		for y := 0; y < p.y; y++ {
			for x := 0; x < p.x; x++ {
				if sel[shadowIndex(x, y, z, p.x, p.y)] {
					m |= uint16(1) << (x + p.x*y)
				}
			}
		}
		masks[z] = m
	}
	return masks
}

// greedyConnectedCover 用“最近路径生长”构造一个连通且覆盖全部黑格的可行解，
// 作为最优搜索的上界。前置必要检查保证每个黑格都有底座分量内的候选。
func greedyConnectedCover(p *shadowProblem) ([]bool, int, error) {
	nv := p.x * p.y * p.z
	sel := make([]bool, nv)
	covX := make([]uint16, p.z)
	covY := make([]uint16, p.z)
	add := func(idx int) {
		if sel[idx] {
			return
		}
		sel[idx] = true
		z := idx / (p.x * p.y)
		rem := idx % (p.x * p.y)
		y := rem / p.x
		x := rem % p.x
		covX[z] |= uint16(1) << x
		covY[z] |= uint16(1) << y
	}
	add(p.baseIdx)

	requiredCount := func() int {
		n := 0
		for z := 0; z < p.z; z++ {
			n += popcount16(p.targetX[z]) + popcount16(p.targetY[z])
		}
		return n
	}
	coveredCount := func() int {
		n := 0
		for z := 0; z < p.z; z++ {
			n += popcount16(covX[z]) + popcount16(covY[z])
		}
		return n
	}

	for coveredCount() < requiredCount() {
		// MRV：选候选最少的未覆盖屏格。
		var bestCands []int
		for z := 0; z < p.z; z++ {
			for x := 0; x < p.x; x++ {
				if p.targetX[z]&(uint16(1)<<x) == 0 || covX[z]&(uint16(1)<<x) != 0 {
					continue
				}
				var cands []int
				for y := 0; y < p.y; y++ {
					idx := shadowIndex(x, y, z, p.x, p.y)
					if p.baseComp[idx] {
						cands = append(cands, idx)
					}
				}
				if bestCands == nil || len(cands) < len(bestCands) {
					bestCands = cands
				}
			}
			for y := 0; y < p.y; y++ {
				if p.targetY[z]&(uint16(1)<<y) == 0 || covY[z]&(uint16(1)<<y) != 0 {
					continue
				}
				var cands []int
				for x := 0; x < p.x; x++ {
					idx := shadowIndex(x, y, z, p.x, p.y)
					if p.baseComp[idx] {
						cands = append(cands, idx)
					}
				}
				if bestCands == nil || len(cands) < len(bestCands) {
					bestCands = cands
				}
			}
		}
		if len(bestCands) == 0 {
			return nil, 0, shadowInfeasible("贪心构造失败：存在无法覆盖的黑影格")
		}
		// 多源 BFS：从当前已选集合出发求距离与父指针。
		dist := make([]int, nv)
		parent := make([]int, nv)
		for i := range dist {
			dist[i] = -1
			parent[i] = -2
		}
		q := make([]int, 0, nv)
		for i, s := range sel {
			if s {
				dist[i] = 0
				parent[i] = -1
				q = append(q, i)
			}
		}
		for len(q) > 0 {
			u := q[0]
			q = q[1:]
			for _, v := range shadowFaceNeighbors(u, p.x, p.y, p.z) {
				if !p.baseComp[v] || dist[v] != -1 {
					continue
				}
				dist[v] = dist[u] + 1
				parent[v] = u
				q = append(q, v)
			}
		}
		// 选距当前集合最近的候选。
		v := bestCands[0]
		for _, c := range bestCands[1:] {
			if dist[c] >= 0 && (dist[v] < 0 || dist[c] < dist[v]) {
				v = c
			}
		}
		if dist[v] < 0 {
			return nil, 0, shadowInfeasible("贪心构造失败：候选格与底座不连通")
		}
		// 沿父指针把路径全部加入。
		cur := v
		for cur != -1 {
			add(cur)
			cur = parent[cur]
		}
	}
	cost := 0
	for _, s := range sel {
		if s {
			cost++
		}
	}
	return sel, cost, nil
}

// verifySolution 独立校验重建出的方案：用料来源、底座、连通、两面投影逐格一致。
func verifySolution(p *shadowProblem, masks []uint16) error {
	if len(masks) != p.z {
		return errors.New("内部错误：层数不匹配")
	}
	nv := p.x * p.y * p.z
	sel := make([]bool, nv)
	cost := 0
	for z := 0; z < p.z; z++ {
		if masks[z]&^p.allowed[z] != 0 {
			return errors.New("内部错误：方案包含 RAW 为零或被白屏禁止的格")
		}
		for y := 0; y < p.y; y++ {
			for x := 0; x < p.x; x++ {
				bit := uint16(1) << (x + p.x*y)
				if masks[z]&bit != 0 {
					idx := shadowIndex(x, y, z, p.x, p.y)
					if p.raw[idx] == 0 {
						return errors.New("内部错误：保留了 RAW 中的零格")
					}
					sel[idx] = true
					cost++
				}
			}
		}
	}
	if !sel[p.baseIdx] || masks[0]&p.baseBit == 0 {
		return errors.New("内部错误：底座未保留")
	}
	// 连通性 BFS。
	seen := make([]bool, nv)
	q := []int{p.baseIdx}
	seen[p.baseIdx] = true
	reached := 0
	for len(q) > 0 {
		u := q[0]
		q = q[1:]
		if sel[u] {
			reached++
		}
		for _, v := range shadowFaceNeighbors(u, p.x, p.y, p.z) {
			if sel[v] && !seen[v] {
				seen[v] = true
				q = append(q, v)
			}
		}
	}
	if reached != cost {
		return fmt.Errorf("内部错误：成品不连通（连通 %d / 共 %d 格）", reached, cost)
	}
	// 投影比对。
	for z := 0; z < p.z; z++ {
		var gotX, gotY uint16
		m := masks[z]
		for y := 0; y < p.y; y++ {
			for x := 0; x < p.x; x++ {
				if m&(uint16(1)<<(x+p.x*y)) != 0 {
					gotX |= uint16(1) << x
					gotY |= uint16(1) << y
				}
			}
		}
		if gotX != p.targetX[z] {
			return fmt.Errorf("内部错误：XZ 投影在 z=%d  层不吻合", z)
		}
		if gotY != p.targetY[z] {
			return fmt.Errorf("内部错误：YZ 投影在 z=%d 层不吻合", z)
		}
	}
	return nil
}

// solveShadowRequest 是 HTTP 与测试共用的入口，返回完整响应（不含计时）。
func solveShadowRequest(req ShadowRequest) (*ShadowResponse, error) {
	p, err := buildShadowProblem(req)
	if err != nil {
		return nil, err
	}
	masks, cost, err := solveShadow(p)
	if err != nil {
		return nil, err
	}
	if err := verifySolution(p, masks); err != nil {
		return nil, shadowInfeasible("%v", err)
	}
	return buildShadowResponse(p, masks, cost), nil
}

func buildShadowResponse(p *shadowProblem, masks []uint16, cost int) *ShadowResponse {
	raw := make([]byte, p.x*p.y*p.z)
	voxels := make([]ShadowVoxel, 0, cost)
	xz := make([]string, p.z) // 按 z 存，最后转顶行序
	yz := make([]string, p.z)
	for z := 0; z < p.z; z++ {
		var xb strings.Builder
		var yb strings.Builder
		xb.Grow(p.x)
		yb.Grow(p.y)
		px := uint16(0)
		py := uint16(0)
		for y := 0; y < p.y; y++ {
			for x := 0; x < p.x; x++ {
				if masks[z]&(uint16(1)<<(x+p.x*y)) != 0 {
					raw[shadowIndex(x, y, z, p.x, p.y)] = 255
					voxels = append(voxels, ShadowVoxel{X: x, Y: y, Z: z})
					px |= uint16(1) << x
					py |= uint16(1) << y
				}
			}
		}
		for x := 0; x < p.x; x++ {
			if px&(uint16(1)<<x) != 0 {
				xb.WriteByte('1')
			} else {
				xb.WriteByte('0')
			}
		}
		for y := 0; y < p.y; y++ {
			if py&(uint16(1)<<y) != 0 {
				yb.WriteByte('1')
			} else {
				yb.WriteByte('0')
			}
		}
		xz[z] = xb.String()
		yz[z] = yb.String()
	}
	xzTop := make([]string, p.z)
	yzTop := make([]string, p.z)
	for top := 0; top < p.z; top++ {
		z := p.z - 1 - top
		xzTop[top] = xz[z]
		yzTop[top] = yz[z]
	}
	rawUsed := 0
	for _, b := range p.raw {
		if b != 0 {
			rawUsed++
		}
	}
	return &ShadowResponse{
		OK:   true,
		Cost: cost,
		X:    p.x, Y: p.y, Z: p.z,
		Base:    p.baseCoord,
		Voxels:  voxels,
		Raw:     raw,
		XZTop:   xzTop,
		YZTop:   yzTop,
		RawUsed: rawUsed,
	}
}
