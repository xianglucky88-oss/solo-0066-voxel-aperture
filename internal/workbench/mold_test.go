package workbench

import (
	"bytes"
	"encoding/json"
	"math/rand"
	"net/http"
	"net/http/httptest"
	"testing"
)

/* ---------------- 独立暴力预言机 ---------------- */

// oracleCavity 用独立的逐格存在性判断重建模腔（与 buildMoldProblem 的循环不同写法）。
func oracleCavity(req MoldRequest) []bool {
	X, Z := req.X, req.Z
	C := make([]bool, X*Z)
	P := make([]bool, X*Z)
	th := req.Threshold
	if th == 0 {
		th = 1
	}
	for i, b := range req.Raw {
		if int(b) >= th {
			P[i] = true
		}
	}
	m := req.Margin
	for z := 0; z < Z; z++ {
		for x := 0; x < X; x++ {
			for pz := 0; pz < Z; pz++ {
				for px := 0; px < X; px++ {
					if !P[px+X*pz] {
						continue
					}
					if x >= px-m.XNeg && x <= px+m.XPos && z >= pz-m.ZNeg && z <= pz+m.ZPos {
						C[x+X*z] = true
					}
				}
			}
		}
	}
	return C
}

// oraclePull 独立直抽校验：对每个 0/1 归属格逐格扫描。
func oraclePull(owner []int, C []bool, X, Z int) bool {
	for i, side := range owner {
		if side != 0 && side != 1 {
			continue
		}
		x, z := i%X, i/X
		if side == 0 {
			for nz := z - 1; nz >= 0; nz-- {
				j := x + X*nz
				if C[j] || owner[j] == 1 {
					return false
				}
			}
		} else {
			for nz := z + 1; nz < Z; nz++ {
				j := x + X*nz
				if C[j] || owner[j] == 0 {
					return false
				}
			}
		}
	}
	return true
}

// oracleSeams 用“边→两个端点格点”的映射独立统计异侧腔壁面对。
func oracleSeams(owner []int, C []bool, X, Z int, forbidden map[string]bool) (int, bool) {
	type face struct {
		key    string
		backer int
	}
	at := map[[2]int][]face{}
	addEdge := func(e MoldEdge, cA, cB int) {
		// cA/cB 为边两侧格索引；返回壁面承托半模或 -1。
		backer := -1
		switch {
		case C[cA] && !C[cB]:
			backer = owner[cB]
		case !C[cA] && C[cB]:
			backer = owner[cA]
		default:
			return
		}
		if backer != 0 && backer != 1 {
			return
		}
		var v1, v2 [2]int
		if e.Dir == "H" {
			v1, v2 = [2]int{e.A, e.B}, [2]int{e.A + 1, e.B}
		} else {
			v1, v2 = [2]int{e.B, e.A}, [2]int{e.B, e.A + 1}
		}
		at[v1] = append(at[v1], face{e.Key(), backer})
		at[v2] = append(at[v2], face{e.Key(), backer})
	}
	for k := 0; k <= Z; k++ {
		for a := 0; a < X; a++ {
			e := MoldEdge{Dir: "H", A: a, B: k}
			var below, above = -1, -1
			if k > 0 {
				below = a + X*(k-1)
			}
			if k < Z {
				above = a + X*k
			}
			if below >= 0 && above >= 0 {
				addEdge(e, below, above)
			}
		}
	}
	for i := 0; i <= X; i++ {
		for a := 0; a < Z; a++ {
			e := MoldEdge{Dir: "V", A: a, B: i}
			left, right := -1, -1
			if i > 0 {
				left = (i - 1) + X*a
			}
			if i < X {
				right = i + X*a
			}
			if left >= 0 && right >= 0 {
				addEdge(e, left, right)
			}
		}
	}
	count := 0
	for _, faces := range at {
		for a := 0; a < len(faces); a++ {
			for b := a + 1; b < len(faces); b++ {
				if faces[a].backer == faces[b].backer {
					continue
				}
				count++
				if forbidden[faces[a].key] || forbidden[faces[b].key] {
					return count, false
				}
			}
		}
	}
	return count, true
}

type oracleResult struct {
	feasible bool
	count    int
	owner    []int
}

// bruteForceMold 枚举全部非腔格分配（含锚点约束），返回与求解器同规则的最优。
func bruteForceMold(req MoldRequest) oracleResult {
	X, Z := req.X, req.Z
	N := X * Z
	C := oracleCavity(req)
	forbidden := map[string]bool{}
	for _, e := range req.Forbidden {
		forbidden[e.Key()] = true
	}
	// 结构前置条件（与 buildMoldProblem 相同的拒绝口径）。
	hasP := false
	for i, b := range req.Raw {
		th := req.Threshold
		if th == 0 {
			th = 1
		}
		if int(b) >= th {
			hasP = true
		}
		_ = i
	}
	if !hasP {
		return oracleResult{}
	}
	for i, c := range C {
		if c && (i%X == 0 || i%X == X-1 || i/X == 0 || i/X == Z-1) {
			return oracleResult{}
		}
	}
	var rOrder []int
	for i := 0; i < N; i++ {
		if !C[i] {
			rOrder = append(rOrder, i)
		}
	}
	best := oracleResult{}
	for mask := 0; mask < 1<<len(rOrder); mask++ {
		owner := make([]int, N)
		for i := range owner {
			owner[i] = -1
		}
		for t, idx := range rOrder {
			if mask>>t&1 == 0 {
				owner[idx] = 0
			} else {
				owner[idx] = 1
			}
		}
		// 锚点：最低 Z 层归低半模，最高 Z 层归高半模。
		anchorOK := true
		for x := 0; x < X; x++ {
			if owner[x+X*0] != 0 {
				anchorOK = false
			}
			if owner[x+X*(Z-1)] != 1 {
				anchorOK = false
			}
		}
		if !anchorOK || !oraclePull(owner, C, X, Z) {
			continue
		}
		cnt, forbidOK := oracleSeams(owner, C, X, Z, forbidden)
		if !forbidOK {
			continue
		}
		if !best.feasible || cnt < best.count || (cnt == best.count && oracleLexLess(owner, best.owner, rOrder)) {
			best = oracleResult{feasible: true, count: cnt, owner: append([]int(nil), owner...)}
		}
	}
	return best
}

func oracleLexLess(a, b []int, rOrder []int) bool {
	for _, i := range rOrder {
		if a[i] != b[i] {
			return a[i] == 0
		}
	}
	return false
}

func randomMoldRequest(rng *rand.Rand) MoldRequest {
	dims := [][2]int{{3, 3}, {3, 4}, {4, 3}, {4, 4}, {4, 5}, {3, 6}, {4, 6}, {2, 4}, {1, 5}, {4, 2}}
	d := dims[rng.Intn(len(dims))]
	X, Z := d[0], d[1]
	raw := make([]byte, X*Z)
	th := 1 + rng.Intn(2) // 1..2，保证内置原件格都达标
	var m MoldMargin
	if rng.Intn(10) < 8 {
		// 紧凑条形/块状原件：先定余量，再把原件放在“外扩后仍不触边”的内区，
		// 使大多数随机用例是可解实例（与任务的条形展件场景一致）。
		m = MoldMargin{XNeg: rng.Intn(2), XPos: rng.Intn(2), ZNeg: rng.Intn(2), ZPos: rng.Intn(2)}
		x0, x1 := 1+m.XNeg, X-2-m.XPos
		z0, z1 := 1+m.ZNeg, Z-2-m.ZPos
		if x0 <= x1 && z0 <= z1 {
			for z := z0; z <= z1; z++ {
				for x := x0; x <= x1; x++ {
					if rng.Intn(3) != 0 {
						raw[x+X*z] = byte(1 + rng.Intn(255))
					}
				}
			}
		}
	} else {
		// 全随机 RAW：经常产生空腔为空或触边的拒绝路径。
		for i := range raw {
			switch rng.Intn(4) {
			case 0:
				raw[i] = 0
			case 1:
				raw[i] = 1
			default:
				raw[i] = byte(1 + rng.Intn(255))
			}
		}
		th = 1 + rng.Intn(4)
		m = MoldMargin{XNeg: rng.Intn(3), XPos: rng.Intn(3), ZNeg: rng.Intn(3), ZPos: rng.Intn(3)}
	}
	var fb []MoldEdge
	nEdges := rng.Intn(5)
	for t := 0; t < nEdges; t++ {
		if rng.Intn(2) == 0 {
			fb = append(fb, MoldEdge{Dir: "H", A: rng.Intn(X), B: rng.Intn(Z + 1)})
		} else {
			fb = append(fb, MoldEdge{Dir: "V", A: rng.Intn(Z), B: rng.Intn(X + 1)})
		}
	}
	return MoldRequest{X: X, Z: Z, Raw: raw, Threshold: th, Margin: m, Forbidden: fb}
}

/* ---------------- 测试用例 ---------------- */

func TestMoldDemoHandComputed(t *testing.T) {
	var req MoldRequest
	if err := json.Unmarshal(moldDemoJSON, &req); err != nil {
		t.Fatal(err)
	}
	resp, err := solveMold(req)
	if err != nil {
		t.Fatalf("demo solve: %v", err)
	}
	if !resp.OK || resp.SeamCount != 2 {
		t.Fatalf("demo seamCount=%d want 2 (err=%v)", resp.SeamCount, err)
	}
	// 手工推演的字典序最优：两侧列 z=1..4 全归低半模，顶层 z=5 全归高半模。
	wantRows := map[int][]int{
		0: {0, 0, 0, 0},
		1: {0, -1, -1, 0},
		2: {0, -1, -1, 0},
		3: {0, -1, -1, 0},
		4: {0, -1, -1, 0},
		5: {1, 1, 1, 1},
	}
	for z, want := range wantRows {
		for x := 0; x < 4; x++ {
			got := resp.Assignment[moldIndex(x, z, 4)]
			if got != want[x] {
				t.Fatalf("cell (%d,%d) owner=%d want %d; assignment=%v", x, z, got, want[x], resp.Assignment)
			}
		}
	}
	if len(resp.LowRaw) != 24 || len(resp.HighRaw) != 24 {
		t.Fatal("RAW 尺寸必须与 X*Z 相同")
	}
	// 两个 RAW 恰好 partition 非腔格：255 数量之和 = R 格数，且不同格。
	lowN, highN := 0, 0
	for i := 0; i < 24; i++ {
		if resp.LowRaw[i] != 0 && resp.LowRaw[i] != 255 {
			t.Fatalf("lowRaw 非法值 %d", resp.LowRaw[i])
		}
		if resp.HighRaw[i] != 0 && resp.HighRaw[i] != 255 {
			t.Fatalf("highRaw 非法值 %d", resp.HighRaw[i])
		}
		if resp.LowRaw[i] == 255 {
			lowN++
			if resp.Assignment[i] != 0 {
				t.Fatalf("lowRaw 在格 %d 与归属不一致", i)
			}
		}
		if resp.HighRaw[i] == 255 {
			highN++
			if resp.Assignment[i] != 1 {
				t.Fatalf("highRaw 在格 %d 与归属不一致", i)
			}
		}
		if resp.LowRaw[i] == 255 && resp.HighRaw[i] == 255 {
			t.Fatalf("两半 RAW 在格 %d 重叠", i)
		}
		if resp.Assignment[i] == -1 && (resp.LowRaw[i] != 0 || resp.HighRaw[i] != 0) {
			t.Fatalf("模腔格 %d 不应有半模料", i)
		}
	}
	rCount := 24 - len(resp.Cavity)
	if lowN+highN != rCount {
		t.Fatalf("两半料格总数 %d != 非腔格 %d", lowN+highN, rCount)
	}
	if !resp.PullOK || !resp.ForbiddenOK {
		t.Fatal("demo 方案必须通过直抽与禁缝")
	}
	// 禁缝边 V:3:1 / V:3:3 不得出现在接缝对中。
	for _, s := range resp.Seams {
		if s.Face1.Key() == "V:3:1" || s.Face2.Key() == "V:3:1" ||
			s.Face1.Key() == "V:3:3" || s.Face2.Key() == "V:3:3" {
			t.Fatalf("禁缝边上出现接缝: %+v", s)
		}
	}
	// 用生成的两半回验，必须被接受且接缝数等于最优。
	vout, verr := verifyExternal(MoldVerifyRequest{MoldRequest: req, LowRaw: resp.LowRaw, HighRaw: resp.HighRaw})
	if verr != nil {
		t.Fatalf("verify own pair: %v", verr)
	}
	if !vout.Accepted || len(vout.Findings) != 0 {
		t.Fatalf("自有最优件应合格: accepted=%v findings=%+v", vout.Accepted, vout.Findings)
	}
	if vout.SeamCount != resp.SeamCount || vout.OptimalSeamCount != resp.SeamCount || vout.SeamsMore {
		t.Fatalf("回验接缝对比异常: ext=%d opt=%d more=%v", vout.SeamCount, vout.OptimalSeamCount, vout.SeamsMore)
	}
}

func TestMoldCavityDilationAndEdgeReject(t *testing.T) {
	// X=4 Z=6，原件为中心格 (2,2)；不对称余量外扩。
	raw := make([]byte, 24)
	raw[moldIndex(2, 2, 4)] = 255
	req := MoldRequest{X: 4, Z: 6, Raw: raw, Threshold: 1,
		Margin: MoldMargin{XNeg: 1, XPos: 1, ZNeg: 0, ZPos: 1}}
	// C 的 x 范围 [1,3]，z 范围 [2,3]：x=3 触及 +X 外缘（X-1=3）→ 应拒绝。
	if _, err := solveMold(req); err == nil {
		t.Fatal("外扩触及外缘时应不出方案")
	} else {
		var me *moldError
		if !asMoldError(err, &me) || me.kind != "infeasible" {
			t.Fatalf("期望 infeasible，得到 %v", err)
		}
		if !containsAll(me.msg, "+X") {
			t.Fatalf("无解原因应指明外缘侧边: %s", me.msg)
		}
	}
	// 收窄 +X 余量使腔严格在内：x[1,2]、z[2,3]。
	req.Margin = MoldMargin{XNeg: 1, XPos: 0, ZNeg: 0, ZPos: 1}
	p2, err := buildMoldProblem(req)
	if err != nil {
		t.Fatal(err)
	}
	wantC := map[[2]int]bool{}
	for z := 2; z <= 3; z++ {
		for x := 1; x <= 2; x++ {
			wantC[[2]int{x, z}] = true
		}
	}
	if len(p2.cCells) != len(wantC) {
		t.Fatalf("腔格数=%d want %d", len(p2.cCells), len(wantC))
	}
	for _, c := range p2.cCells {
		if !wantC[[2]int{c.X, c.Z}] {
			t.Fatalf("意外腔格 (%d,%d)", c.X, c.Z)
		}
	}
}

func TestMoldEmptyCavityReason(t *testing.T) {
	req := MoldRequest{X: 3, Z: 3, Raw: make([]byte, 9), Threshold: 1}
	_, err := solveMold(req)
	if err == nil {
		t.Fatal("全零 RAW 应无解")
	}
	var me *moldError
	if !asMoldError(err, &me) || me.kind != "infeasible" || !containsAll(me.msg, "模腔为空") {
		t.Fatalf("期望模腔为空原因，得到 %v", err)
	}
	// 阈值高于所有字节。
	raw := make([]byte, 9)
	for i := range raw {
		raw[i] = 10
	}
	req2 := MoldRequest{X: 3, Z: 3, Raw: raw, Threshold: 128}
	if _, err := solveMold(req2); err == nil || !containsAll(err.Error(), "原件为空") {
		t.Fatalf("高阈值应报原件为空: %v", err)
	}
}

func TestMoldSandwichColumnImpossible(t *testing.T) {
	// X=4 Z=6：原件在 x=1 列的 z=1 与 z=4；X 向余量只扩到 x=2，
	// 使 x=1、x=2 两列的模腔都在 z=1 与 z=4 两段、中间 z=2,3 夹非腔格。
	X, Z := 4, 6
	raw := make([]byte, X*Z)
	raw[moldIndex(1, 1, X)] = 255
	raw[moldIndex(1, 4, X)] = 255
	req := MoldRequest{X: X, Z: Z, Raw: raw, Threshold: 1,
		Margin: MoldMargin{XNeg: 0, XPos: 1, ZNeg: 0, ZPos: 0}}
	_, err := solveMold(req)
	if err == nil {
		t.Fatal("夹格列应导致直抽无解")
	}
	var me *moldError
	if !asMoldError(err, &me) || me.kind != "infeasible" {
		t.Fatalf("期望 infeasible，得到 %v", err)
	}
	if !containsAll(me.msg, "夹有非腔格", "直抽无解") {
		t.Fatalf("原因应解释夹格抽阻: %s", me.msg)
	}
}

func TestMoldForbiddenCanMakeInfeasible(t *testing.T) {
	// 单格腔 X=3 Z=5：每个侧列任意 split 都恰有一道接缝位于四角之一；
	// 把该列全部 5 条可能的接缝壁边都禁掉，使该列无合法 split。
	raw := make([]byte, 15)
	raw[moldIndex(1, 2, 3)] = 255
	req := MoldRequest{X: 3, Z: 5, Raw: raw, Threshold: 1}
	// 左列 x=0 与腔之间的竖壁边 V(a=2,b=1) 是腔的左侧壁；
	// 接缝对还会用到底部/顶部横边与相邻竖段。直接禁掉腔周围所有壁面格边，
	// 则任何分配的接缝对都至少含一条禁边。
	for _, e := range []MoldEdge{
		{Dir: "H", A: 1, B: 2}, // 底壁
		{Dir: "H", A: 1, B: 3}, // 顶壁
		{Dir: "V", A: 2, B: 1}, // 左壁
		{Dir: "V", A: 2, B: 2}, // 右壁
	} {
		req.Forbidden = append(req.Forbidden, e)
	}
	_, err := solveMold(req)
	if err == nil {
		t.Fatal("禁掉全部腔壁面后应无方案")
	}
	var me *moldError
	if !asMoldError(err, &me) || me.kind != "infeasible" || !containsAll(me.msg, "禁缝") {
		t.Fatalf("期望禁缝无解原因，得到 %v", err)
	}
}

func TestMoldMatchesBruteForceRandom(t *testing.T) {
	rng := rand.New(rand.NewSource(20261203))
	cases := 0
	compared := 0
	infeasibleMatched := 0
	for trial := 0; trial < 500; trial++ {
		req := randomMoldRequest(rng)
		got, err := solveMold(req)
		small := req.X*req.Z <= 12
		if small {
			// 小规模：独立全枚举预言机给出可行性、最优接缝数与字典序归属。
			want := bruteForceMold(req)
			compared++
			if !want.feasible {
				if err == nil {
					t.Fatalf("trial %d dims=%dx%d: 预言机无解但求解器成功 seams=%d\nreq=%+v", trial, req.X, req.Z, got.SeamCount, req)
				}
				var me *moldError
				if !asMoldError(err, &me) || me.kind != "infeasible" {
					t.Fatalf("trial %d: 期望 infeasible，得到 %v", trial, err)
				}
				infeasibleMatched++
				cases++
				continue
			}
			if err != nil {
				t.Fatalf("trial %d dims=%dx%d: 预言机最优=%d 但求解器报错: %v\nreq=%+v", trial, req.X, req.Z, want.count, err, req)
			}
			if got.SeamCount != want.count {
				t.Fatalf("trial %d dims=%dx%d: seam=%d 预言机=%d\nreq=%+v", trial, req.X, req.Z, got.SeamCount, want.count, req)
			}
			if !bytes.Equal(bytesFromInts(got.Assignment), bytesFromInts(want.owner)) {
				t.Fatalf("trial %d: 字典序最优归属不一致\ngot=%v\nwant=%v\nreq=%+v", trial, got.Assignment, want.owner, req)
			}
			checkMoldResponseSelfConsistent(t, got, req)
			cases++
			continue
		}
		// 大规模（X*Z>12）：求解器自身就是自由格穷举；要求要么成功且自洽，
		// 要么返回带中文原因的 infeasible，不得出现内部错误。
		if err != nil {
			var me *moldError
			if !asMoldError(err, &me) || (me.kind != "infeasible" && me.kind != "invalid") {
				t.Fatalf("trial %d dims=%dx%d: 意外错误 %v", trial, req.X, req.Z, err)
			}
			cases++
			continue
		}
		checkMoldResponseSelfConsistent(t, got, req)
		cases++
	}
	if compared < 80 {
		t.Fatalf("预言机对照样本过少: %d", compared)
	}
	if infeasibleMatched < 10 {
		t.Fatalf("预言机无解对照样本过少: %d", infeasibleMatched)
	}
	t.Logf("随机用例 %d，全枚举对照 %d（其中无解一致 %d）", cases, compared, infeasibleMatched)
}

// checkMoldResponseSelfConsistent 校验成功响应的 RAW/归属/分区/直抽一致性。
func checkMoldResponseSelfConsistent(t *testing.T, got *MoldResponse, req MoldRequest) {
	t.Helper()
	if !got.OK || !got.PullOK || !got.ForbiddenOK {
		t.Fatalf("响应标志异常: %+v", got)
	}
	if len(got.LowRaw) != req.X*req.Z || len(got.HighRaw) != req.X*req.Z {
		t.Fatal("RAW 尺寸错误")
	}
	lowN, highN, cavityN := 0, 0, 0
	fb := map[string]bool{}
	for _, e := range req.Forbidden {
		fb[e.Key()] = true
	}
	for i, a := range got.Assignment {
		switch a {
		case -1:
			cavityN++
			if got.LowRaw[i] != 0 || got.HighRaw[i] != 0 {
				t.Fatalf("模腔格 %d 不应有料", i)
			}
		case 0:
			lowN++
			if got.LowRaw[i] != 255 || got.HighRaw[i] != 0 {
				t.Fatalf("低半模 RAW 在格 %d 不一致", i)
			}
		case 1:
			highN++
			if got.HighRaw[i] != 255 || got.LowRaw[i] != 0 {
				t.Fatalf("高半模 RAW 在格 %d 不一致", i)
			}
		default:
			t.Fatalf("归属出现非法值 %d at %d", a, i)
		}
	}
	if lowN+highN != req.X*req.Z-cavityN {
		t.Fatalf("分区数量不一致 low=%d high=%d cavity=%d", lowN, highN, cavityN)
	}
	// 接缝明细数量与计数一致，且禁缝边未被触碰。
	if len(got.Seams) != got.SeamCount {
		t.Fatalf("接缝明细 %d != 计数 %d", len(got.Seams), got.SeamCount)
	}
	for _, s := range got.Seams {
		if fb[s.Face1.Key()] || fb[s.Face2.Key()] {
			t.Fatalf("方案触碰禁缝边: %+v", s)
		}
	}
	// 独立复算直抽。
	owner := make([]int, len(got.Assignment))
	cav := make([]bool, len(got.Assignment))
	for i, a := range got.Assignment {
		owner[i] = a
		cav[i] = a == -1
	}
	if ev := pullConflicts(owner, cav, req.X, req.Z); len(ev) != 0 {
		t.Fatalf("返回方案直抽校验失败: %+v", ev[:min2(len(ev), 3)])
	}
}

func min2(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func TestMoldVerifyDefectCategories(t *testing.T) {
	var req MoldRequest
	if err := json.Unmarshal(moldDemoJSON, &req); err != nil {
		t.Fatal(err)
	}
	good, err := solveMold(req)
	if err != nil {
		t.Fatal(err)
	}
	findKind := func(resp *MoldVerifyResponse, kind string) *MoldFinding {
		for i := range resp.Findings {
			if resp.Findings[i].Kind == kind {
				return &resp.Findings[i]
			}
		}
		return nil
	}
	verify := func(low, high []byte) *MoldVerifyResponse {
		out, verr := verifyExternal(MoldVerifyRequest{MoldRequest: req, LowRaw: low, HighRaw: high})
		if verr != nil {
			t.Fatalf("verify unexpected error: %v", verr)
		}
		return out
	}

	// 1) 缺料：删掉低半模在 (0,1) 的料。
	low := append([]byte(nil), good.LowRaw...)
	low[moldIndex(0, 1, 4)] = 0
	out := verify(low, good.HighRaw)
	if out.Accepted || findKind(out, "missing") == nil {
		t.Fatalf("缺料应被定位: accepted=%v findings=%+v", out.Accepted, out.Findings)
	}
	if !hasCell(findKind(out, "missing").Cells, MoldCell{X: 0, Z: 1}) {
		t.Fatal("缺料定位缺少 (0,1)")
	}

	// 2) 侵入模腔：在腔格 (1,1) 写料。
	low = append([]byte(nil), good.LowRaw...)
	low[moldIndex(1, 1, 4)] = 255
	out = verify(low, good.HighRaw)
	f := findKind(out, "intrusion")
	if f == nil || !hasCell(f.Cells, MoldCell{X: 1, Z: 1}) {
		t.Fatalf("侵入模腔应定位 (1,1): %+v", out.Findings)
	}

	// 3) 两半重叠：高半模也在低半模格 (0,1) 写料。
	low = append([]byte(nil), good.LowRaw...)
	high := append([]byte(nil), good.HighRaw...)
	high[moldIndex(0, 1, 4)] = 255
	out = verify(low, high)
	f = findKind(out, "overlap")
	if f == nil || !hasCell(f.Cells, MoldCell{X: 0, Z: 1}) {
		t.Fatalf("重叠应定位 (0,1): %+v", out.Findings)
	}

	// 4) 抽离受阻：把顶层腔上格 (1,5) 改归低半模（从高 RAW 移除、低 RAW 加）。
	low = append([]byte(nil), good.LowRaw...)
	high = append([]byte(nil), good.HighRaw...)
	low[moldIndex(1, 5, 4)] = 255
	high[moldIndex(1, 5, 4)] = 0
	out = verify(low, high)
	f = findKind(out, "pull")
	if f == nil {
		t.Fatalf("应报告抽离受阻: %+v", out.Findings)
	}
	foundEvent := false
	for _, ev := range f.Events {
		if ev.Cell == (MoldCell{X: 1, Z: 5}) && ev.Blocker == (MoldCell{X: 1, Z: 4}) && ev.BlockerKind == "cavity" {
			foundEvent = true
		}
	}
	if !foundEvent {
		t.Fatalf("抽阻事件定位不符: %+v", f.Events)
	}

	// 5) 禁缝上的接缝：用无禁缝约束的最优件（sL=sR=4，接缝含 V:4:1）
	//    去验一个把 V:4:1 列为禁缝的当前模腔。
	freeReq := req
	freeReq.Forbidden = nil
	freeGood, err := solveMold(freeReq)
	if err != nil {
		t.Fatal(err)
	}
	forbidReq := req
	forbidReq.Forbidden = []MoldEdge{{Dir: "V", A: 4, B: 1}}
	out2, err := verifyExternal(MoldVerifyRequest{MoldRequest: forbidReq, LowRaw: freeGood.LowRaw, HighRaw: freeGood.HighRaw})
	if err != nil {
		t.Fatal(err)
	}
	ff := findKind(out2, "forbidden")
	if ff == nil {
		t.Fatalf("应报告禁缝接缝: %+v", out2.Findings)
	}
	if !hasEdge(ff.Edges, MoldEdge{Dir: "V", A: 4, B: 1}) {
		t.Fatalf("禁缝定位缺少 V:4:1: %+v", ff.Edges)
	}
	// 同一禁缝约束下求解器自己的方案必须合格。
	solved, err := solveMold(forbidReq)
	if err != nil {
		t.Fatal(err)
	}
	out3, err := verifyExternal(MoldVerifyRequest{MoldRequest: forbidReq, LowRaw: solved.LowRaw, HighRaw: solved.HighRaw})
	if err != nil {
		t.Fatal(err)
	}
	if !out3.Accepted {
		t.Fatalf("求解器方案回验应合格: %+v", out3.Findings)
	}
}

func TestMoldVerifyAcceptsAlternativeQualifiedPair(t *testing.T) {
	// 验件器不要求外部实物等于求解器的字典序最优方案：任何满足覆盖、互斥、
	// 无侵入、可直抽、禁缝干净的同规格 pair 都必须被接受（即使分配不同）。
	rng := rand.New(rand.NewSource(77))
	found := 0
	for trial := 0; trial < 2000 && found < 3; trial++ {
		req := randomMoldRequest(rng)
		if req.X*req.Z > 12 {
			continue
		}
		solved, err := solveMold(req)
		if err != nil {
			continue // 只在当前参数可解时构造替代实物
		}
		p, err := buildMoldProblem(req)
		if err != nil {
			t.Fatal(err)
		}
		// 找一个与字典序最优不同、且满足直抽与禁缝的候选分配。
		var altOwner []int
		k := len(p.free)
		for mask := 0; mask < 1<<k; mask++ {
			owner := p.ownerOf(mask)
			if len(pullConflicts(owner, p.cavity, p.x, p.z)) > 0 {
				continue
			}
			seams := scoreSeams(owner, p.cavity, p.x, p.z)
			bad := false
			for _, s := range seams {
				if seamHitsForbidden(s, p.forbidden) {
					bad = true
					break
				}
			}
			if bad {
				continue
			}
			if !bytes.Equal(bytesFromInts(owner), bytesFromInts(solved.Assignment)) {
				altOwner = owner
				break
			}
		}
		if altOwner == nil {
			continue
		}
		low := make([]byte, p.n)
		high := make([]byte, p.n)
		for i, o := range altOwner {
			switch o {
			case 0:
				low[i] = 255
			case 1:
				high[i] = 255
			}
		}
		out, verr := verifyExternal(MoldVerifyRequest{MoldRequest: req, LowRaw: low, HighRaw: high})
		if verr != nil {
			t.Fatalf("verify alternative pair: %v", verr)
		}
		if !out.Accepted || len(out.Findings) != 0 {
			t.Fatalf("异于最优的合格实物应被接受: trial=%d dims=%dx%d findings=%+v", trial, req.X, req.Z, out.Findings)
		}
		if out.OptimalSeamCount != solved.SeamCount {
			t.Fatalf("最优接缝数对比异常: verify=%d solve=%d", out.OptimalSeamCount, solved.SeamCount)
		}
		found++
	}
	if found == 0 {
		t.Fatal("未找到可构造替代合格件的可解小实例")
	}
	t.Logf("接受了 %d 个异于字典序最优的合格外部 pair", found)
}

func TestMoldEdgeUnmarshal(t *testing.T) {
	var e MoldEdge
	if err := json.Unmarshal([]byte(`"H:2:5"`), &e); err != nil || e.Dir != "H" || e.A != 2 || e.B != 5 {
		t.Fatalf("字符串边解析失败: %+v err=%v", e, err)
	}
	var e2 MoldEdge
	if err := json.Unmarshal([]byte(`{"dir":"v","a":3,"b":1}`), &e2); err != nil || e2.Dir != "V" || e2.A != 3 || e2.B != 1 {
		t.Fatalf("对象边解析失败: %+v err=%v", e2, err)
	}
	if err := json.Unmarshal([]byte(`"X:1:2"`), &e); err == nil {
		t.Fatal("非法方向应报错")
	}
}

func TestMoldHTTPWorkflow(t *testing.T) {
	h := Handler()
	// demo
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/mold/demo", nil))
	if rec.Code != 200 || !bytes.Contains(rec.Body.Bytes(), []byte(`"x": 4`)) {
		body := rec.Body.String()
		if len(body) > 200 {
			body = body[:200]
		}
		t.Fatalf("demo: code=%d body=%s", rec.Code, body)
	}
	var req MoldRequest
	if err := json.Unmarshal(moldDemoJSON, &req); err != nil {
		t.Fatal(err)
	}
	body, _ := json.Marshal(req)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/mold/solve", bytes.NewReader(body)))
	if rec.Code != 200 {
		t.Fatalf("solve HTTP %d: %s", rec.Code, rec.Body.String())
	}
	var resp MoldResponse
	if err := json.NewDecoder(rec.Body).Decode(&resp); err != nil || !resp.OK || resp.SeamCount != 2 {
		t.Fatalf("solve decode: %v resp=%+v", err, resp)
	}
	// 非法 JSON → 400
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/mold/solve", bytes.NewBufferString(`{bad`)))
	if rec.Code != 400 {
		t.Fatalf("bad json: HTTP %d", rec.Code)
	}
	// 无解 → 422 中文原因
	bad := MoldRequest{X: 3, Z: 3, Raw: make([]byte, 9)}
	bb, _ := json.Marshal(bad)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/mold/solve", bytes.NewReader(bb)))
	if rec.Code != 422 {
		t.Fatalf("infeasible: HTTP %d body=%s", rec.Code, rec.Body.String())
	}
	if !bytes.Contains(rec.Body.Bytes(), []byte("模腔为空")) {
		t.Fatalf("无解响应应含中文原因: %s", rec.Body.String())
	}
	// verify 自有件 → 200 accepted
	vreq := MoldVerifyRequest{MoldRequest: req, LowRaw: resp.LowRaw, HighRaw: resp.HighRaw}
	vb, _ := json.Marshal(vreq)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/mold/verify", bytes.NewReader(vb)))
	if rec.Code != 200 {
		t.Fatalf("verify HTTP %d: %s", rec.Code, rec.Body.String())
	}
	var vout MoldVerifyResponse
	if err := json.NewDecoder(rec.Body).Decode(&vout); err != nil || !vout.Accepted {
		t.Fatalf("verify decode/accept: %v %+v", err, vout)
	}
	// 尺寸不符 → 400
	vreq.LowRaw = vreq.LowRaw[:10]
	vb, _ = json.Marshal(vreq)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/mold/verify", bytes.NewReader(vb)))
	if rec.Code != 400 {
		t.Fatalf("size mismatch: HTTP %d", rec.Code)
	}
}

/* ---------------- 小工具 ---------------- */

func asMoldError(err error, target **moldError) bool {
	for err != nil {
		if me, ok := err.(*moldError); ok {
			*target = me
			return true
		}
		type unwrapper interface{ Unwrap() error }
		u, ok := err.(unwrapper)
		if !ok {
			return false
		}
		err = u.Unwrap()
	}
	return false
}

func containsAll(s string, parts ...string) bool {
	for _, p := range parts {
		if !bytes.Contains([]byte(s), []byte(p)) {
			return false
		}
	}
	return true
}

func hasCell(cells []MoldCell, want MoldCell) bool {
	for _, c := range cells {
		if c == want {
			return true
		}
	}
	return false
}

func hasEdge(edges []MoldEdge, want MoldEdge) bool {
	for _, e := range edges {
		if e.Key() == want.Key() {
			return true
		}
	}
	return false
}

func bytesFromInts(in []int) []byte {
	out := make([]byte, len(in))
	for i, v := range in {
		out[i] = byte(v + 2) // -1 -> 1, 0 -> 2, 1 -> 3
	}
	return out
}

func moldCellsFromC(C []bool, X, Z int) []MoldCell {
	var out []MoldCell
	for i, c := range C {
		if c {
			out = append(out, MoldCell{X: i % X, Z: i / X})
		}
	}
	return out
}
