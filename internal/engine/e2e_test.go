package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jordanhubbard/loom/internal/tasks"
	"github.com/jordanhubbard/loom/pkg/config"
	"github.com/jordanhubbard/loom/pkg/models"
)

// TestEngineEndToEnd runs the real engine against a Temporal server:
//
//	temporal server start-dev            # in another terminal
//	LOOM_TEMPORAL_ADDR=localhost:7233 go test ./internal/engine/ -run EndToEnd -v
//
// It's skipped without LOOM_TEMPORAL_ADDR.
func TestEngineEndToEnd(t *testing.T) {
	addr := os.Getenv("LOOM_TEMPORAL_ADDR")
	if addr == "" {
		t.Skip("set LOOM_TEMPORAL_ADDR to a Temporal frontend to run this")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()

	suffix := fmt.Sprintf("%d", time.Now().UnixNano())
	project := "e2e" + suffix[len(suffix)-6:]
	svc := tasks.NewService(tasks.Options{CacheTTL: time.Millisecond})
	svc.SetBackend(project, project, tasks.NewMemory(project))

	// The first run of each task stalls; the second delivers.
	runner := &countingRunner{}
	acts := &Activities{Tasks: svc, Runner: runner}
	eng, err := New(config.TemporalConfig{
		Host: addr, Namespace: "loom-e2e", TaskQueue: "loom-e2e-" + suffix,
		MaxConcurrentRuns: 2, RunTimeout: time.Minute, HeartbeatTimeout: 30 * time.Second,
	}, acts)
	if err != nil {
		t.Fatal(err)
	}
	defer eng.Stop()

	var ticks atomic.Int32
	if err := eng.Start(ctx, []JobSpec{{
		Name: "tick-" + suffix, Every: 2 * time.Second, Timeout: 10 * time.Second,
		Run: func(context.Context) error { ticks.Add(1); return nil },
	}}); err != nil {
		t.Fatal(err)
	}
	defer func() {
		_ = eng.Client().ScheduleClient().GetHandle(context.Background(), ScheduleID("tick-"+suffix)).Delete(context.Background())
	}()

	var ids []string
	for i := 0; i < 3; i++ {
		tk, err := svc.CreateTask(fmt.Sprintf("task %d", i), "", models.TaskPriority(i), "", project)
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, tk.ID)
	}
	if err := eng.AddProject(ctx, project, 2); err != nil {
		t.Fatal(err)
	}

	deadline := time.Now().Add(2 * time.Minute)
	for {
		closed := 0
		for _, id := range ids {
			if tk, _ := svc.GetTask(id); tk != nil && tk.Status == models.TaskStatusClosed {
				closed++
			}
		}
		if closed == len(ids) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("only %d of %d tasks delivered", closed, len(ids))
		}
		time.Sleep(time.Second)
	}

	for _, id := range ids {
		tk, _ := svc.GetTask(id)
		if tk.Context[CtxDeliveredBy] != "agent-"+id || tk.Context[CtxRuns] != "1" {
			t.Errorf("%s context = %v", id, tk.Context)
		}
	}
	if n := runner.max.Load(); n > 1 {
		t.Errorf("%d runs shared one project checkout at once; the workspace queue allows one", n)
	}
	if ticks.Load() == 0 {
		t.Error("the schedule never ran its job")
	}

	// Visibility: the closed task workflows are listed with my search
	// attributes (it's eventually consistent, so give it a moment).
	var rows []WorkflowSummary
	for i := 0; i < 20; i++ {
		rows, err = eng.ListTaskWorkflows(ctx, project, "", 10)
		if err == nil && len(rows) == len(ids) {
			break
		}
		time.Sleep(500 * time.Millisecond)
	}
	if len(rows) != len(ids) {
		t.Fatalf("visibility listed %d task workflows (err %v)", len(rows), err)
	}
	for _, r := range rows {
		if r.Phase != PhaseDelivered || r.ProjectID != project {
			t.Errorf("row %+v", r)
		}
	}
}

type countingRunner struct {
	active  atomic.Int32
	max     atomic.Int32
	perTask syncMap
}

func (r *countingRunner) Route(_ context.Context, t *models.Task, preferred string) (string, error) {
	if preferred != "" {
		return preferred, nil
	}
	return "agent-" + t.ID, nil
}

func (r *countingRunner) Run(_ context.Context, t *models.Task, _ string, _ bool, _ int) (string, error) {
	n := r.active.Add(1)
	defer r.active.Add(-1)
	for {
		m := r.max.Load()
		if n <= m || r.max.CompareAndSwap(m, n) {
			break
		}
	}
	time.Sleep(200 * time.Millisecond)
	if r.perTask.inc(t.ID) == 1 {
		return "max_iterations", nil
	}
	return ReasonCompleted, nil
}

func (r *countingRunner) ClearConversation(string) {}
func (r *countingRunner) ReleaseAgent(string)      {}

type syncMap struct {
	mu sync.Mutex
	m  map[string]int
}

func (s *syncMap) inc(k string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.m == nil {
		s.m = map[string]int{}
	}
	s.m[k]++
	return s.m[k]
}

// TestEngineSteeringEndToEnd parks two tasks on an escalation and steers them
// over the real server: the state query, visibility by phase, the decision
// signal, the reassign update and the project query.
func TestEngineSteeringEndToEnd(t *testing.T) {
	addr := os.Getenv("LOOM_TEMPORAL_ADDR")
	if addr == "" {
		t.Skip("set LOOM_TEMPORAL_ADDR to a Temporal frontend to run this")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()

	suffix := fmt.Sprintf("%d", time.Now().UnixNano())
	project := "steer" + suffix[len(suffix)-6:]
	svc := tasks.NewService(tasks.Options{CacheTTL: time.Millisecond})
	svc.SetBackend(project, project, tasks.NewMemory(project))

	runner := &escalatingRunner{svc: svc}
	eng, err := New(config.TemporalConfig{
		Host: addr, Namespace: "loom-e2e", TaskQueue: "loom-steer-" + suffix,
		MaxConcurrentRuns: 2, RunTimeout: time.Minute, HeartbeatTimeout: 30 * time.Second,
	}, &Activities{Tasks: svc, Runner: runner})
	if err != nil {
		t.Fatal(err)
	}
	defer eng.Stop()
	if err := eng.Start(ctx, nil); err != nil {
		t.Fatal(err)
	}

	decided, _ := svc.CreateTask("needs a decision", "", 1, "", project)
	moved, _ := svc.CreateTask("needs another agent", "", 2, "", project)
	if err := eng.AddProject(ctx, project, 2); err != nil {
		t.Fatal(err)
	}

	waitPhase := func(id, phase string) TaskState {
		t.Helper()
		var st TaskState
		for end := time.Now().Add(time.Minute); time.Now().Before(end); time.Sleep(200 * time.Millisecond) {
			if st, err = eng.TaskStatus(ctx, id); err == nil && st.Phase == phase {
				return st
			}
		}
		t.Fatalf("%s: phase %q (err %v), want %q", id, st.Phase, err, phase)
		return st
	}
	waitPhase(decided.ID, PhaseAwaitingDecision)
	waitPhase(moved.ID, PhaseAwaitingDecision)

	// Both parked tasks free their slots. A task signals its project after it
	// parks, so the project catches up a moment after the task's own query.
	var ps ProjectState
	for end := time.Now().Add(10 * time.Second); ; time.Sleep(100 * time.Millisecond) {
		if ps, err = eng.ProjectStatus(ctx, project); err == nil && len(ps.Running) == 0 {
			break
		}
		if time.Now().After(end) {
			t.Fatalf("project still counts parked tasks as running after 10s: %+v (err %v)", ps, err)
		}
	}
	var rows []WorkflowSummary
	for i := 0; i < 20; i++ {
		rows, err = eng.ListTaskWorkflows(ctx, project, fmt.Sprintf("%s = %q", SAPhase, PhaseAwaitingDecision), 10)
		if err == nil && len(rows) == 2 {
			break
		}
		time.Sleep(500 * time.Millisecond)
	}
	if len(rows) != 2 {
		t.Fatalf("visibility listed %d tasks awaiting a decision (err %v)", len(rows), err)
	}

	if err := eng.Decide(ctx, decided.ID, Decision{Outcome: "approved", DecidedBy: "ceo"}); err != nil {
		t.Fatal(err)
	}
	st, err := eng.Reassign(ctx, moved.ID, Reassign{AgentID: "agent-x", By: "ceo"})
	if err != nil {
		t.Fatal(err)
	}
	if st.Ownership.Owner != "agent-x" {
		t.Errorf("reassign returned owner %q", st.Ownership.Owner)
	}

	for end := time.Now().Add(time.Minute); ; time.Sleep(200 * time.Millisecond) {
		a, _ := svc.GetTask(decided.ID)
		b, _ := svc.GetTask(moved.ID)
		if a.Status == models.TaskStatusClosed && b.Status == models.TaskStatusClosed {
			if a.Context[CtxDeliveredBy] != "agent-"+decided.ID {
				t.Errorf("decided task delivered by %q", a.Context[CtxDeliveredBy])
			}
			if b.Context[CtxDeliveredBy] != "agent-x" {
				t.Errorf("reassigned task delivered by %q, want agent-x", b.Context[CtxDeliveredBy])
			}
			break
		}
		if time.Now().After(end) {
			t.Fatalf("not delivered after steering: %s %s, %s %s", decided.ID, a.Status, moved.ID, b.Status)
		}
	}
}

// escalatingRunner escalates on each task's first run, the way an agent does
// when it hits a real-world limit, and delivers on the next.
type escalatingRunner struct {
	svc   *tasks.Service
	count syncMap
}

func (r *escalatingRunner) Route(_ context.Context, t *models.Task, preferred string) (string, error) {
	if preferred != "" {
		return preferred, nil
	}
	return "agent-" + t.ID, nil
}

func (r *escalatingRunner) Run(_ context.Context, t *models.Task, _ string, _ bool, _ int) (string, error) {
	if r.count.inc(t.ID) == 1 {
		err := r.svc.UpdateTask(t.ID, map[string]interface{}{
			"context": map[string]string{"escalated_to_ceo_at": time.Now().UTC().Format(time.RFC3339)},
		})
		return ReasonEscalated, err
	}
	return ReasonCompleted, nil
}

func (r *escalatingRunner) ClearConversation(string) {}
func (r *escalatingRunner) ReleaseAgent(string)      {}

// TestEngineRequestsEndToEnd runs requests over the real server: one with no
// project, and one queued behind an agent run in the same checkout. It also
// checks that a RunOnStart job runs without waiting for its interval.
func TestEngineRequestsEndToEnd(t *testing.T) {
	addr := os.Getenv("LOOM_TEMPORAL_ADDR")
	if addr == "" {
		t.Skip("set LOOM_TEMPORAL_ADDR to a Temporal frontend to run this")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()

	suffix := fmt.Sprintf("%d", time.Now().UnixNano())
	project := "req" + suffix[len(suffix)-6:]
	svc := tasks.NewService(tasks.Options{CacheTTL: time.Millisecond})
	svc.SetBackend(project, project, tasks.NewMemory(project))

	// The agent run holds the checkout for 2s; the request must not start
	// until it ends.
	var runEnded, requestStarted atomic.Int64
	runner := &slowRunner{hold: 2 * time.Second, ended: &runEnded}
	prepared := atomic.Int32{}
	acts := &Activities{
		Tasks: svc, Runner: runner,
		Workspace: func(context.Context, string) error { prepared.Add(1); return nil },
		Requests: map[string]Handler{
			RequestActions: func(_ context.Context, raw json.RawMessage) (json.RawMessage, error) {
				requestStarted.Store(time.Now().UnixNano())
				return json.RawMessage(`{"echo":` + string(raw) + `}`), nil
			},
		},
	}
	eng, err := New(config.TemporalConfig{
		Host: addr, Namespace: "loom-e2e", TaskQueue: "loom-req-" + suffix,
		MaxConcurrentRuns: 2, RunTimeout: time.Minute, HeartbeatTimeout: 30 * time.Second,
	}, acts)
	if err != nil {
		t.Fatal(err)
	}
	defer eng.Stop()

	var ticks atomic.Int32
	job := "hourly-" + suffix
	if err := eng.Start(ctx, []JobSpec{{
		Name: job, Every: time.Hour, Timeout: 10 * time.Second, RunOnStart: true,
		Run: func(context.Context) error { ticks.Add(1); return nil },
	}}); err != nil {
		t.Fatal(err)
	}
	defer func() {
		_ = eng.Client().ScheduleClient().GetHandle(context.Background(), ScheduleID(job)).Delete(context.Background())
	}()

	// No project: runs on the base queue.
	out, err := eng.Request(ctx, RequestActions, "", map[string]int{"n": 1}, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if string(out) != `{"echo":{"n":1}}` {
		t.Fatalf("request returned %s", out)
	}

	// Start an agent run, then a request in the same checkout.
	_, _ = svc.CreateTask("hold the checkout", "", 1, "", project)
	if err := eng.AddProject(ctx, project, 1); err != nil {
		t.Fatal(err)
	}
	for end := time.Now().Add(time.Minute); runner.started.Load() == 0; time.Sleep(50 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("the agent run never started")
		}
	}
	if _, err := eng.Request(ctx, RequestActions, project, map[string]int{"n": 2}, time.Minute); err != nil {
		t.Fatal(err)
	}
	if requestStarted.Load() < runEnded.Load() || runEnded.Load() == 0 {
		t.Fatalf("the request started before the agent run released the checkout (request %d, run ended %d)", requestStarted.Load(), runEnded.Load())
	}
	if prepared.Load() < 2 {
		t.Errorf("PrepareWorkspace ran %d times; want once for the run and once for the request", prepared.Load())
	}
	if _, err := eng.Request(ctx, RequestActions, "no-such-project", nil, time.Minute); err == nil {
		t.Error("a request for a project with no workspace worker should fail")
	}

	for end := time.Now().Add(30 * time.Second); ticks.Load() == 0; time.Sleep(200 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("the RunOnStart job didn't run; its interval is an hour")
		}
	}
}

type slowRunner struct {
	hold    time.Duration
	started atomic.Int64
	ended   *atomic.Int64
}

func (r *slowRunner) Route(_ context.Context, t *models.Task, _ string) (string, error) {
	return "agent-" + t.ID, nil
}

func (r *slowRunner) Run(context.Context, *models.Task, string, bool, int) (string, error) {
	r.started.Store(time.Now().UnixNano())
	time.Sleep(r.hold)
	r.ended.Store(time.Now().UnixNano())
	return ReasonCompleted, nil
}

func (r *slowRunner) ClearConversation(string) {}
func (r *slowRunner) ReleaseAgent(string)      {}
