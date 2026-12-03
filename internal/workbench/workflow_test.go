package workbench

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestHTTPWorkflow(t *testing.T) {
	handler := Handler()
	for _, path := range []string{"/", "/app.js", "/api/demo"} {
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, path, nil))
		if response.Code != 200 || response.Body.Len() == 0 {
			t.Fatalf("%s: HTTP %d", path, response.Code)
		}
	}
	sample, err := json.Marshal(demo())
	if err != nil {
		t.Fatal(err)
	}
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/api/run", bytes.NewReader(sample)))
	if response.Code != 200 {
		t.Fatalf("run: HTTP %d %s", response.Code, response.Body)
	}
	var out result
	if err := json.NewDecoder(response.Body).Decode(&out); err != nil {
		t.Fatal(err)
	}
	total := 0
	for _, n := range out.Histogram {
		total += n
	}
	if total != 38*38*38 || len(out.Probe) < 15 || !bytes.HasPrefix(out.Render, []byte{137, 80, 78, 71}) {
		t.Fatal("invalid volume output")
	}
	bad := httptest.NewRecorder()
	handler.ServeHTTP(bad, httptest.NewRequest(http.MethodPost, "/api/run", bytes.NewBufferString(`{"unexpected":true}`)))
	if bad.Code != 400 {
		t.Fatalf("invalid input: HTTP %d", bad.Code)
	}
}

func TestInterpolationAndClip(t *testing.T) {
	v := volume{2, 2, 2, []byte{0, 0, 0, 0, 255, 255, 255, 255}}
	if value := v.interpolate(vec{.5, .5, .25}); value != .25 {
		t.Fatalf("interpolation: %v", value)
	}
	r := ray{vec{.5, .5, 2}, vec{0, 0, -1}}
	if p := projection(v, r, .25); p.x <= 0 || p.x > .25 {
		t.Fatalf("wrong clipped projection: %v", p)
	}
}

func TestBallastHTTP(t *testing.T) {
	req := demo()
	body, err := json.Marshal(req)
	if err != nil {
		t.Fatal(err)
	}
	response := httptest.NewRecorder()
	Handler().ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/api/run", bytes.NewReader(body)))
	if response.Code != 200 {
		t.Fatalf("ballast run: HTTP %d %s", response.Code, response.Body)
	}
	var out result
	if err := json.NewDecoder(response.Body).Decode(&out); err != nil {
		t.Fatal(err)
	}
	if out.Ballast == nil || !out.Ballast.Feasible {
		t.Fatalf("expected feasible ballast, got %+v", out.Ballast)
	}
	if len(out.Ballast.Poses) != 5 {
		t.Fatalf("expected 5 poses, got %d", len(out.Ballast.Poses))
	}
	for _, pose := range out.Ballast.Poses {
		if !bytes.HasPrefix(pose.Section, []byte{137, 80, 78, 71}) {
			t.Fatalf("pose %s: bad section PNG", pose.Name)
		}
	}
	if len(out.Ballast.Slots) == 0 {
		t.Fatal("no slot assignment")
	}
}
