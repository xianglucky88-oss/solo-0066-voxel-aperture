package workbench

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestStampHTTPWorkflow(t *testing.T) {
	handler := Handler()

	// 演示端点可访问。
	demoResp := httptest.NewRecorder()
	handler.ServeHTTP(demoResp, httptest.NewRequest(http.MethodGet, "/api/stamp-demo", nil))
	if demoResp.Code != 200 {
		t.Fatalf("stamp-demo: HTTP %d", demoResp.Code)
	}

	body, err := json.Marshal(stampDemo())
	if err != nil {
		t.Fatal(err)
	}
	resp := httptest.NewRecorder()
	handler.ServeHTTP(resp, httptest.NewRequest(http.MethodPost, "/api/stamp", bytes.NewReader(body)))
	if resp.Code != 200 {
		t.Fatalf("stamp: HTTP %d %s", resp.Code, resp.Body)
	}
	var out stampResult
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatal(err)
	}
	if !out.Feasible || out.SpareUsed != 1 || len(out.Diagram) == 0 {
		t.Fatalf("贴装响应异常：%+v", out)
	}

	// 未知字段应被拒绝。
	bad := httptest.NewRecorder()
	handler.ServeHTTP(bad, httptest.NewRequest(http.MethodPost, "/api/stamp", bytes.NewBufferString(`{"bogus":1}`)))
	if bad.Code != 400 {
		t.Fatalf("非法输入应 400，得到 %d", bad.Code)
	}
}
