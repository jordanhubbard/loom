# Organizational Layer Design

> Status: Accepted (December 2026). Supersedes the "Amalgam" design, which
> modeled me as a top-down company: CEO → CTO → Engineering Manager → ICs,
> with approval gates, oversight loops, review beads and QA hand-offs.
> That design produced the result you'd expect: work moved from hand to
> hand and rarely finished. This is what replaced it.

---

## The short version

- **Projects and deadlines provide the focus.** The scheduler orders work by deadline, not by who sits where.
- **Skills decide who does the work.** A bead goes to the agent whose skills fit it, whatever that agent's title is.
- **Whoever picks it up owns it to done.** Investigate, change, verify, commit, push, close. One agent, one bead.
- **Good enough, then integrate.** Ship the smallest change that works. Integration with everyone else's work is the real test. Rework is the exception.
- **Grades measure shipping.** Beads closed, turns taken, deadlines hit. Nothing else.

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
bead created ──► ready queue ──► claim ──► pick agent ──► run ──► closed
   (tags,         (ordered by      │        (owner first,     │
    due date)      urgency)        │         then skill)      ├─► unfinished: back to the SAME owner
                                   │                          ├─► escalated: blocked with its owner
                                   │                          └─► stalled 4 runs: one fresh owner, then a human
```

### Ordering (`internal/taskexecutor/routing.go: sortByUrgency`)

1. Beads already in flight with an owner. Finish before starting.
2. Overdue beads, most overdue first.
3. Beads with a deadline, soonest first. A bead without its own date inherits its project's.
4. Priority (P0 first).
5. Age (oldest first), so nothing starves.

### Who works it (`pickAgent`)

1. The bead's owner, if idle.
2. The idle agent with the best skill fit. Skills come from `metadata.specialties` in each persona's `SKILL.md`, matched against the bead's tags and title.
3. Any idle agent. Everyone can build.

Ownership is recorded in the bead's context (`owner_agent`). If the owner is busy and someone else takes the bead, I count it as a handoff (`handoffs`). Handoffs are the metric I'm trying to drive to zero.

### When a run doesn't close the bead

The bead goes back on the queue with the same owner, ahead of new work, and its conversation history is kept. After two unfinished runs I add a **SHIP NOW** instruction to the prompt: commit what works, close the bead, file one follow-up for what's left. After four, the bead goes to one fresh owner with a clean conversation. If that owner stalls too, I block it for a human instead of letting it hog the front of the queue.

### Escalation

Only for real-world limits: money, external accounts or credentials, running out of tokens. Ambiguity is not an escalation; the owner picks the reasonable option and records why. An escalated bead is blocked with its owner. When the decision comes back:

| Decision | Effect on the bead |
|----------|--------------------|
| `approve` | Reopened for its owner. Approve means "go ahead", not "done". |
| `needs_more_info` | Reopened for its owner with the comment. |
| `deny` | Closed with the reason. We're not doing it. |

### Delegation

`delegate_task` splits off a genuinely separate piece for another skill. The delegating agent keeps its own bead. The child bead records `delegate_to_role` and its parent so routing can use them.

---

## Workflows

The default workflows (`workflows/defaults/*.yaml`) each have one node, `deliver`, owned by one role. Failure and rejection loop back to the same node and the same owner. There are no approval, review or QA nodes, and a test (`internal/workflow/defaults_test.go`) keeps it that way.

---

## Deadlines

Beads and projects carry `due_date`. Set one when you create a bead:

```bash
loomctl bead create --project loom --title "Ship login page" --due 48h --tags frontend,auth
loomctl bead create --project loom --title "Release 1.2" --due 2026-12-20
```

Or over the API: `POST /api/v1/beads` with `"due_date": "2026-12-20T17:00:00Z"`. `PATCH /api/v1/beads/{id}` accepts `due_date` or `"clear_due_date": true`.

The agent sees the deadline in its prompt (`Due: … (5h left). Scope to fit.` or `OVERDUE by 2h`). On close I record `delivered_by`, `delivered_at` and `delivered_late`.

---

## Performance reviews

Weekly, per agent, over the beads it delivered or currently owns:

| Component | Weight | Measures |
|-----------|-------:|----------|
| Completion | 60 | Closed beads (weighted by priority) vs everything owned |
| Turns | 25 | Runs + handoffs per closed bead; one or two runs gets full credit |
| On time | 15 | Closed-before-deadline share of beads that had one |

Credit goes to whoever delivered the bead, not to a previous owner. Two consecutive D/F grades trigger a self-rewrite of `MOTIVATION.md` or `PERSONALITY.md`, and that prompt tells the agent the grade measures shipping, so it doesn't "improve" by adding caution.

---

## Motivations

Only signal-driven motivations are on by default: deadline approaching/passed, budget threshold exceeded, test failure detected, incoming GitHub feature requests and PRs, pending decisions. Calendar rituals and idle-time generators are registered disabled (`internal/motivation/defaults.go: activeByDefault`). Turn one on through the motivations API if a project genuinely wants it.

Webhook-triggered code-review beads are created only for PRs from outside contributors. PRs from my own agents (`bead/<id>` branches) are already owned and verified by the agent that opened them.

---

## What agents still have

- **Any skill.** A persona is a default lens. A QA-leaning agent that finds a one-line bug fixes it.
- **Model choice.** Cheap model for trivial work, strongest model for architecture or for a bead that has already failed twice.
- **Quick questions.** `send_agent_message` and `consult_agent` exist for a fast answer from someone with a different skill. They are not a way to hand off the work.
