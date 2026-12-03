package workbench

import (
	"bytes"
	"testing"
)

func vol(sx, sy, sz int, data ...byte) volume {
	if len(data) == 0 {
		data = make([]byte, sx*sy*sz)
		for i := range data {
			data[i] = 1
		}
	}
	return volume{sx, sy, sz, data}
}

func TestShellSingleVoxel(t *testing.T) {
	v := vol(1, 1, 1)
	faces := solidShell(v)
	if len(faces) != 6 {
		t.Fatalf("单格应有 6 个外露面，得到 %d", len(faces))
	}
	topo := buildTopology(v, faces)
	// 单格全是凸棱：凹棱（inner）与共面（flat）都不存在。
	for i := range faces {
		count := 0
		for e := 0; e < 4; e++ {
			if topo.neighbor(i, e, foldOuter) >= 0 {
				count++
			}
			if topo.neighbor(i, e, foldFlat) >= 0 {
				t.Fatal("单格不存在共面邻接")
			}
			if topo.neighbor(i, e, foldInner) >= 0 {
				t.Fatal("单格不存在凹棱")
			}
		}
		if count != 4 {
			t.Fatalf("面 %d 应有 4 个凸棱邻接，得到 %d", i, count)
		}
	}
}

func TestShellFlatAndFlood(t *testing.T) {
	// 1×1×2 立柱：两个 +X 面共面相邻（flat），共 10 个外露面。
	v := vol(1, 2, 1)
	faces := solidShell(v)
	if len(faces) != 10 {
		t.Fatalf("立柱外露面 %d", len(faces))
	}
	topo := buildTopology(v, faces)
	flatPairs := 0
	for i := range faces {
		for e := 0; e < 4; e++ {
			if topo.neighbor(i, e, foldFlat) >= 0 {
				flatPairs++
			}
		}
	}
	// +X 与 -X 两个面各有 2 条棱与邻格共面；每个邻接从两侧各计数一次 => 8。
	if flatPairs != 8 {
		t.Fatalf("共面邻接（有向）应为 8 处，得到 %d", flatPairs)
	}

	// 3×3×3 挖空中心：中心格为空但不与外界连通，不计入外壳。
	data := make([]byte, 27)
	for i := range data {
		data[i] = 1
	}
	data[(1*3+1)*3+1] = 0
	hollow := volume{3, 3, 3, data}
	hf := solidShell(hollow)
	if len(hf) != 54 {
		t.Fatalf("封闭空腔实体应仍为 54 个外露面，得到 %d", len(hf))
	}
}

func TestConvexVsConcave(t *testing.T) {
	// L 形两格：体素 (0,0,0) 与 (1,1,0) 对角相接，共享棱处出现凹棱。
	data := make([]byte, 4)
	data[0] = 1
	data[3] = 1 // (1,1,0)
	v := volume{2, 2, 1, data}
	faces := solidShell(v)
	topo := buildTopology(v, faces)
	inner, outer := 0, 0
	for i := range faces {
		for e := 0; e < 4; e++ {
			if topo.neighbor(i, e, foldInner) >= 0 {
				inner++
			}
			if topo.neighbor(i, e, foldOuter) >= 0 {
				outer++
			}
		}
	}
	if inner == 0 {
		t.Fatal("L 形对角棱应产生凹棱（inner）邻接")
	}
	if outer == 0 {
		t.Fatal("L 形仍应存在凸棱（outer）邻接")
	}
}

func TestDemoSolvesWithOneSpare(t *testing.T) {
	res, err := runStamp(stampDemo())
	if err != nil {
		t.Fatal(err)
	}
	if !res.Feasible {
		t.Fatalf("演示应有解：%s", res.Error)
	}
	if res.FaceCount != 16 {
		t.Fatalf("2×2×1 方块外露面应为 16，得到 %d", res.FaceCount)
	}
	if res.SpareUsed != 1 {
		t.Fatalf("最优解应换 1 片，得到 %d", res.SpareUsed)
	}
	if len(res.Spares) != 1 || res.Spares[0] != "Gbot/Gbot-备片" {
		t.Fatalf("换片标记错误：%v", res.Spares)
	}
	if len(res.Placement) != 6 {
		t.Fatalf("应选中 6 件，得到 %d", len(res.Placement))
	}
	// 每个纸格都有贴位，且贴位汇总恰好覆盖 10 个面。
	seen := map[[3]int]map[string]bool{}
	cells := 0
	for _, pr := range res.Placement {
		for _, c := range pr.Cells {
			cells++
			if seen[c.V] == nil {
				seen[c.V] = map[string]bool{}
			}
			if seen[c.V][c.Face] {
				t.Fatalf("面被重复贴装：%v %s", c.V, c.Face)
			}
			seen[c.V][c.Face] = true
		}
	}
	if cells != 16 {
		t.Fatalf("纸格贴位总数应为 16，得到 %d", cells)
	}
	if !bytes.HasPrefix(res.Diagram, []byte{137, 80, 78, 71}) {
		t.Fatal("贴装图应为 PNG")
	}
}

func TestNoSolution(t *testing.T) {
	req := stampDemo()
	// Gside1 是仅含一件的组，把它的外折改成内折；方块没有凹棱，该组再无合法贴法。
	for i := range req.Groups[2].Pieces[0].Edges {
		req.Groups[2].Pieces[0].Edges[i].Fold = "inner"
	}
	res, err := runStamp(req)
	if err != nil {
		t.Fatal(err)
	}
	if res.Feasible {
		t.Fatal("应无解")
	}
	if res.Error == "" {
		t.Fatal("无解时应给出提示")
	}
}

func TestExactCoverNoSolution(t *testing.T) {
	// 单格 6 面、6 个单格组、总面积相等，每组单独都有合法贴法；
	// 但 G1 与 G2 都被锚定到同一个 +x 面，精确覆盖必然冲突 => 无解。
	anchored := func(gid string) stampGroup {
		return stampGroup{
			ID: gid,
			Pieces: []stampPiece{{
				ID: "P" + gid,
				Cells: []stampCell{{
					ID:   "c" + gid,
					P:    [2]int{0, 0},
					At:   ptr3(0, 0, 0),
					Face: "+x",
				}},
			}},
		}
	}
	groups := []stampGroup{anchored("G1"), anchored("G2")}
	for i := 3; i <= 6; i++ {
		gid := string(rune('A' + i))
		groups = append(groups, stampGroup{
			ID: gid,
			Pieces: []stampPiece{{
				ID:    "P" + gid,
				Cells: []stampCell{{ID: "c" + gid, P: [2]int{0, 0}}},
			}},
		})
	}
	req := stampRequest{Size: [3]int{1, 1, 1}, Voxels: []byte{1}, Groups: groups}
	res, err := runStamp(req)
	if err != nil {
		t.Fatal(err)
	}
	if res.Feasible {
		t.Fatal("两个锚点争夺同一面，应无精确覆盖解")
	}
	if res.FaceCount != 6 {
		t.Fatalf("面数应为 6，得到 %d", res.FaceCount)
	}
}

func TestAnchorEnforced(t *testing.T) {
	// 单格实体有 6 个面：6 个单格组，其中 G1 锚定 +X 面。
	groups := make([]stampGroup, 0, 6)
	groups = append(groups, stampGroup{
		ID: "G1",
		Pieces: []stampPiece{{
			ID: "P1",
			Cells: []stampCell{{
				ID:   "c",
				P:    [2]int{0, 0},
				At:   ptr3(0, 0, 0),
				Face: "+x",
			}},
		}},
	})
	for i := 2; i <= 6; i++ {
		id := string(rune('A' + i - 2))
		groups = append(groups, stampGroup{
			ID: id,
			Pieces: []stampPiece{{
				ID:    "P" + id,
				Cells: []stampCell{{ID: "s" + id, P: [2]int{0, 0}}},
			}},
		})
	}
	req := stampRequest{Size: [3]int{1, 1, 1}, Voxels: []byte{1}, Groups: groups}
	res, err := runStamp(req)
	if err != nil {
		t.Fatal(err)
	}
	if !res.Feasible || len(res.Placement) != 6 {
		t.Fatalf("锚点贴装失败：%+v %s", res, res.Error)
	}
	var anchored stampCellResult
	for _, pr := range res.Placement {
		if pr.Group == "G1" {
			anchored = pr.Cells[0]
		}
	}
	if anchored.Face != "+x" || anchored.V != [3]int{0, 0, 0} {
		t.Fatalf("锚点未落实：%+v", anchored)
	}

	// 锚到不存在的面（越界体素）应报校验错误。
	bad := req
	bad.Groups[0].Pieces[0].Cells[0].At = ptr3(5, 0, 0)
	if _, err := runStamp(bad); err == nil {
		t.Fatal("无效锚点应被拒绝")
	}
}

func ptr3(x, y, z int) *[3]int {
	p := [3]int{x, y, z}
	return &p
}

func TestDisconnectedPieceRejected(t *testing.T) {
	req := stampRequest{
		Size:   [3]int{1, 1, 1},
		Voxels: []byte{1},
		Groups: []stampGroup{{
			ID: "G",
			Pieces: []stampPiece{{
				ID: "P",
				Cells: []stampCell{
					{ID: "c1", P: [2]int{0, 0}},
					{ID: "c2", P: [2]int{2, 0}},
				},
				Edges: nil,
			}},
		}},
	}
	if _, err := runStamp(req); err == nil {
		t.Fatal("不连通裁片应被拒绝")
	}
}

func TestInnerFoldOnConcaveShape(t *testing.T) {
	// L 形对角两格，含一条凹棱。一条 inner 折的两格条带只能沿凹棱贴合。
	data := make([]byte, 4)
	data[0] = 1
	data[3] = 1
	v := volume{2, 2, 1, data}
	faces := solidShell(v)
	topo := buildTopology(v, faces)

	strip := func(fold string) *preparedPiece {
		g := []stampGroup{{
			ID: "G",
			Pieces: []stampPiece{{
				ID:    "P",
				Cells: []stampCell{{ID: "c1", P: [2]int{0, 0}}, {ID: "c2", P: [2]int{1, 0}}},
				Edges: []stampEdge{{A: "c1", B: "c2", Fold: fold}},
			}},
		}}
		preps, err := preparePieces(g)
		if err != nil {
			t.Fatal(err)
		}
		return preps[0]
	}
	innerPlacements := enumeratePlacements(strip("inner"), topo)
	if len(innerPlacements) == 0 {
		t.Fatal("凹棱上应存在 inner 折的合法贴法")
	}
	for _, pl := range innerPlacements {
		f0, f1 := faces[pl.faceIDs[0]], faces[pl.faceIDs[1]]
		if f0.n == f1.n {
			t.Fatal("inner 折必须落在两个不同朝向的面")
		}
	}
	// 对照：同样的条带用 outer 折，凹棱位置不可贴，但凸棱仍可贴，故贴法数应不同。
	outerPlacements := enumeratePlacements(strip("outer"), topo)
	if len(outerPlacements) == len(innerPlacements) {
		t.Fatalf("inner 与 outer 贴法集合应不同，均为 %d", len(outerPlacements))
	}
}

func TestFoldStringValidation(t *testing.T) {
	if _, err := parseFold("flat"); err != nil {
		t.Fatal(err)
	}
	if _, err := parseFold("weird"); err == nil {
		t.Fatal("非法折法字符串应报错")
	}
}

func TestCyclePieceGlobalConsistency(t *testing.T) {
	// 2×2 平面片（共边图含环），四条共边全为平直折。
	sheet := stampPiece{
		ID: "S",
		Cells: []stampCell{
			{ID: "1", P: [2]int{0, 0}}, {ID: "2", P: [2]int{1, 0}},
			{ID: "3", P: [2]int{0, 1}}, {ID: "4", P: [2]int{1, 1}},
		},
		Edges: []stampEdge{
			{A: "1", B: "2", Fold: "flat"}, {A: "1", B: "3", Fold: "flat"},
			{A: "2", B: "4", Fold: "flat"}, {A: "3", B: "4", Fold: "flat"},
		},
	}
	preps, err := preparePieces([]stampGroup{{ID: "G", Pieces: []stampPiece{sheet}}})
	if err != nil {
		t.Fatal(err)
	}

	// 单格立方体没有四个共面相邻面，平面片不应有任何合法贴法。
	cube := vol(1, 1, 1)
	if pls := enumeratePlacements(preps[0], buildTopology(cube, solidShell(cube))); len(pls) != 0 {
		t.Fatalf("单格上平面片应无贴法，得到 %d", len(pls))
	}

	// 2×2×1 方块的 +Z 面是 2×2 共面区，平面片应能贴（整体旋转/平移）。
	block := vol(2, 2, 1)
	blockFaces := solidShell(block)
	pls := enumeratePlacements(preps[0], buildTopology(block, blockFaces))
	if len(pls) == 0 {
		t.Fatal("2×2 共面区上平面片应有合法贴法")
	}
	for _, pl := range pls {
		ns := map[[3]int]bool{}
		for _, fi := range pl.faceIDs {
			ns[blockFaces[fi].n] = true
		}
		if len(ns) != 1 {
			t.Fatal("平直折平面片的所有格应朝向同一面")
		}
	}
}

func TestAreaMismatchRejected(t *testing.T) {
	// 单格 6 面，只给 5 个单格组，总面积不足，应在枚举前快速判定无解。
	req := stampRequest{
		Size:   [3]int{1, 1, 1},
		Voxels: []byte{1},
		Groups: make([]stampGroup, 5),
	}
	for i := range req.Groups {
		req.Groups[i] = stampGroup{
			ID: string(rune('A' + i)),
			Pieces: []stampPiece{{
				ID:    "P" + string(rune('A'+i)),
				Cells: []stampCell{{ID: "c", P: [2]int{0, 0}}},
			}},
		}
	}
	res, err := runStamp(req)
	if err != nil {
		t.Fatal(err)
	}
	if res.Feasible || res.Nodes != 0 {
		t.Fatalf("面积不足应快速无解，得到 %+v", res)
	}
}
