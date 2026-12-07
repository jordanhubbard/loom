package engine

import (
	"context"
	"errors"
	"testing"
	"time"

	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/testsuite"

	"github.com/jordanhubbard/loom/internal/tasks"
	"github.com/jordanhubbard/loom/pkg/models"
)

type fakeRunner struct {
	reason   string
	err      error
	released []string
	cleared  []string
	route    string
}

func (f *fakeRunner) Route(context.Context, *models.Task, string) (string, error) {
	return f.route, nil
}
func (f *fakeRunner) Run(context.Context, *models.Task, string, bool, int) (string, error) {
	return f.reason, f.err
}
func (f *fakeRunner) ClearConversation(id string) { f.cleared = append(f.cleared, id) }
func (f *fakeRunner) ReleaseAgent(id string)      { f.released = append(f.released, id) }

func newActs(t *testing.T) (*Activities, *tasks.Service, *fakeRunner) {
	t.Helper()
	svc := tasks.NewService(tasks.Options{CacheTTL: time.Hour})
	svc.SetBackend("p", "p", tasks.NewMemory("p"))
	r := &fakeRunner{route: "agent-1", reason: ReasonCompleted}
	return &Activities{Tasks: svc, Runner: r}, svc, r
}

// inActivity runs an activity method through the test environment so it
// gets an activity context.
func inActivity(t *testing.T, a *Activities, fn interface{}, args ...interface{}) (interface{ Get(interface{}) error }, error) {
	t.Helper()
	var ts testsuite.WorkflowTestSuite
	env := ts.NewTestActivityEnvironment()
	env.RegisterActivity(a)
	v, err := env.ExecuteActivity(fn, args...)
	return v, err
}

func TestClaimCarriesOldOwnershipAndMarksInProgress(t *testing.T) {
	a, svc, _ := newActs(t)
	tk, _ := svc.CreateTask("x", "", 1, "", "p")
	_ = svc.UpdateTask(tk.ID, map[string]interface{}{"context": map[string]string{CtxOwnerAgent: "old", CtxRuns: "2", CtxShipNow: "true"}})

	v, err := inActivity(t, a, a.Claim, ClaimRequest{TaskID: tk.ID})
	if err != nil {
		t.Fatal(err)
	}
	var c ClaimResult
	_ = v.Get(&c)
	if c.Ownership.Owner != "old" || c.Ownership.Runs != 2 || !c.Ownership.ShipNow {
		t.Fatalf("ownership not carried over: %+v", c)
	}
	got, _ := svc.GetTask(tk.ID)
	if got.Status != models.TaskStatusInProgress || got.Context[CtxWorkflow] == "" {
		t.Fatalf("not claimed: %s %v", got.Status, got.Context)
	}
}

func TestReadyTasksSkipsHumanDecisionsAndInheritsDeadline(t *testing.T) {
	a, svc, _ := newActs(t)
	due := time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)
	a.DueDate = func(string) *time.Time { return &due }
	work, _ := svc.CreateTask("work", "", 1, "", "p")
	dec, _ := svc.CreateTask("budget?", "", 0, "decision", "p")
	_ = svc.UpdateTask(dec.ID, map[string]interface{}{"context": map[string]string{"requires_human": "true"}})

	got, err := a.ReadyTasks(context.Background(), "p")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].ID != work.ID || got[0].Due == nil || !got[0].Due.Equal(due) {
		t.Fatalf("ready = %+v", got)
	}
}

func TestRecordOutcomeWritesTheTracker(t *testing.T) {
	a, svc, r := newActs(t)
	due := time.Now().Add(-time.Hour)
	tk, _ := svc.CreateTask("x", "", 1, "", "p")

	if err := a.RecordOutcome(context.Background(), OutcomeRequest{
		TaskID: tk.ID, Step: StepBlock, Reason: "stalled", BlockedWhy: "stalled: 4 runs",
		Ownership: Ownership{Owner: "a2", Runs: 4, Handoffs: 1},
	}); err != nil {
		t.Fatal(err)
	}
	got, _ := svc.GetTask(tk.ID)
	if got.Status != models.TaskStatusBlocked || got.Context[CtxBlockedReason] == "" || got.Context[CtxHandoffs] != "1" {
		t.Fatalf("block not recorded: %s %v", got.Status, got.Context)
	}

	_ = a.RecordOutcome(context.Background(), OutcomeRequest{TaskID: tk.ID, Step: StepFreshOwner, Ownership: Ownership{Handoffs: 1}})
	if len(r.cleared) != 1 {
		t.Error("a fresh owner should start with a clean conversation")
	}

	_ = a.RecordOutcome(context.Background(), OutcomeRequest{
		TaskID: tk.ID, Step: StepDeliver, Reason: ReasonCompleted, Ownership: Ownership{Owner: "a3"}, Due: &due,
	})
	got, _ = svc.GetTask(tk.ID)
	if got.Status != models.TaskStatusClosed || got.Context[CtxDeliveredBy] != "a3" || got.Context[CtxDeliveredLate] != "true" {
		t.Fatalf("delivery not recorded: %s %v", got.Status, got.Context)
	}
}

func TestRunAgentMapsErrorsToRetryDecisions(t *testing.T) {
	for _, tc := range []struct {
		err          error
		wantType     string
		nonRetryable bool
	}{
		{ErrProviderLimit, ErrProviderUnavailable, false},
		{ErrNoProvider, ErrProviderUnavailable, false},
		{ErrBadCredential, ErrProviderAuth, true},
		{errors.New("nil pointer in action"), ErrAgentFailure, true},
	} {
		a, svc, r := newActs(t)
		tk, _ := svc.CreateTask("x", "", 1, "", "p")
		r.err = tc.err
		_, err := inActivity(t, a, a.RunAgent, RunRequest{TaskID: tk.ID, ProjectID: "p", AgentID: "agent-1"})
		var appErr *temporal.ApplicationError
		if !errors.As(err, &appErr) || appErr.Type() != tc.wantType || appErr.NonRetryable() != tc.nonRetryable {
			t.Errorf("%v -> %v; want type %s nonRetryable=%v", tc.err, err, tc.wantType, tc.nonRetryable)
		}
		if len(r.released) != 1 {
			t.Errorf("%v: agent not released", tc.err)
		}
	}
}

func TestRunAgentEscalationAndParseFailures(t *testing.T) {
	a, svc, r := newActs(t)
	tk, _ := svc.CreateTask("x", "", 1, "", "p")

	r.reason = ReasonEscalated
	res, err := a.RunAgent(context.Background(), RunRequest{TaskID: tk.ID, AgentID: "agent-1"})
	if err != nil || res.EscalationLanded {
		t.Fatalf("escalation without a decision on record must not count as landed: %+v %v", res, err)
	}
	_ = svc.UpdateTask(tk.ID, map[string]interface{}{"context": map[string]string{"escalated_to_ceo_at": "now"}})
	res, _ = a.RunAgent(context.Background(), RunRequest{TaskID: tk.ID, AgentID: "agent-1"})
	if !res.EscalationLanded {
		t.Fatal("escalation on record should count as landed")
	}

	r.reason = ReasonParseFailures
	_, _ = a.RunAgent(context.Background(), RunRequest{TaskID: tk.ID, AgentID: "agent-1"})
	if len(r.cleared) != 1 {
		t.Error("parse failures should clear the conversation")
	}
}

func TestRunSlotsCapConcurrentRuns(t *testing.T) {
	a, svc, _ := newActs(t)
	a.RunSlots = make(chan struct{}, 1)
	a.RunSlots <- struct{}{} // the only slot is taken
	tk, _ := svc.CreateTask("x", "", 1, "", "p")
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	_, err := a.RunAgent(ctx, RunRequest{TaskID: tk.ID, AgentID: "agent-1"})
	if err == nil {
		t.Fatal("a run should wait for a slot, then give up with the context")
	}
}
