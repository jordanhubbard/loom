package engine

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// Work runs in the engine: anything that acts on tasks, agents, providers,
// projects or checkouts, or runs on a timer, is a workflow, an activity or a
// Schedule. Goroutines and tickers anywhere else are how the old
// dispatcher, Ralph and the runner loops worked, and how they lost work.
//
// What stays outside moves bytes to whoever asked for them and does no work
// of its own. Each file here says why it may start a goroutine or ticker.
var concurrencyAllowed = map[string]string{
	"cmd/loom/main.go":                      "serves HTTP and gRPC",
	"cmd/loom-project-agent/main.go":        "serves the workspace HTTP API",
	"internal/api/handlers_events.go":       "keeps the event SSE stream alive",
	"internal/api/handlers_logs.go":         "keeps the log SSE stream alive",
	"internal/collaboration/sse_handler.go": "keeps the collaboration SSE stream alive",
	"internal/collaboration/context.go":     "fans context updates out to subscribers",
	"internal/eventbus/eventbus.go":         "delivers events to subscribers",
	"internal/messagebus/nats.go":           "drains the NATS connection on close",
	"internal/messagebus/bridge.go":         "forwards events between the event bus and NATS",
	"internal/openclaw/bridge.go":           "forwards decision events to OpenClaw",
	"internal/activity/manager.go":          "records events in the activity feed",
	"internal/notifications/manager.go":     "turns activity into notifications",
	"internal/logging/manager.go":           "delivers and stores log entries",
	"internal/cache/cache.go":               "evicts expired cache entries",
	"internal/hotreload/server.go":          "pushes UI reloads to the browser in development",
	"internal/hotreload/watcher.go":         "watches UI files in development",
	"internal/containers/orchestrator.go":   "polls a starting container's health inside PrepareWorkspace",
}

func TestWorkRunsOnlyInTheEngine(t *testing.T) {
	root := repoRoot(t)
	found := map[string][]string{}
	for _, dir := range []string{"cmd", "internal", "pkg"} {
		err := filepath.WalkDir(filepath.Join(root, dir), func(path string, d os.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return nil
			}
			rel, _ := filepath.Rel(root, path)
			rel = filepath.ToSlash(rel)
			if strings.HasPrefix(rel, "internal/engine/") {
				return nil
			}
			for _, pos := range concurrencyIn(t, path) {
				found[rel] = append(found[rel], pos)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}

	var files []string
	for f := range found {
		files = append(files, f)
	}
	sort.Strings(files)
	for _, f := range files {
		if _, ok := concurrencyAllowed[f]; !ok {
			t.Errorf("%s starts goroutines or tickers outside the engine (%s). Make it an activity, a workflow or a Schedule job (engine.JobSpec); if it only moves bytes to a client, add it to concurrencyAllowed with the reason.",
				f, strings.Join(found[f], ", "))
		}
	}
	for f := range concurrencyAllowed {
		if _, ok := found[f]; !ok {
			t.Errorf("%s is in concurrencyAllowed but starts no goroutine or ticker; remove it", f)
		}
	}
}

// concurrencyIn lists go statements and time.NewTicker/Tick/AfterFunc calls.
func concurrencyIn(t *testing.T, path string) []string {
	t.Helper()
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, path, nil, parser.SkipObjectResolution)
	if err != nil {
		t.Fatal(err)
	}
	timeName := ""
	for _, imp := range f.Imports {
		if imp.Path.Value == `"time"` {
			timeName = "time"
			if imp.Name != nil {
				timeName = imp.Name.Name
			}
		}
	}
	var out []string
	ast.Inspect(f, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.GoStmt:
			out = append(out, "go statement at line "+itoa(fset.Position(x.Pos()).Line))
		case *ast.CallExpr:
			sel, ok := x.Fun.(*ast.SelectorExpr)
			if !ok || timeName == "" {
				return true
			}
			if id, ok := sel.X.(*ast.Ident); ok && id.Name == timeName {
				switch sel.Sel.Name {
				case "NewTicker", "Tick", "AfterFunc":
					out = append(out, "time."+sel.Sel.Name+" at line "+itoa(fset.Position(x.Pos()).Line))
				}
			}
		}
		return true
	})
	return out
}

func repoRoot(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatal("no go.mod above the test directory")
		}
		dir = parent
	}
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b []byte
	for n > 0 {
		b = append([]byte{byte('0' + n%10)}, b...)
		n /= 10
	}
	return string(b)
}
