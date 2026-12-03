package workbench

type request struct {
	Size       [3]int     `json:"size"`
	Voxels     []byte     `json:"voxels"`
	Palette    []Stop     `json:"palette"`
	Mode       string     `json:"mode"`
	Yaw        float64    `json:"yaw"`
	Pitch      float64    `json:"pitch"`
	Clip       float64    `json:"clip"`
	Resolution int        `json:"resolution"`
	Density    float64    `json:"density"`
	Probe      [2]float64 `json:"probe"`
	Cleanup    *editSpec  `json:"cleanup,omitempty"`
}

type result struct {
	Render     []byte   `json:"render"`
	Slice      []byte   `json:"slice"`
	Histogram  [16]int  `json:"histogram"`
	Probe      []Sample `json:"probe"`
	Version    int      `json:"version"`
	Candidates int      `json:"candidates"`
}
