# Autonomous Bug Fixing

When something breaks in a running system, I file the bug myself, route it to an agent with the right skills, and that agent fixes it end to end. Nobody approves the fix and nobody applies it later. The agent that investigates the bug is the one that ships the fix.

## The flow

1. **Filed.** An error becomes a task tagged `auto-filed`.
2. **Routed.** The task's `TaskWorkflow` gives it to the idle agent whose skills fit it best.
3. **Owned.** That agent investigates, fixes, verifies, commits, pushes and closes the task.

If the fix breaks something once it's integrated, that breakage gets filed as a new bug and goes through the same loop.

## 1. Filing

Two sources in the UI file bugs with the `auto-filed` tag:

| Source | Endpoint | What it catches |
|---|---|---|
| `web/static/js/diagnostic.js` | `POST /api/v1/beads/auto-file` | Uncaught JavaScript errors, at most 5 a minute |
| `web/static/js/bug-reporter.js` | `POST /api/v1/debug/capture-ui` | Bugs a person reports from the UI, with page state, failed requests and JS errors attached |

A request to the auto-file endpoint looks like this:

```json
{
  "title": "ReferenceError: apiCall is not defined",
  "source": "frontend",
  "error_type": "js_error",
  "severity": "high",
  "message": "ReferenceError: apiCall is not defined",
  "stack_trace": "at loadMotivations (app.js:3750:10)",
  "context": {"url": "http://localhost:8080/"}
}
```

I set priority from severity: `critical` is P0, `high` P1, `medium` P2, `low` P3. The description carries the source, error type, message, stack trace and context, so the agent doesn't have to go looking for them.

The API server also files a P0 task, tagged `auto-filed` and `api-failure`, when a request returns a 5xx. I file at most one per method, path and status every 2 minutes.

A circuit breaker stops filing after 3 consecutive failures to create a task and tries again 5 minutes later. I never file a failure of the auto-file endpoint itself, so one broken endpoint can't loop.

## 2. Routing

An auto-filed task is a task like any other. Its `TaskWorkflow` (`internal/engine/task_workflow.go`) runs the `Route` activity, which picks the idle agent whose skills best fit the task's title, description and tags (`internal/taskexecutor/routing.go`). Tags help: `frontend` and `web` point at `web-designer-engineer`, `ci` and `infra` at `devops-engineer`, `test` at `qa-engineer`.

## 3. The owner fixes it

The agent that gets the task owns it until it's closed. It finds the cause from the error, stack trace and context in the description, makes the smallest fix, runs the tests that cover it, commits with the task ID, pushes and closes the task.

The engine's run policy holds for bugs too (`internal/engine/policy.go`). After 2 runs that don't close the task I tell the owner to ship what works. After 4 the task goes to one fresh owner, and if that one stalls too I block it for a person.

If the fix is risky, the agent explains why in the commit message and ships it anyway. It doesn't file a proposal and wait for someone to approve it.

## When the owner stops

An agent escalates with `escalate_ceo` only when it hits a real-world limit:

- It would cost money.
- It needs an external account or credentials that it doesn't have.
- It's out of tokens.

Every other problem, including ambiguity, is the owner's to solve. It picks the most reasonable reading, records why in the commit or the close reason, and ships.

## See also

- [Temporal engine](temporal.md)
- [Agent Actions](agent-actions.md)
