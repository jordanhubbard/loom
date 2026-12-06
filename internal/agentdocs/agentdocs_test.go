package agentdocs

import (
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
)

const root = "../.."

// agentFacingDocs lists the text agents read. When you add a file that agents
// are told to read, add it here so its references stay true.
func agentFacingDocs(t *testing.T) []string {
	t.Helper()
	var files []string
	for _, pattern := range []string{
		"AGENTS.md", "CLAUDE.md", "MEMORY.md",
		"docs/PERSONA.md", "docs/LOOM_ARCHITECTURE.md", "docs/design/*.md",
		"personas/default/*/*.md", "personas/loom/*.md",
	} {
		matches, err := filepath.Glob(filepath.Join(root, pattern))
		if err != nil {
			t.Fatal(err)
		}
		files = append(files, matches...)
	}
	if len(files) < 20 {
		t.Fatalf("found only %d agent-facing docs; did the layout change?", len(files))
	}
	sort.Strings(files)
	return files
}

func rel(p string) string { r, _ := filepath.Rel(root, p); return r }

// sourceCorpus is the text a doc reference has to resolve against: Go code,
// workflow and config YAML, the Makefile and compose files.
func sourceCorpus(t *testing.T) string {
	t.Helper()
	var sb strings.Builder
	add := func(p string) {
		if b, err := os.ReadFile(p); err == nil {
			sb.Write(b)
			sb.WriteByte('\n')
		}
	}
	for _, dir := range []string{"internal", "cmd", "pkg", "workflows", "config"} {
		_ = filepath.Walk(filepath.Join(root, dir), func(p string, info os.FileInfo, err error) error {
			if err != nil || info.IsDir() {
				return nil
			}
			switch filepath.Ext(p) {
			case ".go", ".yaml", ".yml":
				if !strings.HasSuffix(p, "_test.go") && !strings.Contains(p, "/agentdocs/") {
					add(p)
				}
			}
			return nil
		})
	}
	for _, f := range []string{"Makefile", "docker-compose.yml", ".env.example", "config.yaml", "config.yaml.example"} {
		add(filepath.Join(root, f))
	}
	return sb.String()
}

var (
	codeSpan     = regexp.MustCompile("`([^`\n]+)`")
	fencedBlock  = regexp.MustCompile("(?s)```.*?```")
	pathLike     = regexp.MustCompile(`^(internal|cmd|pkg|docs|personas|workflows|config|scripts|deploy|web)/[A-Za-z0-9_./-]*$`)
	camelIdent   = regexp.MustCompile(`^[A-Za-z][a-z0-9]+[A-Z][A-Za-z0-9]*(\(\))?$`)
	snakeIdent   = regexp.MustCompile(`^[a-z][a-z0-9]*(_[a-z0-9]+)+$`)
	envVar       = regexp.MustCompile(`^[A-Z][A-Z0-9]*(_[A-Z0-9]+)+$`)
	makeTarget   = regexp.MustCompile(`\bmake ([a-z][a-z0-9-]*)`)
	makefileRule = regexp.MustCompile(`(?m)^([a-z][a-z0-9-]*):`)
)

// spans returns the inline code spans of a markdown doc, outside fenced blocks.
func spans(doc string) []string {
	doc = fencedBlock.ReplaceAllString(doc, "")
	var out []string
	for _, m := range codeSpan.FindAllStringSubmatch(doc, -1) {
		s := strings.TrimSpace(m[1])
		// `internal/x/y.go: funcName` cites a symbol in a file; check both.
		out = append(out, strings.Split(s, ": ")...)
	}
	return out
}

// Every path, Go identifier, snake_case key and env var an agent-facing doc
// cites in backticks must exist. Stale references are how docs start to lie.
func TestDocReferencesResolve(t *testing.T) {
	corpus := sourceCorpus(t)
	inCorpus := func(tok string) bool {
		return regexp.MustCompile(`\b` + regexp.QuoteMeta(tok) + `\b`).MatchString(corpus)
	}
	for _, f := range agentFacingDocs(t) {
		data, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, tok := range spans(string(data)) {
			tok = strings.TrimSpace(tok)
			switch {
			case strings.ContainsAny(tok, "<>*{} "):
				continue // placeholders, globs, commands, JSON
			case pathLike.MatchString(tok):
				if _, err := os.Stat(filepath.Join(root, strings.TrimSuffix(tok, "/"))); err != nil {
					t.Errorf("%s cites path %q, which does not exist", rel(f), tok)
				}
			case camelIdent.MatchString(tok):
				if !inCorpus(strings.TrimSuffix(tok, "()")) {
					t.Errorf("%s cites identifier %q, which is not in the code", rel(f), tok)
				}
			case snakeIdent.MatchString(tok), envVar.MatchString(tok):
				if !inCorpus(tok) {
					t.Errorf("%s cites %q, which is not in the code or config", rel(f), tok)
				}
			}
		}
	}
}

func TestDocMakeTargetsExist(t *testing.T) {
	mk, err := os.ReadFile(filepath.Join(root, "Makefile"))
	if err != nil {
		t.Fatal(err)
	}
	targets := map[string]bool{}
	for _, m := range makefileRule.FindAllStringSubmatch(string(mk), -1) {
		targets[m[1]] = true
	}
	for _, f := range agentFacingDocs(t) {
		data, _ := os.ReadFile(f)
		code := strings.Join(fencedBlock.FindAllString(string(data), -1), "\n")
		for _, m := range codeSpan.FindAllStringSubmatch(string(data), -1) {
			code += "\n" + m[1]
		}
		for _, m := range makeTarget.FindAllStringSubmatch(code, -1) {
			if !targets[m[1]] {
				t.Errorf("%s says `make %s`, but the Makefile has no such target", rel(f), m[1])
			}
		}
	}
}

// docs/PERSONA.md: "No marketing. No 'powerful' or 'cutting-edge' or 'seamless.'"
// A word list is checkable, so it lives here and not in every doc.
func TestDocsAvoidMarketingWords(t *testing.T) {
	banned := regexp.MustCompile(`(?i)\b(powerful|cutting-edge|seamless(ly)?|revolutionary|world-class|best-in-class|blazing(ly)?|game-chang\w*)\b`)
	for _, f := range agentFacingDocs(t) {
		if strings.HasSuffix(f, "docs/PERSONA.md") {
			continue // it quotes the list
		}
		data, _ := os.ReadFile(f)
		for i, line := range strings.Split(string(data), "\n") {
			if m := banned.FindString(line); m != "" {
				t.Errorf("%s:%d uses marketing word %q", rel(f), i+1, m)
			}
		}
	}
}

// docs/PERSONA.md: "Use first person. 'I dispatch the bead' not 'Loom
// dispatches the bead.'" Catch the common third-person constructions.
func TestDocsSpeakInFirstPerson(t *testing.T) {
	thirdPerson := regexp.MustCompile(`\bLoom (will|dispatches|routes|tracks|manages|handles|assigns|creates|runs|starts|reads|records)\b`)
	for _, f := range agentFacingDocs(t) {
		if strings.HasSuffix(f, "docs/PERSONA.md") {
			continue // it quotes the counter-example
		}
		data, _ := os.ReadFile(f)
		for i, line := range strings.Split(string(data), "\n") {
			if m := thirdPerson.FindString(line); m != "" {
				t.Errorf("%s:%d says %q; I speak in the first person", rel(f), i+1, m)
			}
		}
	}
}
