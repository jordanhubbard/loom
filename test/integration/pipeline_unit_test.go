package integration

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jordanhubbard/loom/internal/dispatch"
	"github.com/jordanhubbard/loom/internal/projectagent"
	"github.com/jordanhubbard/loom/pkg/models"
)

// TestPipeline_AutoFileToRoute tests that auto-filed bugs get routed correctly.
func TestPipeline_AutoFileToRoute(t *testing.T) {
	router := dispatch.NewAutoBugRouter()

	tests := []struct {
		name        string
		bead        *models.Task
		wantRoute   bool
		wantPersona string
	}{
		{
			name: "frontend JS error routes to web-designer",
			bead: &models.Task{
				Title:       "[auto-filed] [frontend] ReferenceError: apiCall is not defined",
				Description: "Stack trace:\nat app.js:3769:45\nat loadMotivations",
				Tags:        []string{"auto-filed", "frontend", "js_error"},
			},
			wantRoute:   true,
			wantPersona: "web-designer",
		},
		{
			name: "backend Go panic routes to backend-engineer",
			bead: &models.Task{
				Title:       "[auto-filed] [backend] panic: runtime error: nil pointer dereference",
				Description: "goroutine 1 [running]",
				Tags:        []string{"auto-filed", "backend"},
			},
			wantRoute:   true,
			wantPersona: "backend-engineer",
		},
		{
			name: "API 500 error routes to backend-engineer",
			bead: &models.Task{
				Title:       "[auto-filed] [frontend] API Error: 500 Internal Server Error",
				Description: "POST /api/v1/beads returned 500",
				Tags:        []string{"auto-filed"},
			},
			wantRoute:   true,
			wantPersona: "backend-engineer",
		},
		{
			name: "build failure routes to devops-engineer",
			bead: &models.Task{
				Title:       "[auto-filed] build failed - Docker compilation error",
				Description: "Dockerfile:34 - RUN go build failed",
				Tags:        []string{"auto-filed", "build"},
			},
			wantRoute:   true,
			wantPersona: "devops-engineer",
		},
		{
			name: "already triaged bug is not re-routed",
			bead: &models.Task{
				Title: "[backend-engineer] [auto-filed] panic in handler",
				Tags:  []string{"auto-filed"},
			},
			wantRoute: false,
		},
		{
			name: "non-auto-filed bug is not routed",
			bead: &models.Task{
				Title: "Regular bug report",
			},
			wantRoute: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			info := router.AnalyzeBugForRouting(tt.bead)
			if info.ShouldRoute != tt.wantRoute {
				t.Errorf("ShouldRoute = %v, want %v (reason: %s)", info.ShouldRoute, tt.wantRoute, info.RoutingReason)
			}
			if tt.wantRoute && info.PersonaHint != tt.wantPersona {
				t.Errorf("PersonaHint = %q, want %q", info.PersonaHint, tt.wantPersona)
			}
			if tt.wantRoute && !strings.Contains(info.UpdatedTitle, "["+tt.wantPersona+"]") {
				t.Errorf("UpdatedTitle %q should contain [%s]", info.UpdatedTitle, tt.wantPersona)
			}
		})
	}
}

// TestPipeline_AgentCanCreateAndCloseBeads tests that the agent can interact with
// the control plane to create and close beads.
func TestPipeline_AgentCanCreateAndCloseBeads(t *testing.T) {
	createdBeads := make(map[string]map[string]interface{})
	closedBeads := make(map[string]string)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/beads":
			var body map[string]interface{}
			json.NewDecoder(r.Body).Decode(&body)
			id := "bead-" + body["title"].(string)[:10]
			createdBeads[id] = body
			w.WriteHeader(http.StatusCreated)
			json.NewEncoder(w).Encode(map[string]string{"id": id})

		case r.Method == http.MethodPut && strings.HasPrefix(r.URL.Path, "/api/v1/beads/"):
			beadID := strings.TrimPrefix(r.URL.Path, "/api/v1/beads/")
			var body map[string]interface{}
			json.NewDecoder(r.Body).Decode(&body)
			if ctx, ok := body["context"].(map[string]interface{}); ok {
				closedBeads[beadID] = ctx["close_reason"].(string)
			}
			w.WriteHeader(http.StatusOK)

		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	agent, err := projectagent.New(projectagent.Config{
		ProjectID:       "test-proj",
		ControlPlaneURL: srv.URL,
		WorkDir:         t.TempDir(),
	})
	if err != nil {
		t.Fatalf("failed to create agent: %v", err)
	}

	ctx := context.Background()

	// Step 1: Agent files a separate bug it found while fixing this one
	output, err := agent.ExportedCreateBead(ctx, map[string]interface{}{
		"title":       "Nil pointer in sibling handler",
		"description": "Same missing nil check as bug-001, in handleTask",
		"type":        "bug",
		"priority":    float64(1),
		"tags":        []interface{}{"bug"},
	})
	if err != nil {
		t.Fatalf("create bead failed: %v", err)
	}
	t.Logf("Created bead: %s", output)
	if len(createdBeads) != 1 {
		t.Fatalf("expected 1 created bead, got %d", len(createdBeads))
	}

	// Verify the bead has the right properties
	for _, bead := range createdBeads {
		if bead["type"] != "bug" {
			t.Errorf("expected type 'bug', got %v", bead["type"])
		}
		if bead["project_id"] != "test-proj" {
			t.Errorf("expected project_id 'test-proj', got %v", bead["project_id"])
		}
	}

	// Step 2: Agent closes the original bug bead
	_, err = agent.ExportedCloseBead(ctx, map[string]interface{}{
		"bead_id": "bug-001",
		"reason":  "Fixed: nil pointer guard added in handler.go",
	})
	if err != nil {
		t.Fatalf("close bead failed: %v", err)
	}
	if closedBeads["bug-001"] != "Fixed: nil pointer guard added in handler.go" {
		t.Errorf("unexpected close reason: %v", closedBeads["bug-001"])
	}
}

// TestPipeline_AgentVerifyAction tests the agent can run project verification.
func TestPipeline_AgentVerifyAction(t *testing.T) {
	workDir := t.TempDir()
	os.WriteFile(filepath.Join(workDir, "Makefile"), []byte("test:\n\techo ok"), 0644)

	agent, err := projectagent.New(projectagent.Config{
		ProjectID:       "test-proj",
		ControlPlaneURL: "http://localhost:9999",
		WorkDir:         workDir,
	})
	if err != nil {
		t.Fatalf("failed to create agent: %v", err)
	}

	output, err := agent.ExportedVerify(context.Background(), map[string]interface{}{
		"command": "echo ALL_TESTS_PASS",
	})
	if err != nil {
		t.Fatalf("verify failed: %v", err)
	}
	if !strings.Contains(output, "ALL_TESTS_PASS") {
		t.Errorf("expected 'ALL_TESTS_PASS' in output: %s", output)
	}
}
