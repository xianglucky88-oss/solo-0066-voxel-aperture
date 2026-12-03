package workbench

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"time"
)

// compareSolveHTTP 处理 POST /api/compare/solve（及若干同义路由）。
// 请求体既接受规范 CompareRequest JSON，也接受 compare_wire.go 的宽松别名。
func compareSolveHTTP(w http.ResponseWriter, r *http.Request) {
	body := http.MaxBytesReader(w, r.Body, 64<<20)
	raw, err := io.ReadAll(body)
	if err != nil {
		var sizeError *http.MaxBytesError
		if errors.As(err, &sizeError) {
			replyCompare(w, http.StatusRequestEntityTooLarge, &CompareResponse{
				OK: false, Kind: "invalid", Error: "JSON 超过 64 MiB",
			})
			return
		}
		replyCompare(w, http.StatusBadRequest, &CompareResponse{
			OK: false, Kind: "invalid", Error: "读取请求失败：" + err.Error(),
		})
		return
	}
	req, err := decodeCompareRequestJSON(raw)
	if err != nil {
		replyCompare(w, http.StatusBadRequest, &CompareResponse{
			OK: false, Kind: "invalid", Error: err.Error(),
		})
		return
	}
	start := time.Now()
	out, err := solveCompareRequest(req)
	if err != nil {
		var ce *compareError
		if errors.As(err, &ce) {
			replyCompare(w, http.StatusBadRequest, &CompareResponse{
				OK: false, Kind: ce.kind, Error: ce.msg,
			})
			return
		}
		replyCompare(w, http.StatusInternalServerError, &CompareResponse{
			OK: false, Kind: "error", Error: "比对失败：" + err.Error(),
		})
		return
	}
	out.ElapsedMS = time.Since(start).Milliseconds()
	replyCompare(w, http.StatusOK, out)
}

func compareDemoHTTP(w http.ResponseWriter, _ *http.Request) {
	reply(w, http.StatusOK, compareDemoRequest())
}

func replyCompare(w http.ResponseWriter, status int, v *CompareResponse) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// compareRouteAliases 是同一求解器的同义 HTTP 入口（规范入口
// /api/compare/solve 单独注册，此处只放额外别名），覆盖不同调用方命名习惯。
var compareRouteAliases = []string{
	"/api/rect/solve",
	"/api/rectangle/solve",
	"/api/rectangles/solve",
	"/api/weights/solve",
	"/api/variance/solve",
	"/api/reconcile/solve",
}

var compareDemoAliases = []string{
	"/api/rect/demo",
	"/api/rectangle/demo",
	"/api/weights/demo",
}
