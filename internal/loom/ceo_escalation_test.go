package loom

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/jordanhubbard/loom/pkg/config"
	"github.com/jordanhubbard/loom/pkg/models"
)

func newTestLoom(t *testing.T) (*Loom, string) {
	t.Helper()

	tmp, err := os.MkdirTemp("", "loom-ceo-*")
	if err != nil {
		t.Fatalf("failed to create temp dir: %v", err)
	}

	// Create subdirectories for test isolation
	keysDir := tmp + "/keys"
	srcDir := tmp + "/src"
	if err := os.MkdirAll(keysDir, 0755); err != nil {
		t.Fatalf("failed to create keys dir: %v", err)
	}
	if err := os.MkdirAll(srcDir, 0755); err != nil {
		t.Fatalf("failed to create src dir: %v", err)
	}

	cfg := &config.Config{
		Agents: config.AgentsConfig{MaxConcurrent: 1, DefaultPersonaPath: "./personas", HeartbeatInterval: 10 * time.Second, FileLockTimeout: 10 * time.Minute},
		Tasks:  config.TasksConfig{Backend: "memory"},
		Temporal: config.TemporalConfig{
			Host: "",
		},
		Database: config.DatabaseConfig{Type: "postgres"},
		Git: config.GitConfig{
			ProjectKeyDir: keysDir,
		},
	}

	a, err := New(cfg)
	if err != nil {
		t.Fatalf("failed to create loom: %v", err)
	}

	return a, tmp
}

// ceoTestProject creates a project so it gets an in-memory tracker; tasks
// can only be filed in an attached project.
func ceoTestProject(t *testing.T, a *Loom) string {
	t.Helper()
	p, err := a.CreateProject("ceo-test", ".", "main", nil)
	if err != nil {
		t.Fatalf("failed to create project: %v", err)
	}
	return p.ID
}

// Approve means "go ahead", not "done": the bead reopens with its owner.
func TestCEODecisionApproveReopensParentBeadForOwner(t *testing.T) {
	a, tmp := newTestLoom(t)
	defer os.RemoveAll(tmp)

	bead, err := a.TaskService().CreateTask("Test bead", "", models.TaskPriorityP2, "task", ceoTestProject(t, a))
	if err != nil {
		t.Fatalf("failed to create bead: %v", err)
	}

	decision, err := a.EscalateBeadToCEO(bead.ID, "loop", "agent-1")
	if err != nil {
		t.Fatalf("failed to escalate: %v", err)
	}

	if err := a.MakeDecision(decision.ID, "user-test", "approve", "ok"); err != nil {
		t.Fatalf("failed to make decision: %v", err)
	}

	updated, _ := a.TaskService().GetTask(bead.ID)
	if updated.Status != models.TaskStatusOpen {
		t.Fatalf("expected bead open, got %s", updated.Status)
	}
	if updated.Context["owner_agent"] != "agent-1" {
		t.Fatalf("expected owner agent-1, got %q", updated.Context["owner_agent"])
	}
}

// Deny means we're not doing it: close with the reason instead of bouncing
// the bead to another agent.
func TestCEODecisionDenyClosesParentBead(t *testing.T) {
	a, tmp := newTestLoom(t)
	defer os.RemoveAll(tmp)

	bead, err := a.TaskService().CreateTask("Test bead", "", models.TaskPriorityP2, "task", ceoTestProject(t, a))
	if err != nil {
		t.Fatalf("failed to create bead: %v", err)
	}
	_ = a.TaskService().UpdateTask(bead.ID, map[string]interface{}{
		"assigned_to": "agent-1",
		"status":      models.TaskStatusInProgress,
	})

	decision, err := a.EscalateBeadToCEO(bead.ID, "loop", "agent-1")
	if err != nil {
		t.Fatalf("failed to escalate: %v", err)
	}

	if err := a.MakeDecision(decision.ID, "user-test", "deny", "no"); err != nil {
		t.Fatalf("failed to make decision: %v", err)
	}

	updated, _ := a.TaskService().GetTask(bead.ID)
	if updated.Status != models.TaskStatusClosed {
		t.Fatalf("expected bead closed, got %s", updated.Status)
	}
	if updated.Context["close_reason"] != "denied: no" {
		t.Fatalf("expected close_reason to carry the denial, got %q", updated.Context["close_reason"])
	}
}

func TestCEODecisionNeedsMoreInfoReturnsToPriorOwner(t *testing.T) {
	a, tmp := newTestLoom(t)
	defer os.RemoveAll(tmp)

	bead, err := a.TaskService().CreateTask("Test bead", "", models.TaskPriorityP2, "task", ceoTestProject(t, a))
	if err != nil {
		t.Fatalf("failed to create bead: %v", err)
	}

	decision, err := a.EscalateBeadToCEO(bead.ID, "missing info", "agent-42")
	if err != nil {
		t.Fatalf("failed to escalate: %v", err)
	}

	if err := a.MakeDecision(decision.ID, "user-test", "needs_more_info", "gather logs"); err != nil {
		t.Fatalf("failed to make decision: %v", err)
	}

	updated, _ := a.TaskService().GetTask(bead.ID)
	if updated.Status != models.TaskStatusOpen {
		t.Fatalf("expected bead open, got %s", updated.Status)
	}
	if updated.Context == nil || updated.Context["owner_agent"] != "agent-42" {
		t.Fatalf("expected bead owned by agent-42, got %v", updated.Context)
	}
}

func TestGlobalDispatcherDoesNotPanicWithNoProjects(t *testing.T) {
	a, tmp := newTestLoom(t)
	defer os.RemoveAll(tmp)

	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()

	_, _ = a.GetDispatcher().DispatchOnce(ctx, "")
}
