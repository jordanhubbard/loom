package agentdocs

import (
	"os"
	"strings"
	"testing"
)

// Ownership, not ceremony: nothing I hand an agent may tell it to file review
// or QA tasks, wait for approval, or hand its work to someone else.
func TestAgentFacingTextHasNoCeremony(t *testing.T) {
	for _, f := range agentFacingDocs(t) {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, v := range CeremonyViolations(string(b)) {
			t.Errorf("%s adds ceremony around an agent's own work: %q", rel(f), v)
		}
	}
}

// Persona files and the root instructions are read by loops with different
// budgets, so none of them may promise a number.
func TestAgentFacingTextStatesNoIterationBudget(t *testing.T) {
	for _, f := range agentFacingDocs(t) {
		if strings.HasSuffix(f, "LOOM_ARCHITECTURE.md") {
			continue // executor-only; TestInjectedDocsStateTheRealIterationBudget holds it to the real number
		}
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if m := HardcodedIterationBudget(string(b)); m != "" {
			t.Errorf("%s hardcodes an iteration budget (%q)", rel(f), m)
		}
	}
}

func TestCeremonyViolations(t *testing.T) {
	bad := []string{
		"When you finish, file a code review bead for the reviewer.",
		"Create a QA task so someone tests it.",
		"Wait for CEO approval before merging.",
		"Then request approval from the engineering manager.",
		"Hand it off to QA when the build passes.",
		"Every change passes an approval gate.",
		"When done, open a\nreview task for the change.", // wrapped line
		"## Workflow\n- Wait for review before you push.",
	}
	for _, s := range bad {
		if len(CeremonyViolations(s)) == 0 {
			t.Errorf("missed ceremony in %q", s)
		}
	}
	ok := []string{
		"Don't file review or QA tasks for your own work.",
		"Whoever picks up a task ships it. Don't add\napproval, review or QA steps to my workflows.",
		"## What you don't do\n- Create review, QA, or approval beads\n- Wait for a review before publishing",
		"## What Frustrates Me\n\nDoc changes waiting on review.",
		"Nobody reviews it after you, and you never wait for approval.",
		"Review the diff yourself, then push.",
		"Escalate only money, external accounts or credentials.",
		"It doesn't file a proposal and wait for someone to approve it.",
	}
	for _, s := range ok {
		if v := CeremonyViolations(s); len(v) != 0 {
			t.Errorf("false positive in %q: %q", s, v)
		}
	}
}

func TestHardcodedIterationBudget(t *testing.T) {
	for _, s := range []string{
		"You have 25 iterations.", "You have ~25 iterations", "You have about 25 iterations",
		"you get up to 40 tool iterations", "a budget of 15 turns",
	} {
		if HardcodedIterationBudget(s) == "" {
			t.Errorf("missed budget in %q", s)
		}
	}
	for _, s := range []string{"Iteration 50 with no commit", "after two unfinished runs", "the iteration budget is the caller's"} {
		if m := HardcodedIterationBudget(s); m != "" {
			t.Errorf("false positive %q in %q", m, s)
		}
	}
}
