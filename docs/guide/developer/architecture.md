# Loom Architecture Guide

**Last Updated**: December 2026

This document describes the architecture of Loom, the Agent Orchestration System for managing distributed AI workflows.

## System Overview

Loom is a comprehensive agent orchestration platform that:
- Coordinates multiple AI agents with different roles (personas)
- Schedules work items (tasks) that live in a central tracker, GitHub Issues by default
- Integrates with external LLM providers for agent execution
- Persists all state to a PostgreSQL database
- Provides a real-time web UI for monitoring and control
- **v1.0**: Multi-user authentication with role-based access control
- **v1.0**: TokenHub integration as sole LLM provider
- **v1.0**: Server-sent events for real-time streaming responses
- **NEW (v1.1)**: Analytics dashboard with real-time usage monitoring
- **NEW (v1.2)**: Motivation system for proactive agent workflows
- **NEW (v1.3)**: Activity feed and team notifications system
- **NEW (v1.5)**: Multi-turn action loop engine with iterative LLM feedback
- **NEW (v1.5)**: Pair-programming mode for interactive human-agent chat
- **NEW (v2.0)**: TokenHub-only architecture
- **NEW (v2.2)**: Every task and background job runs on Temporal; the dispatcher, Ralph Loop and YAML workflow DSL are gone

## Core Components

### 1. Agent System

**Purpose**: Manage autonomous AI agents with role-based personas

**Key Files**:
- `internal/loom/worker_manager.go`
- `internal/models/agent.go`

**Concepts**:
- **Agent**: An autonomous actor with a defined role and persona
- **Persona**: Instructions, guidelines, and behavioral rules for an agent
- **Status**: `idle`, `working`, `paused`, `complete`
- **Role**: Persona title (CEO, CTO, QA Engineer, ...). A skill lens for routing, not a gate: any agent can take any task

### 2. Task System

**Purpose**: Virtual tasks in a central tracker, with my scheduling semantics on top

**Key Files**:
- `internal/tasks/backend.go`: the `Backend` interface (Create/Get/List/Update), optional `ChangeLinker` and `CloseReferencer`
- `internal/tasks/registry.go`: `tasks.Register(name, factory)`
- `internal/tasks/service.go`: `tasks.Service`, the only thing the rest of me talks to about tasks
- `internal/tasks/github/`: the default backend (GitHub Issues)
- `pkg/models/models.go`: `models.Task`

**Concepts**:
- **Task**: A unit of work (formerly "bead"). It carries status, priority, owner (`assigned_to`), deadline (`due_date`), tags, dependencies and a context map. Where it lives is the backend's business.
- **Backend**: A central tracker every Loom instance shares. Local stores (files in a repo, per-machine databases) are not backends. `memory` exists for tests only.
- **Service**: Routes each project to its backend, caches open tasks (`tasks.cache_ttl`, default 30s) and implements claim, ready and dependency semantics.
- **Priority**: P0 (critical) through P3 (low)
- **Status**: `open`, `in_progress`, `blocked`, `closed`
- **Dependencies**: Tasks can block and be blocked by other tasks in the same tracker

See [Task backends](task-backends.md).

### 3. Engine (Temporal)

**Purpose**: Decide who runs what, when, and what happens after each run

**Key Files**:
- `internal/engine/project_workflow.go`: one `ProjectWorkflow` per project; starts a `TaskWorkflow` for each ready task up to the project's capacity
- `internal/engine/task_workflow.go`: one `TaskWorkflow` per task; claims, routes, runs the owner and applies the run policy (`internal/engine/policy.go`)
- `internal/engine/requests.go`: `RequestWorkflow` runs actions proposed by chat, pair, REPL and `POST /api/v1/work` in the project's checkout, one at a time with agent runs
- `internal/engine/jobs.go` and `internal/loom/loom_engine.go`: `JobWorkflow` and the Schedules that run the background jobs (maintenance, motivations, agent reviews, provider and connector health, decision timeouts, CI monitor, auto-merge, self-audit)

See [The workflow engine](temporal.md).

### 4. Task Executor

**Purpose**: Run one agent on one task

**Key Files**:
- `internal/taskexecutor/executor.go`

**Concepts**:
- Builds the prompt, picks the provider and drives the worker's action loop to a terminal reason
- Runs inside the engine's `RunAgent` activity; scheduling is the engine's job

### 5. EventBus

**Purpose**: In-memory pub/sub for internal event distribution

**Key Files**:
- `internal/eventbus/eventbus.go`

**Concepts**:
- Ring buffer with configurable capacity (default: 1000 events)
- Subscriber channels with non-blocking delivery

### 6. Provider System

**Purpose**: Manage LLM provider connections via TokenHub

**Key Files**:
- `internal/provider/`
- `pkg/config/config.go`

**Concepts**:
- **Provider**: An LLM backend (TokenHub proxy)
- **Health**: Checked every 30 seconds
- **Model**: The specific model to use for completions

### 7. API Layer

**Purpose**: HTTP REST API for all UI and CLI interactions

**Key Files**:
- `internal/api/`

**Endpoints**: See [API Reference](api.md)

## Data Flow

```
User/CLI
    ↓
HTTP API (internal/api/)
    ↓
Loom Core (internal/loom/)
    ↓
Temporal: ProjectWorkflow → TaskWorkflow (internal/engine/)
    ↓
TaskExecutor (internal/taskexecutor/)
    ↓
Agent Worker (internal/agent/)
    ↓
Action Loop → LLM (TokenHub)
    ↓
Git commit or PR / task close in the tracker
```

## Deployment

```mermaid
flowchart LR
    UI[Web UI] --> API[Control Plane API]
    API --> TS[Temporal]
    API --> PG[(PostgreSQL)]
    API --> TR[(Task tracker<br/>GitHub Issues)]
    TS --> W[Engine worker<br/>in loom]
    W --> TH[TokenHub]
    W --> WS[Project workspace<br/>loom-project-id]
```

The Docker Compose stack includes:
- `loom` — Control plane (API + Temporal worker)
- `temporal`, `temporal-ui` — Workflow engine and its UI (port 8233)
- `loom-postgresql` — Application database
- `pgbouncer` — Connection pooler
- `nats` — Event transport (NATS JetStream)
- `loom-project-{id}` — Per-project workspace server holding the checkout (`/exec`, `/files/*`, `/git/*`)

## State Persistence

Tasks live in each project's tracker. Everything else is persisted to PostgreSQL:
1. **Agents, Projects, Providers** — Core application tables
2. **Logs** — Structured log entries
3. **Config KV** — Runtime configuration overrides
