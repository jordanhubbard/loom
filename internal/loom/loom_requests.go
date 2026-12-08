package loom

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"go.temporal.io/sdk/temporal"

	"github.com/jordanhubbard/loom/internal/actions"
	"github.com/jordanhubbard/loom/internal/engine"
	"github.com/jordanhubbard/loom/internal/worker"
)

// Work a person asks for directly runs through the engine too: the actions a
// chat, pair or REPL reply proposes, and one-off prompts. Each one runs in
// its project's checkout, one at a time with agent runs.

// actionsRequest is the payload of an engine.RequestActions request.
type actionsRequest struct {
	Envelope *actions.ActionEnvelope `json:"envelope"`
	Context  actionContextJSON       `json:"context"`
}

type actionContextJSON struct {
	AgentID   string `json:"agent_id"`
	BeadID    string `json:"bead_id"`
	ProjectID string `json:"project_id"`
	Model     string `json:"model"`
}

// promptRequest is the payload of an engine.RequestPrompt request.
type promptRequest struct {
	AgentID string       `json:"agent_id"`
	Task    *worker.Task `json:"task"`
}

// requestHandlers are what the engine calls to serve requests.
func (a *Loom) requestHandlers() map[string]engine.Handler {
	return map[string]engine.Handler{
		engine.RequestActions: func(ctx context.Context, raw json.RawMessage) (json.RawMessage, error) {
			var req actionsRequest
			if err := json.Unmarshal(raw, &req); err != nil {
				return nil, temporal.NewNonRetryableApplicationError("bad actions request", "BadRequest", err)
			}
			if a.actionRouter == nil {
				return nil, errors.New("no action router")
			}
			results, err := a.actionRouter.Execute(ctx, req.Envelope, actions.ActionContext{
				AgentID: req.Context.AgentID, BeadID: req.Context.BeadID,
				ProjectID: req.Context.ProjectID, Model: req.Context.Model,
			})
			if err != nil && results == nil {
				return nil, err
			}
			return json.Marshal(results)
		},
		engine.RequestPrompt: func(ctx context.Context, raw json.RawMessage) (json.RawMessage, error) {
			var req promptRequest
			if err := json.Unmarshal(raw, &req); err != nil {
				return nil, temporal.NewNonRetryableApplicationError("bad prompt request", "BadRequest", err)
			}
			if a.agentManager == nil {
				return nil, errors.New("no agent manager")
			}
			res, err := a.agentManager.ExecuteTask(ctx, req.AgentID, req.Task)
			if err != nil {
				return nil, err
			}
			return json.Marshal(res)
		},
	}
}

// ExecuteActions runs an action envelope in the project's checkout through
// the engine and returns the results.
func (a *Loom) ExecuteActions(ctx context.Context, env *actions.ActionEnvelope, actx actions.ActionContext) ([]actions.Result, error) {
	if a == nil || a.engine == nil {
		return nil, errEngineOff
	}
	out, err := a.engine.Request(ctx, engine.RequestActions, actx.ProjectID, actionsRequest{
		Envelope: env,
		Context: actionContextJSON{
			AgentID: actx.AgentID, BeadID: actx.BeadID, ProjectID: actx.ProjectID, Model: actx.Model,
		},
	}, 15*time.Minute)
	if err != nil {
		return nil, explainRequestError(err)
	}
	var results []actions.Result
	if err := json.Unmarshal(out, &results); err != nil {
		return nil, err
	}
	return results, nil
}

// RunPrompt runs one agent on a prompt in the project's checkout through the
// engine (POST /api/v1/work).
func (a *Loom) RunPrompt(ctx context.Context, agentID string, task *worker.Task, timeout time.Duration) (*worker.TaskResult, error) {
	if a == nil || a.engine == nil {
		return nil, errEngineOff
	}
	out, err := a.engine.Request(ctx, engine.RequestPrompt, task.ProjectID, promptRequest{AgentID: agentID, Task: task}, timeout)
	if err != nil {
		return nil, explainRequestError(err)
	}
	var res worker.TaskResult
	if err := json.Unmarshal(out, &res); err != nil {
		return nil, err
	}
	return &res, nil
}

// explainRequestError unwraps the workflow error to the reason a person
// can act on.
func explainRequestError(err error) error {
	var appErr *temporal.ApplicationError
	if errors.As(err, &appErr) {
		if appErr.Type() == engine.ErrWorkspaceBusy {
			return fmt.Errorf("%w: %s", ErrWorkspaceBusy, appErr.Message())
		}
		return errors.New(appErr.Message())
	}
	return err
}

// ErrWorkspaceBusy: an agent run held the checkout for longer than a request
// waits.
var ErrWorkspaceBusy = errors.New("workspace busy")
