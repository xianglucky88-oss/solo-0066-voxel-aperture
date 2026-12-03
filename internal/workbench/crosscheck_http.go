package workbench

import (
	_ "embed"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"time"
)

//go:embed crosscheck_demo.json
var crosscheckDemoJSON []byte

func crosscheckSolveHTTP(w http.ResponseWriter, r *http.Request) {
	var req CrosscheckRequest
	body := http.MaxBytesReader(w, r.Body, 16<<20)
	decoder := json.NewDecoder(body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&req); err != nil {
		var sizeError *http.MaxBytesError
		if errors.As(err, &sizeError) {
			replyCrosscheck(w, http.StatusRequestEntityTooLarge, &CrosscheckResponse{OK: false, Kind: "invalid", Error: "JSON 超过 16 MiB"})
			return
		}
		replyCrosscheck(w, http.StatusBadRequest, &CrosscheckResponse{OK: false, Kind: "invalid", Error: "无效请求：" + err.Error()})
		return
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		replyCrosscheck(w, http.StatusBadRequest, &CrosscheckResponse{OK: false, Kind: "invalid", Error: "请求必须只有一个 JSON 对象"})
		return
	}
	start := time.Now()
	out, err := solveCrosscheckRequest(req)
	if err != nil {
		var ce *crossError
		if errors.As(err, &ce) {
			status := http.StatusBadRequest
			if ce.kind != "invalid" {
				status = http.StatusUnprocessableEntity
			}
			replyCrosscheck(w, status, &CrosscheckResponse{OK: false, Kind: ce.kind, Error: ce.msg})
			return
		}
		replyCrosscheck(w, http.StatusInternalServerError, &CrosscheckResponse{OK: false, Kind: "error", Error: "核对失败：" + err.Error()})
		return
	}
	out.ElapsedMS = time.Since(start).Milliseconds()
	replyCrosscheck(w, http.StatusOK, out)
}

func crosscheckDemoHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(crosscheckDemoJSON)
}

func replyCrosscheck(w http.ResponseWriter, status int, v *CrosscheckResponse) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
