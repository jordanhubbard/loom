package taskexecutor

import (
	"testing"

	"github.com/jordanhubbard/loom/internal/persona"
	"github.com/jordanhubbard/loom/pkg/models"
)

// Eval finding (eval/text-ablation): role hints read only tags, so a task
// whose title names a CVE but whose tag is a generic "bug" never reached the
// security lens. The title is often the only signal a filer gives.
func TestSecurityTitleRoutesToSecurityLens(t *testing.T) {
	m := persona.NewManager("../../personas/default")
	agent := func(role string) *models.Agent {
		p, err := m.LoadPersona(role)
		if err != nil {
			t.Fatalf("load %s: %v", role, err)
		}
		return &models.Agent{ID: role, Role: role, Persona: p}
	}
	// engineering-manager first: ties go to the first agent listed.
	pool := []*models.Agent{agent("engineering-manager"), agent("code-reviewer")}

	for _, title := range []string{
		"CVE-2026-1234: path traversal in file handler",
		"Patch XSS vulnerability in the login form",
		"Rotate the API key leaked in config.yaml",
	} {
		task := &models.Task{Title: title, Tags: []string{"bug"}}
		if got := pickAgent(pool, task); got.Role != "code-reviewer" {
			t.Errorf("%q routed to %s, want code-reviewer (the security lens)", title, got.Role)
		}
	}
}

// Ordinary words in a title must not pull a task to a lens: only the
// unambiguous security vocabulary counts.
func TestTitleWordsAloneDoNotHint(t *testing.T) {
	for _, title := range []string{
		"Add a feature flag for the project page",
		"Fix the CI test for the web release",
		"Secure the build cache path",
	} {
		if got := roleHintForBead(&models.Task{Title: title}); got != "" {
			t.Errorf("%q: got hint %q, want none", title, got)
		}
	}
}
