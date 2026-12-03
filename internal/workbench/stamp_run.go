package workbench

import (
	"fmt"
	"sort"
)

// stamp_run.go 贴装核验主流程与响应结构。

const (
	maxStampFaces   = 64
	maxStampSpares  = 16
	maxPlacements   = 60000 // 单件裁片合法贴法上限
	solverNodeLimit = 2_000_000
)

type stampCellResult struct {
	Cell string `json:"cell"`
	V    [3]int `json:"v"`
	Face string `json:"face"`
}

type stampPieceResult struct {
	Group string            `json:"group"`
	Piece string            `json:"piece"`
	Spare bool              `json:"spare"`
	Cells []stampCellResult `json:"cells"`
}

type stampResult struct {
	Feasible  bool               `json:"feasible"`
	Error     string             `json:"error,omitempty"`
	FaceCount int                `json:"faceCount"`
	SpareUsed int                `json:"spareUsed"`
	Spares    []string           `json:"spares"`
	Placement []stampPieceResult `json:"placement,omitempty"`
	Diagram   []byte             `json:"diagram,omitempty"` // PNG
	Nodes     int                `json:"nodes"`
}

func normalName(n [3]int) string {
	for name, v := range faceNameToNormal {
		if v == n {
			return name
		}
	}
	return ""
}

func runStamp(req stampRequest) (stampResult, error) {
	if err := validateStampRequest(req); err != nil {
		return stampResult{}, err
	}
	v := volume{req.Size[0], req.Size[1], req.Size[2], req.Voxels}
	faces := solidShell(v)
	if len(faces) == 0 {
		return stampResult{Feasible: false, Error: "RAW 中没有非零实心格"}, nil
	}
	if len(faces) > maxStampFaces {
		return stampResult{}, fmt.Errorf("外露格面 %d 个，超过上限 %d", len(faces), maxStampFaces)
	}
	topo := buildTopology(v, faces)
	preps, err := preparePieces(req.Groups)
	if err != nil {
		return stampResult{}, err
	}
	// 每组第一件必须是原片，其余为备片；统计备片总数。
	spareCount := 0
	for _, g := range req.Groups {
		if g.Pieces[0].Spare {
			return stampResult{}, fmt.Errorf("组 %s 的第一件必须是原片（spare 省略或为 false）", g.ID)
		}
		for _, p := range g.Pieces[1:] {
			if !p.Spare {
				return stampResult{}, fmt.Errorf("组 %s 的备片 %s 需标记 spare 为 true", g.ID, p.ID)
			}
			spareCount++
		}
	}
	if spareCount > maxStampSpares {
		return stampResult{}, fmt.Errorf("备片 %d 件，超过上限 %d", spareCount, maxStampSpares)
	}
	// 每组纸格面积必须一致，否则无法同组互换；同时总面积必须恰好等于外露面数。
	groupArea := 0
	for _, g := range req.Groups {
		area := len(g.Pieces[0].Cells)
		groupArea += area
		for _, p := range g.Pieces {
			if len(p.Cells) != area {
				return stampResult{}, fmt.Errorf("组 %s 内裁片 %s 纸格数与原片不一致", g.ID, p.ID)
			}
		}
	}
	if groupArea != len(faces) {
		return stampResult{Feasible: false, FaceCount: len(faces),
			Error: fmt.Sprintf("裁片总面积 %d 格与外露格面 %d 个不相等，无法恰好贴满", groupArea, len(faces))}, nil
	}
	if err := resolveAnchors(preps, topo); err != nil {
		return stampResult{}, err
	}

	// 逐件枚举合法贴法并按组归并。
	groupChoices := make([][]groupChoice, 0, len(req.Groups))
	choiceByGroup := map[string][]groupChoice{}
	totalPlacements := 0
	for _, g := range req.Groups {
		var choices []groupChoice
		for _, p := range g.Pieces {
			prep := findPrep(preps, p.ID)
			pls := enumeratePlacements(prep, topo)
			totalPlacements += len(pls)
			if totalPlacements > maxPlacements {
				return stampResult{}, fmt.Errorf("合法贴法组合过多（超过 %d 种），请缩小裁片或体素", maxPlacements)
			}
			for _, pl := range pls {
				choices = append(choices, groupChoice{
					groupID:   g.ID,
					pieceID:   p.ID,
					spare:     p.Spare,
					placement: pl,
				})
			}
		}
		if len(choices) == 0 {
			return stampResult{Feasible: false, FaceCount: len(faces), Error: fmt.Sprintf("组 %s 没有任何合法贴法", g.ID)}, nil
		}
		choiceByGroup[g.ID] = choices
	}
	for _, g := range req.Groups {
		groupChoices = append(groupChoices, choiceByGroup[g.ID])
	}

	best, ok, nodes := solveExact(groupChoices, len(faces), solverNodeLimit)
	if !ok {
		msg := "没有合格装法：外露格面无法被裁片恰好各贴一次"
		if nodes > solverNodeLimit {
			msg = "搜索达到节点上限仍未找全，请缩小问题规模"
		}
		return stampResult{Feasible: false, FaceCount: len(faces), Nodes: nodes, Error: msg}, nil
	}

	// 组装结果。
	sort.SliceStable(best, func(i, j int) bool { return best[i].groupID < best[j].groupID })
	res := stampResult{
		Feasible:  true,
		FaceCount: len(faces),
		Nodes:     nodes,
	}
	colorOf := map[string]int{}
	for gi, ch := range best {
		colorOf[ch.groupID] = gi
		pr := stampPieceResult{Group: ch.groupID, Piece: ch.pieceID, Spare: ch.spare}
		if ch.spare {
			res.SpareUsed++
			res.Spares = append(res.Spares, ch.groupID+"/"+ch.pieceID)
		}
		for i, c := range ch.placement.cells {
			fi := ch.placement.faceIDs[i]
			f := faces[fi]
			pr.Cells = append(pr.Cells, stampCellResult{
				Cell: c.ID,
				V:    f.v,
				Face: normalName(f.n),
			})
		}
		res.Placement = append(res.Placement, pr)
	}
	diagram, err := renderAssembly(v, faces, best, colorOf)
	if err != nil {
		return res, err
	}
	res.Diagram = diagram
	return res, nil
}

func findPrep(preps []*preparedPiece, pieceID string) *preparedPiece {
	for _, p := range preps {
		if p.piece.ID == pieceID {
			return p
		}
	}
	return nil
}

func validateStampRequest(req stampRequest) error {
	for _, n := range req.Size {
		if n < 1 || n > 80 {
			return fmt.Errorf("体素尺寸每轴需为 1–80")
		}
	}
	if len(req.Voxels) != req.Size[0]*req.Size[1]*req.Size[2] {
		return fmt.Errorf("体素长度与尺寸不一致")
	}
	if len(req.Groups) == 0 {
		return fmt.Errorf("至少需要一组裁片")
	}
	pieceIDs := map[string]bool{}
	for _, g := range req.Groups {
		for _, p := range g.Pieces {
			if pieceIDs[p.ID] {
				return fmt.Errorf("裁片 id 重复：%s", p.ID)
			}
			pieceIDs[p.ID] = true
		}
	}
	return nil
}
