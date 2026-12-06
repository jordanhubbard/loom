# Dispatch System Configuration

I dispatch ready tasks to idle agents. This page covers the settings that control that loop and what I do when a task keeps coming back.

## Overview

Every dispatch cycle (`Dispatcher.DispatchOnce` in `internal/dispatch/dispatcher.go`) I:

1. Ask `tasks.Service` for the project's ready tasks: open or in progress, with every blocker closed. The service serves open tasks from its cache (`tasks.cache_ttl`, default 30s), so the loop doesn't hammer the tracker.
2. Order them by deadline and priority.
3. Skip tasks that are over their hop limit and stuck (see below).
4. Match each task to an idle agent by its owner (`assigned_to`) or its skill tags.
5. Claim the task in the tracker (owner + `in_progress`) and hand it to the agent.

## Configuration

### Max Dispatch Hops

**Key:** `dispatch.max_hops`
**Default:** `20`
**Recommended:** `10`–`30`

How many times I may dispatch one task before I check whether it is stuck.

```yaml
dispatch:
  max_hops: 20
```

- **Too low** (5): investigations that need many iterations get blocked before they finish.
- **Too high** (100): a stuck task burns tokens for longer before I stop it.

### What happens at the limit

When a task's `dispatch_count` reaches `max_hops`, I ask the loop detector whether it is still making progress:

- **Progressing:** I keep dispatching it and log that it is at risk.
- **Stuck:** I block it (`ralphAutoBlock` in `internal/dispatch/dispatch_phases.go`): status `blocked`, owner set to the project's triage agent, and the reason, progress summary and a revert recommendation written into the task's context.

A hard ceiling of `max_hops × 10` (at least 200) blocks a task regardless of what the loop detector says. That ceiling exists because a task once reached 11,329 dispatches.

```
[Dispatcher] WARNING: Bead loom-123 has been dispatched 19 times
[Ralph] Bead loom-123 is stuck after 20 dispatches, auto-blocking: Repeated action pattern 3 times without progress: ...
```

The log lines still say "Bead"; the IDs are task IDs.

## Dispatch Tracking

I keep dispatch bookkeeping in the task's context map, which the backend stores with the task (on GitHub, in the hidden `<!-- loom:meta ... -->` line of the issue body):

```json
{
  "id": "loom-123",
  "context": {
    "dispatch_count": "15",
    "dispatch_history": "[{\"agent_id\":\"agent-eng-1\",...}]",
    "ralph_blocked_reason": "dispatch_count=20 exceeded max_hops=20, stuck in loop: ..."
  }
}
```

Context values are strings.

## Monitoring

```bash
# Tasks in progress, with their context
loomctl task list --status=in_progress --project=loom

# Tasks I blocked
loomctl task list --status=blocked --project=loom

# One task's dispatch history
loomctl task show loom-123 | jq '.context.dispatch_history'

# Live blocks
docker logs -f loom 2>&1 | grep '\[Ralph\]'
```

If tasks keep hitting the limit:

1. Read the blocked task's `progress_summary` and `loop_detection_reason`.
2. Decide whether the work is genuinely long or the agent is spinning.
3. Raise `max_hops` for the former; fix the task description, persona or broken build for the latter.

## Smart Loop Detection

The loop detector (`internal/dispatch/loop_detector.go`) separates productive iteration from stuck loops:

- It records the agent's actions (file reads, edits, test runs, commands) per task.
- A task is stuck when the same action pattern repeats three or more times and nothing has progressed in the last five minutes.
- Repeated infrastructure errors (authentication, provider, rate limit, the same error over and over) count as stuck before any action pattern does. Those never fix themselves.
- A task over `max_hops` that is still progressing keeps running.

```
Productive: hop 1–10 reading, 11–15 editing and testing, 16–25 edge cases → keeps going
Stuck:      hop 1–20 the same read, no edits, no tests              → blocked at hop 20
```

The thresholds are hardcoded today.

## Unblocking

After you fix the cause, ask me to redispatch the task. That reopens it and zeroes `dispatch_count` and the loop state:

```bash
curl -X POST http://localhost:8080/api/v1/tasks/loom-123/redispatch \
    -H 'Content-Type: application/json' -d '{"reason":"fixed the broken build"}'
```

Or close it if the work is no longer worth doing.

## Implementation

- `internal/dispatch/dispatcher.go`: `DispatchOnce`, `SetMaxDispatchHops`
- `internal/dispatch/dispatch_phases.go`: `checkHopLimit`, `ralphAutoBlock`, `claimAndAssign`
- `internal/tasks/service.go`: `GetReadyTasks`, `ClaimTask`
- `pkg/config/config.go`: `DispatchConfig.MaxHops`

## Related

- [Task backends](../developer/task-backends.md)
- [Agent Actions](../developer/agent-actions.md)
