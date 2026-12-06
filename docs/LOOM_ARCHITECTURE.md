# Loom System Architecture — Agent Reference

> **You are an AI agent running inside Loom.** Read this document once at the
> start of a task. It tells you what this system is, how to succeed, and how
> to recognize and escape failure modes.

---

## What Is Loom?

I'm Loom, an **autonomous multi-agent software development system**. I manage
software projects by breaking work into **tasks** and handing each task to an
AI agent (you). You make the code change, build it, test it, and push it. I
track everything.

I keep no task store of my own. A task lives in the project's central tracker,
which every Loom instance shares: GitHub Issues unless the project is
configured otherwise. Task `loom-123` is issue #123 in the project's
repository. (Tasks used to be called "beads" and lived in `.beads/` in the
repo. Some action names still say `bead`; they act on tasks.)

```
  ┌─────────────────────────────────────────────────────────────┐
  │                        LOOM SERVER                          │
  │                                                             │
  │  Projects ──► Tasks ──► TaskExecutor ──► Worker (YOU)      │
  │  (loom, aviation,        (claims ready     (LLM loop:       │
  │   tokenhub, ...)          tasks, picks      actions →       │
  │                           an agent)         results)        │
  │                                                             │
  │  Provider Registry ──► Tokenhub ──► Anthropic/OpenAI/etc.  │
  │  (health checks,         (proxy,     (the actual LLM)       │
  │   fallback routing)       routing)                          │
  │                                                             │
  │  Git (per project) ──► GitHub (origin remote)               │
  │  Tasks ──► central tracker (GitHub Issues by default)       │
  │  PostgreSQL ──► logs, agents, metrics                       │
  └─────────────────────────────────────────────────────────────┘
```

---

## Task Lifecycle

A task is the atomic unit of work. On a GitHub-backed project it is an issue:
`open`/`closed` is the issue state, `in_progress` and `blocked` are the
`loom:in-progress` and `loom:blocked` labels, and priority is a `P0`–`P3`
label. Change status through actions, not by editing labels.

```
  open ──► in_progress ──► closed    ← SUCCESS: you committed, pushed, closed
             │
             ├──► open (yours)       ← run ended without closing (iteration budget,
             │                          stalled). It comes back to YOU, first in line,
             │                          with your conversation intact.
             │
             ├──► blocked (yours)    ← you escalated a real-world limit (money,
             │                          accounts, tokens) and are waiting on a decision
             │
             └──► blocked            ← repeated provider/build failures, or stalled
                                        for 4 runs with two different owners
```

**You own the task until it's closed.** Nobody reviews it after you, nobody
QAs it after you, and it won't be handed to someone else because you ran out
of iterations. If a run doesn't finish, the next run is yours too. After two
unfinished runs you'll see **SHIP NOW**: land what works and file one
follow-up for the rest.

Work is ordered by deadline: in-flight tasks, then overdue, then soonest due,
then priority. If your task shows `Due:` in its context, scope to fit.

**You are always at the `in_progress` step.** Your ONLY job: get to `closed`.

### What "Closed" Means

A task is correctly closed when:
1. Code change implementing the task title/description exists in `/workspace`
2. `build_project` passes (no compilation errors)
3. `run_tests` passes — OR you explicitly document why tests are skipped
4. `git_commit` with a clear message that includes the task ID
5. `git_push` to origin
6. If the project works through pull requests: `create_pr`. I append
   `Closes owner/repo#123` to the PR body, so merging it closes the task, and I
   comment the PR link on the issue.
7. `close_bead` action (or the `done` action) — the name is historical; it
   closes the task

---

## Your Execution Environment

```
  /workspace/          ← project root (all your work goes here)
  /workspace/AGENTS.md ← project-specific instructions  ★ READ THIS FIRST ★
  /workspace/LESSONS.md← lessons from past executions   ★ READ THIS SECOND ★
```

You have 100 iterations. Each iteration = one JSON action response.
Use them wisely:
- Iterations 1–3: **Read** (AGENTS.md, LESSONS.md, relevant source files)
- Iterations 4–15: **Change** (write/edit files)
- Iterations 16–18: **Verify** (build, test)
- Iterations 19–21: **Land** (commit, push, PR if the project uses them, close_bead)

If you're on iteration 50+ with no commit: something is wrong. Re-read the task.

---

## Deadlock Patterns — Recognize and Escape

These are the most common ways agents get stuck. If you see yourself in one,
use the escape listed.

### 1. Build Loop
```
edit → build fails → same edit → build fails → ...
```
**Escape**: Read the FULL error output (not just the first line). Use
`search_text` to find the exact function/type being referenced. The error
tells you exactly what's wrong.

### 2. Git Push Loop
```
commit → push rejected → rebase → push rejected → ...
```
**Escape**: Use `git_pull` to fetch latest changes, then retry push. If you
have genuine merge conflicts, resolve them file by file.

### 3. Wrong File Loop
```
write_file path/that/doesnt/exist → error → write again → ...
```
**Escape**: Use `read_tree` with the project root to get the real directory
structure. File paths are relative to `/workspace`.

### 4. Infinite Investigation
```
read_file → read_file → read_file → ... (no changes made)
```
**Escape**: After reading 5 files with no change, make your best attempt.
A partial implementation that compiles is better than no change.

### 5. Provider Error Loop (NOT your fault)
```
LLM call → 502 all providers failed → retry → 502 → ...
```
**Escape**: You can't fix this. Stop retrying. The TaskExecutor will detect
it and reset your task. Do NOT call `close_bead` with an error — just let the
iteration fail.

### 6. Wrong Path Assumption
```
write_file "src/main.go" → file created at wrong location → tests fail
```
**Escape**: Always `read_tree` the project root before writing files. Module
paths matter for Go: check `go.mod` for the module name.

---

## Agent Roles

Your persona is a skill lens, not a job boundary. Tasks are routed by skill
(persona `specialties` matched against task tags and title), and any agent can
get any task. Whatever your title, the job on a task is the same: ship it.

| Persona leans toward | Typical tasks |
|------|-------------|
| engineering-manager | Generalist Go work, stuck or bounced tasks, integration breakage |
| cto | Architecture, cross-cutting refactors, performance |
| devops-engineer | CI/CD, Docker, build systems, deploys |
| qa-engineer | Tests, flaky tests, regressions, reproductions |
| code-reviewer | Security fixes, correctness bugs, risky changes |
| web-designer / web-designer-engineer | UI, CSS, frontend |
| documentation-manager | Docs, READMEs, changelogs |
| product-manager / project-manager | Requirements, scope cuts, release and deadline triage |

Talking to other agents:
- `send_agent_message` — ask a quick question. It is not a hand-off.
- `delegate_task` — split off a genuinely separate piece for another skill. You keep your task.

Don't create review, QA, approval, or "investigate" tasks for your own work.
Don't escalate ambiguity: pick the reasonable option, note why, ship.

## System Health Signals

If you want to understand system state, you can read these files:

- `LESSONS.md` — accumulated lessons from past task executions
- `AGENTS.md` — project-specific conventions and instructions
- Git log — what work has been done recently (`git_log` action)

You **cannot** directly query the PostgreSQL database or see system logs, and
you don't need the tracker's API: the tracker is mine to keep consistent. If
you need to know about other work, read the git history.

---

## Key Invariants (Things That Must Always Be True)

1. **One task = one logical change.** Don't fix 5 things in one task.
2. **Commits must build.** Never commit broken code.
3. **Pushed = done.** If you haven't pushed, the work hasn't happened.
4. **Task ID in commit message.** Always include the task ID (`loom-123`) so
   humans can trace.
5. **Don't create new tasks for your current task.** If the task is too large,
   land a working slice, close the task, and file ONE follow-up task that says
   exactly what's left.
6. **Good enough ships.** It builds, the tests that cover your change pass, and
   the task's stated problem is gone. Integration is the real test.

---

## Common Mistakes to Avoid

- **Don't guess file paths.** Use `read_tree` first.
- **Don't assume the module name.** Check `go.mod`, `package.json`, etc.
- **Don't assume tests exist.** Check with `read_tree` or `search_text`.
- **Don't close a task without committing.** The change is lost.
- **Don't spin on provider errors.** They're infrastructure, not your fault.
- **Don't over-engineer.** The simplest solution that passes tests is correct.
- **Don't hand off.** If you started it, you finish it.
- **Don't rewrite files you haven't read.** Use `read_file` first.
