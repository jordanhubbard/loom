# Inventory of agent-facing text

Audited at `ship-over-ceremony` @ `80d18d131f`. Sizes are bytes before this
branch. Each claim falls into one of three classes:

- **R** restates code or types: delete it.
- **E** mechanically enforceable: converted to a test or lint, then the prose deleted.
- **J** irreducible judgment: kept only if it's concise and survives the ablation.

The disposition column comes from `results/summary.json` (see `RESULTS.md`).

## Coding-agent text (ablated)

| File | Bytes | What's in it | Class | Disposition |
|---|---:|---|---|---|
| `AGENTS.md` | 4,059 | persona/voice rules; ownership model; pointer to MEMORY.md; loomctl examples; decision guidelines | J (voice, ownership) · E (first person, marketing words, size) · R (loomctl usage, MEMORY pointer) | Replaced by the 1 KB C root: what tests can't check. |
| `MEMORY.md` | 28,379 | identity, diagram, make targets, compose services, binaries, dir map, 4 struct listings, config, env vars, API routes, agent model, known issues, conventions, "bd-270" refactor log | ~80% R. Of 62 checked claims, 20 were false and 5 stale: Temporal and TokenHub aren't in this repo, the port is 8080 not 8081, the structs moved to `pkg/models` and drifted, `bootstrapProviders`/`ProviderRegistry` don't exist, and the bd-270 log describes files that don't exist. J: known issues, why ownership replaced the hierarchy. | **Deleted** (B vs C: Δ 0.0 / +0.75) |
| `docs/PERSONA.md` | 11,759 | voice, values, traits, origin story, "how to write as me" | E: first person and marketing words → `internal/agentdocs`. J: tone, values. The rest is narrative, not instruction. | **Deleted** (A vs B: Δ 0.0 / 0.0) |
| `docs/design/ORGANIZATIONAL_LAYER.md` | 7,417 | why the hierarchy failed; routing order; ownership; escalation; workflows; deadlines; reviews; motivations | R/E: the ordering is in `routing.go` and covered by `routing_test.go`; single-node workflows by `workflow/defaults_test.go`; default motivations by `motivation/defaults_test.go`; review weights in `reviews.go`. J: the rationale. | **Deleted**; never opened in 18 runs |
| `personas/templates/*` | 17,824 | how to write a persona; old PERSONA/AI_START_HERE formats; three role examples | E: structure → `persona/defaults_lint_test.go`. R: the old formats aren't loaded by anything (only `SKILL.md` is). | **Deleted**; never opened in 18 runs |

## Runtime prompt text (not ablated: held constant, governed by tests)

These are inputs to Loom's own agents. The executor puts them into bead
prompts, so the coding-agent ablation can't measure them. They're governed
by tests and budgets instead.

| File / symbol | Bytes | Finding | Change |
|---|---:|---|---|
| `docs/LOOM_ARCHITECTURE.md` | 8,930 → 2,495 | Injected next to `beadInstructions` in every bead prompt and repeated most of it: the iteration bands, "what closed means", the roles table restating persona descriptions, and don't-hand-off. It also cited a `git_pull` action that doesn't exist. | Cut to what the bead prompt lacks: workspace layout, lifecycle, loop escapes. Lints check its action names, size budget and iteration count. |
| `internal/actions/prompt.go` `ActionPrompt` | 5,168 | Advertised `send_agent_message` and `delegate_task`, which `validateAction` rejected as unknown, so every attempt failed. | Bug fixed. `prompt_contract_test.go` requires every advertised action to be declared, validated and routed, and bans retired ceremony actions. |
| `internal/actions/simple_json_prompt.go` | 4,357 | "You have ~25 iterations", but the callers run 15 (WorkerManager default) or 100 (TaskExecutor). | Number removed; a test bans hardcoded budgets in shared prompts. |
| `internal/actions/text_prompt.go` | 3,090 | No callers outside its own tests. | Deleted. |
| `internal/taskexecutor/executor.go` `beadInstructions` | ~1,900 | "You have 100 iterations" was a literal next to a separate literal `MaxIterations: 100`. | One `BeadIterationBudget` constant feeds both; tested. |
| `internal/projectagent/loop.go` system prompt | ~3,000 | Accurate. | `prompt_contract_test.go` keeps its action list equal to `executeAction`'s cases. |
| `personas/default/*/{SKILL,MOTIVATION,PERSONALITY}.md` | 16 × ~4.5 KB | Structure is load-bearing: routing reads `metadata.specialties`, and a persona with no org-chart position never gets an agent. Content is judgment. | `persona/defaults_lint_test.go`: loads, name = dir, ≥3 specialties, unique display name, all three files, ≤6 KB merged. `pkg/models`: personas and `DefaultOrgChartPositions` stay in step. |
| `personas/loom/{PERSONA,AI_START_HERE}.md` | 8,609 | Never loaded. `LoadPersona("loom")` needs a `SKILL.md`, which isn't there, so `buildLoomPersonaPrompt` always takes its fallback. | Deleted (behavior unchanged). |
| `personas/default/*/references/*` | 34,327 | Not loaded into prompts; agents read them only when told to. | Out of scope; listed for completeness. |

## Other agent-facing text found

| Path | Bytes | Note |
|---|---:|---|
| Cursor rules (`.cursor/`, `.cursorrules`, `*.mdc`) | 0 | None. `.cursor/` is gitignored. |
| Claude skills (`.claude/skills`) | 0 | None. |
| `CLAUDE.md` | 0 | None at the root. The Claude Code CLI loads `AGENTS.md` directly (I checked with a codeword probe). |
| `docs/archive/CLAUDE.md` | 554 | Archived and not discovered (not at the root). |
| `.vibe/docs/*.md` | 74,352 | Read through the `responsible-vibe-mcp` server in `.mcp.json`. It's a separate workflow tool, outside this audit's scope; flagged as a follow-up. |
