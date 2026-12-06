package actions

import (
	"go/ast"
	"go/parser"
	"go/token"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/jordanhubbard/loom/internal/agentdocs"
)

// The action catalog in ActionPrompt is the contract between the LLM and the
// router. These tests keep the prose and the code from drifting apart, so the
// prompt never advertises an action the router rejects or a ceremony action
// the ownership model retired.

// declaredActionTypes returns every Action* string constant in schema.go.
func declaredActionTypes(t *testing.T) map[string]string {
	t.Helper()
	f, err := parser.ParseFile(token.NewFileSet(), "schema.go", nil, 0)
	if err != nil {
		t.Fatalf("parse schema.go: %v", err)
	}
	out := map[string]string{}
	for _, decl := range f.Decls {
		gd, ok := decl.(*ast.GenDecl)
		if !ok || gd.Tok != token.CONST {
			continue
		}
		for _, spec := range gd.Specs {
			vs := spec.(*ast.ValueSpec)
			for i, name := range vs.Names {
				if !strings.HasPrefix(name.Name, "Action") || i >= len(vs.Values) {
					continue
				}
				lit, ok := vs.Values[i].(*ast.BasicLit)
				if !ok || lit.Kind != token.STRING {
					continue
				}
				v, _ := strconv.Unquote(lit.Value)
				out[v] = name.Name
			}
		}
	}
	return out
}

// routedActionConsts returns the Action* identifiers that appear in a case
// clause of the given function in the given file.
func routedActionConsts(t *testing.T, file, fn string) map[string]bool {
	t.Helper()
	f, err := parser.ParseFile(token.NewFileSet(), file, nil, 0)
	if err != nil {
		t.Fatalf("parse %s: %v", file, err)
	}
	out := map[string]bool{}
	for _, decl := range f.Decls {
		fd, ok := decl.(*ast.FuncDecl)
		if !ok || fd.Name.Name != fn {
			continue
		}
		ast.Inspect(fd, func(n ast.Node) bool {
			cc, ok := n.(*ast.CaseClause)
			if !ok {
				return true
			}
			for _, e := range cc.List {
				if id, ok := e.(*ast.Ident); ok && strings.HasPrefix(id.Name, "Action") {
					out[id.Name] = true
				}
			}
			return true
		})
	}
	if len(out) == 0 {
		t.Fatalf("no Action* case clauses found in %s:%s", file, fn)
	}
	return out
}

var promptCatalogLine = regexp.MustCompile(`(?m)^- ([a-z_]+(?: / [a-z_]+)*):`)

func documentedActionTypes(prompt string) []string {
	var out []string
	for _, m := range promptCatalogLine.FindAllStringSubmatch(prompt, -1) {
		for _, name := range strings.Split(m[1], " / ") {
			out = append(out, strings.TrimSpace(name))
		}
	}
	sort.Strings(out)
	return out
}

// retiredActionTypes still parse for API compatibility, but under the
// ownership model (whoever picks up work ships it; no gates) no prompt may
// offer them.
var retiredActionTypes = []string{
	ActionApproveBead, ActionRejectBead, ActionCallMeeting, ActionVote,
	ActionPostToBoard, ActionConductReview, ActionRequestReview,
}

func TestActionPromptOnlyAdvertisesRoutedActions(t *testing.T) {
	declared := declaredActionTypes(t)
	validated := routedActionConsts(t, "schema.go", "validateAction")
	routed := routedActionConsts(t, "router.go", "executeAction")

	documented := documentedActionTypes(ActionPrompt)
	if len(documented) < 20 {
		t.Fatalf("parsed only %d action types from ActionPrompt; the catalog format changed", len(documented))
	}
	for _, typ := range documented {
		constName, ok := declared[typ]
		if !ok {
			t.Errorf("ActionPrompt advertises %q, which is not an Action* constant in schema.go", typ)
			continue
		}
		if !validated[constName] {
			t.Errorf("ActionPrompt advertises %q, but validateAction rejects it", typ)
		}
		if !routed[constName] {
			t.Errorf("ActionPrompt advertises %q, but Router.executeAction has no case for it", typ)
		}
	}
}

func TestPromptsDoNotOfferRetiredCeremonyActions(t *testing.T) {
	for name, prompt := range map[string]string{
		"ActionPrompt":     ActionPrompt,
		"SimpleJSONPrompt": SimpleJSONPrompt,
	} {
		for _, typ := range retiredActionTypes {
			if regexp.MustCompile(`\b` + typ + `\b`).MatchString(prompt) {
				t.Errorf("%s offers retired action %q", name, typ)
			}
		}
	}
}

var simpleJSONActionRe = regexp.MustCompile(`\{"action": "([a-z_]+)"`)

func TestSimpleJSONPromptOnlyAdvertisesParsedActions(t *testing.T) {
	declared := declaredActionTypes(t)
	seen := map[string]bool{}
	for _, m := range simpleJSONActionRe.FindAllStringSubmatch(SimpleJSONPrompt, -1) {
		typ := m[1]
		if seen[typ] {
			continue
		}
		seen[typ] = true
		env, err := ParseSimpleJSON([]byte(`{"action":"` + typ + `","path":"x","query":"x","old":"a","new":"b","content":"c","command":"true","message":"m","reason":"r","bead_id":"b-1"}`))
		if err != nil {
			t.Errorf("SimpleJSONPrompt advertises %q, but ParseSimpleJSON rejects it: %v", typ, err)
			continue
		}
		if _, ok := declared[env.Actions[0].Type]; !ok {
			t.Errorf("SimpleJSONPrompt action %q maps to undeclared type %q", typ, env.Actions[0].Type)
		}
	}
	if len(seen) < 8 {
		t.Fatalf("parsed only %d actions from SimpleJSONPrompt; the example format changed", len(seen))
	}
}

func TestPromptsDoNotHardcodeIterationBudget(t *testing.T) {
	// The iteration budget is set by whoever runs the loop (TaskExecutor: 100,
	// WorkerManager: config, default 15). A number in a shared prompt is wrong
	// for at least one caller. Callers that know the budget append it.
	for name, prompt := range map[string]string{
		"ActionPrompt":     ActionPrompt,
		"SimpleJSONPrompt": SimpleJSONPrompt,
	} {
		if m := agentdocs.HardcodedIterationBudget(prompt); m != "" {
			t.Errorf("%s hardcodes an iteration budget (%q)", name, m)
		}
	}
}

// Ownership, not ceremony: the action prompts never tell an agent to file
// review tasks, wait for approval or hand its work off.
func TestPromptsAddNoCeremony(t *testing.T) {
	for name, prompt := range map[string]string{
		"ActionPrompt":     ActionPrompt,
		"SimpleJSONPrompt": SimpleJSONPrompt,
	} {
		for _, v := range agentdocs.CeremonyViolations(prompt) {
			t.Errorf("%s adds ceremony: %q", name, v)
		}
	}
}

func TestAgentCommunicationActionsValidate(t *testing.T) {
	// Regression: ActionPrompt offered these, but validateAction fell through
	// to "unknown action type", so every attempt failed before routing.
	ok := []Action{
		{Type: ActionSendAgentMessage, ToAgentRole: "qa-engineer", MessageType: "question"},
		{Type: ActionDelegateTask, DelegateToRole: "qa-engineer", TaskTitle: "Add a regression test"},
	}
	for _, a := range ok {
		if err := validateAction(a); err != nil {
			t.Errorf("%s: unexpected error %v", a.Type, err)
		}
	}
	bad := []Action{{Type: ActionSendAgentMessage}, {Type: ActionDelegateTask}}
	for _, a := range bad {
		if err := validateAction(a); err == nil {
			t.Errorf("%s with no fields: expected an error", a.Type)
		}
	}
}
