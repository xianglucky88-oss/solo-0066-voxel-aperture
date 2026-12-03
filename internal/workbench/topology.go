package workbench

import "fmt"

// outsideAir is the shared air region beyond the box. Every air component that
// touches an outer side face of a boundary voxel joins it.
const outsideAir = -1

var neighbourOffsets = [6][3]int{{1, 0, 0}, {-1, 0, 0}, {0, 1, 0}, {0, -1, 0}, {0, 0, 1}, {0, 0, -1}}

func (v volume) neighbours(i int, visit func(int)) {
	x, y, z := v.coords(i)
	for _, d := range neighbourOffsets {
		nx, ny, nz := x+d[0], y+d[1], z+d[2]
		if nx < 0 || ny < 0 || nz < 0 || nx >= v.x || ny >= v.y || nz >= v.z {
			continue
		}
		visit(v.index(nx, ny, nz))
	}
}

func (v volume) index(x, y, z int) int { return (z*v.y+y)*v.x + x }

func (v volume) coords(i int) (int, int, int) {
	return i % v.x, (i / v.x) % v.y, i / (v.x * v.y)
}

func (v volume) onBoundary(x, y, z int) bool {
	return x == 0 || y == 0 || z == 0 || x == v.x-1 || y == v.y-1 || z == v.z-1
}

// components labels the 6-connected components of the active cells. Inactive
// cells carry -1; count is the number of components.
func (v volume) components(active []bool) ([]int, int) {
	labels := make([]int, len(active))
	for i := range labels {
		labels[i] = -1
	}
	count := 0
	for start := range active {
		if !active[start] || labels[start] >= 0 {
			continue
		}
		labels[start] = count
		stack := []int{start}
		for len(stack) > 0 {
			i := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			v.neighbours(i, func(n int) {
				if active[n] && labels[n] < 0 {
					labels[n] = count
					stack = append(stack, n)
				}
			})
		}
		count++
	}
	return labels, count
}

// airRegions labels air and folds every boundary-touching component as a
// whole into outsideAir, since outside air joins all of them through the outer
// faces. Folding only the boundary cells would strand the interior cells of
// that component under a separate label.
func (v volume) airRegions(air []bool) []int {
	labels, _ := v.components(air)
	outside := map[int]bool{}
	for i, label := range labels {
		if label < 0 {
			continue
		}
		x, y, z := v.coords(i)
		if v.onBoundary(x, y, z) {
			outside[label] = true
		}
	}
	for i, label := range labels {
		if outside[label] {
			labels[i] = outsideAir
		}
	}
	return labels
}

type topologyError struct{ reason string }

func (e *topologyError) Error() string { return "拓扑检查未通过：" + e.reason }

// planCleanup validates the whole batch and returns the replacement volume.
// Any failed rule rejects the entire batch and leaves the original untouched.
func planCleanup(v volume, mask []bool) (body, error) {
	air := make([]bool, len(v.data))
	mat := make([]bool, len(v.data))
	for i, value := range v.data {
		air[i] = value == 0
		mat[i] = value != 0
	}
	regionsBefore := v.airRegions(air)
	materialBefore, materialCount := v.components(mat)

	next := make([]byte, len(v.data))
	copy(next, v.data)
	deleted := 0
	for i, chosen := range mask {
		if chosen {
			next[i] = 0
			deleted++
		}
	}
	if deleted == 0 {
		return body{}, fmt.Errorf("没有候选材料格")
	}

	nextAir := make([]bool, len(next))
	for i, value := range next {
		nextAir[i] = value == 0
	}
	regionsAfter := v.airRegions(nextAir)

	// Rule 1: each original material region keeps a non-empty, connected
	// residue. Residue is the region's cells that survived this batch.
	residual := make([]bool, len(v.data))
	for c := 0; c < materialCount; c++ {
		left := 0
		for i := range residual {
			residual[i] = materialBefore[i] == c && next[i] != 0
			if residual[i] {
				left++
			}
		}
		if left == 0 {
			return body{}, &topologyError{fmt.Sprintf("原材料区 %d 被整批清除，余料为空", c+1)}
		}
		if _, parts := v.components(residual); parts > 1 {
			return body{}, &topologyError{fmt.Sprintf("原材料区 %d 的余料断成 %d 块", c+1, parts)}
		}
	}

	// Rule 2: original air regions never merge with each other. A region that
	// was already outside may stay outside; a contained region may never
	// reach outside, which would merge it into the shared region.
	beforeToAfter := map[int]int{}
	for i, before := range regionsBefore {
		after := regionsAfter[i]
		if mapped, seen := beforeToAfter[before]; seen && mapped != after {
			return body{}, &topologyError{"原空气区在删除后合并"}
		}
		beforeToAfter[before] = after
	}
	used := map[int]bool{}
	for before, after := range beforeToAfter {
		if before == outsideAir {
			continue
		}
		if after == outsideAir {
			return body{}, &topologyError{"原空气区经删除后接到了盒外"}
		}
		if used[after] {
			return body{}, &topologyError{"两个原空气区在删除后合并"}
		}
		used[after] = true
	}

	// Rule 3: every new air component must connect to original air or to the
	// outside region. Any other component consists solely of deleted cells.
	grounded := map[int]bool{}
	for i, after := range regionsAfter {
		if air[i] {
			grounded[after] = true
		}
	}
	for _, after := range regionsAfter {
		if after == outsideAir || grounded[after] {
			continue
		}
		return body{}, &topologyError{"新增空气分量未接原空气或盒外"}
	}

	return newBody([3]int{v.x, v.y, v.z}, next), nil
}
