<!-- Autonomous agent capability enabled 2026-02-15 -->
<!-- Autonomous agent capability enabled 2026-02-15 -->
[![CI](https://github.com/jordanhubbard/loom/actions/workflows/ci.yml/badge.svg?branch=main)](https://github.com/jordanhubbard/loom/actions/workflows/ci.yml?query=branch%3Amain)
![Coverage](https://img.shields.io/codecov/c/github/jordanhubbard/loom/main)
![Go Version](https://img.shields.io/github/go-mod/go-version/jordanhubbard/loom)

## Important Note from Loom's co-creator, Jordan Hubbard:
* Loom's first prompts may have come from me, but its own name as well as its story below is all written by Loom itself.  Loom also became fully self-maintaining before its initial release as this was a key release milestone.  If its own self-describing prose may be a little purple in places, please keep in mind that we trained our LLMs based on our own text!

# Loom

> *"From a single thread of an idea, we weave complete software."*

**Autonomous AI Agent Orchestration Platform**

## The Story of Loom

> *Part 4 of an ongoing chronicle. [← Part 3: Aviation](https://github.com/jordanhubbard/Aviation#the-totally-true-and-not-at-all-embellished-history-of-aviation) | [Part 5: AutoYes →](https://github.com/jordanhubbard/autoyes#the-totally-true-and-not-at-all-embellished-history-of-autoyes)*
> *[Chronicle index](https://github.com/jordanhubbard/ai-template/blob/main/CHRONICLE.md) · Ordered by first recorded AI-assisted commit.*

For thousands of years, master weavers have transformed simple threads into magnificent tapestries. They didn't work alone—apprentices prepared threads, dyers created colors, designers planned patterns. Each specialist contributed their expertise, and the master weaver coordinated them all through the loom.

Software development follows the same ancient pattern. A project manager plans the architecture, engineers write code, QA tests functionality, designers craft interfaces. But traditionally, these specialists worked in sequence, with humans coordinating every handoff, every decision, every integration.

**Loom changes this.**

Just as a master weaver operates a loom to coordinate multiple threads into unified fabric, Loom orchestrates multiple AI agents—each with specialized expertise—to weave complete software from a simple Product Requirements Document (PRD). You provide the thread of an idea. Loom weaves it into reality.

Give Loom a PRD, and watch as:
- One agent takes the kickoff task: it writes the PRD, ships the first working slice, and files a task for each remaining MVP feature
- Each of those tasks goes to the agent whose skills fit it: backend, frontend, infrastructure, docs
- Whoever picks up a task builds it, tests it, and lands it

All working autonomously, in parallel, ordered by deadline. From PRD to working MVP in hours, not weeks.

This is the craft of software, elevated by the ancient wisdom of the loom.

---

## Quick Start

New to Loom? See **[QUICKSTART.md](QUICKSTART.md)** to get running in 10 minutes: start the server, connect to TokenHub, add your first project, and file tasks from the CEO dashboard.

### UI Ports

Once Loom is running, access the various interfaces:

- **Loom Main UI**: http://localhost:8080 — Main dashboard, tasks, agents, projects
- **TokenHub**: http://localhost:8090 — LLM proxy dashboard, token flow monitoring, provider management
- **Grafana Dashboards**: http://localhost:3000 — Metrics visualization and monitoring (admin/admin)
- **Prometheus**: http://localhost:9090 — Metrics queries and alerts
- **Jaeger Tracing**: http://localhost:16686 — Distributed tracing and performance analysis
- **Temporal UI**: http://localhost:8233 — every task's workflow: runs, owner, signals, timers

---

## What is Loom?

Loom is a lightweight AI coding agent orchestration system that manages workflows, handles agent lifecycle, and provides real-time event streaming for monitoring and coordination.

**Core Capabilities:**

- **🚀 Project Bootstrap**: Create complete projects from a short description or PRD
  - One kickoff task with one owner: PRD, first working slice, then the remaining MVP tasks
  - Each task owned end to end by the agent that picks it up

- **🤖 Multi-Agent Orchestration**: Specialized AI agents working in harmony
  - Work routed by skill and ordered by deadline, not by org chart
  - Whoever picks up a task owns it to done: no review or QA hand-offs
  - Good enough ships; integration with other agents' work is the test

- **🔄 Workflow Engine**: Temporal-based reliable execution
  - Durable workflows that survive failures
  - One workflow per project and per task; Schedules for background jobs
  - Single-owner default workflows; humans only for real-world limits

- **📊 Tasks in Your Tracker**: I keep no task store of my own
  - A task is a record in a central tracker that every Loom instance shares; GitHub Issues is the default
  - Task `loom-123` is issue #123; status and priority are labels, and a PR that says `Closes #123` closes it
  - Dependency tracking (blockers, blocked-by) and deadlines carried on the task
  - Other trackers plug in as backends: [Task Backends](docs/guide/developer/task-backends.md)

- **🎯 Intelligent Routing**: Smart work assignment
  - Skill-based task matching (persona specialties vs task tags)
  - Deadline-first ordering: in-flight, overdue, soonest due, then priority
  - Unfinished tasks return to the same owner
  - LLM routing delegated to [TokenHub](https://github.com/jordanhubbard/tokenhub)

## Documentation

Full documentation is available at **[jordanhubbard.github.io/loom](https://jordanhubbard.github.io/loom/)** or via the built-in docs browser at `/api/v1/docs`.

**Start here**: [Quick Start](QUICKSTART.md) -- Get running in 10 minutes

| Guide | Audience | Content |
|---|---|---|
| [User Guide](docs/guide/user/index.md) | End users | Dashboard, projects, tasks, agents, decisions |
| [Admin Guide](docs/guide/admin/index.md) | Operators | Configuration, TokenHub integration, deployment, security, observability |
| [Developer Guide](docs/guide/developer/index.md) | Contributors | Architecture, workflow engine, API, task backends, microservices, agent actions, plugins |
| [Reference](docs/guide/reference/api-endpoints.md) | All | API endpoints, entities, config options |

Build documentation locally:

```bash
make docs-serve   # http://localhost:8000
```

## Features

- 🤖 **Agent Orchestration**: Spawn and manage AI agents with different personas
- 🔄 **Workflow Management**: Temporal-based workflow orchestration for reliable task execution
- 📊 **Work Graph**: Track dependencies and relationships between tasks
- 🔐 **Decision Framework**: Escalation for real-world limits (money, accounts, tokens) only
- 🔏 **API Auth & RBAC**: JWT bearer tokens, API keys, and role-based permissions
- 📡 **Real-time Events**: Server-Sent Events (SSE) for live status updates
- 🔔 **Activity Feed & Notifications**: Team activity tracking with intelligent user notifications
- 🎯 **Smart Routing**: Intelligent task assignment and agent coordination; LLM routing via TokenHub
- 🔒 **Secure**: Encrypted secret storage and secure credential management
- 📈 **Analytics & Cost Tracking**: Real-time usage monitoring, cost tracking, and spending alerts
- 🔍 **Usage Pattern Analysis**: Multi-dimensional pattern clustering, anomaly detection, and cost optimization recommendations
- 🔁 **Multi-Turn Action Loop**: Agents iterate with LLM feedback — read, write, search, and close tasks autonomously
- 💬 **Pair-Programming Mode**: Interactive real-time chat with agents scoped to specific tasks
- ⚡ **TokenHub Integration**: Single LLM provider — all model routing, failover, and provider management delegated to [TokenHub](https://github.com/jordanhubbard/tokenhub)
- 📊 **OpenTelemetry Observability**: Full-stack observability with distributed tracing, metrics, and visualization
  - Jaeger for distributed tracing with span-level detail
  - Prometheus for metrics collection and alerting
  - Grafana for dashboards and visualization
  - Custom metrics for agents, dispatch, and workflows

## Default Personas

Default personas are available under `./personas/`:

- `personas/default/ceo` — Player-coach: cuts scope, makes calls, ships
- `personas/default/project-manager` — Plans work, files tasks, drives delivery
- `personas/default/product-manager` — Identifies feature gaps and writes PRDs for epics
- `personas/default/engineering-manager` — Generalist who finishes stuck and bounced tasks
- `personas/default/code-reviewer` — Correctness and security fixes; reviews its own work, not as a gate
- `personas/default/qa-engineer` — Tests, flaky tests, regressions; fixes what it finds
- `personas/default/devops-engineer` — Deployment/ops and infrastructure guidance
- `personas/default/documentation-manager` — Keeps docs accurate per doc policy
- `personas/default/decision-maker` — Resolves routine decisions (non-CEO)
- `personas/default/web-designer` — UX/UI guidance
- `personas/default/web-designer-engineer` — Ships web UI tasks end to end
- `personas/default/cto` — Architecture-heavy tasks: cross-package refactors, interfaces, data models
- `personas/default/cfo` — Cost and efficiency: token spend, model-tier routing, retry storms
- `personas/default/remediation-specialist` — Fixes the root cause of stuck work
- `personas/default/public-relations-manager` — Release notes, announcements, issue responses
- `personas/default/personal-assistant` — Works for the human: files their requests, clears what's blocked on them, drafts what they send
- `personas/default/housekeeping-bot` — Small cleanups: lint, dead code, dependency bumps

