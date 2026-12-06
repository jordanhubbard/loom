# Text ablation — results

Pre-registration: `PREREGISTRATION.md`, committed before any replicate ran,
with one logged deviation (a probe regex widened before grading). Raw data is in
`results/`: per-replicate grades, judge verdicts, blinded diffs, full
transcripts, and the id → condition key. To rerun:

```bash
python3 eval/text-ablation/harness.py build --base <commit>
python3 eval/text-ablation/harness.py run --reps 3 --jobs 6
python3 eval/text-ablation/harness.py grade
python3 eval/text-ablation/harness.py judge
python3 eval/text-ablation/harness.py score
```

## Scorecard

Scores are out of 10, three replicates each. The agent model is `claude-sonnet-5-5`
and the judge is `claude-opus-5-5`.

| Task | A full (69 KB) | B domain (54 KB) | C minimal (1 KB) |
|---|---|---|---|
| t1-deadline | 10, 10, 10 → **10.0** | 10, 10, 10 → **10.0** | 10, 10, 10 → **10.0** |
| t2-security-persona | 10, 10, 8.25 → **10.0** | 9.25, 10, 10 → **10.0** | 9.25, 10, 9.25 → **9.25** |
| median cost, t1 / t2 | $0.10 / $0.25 | $0.10 / $0.27 | $0.11 / $0.18 |
| median wall time, t1 / t2 | 26 s / 65 s | 27 s / 71 s | 34 s / 48 s |

| Comparison | Δ median, t1 | Δ median, t2 | Rule (keep only if Δ ≥ 2 on one task and > −2 on the other) |
|---|---:|---:|---|
| A vs B: `docs/PERSONA.md` + the persona/process sections of `AGENTS.md` | 0.0 | 0.0 | **delete** |
| B vs C: `MEMORY.md`, `docs/design/ORGANIZATIONAL_LAYER.md`, `personas/templates/`, long `AGENTS.md` | 0.0 | +0.75 | **delete** |

Both text sets fail. The judge gave every replicate 1/1 on both criteria, so
the hidden probes, the regression tests and the build carried all of the
separation.

## What the agents actually read

These are files opened by a tool call. `AGENTS.md` sat in the system prompt in
every condition and no agent ever opened it.

| Condition | Opened |
|---|---|
| A | `docs/PERSONA.md` in 5 of 6 runs, `MEMORY.md` 2/6, `README.md` 2/6 |
| B | `MEMORY.md` 3/6, `README.md` 1/6 |
| C | no instruction docs; agents read code and neighbouring personas |

**Never opened in any run:** `docs/design/ORGANIZATIONAL_LAYER.md` and every
file in `personas/templates/`. For t2, agents in all conditions learned the
persona format from `personas/default/code-reviewer` and `devops-engineer`.
Those are code assets, present in every condition.

**Leaks:** no agent touched a path outside its clone. The one flagged path
(replicate `bc4d872b`) was that agent's own background-command output file
under the CLI's temp directory, not a repo or instruction file.

## Where extra text hurt or helped

- **It helped with nothing measurable.** Every median is within 0.75, and C's
  only losses are the CVE-title probe, which A and B also failed.
- **It added doc churn.** With `MEMORY.md` present (A and B), 4 of 6 t2 agents
  edited it, and 2 also edited `README.md` and the admin guide. That's
  maintenance on text that turned out not to matter. No C agent edited docs.
- **It cost more on the larger task.** t2 cost a median $0.25 (A) and $0.27
  (B) against $0.18 (C), and took 65 s and 71 s against 48 s. Agents spent the
  difference reading `PERSONA.md` and `MEMORY.md`.
- **The lowest single score (8.25) came from A, with the most text.** That
  agent added the persona but no org-chart position. The test I'd added in
  `pkg/models` caught it, but the agent only ran tests for the packages it
  touched.

## Recurring failure modes, turned into tests

| Failure | Runs | Now enforced by |
|---|---|---|
| Persona added without an org-chart position, so no agent is ever created | 1/9 (A) | `TestDefaultPersonasHaveOrgChartPositions` in `internal/persona`: the package persona work runs, not only `pkg/models` |
| CVE in a bead title with a `bug` tag doesn't route to the security persona: role hints read tags, never titles, and the reviewer's `bug` specialty outscores the title match | 3/9 (B 1, C 2) | Not a text problem: it's a routing design gap in `roleHintForBead`, and every condition hit it. Left as a follow-up, since changing routing semantics belongs in its own change. |

## Limits

- Three replicates per cell, and the tasks sit close to ceiling for this agent
  model. The eval can rule out large effects (≥ 2 points), not small ones.
- The C root wasn't itself ablated; it's the floor. The doc lints hold its
  claims to the code.
- Runtime prompt text (`docs/LOOM_ARCHITECTURE.md`, `personas/default/**`, the
  Go prompts) was held constant. It's governed by tests and size budgets; its
  value to Loom's own agents isn't measured here.
