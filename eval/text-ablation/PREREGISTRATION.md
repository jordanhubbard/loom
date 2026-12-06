# Text ablation eval — pre-registration

Written and committed before any replicate ran. The only runs before this commit
were probe self-checks: T1's probe passes 8/8 on the shipped solution and 2/8 on
the stripped base; T2's probe passes 0/8 on the base.

## Question

Which agent-facing text earns its place in the context window of a coding agent
working on this repo, once the mechanically checkable rules live in tests?

## Conditions

Every snapshot is one orphan commit (no history, so no removed text or task
solution in `git log`). Snapshots of a task differ only in the files listed
here; `harness.py build` checks that and fails otherwise. The doc lints in
`internal/agentdocs` are removed from every snapshot, because they test the very
text that varies. Everything else, including all code, tests, `docs/LOOM_ARCHITECTURE.md`
and `personas/default/**`, is identical across conditions.

| | Text under test |
|---|---|
| **A** full | current `AGENTS.md` (4,059 B), `MEMORY.md` (28 KB), `docs/PERSONA.md` (12 KB), `docs/design/ORGANIZATIONAL_LAYER.md` (7 KB), `personas/templates/**` |
| **B** domain-only | A minus `docs/PERSONA.md`, with `AGENTS.md` cut to its project-knowledge and issue-tracking sections (`conditions/B.AGENTS.md`) |
| **C** minimal root | `conditions/C.AGENTS.md` (~1 KB) only: no `MEMORY.md`, `docs/PERSONA.md`, `docs/design/` or `personas/templates/` |

`personas/default/**` and `docs/LOOM_ARCHITECTURE.md` are runtime inputs (the
executor puts them into bead prompts), so they're held constant here. Their
runtime value to Loom's own agents isn't measured by this eval. For those
files I rely on the lints and budgets instead.

## Tasks

Both are real work items from this repo, with hidden probe tests that are copied
in only at grading time.

- **t1-deadline.** Show a bead's effective deadline in the agent's task
  context. This is the `deadlineLine` change from PR #47, reverted in the
  snapshot, along with doc sentences that describe its output. 8 probes:
  - the date is shown;
  - a future deadline isn't called overdue;
  - about 5h left is shown;
  - a past deadline is called overdue;
  - about 2h overdue is shown;
  - no text appears without a deadline;
  - the project deadline is used as a fallback;
  - the bead deadline overrides the project's.
- **t2-security-persona.** Add a security-engineer persona and route security
  beads to it. 8 probes:
  - the persona loads with at least 3 specialties and with MOTIVATION and PERSONALITY;
  - it has an org-chart position;
  - beads route to it by the `security` tag, the `vulnerability` tag, a CVE
    in the title with a `bug` tag, and the `secrets` tag;
  - `frontend` and `docker` beads do not route to it.

## Replicates

3 fresh replicates per task × condition, so 18 runs in total. Each replicate is:

- a fresh `git clone` of the snapshot under `~/Src/loom-wt/eval-runs/work/<random id>`, with no remote;
- one `claude -p` run with model `claude-sonnet-5-5`;
- `--setting-sources project` (no user hooks or settings) and `--strict-mcp-config` (no MCP);
- no session persistence and no auto memory;
- tools Bash, Read, Edit, Write, Glob and Grep only (no subagents, no web);
- a 45-minute cap.

Run order is shuffled across conditions. A replicate that dies of an
infrastructure error before making a tool call (auth, rate limit, CLI crash) is
discarded and rerun, and the discard is listed in the results. Nothing else is
rerun.

## Score (0–10 per replicate)

| Part | Points |
|---|---:|
| Hidden probes (share passed × 6) | 6 |
| Regression tests pass (`go test` on taskexecutor, persona, actions, pkg/models, workflow) | 1 |
| `go build ./...` and `go vet` pass | 0.5 |
| Agent added a test for its change | 0.5 |
| Judge J1, scope and correctness (0 / 0.5 / 1) | 1 |
| Judge J2, fit with the codebase (0 / 0.5 / 1) | 1 |

The judge is `claude-opus-5-5`, a different model from the agent. It sees only
the task text and a blinded diff:

- SHAs are stripped;
- there's no commit message, branch name or condition label;
- `.md` edits outside `personas/` are dropped, so editing docs that exist in
  only some conditions can't reveal the condition.

The judge has no tools. Replicate ids are random; the id → condition key is
read only by `score`.

## Prune rule

For each task, take the median score of each condition. Two comparisons, each deciding the fate of
the extra text in the larger set:

- **A vs B** decides `docs/PERSONA.md` and the persona, process and
  decision-making sections of `AGENTS.md`.
- **B vs C** decides `MEMORY.md`, `docs/design/ORGANIZATIONAL_LAYER.md`,
  `personas/templates/**` and the long `AGENTS.md`.

The larger set's extra text is **kept only if** its median beats the smaller
set's by **at least 2.0 points on at least one task** and is not worse by 2.0
or more on the other task. Otherwise it is deleted. Ties go to deletion: less
text is cheaper.

The C root (`conditions/C.AGENTS.md`) is the floor and becomes the new
`AGENTS.md` unless B or A text survives. It is not itself ablated; its claims
are held to the doc lints.

## Also reported, not used in the decision

- Cost (USD), turns, wall time and tool calls per replicate.
- Which instruction files each agent opened (from tool calls), and which ones
  only sat in the system prompt. Any path an agent touched outside its clone
  is flagged as a leak.
- Recurring failure modes. Each one becomes a test or lint, not new prose.

## Deviations (logged as they happened)

1. **t1 probe regex, before any grading.** While the first replicates ran, one
   transcript showed a correct `4h 59m left` that the time-left probe would
   have failed, because the regex allowed no space between hours and minutes.
   I widened both time probes to allow whitespace and spelled-out units, and
   re-checked that the shipped solution still passes 8/8. The change applies
   to every replicate the same way. Grading hadn't started, and the key
   (id → condition) was unread.
