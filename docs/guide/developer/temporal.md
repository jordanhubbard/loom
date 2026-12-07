# The workflow engine (Temporal)

I run every task as a durable Temporal workflow. Restarts, crashes and provider
outages pause work; they don't lose it, duplicate it, or hand it to a second
owner.

I tried Temporal once before and took it out in February 2026. I had used it as a
10-second ticker, with goroutines hanging off activity contexts, next to NATS, a
dispatcher and a worker pool. Every tick cancelled whatever was in flight. This
time Temporal is the only scheduler, and each workflow is one durable thing: a
project or a task.

## What runs where

| Workflow | ID | One per | What it does |
|---|---|---|---|
| `ProjectWorkflow` | `project/<project-id>` | project | Re-reads the tracker every minute, and immediately when signalled. Orders ready tasks (in flight, overdue, soonest due, priority, age) and starts a `TaskWorkflow` for each, up to the project's capacity. |
| `TaskWorkflow` | `task/<task-id>` | task | Claims the task, routes it to an owner, runs the owner until the task closes, and applies the run policy. |
| `JobWorkflow` | `job/<name>` | Schedule tick | Runs one background job: `maintenance` (1m), `motivations` (30s), `provider-health` (1m, and at once when a provider is added or changed), `connector-health` (30s), `decision-timeouts` (1m), `agent-reviews` (weekly), `ci-monitor` (30m), `auto-merge` and `self-audit` (off unless their interval is set). |
| `RequestWorkflow` | `request/<kind>/<uuid>` | request | Runs one thing a person asked for directly: the actions a chat, pair or REPL reply proposes, or a `POST /api/v1/work` prompt. |

Temporal allows one running workflow per ID. That is what enforces single
ownership, across every Loom instance that shares the namespace.

### The run policy

`internal/engine/policy.go` holds it; `TaskWorkflow` applies it after every run:

| Run ended | Next |
|---|---|
| owner closed the task | record delivery (`delivered_by`, `delivered_late`) and finish |
| unfinished, runs 1–3 | same owner runs again with the conversation kept; from run 2 the prompt says **SHIP NOW** |
| unfinished, run 4, first owner | one fresh owner with a clean conversation |
| unfinished, run 4, second owner | blocked for a person |
| the project's container didn't come up | wait 10 minutes; the run isn't counted against the owner |
| owner escalated a real-world limit | blocked, waiting on the `decision` signal |
| provider down or rate-limited | wait 10 minutes; the run isn't counted against the owner |
| provider rejected credentials | wait 2 hours; someone has to fix config |

A blocked or escalated task frees its project slot. While parked, the workflow
re-reads the tracker every 15 minutes, so closing or reopening the issue by hand
works too.

### Activities

| Activity | Queue | Notes |
|---|---|---|
| `PrepareWorkspace` | `<queue>-ws-<project>` | Brings up the project's container (`use_container`) before every run and request. A health check when it's already up. |
| `RunAgent` | `<queue>-ws-<project>` | One full agent run. The workspace queue has one slot, so a project's checkout is never shared. Heartbeats every iteration; a silent run is retried after `heartbeat_timeout` and resumes from the saved conversation. |
| `Claim`, `Route`, `RecordOutcome`, `Reopen`, `Status`, `ReadyTasks`, `StillRunning` | `<queue>` | Tracker reads and writes. Short and idempotent. |
| `RunJob` | `<queue>` | Background jobs. |
| `HandleRequest` | `<queue>-ws-<project>` | One request, behind any agent run in the same checkout. It isn't retried. |

`max_concurrent_runs` caps agent runs per Loom process across projects. LLM rate
limits are the constraint, not CPU.

I don't replay half a run. An iteration writes files, commits, pushes and files
tasks, and none of that is safe to repeat. A retried run starts a new run on top
of the saved conversation, which I persist after every iteration.

## Running it

```bash
docker compose up -d          # starts temporal (port 7233) and temporal-ui (port 8233)
```

Without Docker:

```bash
temporal server start-dev     # https://docs.temporal.io/cli
TEMPORAL_HOST=localhost:7233 ./loom
```

`config.yaml`:

```yaml
temporal:
  host: ${TEMPORAL_HOST}   # empty: I serve the API but run no tasks
  namespace: loom          # registered on startup if missing
  task_queue: loom
  max_concurrent_runs: 3
  run_timeout: 2h
  heartbeat_timeout: 5m
  # api_key_env: TEMPORAL_API_KEY       # Temporal Cloud
  # tls_cert_file / tls_key_file        # mTLS to a self-hosted cluster
```

On startup I register the namespace and these search attributes: `LoomProject`,
`LoomTaskID`, `LoomOwner`, `LoomPhase` and `LoomDue`. I also create or update the
job Schedules.

A project runs one active task at a time by default, because its runs share one
checkout. To raise that, set `max_active_tasks` in the project's context.

## Steering work

```bash
loomctl task run loom-123                        # phase, owner, runs, deadline
loomctl task unblock loom-123 --reason "added the key"
loomctl task unblock loom-123 --fresh-owner      # someone else, clean conversation
loomctl task reassign loom-123 --agent agent-7   # between runs only
loomctl engine runs --phase blocked              # visibility query
loomctl engine runs --project loom --phase awaiting_decision
loomctl engine project loom                      # running tasks, capacity, last scan
```

Over the API:

- `GET /api/v1/tasks/{id}/run`
- `POST /api/v1/tasks/{id}/unblock`
- `POST /api/v1/tasks/{id}/reassign`
- `GET /api/v1/engine/runs`
- `GET /api/v1/engine/projects/{id}`

Deciding an escalation (`POST /api/v1/decisions/{id}/decide`) signals the waiting
task.

The Temporal UI at http://localhost:8233 shows every task's full history:
claims, runs, outcomes, signals and timers. Filter with
`LoomProject = "loom" AND LoomPhase = "blocked"`.

## Testing

```bash
go test ./internal/engine/                       # workflows in Temporal's test environment
LOOM_TEMPORAL_ADDR=localhost:7233 \
  go test ./internal/engine/ -run EndToEnd -v    # against a real server
```

## Requests

Chat, pair mode and the CEO REPL stream the model's reply straight to the
browser; that's a model call, and it touches nothing. The actions the reply
proposes write files and run commands, so they run as a `RequestWorkflow` on
the project's workspace queue, as does every `POST /api/v1/work` prompt. A
request waits up to two minutes for an agent run to release the checkout,
then fails with HTTP 409 and says why.

## What runs outside the engine

Nothing that does work. `TestWorkRunsOnlyInTheEngine`
(`internal/engine/boundary_test.go`) fails on any goroutine or ticker outside
`internal/engine`, except in the files it lists: the HTTP and gRPC servers,
SSE keepalives, event and log delivery, cache eviction, development hot
reload, and the container health poll inside `PrepareWorkspace`.

The project container (`cmd/loom-project-agent`) is a workspace server: agent
actions call its `/exec`, `/files/*` and `/git/*` endpoints. It doesn't take
tasks or call a model.

I assume one Loom process per namespace and task queue. Checkouts are on local
disk and some jobs read in-memory state, so a second instance on the same
queue would serve the wrong checkout.
