# Loom Entities Reference

Complete reference for all entities (data structures) in the Loom system.

## Table of Contents

1. [Agent](#agent)
2. [Task](#task)
3. [Provider](#provider)
4. [Project](#project)
5. [Decision](#decision)
6. [Persona](#persona)
7. [Workflow](#workflow)

---

## Agent

An autonomous AI entity with a specific role and behavioral instructions.

### Model Definition

**Database Table**: `agents`

**Fields**:

| Field | Type | Description |
|-------|------|-------------|
| `id` | UUID | Unique agent identifier |
| `name` | string | Human-readable agent name |
| `project_id` | UUID | Associated project ID |
| `persona_id` | UUID | Persona (role) definition ID |
| `role` | string | Org chart role (CEO, CFO, Engineer, etc.) |
| `status` | string | Current status: `idle`, `working`, `paused`, `complete` |
| `description` | string | What this agent does |
| `capabilities` | string | JSON array of capabilities |
| `current_bead` | string | ID of the task the agent is working on |
| `messages` | string | Message log (JSON) |
| `created_at` | timestamp | Creation time |
| `updated_at` | timestamp | Last update time |

### Status Transitions

```
┌─────┐
│idle │ ─── provider_down ──→ ┌────────┐
└──┬──┘                        │paused  │
   │                           └──┬─────┘
   │ assign_task                  │ provider_up
   │                              │
   ▼                              ▼
┌─────────┐                    ┌─────┐
│working  │  ─── complete ──→  │idle │
└─────────┘                    └─────┘
```

### Naming

When spawning an agent without a custom name, the display name is auto-derived from the persona path:
- `default/web-designer` -> `Web Designer (Default)`
- `default/engineering-manager` -> `Engineering Manager (Default)`
- `projects/myapp/specialist` -> `Specialist (myapp)`

The agent ID is generated as `agent-{unix_timestamp}-{display_name}`.

### Lifecycle

1. **Creation**: Agent created when assigned to a project
2. **Initial State**: `paused` (waiting for provider)
3. **Provider Activation**: Transitions to `idle` when provider becomes healthy
4. **Work Assignment**: Claims a task, transitions to `working`
5. **Completion**: Task done, transitions to `idle`
6. **Pause**: On provider health issue

### Example

```json
{
  "id": "agent-ceo-default",
  "name": "CEO (Default)",
  "project_id": "proj-loom",
  "persona_id": "persona-ceo",
  "role": "ceo",
  "status": "idle",
  "description": "Chief Executive Officer - Strategic oversight",
  "capabilities": ["decision_making", "strategic_planning", "escalation"],
  "created_at": "2026-01-20T08:00:00Z",
  "updated_at": "2026-01-20T08:15:00Z"
}
```

---

## Task

A unit of work. Historically called a bead; `/api/v1/beads` and `loomctl bead` still work as aliases.

A task is virtual: `models.Task` (`pkg/models/models.go`) carries what I need to schedule work, and the project's task backend decides where it lives. I keep no task table of my own. The default backend is GitHub Issues; see [Task backends](../developer/task-backends.md).

### Model Definition

**Go type**: `models.Task`
**Storage**: the project's central tracker (`tasks.backend`, or the project's `task_backend`)

**Fields**:

| Field | Type | Description |
|-------|------|-------------|
| `id` | string | `<prefix>-<n>`, e.g. `loom-123`. The backend assigns it. |
| `type` | string | `task`, `bug`, `feature`, `decision`, `epic`, ... (default `task`) |
| `title` | string | Short description |
| `description` | string | Detailed work description |
| `status` | string | `open`, `in_progress`, `blocked`, `closed` |
| `priority` | int | 0–3 (P0 = most urgent). GitHub stores it as a `P0`–`P3` label; none means P2. |
| `project_id` | string | Owning project |
| `assigned_to` | string | Owning agent ID (empty = unassigned) |
| `due_date` | timestamp | Deadline. Overdue work goes first. |
| `tags` | []string | Skill tags; I route by them |
| `parent` | string | Parent task ID |
| `children` | []string | Child task IDs |
| `blocked_by` | []string | Tasks that must close first |
| `blocks` | []string | Tasks waiting on this one |
| `related_to` | []string | Related task IDs |
| `context` | map[string]string | My bookkeeping: dispatch counts, loop state, `change_url`, ... |
| `milestone_id` | string | Associated milestone |
| `estimated_time` | int | Estimated minutes |
| `created_at`, `updated_at`, `closed_at` | timestamp | Set by the backend |

### Status Transitions

```
┌──────┐  claim   ┌─────────────┐  close   ┌───────┐
│open  │ ───────→ │in_progress  │ ───────→ │closed │
└──────┘          └──┬──────────┘          └───────┘
   ▲                 │ blocker added /
   │ last blocker    │ stuck in a loop
   │ removed         ▼
   │              ┌──────────┐
   └───────────── │blocked   │
                  └──────────┘
```

### Dependencies

Implemented in `tasks.Service` (`internal/tasks/service.go`), not in the backend:

- A task is ready when it is `open` or `in_progress` and every `blocked_by` task is closed. A blocker I can't find counts as closed.
- Adding a `blocks` edge to an in-progress task marks it `blocked`. Removing its last blocker reopens it.
- `parent` / `children` and `related_to` are bookkeeping; they don't gate dispatch.
- Dependencies stay within one tracker.

### Example

```json
{
  "id": "app-42",
  "type": "feature",
  "title": "Implement OAuth integration",
  "description": "Add OAuth 2.0 for GitHub and Google login, with token refresh and logout.",
  "project_id": "app",
  "assigned_to": "agent-engineering-001",
  "status": "in_progress",
  "priority": 1,
  "tags": ["backend", "auth"],
  "due_date": "2026-12-20T23:59:59Z",
  "blocked_by": ["app-41"],
  "blocks": ["app-43"],
  "context": {"dispatch_count": "3"},
  "created_at": "2026-12-01T08:00:00Z",
  "updated_at": "2026-12-02T09:30:00Z"
}
```

On GitHub this is issue #42: open, labels `loom:in-progress`, `P1`, `backend`, `auth`, and the remaining fields in a hidden `<!-- loom:meta {...} -->` line at the end of the body.

### Type Conventions

| Type | Purpose | Typical Duration |
|------|---------|------------------|
| `feature` | New capability | Hours to days |
| `bugfix` | Issue fix | Minutes to hours |
| `test` | Quality assurance | Minutes to hours |
| `decision` | Approval workflow | Real-time to hours |
| `analysis` | Investigation | Minutes to hours |
| `review` | Code/design review | Minutes to hours |

---

## Provider

An LLM service endpoint. In practice, this is TokenHub -- I delegate all model routing and provider management to it.

### Model Definition

**Database Table**: `providers`  
**Registration**: API or `bootstrap.local`

**Fields**:

| Field | Type | Description |
|-------|------|-------------|
| `id` | string | Unique provider identifier (typically `tokenhub`) |
| `name` | string | Display name |
| `type` | string | Always `openai` (TokenHub speaks OpenAI-compatible API) |
| `endpoint` | string | Base URL for API calls |
| `model` | string | Default model ID |
| `selected_model` | string | Currently active model |
| `status` | string | `pending`, `active`, `healthy`, `error`, `failed` |
| `requires_key` | bool | Whether API key needed |
| `key_id` | string | Reference to encrypted key in keymanager |
| `last_heartbeat_at` | timestamp | Last health check time |
| `last_heartbeat_latency_ms` | int | Response time of last check |
| `last_heartbeat_error` | string | Last error message |
| `created_at` | timestamp | Registration time |
| `updated_at` | timestamp | Last update time |

### Status Workflow

```
┌─────────┐
│pending  │ ──── health_check ───→ ┌────────┐
└─────────┘                        │active  │
                                   └───┬────┘
                                       │ heartbeat_fail
                                       ▼
                                    ┌──────┐
                                    │error │
                                    └──────┘
```

### Health Check

- **Initial**: Performed immediately on registration
- **Periodic**: Every 30 seconds
- **Check**: GET `/v1/models` endpoint
- **Activation**: Automatic when first successful check
- **Agent Resume**: Agents resume automatically when TokenHub becomes active

### Example

```json
{
  "id": "tokenhub",
  "name": "TokenHub",
  "type": "openai",
  "endpoint": "http://localhost:8090/v1",
  "model": "anthropic/claude-sonnet-4-20250514",
  "status": "healthy",
  "requires_key": true,
  "last_heartbeat_at": "2026-02-21T08:30:00Z",
  "last_heartbeat_latency_ms": 45,
  "last_heartbeat_error": "",
  "created_at": "2026-02-21T08:00:00Z",
  "updated_at": "2026-02-21T08:30:00Z"
}
```

---

## Project

A repository, its agents, and the tracker that holds its tasks.

### Model Definition

**Database Table**: `projects`  
**Configuration**: `config.yaml` or UI

**Fields**:

| Field | Type | Description |
|-------|------|-------------|
| `id` | string | Unique identifier |
| `name` | string | Display name |
| `description` | string | Project purpose |
| `git_repo` | string | Git repository URL |
| `branch` | string | Git branch to track |
| `github_repo` | string | `owner/repo`; the GitHub backend's issue tracker |
| `task_backend` | string | Overrides `tasks.backend` for this project |
| `task_backend_options` | map | Overrides `tasks.backends.<name>` options |
| `task_prefix` | string | Task ID prefix (default: project ID) |
| `due_date` | timestamp | Project deadline |
| `is_sticky` | bool | Auto-register on startup |
| `is_perpetual` | bool | Never closes, continuous operation |
| `status` | string | `active`, `archived`, `suspended` |
| `created_at` | timestamp | Creation time |
| `updated_at` | timestamp | Last update time |

### Lifecycle

1. **Creation**: Defined in config.yaml or created via UI
2. **Initialization**: Repository cloned, task backend attached, open tasks read from the tracker
3. **Operation**: Agents assigned, work dispatched
4. **Completion**: When every task is closed (unless perpetual)
5. **Archive**: Marked complete, tasks no longer dispatched

### Example

```yaml
id: loom
name: Loom
description: Agent orchestration and workflow engine
git_repo: https://github.com/jordanhubbard/loom
github_repo: jordanhubbard/loom
branch: main
task_prefix: loom
is_sticky: true
is_perpetual: true
created_at: "2026-01-20T07:00:00Z"
updated_at: "2026-01-20T08:00:00Z"
```

---

## Decision

An escalation request requiring human/agent approval.

### Model Definition

**Database Table**: `decisions`

**Fields**:

| Field | Type | Description |
|-------|------|-------------|
| `id` | string | Unique identifier |
| `project_id` | UUID | Associated project |
| `question` | string | Decision being made |
| `requester_id` | UUID | Agent requesting decision |
| `status` | string | `pending`, `approved`, `denied` |
| `options` | []string | Possible responses |
| `response` | string | Chosen response |
| `responder_id` | UUID | Who made decision |
| `created_at` | timestamp | Request time |
| `responded_at` | timestamp | Response time |

### Workflow

```
Agent Requests Decision
         ↓
Decision Created (status=pending)
         ↓
UI Shows for Approval
         ↓
Human/CEO Approves or Denies
         ↓
Decision Updated (status=approved/denied)
         ↓
Agent Notified via Signal
         ↓
Agent Resumes Work
```

### Example

```json
{
  "id": "decision-001",
  "project_id": "proj-app",
  "question": "Should we proceed with 50K infrastructure investment?",
  "requester_id": "agent-cfo",
  "status": "approved",
  "options": ["approve", "deny", "defer"],
  "response": "approve",
  "responder_id": "agent-ceo",
  "created_at": "2026-01-20T08:00:00Z",
  "responded_at": "2026-01-20T08:05:00Z"
}
```

---

## Persona

Instructions, guidelines, and behavioral rules for agent roles.

### Model Definition

**Location**: `personas/default/<role>/SKILL.md`

**Structure**:

```markdown
# Role Name

## Description
What this role does and its responsibilities.

## Instructions
Detailed behavioral instructions and guidelines.

## Capabilities
- List of capabilities
- What this agent can request
- What decisions it can make

## Constraints
- Limitations and guardrails
- Escalation triggers

```

### Example: CFO Persona

```markdown
# Chief Financial Officer (CFO)

## Description
Responsible for financial oversight, budget approval, and cost management.

## Instructions
- Review all budget requests over $10,000
- Monitor ongoing project costs daily
- Alert CEO of cost overruns > 20%
- Approve or deny capital requests

## Capabilities
- Decision approval (budget, capital)
- Financial queries
- Cost analysis
- Budget forecast

## Constraints
- Cannot approve over $500,000 (needs CEO)
- Must document all decisions
- Escalate financial anomalies
```

---

## Workflow

A Temporal workflow. I run one `ProjectWorkflow` per project, one `TaskWorkflow` per task, a `JobWorkflow` per background job tick, and a `RequestWorkflow` per action proposed from chat, pair, the REPL or `POST /api/v1/work`. They live in Temporal, not in my database. See [The workflow engine](../developer/temporal.md).

### Key Characteristics

- **Durable**: Survives process crashes/restarts
- **Observable**: Full execution history in the Temporal UI
- **Single owner**: Temporal allows one running workflow per ID, so a task has one owner across every Loom instance

---

## Entity Relationships

```
┌─────────┐
│Project  │
└────┬────┘
     │
     ├─── 1 to Many ──→ ┌──────┐
     │                  │Task  │
     │                  └──────┘
     │
     └─── 1 to Many ──→ ┌───────┐
                        │Agent  │
                        └───┬───┘
                            │
                        assigned_to
                            │
                            ▼
                        ┌──────┐
                        │Task  │
                        └──────┘

┌──────────┐
│Provider  │
└────┬─────┘
     │
     │ serves
     │
     ▼
┌──────────────┐
│Agent         │
└──────────────┘
     │
     │ requests
     │
     ▼
┌──────────────┐
│Decision      │
└──────────────┘

```

---

## Activity

**Purpose**: Record of important events across the system for team activity tracking

### Model Definition

```go
type Activity struct {
    ID               string                 `json:"id"`
    EventType        string                 `json:"event_type"`
    Timestamp        time.Time              `json:"timestamp"`
    Source           string                 `json:"source"`
    ActorID          string                 `json:"actor_id,omitempty"`
    ActorType        string                 `json:"actor_type,omitempty"`
    ProjectID        string                 `json:"project_id,omitempty"`
    AgentID          string                 `json:"agent_id,omitempty"`
    BeadID           string                 `json:"bead_id,omitempty"`
    ProviderID       string                 `json:"provider_id,omitempty"`
    Action           string                 `json:"action"`
    ResourceType     string                 `json:"resource_type"`
    ResourceID       string                 `json:"resource_id"`
    ResourceTitle    string                 `json:"resource_title,omitempty"`
    Metadata         map[string]interface{} `json:"metadata,omitempty"`
    AggregationKey   string                 `json:"aggregation_key,omitempty"`
    AggregationCount int                    `json:"aggregation_count"`
    IsAggregated     bool                   `json:"is_aggregated"`
    Visibility       string                 `json:"visibility"`
}
```

### Event Types

Activities are created from these EventBus events:
- `bead.created`, `bead.assigned`, `bead.status_change`, `bead.completed`
- `agent.spawned`, `agent.status_change`, `agent.completed`
- `project.created`, `project.updated`, `project.deleted`
- `provider.registered`, `provider.deleted`, `provider.updated`
- `decision.created`, `decision.resolved`
- `motivation.fired`, `motivation.enabled`, `motivation.disabled`
- `workflow.started`, `workflow.completed`, `workflow.failed`

### Aggregation

Activities with the same `aggregation_key` within a 5-minute window are grouped:
- Aggregation key format: `{event_type}.{date-hour}.{project_id}.{actor_id}`
- `aggregation_count` tracks number of similar events
- Example: 5 task creations → 1 activity with `aggregation_count: 5`

### Visibility

- `project`: Visible only to users with `projects:read` permission on the project
- `global`: Visible to all users (provider events, system events)

### Example

```json
{
  "id": "act-abc123",
  "event_type": "bead.created",
  "timestamp": "2026-01-31T10:30:00Z",
  "action": "created",
  "resource_type": "bead",
  "resource_id": "bead-xyz",
  "resource_title": "Fix login bug",
  "project_id": "proj-1",
  "actor_id": "agent-123",
  "aggregation_count": 5,
  "is_aggregated": true,
  "visibility": "project"
}
```

---

## Notification

**Purpose**: User-specific alerts for important events requiring attention

### Model Definition

```go
type Notification struct {
    ID         string                 `json:"id"`
    UserID     string                 `json:"user_id"`
    ActivityID string                 `json:"activity_id,omitempty"`
    EventType  string                 `json:"event_type"`
    Title      string                 `json:"title"`
    Message    string                 `json:"message"`
    Link       string                 `json:"link,omitempty"`
    Status     string                 `json:"status"`
    Priority   string                 `json:"priority"`
    Metadata   map[string]interface{} `json:"metadata,omitempty"`
    CreatedAt  time.Time              `json:"created_at"`
    ReadAt     *time.Time             `json:"read_at,omitempty"`
    ArchivedAt *time.Time             `json:"archived_at,omitempty"`
}
```

### Status Values

- `unread`: Notification not yet seen by user
- `read`: User has viewed the notification
- `archived`: User has archived the notification

### Priority Levels

- `low`: Informational, non-urgent
- `normal`: Standard priority (default)
- `high`: Important, requires timely attention
- `critical`: Urgent, requires immediate action

### Notification Rules

Users receive notifications for:
1. **Direct Assignment**: Task or decision assigned to them
2. **Critical Priority**: P0 tasks created
3. **Decision Required**: Decision requires their input
4. **System Alerts**: Provider failures, workflow errors

### Preferences

Users can configure:
- `enable_in_app`: Enable/disable in-app notifications
- `subscribed_events`: List of event types (empty = all)
- `min_priority`: Minimum priority threshold
- `quiet_hours_start/end`: Suppress notifications during hours (HH:MM format)
- `digest_mode`: Delivery mode (realtime, hourly, daily)
- `project_filters`: Only notify for specific projects

### Example

```json
{
  "id": "notif-123",
  "user_id": "user-admin",
  "activity_id": "act-abc123",
  "event_type": "bead.assigned",
  "title": "Bead Assigned to You",
  "message": "You've been assigned to bead: Fix login bug",
  "link": "/beads/bead-xyz",
  "status": "unread",
  "priority": "high",
  "created_at": "2026-01-31T10:30:00Z"
}
```

---

## Data Persistence

All entities are persisted to:

1. **PostgreSQL**
   - Agents, providers, projects, decisions, activity

3. **Temporal**
   - Workflow state and history for every task, project and background job

2. **The project's task tracker** (GitHub Issues by default)
   - The only store for tasks, shared by every Loom instance
   - I cache open tasks in memory for `tasks.cache_ttl` (default 30s); the cache is disposable

## Entity Lifecycle Summary

| Entity | Created | Modified | Deleted | Persisted |
|--------|---------|----------|---------|-----------|
| Agent | On project assignment | Status changes | On project delete | Database |
| Task | Agents, API, `loomctl task create` | Status/assignment changes | Closed, not deleted | Task tracker |
| Provider | UI/API/config | Health status | UI/API | Database |
| Project | config.yaml/UI | Config changes | UI | Database |
| Decision | Agent escalation | Response | Auto-cleanup | Database |
| Persona | File creation | Content edit | File delete | File + Database |
| Workflow | Engine (task ready, Schedule tick, request) | Each activity | Workflow ends | Temporal |
| Activity | On important events | Aggregation updates | Retention policy | Database |
| Notification | Rule evaluation | Read status | User archive | Database |
