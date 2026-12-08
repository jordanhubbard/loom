package taskexecutor

import (
	"strings"
	"testing"
	"time"

	"github.com/jordanhubbard/loom/pkg/models"
)

func ptrTime(t time.Time) *time.Time { return &t }

func ids(beads []*models.Task) string {
	out := make([]string, len(beads))
	for i, b := range beads {
		out[i] = b.ID
	}
	return strings.Join(out, ",")
}

func TestSortByUrgency(t *testing.T) {
	now := time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)
	old := now.Add(-48 * time.Hour)

	beads := []*models.Task{
		{ID: "p0-nodate", Priority: 0, CreatedAt: old},
		{ID: "p2-due-tomorrow", Priority: 2, DueDate: ptrTime(now.Add(24 * time.Hour)), CreatedAt: old},
		{ID: "p3-overdue", Priority: 3, DueDate: ptrTime(now.Add(-time.Hour)), CreatedAt: old},
		{ID: "p2-due-next-week", Priority: 2, DueDate: ptrTime(now.Add(7 * 24 * time.Hour)), CreatedAt: old},
		{ID: "p3-in-flight", Priority: 3, CreatedAt: old, Context: map[string]string{ctxOwnerAgent: "a1"}},
		{ID: "p1-nodate-newer", Priority: 1, CreatedAt: now},
		{ID: "p1-nodate-older", Priority: 1, CreatedAt: old},
	}
	sortByUrgency(beads, nil, now)

	want := "p3-in-flight,p3-overdue,p2-due-tomorrow,p2-due-next-week,p0-nodate,p1-nodate-older,p1-nodate-newer"
	if got := ids(beads); got != want {
		t.Errorf("order:\n got %s\nwant %s", got, want)
	}
}

func TestSortByUrgencyInheritsProjectDeadline(t *testing.T) {
	now := time.Now()
	projectDue := ptrTime(now.Add(-time.Hour)) // project is overdue
	beads := []*models.Task{
		{ID: "own-date-far", Priority: 0, DueDate: ptrTime(now.Add(30 * 24 * time.Hour))},
		{ID: "inherits-overdue", Priority: 3},
	}
	sortByUrgency(beads, projectDue, now)
	if beads[0].ID != "inherits-overdue" {
		t.Errorf("bead without its own date should inherit the overdue project deadline; got %s", ids(beads))
	}
}

func TestPickAgentPrefersOwner(t *testing.T) {
	docs := &models.Agent{ID: "docs", Role: "documentation-manager",
		Persona: &models.Persona{FocusAreas: []string{"docs"}}}
	owner := &models.Agent{ID: "owner", Role: "qa-engineer"}
	b := &models.Task{Title: "Update docs", Tags: []string{"docs"},
		Context: map[string]string{ctxOwnerAgent: "owner"}}

	if got := pickAgent([]*models.Agent{docs, owner}, b); got != owner {
		t.Errorf("owner should keep the bead even when someone else fits better; got %v", got.ID)
	}
}

func TestPickAgentBySkillNotTitle(t *testing.T) {
	em := &models.Agent{ID: "em", Role: "engineering-manager"}
	ops := &models.Agent{ID: "ops", Role: "devops-engineer",
		Persona: &models.Persona{FocusAreas: []string{"docker", "ci"}}}
	b := &models.Task{Title: "Fix the Docker build", Tags: []string{"bug"}}

	if got := pickAgent([]*models.Agent{em, ops}, b); got != ops {
		t.Errorf("docker bead should go to the agent with docker skills; got %v", got.ID)
	}
}

func TestPickAgentAnyoneCanBuild(t *testing.T) {
	a := &models.Agent{ID: "a", Role: "cfo"}
	b := &models.Task{Title: "Something nobody specializes in"}
	if got := pickAgent([]*models.Agent{a}, b); got != a {
		t.Errorf("with one idle agent, it gets the bead regardless of title; got %v", got)
	}
	if got := pickAgent(nil, b); got != nil {
		t.Errorf("no idle agents should return nil")
	}
}

func TestDeadlineLine(t *testing.T) {
	now := time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)
	if s := deadlineLine(nil, now); s != "" {
		t.Errorf("no deadline should render nothing, got %q", s)
	}
	if s := deadlineLine(ptrTime(now.Add(-2*time.Hour)), now); !strings.Contains(s, "OVERDUE") {
		t.Errorf("overdue deadline should say so, got %q", s)
	}
	if s := deadlineLine(ptrTime(now.Add(3*time.Hour)), now); !strings.Contains(s, "3h0m0s left") {
		t.Errorf("future deadline should show time left, got %q", s)
	}
}

func TestBuildBeadContextShipNow(t *testing.T) {
	b := &models.Task{ID: "b1", Context: map[string]string{ctxShipNow: "true", ctxRuns: "2", ctxLastOutcome: "max_iterations"}}
	out := buildBeadContext(b, nil)
	if !strings.Contains(out, "SHIP NOW") || !strings.Contains(out, "run 3") {
		t.Errorf("ship_now bead should carry the ship-now instruction for run 3:\n%s", out)
	}
	if strings.Contains(out, "- "+ctxOwnerAgent) {
		t.Errorf("internal ownership keys should not leak into the prompt")
	}

	plain := buildBeadContext(&models.Task{ID: "b2"}, nil)
	if strings.Contains(plain, "SHIP NOW") {
		t.Errorf("fresh bead should not get the ship-now instruction")
	}
	if !strings.Contains(plain, "You own this bead") {
		t.Errorf("every bead should carry the ownership contract")
	}
}

func TestRoleHintHasNoManagerDefault(t *testing.T) {
	if got := roleHintForBead(&models.Task{Tags: []string{"errand"}}); got != "personal-assistant" {
		t.Errorf("errand tag should hint personal-assistant, got %q", got)
	}
	if got := roleHintForBead(&models.Task{Title: "plain task"}); got != "" {
		t.Errorf("untagged bead should have no role hint, got %q", got)
	}
	if got := personaForBead(&models.Task{Tags: []string{"ci"}}); got != "devops-engineer" {
		t.Errorf("ci bead fallback persona = %q, want devops-engineer", got)
	}
	if personas[personaForBead(&models.Task{Tags: []string{"qa"}})] == "" {
		t.Errorf("fallback persona must exist in the personas map")
	}
}
