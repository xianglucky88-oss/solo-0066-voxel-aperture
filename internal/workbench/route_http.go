package workbench

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
)

var (
	errRouteInfeasible = errors.New("当前输入不存在可行路线，浏览与拾取已停用")
	errPixelRange      = errors.New("拾取像素超出画面范围")
)

func decodeRoute(w http.ResponseWriter, r *http.Request, dst any) bool {
	body := http.MaxBytesReader(w, r.Body, 16<<20)
	decoder := json.NewDecoder(body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(dst); err != nil {
		var sizeError *http.MaxBytesError
		if errors.As(err, &sizeError) {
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

func routePlanHTTP(w http.ResponseWriter, r *http.Request) {
	var req routeRequest
	if !decodeRoute(w, r, &req) {
		return
	}
	if err := validateRoute(req); err != nil {
		reply(w, http.StatusUnprocessableEntity, map[string]string{"error": err.Error()})
		return
	}
	reply(w, http.StatusOK, planRoute(req))
}

func routeFrameHTTP(w http.ResponseWriter, r *http.Request) {
	var req frameRequest
	if !decodeRoute(w, r, &req) {
		return
	}
	if err := validateRoute(req.routeRequest); err != nil {
		reply(w, http.StatusUnprocessableEntity, map[string]string{"error": err.Error()})
		return
	}
	plan := planRoute(req.routeRequest)
	if !plan.Feasible {
		reply(w, http.StatusUnprocessableEntity, map[string]string{"error": errRouteInfeasible.Error(), "reason": plan.Reason})
		return
	}
	frame, err := buildFrame(req, plan)
	if err != nil {
		reply(w, http.StatusUnprocessableEntity, map[string]string{"error": err.Error()})
		return
	}
	reply(w, http.StatusOK, frame)
}
