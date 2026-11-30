package workbench

func histogram(v volume) [16]int {
	var bins [16]int
	for _, s := range v.data {
		bins[s>>4]++
	}
	return bins
}
