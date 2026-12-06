package projectagent

import (
	"go/ast"
	"go/parser"
	"go/token"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/jordanhubbard/loom/internal/agentdocs"
)

// executeActionCases returns the string literals in executeAction's case
// clauses, plus "done", which runActionLoop handles before dispatch.
func executeActionCases(t *testing.T) map[string]bool {
	t.Helper()
	f, err := parser.ParseFile(token.NewFileSet(), "loop.go", nil, 0)
	if err != nil {
		t.Fatalf("parse loop.go: %v", err)
	}
	out := map[string]bool{"done": true}
	for _, decl := range f.Decls {
		fd, ok := decl.(*ast.FuncDecl)
		if !ok || fd.Name.Name != "executeAction" {
			continue
		}
		ast.Inspect(fd, func(n ast.Node) bool {
			cc, ok := n.(*ast.CaseClause)
			if !ok {
				return true
			}
			for _, e := range cc.List {
				if lit, ok := e.(*ast.BasicLit); ok && lit.Kind == token.STRING {
					v, _ := strconv.Unquote(lit.Value)
					out[v] = true
				}
			}
			return true
		})
	}
	return out
}

var systemPromptActionRe = regexp.MustCompile(`\{"type": "([a-z_]+)"`)

// Every action the system prompt offers must have a handler, so the model is
// never taught an action that returns "unknown action type".
func TestSystemPromptOnlyAdvertisesHandledActions(t *testing.T) {
	a := &Agent{role: "engineering-manager"}
	prompt := a.buildSystemPrompt(ActionLoopConfig{})
	handled := executeActionCases(t)

	matches := systemPromptActionRe.FindAllStringSubmatch(prompt, -1)
	if len(matches) < 10 {
		t.Fatalf("parsed only %d actions from the system prompt; the catalog format changed", len(matches))
	}
	for _, m := range matches {
		if !handled[m[1]] {
			t.Errorf("system prompt advertises %q, but executeAction has no case for it", m[1])
		}
	}
}

func TestSystemPromptKeepsOwnershipContract(t *testing.T) {
	prompt := (&Agent{}).buildSystemPrompt(ActionLoopConfig{})
	for _, want := range []string{"You own the bead", "git_push"} {
		if !strings.Contains(prompt, want) {
			t.Errorf("system prompt lost %q", want)
		}
	}
}

// Ownership, not ceremony: no role's loop prompt tells it to wait for
// approval, file review tasks or hand its work off.
func TestSystemPromptAddsNoCeremony(t *testing.T) {
	for _, role := range []string{"engineering-manager", "ceo", "qa-engineer", "code-reviewer", "web-designer"} {
		a := &Agent{role: role}
		for _, v := range agentdocs.CeremonyViolations(a.buildSystemPrompt(ActionLoopConfig{})) {
			t.Errorf("%s system prompt adds ceremony: %q", role, v)
		}
	}
}
