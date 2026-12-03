package workbench

// compare_wire.go 提供 /api/compare/solve 的宽松 JSON 解码：规范结构是
// CompareRequest（size/voxels/resolution/variances/test/references），
// 这里额外接受题目语境中可能出现的同义键名（raw、refs、rectangles+role、
// azimuth/elevation、zClip、absorptionMultiplier/density、bounds 数组等），
// 并把归一化矩形换算到共享画幅的像素网格。规范的 Go 入口 solveCompareRequest
// 直接接收 CompareRequest，不经过本层。

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"math"
	"strings"
)

// decodeCompareRequestJSON 把任意符合题意的 JSON 对象转换为规范 CompareRequest。
func decodeCompareRequestJSON(data []byte) (CompareRequest, error) {
	var top map[string]any
	if err := json.Unmarshal(data, &top); err != nil {
		return CompareRequest{}, fmt.Errorf("无效请求：%w", err)
	}
	return compareRequestFromMap(top)
}

func cmpKey(m map[string]any, keys ...string) (any, bool) {
	for _, k := range keys {
		for mk, mv := range m {
			if strings.EqualFold(mk, k) {
				return mv, true
			}
		}
	}
	return nil, false
}

func cmpToFloat(v any) (float64, bool) {
	switch x := v.(type) {
	case float64:
		return x, true
	case float32:
		return float64(x), true
	case int:
		return float64(x), true
	case int64:
		return float64(x), true
	case json.Number:
		f, err := x.Float64()
		return f, err == nil
	case string:
		var f float64
		_, err := fmt.Sscanf(strings.TrimSpace(x), "%g", &f)
		return f, err == nil
	case bool:
		if x {
			return 1, true
		}
		return 0, true
	}
	return 0, false
}

func cmpToInt(v any) (int, bool) {
	f, ok := cmpToFloat(v)
	if !ok || math.IsNaN(f) || math.IsInf(f, 0) {
		return 0, false
	}
	return int(math.Round(f)), true
}

func cmpToString(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case float64:
		return fmt.Sprintf("%g", x)
	case bool:
		if x {
			return "true"
		}
		return "false"
	}
	return ""
}

// cmpDecodeBase64 接受标准/原始/URL 三种 Base64 以及裸字节数组。
func cmpDecodeBase64(v any) []byte {
	switch x := v.(type) {
	case string:
		s := strings.TrimSpace(x)
		if b, err := base64.StdEncoding.DecodeString(s); err == nil {
			return b
		}
		if b, err := base64.RawStdEncoding.DecodeString(s); err == nil {
			return b
		}
		if b, err := base64.URLEncoding.DecodeString(s); err == nil {
			return b
		}
		if b, err := base64.RawURLEncoding.DecodeString(s); err == nil {
			return b
		}
		return nil
	case []any:
		out := make([]byte, 0, len(x))
		for _, e := range x {
			if n, ok := cmpToInt(e); ok && n >= 0 && n <= 255 {
				out = append(out, byte(n))
			}
		}
		return out
	}
	return nil
}

func cmpRectRole(role string) string {
	r := strings.ToLower(strings.TrimSpace(role))
	switch r {
	case "test", "testing", "target", "candidate", "subject", "measured", "measurement",
		"probe", "active", "待测", "待测矩形", "目标", "被测":
		return "test"
	case "reference", "ref", "refs", "references", "baseline", "base", "anchor",
		"参考", "参考矩形", "基准":
		return "reference"
	}
	return ""
}

func cmpRectFromMap(m map[string]any, resolution int) (CompareRect, error) {
	rc := CompareRect{}
	if v, ok := cmpKey(m, "name", "label", "title", "id"); ok {
		rc.Name = cmpToString(v)
	}
	if v, ok := cmpKey(m, "role", "kind", "type"); ok {
		rc.Role = cmpRectRole(cmpToString(v))
	}
	// 视角参数（可能嵌在 view/camera/pose 对象里）。
	viewMaps := []map[string]any{m}
	if v, ok := cmpKey(m, "view", "camera", "pose", "orientation"); ok {
		if vm, ok := v.(map[string]any); ok {
			viewMaps = append(viewMaps, vm)
		}
	}
	pickFloat := func(keys ...string) (float64, bool) {
		for _, vm := range viewMaps {
			if v, ok := cmpKey(vm, keys...); ok {
				if f, ok := cmpToFloat(v); ok {
					return f, true
				}
			}
		}
		return 0, false
	}
	if f, ok := pickFloat("yaw", "azimuth", "az", "yawDeg", "yawAngle", "heading", "yaw_deg"); ok {
		rc.Yaw = f
	}
	if f, ok := pickFloat("pitch", "elevation", "el", "pitchDeg", "pitchAngle", "tilt", "pitch_deg"); ok {
		rc.Pitch = f
	}
	if f, ok := pickFloat("clip", "zClip", "zclip", "clipZ", "zCrop", "z_crop", "cropZ",
		"clipRatio", "zRetention", "z_retention", "zcut"); ok {
		rc.Clip = f
	}
	if f, ok := pickFloat("absorption", "absorptionMultiplier", "absorbMultiplier",
		"absorptionScale", "absorption_mult", "absorb", "abs", "gain", "mu", "k",
		"attenuation", "density", "absorptionCoefficient"); ok {
		rc.Absorption = f
	}

	// 像素范围：显式 x0/y0/x1/y1 或 left/top/right/bottom。
	if v, ok := cmpKey(m, "x0", "xmin", "xMin", "left"); ok {
		rc.X0, _ = cmpToInt(v)
	}
	if v, ok := cmpKey(m, "y0", "ymin", "yMin", "top"); ok {
		rc.Y0, _ = cmpToInt(v)
	}
	if v, ok := cmpKey(m, "x1", "xmax", "xMax", "right"); ok {
		rc.X1, _ = cmpToInt(v)
	}
	if v, ok := cmpKey(m, "y1", "ymax", "yMax", "bottom"); ok {
		rc.Y1, _ = cmpToInt(v)
	}
	// x,y,w,h 形式。
	if v, ok := cmpKey(m, "x", "px"); ok {
		if x, ok := cmpToInt(v); ok && rc.X0 == 0 && rc.X1 == 0 {
			rc.X0 = x
		}
	}
	if v, ok := cmpKey(m, "y", "py"); ok {
		if y, ok := cmpToInt(v); ok && rc.Y0 == 0 && rc.Y1 == 0 {
			rc.Y0 = y
		}
	}
	if v, ok := cmpKey(m, "w", "width"); ok {
		if w, ok := cmpToInt(v); ok {
			rc.X1 = rc.X0 + w
		}
	}
	if v, ok := cmpKey(m, "h", "height"); ok {
		if h, ok := cmpToInt(v); ok {
			rc.Y1 = rc.Y0 + h
		}
	}
	// 四元数组 bounds/box/rect/roi/region：默认像素；全在 [0,1] 视为归一化。
	if v, ok := cmpKey(m, "bounds", "box", "rect", "roi", "region", "bbox"); ok {
		if arr, ok := v.([]any); ok && len(arr) == 4 {
			nums := make([]float64, 4)
			allNum := true
			allUnit := true
			allInt := true
			for i, e := range arr {
				f, ok := cmpToFloat(e)
				if !ok {
					allNum = false
					break
				}
				nums[i] = f
				if f < -1e-9 || f > 1+1e-9 {
					allUnit = false
				}
				if math.Abs(f-math.Round(f)) > 1e-9 {
					allInt = false
				}
			}
			if allNum {
				normalized := (!allInt) || allUnit
				if normalized && (nums[0] >= 0 && nums[1] >= 0 && nums[2] <= 1.0001 && nums[3] <= 1.0001) {
					rc.X0 = int(math.Floor(cmpClampUnit(nums[0])*float64(resolution) + 1e-9))
					rc.Y0 = int(math.Floor(cmpClampUnit(nums[1])*float64(resolution) + 1e-9))
					rc.X1 = int(math.Ceil(cmpClampUnit(nums[2])*float64(resolution) - 1e-9))
					rc.Y1 = int(math.Ceil(cmpClampUnit(nums[3])*float64(resolution) - 1e-9))
				} else {
					rc.X0 = int(nums[0])
					rc.Y0 = int(nums[1])
					rc.X1 = int(nums[2])
					rc.Y1 = int(nums[3])
				}
			}
		}
	}
	// 显式归一化数组。
	if v, ok := cmpKey(m, "norm", "normalized", "normBounds", "uv"); ok {
		if arr, ok := v.([]any); ok && len(arr) == 4 {
			nums := make([]float64, 4)
			for i, e := range arr {
				nums[i], _ = cmpToFloat(e)
			}
			rc.X0 = int(math.Floor(cmpClampUnit(nums[0])*float64(resolution) + 1e-9))
			rc.Y0 = int(math.Floor(cmpClampUnit(nums[1])*float64(resolution) + 1e-9))
			rc.X1 = int(math.Ceil(cmpClampUnit(nums[2])*float64(resolution) - 1e-9))
			rc.Y1 = int(math.Ceil(cmpClampUnit(nums[3])*float64(resolution) - 1e-9))
		}
	}
	return rc, nil
}

func cmpClampUnit(f float64) float64 { return math.Max(0, math.Min(1, f)) }

func compareRequestFromMap(top map[string]any) (CompareRequest, error) {
	var req CompareRequest

	if v, ok := cmpKey(top, "size", "dims", "dimensions", "shape", "sizeXYZ", "voxelSize"); ok {
		if arr, ok := v.([]any); ok && len(arr) == 3 {
			for i := 0; i < 3; i++ {
				n, ok := cmpToInt(arr[i])
				if !ok {
					return req, compareInvalid("size 第 %d 项不是整数", i+1)
				}
				req.Size[i] = n
			}
		} else if m, ok := v.(map[string]any); ok {
			for i, k := range []string{"x", "y", "z"} {
				if e, ok := cmpKey(m, k, k+"Size", k+"Dim"); ok {
					req.Size[i], _ = cmpToInt(e)
				}
			}
		}
	}
	for i, k := range []string{"sx", "sizeX"} {
		_ = i
		if v, ok := cmpKey(top, k); ok {
			req.Size[0], _ = cmpToInt(v)
		}
	}
	if v, ok := cmpKey(top, "sy", "sizeY"); ok {
		req.Size[1], _ = cmpToInt(v)
	}
	if v, ok := cmpKey(top, "sz", "sizeZ"); ok {
		req.Size[2], _ = cmpToInt(v)
	}

	if v, ok := cmpKey(top, "voxels", "voxel", "raw", "rawData", "rawBytes", "volume", "data"); ok {
		req.Voxels = cmpDecodeBase64(v)
	}

	if v, ok := cmpKey(top, "resolution", "res", "frame", "frameSize", "n", "pixels", "outputSize"); ok {
		req.Resolution, _ = cmpToInt(v)
	}
	if req.Resolution == 0 {
		if w, ok := cmpKey(top, "width", "frameWidth"); ok {
			req.Resolution, _ = cmpToInt(w)
		}
	}
	if h, ok := cmpKey(top, "height", "frameHeight"); ok {
		if hi, ok := cmpToInt(h); ok && req.Resolution == 0 {
			req.Resolution = hi
		}
	}

	// 方差字段：数组、标量（所有格同值）或 {values:[...]}。
	var varianceScalar *float64
	if v, ok := cmpKey(top, "variances", "variance", "cellVariances", "cellVariance",
		"varianceField", "varianceValues", "errors", "cellErrors", "sigma2"); ok {
		switch x := v.(type) {
		case []any:
			req.Variances = make([]float64, 0, len(x))
			for _, e := range x {
				f, ok := cmpToFloat(e)
				if !ok {
					return req, compareInvalid("variances 含非数值项")
				}
				req.Variances = append(req.Variances, f)
			}
		case map[string]any:
			if arr, ok := cmpKey(x, "values", "variances", "data"); ok {
				if aa, ok := arr.([]any); ok {
					req.Variances = make([]float64, 0, len(aa))
					for _, e := range aa {
						f, _ := cmpToFloat(e)
						req.Variances = append(req.Variances, f)
					}
				}
			}
		default:
			if f, ok := cmpToFloat(v); ok {
				varianceScalar = &f
			}
		}
	}

	// 待测矩形。
	if v, ok := cmpKey(top, "test", "target", "testRect", "testRectangle", "candidate",
		"measured", "subject", "probeRect", "testWindow"); ok {
		if m, ok := v.(map[string]any); ok {
			rc, err := cmpRectFromMap(m, req.Resolution)
			if err != nil {
				return req, err
			}
			rc.Role = "test"
			req.Test = rc
		}
	}
	// 参考矩形数组。
	if v, ok := cmpKey(top, "references", "refs", "referenceRectangles", "reference",
		"refRects", "referenceWindows"); ok {
		if arr, ok := v.([]any); ok {
			for _, e := range arr {
				m, ok := e.(map[string]any)
				if !ok {
					return req, compareInvalid("参考矩形必须是对象数组")
				}
				rc, err := cmpRectFromMap(m, req.Resolution)
				if err != nil {
					return req, err
				}
				rc.Role = "reference"
				req.References = append(req.References, rc)
			}
		}
	}
	// 合并的 rectangles/rects/windows 数组（靠 role 区分）。
	if v, ok := cmpKey(top, "rectangles", "rects", "windows", "regions", "apertures"); ok {
		if arr, ok := v.([]any); ok {
			for _, e := range arr {
				m, ok := e.(map[string]any)
				if !ok {
					continue
				}
				rc, err := cmpRectFromMap(m, req.Resolution)
				if err != nil {
					return req, err
				}
				role := cmpRectRole(rc.Role)
				if role == "test" || (role == "" && req.Test.X0 == 0 && req.Test.X1 == 0 && req.Test.Y0 == 0 && req.Test.Y1 == 0) {
					if role == "test" {
						req.Test = rc
					} else if req.Test.X1 == 0 {
						req.Test = rc
					} else {
						req.References = append(req.References, rc)
					}
				} else {
					req.References = append(req.References, rc)
				}
			}
		}
	}

	// 标量方差展开到每个 RAW 格。
	if varianceScalar != nil && len(req.Variances) == 0 {
		cellCount := req.Size[0] * req.Size[1] * req.Size[2]
		if cellCount > 0 {
			req.Variances = make([]float64, cellCount)
			for i := range req.Variances {
				req.Variances[i] = *varianceScalar
			}
		}
	}
	return req, nil
}
