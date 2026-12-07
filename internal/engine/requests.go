package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	enumspb "go.temporal.io/api/enums/v1"
	"go.temporal.io/sdk/client"
	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/workflow"
)

// Requests are work a person asks for directly: the actions a chat, pair or
// REPL reply proposes, or a one-off prompt for an agent. They touch a
// project's checkout, so they run on its workspace queue behind any agent
// run, never beside one.

// Request kinds.
const (
	RequestActions = "actions" // execute an action envelope
	RequestPrompt  = "prompt"  // one agent run on a prompt (POST /api/v1/work)
)

// RequestBusyWait is how long a request waits for a busy checkout before I
// give up and say so.
const RequestBusyWait = 2 * time.Minute

// ErrWorkspaceBusy is the application error type for a request that waited
// RequestBusyWait for the checkout.
const ErrWorkspaceBusy = "WorkspaceBusy"

// Handler serves one request kind. Its input and output are JSON, so the
// engine doesn't need to know the action or worker types.
type Handler func(ctx context.Context, payload json.RawMessage) (json.RawMessage, error)

// RequestInput is RequestWorkflow's argument.
type RequestInput struct {
	Kind      string          `json:"kind"`
	ProjectID string          `json:"project_id"`
	Queue     string          `json:"queue"` // workspace queue, or the base queue for no project
	Payload   json.RawMessage `json:"payload"`
	Timeout   time.Duration   `json:"timeout"`
}

// HandleRequestInput is the HandleRequest activity's argument.
type HandleRequestInput struct {
	Kind    string          `json:"kind"`
	Payload json.RawMessage `json:"payload"`
}

// RequestWorkflow brings up the project's workspace and runs one request in
// it. Requests aren't retried: an action batch or a prompt run isn't safe to
// repeat, and the person who asked is waiting for the answer.
func RequestWorkflow(ctx workflow.Context, in RequestInput) (json.RawMessage, error) {
	if in.Timeout <= 0 {
		in.Timeout = 10 * time.Minute
	}
	var a *Activities
	once := &temporal.RetryPolicy{MaximumAttempts: 1}
	if in.ProjectID != "" {
		pctx := workflow.WithActivityOptions(ctx, workflow.ActivityOptions{
			TaskQueue:              in.Queue,
			ScheduleToStartTimeout: RequestBusyWait,
			StartToCloseTimeout:    30 * time.Minute,
			RetryPolicy:            once,
		})
		if err := workflow.ExecuteActivity(pctx, a.PrepareWorkspace, in.ProjectID).Get(ctx, nil); err != nil {
			return nil, busyOr(err, in.ProjectID)
		}
	}
	rctx := workflow.WithActivityOptions(ctx, workflow.ActivityOptions{
		TaskQueue:              in.Queue,
		ScheduleToStartTimeout: RequestBusyWait,
		StartToCloseTimeout:    in.Timeout,
		RetryPolicy:            once,
	})
	var out json.RawMessage
	err := workflow.ExecuteActivity(rctx, a.HandleRequest, HandleRequestInput{Kind: in.Kind, Payload: in.Payload}).Get(ctx, &out)
	if err != nil {
		return nil, busyOr(err, in.ProjectID)
	}
	return out, nil
}

// busyOr turns a schedule-to-start timeout into a WorkspaceBusy error.
func busyOr(err error, projectID string) error {
	var te *temporal.TimeoutError
	if errors.As(err, &te) && te.TimeoutType() == enumspb.TIMEOUT_TYPE_SCHEDULE_TO_START {
		return temporal.NewNonRetryableApplicationError(
			fmt.Sprintf("an agent run is using project %s's checkout; I waited %s and will run this after it finishes if you ask again", projectID, RequestBusyWait),
			ErrWorkspaceBusy, nil)
	}
	return err
}

// HandleRequest runs one request with the registered handler for its kind.
func (a *Activities) HandleRequest(ctx context.Context, in HandleRequestInput) (json.RawMessage, error) {
	h, ok := a.Requests[in.Kind]
	if !ok {
		return nil, temporal.NewNonRetryableApplicationError("no handler for request kind "+in.Kind, "UnknownRequest", nil)
	}
	return h(ctx, in.Payload)
}

// Request runs one request and waits for its result. With a project, it
// runs in that project's checkout, one at a time with agent runs.
func (e *Engine) Request(ctx context.Context, kind, projectID string, payload interface{}, timeout time.Duration) (json.RawMessage, error) {
	raw, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	queue := e.cfg.TaskQueue
	if projectID != "" {
		e.mu.Lock()
		_, have := e.workspaces[projectID]
		e.mu.Unlock()
		if !have {
			return nil, fmt.Errorf("project %s has no workspace worker on this instance", projectID)
		}
		queue = WorkspaceQueue(e.cfg.TaskQueue, projectID)
	}
	run, err := e.client.ExecuteWorkflow(ctx, client.StartWorkflowOptions{
		ID:                       fmt.Sprintf("request/%s/%s", kind, uuid.NewString()),
		TaskQueue:                e.cfg.TaskQueue,
		WorkflowExecutionTimeout: timeout + RequestBusyWait*2 + 30*time.Minute,
		TypedSearchAttributes:    temporal.NewSearchAttributes(saProject.ValueSet(projectID)),
	}, RequestWorkflow, RequestInput{Kind: kind, ProjectID: projectID, Queue: queue, Payload: raw, Timeout: timeout})
	if err != nil {
		return nil, err
	}
	var out json.RawMessage
	if err := run.Get(ctx, &out); err != nil {
		return nil, err
	}
	return out, nil
}
