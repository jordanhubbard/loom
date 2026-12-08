package engine

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/mock"
	"go.temporal.io/sdk/testsuite"
	"go.temporal.io/sdk/workflow"
)

// fakeTask stands in for TaskWorkflow: it records that it started and runs
// for an hour (the parent learns of its end only through signals).
func fakeTask(started *[]string, mu *sync.Mutex) func(workflow.Context, TaskInput) (TaskState, error) {
	return func(ctx workflow.Context, in TaskInput) (TaskState, error) {
		mu.Lock()
		*started = append(*started, in.TaskID)
		mu.Unlock()
		_ = workflow.Sleep(ctx, time.Hour)
		return TaskState{TaskID: in.TaskID, Phase: PhaseDelivered}, nil
	}
}

func TestProjectWorkflowStartsInOrderUpToCapacity(t *testing.T) {
	var ts testsuite.WorkflowTestSuite
	env := ts.NewTestWorkflowEnvironment()
	var (
		mu      sync.Mutex
		started []string
	)
	env.RegisterWorkflow(ProjectWorkflow)
	env.RegisterWorkflowWithOptions(fakeTask(&started, &mu), workflow.RegisterOptions{Name: "TaskWorkflow"})
	env.RegisterActivity(&Activities{})
	var a *Activities
	env.OnActivity(a.ReadyTasks, mock.Anything, "p").Return(
		[]ReadyTask{{ID: "p-3"}, {ID: "p-1"}, {ID: "p-2"}}, nil)
	env.OnActivity(a.StillRunning, mock.Anything, mock.Anything).Return(
		func(_ context.Context, ids []string) ([]string, error) { return ids, nil })

	env.RegisterDelayedCallback(func() {
		mu.Lock()
		got := append([]string(nil), started...)
		mu.Unlock()
		if len(got) != 2 || got[0] != "p-3" || got[1] != "p-1" {
			t.Errorf("with capacity 2, started %v; want [p-3 p-1] in queue order", got)
		}
		// p-3 finishes: its slot goes to p-2.
		env.SignalWorkflow(SignalTaskFinished, TaskFinished{TaskID: "p-3", Phase: PhaseDelivered})
	}, 10*time.Second)
	env.RegisterDelayedCallback(func() {
		v, err := env.QueryWorkflow(QueryState)
		if err != nil {
			t.Fatal(err)
		}
		var st ProjectState
		_ = v.Get(&st)
		if len(st.Running) != 2 || st.Running[0] != "p-1" || st.Running[1] != "p-2" {
			t.Errorf("after p-3 finished, running = %v; want [p-1 p-2]", st.Running)
		}
		env.CancelWorkflow()
	}, 20*time.Second)

	env.ExecuteWorkflow(ProjectWorkflow, ProjectInput{ProjectID: "p", Capacity: 2})
	if !env.IsWorkflowCompleted() {
		t.Fatal("workflow did not stop")
	}
}

func TestProjectWorkflowReconcilesChildrenThatDiedSilently(t *testing.T) {
	var ts testsuite.WorkflowTestSuite
	env := ts.NewTestWorkflowEnvironment()
	var (
		mu      sync.Mutex
		started []string
	)
	env.RegisterWorkflow(ProjectWorkflow)
	env.RegisterWorkflowWithOptions(fakeTask(&started, &mu), workflow.RegisterOptions{Name: "TaskWorkflow"})
	env.RegisterActivity(&Activities{})
	var a *Activities
	env.OnActivity(a.ReadyTasks, mock.Anything, "p").Return([]ReadyTask{{ID: "p-9"}}, nil)
	// p-1 is carried over from a previous generation but its workflow is gone.
	env.OnActivity(a.StillRunning, mock.Anything, mock.Anything).Return([]string{}, nil)

	env.RegisterDelayedCallback(func() {
		mu.Lock()
		got := append([]string(nil), started...)
		mu.Unlock()
		if len(got) != 1 || got[0] != "p-9" {
			t.Errorf("a dead child kept its slot: started %v", got)
		}
		env.CancelWorkflow()
	}, 10*time.Second)
	env.ExecuteWorkflow(ProjectWorkflow, ProjectInput{ProjectID: "p", Capacity: 1, Running: []string{"p-1"}})
}

func TestCancelledProjectWorkflowStops(t *testing.T) {
	var ts testsuite.WorkflowTestSuite
	env := ts.NewTestWorkflowEnvironment()
	env.RegisterWorkflow(ProjectWorkflow)
	env.RegisterActivity(&Activities{})
	var a *Activities
	scans := 0
	env.OnActivity(a.ReadyTasks, mock.Anything, "p").Return(
		func(context.Context, string) ([]ReadyTask, error) { scans++; return nil, nil })
	env.RegisterDelayedCallback(env.CancelWorkflow, 3*time.Minute)
	env.ExecuteWorkflow(ProjectWorkflow, ProjectInput{ProjectID: "p", Capacity: 1})
	if !env.IsWorkflowCompleted() {
		t.Fatal("did not stop")
	}
	// One scan at start, one per minute: a spinning loop would make hundreds.
	if scans > 5 {
		t.Fatalf("%d scans in 3 minutes: the workflow spun after cancellation", scans)
	}
}
