package engine

import (
	"errors"
	"fmt"
	"time"

	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/workflow"
)

// Limits carries timing settings into workflows, which can't read config.
type Limits struct {
	RunTimeout       time.Duration `json:"run_timeout"`
	HeartbeatTimeout time.Duration `json:"heartbeat_timeout"`
}

func (l Limits) withDefaults() Limits {
	if l.RunTimeout <= 0 {
		l.RunTimeout = 2 * time.Hour
	}
	if l.HeartbeatTimeout <= 0 {
		l.HeartbeatTimeout = 5 * time.Minute
	}
	return l
}

// TaskInput starts (or continues) a TaskWorkflow.
type TaskInput struct {
	TaskID    string `json:"task_id"`
	ProjectID string `json:"project_id"`
	Limits    Limits `json:"limits"`
	// Carried across continue-as-new.
	Resume *TaskState `json:"resume,omitempty"`
}

// Waits. Durable timers, so a Loom restart doesn't reset them.
const (
	// NoAgentRetry: no idle agent fits; look again after this.
	NoAgentRetry = 30 * time.Second
	// ProviderRetry: every provider is down or rate-limited past the
	// activity's own retries. The task keeps its owner and its run count.
	ProviderRetry = 10 * time.Minute
	// AuthRetry: the provider rejected our credentials. Someone has to fix
	// config; I check back slowly.
	AuthRetry = 2 * time.Hour
	// ParkedCheck: while waiting on a decision or a human, I re-read the
	// tracker this often in case the task was reopened or closed there.
	ParkedCheck = 15 * time.Minute
)

// Error types an agent run returns (temporal.ApplicationError types).
const (
	ErrProviderUnavailable = "ProviderUnavailable" // retry later; not the owner's fault
	ErrProviderAuth        = "ProviderAuth"        // credentials rejected
	ErrAgentFailure        = "AgentFailure"        // the run broke; counts as an unfinished run
)

// TaskWorkflow owns one task until it closes.
func TaskWorkflow(ctx workflow.Context, in TaskInput) (TaskState, error) {
	limits := in.Limits.withDefaults()
	st := TaskState{TaskID: in.TaskID, ProjectID: in.ProjectID, Phase: PhaseRouting}
	if in.Resume != nil {
		st = *in.Resume
	}
	log := workflow.GetLogger(ctx)
	var a *Activities
	// A reassign that lands while the task is parked wakes waitWhileParked.
	reassigned := workflow.NewBufferedChannel(ctx, 1)

	if err := workflow.SetQueryHandler(ctx, QueryState, func() (TaskState, error) { return st, nil }); err != nil {
		return st, err
	}
	if err := workflow.SetUpdateHandlerWithOptions(ctx, UpdateReassign,
		func(ctx workflow.Context, r Reassign) (TaskState, error) {
			if st.Ownership.Owner != "" && st.Ownership.Owner != r.AgentID {
				st.Ownership.Handoffs++
			}
			st.Ownership = Ownership{Owner: r.AgentID, Handoffs: st.Ownership.Handoffs}
			if st.Phase == PhaseBlocked || st.Phase == PhaseAwaitingDecision {
				reassigned.SendAsync(r.AgentID)
			}
			return st, nil
		},
		workflow.UpdateHandlerOptions{Validator: func(ctx workflow.Context, r Reassign) error {
			if r.AgentID == "" {
				return errors.New("agent_id is required")
			}
			if st.Phase == PhaseRunning {
				return errors.New("a run is in progress; I reassign between runs, not during one")
			}
			return nil
		}},
	); err != nil {
		return st, err
	}

	sctx := workflow.WithActivityOptions(ctx, statelessActivityOptions)
	wsQueue := WorkspaceQueue(workflow.GetInfo(ctx).TaskQueueName, in.ProjectID)
	rctx := workflow.WithActivityOptions(ctx, workflow.ActivityOptions{
		TaskQueue:           wsQueue,
		StartToCloseTimeout: limits.RunTimeout,
		HeartbeatTimeout:    limits.HeartbeatTimeout,
		// A retry resumes the run from its saved conversation. Agent
		// failures and bad credentials are the workflow's call, not a retry.
		RetryPolicy: &temporal.RetryPolicy{
			InitialInterval:        30 * time.Second,
			BackoffCoefficient:     2,
			MaximumInterval:        5 * time.Minute,
			MaximumAttempts:        4,
			NonRetryableErrorTypes: []string{ErrAgentFailure, ErrProviderAuth},
		},
	})

	// Bringing up the project's container can mean a docker build.
	pctx := workflow.WithActivityOptions(ctx, workflow.ActivityOptions{
		TaskQueue:           wsQueue,
		StartToCloseTimeout: 30 * time.Minute,
		RetryPolicy:         &temporal.RetryPolicy{InitialInterval: 30 * time.Second, MaximumAttempts: 3},
	})

	decisions := workflow.GetSignalChannel(ctx, SignalDecision)
	unblocks := workflow.GetSignalChannel(ctx, SignalUnblock)

	setPhase := func(p string) {
		st.Phase = p
		_ = workflow.UpsertTypedSearchAttributes(ctx, saPhase.ValueSet(p), saOwner.ValueSet(st.Ownership.Owner))
	}
	// notifyProject frees this task's slot in the project's queue: on
	// delivery, and whenever the task parks waiting on someone.
	notifyProject := func() {
		f := workflow.SignalExternalWorkflow(ctx, ProjectWorkflowID(in.ProjectID), "", SignalTaskFinished,
			TaskFinished{TaskID: in.TaskID, Phase: st.Phase})
		_ = f.Get(ctx, nil) // no project workflow running is fine
	}
	finish := func(p string) (TaskState, error) {
		setPhase(p)
		notifyProject()
		return st, nil
	}

	// Claim: mark in progress in the tracker and learn its deadline and any
	// ownership recorded before this workflow existed.
	if in.Resume == nil {
		var c ClaimResult
		if err := workflow.ExecuteActivity(sctx, a.Claim, ClaimRequest{TaskID: in.TaskID}).Get(ctx, &c); err != nil {
			return st, fmt.Errorf("claim %s: %w", in.TaskID, err)
		}
		if c.Closed {
			return finish(PhaseClosedElsewhere)
		}
		st.Ownership = c.Ownership
		st.Due = c.Due
		if c.Ownership.Owner != "" {
			// It was mid-flight under the old executor; keep its owner.
			st.Phase = PhaseRunning
		}
	}
	if st.Due != nil {
		_ = workflow.UpsertTypedSearchAttributes(ctx, saDue.ValueSet(*st.Due))
		due := *st.Due
		workflow.Go(ctx, func(gctx workflow.Context) {
			if d := due.Sub(workflow.Now(gctx)); d > 0 {
				if workflow.Sleep(gctx, d) != nil {
					return
				}
			}
			st.Overdue = true
		})
	}
	setPhase(st.Phase)

	for {
		if ctx.Err() != nil {
			// Cancelled: hand the task back to the tracker unowned, so a
			// person (or a later workflow) can pick it up, and stop.
			dctx, _ := workflow.NewDisconnectedContext(ctx)
			dctx = workflow.WithActivityOptions(dctx, statelessActivityOptions)
			_ = workflow.ExecuteActivity(dctx, a.Release, st.TaskID).Get(dctx, nil)
			_ = workflow.SignalExternalWorkflow(dctx, ProjectWorkflowID(in.ProjectID), "", SignalTaskFinished,
				TaskFinished{TaskID: in.TaskID, Phase: st.Phase}).Get(dctx, nil)
			return st, ctx.Err()
		}
		if workflow.GetInfo(ctx).GetContinueAsNewSuggested() {
			resume := st
			return st, workflow.NewContinueAsNewError(ctx, TaskWorkflow, TaskInput{
				TaskID: in.TaskID, ProjectID: in.ProjectID, Limits: limits, Resume: &resume,
			})
		}

		switch st.Phase {
		case PhaseRouting:
			var r RouteResult
			if err := workflow.ExecuteActivity(sctx, a.Route, RouteRequest{
				TaskID: in.TaskID, ProjectID: in.ProjectID, Ownership: st.Ownership,
			}).Get(ctx, &r); err != nil {
				log.Warn("routing failed", "task", in.TaskID, "error", err)
				_ = workflow.Sleep(ctx, NoAgentRetry)
				continue
			}
			if r.AgentID == "" {
				_ = workflow.Sleep(ctx, NoAgentRetry)
				continue
			}
			st.Ownership = r.Ownership
			setPhase(PhaseRunning)

		case PhaseRunning:
			if err := workflow.ExecuteActivity(pctx, a.PrepareWorkspace, in.ProjectID).Get(ctx, nil); err != nil {
				// Not the owner's fault: no run counted.
				log.Warn("workspace not ready", "project", in.ProjectID, "error", err)
				setPhase(PhaseWaitingWorkspace)
				st.LastOutcome = "workspace_unavailable"
				_ = workflow.Sleep(ctx, ProviderRetry)
				setPhase(PhaseRunning)
				continue
			}
			var res RunResult
			err := workflow.ExecuteActivity(rctx, a.RunAgent, RunRequest{
				TaskID:    in.TaskID,
				ProjectID: in.ProjectID,
				AgentID:   st.Ownership.Owner,
				Ownership: st.Ownership,
			}).Get(ctx, &res)
			if err != nil {
				var appErr *temporal.ApplicationError
				switch {
				case errors.As(err, &appErr) && appErr.Type() == ErrProviderAuth:
					setPhase(PhaseWaitingProvider)
					st.LastOutcome = "provider_auth"
					_ = workflow.Sleep(ctx, AuthRetry)
					setPhase(PhaseRunning)
					continue
				case errors.As(err, &appErr) && appErr.Type() == ErrAgentFailure:
					res = RunResult{Reason: "error: " + appErr.Message()}
				default:
					// Provider outage, rate limit, heartbeat timeouts past
					// the retry budget. Not the owner's fault: no run counted.
					setPhase(PhaseWaitingProvider)
					st.LastOutcome = "provider_unavailable"
					_ = workflow.Sleep(ctx, ProviderRetry)
					setPhase(PhaseRunning)
					continue
				}
			}

			st.TotalRuns++
			st.LastOutcome = res.Reason
			var step Step
			st.Ownership, step, st.BlockedWhy = Decide(st.Ownership, res.Reason, res.EscalationLanded)

			if err := workflow.ExecuteActivity(sctx, a.RecordOutcome, OutcomeRequest{
				TaskID: in.TaskID, Step: step, Reason: res.Reason,
				Ownership: st.Ownership, BlockedWhy: st.BlockedWhy, Due: st.Due,
			}).Get(ctx, nil); err != nil {
				log.Warn("could not record outcome in the tracker", "task", in.TaskID, "error", err)
			}

			switch step {
			case StepDeliver:
				return finish(PhaseDelivered)
			case StepRunAgain:
				// same owner, next run
			case StepFreshOwner:
				setPhase(PhaseRouting)
			case StepAwaitDecision:
				setPhase(PhaseAwaitingDecision)
				notifyProject()
			case StepBlock:
				setPhase(PhaseBlocked)
				notifyProject()
			}

		case PhaseAwaitingDecision, PhaseBlocked:
			next, done := waitWhileParked(ctx, sctx, a, &st, decisions, unblocks, reassigned)
			if done {
				return finish(next)
			}
			setPhase(next)

		default:
			return st, fmt.Errorf("task %s in unknown phase %q", in.TaskID, st.Phase)
		}
	}
}

// waitWhileParked waits for a decision, an unblock, a reassign, or a change made in the
// tracker by hand. It returns the next phase, and done=true when the task is
// finished.
func waitWhileParked(ctx, sctx workflow.Context, a *Activities, st *TaskState,
	decisions, unblocks, reassigned workflow.ReceiveChannel) (string, bool) {
	for {
		next, done, woke := "", false, false
		timerCtx, cancel := workflow.WithCancel(ctx)
		sel := workflow.NewSelector(ctx)
		sel.AddReceive(decisions, func(c workflow.ReceiveChannel, _ bool) {
			var d Decision
			c.Receive(ctx, &d)
			woke = true
			if d.Outcome == "denied" {
				_ = workflow.ExecuteActivity(sctx, a.RecordOutcome, OutcomeRequest{
					TaskID: st.TaskID, Step: StepDeliver, Reason: "denied: " + d.Rationale,
					Ownership: st.Ownership, Denied: true,
				}).Get(ctx, nil)
				next, done = PhaseClosedElsewhere, true
				return
			}
			st.BlockedWhy = ""
			next = PhaseRunning
		})
		sel.AddReceive(unblocks, func(c workflow.ReceiveChannel, _ bool) {
			var u Unblock
			c.Receive(ctx, &u)
			woke = true
			st.BlockedWhy = ""
			if u.FreshOwner {
				st.Ownership = Ownership{Handoffs: st.Ownership.Handoffs + 1}
				next = PhaseRouting
				return
			}
			st.Ownership.Runs, st.Ownership.ShipNow = 0, false
			next = PhaseRunning
		})
		sel.AddReceive(reassigned, func(c workflow.ReceiveChannel, _ bool) {
			c.Receive(ctx, nil) // the update handler already set the owner
			woke = true
			st.BlockedWhy = ""
			next = PhaseRunning
		})
		sel.AddFuture(workflow.NewTimer(timerCtx, ParkedCheck), func(workflow.Future) {})
		sel.Select(ctx)
		cancel()
		if ctx.Err() != nil {
			return st.Phase, false // the caller's loop sees the cancellation
		}
		if woke {
			if !done {
				_ = workflow.ExecuteActivity(sctx, a.Reopen, ReopenRequest{TaskID: st.TaskID, Ownership: st.Ownership}).Get(ctx, nil)
			}
			return next, done
		}

		// Timer: did someone change it in the tracker?
		var s TrackerStatus
		if err := workflow.ExecuteActivity(sctx, a.Status, st.TaskID).Get(ctx, &s); err != nil {
			continue
		}
		switch {
		case s.Closed:
			return PhaseClosedElsewhere, true
		case s.Open:
			st.BlockedWhy = ""
			st.Ownership.Runs, st.Ownership.ShipNow = 0, false
			return PhaseRunning, false
		}
	}
}
