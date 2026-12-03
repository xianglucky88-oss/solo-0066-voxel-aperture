package workbench

import (
	_ "embed"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"time"
)

//go:embed mold_demo.json
var moldDemoJSON []byte

func moldSolveHTTP(w http.ResponseWriter, r *http.Request) {
	var req MoldRequest
	if !decodeMoldBody(w, r, &req) {
		return
	}
	start := time.Now()
	out, err := solveMold(req)
	if err != nil {
		writeMoldError(w, err)
		return
	}
	out.ElapsedMS = time.Since(start).Milliseconds()
	reply(w, http.StatusOK, out)
}

func moldVerifyHTTP(w http.ResponseWriter, r *http.Request) {
	var req MoldVerifyRequest
	if !decodeMoldBody(w, r, &req) {
		return
	}
	out, err := verifyExternal(req)
	if err != nil {
		writeMoldError(w, err)
		return
	}
	reply(w, http.StatusOK, out)
}

func moldDemoHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(moldDemoJSON)
}

// decodeMoldBody 解码单个 JSON 对象；RAW 字段是 Base64 字符串，由 []byte 自动解码。
func decodeMoldBody(w http.ResponseWriter, r *http.Request, dst any) bool {
	body := http.MaxBytesReader(w, r.Body, 4<<20)
	decoder := json.NewDecoder(body)
	if err := decoder.Decode(dst); err != nil {
		var sizeError *http.MaxBytesError
		if errors.As(err, &sizeError) {
			reply(w, http.StatusRequestEntityTooLarge, map[string]any{"ok": false, "kind": "invalid", "error": "请求超过 4 MiB"})
			return false
		}
		reply(w, http.StatusBadRequest, map[string]any{"ok": false, "kind": "invalid", "error": "无效请求：" + err.Error()})
		return false
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		reply(w, http.StatusBadRequest, map[string]any{"ok": false, "kind": "invalid", "error": "请求必须只有一个 JSON 对象"})
		return false
	}
	return true
}

func writeMoldError(w http.ResponseWriter, err error) {
	var me *moldError
	if errors.As(err, &me) {
		status := http.StatusUnprocessableEntity
		if me.kind == "invalid" {
			status = http.StatusBadRequest
		}
		reply(w, status, map[string]any{"ok": false, "kind": me.kind, "error": me.msg})
		return
	}
	reply(w, http.StatusInternalServerError, map[string]any{"ok": false, "kind": "error", "error": "模具求解失败：" + err.Error()})
}
