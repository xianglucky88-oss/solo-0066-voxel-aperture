package workbench

func renderResult(v volume, r request) (result, error) {
	c := look(r.Yaw, r.Pitch)
	view, err := pngBytes(render(v, c, r))
	if err != nil {
		return result{}, err
	}
	slice, err := pngBytes(section(v, r.Clip))
	if err != nil {
		return result{}, err
	}
	return result{Render: view, Slice: slice, Histogram: histogram(v), Probe: probe(v, c.through(r.Probe[0], r.Probe[1]), r.Clip)}, nil
}

func run(r request) (result, error) {
	if err := validate(r); err != nil {
		return result{}, err
	}
	return renderResult(volume{r.Size[0], r.Size[1], r.Size[2], r.Voxels}, r)
}
