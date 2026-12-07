package engine

import (
	"errors"
	"time"

	enumspb "go.temporal.io/api/enums/v1"
	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/workflow"
)

// ProjectInput starts (or continues) a ProjectWorkflow.
type ProjectInput struct {
	ProjectID string `json:"project_id"`
	// Capacity is how many tasks may be active (routing or running) at once.
	// Tasks waiting on a decision or blocked don't count.
	Capacity int `json:"capacity"`
	// Limits are passed to every task workflow I start.
	Limits Limits `json:"limits"`
	// Carried across continue-as-new.
	Running    []string `json:"running,omitempty"`
	Generation int      `json:"generation,omitempty"`
}

// ReadyTask is one entry of the ordered ready queue.
type ReadyTask struct {
	ID  string     `json:"id"`
	Due *time.Time `json:"due,omitempty"`
}

// DefaultScanInterval is how often a ProjectWorkflow re-reads the tracker
// without being signalled. Trackers change outside Loom (people file issues
// by hand), so I can't rely on signals alone.
const DefaultScanInterval = time.Minute

// ProjectWorkflow keeps a project's ready tasks moving. It never runs agents
// itself; it starts one TaskWorkflow per task.
func ProjectWorkflow(ctx workflow.Context, in ProjectInput) error {
	if in.Capacity < 1 {
		in.Capacity = 1
	}
	log := workflow.GetLogger(ctx)
	state := ProjectState{ProjectID: in.ProjectID, Capacity: in.Capacity, Generation: in.Generation}
	running := map[string]bool{}
	for _, id := range in.Running {
		running[id] = true
	}
	if err := workflow.SetQueryHandler(ctx, QueryState, func() (ProjectState, error) {
		state.Running = keys(running)
		return state, nil
	}); err != nil {
		return err
	}

	changed := workflow.GetSignalChannel(ctx, SignalTasksChanged)
	finished := workflow.GetSignalChannel(ctx, SignalTaskFinished)
	actx := workflow.WithActivityOptions(ctx, statelessActivityOptions)
	var a *Activities

	scan := true // scan on start
	for {
		if scan {
			scan = false
			state.PendingScan = false

			// Reconcile: drop children that ended without telling me.
			if len(running) > 0 {
				var still []string
				if err := workflow.ExecuteActivity(actx, a.StillRunning, keys(running)).Get(ctx, &still); err == nil {
					running = map[string]bool{}
					for _, id := range still {
						running[id] = true
					}
				}
			}

			var ready []ReadyTask
			if err := workflow.ExecuteActivity(actx, a.ReadyTasks, in.ProjectID).Get(ctx, &ready); err != nil {
				log.Warn("ready-task scan failed; retrying on the next tick", "project", in.ProjectID, "error", err)
			}
			for _, t := range ready {
				if len(running) >= in.Capacity {
					break
				}
				if running[t.ID] {
					continue
				}
				if startTask(ctx, in.ProjectID, t.ID, in.Limits) {
					running[t.ID] = true
				}
			}
			state.LastScanAt = workflow.Now(ctx).UTC().Format(time.RFC3339)
		}

		if workflow.GetInfo(ctx).GetContinueAsNewSuggested() {
			drainProjectSignals(changed, finished, running)
			return workflow.NewContinueAsNewError(ctx, ProjectWorkflow, ProjectInput{
				ProjectID:  in.ProjectID,
				Capacity:   in.Capacity,
				Limits:     in.Limits,
				Running:    keys(running),
				Generation: in.Generation + 1,
			})
		}

		timerCtx, cancelTimer := workflow.WithCancel(ctx)
		sel := workflow.NewSelector(ctx)
		sel.AddReceive(changed, func(c workflow.ReceiveChannel, _ bool) {
			c.Receive(ctx, nil)
			scan = true
		})
		sel.AddReceive(finished, func(c workflow.ReceiveChannel, _ bool) {
			var f TaskFinished
			c.Receive(ctx, &f)
			delete(running, f.TaskID)
			scan = true
		})
		sel.AddFuture(workflow.NewTimer(timerCtx, DefaultScanInterval), func(workflow.Future) {
			scan = true
		})
		sel.Select(ctx)
		cancelTimer()
		if ctx.Err() != nil {
			// Cancelled (the project was removed). Task workflows were
			// started abandoned, so they finish on their own.
			return ctx.Err()
		}
		state.PendingScan = scan
	}
}

// startTask starts the task's workflow as an abandoned child: it outlives
// this run of the project workflow (continue-as-new, restarts). It returns
// false only when the start failed for a reason other than the task already
// having a workflow.
func startTask(ctx workflow.Context, projectID, taskID string, limits Limits) bool {
	cctx := workflow.WithChildOptions(ctx, workflow.ChildWorkflowOptions{
		WorkflowID:            TaskWorkflowID(taskID),
		ParentClosePolicy:     enumspb.PARENT_CLOSE_POLICY_ABANDON,
		WorkflowIDReusePolicy: enumspb.WORKFLOW_ID_REUSE_POLICY_ALLOW_DUPLICATE,
		TypedSearchAttributes: temporal.NewSearchAttributes(
			saProject.ValueSet(projectID),
			saTaskID.ValueSet(taskID),
			saPhase.ValueSet(PhaseRouting),
		),
	})
	child := workflow.ExecuteChildWorkflow(cctx, TaskWorkflow, TaskInput{TaskID: taskID, ProjectID: projectID, Limits: limits})
	var exec workflow.Execution
	err := child.GetChildWorkflowExecution().Get(ctx, &exec)
	if err == nil {
		return true
	}
	var already *temporal.ChildWorkflowExecutionAlreadyStartedError
	if errors.As(err, &already) {
		return true // someone (a previous generation, another instance) owns it
	}
	workflow.GetLogger(ctx).Warn("could not start task workflow", "task", taskID, "error", err)
	return false
}

func drainProjectSignals(changed, finished workflow.ReceiveChannel, running map[string]bool) {
	for changed.ReceiveAsync(nil) {
	}
	var f TaskFinished
	for finished.ReceiveAsync(&f) {
		delete(running, f.TaskID)
	}
}

func keys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sortStrings(out) // deterministic order for history and queries
	return out
}
