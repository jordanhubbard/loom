package engine

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/stretchr/testify/mock"
	enumspb "go.temporal.io/api/enums/v1"
	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/testsuite"
)

func newRequestEnv() *testsuite.TestWorkflowEnvironment {
	var ts testsuite.WorkflowTestSuite
	env := ts.NewTestWorkflowEnvironment()
	env.RegisterWorkflow(RequestWorkflow)
	env.RegisterActivity(&Activities{})
	return env
}

func TestRequestPreparesTheWorkspaceThenRunsInIt(t *testing.T) {
	env := newRequestEnv()
	var a *Activities
	var order []string
	env.OnActivity(a.PrepareWorkspace, mock.Anything, "p").Return(func(context.Context, string) error {
		order = append(order, "prepare")
		return nil
	})
	env.OnActivity(a.HandleRequest, mock.Anything, mock.Anything).Return(
		func(_ context.Context, in HandleRequestInput) (json.RawMessage, error) {
			order = append(order, "handle:"+in.Kind)
			return json.RawMessage(`{"ok":true}`), nil
		})
	env.ExecuteWorkflow(RequestWorkflow, RequestInput{Kind: RequestActions, ProjectID: "p", Queue: "loom-ws-p", Payload: json.RawMessage(`{}`)})
	if err := env.GetWorkflowError(); err != nil {
		t.Fatal(err)
	}
	var out json.RawMessage
	_ = env.GetWorkflowResult(&out)
	if string(out) != `{"ok":true}` || len(order) != 2 || order[0] != "prepare" || order[1] != "handle:actions" {
		t.Fatalf("out=%s order=%v", out, order)
	}
}

func TestRequestIsNotRetried(t *testing.T) {
	env := newRequestEnv()
	var a *Activities
	calls := 0
	env.OnActivity(a.PrepareWorkspace, mock.Anything, mock.Anything).Return(nil)
	env.OnActivity(a.HandleRequest, mock.Anything, mock.Anything).Return(
		func(context.Context, HandleRequestInput) (json.RawMessage, error) {
			calls++
			return nil, errors.New("action failed")
		})
	env.ExecuteWorkflow(RequestWorkflow, RequestInput{Kind: RequestPrompt, ProjectID: "p", Queue: "q"})
	if env.GetWorkflowError() == nil || calls != 1 {
		t.Fatalf("err=%v calls=%d; a failed request runs once and fails", env.GetWorkflowError(), calls)
	}
}

func TestBusyWorkspaceBecomesWorkspaceBusy(t *testing.T) {
	err := busyOr(temporal.NewTimeoutError(enumsScheduleToStart(), nil), "p")
	var appErr *temporal.ApplicationError
	if !errors.As(err, &appErr) || appErr.Type() != ErrWorkspaceBusy {
		t.Fatalf("got %v", err)
	}
	other := errors.New("boom")
	if busyOr(other, "p") != other {
		t.Fatal("other errors pass through")
	}
}

func TestHandleRequestUnknownKind(t *testing.T) {
	a := &Activities{Requests: map[string]Handler{}}
	_, err := a.HandleRequest(context.Background(), HandleRequestInput{Kind: "nope"})
	var appErr *temporal.ApplicationError
	if !errors.As(err, &appErr) || !appErr.NonRetryable() {
		t.Fatalf("got %v", err)
	}
}

func enumsScheduleToStart() enumspb.TimeoutType { return enumspb.TIMEOUT_TYPE_SCHEDULE_TO_START }
