# Loom Documentation

> *"From a single thread of an idea, we weave complete software."*

**Loom** is an autonomous AI agent orchestration platform that coordinates multiple specialized AI agents to build, maintain, and operate software projects.

## What Can Loom Do?

- **Orchestrate AI agents** with specialized roles (PM, Engineer, QA, DevOps, Designer, Code Reviewer)
- **Schedule tasks** with owners, deadlines, priorities and dependencies, kept in a central tracker every Loom instance shares (GitHub Issues by default)
- **Autonomously fix bugs** from detection through investigation, fix, verification, and PR creation
- **Ship with single-owner workflows**: the agent that picks up a task lands it, ordered by deadline
- **Bootstrap entire projects** from a short description: one kickoff task, one owner, PRD to first working slice
- **Monitor everything** with Prometheus metrics, Jaeger tracing, and Loki logging

## Quick Navigation

| I want to... | Go to... |
|---|---|
| Get Loom running in 10 minutes | [Quick Start](getting-started/quickstart.md) |
| Learn how to use the web UI | [User Guide](guide/user/index.md) |
| Configure and deploy Loom | [Administrator Guide](guide/admin/index.md) |
| Understand the architecture or contribute | [Developer Guide](guide/developer/index.md) |
| Look up API endpoints or config options | [Reference](guide/reference/entities.md) |
| Plug in a different task tracker | [Task Backends](guide/developer/task-backends.md) |

## Architecture at a Glance

```mermaid
flowchart LR
    UI[Web UI] --> API[Control Plane API]
    API --> TS[Task Service]
    TS --> GH[(Task tracker:<br/>GitHub Issues)]
    API --> TE[Task Executor]
    TE --> TS
    TE --> A1[Agent]
    TE --> A2[Agent]
    TE --> A3[Agent]
    API --> PG[(PostgreSQL)]
    API --> CS[Connectors Service]
    CS --> P[Prometheus]
    CS --> J[Jaeger]
    CS --> G[Grafana]
```

## Project Status

Loom is self-maintaining — it uses its own agent pipeline to fix bugs, review code, and ship improvements. All five microservices architecture phases are complete.
