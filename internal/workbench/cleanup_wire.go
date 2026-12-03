package workbench

import (
	"errors"
	"fmt"
	"strings"
)

var (
	errNoSample     = errors.New("尚无当前样品，请先载入")
	errNoHistory    = errors.New("没有可用的历史记录")
	errStalePreview = errors.New("预览已失效，请重新预览后再确认")
	errNoCandidates = errors.New("没有候选材料格，未记录历史")
)

// viewSettings are the render parameters kept with the sample. They never
// affect history; they only decide how the current body is projected.
type viewSettings struct {
	Palette    []Stop     `json:"palette"`
	Mode       string     `json:"mode"`
	Yaw        float64    `json:"yaw"`
	Pitch      float64    `json:"pitch"`
	Clip       float64    `json:"clip"`
	Resolution int        `json:"resolution"`
	Density    float64    `json:"density"`
	Probe      [2]float64 `json:"probe"`
}

func (v viewSettings) request() request {
	return request{Palette: v.Palette, Mode: v.Mode, Yaw: v.Yaw, Pitch: v.Pitch, Clip: v.Clip, Resolution: v.Resolution, Density: v.Density, Probe: v.Probe}
}

func (r request) view() viewSettings {
	return viewSettings{r.Palette, r.Mode, r.Yaw, r.Pitch, r.Clip, r.Resolution, r.Density, r.Probe}
}

// editSpec carries exactly two orthographic frames, each with its own
// normalized selection box.
type editSpec struct {
	Frames []frameSpec `json:"frames"`
}

// selector fingerprints the exact preview inputs: the body content, its
// version, both frames (clips included) and both boxes. The digest ties the
// preview to specific voxels, so a reloaded or replaced body can never confirm
// a fingerprint drawn for different content, even at the same version number.
func selector(s sample, frames []frameSpec, clip float64) string {
	var out strings.Builder
	fmt.Fprintf(&out, "%s|%d|%g", s.digest(), s.version, clip)
	for _, f := range frames {
		fmt.Fprintf(&out, "|%g,%g,%g,%g,%g,%g,%g", f.Yaw, f.Pitch, f.Bounds[0], f.Bounds[1], f.Bounds[2], f.Bounds[3], frameClip(f, clip))
	}
	return out.String()
}

func candidateCount(mask []bool) int {
	n := 0
	for _, chosen := range mask {
		if chosen {
			n++
		}
	}
	return n
}
