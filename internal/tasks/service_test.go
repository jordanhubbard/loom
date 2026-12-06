package tasks

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/jordanhubbard/loom/pkg/models"
)

func newSvc(t *testing.T, projects ...string) (*Service, map[string]*Memory) {
	t.Helper()
	s := NewService(Options{CacheTTL: time.Hour})
	mems := map[string]*Memory{}
	for _, p := range projects {
		m := NewMemory(p)
		mems[p] = m
		s.SetBackend(p, p, m)
	}
	return s, mems
}

func TestCreateGetRoutesByPrefix(t *testing.T) {
	s, _ := newSvc(t, "alpha", "alpha-web")
	a, err := s.CreateTask("a", "", models.TaskPriorityP1, "task", "alpha")
	if err != nil {
		t.Fatal(err)
	}
	w, err := s.CreateTask("w", "", models.TaskPriorityP1, "", "alpha-web")
	if err != nil {
		t.Fatal(err)
	}
	if a.ID != "alpha-1" || w.ID != "alpha-web-1" {
		t.Fatalf("ids = %s, %s", a.ID, w.ID)
	}
	if w.Type != "task" || w.Status != models.TaskStatusOpen {
		t.Errorf("defaults not applied: type=%q status=%q", w.Type, w.Status)
	}

	// A fresh service with no cache must route by the longest prefix.
	s.mu.Lock()
	s.owner = map[string]string{}
	s.cache = map[string]*models.Task{}
	s.mu.Unlock()
	got, err := s.GetTask("alpha-web-1")
	if err != nil || got.ProjectID != "alpha-web" {
		t.Fatalf("GetTask(alpha-web-1) = %+v, %v", got, err)
	}
	if _, err := s.GetTask("nope-1"); !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown prefix: want ErrNotFound, got %v", err)
	}
}

func TestCreateValidates(t *testing.T) {
	s, _ := newSvc(t, "p")
	if _, err := s.CreateTask("  ", "", 0, "", "p"); err == nil {
		t.Error("empty title should fail")
	}
	if _, err := s.CreateTask("x", "", 0, "", "unattached"); !errors.Is(err, ErrNoBackend) {
		t.Errorf("unattached project: want ErrNoBackend, got %v", err)
	}
	if ready, err := s.GetReadyTasks("unattached"); err != nil || len(ready) != 0 {
		t.Errorf("unattached project ready = %v, %v; want empty, nil", ready, err)
	}
}

func TestClaimSeesOtherInstancesClaims(t *testing.T) {
	s, mems := newSvc(t, "p")
	tk, _ := s.CreateTask("x", "", 0, "", "p")

	// Another Loom instance claims it directly in the tracker.
	other := "agent-elsewhere"
	if _, err := mems["p"].Update(context.Background(), tk.ID, Patch{AssignedTo: &other}); err != nil {
		t.Fatal(err)
	}
	if err := s.ClaimTask(tk.ID, "agent-here"); !errors.Is(err, ErrAlreadyClaimed) {
		t.Fatalf("want ErrAlreadyClaimed despite stale cache, got %v", err)
	}
	if err := s.ClaimTask(tk.ID, other); err != nil {
		t.Fatalf("re-claim by owner: %v", err)
	}
	got, _ := s.GetTask(tk.ID)
	if got.Status != models.TaskStatusInProgress {
		t.Errorf("claimed task status = %s", got.Status)
	}
}

func TestReadyRespectsBlockers(t *testing.T) {
	s, _ := newSvc(t, "p")
	blocker, _ := s.CreateTask("blocker", "", 0, "", "p")
	child, _ := s.CreateTask("child", "", 0, "", "p")
	if err := s.AddDependency(child.ID, blocker.ID, "blocks"); err != nil {
		t.Fatal(err)
	}
	ready, err := s.GetReadyTasks("p")
	if err != nil {
		t.Fatal(err)
	}
	if len(ready) != 1 || ready[0].ID != blocker.ID {
		t.Fatalf("ready = %v, want only the blocker", ids(ready))
	}

	if err := s.UpdateTask(blocker.ID, map[string]interface{}{"status": "closed"}); err != nil {
		t.Fatal(err)
	}
	ready, _ = s.GetReadyTasks("p")
	if len(ready) != 1 || ready[0].ID != child.ID {
		t.Fatalf("after closing blocker, ready = %v, want the child", ids(ready))
	}

	g, err := s.GetWorkGraph("p")
	if err != nil || len(g.Tasks) != 1 {
		t.Fatalf("work graph = %+v, %v", g, err)
	}
}

func TestCacheSeesExternalChangesAfterRefresh(t *testing.T) {
	s, mems := newSvc(t, "p")
	if _, err := s.List(Filter{ProjectID: "p"}); err != nil {
		t.Fatal(err)
	}
	// A person files an issue directly in the tracker.
	if _, err := mems["p"].Create(context.Background(), &models.Task{Title: "filed by hand", ProjectID: "p"}); err != nil {
		t.Fatal(err)
	}
	before, _ := s.List(Filter{ProjectID: "p"})
	if len(before) != 0 {
		t.Fatalf("cache within TTL should not see it yet, got %d", len(before))
	}
	s.Refresh("p")
	after, _ := s.List(Filter{ProjectID: "p"})
	if len(after) != 1 {
		t.Fatalf("after Refresh, want 1 task, got %d", len(after))
	}

	// Closed elsewhere: disappears from the open list after refresh.
	closed := models.TaskStatusClosed
	if _, err := mems["p"].Update(context.Background(), after[0].ID, Patch{Status: &closed}); err != nil {
		t.Fatal(err)
	}
	s.Refresh("p")
	if open, _ := s.List(Filter{ProjectID: "p"}); len(open) != 0 {
		t.Errorf("task closed in the tracker is still listed as open")
	}
	all, _ := s.List(Filter{ProjectID: "p", AllStatus: true})
	if len(all) != 1 {
		t.Errorf("AllStatus should go to the backend and include closed, got %d", len(all))
	}
}

func TestUpdateTaskRejectsUnknownFields(t *testing.T) {
	s, _ := newSvc(t, "p")
	tk, _ := s.CreateTask("x", "", 0, "", "p")
	for _, bad := range []map[string]interface{}{
		{"parent_id": "p-9"},
		{"project_id": "other"},
		{"status": "done"},
		{"priority": 7},
		{"tags": "go"},
	} {
		if err := s.UpdateTask(tk.ID, bad); err == nil {
			t.Errorf("UpdateTask(%v) should fail", bad)
		}
	}
}

func TestUpdateTaskFieldMap(t *testing.T) {
	s, _ := newSvc(t, "p")
	tk, _ := s.CreateTask("x", "", 0, "", "p")
	due := time.Date(2026, 12, 20, 17, 0, 0, 0, time.UTC)
	err := s.UpdateTask(tk.ID, map[string]interface{}{
		"tags":     []interface{}{"go", "ci"},
		"priority": float64(1),
		"due_date": due.Format(time.RFC3339),
		"context":  map[string]string{"owner_agent": "a1", "runs": "2"},
		"comment":  "started",
	})
	if err != nil {
		t.Fatal(err)
	}
	got, _ := s.GetTask(tk.ID)
	if strings.Join(got.Tags, ",") != "go,ci" || got.Priority != 1 || got.DueDate == nil || !got.DueDate.Equal(due) {
		t.Fatalf("fields not applied: %+v", got)
	}
	if got.Context["owner_agent"] != "a1" {
		t.Errorf("context not merged: %v", got.Context)
	}

	// Empty value deletes a key; clear_due_date clears the deadline.
	if err := s.UpdateTask(tk.ID, map[string]interface{}{
		"context":        map[string]string{"runs": ""},
		"clear_due_date": true,
	}); err != nil {
		t.Fatal(err)
	}
	got, _ = s.GetTask(tk.ID)
	if _, ok := got.Context["runs"]; ok || got.Context["owner_agent"] != "a1" {
		t.Errorf("context delete wrong: %v", got.Context)
	}
	if got.DueDate != nil {
		t.Errorf("due date not cleared")
	}
}

func TestPatchApplyClosedAt(t *testing.T) {
	tk := &models.Task{Status: models.TaskStatusOpen}
	closed, open := models.TaskStatusClosed, models.TaskStatusOpen
	Patch{Status: &closed}.Apply(tk)
	if tk.ClosedAt == nil {
		t.Fatal("closing should set ClosedAt")
	}
	Patch{Status: &open}.Apply(tk)
	if tk.ClosedAt != nil {
		t.Fatal("reopening should clear ClosedAt")
	}
}

type fakeCloser struct{ *Memory }

func (fakeCloser) CloseReference(id string) (string, error) { return "Closes " + id, nil }

func TestCloseReference(t *testing.T) {
	s := NewService(Options{})
	s.SetBackend("p", "p", fakeCloser{NewMemory("p")})
	tk, _ := s.CreateTask("x", "", 0, "", "p")
	if got := s.CloseReference(tk.ID); got != "Closes p-1" {
		t.Errorf("CloseReference = %q", got)
	}
	s2, _ := newSvc(t, "q")
	tk2, _ := s2.CreateTask("x", "", 0, "", "q")
	if got := s2.CloseReference(tk2.ID); got != "" {
		t.Errorf("memory backend has no close convention, got %q", got)
	}
}

func TestAttachProjectUsesRegistryAndDefaults(t *testing.T) {
	s := NewService(Options{DefaultBackend: "memory"})
	p := &models.Project{ID: "proj", TaskPrefix: "pj"}
	if err := s.AttachProject(p); err != nil {
		t.Fatal(err)
	}
	if s.BackendName("proj") != "memory" {
		t.Fatalf("backend = %q", s.BackendName("proj"))
	}
	tk, err := s.CreateTask("x", "", 0, "", "proj")
	if err != nil || tk.ID != "pj-1" {
		t.Fatalf("prefix not applied: %v %v", tk, err)
	}
	if err := s.AttachProject(&models.Project{ID: "x", TaskBackend: "no-such"}); err == nil {
		t.Error("unknown backend should fail")
	}
}

func ids(ts []*models.Task) []string {
	out := make([]string, len(ts))
	for i, t := range ts {
		out[i] = t.ID
	}
	return out
}
