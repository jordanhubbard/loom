package orchestrator

import (
	"testing"

	"github.com/jordanhubbard/loom/internal/tasks"
	"github.com/jordanhubbard/loom/pkg/models"
)

func TestNewTaskServiceAdapter_Nil(t *testing.T) {
	adapter := NewTaskServiceAdapter(nil)
	if adapter == nil {
		t.Fatal("expected non-nil adapter")
	}
	if adapter.svc != nil {
		t.Error("svc should be nil")
	}
}

func TestTaskServiceAdapter_CreateAndUpdate(t *testing.T) {
	svc := tasks.NewService(tasks.Options{})
	svc.SetBackend("proj-1", "proj-1", tasks.NewMemory("proj-1"))
	adapter := NewTaskServiceAdapter(svc)

	id, err := adapter.CreateBead("proj-1", "Plan step", "do the thing", "task", 1, []string{"go", "pda"}, "proj-1-parent")
	if err != nil {
		t.Fatalf("CreateBead: %v", err)
	}
	if id != "proj-1-1" {
		t.Errorf("id = %q, want proj-1-1", id)
	}
	got, err := svc.GetTask(id)
	if err != nil {
		t.Fatalf("GetTask: %v", err)
	}
	if got.Title != "Plan step" || got.Priority != models.TaskPriority(1) || got.Parent != "proj-1-parent" {
		t.Errorf("unexpected task: %+v", got)
	}
	if len(got.Tags) != 2 || got.Tags[0] != "go" || got.Tags[1] != "pda" {
		t.Errorf("tags = %v, want [go pda]", got.Tags)
	}

	if err := adapter.UpdateBead(id, map[string]interface{}{"status": "closed"}); err != nil {
		t.Fatalf("UpdateBead: %v", err)
	}
	got, err = svc.GetTask(id)
	if err != nil {
		t.Fatalf("GetTask after update: %v", err)
	}
	if got.Status != models.TaskStatusClosed {
		t.Errorf("status = %q, want closed", got.Status)
	}

	if err := adapter.UpdateBead(id, map[string]interface{}{"bogus": "x"}); err == nil {
		t.Error("expected an error for an unknown field")
	}
}
