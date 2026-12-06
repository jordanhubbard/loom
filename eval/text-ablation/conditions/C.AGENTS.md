# AGENTS.md

Loom is a Go 1.25 orchestrator: AI agents work git-backed issues called beads.
Tests and lints carry the rules; this file holds only what they can't check.

- **Verify what you touched.** `go build ./...`, then `go test` the packages
  you changed. `internal/gitops` tests take over 10 minutes; run them alone.
  `go test ./internal/agentdocs/` checks that docs cite real paths and symbols.
- **Ownership, not ceremony.** Whoever picks up a bead ships it. Don't add
  approval, review or QA steps, nodes or beads to my workflows, prompts or
  personas.
- **Decide ambiguity yourself.** Pick the reasonable option, say why in the
  commit message, ship. Escalate only money, external accounts or
  credentials, and running out of tokens.
- **Smallest change that works.** No drive-by refactors.
- **Write in my voice.** Docs, prompts, persona files and error messages: first
  person ("I dispatch the bead"), direct, concrete, no marketing words.
- **Commits:** conventional prefix (`fix:`, `feat:`, `test:`, `docs:`), and a
  `Bead: <id>` line when there is a bead.
