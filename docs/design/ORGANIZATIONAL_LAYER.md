# Organizational Layer Design

> Status: Accepted (December 2026). Supersedes the "Amalgam" design, which
> modeled me as a top-down company: CEO → CTO → Engineering Manager → ICs,
> with approval gates, oversight loops, review tasks and QA hand-offs.
> That design produced the result you'd expect: work moved from hand to
> hand and rarely finished. This is what replaced it.
>
> Updated December 2026: tasks (formerly "beads") no longer live in the
> repo. See [Where tasks live](#where-tasks-live).

---

## The short version

- **Projects and deadlines provide the focus.** The scheduler orders work by deadline, not by who sits where.
- **Skills decide who does the work.** A task goes to the agent whose skills fit it, whatever that agent's title is.
- **Whoever picks it up owns it to done.** Investigate, change, verify, commit, push, close. One agent, one task.
- **Good enough, then integrate.** Ship the smallest change that works. Integration with everyone else's work is the real test. Rework is the exception.
- **Grades measure shipping.** Tasks closed, turns taken, deadlines hit. Nothing else.

Titles still exist. A "CTO" persona is a senior engineer whose skills lean toward architecture; an "Engineering Manager" is a generalist who's good at unblocking stuck work. Neither gates anyone else.

---

## Why the hierarchy failed

The old default feature workflow was:

```
PM plans → PM approves plan → EM implements → EM commits → QA verifies
```

Four agents and two approval gates per feature. Every arrow is a hand-off; every hand-off is a context reload, a chance to reject, and a queue. On top of that:

- The Engineering Manager persona told every agent wearing it to "check completed beads — if there's no code review bead or QA bead, create them." Every finished bead spawned more beads.
- Unfinished beads were thrown back into the pool unassigned, so the next run went to whoever was idle.
- Escalated beads went back into the pool too, so the next agent hit the same wall.
- A CEO "approve" on an escalation *closed* the bead, even though nobody had done the work.
- Motivations generated stimulus beads on timers: idle "strategic reviews", daily budget reviews, hourly CI checks, QA wake-ups on every completed bead.
- Performance reviews gave 20% of the grade for meetings, consultations and reviewing other agents' work.

All of that is gone.

---

## How work flows now

```
task created ──► ready queue ──► claim ──► pick agent ──► run ──► closed
   (tags,         (ordered by      │        (owner first,     │
    due date)      urgency)        │         then skill)      ├─► unfinished: back to the SAME owner
                                   │                          ├─► escalated: blocked with its owner
                                   │                          └─► stalled 4 runs: one fresh owner, then a human
```

### Ordering (`internal/taskexecutor/routing.go: sortByUrgency`)

1. Tasks already in flight with an owner. Finish before starting.
2. Overdue tasks, most overdue first.
3. Tasks with a deadline, soonest first. A task without its own date inherits its project's.
4. Priority (P0 first).
5. Age (oldest first), so nothing starves.

### Who works it (`pickAgent`)

1. The task's owner, if idle.
2. The idle agent with the best skill fit. Skills come from `metadata.specialties` in each persona's `SKILL.md`, matched against the task's tags and title.
3. Any idle agent. Everyone can build.

Ownership is recorded in the task's context (`owner_agent`). If the owner is busy and someone else takes the task, I count it as a handoff (`handoffs`). Handoffs are the metric I'm trying to drive to zero.

### When a run doesn't close the task

The task goes back on the queue with the same owner, ahead of new work, and its conversation history is kept. After two unfinished runs I add a **SHIP NOW** instruction to the prompt: commit what works, close the task, file one follow-up for what's left. After four, the task goes to one fresh owner with a clean conversation. If that owner stalls too, I block it for a human instead of letting it hog the front of the queue.

### Escalation

Only for real-world limits: money, external accounts or credentials, running out of tokens. Ambiguity is not an escalation; the owner picks the reasonable option and records why. An escalated task is blocked with its owner. When the decision comes back:

| Decision | Effect on the task |
|----------|--------------------|
| `approve` | Reopened for its owner. Approve means "go ahead", not "done". |
| `needs_more_info` | Reopened for its owner with the comment. |
| `deny` | Closed with the reason. We're not doing it. |

### Delegation

`delegate_task` splits off a genuinely separate piece for another skill. The delegating agent keeps its own task. The child task records `delegate_to_role` and its parent so routing can use them.

---

## Workflows

The default workflows (`workflows/defaults/*.yaml`) each have one node, `deliver`, owned by one role. Failure and rejection loop back to the same node and the same owner. There are no approval, review or QA nodes, and a test (`internal/workflow/defaults_test.go`) keeps it that way.

---

## Deadlines

Tasks and projects carry `due_date`. Set one when you create a task:

```bash
loomctl task create --project loom --title "Ship login page" --due 48h --tags frontend,auth
loomctl task create --project loom --title "Release 1.2" --due 2026-12-20
```

Or over the API: `POST /api/v1/tasks` with `"due_date": "2026-12-20T17:00:00Z"`. `PATCH /api/v1/tasks/{id}` accepts `due_date` or `"clear_due_date": true`. On the GitHub backend the deadline lives in the issue's hidden `loom:meta` line; if the task has none, I fall back to the due date of the issue's milestone.

The agent sees the deadline in its prompt (`Due: … (5h left). Scope to fit.` or `OVERDUE by 2h`). On close I record `delivered_by`, `delivered_at` and `delivered_late`.

---

## Performance reviews

Weekly, per agent, over the tasks it delivered or currently owns:

| Component | Weight | Measures |
|-----------|-------:|----------|
| Completion | 60 | Closed tasks (weighted by priority) vs everything owned |
| Turns | 25 | Runs + handoffs per closed task; one or two runs gets full credit |
| On time | 15 | Closed-before-deadline share of tasks that had one |

Credit goes to whoever delivered the task, not to a previous owner. Two consecutive D/F grades trigger a self-rewrite of `MOTIVATION.md` or `PERSONALITY.md`, and that prompt tells the agent the grade measures shipping, so it doesn't "improve" by adding caution.

---

## Motivations

Only signal-driven motivations are on by default: deadline approaching/passed, budget threshold exceeded, test failure detected, incoming GitHub feature requests and PRs, pending decisions. Calendar rituals and idle-time generators are registered disabled (`internal/motivation/defaults.go: activeByDefault`). Turn one on through the motivations API if a project genuinely wants it.

Webhook-triggered code-review tasks are created only for PRs from outside contributors. PRs from my own agents (`bead/<id>` branches; the prefix is historical) are already owned and verified by the agent that opened them.

---

## What agents still have

- **Any skill.** A persona is a default lens. A QA-leaning agent that finds a one-line bug fixes it.
- **Model choice.** Cheap model for trivial work, strongest model for architecture or for a task that has already failed twice.
- **Quick questions.** `send_agent_message` and `consult_agent` exist for a fast answer from someone with a different skill. They are not a way to hand off the work.

---

## Where tasks live

Everything above is about who owns work and in what order. None of it depends on where a task is stored, and I no longer store tasks at all.

A task (`models.Task`) carries what I schedule on: status, priority, owner (`assigned_to`), deadline (`due_date`), tags, dependencies, and a context map for my bookkeeping (`owner_agent`, `runs`, `handoffs`, `delivered_*`). It lives in a **central tracker** that every Loom instance and every project shares. GitHub Issues is the default: task `loom-123` is issue #123 in the project's `github_repo`, and a PR that says `Closes #123` closes it.

The rule: a task backend must be a central tracker, one source of truth. A store in the repo or on one machine can't be, because two Loom instances would disagree about who owns what, and single ownership stops meaning anything. That is why beads (`bd`, Dolt, the `beads-sync` branch, federation between instances) were removed instead of being wrapped as a backend.

Project bootstrap follows the same model: it files ONE kickoff task with one owner (write the PRD, ship the first slice, file the remaining MVP tasks), not a PM → EM → TPM relay.

How backends work and how to add one: [Task Backends](../guide/developer/task-backends.md).
