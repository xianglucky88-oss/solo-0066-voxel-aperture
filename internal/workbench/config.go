package workbench

import "fmt"

func validateSize(size [3]int, voxels []byte) error {
	for _, n := range size {
		if n < 2 || n > 80 {
			return fmt.Errorf("体素尺寸每轴需为 2–80")
		}
	}
	if len(voxels) != size[0]*size[1]*size[2] {
		return fmt.Errorf("体素长度与尺寸不一致")
	}
	return nil
}

func validateRender(r request) error {
	if (r.Mode != "composite" && r.Mode != "max") || r.Yaw < -360 || r.Yaw > 360 || r.Pitch < -85 || r.Pitch > 85 || r.Clip < .05 || r.Clip > 1 || r.Density < .1 || r.Density > 30 || r.Resolution < 32 || r.Resolution > 320 {
		return fmt.Errorf("投影参数超出范围")
	}
	for _, p := range r.Probe {
		if p < 0 || p > 1 {
			return fmt.Errorf("探针像素坐标必须归一化")
		}
	}
	return validatePalette(r.Palette)
}

func validate(r request) error {
	if err := validateSize(r.Size, r.Voxels); err != nil {
		return err
	}
	if err := validateRender(r); err != nil {
		return err
	}
	if r.Cleanup != nil {
		// A run request may carry a cleanup spec; reject malformed frames even
		// though only sample loading uses them, so an invalid spec never lands.
		if err := validateFrames(r.Cleanup.Frames, r.Clip); err != nil {
			return err
		}
	}
	return nil
}
