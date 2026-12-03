package workbench

import (
	"fmt"
	"image"
	"math"
)

// frameSpec is one orthographic取景 plus the normalized image-plane box used
// to select material voxels. A frame's clip falls back to the request clip.
type frameSpec struct {
	Yaw    float64    `json:"yaw"`
	Pitch  float64    `json:"pitch"`
	Bounds [4]float64 `json:"bounds"`
	Clip   float64    `json:"clip"`
}

func frameClip(f frameSpec, fallback float64) float64 {
	if f.Clip == 0 {
		return fallback
	}
	return f.Clip
}

func validateFrames(frames []frameSpec, fallbackClip float64) error {
	if len(frames) != 2 {
		return fmt.Errorf("清理需要恰好两个独立取景")
	}
	for i, f := range frames {
		if f.Yaw < -360 || f.Yaw > 360 || f.Pitch < -85 || f.Pitch > 85 {
			return fmt.Errorf("取景 %d 的方位角或俯仰角超出范围", i+1)
		}
		if clip := frameClip(f, fallbackClip); clip < .05 || clip > 1 {
			return fmt.Errorf("取景 %d 的 Z 裁切需在 0.05–1", i+1)
		}
		for _, value := range f.Bounds {
			if value < 0 || value > 1 {
				return fmt.Errorf("取景 %d 的选框必须归一化到 0–1", i+1)
			}
		}
		x0, y0, x1, y1 := box(f)
		if x1-x0 <= 0 || y1-y0 <= 0 {
			return fmt.Errorf("取景 %d 的选框需覆盖非零面积", i+1)
		}
	}
	return nil
}

func box(f frameSpec) (float64, float64, float64, float64) {
	return math.Min(f.Bounds[0], f.Bounds[2]), math.Min(f.Bounds[1], f.Bounds[3]),
		math.Max(f.Bounds[0], f.Bounds[2]), math.Max(f.Bounds[1], f.Bounds[3])
}

// imageCoord maps a voxel center onto the normalized image plane of the
// camera. The mapping matches camera.through exactly.
func imageCoord(cam camera, p vec) (float64, float64) {
	d := vec{p.x - .5, p.y - .5, p.z - .5}
	sx := d.x*cam.right.x + d.y*cam.right.y + d.z*cam.right.z
	sy := d.x*cam.up.x + d.y*cam.up.y + d.z*cam.up.z
	return .5 + sx/1.8, .5 - sy/1.8
}

func (v volume) normalized(x, y, z int) vec {
	fx, fy, fz := .5, .5, .5
	if v.x > 1 {
		fx = float64(x) / float64(v.x-1)
	}
	if v.y > 1 {
		fy = float64(y) / float64(v.y-1)
	}
	if v.z > 1 {
		fz = float64(z) / float64(v.z-1)
	}
	return vec{fx, fy, fz}
}

// candidateMask returns material voxels whose centers fall inside both boxes
// (edges included) and inside both frames' Z cuts.
func candidateMask(v volume, frames []frameSpec, fallbackClip float64) []bool {
	selected := make([]bool, len(v.data))
	for i, value := range v.data {
		selected[i] = value != 0
	}
	for _, f := range frames {
		cam := look(f.Yaw, f.Pitch)
		clip := frameClip(f, fallbackClip)
		x0, y0, x1, y1 := box(f)
		for z := 0; z < v.z; z++ {
			for y := 0; y < v.y; y++ {
				for x := 0; x < v.x; x++ {
					i := v.index(x, y, z)
					if !selected[i] {
						continue
					}
					p := v.normalized(x, y, z)
					ix, iy := imageCoord(cam, p)
					if p.z > clip || ix < x0 || ix > x1 || iy < y0 || iy > y1 {
						selected[i] = false
					}
				}
			}
		}
	}
	return selected
}

var previewTint = vec{.66, .78, 1}

// selectionPreview shows one frame as an orthographic projection: every voxel
// below the frame's clip is splatted at the same image coordinate used to
// select candidates, so the box and the tint line up exactly with the cells
// the batch would remove. Cells are drawn max-intensity.
func selectionPreview(v volume, candidate []bool, f frameSpec, clip float64, resolution int) *image.NRGBA {
	cam := look(f.Yaw, f.Pitch)
	x0, y0, x1, y1 := box(f)
	peak := make([]float64, resolution*resolution)
	hit := make([]bool, resolution*resolution)
	for z := 0; z < v.z && v.normalized(0, 0, z).z <= clip+1e-9; z++ {
		for y := 0; y < v.y; y++ {
			for x := 0; x < v.x; x++ {
				index := v.index(x, y, z)
				if v.data[index] == 0 {
					continue
				}
				p := v.normalized(x, y, z)
				ix, iy := imageCoord(cam, p)
				px := int(math.Floor(ix * float64(resolution)))
				py := int(math.Floor(iy * float64(resolution)))
				if px < 0 || py < 0 || px >= resolution || py >= resolution {
					continue
				}
				cell := py*resolution + px
				peak[cell] = max(peak[cell], float64(v.data[index])/255)
				hit[cell] = hit[cell] || candidate[index]
			}
		}
	}
	out := image.NewNRGBA(image.Rect(0, 0, resolution, resolution))
	half := .5 / float64(resolution)
	for py := 0; py < resolution; py++ {
		for px := 0; px < resolution; px++ {
			nx := (float64(px) + .5) / float64(resolution)
			ny := (float64(py) + .5) / float64(resolution)
			cell := py*resolution + px
			color := vec{peak[cell], peak[cell], peak[cell]}
			if hit[cell] {
				color = color.plus(previewTint.scale(.55)).scale(1 / 1.55)
			}
			edgeX := math.Abs(nx-x0) <= half || math.Abs(nx-x1) <= half
			edgeY := math.Abs(ny-y0) <= half || math.Abs(ny-y1) <= half
			if edgeX && ny >= y0 && ny <= y1 || edgeY && nx >= x0 && nx <= x1 {
				color = vec{.55, .75, 1}
			}
			out.SetNRGBA(px, py, toColor(color))
		}
	}
	return out
}
