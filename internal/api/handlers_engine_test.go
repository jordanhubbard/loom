package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestEngineEndpointsSayWhenTheEngineIsOff(t *testing.T) {
	s := newTestServerWithApp()
	for _, tc := range []struct{ method, path, body string }{
		{http.MethodGet, "/api/v1/beads/loom-1/run", ""},
		{http.MethodPost, "/api/v1/beads/loom-1/unblock", `{"reason":"x"}`},
		{http.MethodPost, "/api/v1/beads/loom-1/reassign", `{"agent_id":"a1"}`},
		{http.MethodGet, "/api/v1/engine/runs?project=loom", ""},
		{http.MethodGet, "/api/v1/engine/projects/loom", ""},
	} {
		req := httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body))
		w := httptest.NewRecorder()
		if strings.HasPrefix(tc.path, "/api/v1/engine") {
			s.handleEngine(w, req)
		} else {
			s.handleBead(w, req)
		}
		if w.Code != http.StatusServiceUnavailable {
			t.Errorf("%s %s = %d %s; want 503", tc.method, tc.path, w.Code, w.Body.String())
		}
	}
}

func TestReassignNeedsAnAgent(t *testing.T) {
	s := newTestServerWithApp()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/beads/loom-1/reassign", strings.NewReader(`{}`))
	w := httptest.NewRecorder()
	s.handleBead(w, req)
	if w.Code != http.StatusBadRequest {
		t.Errorf("got %d", w.Code)
	}
}
