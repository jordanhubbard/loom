package taskexecutor

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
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
