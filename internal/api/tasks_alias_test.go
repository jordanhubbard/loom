package api

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestTasksAliasReachesEveryBeadRoute(t *testing.T) {
	mux := http.NewServeMux()
	hit := ""
	mux.HandleFunc("/api/v1/beads", func(w http.ResponseWriter, r *http.Request) { hit = "list" })
	mux.HandleFunc("/api/v1/beads/", func(w http.ResponseWriter, r *http.Request) { hit = "one:" + r.URL.Path })
	mux.HandleFunc("/api/v1/beads/auto-file", func(w http.ResponseWriter, r *http.Request) { hit = "auto-file" })
	mux.Handle("/api/v1/tasks", tasksAlias(mux))
	mux.Handle("/api/v1/tasks/", tasksAlias(mux))

	for path, want := range map[string]string{
		"/api/v1/tasks":           "list",
		"/api/v1/tasks/loom-7":    "one:/api/v1/beads/loom-7",
		"/api/v1/tasks/auto-file": "auto-file",
	} {
		hit = ""
		mux.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, path, nil))
		if hit != want {
			t.Errorf("%s → %q, want %q", path, hit, want)
		}
	}
}

func TestIsAgentBranch(t *testing.T) {
	for ref, want := range map[string]bool{
		"refs/heads/bead/loom-7": true,
		"agent/fix-ci":           true,
		"feature/login":          false,
	} {
		if isAgentBranch(ref) != want {
			t.Errorf("isAgentBranch(%q) != %v", ref, want)
		}
	}
}
