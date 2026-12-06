package agentdocs

import (
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"testing"

	"github.com/jordanhubbard/loom/internal/taskexecutor"
)

// The executor truncates injected files at their budget. Anything past it is
// prose no agent reads, so the budget is enforced here, not in a style guide.
func TestInjectedDocsFitTheirBudget(t *testing.T) {
	for file, budget := range map[string]int{
		"AGENTS.md":                 taskexecutor.AgentsMDBudget,
		"docs/LOOM_ARCHITECTURE.md": taskexecutor.ArchitectureDocBudget,
	} {
		data, err := os.ReadFile(filepath.Join(root, file))
		if err != nil {
			t.Fatalf("read %s: %v", file, err)
		}
		if len(data) > budget {
			t.Errorf("%s is %d bytes; the executor truncates it at %d, so the last %d bytes never reach an agent",
				file, len(data), budget, len(data)-budget)
		}
	}
}

// Any iteration count stated in injected docs must be the one the executor runs.
func TestInjectedDocsStateTheRealIterationBudget(t *testing.T) {
	re := regexp.MustCompile(`(?i)\b(\d+) iterations\b`)
	for _, file := range []string{"AGENTS.md", "docs/LOOM_ARCHITECTURE.md"} {
		data, err := os.ReadFile(filepath.Join(root, file))
		if err != nil {
			t.Fatalf("read %s: %v", file, err)
		}
		for _, m := range re.FindAllStringSubmatch(string(data), -1) {
			if n, _ := strconv.Atoi(m[1]); n != taskexecutor.BeadIterationBudget {
				t.Errorf("%s says %q; the executor runs %d", file, m[0], taskexecutor.BeadIterationBudget)
			}
		}
	}
}
