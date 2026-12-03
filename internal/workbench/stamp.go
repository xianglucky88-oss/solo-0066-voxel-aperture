package workbench

import "fmt"

// stamp.go 贴装核验的输入结构、裁片校验与合法贴法枚举。

// 折法常量。
const (
	foldFlat  = iota // 共边保持平直
	foldOuter        // 折直角，印刷面在外侧（凸棱）
	foldInner        // 折直角，印刷面在内侧（凹棱）
)

type stampCell struct {
	ID   string  `json:"id"`
	P    [2]int  `json:"p"`              // 印刷面朝上时的单位方格坐标
	At   *[3]int `json:"at,omitempty"`   // 指定的原格坐标（可选）
	Face string  `json:"face,omitempty"` // 指定的面朝向：-x/+x/-y/+y/-z/+z
}

type stampEdge struct {
	A    string `json:"a"`
	B    string `json:"b"`
	Fold string `json:"fold"` // flat | outer | inner
}

type stampPiece struct {
	ID    string      `json:"id"`
	Spare bool        `json:"spare,omitempty"` // 备片为 true；原片省略
	Cells []stampCell `json:"cells"`
	Edges []stampEdge `json:"edges"`
}

type stampGroup struct {
	ID     string       `json:"id"`
	Pieces []stampPiece `json:"pieces"` // 第一件为原片，其余为备片
}

type stampRequest struct {
	Size   [3]int       `json:"size"`
	Voxels []byte       `json:"voxels"`
	Groups []stampGroup `json:"groups"`
}

// placement 是一件裁片的一种合法贴法：cells[i] 贴到外露面 faceIDs[i]。
type placement struct {
	piece   *stampPiece
	spare   bool
	faceIDs []int
	cells   []stampCell
}

var faceNameToNormal = map[string][3]int{
	"-x": {-1, 0, 0}, "+x": {1, 0, 0},
	"-y": {0, -1, 0}, "+y": {0, 1, 0},
	"-z": {0, 0, -1}, "+z": {0, 0, 1},
}

func parseFold(s string) (int, error) {
	switch s {
	case "flat", "":
		return foldFlat, nil
	case "outer":
		return foldOuter, nil
	case "inner":
		return foldInner, nil
	default:
		return 0, fmt.Errorf("折法只能是 flat、outer 或 inner，收到 %q", s)
	}
}

// preparedPiece 预解析裁片的连接关系。
type preparedPiece struct {
	piece  *stampPiece
	adj    map[string]map[string]int // 共边：格 id -> 邻格 id -> 折法
	anchor map[string]int            // 带指定面的格 -> 外露面序号（求解前填充）
}

func preparePieces(groups []stampGroup) ([]*preparedPiece, error) {
	var out []*preparedPiece
	seenGroup := map[string]bool{}
	for gi, g := range groups {
		if g.ID == "" {
			return nil, fmt.Errorf("第 %d 组缺少 id", gi+1)
		}
		if seenGroup[g.ID] {
			return nil, fmt.Errorf("组 id 重复：%s", g.ID)
		}
		seenGroup[g.ID] = true
		if len(g.Pieces) == 0 {
			return nil, fmt.Errorf("组 %s 至少需要一件原片", g.ID)
		}
		for pi, p := range g.Pieces {
			if p.ID == "" {
				return nil, fmt.Errorf("组 %s 第 %d 件缺少 id", g.ID, pi+1)
			}
			if len(p.Cells) == 0 {
				return nil, fmt.Errorf("裁片 %s 没有纸格", p.ID)
			}
			prep := &preparedPiece{
				piece:  &g.Pieces[pi],
				adj:    map[string]map[string]int{},
				anchor: map[string]int{},
			}
			cellAt := map[[2]int]string{}
			cellID := map[string]bool{}
			for _, c := range p.Cells {
				if c.ID == "" {
					return nil, fmt.Errorf("裁片 %s 存在无 id 纸格", p.ID)
				}
				if cellID[c.ID] {
					return nil, fmt.Errorf("裁片 %s 纸格 id 重复：%s", p.ID, c.ID)
				}
				cellID[c.ID] = true
				if other, ok := cellAt[c.P]; ok {
					return nil, fmt.Errorf("裁片 %s 纸格 %s 与 %s 坐标重叠", p.ID, c.ID, other)
				}
				cellAt[c.P] = c.ID
				prep.adj[c.ID] = map[string]int{}
				if (c.Face == "") != (c.At == nil) {
					return nil, fmt.Errorf("纸格 %s 的 at 与 face 必须同时给出", c.ID)
				}
				if c.Face != "" {
					if _, ok := faceNameToNormal[c.Face]; !ok {
						return nil, fmt.Errorf("纸格 %s 的面朝向 %q 无效", c.ID, c.Face)
					}
				}
			}
			edgeSeen := map[[2]string]bool{}
			for _, e := range p.Edges {
				if !cellID[e.A] || !cellID[e.B] {
					return nil, fmt.Errorf("裁片 %s 的共边引用了不存在的纸格", p.ID)
				}
				if e.A == e.B {
					return nil, fmt.Errorf("裁片 %s 的共边不能连接同一纸格", p.ID)
				}
				key := [2]string{min(e.A, e.B), max(e.A, e.B)}
				if edgeSeen[key] {
					return nil, fmt.Errorf("裁片 %s 的共边 %s-%s 重复", p.ID, e.A, e.B)
				}
				edgeSeen[key] = true
				fold, err := parseFold(e.Fold)
				if err != nil {
					return nil, err
				}
				prep.adj[e.A][e.B] = fold
				prep.adj[e.B][e.A] = fold
			}
			// 连通性检查（共边把纸格连成一片）。
			root := p.Cells[0].ID
			visited := map[string]bool{root: true}
			queue := []string{root}
			for len(queue) > 0 {
				cur := queue[0]
				queue = queue[1:]
				for nb := range prep.adj[cur] {
					if !visited[nb] {
						visited[nb] = true
						queue = append(queue, nb)
					}
				}
			}
			if len(visited) != len(p.Cells) {
				return nil, fmt.Errorf("裁片 %s 的纸格未通过共边连成一片", p.ID)
			}
			out = append(out, prep)
		}
	}
	return out, nil
}

// resolveAnchors 把纸格指定的原格坐标+面朝向解析成外露面序号。
func resolveAnchors(preps []*preparedPiece, topo *faceTopology) error {
	type faceLookup struct{ x, y, z, n int }
	faceOf := make(map[faceLookup]int, len(topo.faces))
	for i, f := range topo.faces {
		faceOf[faceLookup{f.v[0], f.v[1], f.v[2], normalIndex[f.n]}] = i
	}
	for _, prep := range preps {
		for _, c := range prep.piece.Cells {
			if c.Face == "" {
				continue
			}
			n := faceNameToNormal[c.Face]
			at := *c.At
			idx, ok := faceOf[faceLookup{at[0], at[1], at[2], normalIndex[n]}]
			if !ok {
				return fmt.Errorf("纸格 %s 指定的格 (%d,%d,%d) 面 %s 不是外露格面", c.ID, at[0], at[1], at[2], c.Face)
			}
			prep.anchor[c.ID] = idx
		}
	}
	return nil
}

// enumeratePlacements 枚举一件裁片的全部合法贴法。
func enumeratePlacements(prep *preparedPiece, topo *faceTopology) []placement {
	cells := prep.piece.Cells
	assigned := make(map[string]int, len(cells))
	used := make(map[int]bool, len(cells))
	var result []placement
	// 去重：同一组面分配可能由不同起始面/遍历顺序重复产生。
	seen := map[string]bool{}

	var dfs func(pending int)
	dfs = func(pending int) {
		if pending == 0 {
			ids := make([]int, len(cells))
			keyParts := make([]byte, 0, len(cells)*4)
			for i, c := range cells {
				ids[i] = assigned[c.ID]
				keyParts = append(keyParts, byte(ids[i]), byte(ids[i]>>8), '|')
			}
			key := string(keyParts)
			if seen[key] {
				return
			}
			seen[key] = true
			copied := make([]stampCell, len(cells))
			copy(copied, cells)
			result = append(result, placement{
				piece:   prep.piece,
				spare:   prep.piece.Spare,
				faceIDs: ids,
				cells:   copied,
			})
			return
		}
		// 优先扩展已贴格的未贴邻格；没有已贴格时从锚点或任意面起步。
		type job struct {
			cellID string
			from   string // 来源邻格（"" 表示种子）
			fold   int
		}
		var jobs []job
		placedCount := 0
		for _, c := range cells {
			if _, ok := assigned[c.ID]; ok {
				placedCount++
				continue
			}
			for nb, fold := range prep.adj[c.ID] {
				if _, ok := assigned[nb]; ok {
					jobs = append(jobs, job{c.ID, nb, fold})
					break
				}
			}
		}
		if placedCount == 0 {
			// 种子：锚点格优先。
			for _, c := range cells {
				if fi, ok := prep.anchor[c.ID]; ok {
					assigned[c.ID] = fi
					used[fi] = true
					dfs(pending - 1)
					delete(assigned, c.ID)
					delete(used, fi)
					return
				}
			}
			seed := cells[0].ID
			for fi := range topo.faces {
				assigned[seed] = fi
				used[fi] = true
				dfs(pending - 1)
				delete(assigned, seed)
				delete(used, fi)
			}
			return
		}
		if len(jobs) == 0 {
			return // 不应发生：裁片连通
		}
		job0 := jobs[0]
		fromFace := assigned[job0.from]
		// 新格与所有已贴邻格的共边都必须满足各自折法（保证整片为一次刚体运动）。
		consistent := func(nextFace int) bool {
			for nb, fold := range prep.adj[job0.cellID] {
				if nf, ok := assigned[nb]; ok && !topo.reaches(nf, nextFace, fold) {
					return false
				}
			}
			return true
		}
		// 遍历来源面的四条棱。
		for edge := 0; edge < 4; edge++ {
			next := topo.neighbor(fromFace, edge, job0.fold)
			if next < 0 || used[next] {
				continue
			}
			// 锚点格必须落在指定面。
			if want, ok := prep.anchor[job0.cellID]; ok && want != next {
				continue
			}
			if !consistent(next) {
				continue
			}
			assigned[job0.cellID] = next
			used[next] = true
			dfs(pending - 1)
			delete(assigned, job0.cellID)
			delete(used, next)
		}
	}

	dfs(len(cells))
	return result
}
