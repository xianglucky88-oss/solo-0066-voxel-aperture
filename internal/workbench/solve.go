package workbench

// solve.go 在裁片合法贴法上做分组精确覆盖：
// 每组恰好选一件，每件选一种贴法；所有外露格面恰好被覆盖一次。
// 优化目标：使用备片（换片）数量最少。
//
// 回溯采用 MRV（最少兼容贴法的组优先）与前向检查，并对备片计数剪枝。

type groupChoice struct {
	groupID   string
	pieceID   string
	spare     bool
	placement placement
}

type maskedChoice struct {
	choice groupChoice
	mask   []uint64
}

type exactSolver struct {
	prep       [][]maskedChoice
	faceCount  int
	best       []groupChoice
	bestSpares int
	nodes      int
	nodeLimit  int
}

func choiceMask(p placement, faceCount int) []uint64 {
	m := make([]uint64, (faceCount+63)/64)
	for _, f := range p.faceIDs {
		m[f>>6] |= 1 << uint(f&63)
	}
	return m
}

func disjoint(a, b []uint64) bool {
	for i := range a {
		if a[i]&b[i] != 0 {
			return false
		}
	}
	return true
}

func orInto(dst, src []uint64) {
	for i := range dst {
		dst[i] |= src[i]
	}
}

func andNot(dst, src []uint64) {
	for i := range dst {
		dst[i] &^= src[i]
	}
}

func popMask(m []uint64) int {
	n := 0
	for _, w := range m {
		for w != 0 {
			w &= w - 1
			n++
		}
	}
	return n
}

func solveExact(groups [][]groupChoice, faceCount, nodeLimit int) ([]groupChoice, bool, int) {
	prep := make([][]maskedChoice, len(groups))
	for gi, choices := range groups {
		prep[gi] = make([]maskedChoice, 0, len(choices))
		for _, ch := range choices {
			prep[gi] = append(prep[gi], maskedChoice{ch, choiceMask(ch.placement, faceCount)})
		}
	}
	s := &exactSolver{
		prep:       prep,
		faceCount:  faceCount,
		bestSpares: len(groups) + 1,
		nodeLimit:  nodeLimit,
	}
	covered := make([]uint64, (faceCount+63)/64)
	done := make([]bool, len(prep))
	picked := make([]groupChoice, 0, len(prep))
	s.backtrack(covered, done, picked, 0)
	if s.best == nil {
		return nil, false, s.nodes
	}
	return s.best, true, s.nodes
}

func (s *exactSolver) backtrack(covered []uint64, done []bool, picked []groupChoice, spares int) {
	s.nodes++
	if s.nodes > s.nodeLimit {
		return
	}
	if spares >= s.bestSpares {
		return
	}
	if popMask(covered) == s.faceCount {
		if len(picked) == len(s.prep) {
			best := make([]groupChoice, len(picked))
			copy(best, picked)
			s.best = best
			s.bestSpares = spares
		}
		return
	}

	// MRV：选当前兼容贴法最少的未完成组；同时做前向检查。
	gi := -1
	bestCount := int(^uint(0) >> 1)
	var bestCompat []maskedChoice
	coverable := make([]uint64, len(covered))
	for g, items := range s.prep {
		if done[g] {
			continue
		}
		compat := make([]maskedChoice, 0, len(items))
		for _, it := range items {
			if disjoint(covered, it.mask) {
				compat = append(compat, it)
			}
		}
		if len(compat) == 0 {
			return // 该组已无贴法可选，此路不通
		}
		var union []uint64
		for _, it := range compat {
			if union == nil {
				union = append([]uint64(nil), it.mask...)
			} else {
				orInto(union, it.mask)
			}
		}
		orInto(coverable, union)
		if len(compat) < bestCount {
			bestCount = len(compat)
			gi = g
			bestCompat = compat
		}
	}
	// 前向检查：未覆盖的每个面都必须仍能被某组的兼容贴法覆盖。
	validBits := func(word int) uint64 {
		lo := word << 6
		hi := min(lo+64, s.faceCount)
		if hi <= lo {
			return 0
		}
		return ^uint64(0) >> uint(64-(hi-lo))
	}
	for i, w := range covered {
		need := (^w) & validBits(i) // 尚未覆盖的面
		if need&^coverable[i] != 0 {
			return
		}
	}

	done[gi] = true
	for _, it := range bestCompat {
		orInto(covered, it.mask)
		picked = append(picked, it.choice)
		next := spares
		if it.choice.spare {
			next++
		}
		s.backtrack(covered, done, picked, next)
		picked = picked[:len(picked)-1]
		andNot(covered, it.mask)
	}
	done[gi] = false
}
