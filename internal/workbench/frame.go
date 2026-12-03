package workbench

import (
	"fmt"
	"math"
)

// routeCamera 是水平 90° 的方形透视相机，近裁面位于球心前方一个半径处。
type routeCamera struct {
	origin         vec
	right, up, fwd vec
	near           float64
}

// shortestArcFrame 返回 forward 固定为 newFwd 时，相对旧姿态（oldUp, oldFwd）
// 转动角度最小的新 up。做法是把旧 up 施加「oldFwd→newFwd」的最短旋转：
// 旋转轴为两前向单位向量的叉积，旋转角即其夹角，这是能把 oldFwd 带到 newFwd
// 的最小三维旋转（绕其它轴或反向旋转角度都更大）。
func shortestArcFrame(oldUp, oldFwd, newFwd vec) vec {
	of, nf := oldFwd.unit(), newFwd.unit()
	cosA := clamp01(of.dot(nf))
	axis := of.cross(nf)
	sinA := axis.norm()
	if sinA < eps {
		// 两前向几乎平行：无需旋转，仅做正交化。
		return oldUp.minus(nf.scale(oldUp.dot(nf))).unit()
	}
	axis = axis.scale(1 / sinA)
	c, s := cosA, sinA
	rot := func(v vec) vec {
		return v.scale(c).
			plus(axis.cross(v).scale(s)).
			plus(axis.scale(axis.dot(v) * (1 - c)))
	}
	up := rot(oldUp)
	// 正交化消除累积浮点误差。
	return up.minus(nf.scale(up.dot(nf))).unit()
}

func initialUp(fwd vec) vec {
	prefer := vec{0, 0, 1} // 画面上方尽量朝 +Z
	if math.Abs(fwd.dot(prefer)) > 1-eps {
		prefer = vec{0, 1, 0} // 首边平行 Z 时改用 +Y
	}
	up := prefer.minus(fwd.scale(prefer.dot(fwd))).unit()
	return up
}

// frameAtMileage 按累计里程定位球心与前向，并复现最小转角姿态链。
func frameAtMileage(r routeResult, mileage float64) (routeCamera, vec, vec, error) {
	if len(r.Segments) == 0 {
		return routeCamera{}, vec{}, vec{}, fmt.Errorf("没有可行路线")
	}
	total := r.Length
	if mileage < 0 || mileage > total+eps {
		return routeCamera{}, vec{}, vec{}, fmt.Errorf("里程需在 [0,%.6f] 内", total)
	}
	mileage = clamp01(mileage/total) * total

	up := initialUp(asVec(r.Segments[0].End).minus(asVec(r.Segments[0].Start)).unit())
	var fwd, position vec
	prevFwd := asVec(r.Segments[0].End).minus(asVec(r.Segments[0].Start)).unit()
	for k, seg := range r.Segments {
		dir := asVec(seg.End).minus(asVec(seg.Start)).unit()
		if k > 0 {
			up = shortestArcFrame(up, prevFwd, dir)
			prevFwd = dir
		}
		if mileage >= seg.StartMileage-eps && mileage <= seg.StartMileage+seg.Length+eps {
			fwd = dir
			span := seg.Length
			local := clamp01((mileage - seg.StartMileage) / span)
			position = asVec(seg.Start).plus(dir.scale(local * span))
			if k == len(r.Segments)-1 && math.Abs(mileage-total) <= eps {
				// 出口沿用末边方向。
				position = asVec(seg.End)
			}
		}
	}
	right := fwd.cross(up).unit()
	cam := routeCamera{
		origin: position,
		right:  right,
		up:     right.cross(fwd).unit(),
		fwd:    fwd,
		near:   r.Radius,
	}
	return cam, position, fwd, nil
}

// through 按 90° 水平视场（方形，垂直同为 90°）生成像素中心射线；
// 射线原点为球心，方向归一化，参数 t 即沿射线的真实距离。
func (c routeCamera) through(u, v float64) ray {
	dir := c.fwd.plus(c.right.scale((u - .5) * 2)).plus(c.up.scale((.5 - v) * 2))
	return ray{c.origin, dir.unit()}
}

// clippedRange 返回相对球心的、经过近裁（t≥near）的射线参数区间，
// 使其与 Z 裁切体盒保持正长度交段；无正长度交段时返回 false。
func (c routeCamera) clippedRange(r ray, clip float64) (float64, float64, bool) {
	start, end := r.inside(clip)
	start = max(start, c.near)
	if end <= start+eps {
		return 0, 0, false
	}
	return start, end, true
}

func shadeProbe(v volume, r ray, req routeRequest, start, end float64) vec {
	if req.Mode == "max" {
		peak := -1.0
		marchRange(v, r, start, end, func(_, scalar, _ float64) bool {
			peak = max(peak, scalar)
			return true
		})
		if peak < 0 {
			return background
		}
		return vec{peak, peak, peak}
	}
	total := vec{}
	through := 1.0
	marchRange(v, r, start, end, func(_, scalar, dt float64) bool {
		rgb, opacity := material(req.Palette, scalar)
		alpha := 1 - math.Exp(-req.Density*opacity*dt)
		total = total.plus(rgb.scale(through * alpha))
		through *= 1 - alpha
		return through > .004
	})
	return total.plus(background.scale(through))
}

func renderProbe(v volume, cam routeCamera, req routeRequest) ([]byte, error) {
	n := req.Resolution
	img := newNRGBACanvas(n)
	for y := 0; y < n; y++ {
		for x := 0; x < n; x++ {
			ray := cam.through((float64(x)+.5)/float64(n), (float64(y)+.5)/float64(n))
			start, end, ok := cam.clippedRange(ray, req.Clip)
			if !ok {
				img.set(x, y, toColor(background))
				continue
			}
			img.set(x, y, toColor(shadeProbe(v, ray, req, start, end)))
		}
	}
	return img.png()
}
