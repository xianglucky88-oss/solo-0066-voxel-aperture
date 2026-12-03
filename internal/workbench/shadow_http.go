package workbench

import (
	_ "embed"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"time"
)

//go:embed shadow_demo.json
var shadowDemoJSON []byte

func shadowSolveHTTP(w http.ResponseWriter, r *http.Request) {
	var req ShadowRequest
	body := http.MaxBytesReader(w, r.Body, 1<<20)
	decoder := json.NewDecoder(body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&req); err != nil {
		var sizeError *http.MaxBytesError
		if errors.As(err, &sizeError) {
			replyShadow(w, http.StatusRequestEntityTooLarge, &ShadowResponse{OK: false, Kind: "invalid", Error: "请求超过 1 MiB"})
			return
		}
		replyShadow(w, http.StatusBadRequest, &ShadowResponse{OK: false, Kind: "invalid", Error: "无效请求：" + err.Error()})
		return
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		replyShadow(w, http.StatusBadRequest, &ShadowResponse{OK: false, Kind: "invalid", Error: "请求必须只有一个 JSON 对象"})
		return
	}
	start := time.Now()
	out, err := solveShadowRequest(req)
	if err != nil {
		var se *shadowError
		if errors.As(err, &se) {
			status := http.StatusUnprocessableEntity
			if se.kind == "invalid" {
				status = http.StatusBadRequest
			}
			replyShadow(w, status, &ShadowResponse{OK: false, Kind: se.kind, Error: se.msg})
			return
		}
		replyShadow(w, http.StatusInternalServerError, &ShadowResponse{OK: false, Kind: "error", Error: "求解失败：" + err.Error()})
		return
	}
	out.ElapsedMS = time.Since(start).Milliseconds()
	replyShadow(w, http.StatusOK, out)
}

func shadowDemoHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(shadowDemoJSON)
}

func replyShadow(w http.ResponseWriter, status int, v *ShadowResponse) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
