package workbench

import "fmt"

type Stop struct {
	Value   float64    `json:"value"`
	Color   [3]float64 `json:"color"`
	Opacity float64    `json:"opacity"`
}

func validatePalette(stops []Stop) error {
	if len(stops) < 2 || len(stops) > 8 || stops[0].Value != 0 || stops[len(stops)-1].Value != 1 {
		return fmt.Errorf("传递函数需要 2–8 个节点，端点为 0 和 1")
	}
	last := -1.0
	for _, s := range stops {
		if s.Value <= last || s.Opacity < 0 || s.Opacity > 1 {
			return fmt.Errorf("传递函数节点应递增，透明度在 0–1")
		}
		last = s.Value
		for _, c := range s.Color {
			if c < 0 || c > 1 {
				return fmt.Errorf("传递函数颜色须归一化")
			}
		}
	}
	return nil
}
