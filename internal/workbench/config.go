package workbench

import "fmt"

func validate(r request) error {
	for _, n := range r.Size {
		if n < 2 || n > 80 {
			return fmt.Errorf("体素尺寸每轴需为 2–80")
		}
	}
	if len(r.Voxels) != r.Size[0]*r.Size[1]*r.Size[2] {
		return fmt.Errorf("体素长度与尺寸不一致")
	}
	if (r.Mode != "composite" && r.Mode != "max") || r.Yaw < -360 || r.Yaw > 360 || r.Pitch < -85 || r.Pitch > 85 || r.Clip < .05 || r.Clip > 1 || r.Density < .1 || r.Density > 30 || r.Resolution < 32 || r.Resolution > 320 {
		return fmt.Errorf("投影参数超出范围")
	}
	for _, p := range r.Probe {
		if p < 0 || p > 1 {
			return fmt.Errorf("探针像素坐标必须归一化")
		}
	}
	if err := validatePalette(r.Palette); err != nil {
		return err
	}
	if r.Ballast != nil {
		return validateBallast(r.Ballast)
	}
	return nil
}
