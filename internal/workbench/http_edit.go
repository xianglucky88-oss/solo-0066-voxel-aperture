package workbench

import (
	"errors"
	"net/http"
)

// previewRequest names the sample version and the two frames/boxes. The server
// ignores any client-sent cells and recomputes candidates from its own body.
type previewRequest struct {
	Version    int      `json:"version"`
	Clip       float64  `json:"clip"`
	Resolution int      `json:"resolution"`
	Cleanup    editSpec `json:"cleanup"`
}

func (p previewRequest) validate() error {
	if err := validateFrames(p.Cleanup.Frames, p.Clip); err != nil {
		return err
	}
	if p.Clip < .05 || p.Clip > 1 {
		return errors.New("Z 轴保留比例需在 0.05–1")
	}
	if p.Resolution < 32 || p.Resolution > 320 {
		return errors.New("输出宽高需在 32–320")
	}
	return nil
}

// previewHTTP renders both selection views from the current body and records
// the single open preview. It writes no history and does not change the body.
func previewHTTP(w http.ResponseWriter, r *http.Request) {
	var req previewRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	if err := req.validate(); err != nil {
		reply(w, http.StatusUnprocessableEntity, map[string]string{"error": err.Error()})
		return
	}
	s, err := store.currentSample()
	if err != nil {
		reply(w, http.StatusConflict, map[string]string{"error": err.Error()})
		return
	}
	print, previews, count, err := store.preview(req)
	if err != nil {
		status := http.StatusUnprocessableEntity
		if errors.Is(err, errStaleVersion) {
			status = http.StatusConflict
		}
		reply(w, status, map[string]string{"error": err.Error()})
		return
	}
	s, err = store.currentSample()
	if err != nil {
		reply(w, http.StatusConflict, map[string]string{"error": err.Error()})
		return
	}
	respondSample(w, s, "", map[string]any{
		"fingerprint": print,
		"previews":    previews,
		"candidates":  count,
	})
}

type confirmRequest struct {
	Version     int      `json:"version"`
	Clip        float64  `json:"clip"`
	Fingerprint string   `json:"fingerprint"`
	Cleanup     editSpec `json:"cleanup"`
}

func (c confirmRequest) validate() error {
	if err := validateFrames(c.Cleanup.Frames, c.Clip); err != nil {
		return err
	}
	if c.Clip < .05 || c.Clip > 1 {
		return errors.New("Z 轴保留比例需在 0.05–1")
	}
	return nil
}

// confirmHTTP applies the whole candidate batch exactly once. Empty selection,
// topology failure and stale previews all leave body and history unchanged.
func confirmHTTP(w http.ResponseWriter, r *http.Request) {
	var req confirmRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	if err := req.validate(); err != nil {
		reply(w, http.StatusUnprocessableEntity, map[string]string{"error": err.Error()})
		return
	}
	if req.Version == 0 {
		reply(w, http.StatusBadRequest, map[string]string{"error": "确认需要样品版本"})
		return
	}
	s, err := store.currentSample()
	if err != nil {
		reply(w, http.StatusConflict, map[string]string{"error": err.Error()})
		return
	}
	if req.Version != s.version {
		reply(w, http.StatusConflict, map[string]string{"error": errStaleVersion.Error()})
		return
	}
	if req.Fingerprint == "" {
		reply(w, http.StatusConflict, map[string]string{"error": errStalePreview.Error()})
		return
	}
	mask := candidateMask(s.volume(), req.Cleanup.Frames, req.Clip)
	s, applied, err := store.confirm(req.Fingerprint, mask)
	if err != nil {
		status := http.StatusUnprocessableEntity
		if errors.Is(err, errStalePreview) {
			status = http.StatusConflict
		}
		body := map[string]string{"error": err.Error()}
		if !errors.Is(err, errStalePreview) {
			body["rejected"] = err.Error()
		}
		reply(w, status, body)
		return
	}
	if !applied {
		reply(w, http.StatusUnprocessableEntity, map[string]string{"error": errNoCandidates.Error(), "rejected": errNoCandidates.Error()})
		return
	}
	respondSample(w, s, "已确认并记录历史", map[string]any{"candidates": candidateCount(mask)})
}
