package workbench

import (
	"fmt"
	"math"
)

// Ballast describes the counterweight trim calibration that is checked on top
// of the regular volume rendering request. Coordinates use the same 0–1
// normalized units as the rest of the workbench.
type Ballast struct {
	Waterline   float64  `json:"waterline"`
	Tilt        float64  `json:"tilt"`
	Tolerance   float64  `json:"tolerance"`
	MinRighting float64  `json:"minRighting"`
	Slots       []Slot   `json:"slots"`
	Weights     []Weight `json:"weights"`
}

// Slot is a candidate pocket inside the material.
type Slot struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
	Z float64 `json:"z"`
}

// Weight is a single counterweight with an explicit mass.
type Weight struct {
	Mass float64 `json:"mass"`
}

// maxSlots and maxWeights cap the two dimensions of the selection problem.
const (
	maxSlots   = 10
	maxWeights = 10
)

func validateBallast(b *Ballast) error {
	if math.IsNaN(b.Waterline) || b.Waterline < 0 || b.Waterline > 1 {
		return fmt.Errorf("浮动校样：目标 Z 水线须归一化于 0–1")
	}
	if math.IsNaN(b.Tilt) || !(b.Tilt > 0 && b.Tilt < 90) {
		return fmt.Errorf("浮动校样：侧倾角须大于 0° 且小于 90°")
	}
	if math.IsNaN(b.Tolerance) || b.Tolerance <= 0 || b.Tolerance > 2 {
		return fmt.Errorf("浮动校样：平衡容差须为 (0, 2] 内的正数")
	}
	if math.IsNaN(b.MinRighting) || math.IsInf(b.MinRighting, 0) || b.MinRighting <= 0 {
		return fmt.Errorf("浮动校样：最小回正力矩须为正的有限数")
	}
	if len(b.Slots) == 0 || len(b.Slots) > maxSlots {
		return fmt.Errorf("浮动校样：配重槽需 1–%d 个", maxSlots)
	}
	if len(b.Weights) == 0 || len(b.Weights) > maxWeights {
		return fmt.Errorf("浮动校样：配重需 1–%d 件", maxWeights)
	}
	for i, s := range b.Slots {
		if !unit(s.X) || !unit(s.Y) || !unit(s.Z) {
			return fmt.Errorf("浮动校样：槽位 %d 坐标须归一化于 0–1", i+1)
		}
	}
	for i, w := range b.Weights {
		if math.IsNaN(w.Mass) || math.IsInf(w.Mass, 0) || w.Mass <= 0 {
			return fmt.Errorf("浮动校样：配重 %d 质量须为正的有限数", i+1)
		}
	}
	return nil
}

func unit(x float64) bool { return !math.IsNaN(x) && x >= 0 && x <= 1 }

// slotsInMaterial reports the first slot that does not land on a solid voxel.
func slotsInMaterial(b *Ballast, v volume) (int, bool) {
	for i, s := range b.Slots {
		x := min(v.x-1, int(math.Floor(s.X*float64(v.x))))
		y := min(v.y-1, int(math.Floor(s.Y*float64(v.y))))
		z := min(v.z-1, int(math.Floor(s.Z*float64(v.z))))
		x = max(0, x)
		y = max(0, y)
		z = max(0, z)
		if v.data[(z*v.y+y)*v.x+x] == 0 {
			return i, false
		}
	}
	return 0, true
}
