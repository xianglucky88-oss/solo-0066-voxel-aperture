package workbench

import (
	"encoding/binary"
	"math"
)

// detectorDemoRequest builds a small deterministic, physically consistent
// detector comparison. The same density/calibration/Q model is used to make
// the synthetic实拍 counts, so a successful run reproduces the forecast and
// leaves only the inserted smooth residual/missing pixels to inspect.
func detectorDemoRequest() (*DetectorRequest, error) {
	const W, H = 24, 24
	const Dn = 16
	n := W * H

	// The Z values lie exactly on tilted planes z=1.2+0.05x-0.03y and
	// z=-0.20+0.04x+0.02y, so each four-corner face is coplanar while the
	// X/Y outline remains a slightly perspective strict convex quad.
	near := [4]DetectorPoint{
		{X: -0.15, Y: -0.10, Z: 1.2 + 0.05*(-0.15) - 0.03*(-0.10)}, // TL
		{X: 1.15, Y: -0.08, Z: 1.2 + 0.05*1.15 - 0.03*(-0.08)},     // TR
		{X: -0.10, Y: 1.12, Z: 1.2 + 0.05*(-0.10) - 0.03*1.12},     // BL
		{X: 1.12, Y: 1.10, Z: 1.2 + 0.05*1.12 - 0.03*1.10},         // BR
	}
	far := [4]DetectorPoint{
		{X: 0.05, Y: 0.05, Z: -0.20 + 0.04*0.05 + 0.02*0.05}, // TL
		{X: 0.95, Y: 0.04, Z: -0.20 + 0.04*0.95 + 0.02*0.04}, // TR
		{X: 0.04, Y: 0.95, Z: -0.20 + 0.04*0.04 + 0.02*0.95}, // BL
		{X: 0.96, Y: 0.96, Z: -0.20 + 0.04*0.96 + 0.02*0.96}, // BR
	}

	density := &DetectorDensity{X: Dn, Y: Dn, Z: Dn, Values: make([]float64, Dn*Dn*Dn)}
	for z := 0; z < Dn; z++ {
		for y := 0; y < Dn; y++ {
			for x := 0; x < Dn; x++ {
				b := phantom(float64(x)/(Dn-1), float64(y)/(Dn-1), float64(z)/(Dn-1))
				density.Values[x+Dn*(y+Dn*z)] = float64(b) / 255
			}
		}
	}

	base := DetectorRequest{
		Width: W, Height: H, ImageEndian: "little",
		Near: near, Far: far,
		Q: 0.12, Attenuation: 10.0,
		Density: density,
		ZMin:    0, ZMax: 1,
	}
	// Compute the model forecast before synthesizing the实拍 images. The
	// temporary images only need valid lengths/ranges for validation.
	probeReq := base
	probeReq.Sample = DetectorImage{Values: make([]uint16, n)}
	probeReq.Dark = DetectorImage{Values: make([]uint16, n)}
	probeReq.Blank = DetectorImage{Values: make([]uint16, n)}
	for i := 0; i < n; i++ {
		probeReq.Sample.Values[i] = 30000
		probeReq.Dark.Values[i] = 1000
		probeReq.Blank.Values[i] = 60000
	}
	model, err := SolveDetectorRequest(probeReq)
	if err != nil {
		return nil, err
	}

	dark := make([]uint16, n)
	blank := make([]uint16, n)
	sample := make([]uint16, n)
	blankBad := map[int]bool{5: true, 100: true, 300: true, 560: true}
	sampleLow := map[int]bool{17: true, 200: true, 400: true}
	sampleHigh := map[int]bool{42: true, 333: true, 500: true}

	for y := 0; y < H; y++ {
		for x := 0; x < W; x++ {
			i := y*W + x
			d := uint16(900 + (x*13+y*7)%120)
			b := uint16(58000 + (x*31+y*17)%1500)
			if blankBad[i] {
				b = d // 空束不高于暗场（相等）→ 缺测
			}
			dark[i] = d
			blank[i] = b

			pattern := 0.075*math.Sin(2*math.Pi*float64(x)/9.0)*math.Cos(2*math.Pi*float64(y)/11.0) +
				0.035*math.Exp(-((float64(x-20)*float64(x-20)+float64(y-11)*float64(y-11))/34.0)) +
				0.004*math.Sin(float64(i)*12.9898)
			observed := model.Forecast[i] + pattern
			observed = math.Max(0.02, math.Min(0.98, observed))
			if b > d {
				s := float64(d) + observed*(float64(b)-float64(d))
				sample[i] = uint16(math.Round(s))
			} else {
				sample[i] = uint16(30000)
			}
			if sampleLow[i] {
				sample[i] = d - 5 // 样品低于暗场 → 缺测
			}
			if sampleHigh[i] {
				sample[i] = b + 5 // 样品高于空束 → 缺测
			}
		}
	}

	req := base
	req.Sample = DetectorImage{Raw: encodeDetectorU16LE(sample), Endian: "little"}
	req.Dark = DetectorImage{Raw: encodeDetectorU16LE(dark), Endian: "little"}
	req.Blank = DetectorImage{Raw: encodeDetectorU16LE(blank), Endian: "little"}
	return &req, nil
}

func encodeDetectorU16LE(values []uint16) []byte {
	out := make([]byte, 2*len(values))
	for i, v := range values {
		binary.LittleEndian.PutUint16(out[2*i:2*i+2], v)
	}
	return out
}

func decodeDetectorU16LE(raw []byte) []uint16 {
	out := make([]uint16, len(raw)/2)
	for i := range out {
		out[i] = binary.LittleEndian.Uint16(raw[2*i : 2*i+2])
	}
	return out
}
