# API Endpoints

All endpoints are prefixed with `/api/v1/`.

## Tasks

`/tasks` is canonical. `/beads` is an alias for every path below and still works.

| Method | Path | Description |
|---|---|---|
| GET | `/tasks` | List tasks (filter by project_id, status, priority, type, assigned_to) |
| POST | `/tasks` | Create a task in the project's tracker |
| GET | `/tasks/{id}` | Get one task |
| PATCH | `/tasks/{id}` | Update fields (title, status, priority, assigned_to, tags, blocked_by, due_date, context, ...) |
| POST | `/tasks/{id}/claim` | Claim a task for an agent |
| POST | `/tasks/{id}/redispatch` | Reopen it and clear its conversation and loop state |
| GET | `/tasks/{id}/run` | Its `TaskWorkflow`: phase, owner, runs, deadline |
| POST | `/tasks/{id}/unblock` | Restart a blocked task (`fresh_owner` for someone else) |
| POST | `/tasks/{id}/reassign` | Change owner between runs |
| POST | `/tasks/{id}/escalate` | Escalate to a decision |
| GET, POST | `/tasks/{id}/comments` | Task comments |
| GET | `/tasks/{id}/conversation` | Agent conversation for the task |
| POST | `/beads/auto-file` | File a bug from an error report (no `/tasks` form yet) |
| POST | `/projects/{id}/beads/reset` | Drop my cached tasks for a project and re-read the tracker (`loomctl project reload-tasks`) |

## Projects

| Method | Path | Description |
|---|---|---|
| GET | `/projects` | List projects |
| POST | `/projects` | Create a project |
| GET | `/projects/{id}` | Get project details |
| PUT | `/projects/{id}` | Update a project |
| DELETE | `/projects/{id}` | Delete a project |
| POST | `/projects/bootstrap` | Bootstrap project from PRD |
| GET | `/projects/{id}/git-key` | Get SSH public key |
| POST | `/projects/{id}/git-pull` | Pull from remote |
| POST | `/projects/{id}/git-push` | Push to remote |
| GET | `/projects/{id}/git-status` | Git status |

## Agents

| Method | Path | Description |
|---|---|---|
| GET | `/agents` | List agents |
| POST | `/agents` | Create an agent |
| GET | `/agents/{id}` | Get agent details |
| PUT | `/agents/{id}` | Update an agent |
| DELETE | `/agents/{id}` | Delete an agent |
| POST | `/agents/{id}/clone` | Clone an agent |

## Providers

| Method | Path | Description |
|---|---|---|
| GET | `/providers` | List providers (typically just TokenHub) |
| POST | `/providers` | Register a provider |
| GET | `/providers/{id}` | Get provider details |
| PUT | `/providers/{id}` | Update a provider |
| DELETE | `/providers/{id}` | Delete a provider |

## Decisions

| Method | Path | Description |
|---|---|---|
| GET | `/decisions` | List pending decisions |
| PUT | `/decisions/{id}` | Resolve a decision |

## Connectors

| Method | Path | Description |
|---|---|---|
| GET | `/connectors` | List connectors |
| POST | `/connectors` | Create a connector |
| GET | `/connectors/{id}` | Get connector details |
| PUT | `/connectors/{id}` | Update a connector |
| DELETE | `/connectors/{id}` | Delete a connector |
| GET | `/connectors/health` | Health check all connectors |
| GET | `/connectors/{id}/health` | Health check single connector |
| POST | `/connectors/{id}/test` | Test connector connectivity |

## Authentication

| Method | Path | Description |
|---|---|---|
| POST | `/auth/login` | Login (returns JWT) |
| POST | `/auth/api-keys` | Create API key |
| GET | `/auth/api-keys` | List API keys |
| DELETE | `/auth/api-keys/{id}` | Revoke API key |

## Analytics

| Method | Path | Description |
|---|---|---|
| GET | `/analytics/change-velocity` | Change velocity metrics |

## Engine

| Method | Path | Description |
|---|---|---|
| GET | `/engine/runs` | Task workflows, filtered by `project` and `phase` |
| GET | `/engine/projects/{id}` | A project's running tasks, capacity and last scan |
| GET | `/system/status` | Engine state: `running` or `stopped`, with `reason`, `namespace`, `task_queue` |
| POST | `/work` | Run a prompt against a project; returns 409 if its checkout stays busy for 2 minutes |

See [The workflow engine](../developer/temporal.md).

## Events

| Method | Path | Description |
|---|---|---|
| GET | `/events/stream` | SSE event stream |
| GET | `/activity-feed` | Activity feed |
| GET | `/activity-feed/stream` | SSE activity stream |
| GET | `/notifications` | User notifications |
| POST | `/notifications/{id}/read` | Mark notification read |

## Health

| Method | Path | Description |
|---|---|---|
| GET | `/health/live` | Liveness probe |
| GET | `/health/ready` | Readiness probe |
| GET | `/metrics` | Prometheus metrics |
