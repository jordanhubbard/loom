package taskexecutor

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/jordanhubbard/loom/internal/engine"
	"github.com/jordanhubbard/loom/pkg/models"
)

type fakeAgents struct {
	agents   map[string]*models.Agent
	assigned map[string]string
}

func newFakeAgents(as ...*models.Agent) *fakeAgents {
	f := &fakeAgents{agents: map[string]*models.Agent{}, assigned: map[string]string{}}
	for _, a := range as {
		f.agents[a.ID] = a
	}
	return f
}

func (f *fakeAgents) ListAgentsByProject(p string) []*models.Agent {
	var out []*models.Agent
	for _, a := range f.agents {
		if a.ProjectID == p {
			out = append(out, a)
		}
	}
	return out
}
func (f *fakeAgents) ListAgents() []*models.Agent { return f.ListAgentsByProject("p") }
func (f *fakeAgents) GetAgent(id string) (*models.Agent, error) {
	if a, ok := f.agents[id]; ok {
		return a, nil
	}
	return nil, fmt.Errorf("no agent %s", id)
}
func (f *fakeAgents) UpdateAgentStatus(id, s string) error { f.agents[id].Status = s; return nil }
func (f *fakeAgents) AssignBead(agentID, taskID string) error {
	f.assigned[taskID] = agentID
	f.agents[agentID].Status = "working"
	return nil
}
func (f *fakeAgents) GetIdleAgentsByProject(p string) []*models.Agent {
	var out []*models.Agent
	for _, a := range f.ListAgentsByProject(p) {
		if a.Status != "working" {
			out = append(out, a)
		}
	}
	return out
}

func TestRouteKeepsAnIdleOwner(t *testing.T) {
	owner := &models.Agent{ID: "owner", ProjectID: "p", Role: "qa-engineer", Status: "idle"}
	docs := &models.Agent{ID: "docs", ProjectID: "p", Role: "documentation-manager", Status: "idle",
		Persona: &models.Persona{FocusAreas: []string{"docs"}}}
	am := newFakeAgents(owner, docs)
	e := &Executor{agentManager: am}
	task := &models.Task{ID: "p-1", ProjectID: "p", Tags: []string{"docs"}}

	got, err := e.Route(context.Background(), task, "owner")
	if err != nil || got != "owner" || am.assigned["p-1"] != "owner" {
		t.Fatalf("Route = %q, %v; assigned %v", got, err, am.assigned)
	}
}

func TestRouteFallsBackWhenOwnerIsBusy(t *testing.T) {
	owner := &models.Agent{ID: "owner", ProjectID: "p", Status: "working"}
	docs := &models.Agent{ID: "docs", ProjectID: "p", Role: "documentation-manager", Status: "idle",
		Persona: &models.Persona{FocusAreas: []string{"docs"}}}
	e := &Executor{agentManager: newFakeAgents(owner, docs)}
	got, _ := e.Route(context.Background(), &models.Task{ID: "p-1", ProjectID: "p", Tags: []string{"docs"}}, "owner")
	if got != "docs" {
		t.Fatalf("Route = %q; want the idle skill fit", got)
	}
}

func TestRouteWaitsWhenEveryoneIsBusy(t *testing.T) {
	e := &Executor{agentManager: newFakeAgents(&models.Agent{ID: "a", ProjectID: "p", Status: "working"})}
	got, err := e.Route(context.Background(), &models.Task{ID: "p-1", ProjectID: "p"}, "")
	if err != nil || got != "" {
		t.Fatalf("Route = %q, %v; want \"\" so the workflow waits", got, err)
	}
}

func TestRouteUsesAPersonaWorkerWithoutAgents(t *testing.T) {
	e := &Executor{agentManager: newFakeAgents()}
	got, _ := e.Route(context.Background(), &models.Task{ID: "p-1", ProjectID: "p", Tags: []string{"docs"}}, "")
	if got != anonPrefix+"documentation-manager" {
		t.Fatalf("Route = %q", got)
	}
	// And it sticks with it.
	again, _ := e.Route(context.Background(), &models.Task{ID: "p-1", ProjectID: "p"}, got)
	if again != got {
		t.Fatalf("persona owner changed: %q -> %q", got, again)
	}
}

func TestClassifyRunError(t *testing.T) {
	for msg, want := range map[string]error{
		"provider returned 429 Too Many Requests":   engine.ErrProviderLimit,
		"all providers failed":                      engine.ErrProviderLimit,
		"dial tcp 10.0.0.1:443: connection refused": engine.ErrProviderLimit,
		"401 Unauthorized: invalid api key":         engine.ErrBadCredential,
	} {
		if got := classifyRunError(errors.New(msg)); !errors.Is(got, want) {
			t.Errorf("%q -> %v, want %v", msg, got, want)
		}
	}
	plain := errors.New("index out of range in action handler")
	if got := classifyRunError(plain); errors.Is(got, engine.ErrProviderLimit) || errors.Is(got, engine.ErrBadCredential) {
		t.Errorf("an agent bug was blamed on the provider: %v", got)
	}
	if got := classifyRunError(context.Canceled); !errors.Is(got, context.Canceled) {
		t.Errorf("cancellation lost: %v", got)
	}
}
