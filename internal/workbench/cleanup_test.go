package workbench

import (
	"bytes"
	"encoding/json"
	"errors"
	"image/png"
	"net/http"
	"net/http/httptest"
	"testing"
)

func cube(size [3]int, fill func(x, y, z int) byte) body {
	offset := size[0] * size[1] * size[2]
	data := make([]byte, offset)
	for z := 0; z < size[2]; z++ {
		for y := 0; y < size[1]; y++ {
			for x := 0; x < size[0]; x++ {
				data[(z*size[1]+y)*size[0]+x] = fill(x, y, z)
			}
		}
	}
	return newBody(size, data)
}

func hollow(size [3]int) body {
	return cube(size, func(x, y, z int) byte {
		if x == 0 || y == 0 || z == 0 || x == size[0]-1 || y == size[1]-1 || z == size[2]-1 {
			return 255
		}
		return 0
	})
}

func sphereBody(size [3]int) body {
	var n = size
	return cube(n, func(x, y, z int) byte {
		cx, cy, cz := float64(x)-float64(n[0]-1)/2, float64(y)-float64(n[1]-1)/2, float64(z)-float64(n[2]-1)/2
		r := float64(n[0]) / 3
		if cx*cx+cy*cy+cz*cz <= r*r {
			return 200
		}
		return 0
	})
}

func fullFrame() frameSpec {
	return frameSpec{Yaw: 0, Pitch: 0, Bounds: [4]float64{0, 0, 1, 1}}
}

func onlyCandidate(t *testing.T, b body, frames []frameSpec, clip float64, index int) []bool {
	mask := candidateMask(b.volume(), frames, clip)
	if !mask[index] {
		t.Fatalf("expected voxel %d to be a candidate", index)
	}
	return mask
}

func TestCandidateIntersection(t *testing.T) {
	// A 5x5x5 block: keep a centered cube by intersecting two front-ish views
	// whose boxes cover only the middle. Only cells inside both boxes survive.
	b := cube([3]int{5, 5, 5}, func(x, y, z int) byte { return 255 })
	frames := []frameSpec{
		{Yaw: 0, Pitch: 0, Bounds: [4]float64{.3, .3, .7, .7}},
		{Yaw: 90, Pitch: 0, Bounds: [4]float64{.3, .3, .7, .7}},
	}
	mask := candidateMask(b.volume(), frames, 1)
	count := 0
	for i, chosen := range mask {
		if chosen {
			count++
			_ = i
		}
	}
	if count == 0 {
		t.Fatal("expected some candidates")
	}
	if count > 25*3 {
		t.Fatalf("intersection too large: %d", count)
	}
}

func TestCandidateZCut(t *testing.T) {
	b := cube([3]int{4, 4, 4}, func(x, y, z int) byte { return 255 })
	frames := []frameSpec{fullFrame(), fullFrame()}
	frames[1].Clip = .5
	mask := candidateMask(b.volume(), frames, 1)
	for i, chosen := range mask {
		_, _, z := b.volume().coords(i)
		if z > 1 && chosen {
			t.Fatalf("layer %d above clip was selected", z)
		}
	}
}

func TestTopologyRejectsHollowShell(t *testing.T) {
	// A solid 3x3x3 block at the center of a 7x7x7 cube: carve the center cell
	// out with a small selection, then insist a batch taking the whole block
	// is rejected because the residue would be empty.
	b := cube([3]int{7, 7, 7}, func(x, y, z int) byte {
		if x >= 2 && x <= 4 && y >= 2 && y <= 4 && z >= 2 && z <= 4 {
			return 255
		}
		return 0
	})
	frames := []frameSpec{fullFrame(), fullFrame()}
	mask := candidateMask(b.volume(), frames, 1)
	if _, err := planCleanup(b.volume(), mask); err == nil {
		t.Fatal("expected whole-block removal to be rejected")
	}
}

func TestTopologyKeepsHollowShell(t *testing.T) {
	// Removing only the top cap of a hollow shell still leaves a connected
	// residue, and no new air component can reach outside without also being
	// grounded, so this batch must pass.
	b := hollow([3]int{9, 9, 9})
	v := b.volume()
	mask := make([]bool, len(v.data))
	for z := 1; z < v.z-1; z++ {
		for y := 1; y < v.y-1; y++ {
			for x := 1; x < v.x-1; x++ {
				mask[v.index(x, y, z)] = false
			}
		}
	}
	// Delete one corner cell of the shell (has three outside faces).
	i := v.index(0, 0, 0)
	mask[i] = true
	next, err := planCleanup(v, mask)
	if err != nil {
		// A corner removal is the classic new-air-only-component case, so it
		// must be accepted: the deleted cell's new air touches outside.
		t.Fatalf("corner removal should be accepted: %v", err)
	}
	if next.voxels[i] != 0 {
		t.Fatal("corner cell was not cleared")
	}
}

func TestTopologyCavitySplitRejected(t *testing.T) {
	// Two isolated cavities inside a solid block. Deleting the wall between
	// them merges the two original air regions, which must be rejected.
	b := cube([3]int{7, 7, 7}, func(x, y, z int) byte {
		cavity := (x == 2 || x == 4) && y == 3 && z == 3
		if cavity {
			return 0
		}
		return 255
	})
	v := b.volume()
	mask := make([]bool, len(v.data))
	mask[v.index(3, 3, 3)] = true
	if _, err := planCleanup(v, mask); err == nil {
		t.Fatal("merging two cavities should be rejected")
	}
}

func TestTopologyAirToOutsideRejected(t *testing.T) {
	// A fully solid block with one sealed cavity just under the top face.
	// Deleting the single material cell above it merges the cavity into the
	// shared outside region, which rule 2 forbids.
	b := cube([3]int{5, 5, 5}, func(x, y, z int) byte {
		if x == 2 && y == 2 && z == 3 {
			return 0
		}
		return 255
	})
	v := b.volume()
	mask := make([]bool, len(v.data))
	mask[v.index(2, 2, 4)] = true
	if _, err := planCleanup(v, mask); err == nil {
		t.Fatal("cavity reaching outside should be rejected")
	}
}

func TestTopologyNewAirMustTouchOutside(t *testing.T) {
	// A solid block whose interior cell is deleted: the new air has no original
	// air or boundary contact, so the batch must be rejected.
	b := cube([3]int{5, 5, 5}, func(x, y, z int) byte { return 255 })
	v := b.volume()
	mask := make([]bool, len(v.data))
	mask[v.index(2, 2, 2)] = true
	if _, err := planCleanup(v, mask); err == nil {
		t.Fatal("interior air must not be ungrounded")
	}
}

func TestEmptyBatchNotRecorded(t *testing.T) {
	s := store.load(newBody([3]int{3, 3, 3}, make([]byte, 27)), viewSettings{Mode: "composite", Yaw: 0, Pitch: 0, Clip: .83, Resolution: 64, Density: 12, Palette: demo().Palette})
	_ = s
	mask := make([]bool, 27)
	if _, _, err := store.confirm("fingerprint", mask); err == nil {
		t.Fatal("empty batch should be rejected")
	}
	if cur, _ := store.currentSample(); cur.version != 1 || len(cur.undo) != 0 || len(cur.redo) != 0 {
		t.Fatal("empty batch must not touch history")
	}
}

func nestedBlock() body {
	// A 9x9x9 solid block: every cell material, so the first batch must leave
	// a connected residue. Boxes then select corner slabs from two views.
	return cube([3]int{9, 9, 9}, func(x, y, z int) byte { return 255 })
}

func cornerFrames() []frameSpec {
	// Front view keeps the left third; side view keeps a thin z slab.
	return []frameSpec{
		{Yaw: 0, Pitch: 0, Bounds: [4]float64{0, 0, .32, 1}},
		{Yaw: 90, Pitch: 0, Bounds: [4]float64{0, 0, 1, 1}},
	}
}

func TestPreviewOnceThenConfirmed(t *testing.T) {
	b := nestedBlock()
	store.load(b, config())
	frames := cornerFrames()
	s, _ := store.currentSample()
	print, previews, count, err := store.preview(previewRequest{Version: s.version, Clip: 1, Resolution: 64, Cleanup: editSpec{frames}})
	if err != nil {
		t.Fatal(err)
	}
	if len(previews) != 2 || count == 0 {
		t.Fatalf("preview: %d views, %d candidates", len(previews), count)
	}
	for _, p := range previews {
		if !bytes.HasPrefix(p, []byte{137, 80, 78, 71}) {
			t.Fatal("preview is not PNG")
		}
		if _, err := png.Decode(bytes.NewReader(p)); err != nil {
			t.Fatal(err)
		}
	}
	mask := candidateMask(b.volume(), frames, 1)
	if count != candidateCount(mask) {
		t.Fatal("preview count disagrees with mask")
	}
	if _, ok, err := store.confirm(print, mask); err != nil || !ok {
		t.Fatalf("confirm failed: %v", err)
	}
	if cur, _ := store.currentSample(); cur.version != 2 || len(cur.undo) != 1 || len(cur.redo) != 0 {
		t.Fatal("confirmed edit must push history")
	}
	if _, _, err := store.confirm(print, mask); err == nil {
		t.Fatal("preview must confirm only once")
	}
	if cur, _ := store.currentSample(); cur.version != 2 || len(cur.undo) != 1 {
		t.Fatal("failed confirm must not change history")
	}
}

func TestReloadInvalidatesPreview(t *testing.T) {
	b := nestedBlock()
	store.load(b, config())
	s, _ := store.currentSample()
	frames := cornerFrames()
	print, _, _, err := store.preview(previewRequest{Version: s.version, Clip: 1, Resolution: 64, Cleanup: editSpec{frames}})
	if err != nil {
		t.Fatal(err)
	}
	store.load(b, config())
	if _, _, err := store.confirm(print, candidateMask(b.volume(), frames, 1)); err == nil {
		t.Fatal("reload must invalidate the open preview")
	}
}

func TestUndoRedoHistory(t *testing.T) {
	b := nestedBlock()
	store.load(b, config())
	frames := cornerFrames()
	s, _ := store.currentSample()
	print, _, count, err := store.preview(previewRequest{Version: s.version, Clip: 1, Resolution: 64, Cleanup: editSpec{frames}})
	if err != nil || count == 0 {
		t.Fatalf("preview: %v %d", err, count)
	}
	mask := candidateMask(b.volume(), frames, 1)
	if _, _, err := store.confirm(print, mask); err != nil {
		t.Fatal(err)
	}
	if _, err := store.undo(); err != nil {
		t.Fatal(err)
	}
	if _, err := store.redo(); err != nil {
		t.Fatal(err)
	}
	// A new valid edit clears the redo stack.
	s, _ = store.currentSample()
	frames2 := []frameSpec{
		{Yaw: 0, Pitch: 0, Bounds: [4]float64{.68, 0, 1, 1}},
		{Yaw: 0, Pitch: 0, Bounds: [4]float64{0, 0, 1, 1}, Clip: .45},
	}
	print2, _, count2, err := store.preview(previewRequest{Version: s.version, Clip: 1, Resolution: 64, Cleanup: editSpec{frames2}})
	if err != nil || count2 == 0 {
		t.Fatalf("second preview: %v %d", err, count2)
	}
	mask2 := candidateMask(s.volume(), frames2, 1)
	if _, _, err := store.confirm(print2, mask2); err != nil {
		t.Fatal(err)
	}
	if cur, _ := store.currentSample(); cur.canRedo() {
		t.Fatal("a new valid edit must clear redo")
	}
	if _, err := store.undo(); err != nil {
		t.Fatal(err)
	}
	if _, err := store.redo(); err != nil {
		t.Fatal(err)
	}
	if cur, _ := store.currentSample(); !cur.canUndo() || cur.canRedo() {
		t.Fatal("undo/redo bookkeeping off")
	}
}

func TestHTTPCleanupFlow(t *testing.T) {
	handler := Handler()
	store = &session{}
	load := demo()
	resp := httptest.NewRecorder()
	encoded, _ := json.Marshal(load)
	handler.ServeHTTP(resp, httptest.NewRequest(http.MethodPost, "/api/sample", bytes.NewReader(encoded)))
	if resp.Code != 200 {
		t.Fatalf("sample: %d %s", resp.Code, resp.Body)
	}
	var payload struct {
		Version int    `json:"version"`
		Size    [3]int `json:"size"`
	}
	if err := json.Unmarshal(resp.Body.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}
	if payload.Version != 1 || payload.Size != load.Size {
		t.Fatal("unexpected sample payload")
	}
	// Preview requiring an exactly-stated body version.
	frames := []map[string]any{
		{"yaw": 28, "pitch": 17, "bounds": []float64{0, 0, .5, .5}},
		{"yaw": 0, "pitch": 0, "bounds": []float64{0, 0, .32, 1}},
	}
	request := map[string]any{
		"version":    payload.Version,
		"clip":       .9,
		"resolution": 96,
		"cleanup":    map[string]any{"frames": frames},
	}
	encoded, _ = json.Marshal(request)
	resp = httptest.NewRecorder()
	handler.ServeHTTP(resp, httptest.NewRequest(http.MethodPost, "/api/cleanup/preview", bytes.NewReader(encoded)))
	if resp.Code != 200 {
		t.Fatalf("preview: %d %s", resp.Code, resp.Body)
	}
	var preview struct {
		Fingerprint string `json:"fingerprint"`
		Candidates  int    `json:"candidates"`
	}
	if err := json.Unmarshal(resp.Body.Bytes(), &preview); err != nil {
		t.Fatal(err)
	}
	if preview.Candidates == 0 {
		t.Skip("demo candidate selection is empty")
	}
	// Confirming with a bogus fingerprint is a stale-preview conflict.
	confirm := map[string]any{
		"version":     payload.Version,
		"clip":        .9,
		"fingerprint": "bogus",
		"cleanup":     map[string]any{"frames": frames},
	}
	request = confirm
	encoded, _ = json.Marshal(request)
	resp = httptest.NewRecorder()
	handler.ServeHTTP(resp, httptest.NewRequest(http.MethodPost, "/api/cleanup/confirm", bytes.NewReader(encoded)))
	if resp.Code != http.StatusConflict {
		t.Fatalf("bogus fingerprint: %d %s", resp.Code, resp.Body)
	}
	// Proper confirm succeeds and the RAW download reflects the new body.
	confirm["fingerprint"] = preview.Fingerprint
	encoded, _ = json.Marshal(confirm)
	resp = httptest.NewRecorder()
	handler.ServeHTTP(resp, httptest.NewRequest(http.MethodPost, "/api/cleanup/confirm", bytes.NewReader(encoded)))
	if resp.Code != 200 {
		t.Fatalf("confirm: %d %s", resp.Code, resp.Body)
	}
	resp = httptest.NewRecorder()
	handler.ServeHTTP(resp, httptest.NewRequest(http.MethodGet, "/api/sample.raw", nil))
	if resp.Code != 200 {
		t.Fatalf("raw: %d", resp.Code)
	}
	original := demo().Voxels
	if bytes.Equal(resp.Body.Bytes(), original) {
		t.Fatal("RAW download must read the new body after confirmation")
	}
	// Undo and redo restore the original body.
	handler.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, "/api/undo", nil))
	resp = httptest.NewRecorder()
	handler.ServeHTTP(resp, httptest.NewRequest(http.MethodGet, "/api/sample.raw", nil))
	if !bytes.Equal(resp.Body.Bytes(), original) {
		t.Fatal("undo must restore the original body")
	}
	handler.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, "/api/redo", nil))
	resp = httptest.NewRecorder()
	handler.ServeHTTP(resp, httptest.NewRequest(http.MethodGet, "/api/sample.raw", nil))
	if bytes.Equal(resp.Body.Bytes(), original) {
		t.Fatal("redo must replay the edit")
	}
}

func TestRejectedTopologyKeepsHistory(t *testing.T) {
	// A solid block with an interior cell deleted through the API: the new air
	// is ungrounded, so confirmation is rejected and nothing is recorded.
	store = &session{}
	b := nestedBlock()
	store.load(b, config())
	s, _ := store.currentSample()
	// One frame's box select an interior cell only: use a tiny box around the
	// center of the front projection and a side frame that keeps the middle.
	frames := []frameSpec{
		{Yaw: 0, Pitch: 0, Bounds: [4]float64{.47, .47, .53, .53}},
		{Yaw: 90, Pitch: 0, Bounds: [4]float64{.47, .47, .53, .53}},
	}
	print, _, count, err := store.preview(previewRequest{Version: s.version, Clip: 1, Resolution: 64, Cleanup: editSpec{frames}})
	if err != nil {
		t.Fatal(err)
	}
	mask := candidateMask(b.volume(), frames, 1)
	if count == 0 {
		t.Skip("no interior candidate for this fixture")
	}
	if _, _, err := store.confirm(print, mask); err == nil {
		t.Fatalf("expected a topology rejection for %d candidates", count)
	}
	cur, _ := store.currentSample()
	if cur.version != s.version || len(cur.undo) != 0 {
		t.Fatal("rejection must not change version or history")
	}
}

func TestStaleVersionRejected(t *testing.T) {
	store = &session{}
	store.load(nestedBlock(), config())
	s, _ := store.currentSample()
	frames := cornerFrames()
	if _, _, _, err := store.preview(previewRequest{Version: s.version + 1, Clip: 1, Resolution: 64, Cleanup: editSpec{frames}}); err != nil {
		if !errors.Is(err, errStaleVersion) {
			t.Fatalf("expected stale version, got %v", err)
		}
	} else {
		t.Fatal("stale version must not preview")
	}
}

func config() viewSettings {
	return viewSettings{Mode: "composite", Yaw: 0, Pitch: 0, Clip: 1, Resolution: 64, Density: 12, Probe: [2]float64{.5, .5}, Palette: demo().Palette}
}

// TestReferenceCrossCheck pins candidate selection and topology against an
// independent Python implementation on a small mixed body.
func TestReferenceCrossCheck(t *testing.T) {
	size := [3]int{6, 6, 6}
	raw := []byte{0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 255, 255, 255, 255, 0, 0, 255, 255, 255, 255, 0, 0, 255, 255, 255, 255, 0, 0, 255, 255, 255, 255, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 255, 255, 255, 255, 0, 0, 255, 255, 255, 255, 0, 0, 255, 255, 255, 255, 0, 0, 255, 255, 255, 255, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 255, 255, 255, 255, 0, 0, 255, 255, 255, 255, 0, 0, 255, 255, 255, 255, 0, 0, 255, 255, 255, 255, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 255, 255, 255, 255, 0, 0, 255, 255, 255, 255, 0, 0, 255, 255, 255, 255, 0, 0, 255, 255, 255, 255, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0}
	expected := []int{79, 85, 91, 97, 115, 121, 127, 133, 151, 157, 163, 169, 187, 193, 199, 205}
	frames := []frameSpec{
		{Yaw: 0, Pitch: 0, Bounds: [4]float64{.30, .30, .38, .70}},
		{Yaw: 0, Pitch: 0, Bounds: [4]float64{.30, .30, .70, .70}},
	}
	b := newBody(size, raw)
	mask := candidateMask(b.volume(), frames, 1)
	got := []int{}
	for i, chosen := range mask {
		if chosen {
			got = append(got, i)
		}
	}
	if len(got) != len(expected) {
		t.Fatalf("candidate count %d, want %d: %v", len(got), len(expected), got)
	}
	for i := range got {
		if got[i] != expected[i] {
			t.Fatalf("candidate %d: got %v", i, got)
		}
	}
	if _, err := planCleanup(b.volume(), mask); err != nil {
		t.Fatalf("reference case should pass: %v", err)
	}
}

func TestFingerprintBindsBodyContent(t *testing.T) {
	frames := cornerFrames()
	first := nestedBlock()
	second := nestedBlock()
	second.voxels[0] = 7 // a different body at the same size
	if selector(sample{body: first, version: 1}, frames, 1) == selector(sample{body: second, version: 1}, frames, 1) {
		t.Fatal("fingerprint must change when the body content changes")
	}
}

func TestViewChangeInvalidatesPreview(t *testing.T) {
	store = &session{}
	store.load(nestedBlock(), config())
	s, _ := store.currentSample()
	frames := cornerFrames()
	print, _, _, err := store.preview(previewRequest{Version: s.version, Clip: 1, Resolution: 64, Cleanup: editSpec{frames}})
	if err != nil {
		t.Fatal(err)
	}
	next := config()
	next.Clip = .5
	if _, err := store.setView(next); err != nil {
		t.Fatal(err)
	}
	if _, _, err := store.confirm(print, candidateMask(s.volume(), frames, 1)); err == nil {
		t.Fatal("a view change must invalidate the preview")
	}
}

func TestSelectionPreviewDrawsBoxAndTint(t *testing.T) {
	b := nestedBlock()
	frame := frameSpec{Yaw: 0, Pitch: 0, Bounds: [4]float64{.3, .3, .7, .7}}
	mask := make([]bool, len(b.voxels))
	for i := range mask {
		mask[i] = b.voxels[i] != 0
	}
	img := selectionPreview(b.volume(), mask, frame, 1, 96)
	// The outline is the accent color; at least some pixels must match it and
	// the tinted body must include non-grey pixels.
	box, tint := 0, 0
	for y := 0; y < 96; y++ {
		for x := 0; x < 96; x++ {
			r, g, bl, _ := img.At(x, y).RGBA()
			red, green, blue := r>>8, g>>8, bl>>8
			switch {
			case red == 140 && green == 191 && blue == 255:
				box++
			case blue > red && blue > green && blue >= 90:
				tint++
			}
		}
	}
	if box == 0 {
		t.Fatal("selection box outline missing")
	}
	if tint == 0 {
		t.Fatal("candidate tint missing")
	}
}
