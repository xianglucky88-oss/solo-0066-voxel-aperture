package workbench

func run(r request) (result, error) {
	if err := validate(r); err != nil {
		return result{}, err
	}
	v := volume{r.Size[0], r.Size[1], r.Size[2], r.Voxels}
	c := look(r.Yaw, r.Pitch)
	view, err := pngBytes(render(v, c, r))
	if err != nil {
		return result{}, err
	}
	slice, err := pngBytes(section(v, r.Clip))
	if err != nil {
		return result{}, err
	}
	out := result{view, slice, histogram(v), probe(v, c.through(r.Probe[0], r.Probe[1]), r.Clip), nil}
	if r.Ballast != nil {
		rep, err := ballastSolve(r)
		if err != nil {
			return result{}, err
		}
		out.Ballast = rep
	}
	return out, nil
}
