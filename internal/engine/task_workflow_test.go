package engine

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/mock"
	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/testsuite"
)

type taskEnv struct {
	*testsuite.TestWorkflowEnvironment
	outcomes []OutcomeRequest
}

func newTaskEnv(t *testing.T, claim ...ClaimResult) *taskEnv {
	t.Helper()
	var ts testsuite.WorkflowTestSuite
	env := &taskEnv{TestWorkflowEnvironment: ts.NewTestWorkflowEnvironment()}
	env.RegisterWorkflow(TaskWorkflow)
	env.RegisterActivity(&Activities{})
	env.OnSignalExternalWorkflow(mock.Anything, ProjectWorkflowID("p"), "", SignalTaskFinished, mock.Anything).Return(nil).Maybe()
	var a *Activities
	c := ClaimResult{}
	if len(claim) > 0 {
		c = claim[0]
	}
	env.OnActivity(a.Claim, mock.Anything, mock.Anything).Return(c, nil).Maybe()
	env.OnActivity(a.Route, mock.Anything, mock.Anything).Return(
		func(_ context.Context, r RouteRequest) (RouteResult, error) {
			o := r.Ownership
			o.Owner = "agent-1"
			return RouteResult{AgentID: "agent-1", Ownership: o}, nil
		}).Maybe()
	env.OnActivity(a.RecordOutcome, mock.Anything, mock.Anything).Return(
		func(_ context.Context, r OutcomeRequest) error {
			env.outcomes = append(env.outcomes, r)
			return nil
		}).Maybe()
	env.OnActivity(a.Reopen, mock.Anything, mock.Anything).Return(nil).Maybe()
	return env
}

// runs scripts RunAgent: one terminal reason (or error) per call.
func (env *taskEnv) runs(results ...interface{}) *int {
	var a *Activities
	n := 0
	env.OnActivity(a.RunAgent, mock.Anything, mock.Anything).Return(
		func(_ context.Context, r RunRequest) (RunResult, error) {
			if n >= len(results) {
				return RunResult{Reason: ReasonCompleted}, nil
			}
			x := results[n]
			n++
			switch v := x.(type) {
			case error:
				return RunResult{}, v
			case RunResult:
				return v, nil
			default:
				return RunResult{Reason: v.(string)}, nil
			}
		})
	return &n
}

func (env *taskEnv) result(t *testing.T) TaskState {
	t.Helper()
	if !env.IsWorkflowCompleted() {
		t.Fatal("workflow did not complete")
	}
	if err := env.GetWorkflowError(); err != nil {
		t.Fatalf("workflow error: %v", err)
	}
	var st TaskState
	if err := env.GetWorkflowResult(&st); err != nil {
		t.Fatal(err)
	}
	return st
}

func TestTaskWorkflowDeliversOnFirstRun(t *testing.T) {
	env := newTaskEnv(t)
	env.runs(ReasonCompleted)
	env.ExecuteWorkflow(TaskWorkflow, TaskInput{TaskID: "p-1", ProjectID: "p"})
	st := env.result(t)
	if st.Phase != PhaseDelivered || st.TotalRuns != 1 || st.Ownership.Owner != "agent-1" {
		t.Fatalf("state = %+v", st)
	}
	if len(env.outcomes) != 1 || env.outcomes[0].Step != StepDeliver {
		t.Fatalf("outcomes = %+v", env.outcomes)
	}
}

func TestTaskWorkflowShipNowThenFreshOwner(t *testing.T) {
	env := newTaskEnv(t)
	n := env.runs("max_iterations", "max_iterations", "stalled", "stalled", ReasonCompleted)
	env.ExecuteWorkflow(TaskWorkflow, TaskInput{TaskID: "p-1", ProjectID: "p"})
	st := env.result(t)
	if *n != 5 || st.Phase != PhaseDelivered || st.Ownership.Handoffs != 1 {
		t.Fatalf("runs=%d state=%+v", *n, st)
	}
	var steps []Step
	for _, o := range env.outcomes {
		steps = append(steps, o.Step)
	}
	want := []Step{StepRunAgain, StepRunAgain, StepRunAgain, StepFreshOwner, StepDeliver}
	if len(steps) != len(want) {
		t.Fatalf("steps = %v", steps)
	}
	for i := range want {
		if steps[i] != want[i] {
			t.Fatalf("steps = %v, want %v", steps, want)
		}
	}
	if !env.outcomes[1].Ownership.ShipNow {
		t.Error("second unfinished run should set SHIP NOW")
	}
}

func TestTaskWorkflowBlocksThenUnblockSignalResumes(t *testing.T) {
	env := newTaskEnv(t)
	stalls := make([]interface{}, 0, 2*MaxRunsPerOwner+1)
	for i := 0; i < 2*MaxRunsPerOwner; i++ {
		stalls = append(stalls, "stalled")
	}
	stalls = append(stalls, ReasonCompleted)
	env.runs(stalls...)

	env.RegisterDelayedCallback(func() {
		st := queryState(t, env)
		if st.Phase != PhaseBlocked || st.BlockedWhy == "" {
			t.Errorf("before unblock: %+v", st)
		}
		env.SignalWorkflow(SignalUnblock, Unblock{By: "jordan", Reason: "gave it more context"})
	}, time.Minute)

	env.ExecuteWorkflow(TaskWorkflow, TaskInput{TaskID: "p-1", ProjectID: "p"})
	st := env.result(t)
	if st.Phase != PhaseDelivered {
		t.Fatalf("state = %+v", st)
	}
}

func TestTaskWorkflowWaitsForDecision(t *testing.T) {
	for _, tc := range []struct {
		outcome   string
		wantPhase string
		wantRuns  int
	}{
		{"approved", PhaseDelivered, 2},
		{"denied", PhaseClosedElsewhere, 1},
	} {
		t.Run(tc.outcome, func(t *testing.T) {
			env := newTaskEnv(t)
			n := env.runs(RunResult{Reason: ReasonEscalated, EscalationLanded: true}, ReasonCompleted)
			env.RegisterDelayedCallback(func() {
				if st := queryState(t, env); st.Phase != PhaseAwaitingDecision {
					t.Errorf("before decision: %+v", st)
				}
				env.SignalWorkflow(SignalDecision, Decision{Outcome: tc.outcome, Rationale: "budget", DecidedBy: "ceo"})
			}, 3*time.Hour)
			env.ExecuteWorkflow(TaskWorkflow, TaskInput{TaskID: "p-1", ProjectID: "p"})
			st := env.result(t)
			if st.Phase != tc.wantPhase || *n != tc.wantRuns {
				t.Fatalf("runs=%d state=%+v", *n, st)
			}
		})
	}
}

func TestTaskWorkflowParkedTaskClosedInTracker(t *testing.T) {
	env := newTaskEnv(t)
	env.runs(RunResult{Reason: ReasonEscalated, EscalationLanded: true})
	var a *Activities
	env.OnActivity(a.Status, mock.Anything, "p-1").Return(TrackerStatus{Closed: true}, nil)
	env.ExecuteWorkflow(TaskWorkflow, TaskInput{TaskID: "p-1", ProjectID: "p"})
	if st := env.result(t); st.Phase != PhaseClosedElsewhere {
		t.Fatalf("state = %+v", st)
	}
}

func TestTaskWorkflowProviderOutageDoesNotCountAsARun(t *testing.T) {
	env := newTaskEnv(t)
	outage := temporal.NewApplicationError("all providers failed", ErrProviderUnavailable)
	env.runs(outage, ReasonCompleted)
	env.ExecuteWorkflow(TaskWorkflow, TaskInput{TaskID: "p-1", ProjectID: "p"})
	st := env.result(t)
	if st.Phase != PhaseDelivered || st.TotalRuns != 1 || st.Ownership.Runs != 0 {
		t.Fatalf("outage counted against the owner: %+v", st)
	}
}

func TestTaskWorkflowAgentFailureCountsAsUnfinishedRun(t *testing.T) {
	env := newTaskEnv(t)
	boom := temporal.NewNonRetryableApplicationError("panic in action", ErrAgentFailure, errors.New("x"))
	env.runs(boom, ReasonCompleted)
	env.ExecuteWorkflow(TaskWorkflow, TaskInput{TaskID: "p-1", ProjectID: "p"})
	st := env.result(t)
	if st.TotalRuns != 2 || len(env.outcomes) != 2 || env.outcomes[0].Step != StepRunAgain {
		t.Fatalf("state=%+v outcomes=%+v", st, env.outcomes)
	}
}

func TestTaskWorkflowClosedBeforeClaim(t *testing.T) {
	var ts testsuite.WorkflowTestSuite
	env := ts.NewTestWorkflowEnvironment()
	env.RegisterWorkflow(TaskWorkflow)
	env.RegisterActivity(&Activities{})
	env.OnSignalExternalWorkflow(mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).Return(nil)
	var a *Activities
	env.OnActivity(a.Claim, mock.Anything, mock.Anything).Return(ClaimResult{Closed: true}, nil)
	env.ExecuteWorkflow(TaskWorkflow, TaskInput{TaskID: "p-1", ProjectID: "p"})
	var st TaskState
	if err := env.GetWorkflowResult(&st); err != nil || st.Phase != PhaseClosedElsewhere {
		t.Fatalf("state=%+v err=%v", st, err)
	}
}

func TestTaskWorkflowAdoptsInFlightOwner(t *testing.T) {
	env := newTaskEnv(t, ClaimResult{Ownership: Ownership{Owner: "old-owner", Runs: 1}})
	var a *Activities
	var ranAs string
	env.OnActivity(a.RunAgent, mock.Anything, mock.Anything).Return(
		func(_ context.Context, r RunRequest) (RunResult, error) {
			ranAs = r.AgentID
			return RunResult{Reason: ReasonCompleted}, nil
		})
	env.ExecuteWorkflow(TaskWorkflow, TaskInput{TaskID: "p-1", ProjectID: "p"})
	env.result(t)
	if ranAs != "old-owner" {
		t.Fatalf("ran as %q; the recorded owner should keep the task", ranAs)
	}
}

func TestReassignIsRejectedDuringARun(t *testing.T) {
	env := newTaskEnv(t)
	var a *Activities
	env.OnActivity(a.RunAgent, mock.Anything, mock.Anything).After(time.Hour).Return(RunResult{Reason: ReasonCompleted}, nil)
	rejected := false
	env.RegisterDelayedCallback(func() {
		env.UpdateWorkflow(UpdateReassign, "u1", &testsuite.TestUpdateCallback{
			OnReject:   func(error) { rejected = true },
			OnAccept:   func() {},
			OnComplete: func(interface{}, error) {},
		}, Reassign{AgentID: "agent-2"})
	}, time.Minute)
	env.ExecuteWorkflow(TaskWorkflow, TaskInput{TaskID: "p-1", ProjectID: "p"})
	env.result(t)
	if !rejected {
		t.Fatal("reassign during a run should be rejected")
	}
}

func TestReassignWakesAParkedTask(t *testing.T) {
	env := newTaskEnv(t)
	var a *Activities
	var ranAs []string
	var lastRunAt time.Time
	env.OnActivity(a.RunAgent, mock.Anything, mock.Anything).Return(
		func(_ context.Context, r RunRequest) (RunResult, error) {
			ranAs = append(ranAs, r.AgentID)
			lastRunAt = env.Now()
			if len(ranAs) == 1 {
				return RunResult{Reason: ReasonEscalated, EscalationLanded: true}, nil
			}
			return RunResult{Reason: ReasonCompleted}, nil
		})
	start := env.Now()
	var accepted bool
	env.RegisterDelayedCallback(func() {
		if st := queryState(t, env); st.Phase != PhaseAwaitingDecision {
			t.Errorf("phase %q before reassign", st.Phase)
		}
		env.UpdateWorkflow(UpdateReassign, "u1", &testsuite.TestUpdateCallback{
			OnReject:   func(err error) { t.Errorf("rejected: %v", err) },
			OnAccept:   func() { accepted = true },
			OnComplete: func(interface{}, error) {},
		}, Reassign{AgentID: "agent-2"})
	}, time.Minute)
	env.ExecuteWorkflow(TaskWorkflow, TaskInput{TaskID: "p-1", ProjectID: "p"})
	st := env.result(t)
	if !accepted || len(ranAs) != 2 || ranAs[1] != "agent-2" {
		t.Fatalf("accepted=%v runs=%v; want a second run as agent-2", accepted, ranAs)
	}
	if lastRunAt.Sub(start) >= ParkedCheck {
		t.Fatalf("second run %v after start; the reassign should wake the task, not the %v recheck", lastRunAt.Sub(start), ParkedCheck)
	}
	if st.Phase != PhaseDelivered || st.Ownership.Owner != "agent-2" {
		t.Fatalf("state %+v", st)
	}
}

func queryState(t *testing.T, env *taskEnv) TaskState {
	t.Helper()
	v, err := env.QueryWorkflow(QueryState)
	if err != nil {
		t.Fatal(err)
	}
	var st TaskState
	if err := v.Get(&st); err != nil {
		t.Fatal(err)
	}
	return st
}

func TestCancelledTaskWorkflowReleasesTheTaskAndStops(t *testing.T) {
	env := newTaskEnv(t)
	env.runs(RunResult{Reason: ReasonEscalated, EscalationLanded: true})
	var a *Activities
	released := 0
	env.OnActivity(a.Release, mock.Anything, "p-1").Return(func(context.Context, string) error { released++; return nil })
	env.OnActivity(a.Status, mock.Anything, mock.Anything).Return(TrackerStatus{}, nil).Maybe()
	env.RegisterDelayedCallback(env.CancelWorkflow, time.Hour)
	env.ExecuteWorkflow(TaskWorkflow, TaskInput{TaskID: "p-1", ProjectID: "p"})
	if !env.IsWorkflowCompleted() || !temporal.IsCanceledError(env.GetWorkflowError()) {
		t.Fatalf("want a cancelled workflow, got %v", env.GetWorkflowError())
	}
	if released != 1 {
		t.Fatalf("Release called %d times", released)
	}
}
