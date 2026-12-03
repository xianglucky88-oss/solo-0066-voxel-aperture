package workbench

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
)

func decodeJSON(w http.ResponseWriter, r *http.Request, target any) bool {
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<20))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			reply(w, http.StatusRequestEntityTooLarge, map[string]string{"error": "JSON 超过 16 MiB"})
			return false
		}
		reply(w, http.StatusBadRequest, map[string]string{"error": "无效请求：" + err.Error()})
		return false
	}
	if decoder.Decode(new(any)) != io.EOF {
		reply(w, http.StatusBadRequest, map[string]string{"error": "请求必须只有一个 JSON 对象"})
		return false
	}
	return true
}

// samplePayload is what every sample endpoint returns: the render of the
// current body plus the version and history flags the browser mirrors. Voxels
// stay on the server; the RAW download reads them from there.
func samplePayload(s sample, out result, note string) map[string]any {
	payload := map[string]any{
		"render":     out.Render,
		"slice":      out.Slice,
		"histogram":  out.Histogram,
		"probe":      out.Probe,
		"size":       s.size,
		"version":    s.version,
		"undo":       s.canUndo(),
		"redo":       s.canRedo(),
		"rejected":   "",
		"candidates": 0,
		"raw":        "/api/sample.raw",
	}
	if note != "" {
		payload["note"] = note
	}
	return payload
}

func renderSample(s sample, r request) (result, error) {
	r.Size, r.Voxels = s.size, s.voxels
	return renderResult(s.volume(), r)
}

func respondSample(w http.ResponseWriter, s sample, note string, extra map[string]any) {
	out, err := renderSample(s, s.view.request())
	if err != nil {
		reply(w, http.StatusUnprocessableEntity, map[string]string{"error": err.Error()})
		return
	}
	payload := samplePayload(s, out, note)
	for key, value := range extra {
		payload[key] = value
	}
	reply(w, http.StatusOK, payload)
}

func loadHTTP(w http.ResponseWriter, r *http.Request) {
	var req request
	if !decodeJSON(w, r, &req) {
		return
	}
	if err := validate(req); err != nil {
		reply(w, http.StatusUnprocessableEntity, map[string]string{"error": err.Error()})
		return
	}
	respondSample(w, store.load(newBody(req.Size, req.Voxels), req.view()), "", nil)
}

func viewHTTP(w http.ResponseWriter, r *http.Request) {
	var req viewSettings
	if !decodeJSON(w, r, &req) {
		return
	}
	if err := validateRender(req.request()); err != nil {
		reply(w, http.StatusUnprocessableEntity, map[string]string{"error": err.Error()})
		return
	}
	s, err := store.setView(req)
	if err != nil {
		reply(w, http.StatusConflict, map[string]string{"error": err.Error()})
		return
	}
	respondSample(w, s, "", nil)
}

func undoHTTP(w http.ResponseWriter, r *http.Request) { stepHTTP(w, r, store.undo, "已撤销") }
func redoHTTP(w http.ResponseWriter, r *http.Request) { stepHTTP(w, r, store.redo, "已重做") }

// stepHTTP undoes or redoes one body. Both are body changes: they bump the
// version and therefore invalidate any open preview.
func stepHTTP(w http.ResponseWriter, r *http.Request, step func() (sample, error), note string) {
	s, err := step()
	if err != nil {
		reply(w, http.StatusConflict, map[string]string{"error": err.Error()})
		return
	}
	respondSample(w, s, note, nil)
}

// rawHTTP serves the current body: the original data until a confirmed edit
// replaces it, then the edited data. The version header ties the download to
// the sample the browser shows.
func rawHTTP(w http.ResponseWriter, r *http.Request) {
	s, err := store.currentSample()
	if err != nil {
		reply(w, http.StatusConflict, map[string]string{"error": err.Error()})
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", "attachment; filename=sample.raw")
	w.Header().Set("X-Sample-Version", strconv.Itoa(s.version))
	w.Header().Set("X-Sample-Size", sizeHeader(s.size))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(s.voxels)
}

func sizeHeader(size [3]int) string {
	return strconv.Itoa(size[0]) + "x" + strconv.Itoa(size[1]) + "x" + strconv.Itoa(size[2])
}
