package api

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/jordanhubbard/loom/internal/dispatch"
)

// A failed API request is an auto-filed bug like any other, so the auto-bug
// router has to pick it up and send it to a backend engineer.
func TestAPIFailureTaskIsRoutedAsAutoFiledBug(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/api/v1/projects", nil)
	task := apiFailureTask(req, http.StatusInternalServerError, "GET /api/v1/projects 500")

	info := dispatch.NewAutoBugRouter().AnalyzeBugForRouting(task)
	if !info.ShouldRoute {
		t.Fatalf("API-failure task was not routed: %s (tags %v)", info.RoutingReason, task.Tags)
	}
	if info.PersonaHint != "backend-engineer" {
		t.Errorf("PersonaHint = %q, want backend-engineer", info.PersonaHint)
	}
}
