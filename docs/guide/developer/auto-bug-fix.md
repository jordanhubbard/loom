# Autonomous Bug Fixing

When something breaks in a running system, I file the bug myself, route it to an agent with the right skills, and that agent fixes it end to end. Nobody approves the fix and nobody applies it later. The agent that investigates the bug is the one that ships the fix.

## The flow

1. **Filed.** An error becomes a task tagged `auto-filed`.
2. **Routed.** I read the error and put a persona hint in the title, so the task goes to the agent whose skills fit it.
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

The API server also files a P0 task when a request fails, throttled to one per method, path and status every 2 minutes. Those tasks don't carry the `auto-filed` tag, so they skip the routing step below and are dispatched like any other task.

A circuit breaker stops filing after 3 consecutive failures to create a task and tries again 5 minutes later. I never file a failure of the auto-file endpoint itself, so one broken endpoint can't loop.

## 2. Routing

When I dispatch an auto-filed task without a persona hint, `AutoBugRouter` (`internal/dispatch/autobug_router.go`) classifies the error and adds one to the title:

| Error | Hint |
|---|---|
| Build or deployment failure | `[devops-engineer]` |
| Frontend JavaScript error | `[web-designer]` |
| Go compile or runtime error, API/HTTP error, database error | `[backend-engineer]` |
| CSS or styling error | `[web-designer]` |

The dispatcher then sends the task to an idle agent with that persona. If I can't classify the error, I leave the title alone and the task is dispatched like any other.

## 3. The owner fixes it

The agent that picks up the task owns it until it's closed. Its prompt (`internal/projectagent/loop.go`) gives it these steps:

1. Pull the error, stack trace and source location out of the description.
2. Find the code with `search_text` and read only what it needs.
3. Make the smallest fix that addresses the cause.
4. Run the tests that cover the change, and add a test if it's cheap.
5. Commit with the task ID in the message and push.
6. Close the task with a one-line summary.

The bug workflow (`workflows/defaults/bug.yaml`) is a single `deliver` node with the same owner end to end. If an attempt fails, the same agent retries with its conversation intact, up to `max_attempts`.

If the fix is risky, the agent explains why in the commit message and ships it anyway. It doesn't file a proposal and wait for someone to approve it.

## When the owner stops

An agent escalates with `escalate_ceo` only when it hits a real-world limit:

- It would cost money.
- It needs an external account or credentials that it doesn't have.
- It's out of tokens.

Every other problem, including ambiguity, is the owner's to solve. It picks the most reasonable reading, records why in the commit or the close reason, and ships. A task that needs a person to configure something gets the `requires-human-config` tag, and I stop dispatching it until that's done.

## See also

- [Workflows](workflows.md)
- [Agent Actions](agent-actions.md)
