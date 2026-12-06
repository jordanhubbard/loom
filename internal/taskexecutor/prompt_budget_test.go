package taskexecutor

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jordanhubbard/loom/internal/agentdocs"
	"github.com/jordanhubbard/loom/pkg/models"
)

func TestBeadInstructionsStateTheIterationBudget(t *testing.T) {
	if !strings.Contains(beadInstructions, fmt.Sprintf("You have %d iterations", BeadIterationBudget)) {
		t.Error("beadInstructions does not state the executor's iteration budget")
	}
}

// The fallback persona map claims its keys match personas/default/.
func TestFallbackPersonasExist(t *testing.T) {
	for name := range personas {
		if _, err := os.Stat(filepath.Join("../../personas/default", name, "SKILL.md")); err != nil {
			t.Errorf("fallback persona %q has no personas/default/%s/SKILL.md", name, name)
		}
	}
	if _, ok := personas[fallbackPersona]; !ok {
		t.Errorf("fallbackPersona %q is not in the personas map", fallbackPersona)
	}
}

// Ownership, not ceremony: the task prompt, including the SHIP NOW block,
// never tells the owner to file review tasks, wait for approval or hand off.
func TestTaskPromptAddsNoCeremony(t *testing.T) {
	task := &models.Task{ID: "p-1", Context: map[string]string{ctxShipNow: "true", ctxRuns: "2"}}
	for _, v := range agentdocs.CeremonyViolations(buildBeadContext(task, nil)) {
		t.Errorf("task prompt adds ceremony: %q", v)
	}
}
