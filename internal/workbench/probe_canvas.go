package workbench

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"math"
)

// marchRange 在显式参数区间 [start,end] 内按中点取样，保证浏览与拾取一致。
func marchRange(v volume, r ray, start, end float64, consume func(float64, float64, float64) bool) {
	if end <= start {
		return
	}
	count := int(math.Ceil((end - start) / v.step()))
	if count < 1 {
		count = 1
	}
	dt := (end - start) / float64(count)
	for i := 0; i < count; i++ {
		t := start + (float64(i)+.5)*dt
		if !consume(t, v.interpolate(r.origin.plus(r.dir.scale(t))), dt) {
			break
		}
	}
}

type nrgbaCanvas struct {
	n   int
	img *image.NRGBA
}

func newNRGBACanvas(n int) nrgbaCanvas {
	return nrgbaCanvas{n, image.NewNRGBA(image.Rect(0, 0, n, n))}
}

func (c nrgbaCanvas) set(x, y int, col color.NRGBA) { c.img.SetNRGBA(x, y, col) }

func (c nrgbaCanvas) png() ([]byte, error) {
	var out bytes.Buffer
	if err := png.Encode(&out, c.img); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

// buildFrame 复现某里程的相机、画面与（可选）拾取剖面，确保同输入同输出。
func buildFrame(req frameRequest, plan routeResult) (frameResult, error) {
	if !plan.Feasible {
		return frameResult{}, errRouteInfeasible
	}
	mileage := req.Mileage
	if mileage < 0 {
		mileage = 0
	}
	if mileage > plan.Length {
		mileage = plan.Length
	}
	cam, position, fwd, err := frameAtMileage(plan, mileage)
	if err != nil {
		return frameResult{}, err
	}
	v := volume{req.Size[0], req.Size[1], req.Size[2], req.Voxels}
	pngBytes, err := renderProbe(v, cam, req.routeRequest)
	if err != nil {
		return frameResult{}, err
	}

	out := frameResult{
		Render:   pngBytes,
		Mileage:  mileage,
		Position: asPoint(position),
		Forward:  asPoint(fwd),
		Up:       asPoint(cam.up),
		Near:     cam.near,
	}

	if req.Pixel != nil {
		n := req.Resolution
		px, py := (*req.Pixel)[0], (*req.Pixel)[1]
		if px < 0 || px >= n || py < 0 || py >= n {
			return frameResult{}, errPixelRange
		}
		// 与渲染共享同一相机与裁切，取该像素中心射线的中点取样。
		ray := cam.through((float64(px)+.5)/float64(n), (float64(py)+.5)/float64(n))
		start, end, ok := cam.clippedRange(ray, req.Clip)
		out.Picked = ok
		if ok {
			out.Range = [2]float64{start, end}
			marchRange(v, ray, start, end, func(t, scalar, _ float64) bool {
				out.Samples = append(out.Samples, Sample{t, scalar})
				return true
			})
		}
	}
	return out, nil
}
