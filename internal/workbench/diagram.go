package workbench

import (
	"image"
	"image/color"
	"math"
	"sort"
)

// diagram.go 渲染贴装图：等轴测视角，按裁片组着色，外露格面画出棱线。

var groupPalette = [][3]float64{
	{0.95, 0.45, 0.38},
	{0.42, 0.72, 0.95},
	{0.55, 0.85, 0.45},
	{0.98, 0.78, 0.35},
	{0.75, 0.55, 0.95},
	{0.35, 0.85, 0.82},
	{0.95, 0.6, 0.78},
	{0.7, 0.75, 0.85},
	{0.9, 0.65, 0.4},
	{0.55, 0.9, 0.6},
	{0.6, 0.75, 1},
	{1, 0.6, 0.55},
}

type p2 struct{ x, y float64 }

func isoProject(p [3]int) p2 {
	// 经典等轴测：x 向右下，y 向左下，z 向上。
	return p2{
		x: float64(p[0]-p[1]) * 0.8660254,
		y: float64(p[0]+p[1])*0.5 - float64(p[2]),
	}
}

func shade(rgb [3]float64, n [3]int) [3]float64 {
	// 三个可见方向分别给不同亮度，增强立体感。
	k := 0.82
	switch {
	case n[2] > 0:
		k = 1.0
	case n[0] > 0:
		k = 0.72
	case n[1] > 0:
		k = 0.55
	default:
		k = 0.4
	}
	return [3]float64{rgb[0] * k, rgb[1] * k, rgb[2] * k}
}

type drawFace struct {
	pts   [4]p2
	depth float64
	fill  color.NRGBA
	edge  color.NRGBA
}

func renderAssembly(v volume, faces []face, choices []groupChoice, colorOf map[string]int) ([]byte, error) {
	// 建立面 -> 组的映射。
	owner := make(map[int]int, len(faces))
	for _, ch := range choices {
		base := colorOf[ch.groupID]
		for _, fi := range ch.placement.faceIDs {
			owner[fi] = base
		}
	}
	var drawables []drawFace
	for fi, f := range faces {
		group := owner[fi]
		rgb := groupPalette[group%len(groupPalette)]
		rgb = shade(rgb, f.n)
		pts := faceCorners(f)
		projected := [4]p2{}
		for i, c := range pts {
			projected[i] = isoProject(c)
		}
		// 深度：取面中心（体素中心沿法向偏移半格）。
		center := [3]int{2*f.v[0] + 1 + f.n[0], 2*f.v[1] + 1 + f.n[1], 2*f.v[2] + 1 + f.n[2]}
		drawables = append(drawables, drawFace{
			pts:   projected,
			depth: float64(center[0] + center[1] - center[2]),
			fill:  toColor(vec{rgb[0], rgb[1], rgb[2]}),
			edge:  color.NRGBA{R: 20, G: 26, B: 30, A: 255},
		})
	}
	// 画家算法：远的先画。深度小（更靠后）先画。
	sort.SliceStable(drawables, func(i, j int) bool { return drawables[i].depth < drawables[j].depth })

	// 计算包围盒并按 26 像素/单位缩放。
	const unit = 26.0
	minX, maxX, minY, maxY := math.Inf(1), math.Inf(-1), math.Inf(1), math.Inf(-1)
	for _, d := range drawables {
		for _, p := range d.pts {
			minX = math.Min(minX, p.x)
			maxX = math.Max(maxX, p.x)
			minY = math.Min(minY, p.y)
			maxY = math.Max(maxY, p.y)
		}
	}
	pad := 18
	w := int((maxX-minX)*unit) + pad*2
	h := int((maxY-minY)*unit) + pad*2
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	bg := color.NRGBA{R: 16, G: 25, B: 29, A: 255}
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetNRGBA(x, y, bg)
		}
	}
	transform := func(p p2) (float64, float64) {
		return (p.x-minX)*unit + float64(pad), (p.y-minY)*unit + float64(pad)
	}
	for _, d := range drawables {
		var poly [][2]float64
		for _, p := range d.pts {
			x, y := transform(p)
			poly = append(poly, [2]float64{x, y})
		}
		fillPolygon(img, poly, d.fill)
		strokePolygon(img, poly, d.edge)
	}
	return pngBytes(img)
}

func fillPolygon(img *image.NRGBA, poly [][2]float64, c color.NRGBA) {
	minY, maxY := poly[0][1], poly[0][1]
	for _, p := range poly {
		minY = math.Min(minY, p[1])
		maxY = math.Max(maxY, p[1])
	}
	for y := math.Floor(minY); y <= math.Ceil(maxY); y++ {
		var xs []float64
		for i := 0; i < len(poly); i++ {
			a, b := poly[i], poly[(i+1)%len(poly)]
			if (a[1] <= y && b[1] > y) || (b[1] <= y && a[1] > y) {
				t := (y - a[1]) / (b[1] - a[1])
				xs = append(xs, a[0]+t*(b[0]-a[0]))
			}
		}
		sort.Float64s(xs)
		for i := 0; i+1 < len(xs); i += 2 {
			for x := math.Ceil(xs[i] - 0.5); x <= math.Floor(xs[i+1]+0.5); x++ {
				if ix, iy := int(x), int(y); ix >= 0 && iy >= 0 && ix < img.Bounds().Dx() && iy < img.Bounds().Dy() {
					img.SetNRGBA(ix, iy, c)
				}
			}
		}
	}
}

func strokePolygon(img *image.NRGBA, poly [][2]float64, c color.NRGBA) {
	for i := 0; i < len(poly); i++ {
		a, b := poly[i], poly[(i+1)%len(poly)]
		drawLine(img, a[0], a[1], b[0], b[1], c)
	}
}

func drawLine(img *image.NRGBA, x0, y0, x1, y1 float64, c color.NRGBA) {
	// 超采样的简单 DDA，线宽约 1.4 像素。
	dx, dy := x1-x0, y1-y0
	steps := int(math.Max(math.Abs(dx), math.Abs(dy))) + 1
	for i := 0; i <= steps; i++ {
		t := float64(i) / float64(steps)
		x, y := x0+dx*t, y0+dy*t
		for ox := -0.5; ox <= 0.5; ox++ {
			for oy := -0.5; oy <= 0.5; oy++ {
				ix, iy := int(math.Round(x+ox)), int(math.Round(y+oy))
				if ix >= 0 && iy >= 0 && ix < img.Bounds().Dx() && iy < img.Bounds().Dy() {
					img.SetNRGBA(ix, iy, c)
				}
			}
		}
	}
}
