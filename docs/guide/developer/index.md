# Developer Guide

This guide is for developers who want to understand Loom's internals, contribute code, or extend the platform.

## Architecture

Loom is a Go monorepo with a microservices runtime architecture:

```
cmd/
├── loom/                  # Control plane binary
├── loom-project-agent/    # Per-project workspace server
├── connectors-service/    # Connectors gRPC service
└── loomctl/              # CLI tool

internal/
├── api/                   # HTTP API handlers
├── loom/                  # Core application logic
├── engine/                # Temporal workflows, activities and schedules
├── tasks/                 # Virtual task layer and backends (github)
├── projectagent/          # Workspace server handlers (/exec, /files, /git)
├── connectors/            # Connector service + gRPC
├── telemetry/             # OpenTelemetry instrumentation
├── messagebus/            # NATS JetStream event transport
└── ...

pkg/
├── models/                # Shared data models
├── connectors/            # Connector interfaces
├── config/                # Configuration loading
└── messages/              # Message bus protocols
```

## Key Concepts

- **Control Plane** (`cmd/loom`) -- Serves the API and runs the Temporal worker that executes every task and background job
- **Workspace server** (`cmd/loom-project-agent`) -- One container per project holding its checkout; agent actions call its `/exec`, `/files/*` and `/git/*` endpoints
- **Connectors Service** (`cmd/connectors-service`) -- Manages external service integrations via gRPC
- **Tasks** (`internal/tasks`) -- Virtual tasks in a central tracker; GitHub Issues by default
- **Engine** (`internal/engine`) -- One Temporal `ProjectWorkflow` per project and one `TaskWorkflow` per task; Schedules run the background jobs
- **Message Bus** -- NATS with JetStream for events

## Sections

- [Architecture](architecture.md) -- System design and data flow
- [Microservices](microservices.md) -- Service boundaries and communication
- [Task Backends](task-backends.md) -- The task interface, the GitHub backend, and writing your own
- [API Reference](api.md) -- REST API endpoints
- [Agent Actions](agent-actions.md) -- The agent action loop and available actions
- [Autonomous Bug Fixing](auto-bug-fix.md) -- End-to-end autonomous bug fix pipeline
- [Workflow Engine](temporal.md) -- How I run tasks and background jobs on Temporal
- [Connectors](connectors.md) -- Connector framework and gRPC service
- [Plugins](plugins.md) -- Plugin development
- [Hot Reload](hot-reload.md) -- Development hot-reload support
- [Contributing](contributing.md) -- How to contribute
