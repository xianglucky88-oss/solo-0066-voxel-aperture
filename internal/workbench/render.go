package workbench

import "image"

func render(v volume, c camera, r request) *image.NRGBA {
	n := r.Resolution
	out := image.NewNRGBA(image.Rect(0, 0, n, n))
	pixel := func(ray ray) vec { return composite(v, ray, r) }
	if r.Mode == "max" {
		pixel = func(ray ray) vec { return projection(v, ray, r.Clip) }
	}
	for y := 0; y < n; y++ {
		for x := 0; x < n; x++ {
			ray := c.through((float64(x)+.5)/float64(n), (float64(y)+.5)/float64(n))
			out.SetNRGBA(x, y, toColor(pixel(ray)))
		}
	}
	return out
}
