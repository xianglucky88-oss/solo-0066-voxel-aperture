package workbench

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"time"
)

// detectorRunHTTP handles POST /api/detector/run and synonym routes. The
// request may use the canonical DetectorRequest JSON or the lenient wire
// aliases decoded by DecodeDetectorRequestJSON.
func detectorRunHTTP(w http.ResponseWriter, r *http.Request) {
	body := http.MaxBytesReader(w, r.Body, 256<<20)
	raw, err := io.ReadAll(body)
	if err != nil {
		var sizeError *http.MaxBytesError
		if errors.As(err, &sizeError) {
			replyDetectorError(w, http.StatusRequestEntityTooLarge, "invalid", "JSON/RAW 请求超过 256 MiB")
			return
		}
		replyDetectorError(w, http.StatusBadRequest, "invalid", "读取请求失败："+err.Error())
		return
	}
	req, err := DecodeDetectorRequestJSON(raw)
	if err != nil {
		replyDetectorError(w, http.StatusBadRequest, "invalid", err.Error())
		return
	}
	start := time.Now()
	out, err := SolveDetectorRequest(*req)
	if err != nil {
		var de *detectorError
		if errors.As(err, &de) {
			replyDetectorError(w, http.StatusBadRequest, de.kind, de.msg)
			return
		}
		replyDetectorError(w, http.StatusInternalServerError, "error", "探测器对照失败："+err.Error())
		return
	}
	out.ElapsedMS = time.Since(start).Milliseconds()
	reply(w, http.StatusOK, out)
}

func detectorDemoHTTP(w http.ResponseWriter, _ *http.Request) {
	req, err := detectorDemoRequest()
	if err != nil {
		replyDetectorError(w, http.StatusInternalServerError, "error", "演示数据生成失败："+err.Error())
		return
	}
	reply(w, http.StatusOK, req)
}

func replyDetectorError(w http.ResponseWriter, status int, kind, msg string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"ok":    false,
		"kind":  kind,
		"error": msg,
	})
}

var detectorRouteAliases = []string{
	"/api/detector/compare",
	"/api/detector/solve",
	"/api/detector/analyze",
	"/api/detector-calibration/run",
	"/api/calibration/detector",
	"/api/detector/projection",
}

var detectorDemoAliases = []string{
	"/api/detector/example",
	"/api/detector/sample",
}
