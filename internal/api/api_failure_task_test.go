package api

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

// A failed API request is an auto-filed bug like any other: it carries the
// same tags, so it's counted, filtered and routed with the rest.
func TestAPIFailureTaskIsTaggedAsAutoFiledBug(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/api/v1/projects", nil)
	task := apiFailureTask(req, http.StatusInternalServerError, "GET /api/v1/projects 500")

	tags := map[string]bool{}
	for _, tag := range task.Tags {
		tags[tag] = true
	}
	for _, want := range []string{"auto-filed", "api-failure"} {
		if !tags[want] {
			t.Errorf("API-failure task tags %v lack %q", task.Tags, want)
		}
	}
	if task.Priority != 0 {
		t.Errorf("Priority = %d, want 0", task.Priority)
	}
}
