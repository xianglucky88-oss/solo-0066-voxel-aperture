package workbench

// stamp_demo.go 贴装核验演示数据：2×2×1 实心方块，共 16 个外露格面。
//
// 拼法（6 组恰好覆盖 16 面）：
//   - Gtop / Gbot：4 格平面片（全 flat），分别铺满 +Z、-Z 的 2×2 共面区；
//   - Gside1..Gside4：2 格直角条带（outer），包住方块的 4 条竖直凸棱。
//
// Gbot 原片把折法误标成 inner（凹棱），而矩形方块没有凹棱，原片无任何合法贴法；
// Gbot 备片改回 flat 可铺满底面。故最优解恰好换 1 片。

func stampDemo() stampRequest {
	voxels := make([]byte, 4)
	for i := range voxels {
		voxels[i] = 1
	}
	sheet := func(pid string, spare bool, prefix, fold string) stampPiece {
		c := func(n string, x, y int) stampCell {
			return stampCell{ID: prefix + n, P: [2]int{x, y}}
		}
		e := func(a, b string) stampEdge {
			return stampEdge{A: prefix + a, B: prefix + b, Fold: fold}
		}
		return stampPiece{
			ID:    pid,
			Spare: spare,
			Cells: []stampCell{c("1", 0, 0), c("2", 1, 0), c("3", 0, 1), c("4", 1, 1)},
			Edges: []stampEdge{e("1", "2"), e("1", "3"), e("2", "4"), e("3", "4")},
		}
	}
	strip := func(pid string, spare bool, prefix string) stampPiece {
		return stampPiece{
			ID:    pid,
			Spare: spare,
			Cells: []stampCell{
				{ID: prefix + "1", P: [2]int{0, 0}},
				{ID: prefix + "2", P: [2]int{1, 0}},
			},
			Edges: []stampEdge{{A: prefix + "1", B: prefix + "2", Fold: "outer"}},
		}
	}
	groups := []stampGroup{
		{ID: "Gtop", Pieces: []stampPiece{sheet("Gtop-原片", false, "t", "flat")}},
		{
			ID: "Gbot",
			Pieces: []stampPiece{
				sheet("Gbot-原片", false, "bo", "inner"), // 折向错误
				sheet("Gbot-备片", true, "bs", "flat"),
			},
		},
		{ID: "Gside1", Pieces: []stampPiece{strip("Gside1-原片", false, "s1")}},
		{ID: "Gside2", Pieces: []stampPiece{strip("Gside2-原片", false, "s2")}},
		{ID: "Gside3", Pieces: []stampPiece{strip("Gside3-原片", false, "s3")}},
		{ID: "Gside4", Pieces: []stampPiece{strip("Gside4-原片", false, "s4")}},
	}
	return stampRequest{
		Size:   [3]int{2, 2, 1},
		Voxels: voxels,
		Groups: groups,
	}
}
