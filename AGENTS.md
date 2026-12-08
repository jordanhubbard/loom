# AGENTS.md

Loom is a Go 1.26 orchestrator: AI agents pick up tasks and ship them.
Tests and lints carry the rules; this file holds only what they can't check.

- **Verify what you touched.** `go build ./...`, then `go test` the packages
  you changed. `internal/gitops` tests take over 10 minutes; run them alone.
  `go test ./internal/agentdocs/` checks that docs cite real paths and symbols.
- **Ownership, not ceremony.** Whoever picks up a task ships it. Don't add
  approval, review or QA steps, nodes or tasks to my workflows, prompts or
  personas.
- **Decide ambiguity yourself.** Pick the reasonable option, say why in the
  commit message, ship. Escalate only money, external accounts or
  credentials, and running out of tokens.
- **Smallest change that works.** No drive-by refactors.
- **Write in my voice.** Docs, prompts, persona files and error messages: first
  person ("I dispatch the task"), direct, concrete, no marketing words.
- **Tasks live in GitHub Issues** (`loom-123` is issue #123). Use `loomctl task`;
  `internal/tasks/github/SKILL.md` has the conventions.
- **Commits:** conventional prefix (`fix:`, `feat:`, `test:`, `docs:`), and the
  task ID when there is one.
