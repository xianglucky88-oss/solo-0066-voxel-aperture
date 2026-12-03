package workbench

import (
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"math"
	"strings"
)

// DetectorPoint.UnmarshalJSON accepts {"x":1,"y":2,"z":3},
// {"X":1,...}, or the compact [x,y,z] form.
func (p *DetectorPoint) UnmarshalJSON(data []byte) error {
	var m map[string]any
	if err := json.Unmarshal(data, &m); err == nil {
		if v, ok := detKey(m, "x", "X", "px"); ok {
			f, _ := detToFloat(v)
			p.X = f
		}
		if v, ok := detKey(m, "y", "Y", "py"); ok {
			f, _ := detToFloat(v)
			p.Y = f
		}
		if v, ok := detKey(m, "z", "Z", "pz"); ok {
			f, _ := detToFloat(v)
			p.Z = f
		}
		if v, ok := detKey(m, "coordinates", "coord", "point", "xyz"); ok {
			if arr, ok := v.([]any); ok && len(arr) == 3 {
				p.X, _ = detToFloat(arr[0])
				p.Y, _ = detToFloat(arr[1])
				p.Z, _ = detToFloat(arr[2])
			}
		}
		return nil
	}
	var arr []any
	if err := json.Unmarshal(data, &arr); err == nil {
		if len(arr) != 3 {
			return fmt.Errorf("标定角点必须是 [x,y,z] 或 {x,y,z}，收到 %d 项", len(arr))
		}
		p.X, _ = detToFloat(arr[0])
		p.Y, _ = detToFloat(arr[1])
		p.Z, _ = detToFloat(arr[2])
		return nil
	}
	return fmt.Errorf("无法解析标定角点：%s", strings.TrimSpace(string(data)))
}

// MarshalJSON emits image values as a numeric array when no raw bytes are
// present, otherwise as standard Base64 of the original uint16 RAW bytes.
func (im DetectorImage) MarshalJSON() ([]byte, error) {
	if len(im.Raw) > 0 {
		return json.Marshal(base64.StdEncoding.EncodeToString(im.Raw))
	}
	if len(im.Values) > 0 {
		return json.Marshal(im.Values)
	}
	return []byte("null"), nil
}

// UnmarshalJSON accepts a Base64 RAW string, an array of uint16 counts, or an
// object with data/raw/values and optional encoding/endian fields.
func (im *DetectorImage) UnmarshalJSON(data []byte) error {
	var s string
	if err := json.Unmarshal(data, &s); err == nil {
		raw, err := detDecodeBase64(s)
		if err != nil {
			return err
		}
		im.Raw = raw
		return nil
	}
	var arr []json.RawMessage
	if err := json.Unmarshal(data, &arr); err == nil {
		im.Values = make([]uint16, 0, len(arr))
		for _, raw := range arr {
			var f float64
			if err := json.Unmarshal(raw, &f); err != nil {
				return fmt.Errorf("16 位图像像素数组含非数值项：%w", err)
			}
			if f < 0 || f > 65535 || math.Trunc(f) != f {
				return fmt.Errorf("16 位无符号像素值必须是 0–65535 整数，收到 %v", f)
			}
			im.Values = append(im.Values, uint16(f))
		}
		return nil
	}
	var m map[string]json.RawMessage
	if err := json.Unmarshal(data, &m); err == nil {
		*im = DetectorImage{}
		for _, key := range []string{"endian", "byteOrder", "order"} {
			if raw, ok := m[key]; ok {
				var endian string
				_ = json.Unmarshal(raw, &endian)
				im.Endian = endian
			}
		}
		if rawMsg, ok := m["values"]; ok {
			var values []uint16
			if err := json.Unmarshal(rawMsg, &values); err != nil {
				var fs []float64
				if err2 := json.Unmarshal(rawMsg, &fs); err2 != nil {
					return err
				}
				values = make([]uint16, len(fs))
				for i, f := range fs {
					values[i] = uint16(math.Max(0, math.Min(65535, math.Round(f))))
				}
			}
			im.Values = values
		}
		for _, key := range []string{"data", "raw", "rawData", "bytes", "base64", "content"} {
			if rawMsg, ok := m[key]; ok {
				var s2 string
				if err := json.Unmarshal(rawMsg, &s2); err == nil {
					raw, err := detDecodeBase64(s2)
					if err != nil {
						return err
					}
					im.Raw = raw
					break
				}
			}
		}
		return nil
	}
	return fmt.Errorf("无法解析 16 位图像（应为 Base64 RAW 字符串或 uint16 数组）")
}

func detKey(m map[string]any, keys ...string) (any, bool) {
	for _, k := range keys {
		for mk, mv := range m {
			if strings.EqualFold(mk, k) {
				return mv, true
			}
		}
	}
	return nil, false
}

func detToFloat(v any) (float64, bool) {
	switch x := v.(type) {
	case float64:
		return x, true
	case float32:
		return float64(x), true
	case int:
		return float64(x), true
	case int8:
		return float64(x), true
	case int16:
		return float64(x), true
	case int32:
		return float64(x), true
	case int64:
		return float64(x), true
	case uint:
		return float64(x), true
	case uint8:
		return float64(x), true
	case uint16:
		return float64(x), true
	case uint32:
		return float64(x), true
	case uint64:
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
	case nil:
		return 0, false
	default:
		return 0, false
	}
}

func detToInt(v any) (int, bool) {
	f, ok := detToFloat(v)
	if !ok || math.IsNaN(f) || math.IsInf(f, 0) {
		return 0, false
	}
	return int(math.Round(f)), true
}

func detDecodeBase64(s string) ([]byte, error) {
	s = strings.TrimSpace(s)
	if strings.HasPrefix(s, "data:") {
		comma := strings.IndexByte(s, ',')
		if comma >= 0 {
			s = s[comma+1:]
		}
	}
	// Accept PEM-style line wraps and incidental whitespace.
	s = strings.Join(strings.Fields(s), "")
	decoders := []*base64.Encoding{
		base64.StdEncoding,
		base64.RawStdEncoding,
		base64.URLEncoding,
		base64.RawURLEncoding,
	}
	var lastErr error
	for _, enc := range decoders {
		if b, err := enc.DecodeString(s); err == nil {
			return b, nil
		} else {
			lastErr = err
		}
	}
	return nil, fmt.Errorf("Base64 数据解码失败：%v", lastErr)
}

func detPointFromAny(v any) (DetectorPoint, error) {
	var p DetectorPoint
	switch x := v.(type) {
	case map[string]any:
		if pv, ok := detKey(x, "x", "X", "px"); ok {
			p.X, _ = detToFloat(pv)
		}
		if pv, ok := detKey(x, "y", "Y", "py"); ok {
			p.Y, _ = detToFloat(pv)
		}
		if pv, ok := detKey(x, "z", "Z", "pz"); ok {
			p.Z, _ = detToFloat(pv)
		}
		if pv, ok := detKey(x, "coordinates", "coord", "point", "xyz"); ok {
			if arr, ok := pv.([]any); ok && len(arr) == 3 {
				p.X, _ = detToFloat(arr[0])
				p.Y, _ = detToFloat(arr[1])
				p.Z, _ = detToFloat(arr[2])
			}
		}
	case []any:
		if len(x) != 3 {
			return p, detectorInvalid("标定角点数组必须有 3 个坐标")
		}
		p.X, _ = detToFloat(x[0])
		p.Y, _ = detToFloat(x[1])
		p.Z, _ = detToFloat(x[2])
	default:
		// Reuse the JSON unmarshaler for strings/numbers if a future wrapper
		// appears; otherwise validation reports the malformed point.
		b, _ := json.Marshal(v)
		_ = p.UnmarshalJSON(b)
	}
	return p, nil
}

func detQuadFromAny(v any) ([4]DetectorPoint, error) {
	var q [4]DetectorPoint
	switch x := v.(type) {
	case []any:
		if len(x) != 4 {
			return q, detectorInvalid("每个标定面必须按左上、右上、左下、右下提供 4 个角，收到 %d 个", len(x))
		}
		for i := 0; i < 4; i++ {
			p, err := detPointFromAny(x[i])
			if err != nil {
				return q, err
			}
			q[i] = p
		}
	case map[string]any:
		keys := [4][]string{
			{"tl", "topLeft", "top_left", "leftTop", "左上"},
			{"tr", "topRight", "top_right", "rightTop", "右上"},
			{"bl", "bottomLeft", "bottom_left", "leftBottom", "左下"},
			{"br", "bottomRight", "bottom_right", "rightBottom", "右下"},
		}
		for i, ks := range keys {
			vv, ok := detKey(x, ks...)
			if !ok {
				return q, detectorInvalid("标定面对象缺少 %s 角", ks[0])
			}
			p, err := detPointFromAny(vv)
			if err != nil {
				return q, err
			}
			q[i] = p
		}
	default:
		return q, detectorInvalid("标定面必须是 4 个角点的数组或 tl/tr/bl/br 对象")
	}
	return q, nil
}

func detFlatQuad(top map[string]any, prefix string) ([4]DetectorPoint, bool) {
	suffixes := [4][]string{
		{"tl", "topleft", "top_left", "lefttop", "left_top"},
		{"tr", "topright", "top_right", "righttop", "right_top"},
		{"bl", "bottomleft", "bottom_left", "leftbottom", "left_bottom"},
		{"br", "bottomright", "bottom_right", "rightbottom", "right_bottom"},
	}
	var q [4]DetectorPoint
	for i, suffix := range suffixes {
		keys := make([]string, 0, len(suffix)*3)
		for _, s := range suffix {
			keys = append(keys, prefix+s, prefix+"_"+s, prefix+"-"+s, prefix+"."+s)
		}
		v, ok := detKey(top, keys...)
		if !ok {
			return q, false
		}
		p, err := detPointFromAny(v)
		if err != nil {
			return q, false
		}
		q[i] = p
	}
	return q, true
}

func detImageFromAny(v any, globalEndian string) DetectorImage {
	im := DetectorImage{Endian: globalEndian}
	if v == nil {
		return im
	}
	switch x := v.(type) {
	case string:
		if raw, err := detDecodeBase64(x); err == nil {
			im.Raw = raw
		}
	case []any:
		im.Values = make([]uint16, 0, len(x))
		for _, e := range x {
			f, ok := detToFloat(e)
			if !ok {
				continue
			}
			im.Values = append(im.Values, uint16(math.Max(0, math.Min(65535, math.Round(f)))))
		}
	case map[string]any:
		if e, ok := detKey(x, "endian", "byteOrder", "order"); ok {
			if s, ok := e.(string); ok {
				im.Endian = s
			}
		}
		if vals, ok := detKey(x, "values", "pixels", "counts"); ok {
			if arr, ok := vals.([]any); ok {
				im.Values = make([]uint16, 0, len(arr))
				for _, e := range arr {
					f, _ := detToFloat(e)
					im.Values = append(im.Values, uint16(math.Max(0, math.Min(65535, math.Round(f)))))
				}
			}
		}
		for _, k := range []string{"data", "raw", "rawData", "bytes", "base64", "content"} {
			if sv, ok := detKey(x, k); ok {
				if s, ok := sv.(string); ok {
					if raw, err := detDecodeBase64(s); err == nil {
						im.Raw = raw
						break
					}
				}
			}
		}
	}
	return im
}

func detDensityFromMap(top map[string]any) (*DetectorDensity, error) {
	var size [3]int
	hasSize := false
	setSize := func(v any) bool {
		if arr, ok := v.([]any); ok && len(arr) == 3 {
			size[0], _ = detToInt(arr[0])
			size[1], _ = detToInt(arr[1])
			size[2], _ = detToInt(arr[2])
			return true
		}
		if m, ok := v.(map[string]any); ok {
			if x, ok := detKey(m, "x", "X"); ok {
				size[0], _ = detToInt(x)
			}
			if y, ok := detKey(m, "y", "Y"); ok {
				size[1], _ = detToInt(y)
			}
			if z, ok := detKey(m, "z", "Z"); ok {
				size[2], _ = detToInt(z)
			}
			return size[0] > 0 && size[1] > 0 && size[2] > 0
		}
		return false
	}
	for _, k := range []string{"densitySize", "densityDimensions", "dims3", "volumeSize", "voxelSize", "gridSize", "densityShape"} {
		if v, ok := detKey(top, k); ok && setSize(v) {
			hasSize = true
			break
		}
	}
	// Existing workbench convention: top-level size:[x,y,z] plus voxels.
	if !hasSize {
		if v, ok := detKey(top, "size", "dimensions", "shape"); ok {
			if setSize(v) {
				hasSize = true
			}
		}
	}
	// A canonical density object may itself carry x/y/z.
	if v, ok := detKey(top, "density"); ok {
		if m, ok := v.(map[string]any); ok {
			if !hasSize && setSize(m) {
				hasSize = true
			}
		}
	}

	var values []float64
	var raw []byte
	encoding := ""
	if enc, ok := detKey(top, "densityEncoding", "densityFormat", "encoding"); ok {
		if s, ok := enc.(string); ok {
			encoding = strings.ToLower(strings.TrimSpace(s))
		}
	}

	appendFloatArray := func(v any) error {
		arr, ok := v.([]any)
		if !ok {
			return detectorInvalid("密度字段必须是数值数组、Base64 RAW 或对象")
		}
		values = make([]float64, 0, len(arr))
		for _, e := range arr {
			f, ok := detToFloat(e)
			if !ok {
				return detectorInvalid("密度数组含非数值项")
			}
			values = append(values, f)
		}
		return nil
	}
	decodeString := func(s string) error {
		b, err := detDecodeBase64(s)
		if err != nil {
			return err
		}
		raw = b
		return nil
	}

	// Explicit floating-point density arrays.
	if v, ok := detKey(top, "densityValues", "densityField", "densityArray", "rhoValues"); ok {
		if err := appendFloatArray(v); err != nil {
			return nil, err
		}
	}
	// The generic "density" key may be a float array, Base64 bytes, or an
	// object containing values/data. A scalar is the attenuation multiplier
	// and is handled by the request decoder.
	if values == nil {
		if v, ok := detKey(top, "density", "rho"); ok {
			switch x := v.(type) {
			case []any:
				if err := appendFloatArray(x); err != nil {
					return nil, err
				}
			case string:
				if err := decodeString(x); err != nil {
					return nil, err
				}
			case map[string]any:
				if e, ok := detKey(x, "encoding", "format"); ok {
					if s, ok := e.(string); ok {
						encoding = strings.ToLower(strings.TrimSpace(s))
					}
				}
				if vv, ok := detKey(x, "values", "densityValues"); ok {
					if err := appendFloatArray(vv); err != nil {
						return nil, err
					}
				}
				if rawMsg, ok := detKey(x, "data", "raw", "base64"); ok && values == nil {
					if s, ok := rawMsg.(string); ok {
						if err := decodeString(s); err != nil {
							return nil, err
						}
					}
				}
			}
		}
	}
	// RAW density fields using the existing voxel convention.
	if values == nil && len(raw) == 0 {
		if v, ok := detKey(top, "densityRaw", "densityData", "voxels", "voxel", "raw", "rawData", "volume", "volumeData"); ok {
			switch x := v.(type) {
			case string:
				if err := decodeString(x); err != nil {
					return nil, err
				}
			case []any:
				// Numeric byte array.
				raw = make([]byte, 0, len(x))
				for _, e := range x {
					n, _ := detToInt(e)
					raw = append(raw, byte(n))
				}
			case map[string]any:
				if e, ok := detKey(x, "encoding", "format"); ok {
					if s, ok := e.(string); ok {
						encoding = strings.ToLower(strings.TrimSpace(s))
					}
				}
				if sv, ok := detKey(x, "data", "raw", "base64"); ok {
					if s, ok := sv.(string); ok {
						if err := decodeString(s); err != nil {
							return nil, err
						}
					}
				}
			}
		}
	}

	if values != nil {
		if !hasSize {
			return nil, detectorInvalid("浮点密度网格需要 densitySize 或 size:[x,y,z]")
		}
		if len(values) != size[0]*size[1]*size[2] {
			return nil, detectorInvalid("密度数值长度 %d 与网格 %d×%d×%d=%d 不一致",
				len(values), size[0], size[1], size[2], size[0]*size[1]*size[2])
		}
		return &DetectorDensity{X: size[0], Y: size[1], Z: size[2], Values: values}, nil
	}

	if len(raw) == 0 {
		return nil, nil
	}
	if !hasSize {
		return nil, detectorInvalid("RAW 密度网格需要 densitySize 或 size:[x,y,z]")
	}
	decoded := make([]float64, 0)
	switch encoding {
	case "u16", "uint16", "u16le", "uint16le":
		if len(raw)%2 != 0 {
			return nil, detectorInvalid("U16 密度 RAW 字节数为奇数")
		}
		for i := 0; i < len(raw); i += 2 {
			u := binary.LittleEndian.Uint16(raw[i : i+2])
			decoded = append(decoded, float64(u)/65535)
		}
	case "u16be", "uint16be", "big", "big-endian":
		if len(raw)%2 != 0 {
			return nil, detectorInvalid("U16 密度 RAW 字节数为奇数")
		}
		for i := 0; i < len(raw); i += 2 {
			u := binary.BigEndian.Uint16(raw[i : i+2])
			decoded = append(decoded, float64(u)/65535)
		}
	case "f64", "float64", "f64le", "float64le":
		if len(raw)%8 != 0 {
			return nil, detectorInvalid("float64 密度 RAW 字节数不是 8 的倍数")
		}
		for i := 0; i < len(raw); i += 8 {
			decoded = append(decoded, math.Float64frombits(binary.LittleEndian.Uint64(raw[i:i+8])))
		}
	case "f64be", "float64be":
		if len(raw)%8 != 0 {
			return nil, detectorInvalid("float64 密度 RAW 字节数不是 8 的倍数")
		}
		for i := 0; i < len(raw); i += 8 {
			decoded = append(decoded, math.Float64frombits(binary.BigEndian.Uint64(raw[i:i+8])))
		}
	default:
		// Existing workbench voxels are unsigned 8-bit normalized density.
		decoded = make([]float64, len(raw))
		for i, b := range raw {
			decoded[i] = float64(b) / 255
		}
	}
	if len(decoded) != size[0]*size[1]*size[2] {
		return nil, detectorInvalid("密度 RAW 长度对应 %d 个值，与网格 %d×%d×%d=%d 不一致",
			len(decoded), size[0], size[1], size[2], size[0]*size[1]*size[2])
	}
	return &DetectorDensity{X: size[0], Y: size[1], Z: size[2], Values: decoded}, nil
}

func binaryLittleU16(b0, b1 byte) uint16 { return uint16(b0) | uint16(b1)<<8 }
func binaryBigU16(b0, b1 byte) uint16    { return uint16(b0)<<8 | uint16(b1) }

// DecodeDetectorRequestJSON decodes the canonical structure plus the broad
// synonym set used by the browser and external callers.
func DecodeDetectorRequestJSON(data []byte) (*DetectorRequest, error) {
	var top map[string]any
	if err := json.Unmarshal(data, &top); err != nil {
		return nil, fmt.Errorf("无效请求 JSON：%w", err)
	}
	req := &DetectorRequest{}

	if v, ok := detKey(top, "width", "w", "imageWidth", "frameWidth", "columns", "nx", "宽度", "宽"); ok {
		req.Width, _ = detToInt(v)
	}
	if v, ok := detKey(top, "height", "h", "imageHeight", "frameHeight", "rows", "ny", "高度", "高"); ok {
		req.Height, _ = detToInt(v)
	}
	if v, ok := detKey(top, "imageSize", "imageDimensions", "detectorSize", "wh"); ok {
		if arr, ok := v.([]any); ok && len(arr) >= 2 {
			req.Width, _ = detToInt(arr[0])
			req.Height, _ = detToInt(arr[1])
		}
	}
	if v, ok := detKey(top, "endian", "imageEndian", "u16Endian", "byteOrder"); ok {
		if s, ok := v.(string); ok {
			req.ImageEndian = s
		}
	}

	imageKeys := map[string][]string{
		"sample": {"sample", "sampleImage", "sampleRaw", "sampleCounts", "sampleValues", "capture", "real", "measured", "实拍", "样品"},
		"dark":   {"dark", "darkField", "darkRaw", "darkFrame", "black", "blackField", "暗场", "暗图"},
		"blank":  {"blank", "blankBeam", "empty", "emptyBeam", "emptyImage", "flat", "flatField", "openBeam", "air", "空束", "空束图", "平场"},
	}
	for canonical, keys := range imageKeys {
		if v, ok := detKey(top, keys...); ok {
			im := detImageFromAny(v, req.ImageEndian)
			switch canonical {
			case "sample":
				req.Sample = im
			case "dark":
				req.Dark = im
			case "blank":
				req.Blank = im
			}
		}
	}

	if v, ok := detKey(top, "near", "nearPlane", "nearCalibration", "nearCorners", "nearFace", "proximal", "proximalPlane", "nearby", "近端", "近端面"); ok {
		q, err := detQuadFromAny(v)
		if err != nil {
			return nil, err
		}
		req.Near = q
	}
	if v, ok := detKey(top, "far", "farPlane", "farCalibration", "farCorners", "farFace", "distal", "distalPlane", "远端", "远端面"); ok {
		q, err := detQuadFromAny(v)
		if err != nil {
			return nil, err
		}
		req.Far = q
	}
	if _, ok := detKey(top, "near", "nearPlane", "nearCalibration", "nearCorners", "nearFace", "proximal", "proximalPlane", "nearby", "近端", "近端面"); !ok {
		if q, ok := detFlatQuad(top, "near"); ok {
			req.Near = q
		} else if q, ok := detFlatQuad(top, "proximal"); ok {
			req.Near = q
		}
	}
	if _, ok := detKey(top, "far", "farPlane", "farCalibration", "farCorners", "farFace", "distal", "distalPlane", "远端", "远端面"); !ok {
		if q, ok := detFlatQuad(top, "far"); ok {
			req.Far = q
		} else if q, ok := detFlatQuad(top, "distal"); ok {
			req.Far = q
		}
	}

	if v, ok := detKey(top, "q", "qValue", "crossTalk", "crosstalk", "mix", "spread", "transferProbability", "horizontalTransfer"); ok {
		req.Q, _ = detToFloat(v)
	}
	if v, ok := detKey(top, "attenuation", "attenuationScale", "attenuationCoefficient", "mu", "muScale", "k", "coefficient", "absorption", "absorptionScale", "absorptionMultiplier", "densityScale", "densityMultiplier"); ok {
		req.Attenuation, _ = detToFloat(v)
	}
	// The legacy workbench key "density" is the scalar attenuation multiplier
	// unless its value is a grid/string/array/object.
	if v, ok := detKey(top, "density"); ok {
		switch v.(type) {
		case float64, int, int64, json.Number, string, bool:
			if f, ok := detToFloat(v); ok {
				req.Attenuation = f
			}
		}
	}

	if v, ok := detKey(top, "zMin", "zmin", "cropZMin", "zLower"); ok {
		req.ZMin, _ = detToFloat(v)
	}
	if v, ok := detKey(top, "zMax", "zmax", "cropZMax", "zUpper"); ok {
		req.ZMax, _ = detToFloat(v)
	}
	if v, ok := detKey(top, "clip", "zClip", "zclip", "clipZ", "zCrop", "z_crop", "cropZ", "clipRatio"); ok {
		if f, ok := detToFloat(v); ok {
			req.ZMin = 0
			req.ZMax = f
		}
	}
	if v, ok := detKey(top, "zRange", "zrange", "zBounds", "cropRange"); ok {
		if arr, ok := v.([]any); ok && len(arr) == 2 {
			req.ZMin, _ = detToFloat(arr[0])
			req.ZMax, _ = detToFloat(arr[1])
		} else if m, ok := v.(map[string]any); ok {
			if a, ok := detKey(m, "min", "zMin"); ok {
				req.ZMin, _ = detToFloat(a)
			}
			if b, ok := detKey(m, "max", "zMax"); ok {
				req.ZMax, _ = detToFloat(b)
			}
		}
	}

	density, err := detDensityFromMap(top)
	if err != nil {
		return nil, err
	}
	req.Density = density
	return req, nil
}
