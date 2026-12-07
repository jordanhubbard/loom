package engine

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	enumspb "go.temporal.io/api/enums/v1"
	"go.temporal.io/api/serviceerror"
	"go.temporal.io/sdk/activity"
	"go.temporal.io/sdk/client"
	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/workflow"

	"github.com/jordanhubbard/loom/pkg/models"
)

// Context keys I keep on a task in its tracker. They mirror the workflow's
// Ownership so people reading the issue (and the agent reviews) see it.
const (
	CtxOwnerAgent    = "owner_agent"
	CtxHandoffs      = "handoffs"
	CtxRuns          = "runs"
	CtxLastOutcome   = "last_outcome"
	CtxShipNow       = "ship_now"
	CtxDeliveredBy   = "delivered_by"
	CtxDeliveredAt   = "delivered_at"
	CtxDeliveredLate = "delivered_late"
	CtxBlockedReason = "blocked_reason"
	CtxWorkflow      = "workflow_id"
)

// statelessActivityOptions: tracker reads and writes, routing. Short, and
// retried freely: every one of them is idempotent.
var statelessActivityOptions = workflow.ActivityOptions{
	StartToCloseTimeout: time.Minute,
	RetryPolicy: &temporal.RetryPolicy{
		InitialInterval:    2 * time.Second,
		BackoffCoefficient: 2,
		MaximumInterval:    time.Minute,
		MaximumAttempts:    10,
	},
}

// TaskStore is the part of tasks.Service the activities use.
type TaskStore interface {
	GetTask(id string) (*models.Task, error)
	UpdateTask(id string, updates map[string]interface{}) error
	GetReadyTasks(projectID string) ([]*models.Task, error)
	Refresh(projectID string)
}

// AgentRunner runs a task's owner agent once: one full action loop, from
// prompt to terminal reason. taskexecutor implements it.
type AgentRunner interface {
	// Route picks the agent that should own the task: the recorded owner if
	// it's free, otherwise the best idle skill fit. "" means nobody is free.
	Route(ctx context.Context, task *models.Task, preferredOwner string) (agentID string, err error)
	// Run executes one run and returns the loop's terminal reason.
	Run(ctx context.Context, task *models.Task, agentID string, shipNow bool, runs int) (reason string, err error)
	// ClearConversation drops the saved conversation for a task, so a fresh
	// owner starts clean.
	ClearConversation(taskID string)
	// ReleaseAgent marks the agent idle again.
	ReleaseAgent(agentID string)
}

// Errors an AgentRunner returns to say why a run didn't happen.
var (
	ErrNoProvider    = errors.New("no LLM provider is available")
	ErrProviderLimit = errors.New("provider rate limit or outage")
	ErrBadCredential = errors.New("provider rejected credentials")
)

// Job is a named piece of background work a Schedule runs.
type Job func(ctx context.Context) error

// Activities holds the dependencies of every activity. Workflows reference
// its methods through a nil *Activities; Temporal dispatches by name.
type Activities struct {
	Tasks    TaskStore
	Runner   AgentRunner
	DueDate  func(projectID string) *time.Time // project deadline, or nil
	Order    func(ts []*models.Task, projectDue *time.Time, now time.Time)
	Temporal client.Client
	Jobs     map[string]Job
	Now      func() time.Time
	// RunSlots caps concurrent agent runs on this process across projects:
	// the providers' rate limits, not CPU, are the constraint.
	RunSlots chan struct{}
	// Workspace brings up whatever a project's runs need (its container),
	// or is nil when nothing does. It must be cheap when already up.
	Workspace func(ctx context.Context, projectID string) error
	// Requests serve RequestWorkflow, by kind (RequestActions, RequestPrompt).
	Requests map[string]Handler
}

// PrepareWorkspace runs on the project's workspace queue before every agent
// run and every action batch.
func (a *Activities) PrepareWorkspace(ctx context.Context, projectID string) error {
	if a.Workspace == nil {
		return nil
	}
	return a.Workspace(ctx, projectID)
}

func (a *Activities) now() time.Time {
	if a.Now != nil {
		return a.Now()
	}
	return time.Now()
}

// ReadyTasks returns the project's claimable tasks in scheduling order:
// in-flight, overdue, soonest due, priority, age.
func (a *Activities) ReadyTasks(ctx context.Context, projectID string) ([]ReadyTask, error) {
	a.Tasks.Refresh(projectID)
	ts, err := a.Tasks.GetReadyTasks(projectID)
	if err != nil {
		return nil, err
	}
	var due *time.Time
	if a.DueDate != nil {
		due = a.DueDate(projectID)
	}
	if a.Order != nil {
		a.Order(ts, due, a.now())
	}
	out := make([]ReadyTask, 0, len(ts))
	for _, t := range ts {
		if t == nil {
			continue
		}
		// Decisions that need human authority are for people, not agents.
		if t.Type == "decision" && t.Context["requires_human"] == "true" {
			continue
		}
		d := t.DueDate
		if d == nil {
			d = due
		}
		out = append(out, ReadyTask{ID: t.ID, Due: d})
	}
	return out, nil
}

// StillRunning returns which of the given task workflows are still running.
func (a *Activities) StillRunning(ctx context.Context, taskIDs []string) ([]string, error) {
	var out []string
	for _, id := range taskIDs {
		d, err := a.Temporal.DescribeWorkflowExecution(ctx, TaskWorkflowID(id), "")
		if err != nil {
			var nf *serviceerror.NotFound
			if errors.As(err, &nf) {
				continue
			}
			return nil, err
		}
		if d.GetWorkflowExecutionInfo().GetStatus() == enumspb.WORKFLOW_EXECUTION_STATUS_RUNNING {
			out = append(out, id)
		}
	}
	return out, nil
}

// ClaimRequest and ClaimResult: Claim.
type ClaimRequest struct {
	TaskID string `json:"task_id"`
}
type ClaimResult struct {
	Closed    bool       `json:"closed"`
	Due       *time.Time `json:"due,omitempty"`
	Ownership Ownership  `json:"ownership"`
}

// Claim marks the task in progress and reads what the workflow needs to know
// about it. Ownership recorded by the old executor is carried over.
func (a *Activities) Claim(ctx context.Context, req ClaimRequest) (ClaimResult, error) {
	t, err := a.Tasks.GetTask(req.TaskID)
	if err != nil {
		return ClaimResult{}, err
	}
	if t.Status == models.TaskStatusClosed {
		return ClaimResult{Closed: true}, nil
	}
	res := ClaimResult{Due: t.DueDate, Ownership: ownershipFrom(t.Context)}
	if res.Due == nil && a.DueDate != nil {
		res.Due = a.DueDate(t.ProjectID)
	}
	info := activity.GetInfo(ctx)
	return res, a.Tasks.UpdateTask(req.TaskID, map[string]interface{}{
		"status":  models.TaskStatusInProgress,
		"context": map[string]string{CtxWorkflow: info.WorkflowExecution.ID},
	})
}

// RouteRequest and RouteResult: Route.
type RouteRequest struct {
	TaskID    string    `json:"task_id"`
	ProjectID string    `json:"project_id"`
	Ownership Ownership `json:"ownership"`
}
type RouteResult struct {
	AgentID   string    `json:"agent_id"`
	Ownership Ownership `json:"ownership"`
}

// Route picks the task's owner and records it. Moving to a different agent
// than the recorded owner counts as a handoff.
func (a *Activities) Route(ctx context.Context, req RouteRequest) (RouteResult, error) {
	t, err := a.Tasks.GetTask(req.TaskID)
	if err != nil {
		return RouteResult{}, err
	}
	agentID, err := a.Runner.Route(ctx, t, req.Ownership.Owner)
	if err != nil || agentID == "" {
		return RouteResult{}, err
	}
	o := req.Ownership
	if o.Owner != "" && o.Owner != agentID {
		o.Handoffs++
		o.Runs, o.ShipNow = 0, false
	}
	o.Owner = agentID
	return RouteResult{AgentID: agentID, Ownership: o}, a.Tasks.UpdateTask(req.TaskID, map[string]interface{}{
		"assigned_to": agentID,
		"context":     ownershipContext(o),
	})
}

// RunRequest and RunResult: RunAgent.
type RunRequest struct {
	TaskID    string    `json:"task_id"`
	ProjectID string    `json:"project_id"`
	AgentID   string    `json:"agent_id"`
	Ownership Ownership `json:"ownership"`
}
type RunResult struct {
	Reason           string `json:"reason"`
	EscalationLanded bool   `json:"escalation_landed"`
}

// RunAgent runs the owner once. It runs on the project's workspace queue, so
// it has the checkout to itself. Progress heartbeats come from the runner.
func (a *Activities) RunAgent(ctx context.Context, req RunRequest) (RunResult, error) {
	t, err := a.Tasks.GetTask(req.TaskID)
	if err != nil {
		return RunResult{}, err // tracker hiccup: retryable
	}
	if t.Status == models.TaskStatusClosed {
		return RunResult{Reason: ReasonCompleted}, nil
	}
	if a.RunSlots != nil {
		if err := a.acquireRunSlot(ctx); err != nil {
			return RunResult{}, temporal.NewApplicationError(err.Error(), ErrProviderUnavailable, err)
		}
		defer func() { <-a.RunSlots }()
	}
	defer a.Runner.ReleaseAgent(req.AgentID)
	reason, err := a.Runner.Run(ctx, t, req.AgentID, req.Ownership.ShipNow, req.Ownership.Runs)
	switch {
	case err == nil:
	case errors.Is(err, ErrBadCredential):
		return RunResult{}, temporal.NewNonRetryableApplicationError(err.Error(), ErrProviderAuth, err)
	case errors.Is(err, ErrNoProvider), errors.Is(err, ErrProviderLimit),
		errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		return RunResult{}, temporal.NewApplicationError(err.Error(), ErrProviderUnavailable, err)
	default:
		return RunResult{}, temporal.NewNonRetryableApplicationError(err.Error(), ErrAgentFailure, err)
	}

	res := RunResult{Reason: reason}
	if reason == ReasonEscalated {
		if fresh, ferr := a.Tasks.GetTask(req.TaskID); ferr == nil && fresh.Context["escalated_to_ceo_at"] != "" {
			res.EscalationLanded = true
		}
	}
	if reason == ReasonParseFailures {
		// The conversation itself is the problem; start the next run clean.
		a.Runner.ClearConversation(req.TaskID)
	}
	return res, nil
}

// acquireRunSlot waits for a run slot, heartbeating so Temporal knows I'm
// alive while queued.
func (a *Activities) acquireRunSlot(ctx context.Context) error {
	t := time.NewTicker(20 * time.Second)
	defer t.Stop()
	for {
		select {
		case a.RunSlots <- struct{}{}:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		case <-t.C:
			activity.RecordHeartbeat(ctx, "waiting for a run slot")
		}
	}
}

// OutcomeRequest: RecordOutcome.
type OutcomeRequest struct {
	TaskID     string     `json:"task_id"`
	Step       Step       `json:"step"`
	Reason     string     `json:"reason"`
	Ownership  Ownership  `json:"ownership"`
	BlockedWhy string     `json:"blocked_why,omitempty"`
	Due        *time.Time `json:"due,omitempty"`
	Denied     bool       `json:"denied,omitempty"`
}

// RecordOutcome writes a run's result to the tracker.
func (a *Activities) RecordOutcome(ctx context.Context, req OutcomeRequest) error {
	c := ownershipContext(req.Ownership)
	c[CtxLastOutcome] = req.Reason
	upd := map[string]interface{}{"context": c}

	switch req.Step {
	case StepDeliver:
		upd["status"] = models.TaskStatusClosed
		upd["assigned_to"] = ""
		if req.Denied {
			upd["comment"] = "Closed: the decision was to not do this. " + req.Reason
			break
		}
		now := a.now().UTC()
		c[CtxDeliveredBy] = req.Ownership.Owner
		c[CtxDeliveredAt] = now.Format(time.RFC3339)
		c[CtxDeliveredLate] = strconv.FormatBool(req.Due != nil && now.After(*req.Due))
		c[CtxShipNow] = ""
	case StepRunAgain:
		upd["status"] = models.TaskStatusInProgress
	case StepFreshOwner:
		a.Runner.ClearConversation(req.TaskID)
		upd["status"] = models.TaskStatusInProgress
		upd["assigned_to"] = ""
	case StepAwaitDecision, StepBlock:
		upd["status"] = models.TaskStatusBlocked
		upd["assigned_to"] = ""
		c[CtxBlockedReason] = req.BlockedWhy
		if req.Step == StepBlock {
			upd["comment"] = fmt.Sprintf("I've blocked this for a person: %s. Unblock it in Loom, or reopen the issue, and I'll pick it up again.", req.BlockedWhy)
		}
	}
	return a.Tasks.UpdateTask(req.TaskID, upd)
}

// ReopenRequest: Reopen.
type ReopenRequest struct {
	TaskID    string    `json:"task_id"`
	Ownership Ownership `json:"ownership"`
}

// Reopen moves a parked task back to in progress.
func (a *Activities) Reopen(ctx context.Context, req ReopenRequest) error {
	c := ownershipContext(req.Ownership)
	c[CtxBlockedReason] = ""
	return a.Tasks.UpdateTask(req.TaskID, map[string]interface{}{
		"status":      models.TaskStatusInProgress,
		"assigned_to": req.Ownership.Owner,
		"context":     c,
	})
}

// Release hands a task back to the tracker: open and unassigned, ownership
// record kept. Used when its workflow is cancelled.
func (a *Activities) Release(ctx context.Context, taskID string) error {
	t, err := a.Tasks.GetTask(taskID)
	if err != nil || t.Status == models.TaskStatusClosed {
		return err
	}
	return a.Tasks.UpdateTask(taskID, map[string]interface{}{
		"status":      models.TaskStatusOpen,
		"assigned_to": "",
		"comment":     "My workflow for this task was cancelled; I've put it back as open.",
	})
}

// TrackerStatus: Status.
type TrackerStatus struct {
	Open   bool `json:"open"`   // someone reopened it by hand
	Closed bool `json:"closed"` // someone closed it by hand
}

// Status reads the task's tracker status, skipping my cache.
func (a *Activities) Status(ctx context.Context, taskID string) (TrackerStatus, error) {
	t, err := a.Tasks.GetTask(taskID)
	if err != nil {
		return TrackerStatus{}, err
	}
	return TrackerStatus{
		Open:   t.Status == models.TaskStatusOpen || t.Status == models.TaskStatusInProgress,
		Closed: t.Status == models.TaskStatusClosed,
	}, nil
}

// RunJob runs one named background job.
func (a *Activities) RunJob(ctx context.Context, name string) error {
	job, ok := a.Jobs[name]
	if !ok {
		return temporal.NewNonRetryableApplicationError("unknown job "+name, "UnknownJob", nil)
	}
	return job(ctx)
}

func ownershipFrom(c map[string]string) Ownership {
	if c == nil {
		return Ownership{}
	}
	runs, _ := strconv.Atoi(c[CtxRuns])
	handoffs, _ := strconv.Atoi(c[CtxHandoffs])
	return Ownership{Owner: c[CtxOwnerAgent], Runs: runs, Handoffs: handoffs, ShipNow: c[CtxShipNow] == "true"}
}

func ownershipContext(o Ownership) map[string]string {
	ship := ""
	if o.ShipNow {
		ship = "true"
	}
	return map[string]string{
		CtxOwnerAgent: o.Owner,
		CtxRuns:       strconv.Itoa(o.Runs),
		CtxHandoffs:   strconv.Itoa(o.Handoffs),
		CtxShipNow:    ship,
	}
}
