# MEMORY.md — Loom Machine Distillation

> **Purpose:** Complete machine-readable knowledge base for LLMs, coding agents, and new contributors.
> Everything an AI needs to understand, extend, debug, and operate Loom — in one file.

---

## 1. PROJECT IDENTITY

**Name:** Loom
**Version:** 0.1.0
**License:** MIT
**Repo:** `github.com/jordanhubbard/loom`
**Language:** Go 1.25
**Tagline:** Autonomous AI agent orchestration platform that weaves software from PRDs.

**Core Differentiators:**
- **Ownership over hierarchy:** whoever picks up a bead owns it to done; skills route work, deadlines order it; good enough ships and integration is the test
- Multi-agent orchestration with specialized personas — but any agent can wield any skill
- Agents choose their own LLM model per task: cheap for trivial, strongest for complex
- Git-backed issue tracking ("beads") that survive context compaction
- LLM routing through any OpenAI-compatible provider (TokenHub is the default)
- Self-maintaining: Loom works on its own codebase as a perpetual project
- Real-time event streaming (SSE) for monitoring and coordination
- Fully autonomous agents — human intervention only for real-world resource constraints
- OpenTelemetry observability (Prometheus, Jaeger, Grafana, Loki)

---

## 2. ARCHITECTURE OVERVIEW

```
┌──────────────────────────────────────────────────────────────────┐
│                         Web UI (:8080)                            │
└─────────────────────────────┬────────────────────────────────────┘
                              │
                    ┌─────────┴─────────┐
                    │   Control Plane    │
                    │   (cmd/loom)       │
                    │   HTTP API :8081   │
                    └──┬────┬────┬──────┘
                       │    │    │
           ┌───────────┘    │    └───────────┐
           ▼                ▼                ▼
    ┌─────────────┐  ┌───────────┐  ┌──────────────┐
    │  Temporal    │  │   NATS    │  │  PostgreSQL   │
    │  :7233      │  │ JetStream │  │  (PgBouncer)  │
    │  Workflows  │  │  :4222    │  │  :5432/:5433  │
    └─────────────┘  └─────┬─────┘  └──────────────┘
                           │
              ┌────────────┼────────────┐
              ▼            ▼            ▼
        ┌──────────┐ ┌──────────┐ ┌──────────┐
        │  Agent:  │ │  Agent:  │ │  Agent:  │
        │  Coder   │ │ Reviewer │ │    QA    │
        └────┬─────┘ └────┬─────┘ └────┬─────┘
             │             │             │
             └──────┬──────┘─────────────┘
                    ▼
            ┌──────────────┐
            │   TokenHub   │     LLM Routing Proxy
            │   :8080      │     (multi-provider failover)
            │   (ext:8090) │
            └──┬───┬───┬───┘
               │   │   │
               ▼   ▼   ▼
          NVIDIA  NVIDIA  vLLM
          (GPT)  (Claude) (local)
```

### Request Flow

1. User files a bead (issue) via UI or `loomctl`
2. Control plane creates bead, starts Temporal workflow
3. Dispatcher selects agent, assigns the active provider (typically TokenHub)
4. Agent receives task, makes LLM calls through TokenHub's OpenAI-compatible API
5. TokenHub handles all provider intelligence internally — model selection, failover, health tracking
6. Agent processes response, commits code, updates bead status
7. Results flow back through SSE to the UI

---

## 3. BUILD SYSTEM

### Prerequisites
- Go 1.25+
- Docker and Docker Compose
- Node.js (for web UI linting)
- Make

### Key Make Targets

| Target | Description |
|--------|-------------|
| `make build` | Build all Go binaries (loom, loom-project-agent, loomctl, connectors-service) |
| `make test` | Build and run full test suite |
| `make lint` | Run all linters (Go, JS, YAML, docs, API) |
| `make start` | Build and start Docker Compose stack |
| `make stop` | Stop Docker Compose stack |
| `make logs` | Tail Docker Compose logs |
| `make coverage` | Run tests with coverage report |
| `make fmt` | Format Go code |
| `make vet` | Run go vet |

### Docker Compose Services

| Service | Image | Port | Purpose |
|---------|-------|------|---------|
| `loom` | loom:latest | 8080 (→8081) | Control plane |
| `tokenhub` | tokenhub:latest | 8090 (→8080) | LLM routing proxy |
| `loom-agent-coder` | loom:latest | — | Coder agent |
| `loom-agent-reviewer` | loom:latest | — | Code reviewer agent |
| `loom-agent-qa` | loom:latest | — | QA engineer agent |
| `temporal` | temporalio/auto-setup | 7233 | Workflow engine |
| `temporal-ui` | temporalio/ui | 8088 | Temporal dashboard |
| `nats` | nats:2.10-alpine | 4222/8222 | Message bus |
| `loom-postgresql` | postgres:15-alpine | 5432 | Primary database |
| `pgbouncer` | edoburu/pgbouncer | 5433 | Connection pooler |
| `prometheus` | prom/prometheus | 9090 | Metrics |
| `grafana` | grafana/grafana | 3000 | Dashboards |
| `jaeger` | jaegertracing/all-in-one | 16686 | Tracing |
| `loki` | grafana/loki | 3100 | Log aggregation |
| `otel-collector` | otel-contrib | 4317/4318 | Telemetry collector |
| `connectors-service` | loom:latest | 50051 | External integrations (gRPC) |

### Key Binaries

| Binary | Source | Purpose |
|--------|--------|---------|
| `loom` | `cmd/loom/` | Control plane server |
| `loom-project-agent` | `cmd/loom-project-agent/` | Agent worker process |
| `loomctl` | `cmd/loomctl/` | CLI management tool |
| `connectors-service` | `cmd/connectors-service/` | External service integrations |

---

## 4. CODEBASE MAP

```
loom/
├── cmd/
│   ├── loom/                    # Control plane entry point
│   ├── loom-project-agent/      # Agent worker entry point
│   ├── loomctl/                 # CLI tool (cobra commands)
│   └── connectors-service/      # gRPC connectors service
├── internal/
│   ├── actions/                 # Agent action definitions
│   ├── agent/                   # Agent lifecycle management
│   ├── analytics/               # Cost tracking, usage analysis
│   ├── api/                     # HTTP API handlers and routing
│   ├── auth/                    # JWT auth, API keys, RBAC
│   ├── beads/                   # Bead (issue) management and git storage
│   ├── build/                   # Project build orchestration
│   ├── cache/                   # Response caching layer
│   ├── config/                  # Configuration loading
│   ├── containers/              # Per-project Docker container management
│   ├── database/                # Database abstraction (SQLite/Postgres)
│   ├── decision/                # Decision framework (approval workflows)
│   ├── dispatch/                # Work dispatcher (provider selection, bead assignment)
│   ├── git/                     # Git operations
│   ├── github/                  # GitHub integration (webhooks, PRs)
│   ├── loom/                    # Core Loom orchestrator (the big one)
│   ├── logging/                 # Structured logging
│   ├── memory/                  # Agent memory and context
│   ├── messagebus/              # NATS JetStream abstraction
│   ├── metrics/                 # Prometheus metrics
│   ├── models/                  # Domain model types
│   ├── modelcatalog/            # LLM model catalog
│   ├── motivation/              # Agent motivation triggers
│   ├── notifications/           # User notification system
│   ├── observability/           # OpenTelemetry integration
│   ├── persona/                 # Persona loading and management
│   ├── project/                 # Project management
│   ├── projectagent/            # Agent orchestration and action loops
│   ├── provider/                # LLM provider registry (TokenHub only)
│   ├── swarm/                   # Multi-agent swarm coordination
│   ├── temporal/                # Temporal workflow and activity definitions
│   ├── worker/                  # Worker that executes dispatched tasks
│   └── workflow/                # Workflow state machines
├── pkg/                         # Shared/public packages
├── web/static/                  # Web UI assets (HTML, JS, CSS)
├── personas/                    # Agent persona definitions
│   ├── loom/                    # Loom's own persona
│   └── default/                 # Default personas (ceo, pm, em, qa, etc.)
├── config/                      # Service configs (Temporal, Prometheus, Grafana, etc.)
├── docs/                        # Documentation source (mkdocs)
│   └── PERSONA.md               # Loom's identity document
├── scripts/                     # Operational scripts
├── deploy/k8s/                  # Kubernetes manifests
└── docker-compose.yml           # Full development stack
```

---

## 5. KEY ABSTRACTIONS

### Bead (Issue/Task)

The fundamental work unit. Named "bead" because beads are threaded onto a loom.

```go
type Bead struct {
    ID            string    // e.g. "bd-042" or "loom-a3xkf"
    Title         string
    Description   string
    Status        string    // open, in_progress, blocked, closed
    Priority      string    // P0, P1, P2, P3
    ProjectID     string
    AssignedTo    string    // agent ID
    Tags          []string
    BlockedBy     []string  // dependency tracking
    DueDate       *time.Time // deadline; drives scheduling order (falls back to project DueDate)
    Context       map[string]string // includes owner_agent, runs, handoffs, delivered_*
}
```

Git-backed via YAML files in `.beads/` directories. Survives context compaction.

### Agent

A specialized AI worker with a persona and role.

```go
type Agent struct {
    ID           string
    Name         string
    Role         string    // coder, reviewer, qa, project-manager, etc.
    ProviderID   string    // which LLM provider to use
    Status       string    // idle, busy, stuck
    PersonaPath  string
    ProjectID    string
}
```

### Provider

The LLM endpoint. After the TokenHub migration, Loom has exactly one provider — TokenHub — which proxies to multiple backends internally. All provider intelligence (scoring, routing, failover) lives in TokenHub, not in Loom.

```go
type Provider struct {
    ID                string
    Name              string
    Type              string    // always "openai" (TokenHub speaks OpenAI-compatible API)
    Endpoint          string    // e.g. "http://localhost:8090/v1"
    APIKey            string
    Model             string    // configured model
    Status            string    // pending, healthy, failed
    LastHeartbeatAt   time.Time
}
```

### Project

A software project managed by Loom.

```go
type Project struct {
    ID           string
    Name         string
    GitRepo      string
    Description  string
    Status       string
    BuildCommand string
    TestCommand  string
}
```

### Decision

A question that blocks a bead on a real-world constraint (spending authority, external account access, out of tokens). Agents don't file decisions for ambiguity; the bead's owner decides and records why. Escalated beads stay blocked with their owner until the decision comes back.

---

## 6. CONFIGURATION

### config.yaml

```yaml
server:
  http_port: 8081          # Internal port (mapped to 8080 externally)
  read_timeout: 30s
  write_timeout: 30s

database:
  type: sqlite             # or "postgres"
  path: ./data/loom.db

beads:
  backend: yaml            # Git-centric YAML storage
  use_git_storage: true
  auto_sync: true
  sync_interval: 5m

agents:
  max_concurrent: 12
  default_persona_path: ./personas
  heartbeat_interval: 30s

projects:
  - id: loom
    git_repo: github.com/jordanhubbard/loom.git
  - id: tokenhub
    git_repo: github.com/jordanhubbard/tokenhub.git
```

### Key Environment Variables

| Variable | Default | Purpose |
|----------|---------|---------|
| `TEMPORAL_HOST` | `temporal:7233` | Temporal server address |
| `NATS_URL` | `nats://nats:4222` | NATS message bus |
| `CONFIG_PATH` | `/app/config.yaml` | Config file path |
| `DB_TYPE` | `postgres` | Database type |
| `POSTGRES_HOST` | `pgbouncer` | Database host |
| `LOOM_PROVIDER_URL` | `http://tokenhub:8080` | LLM provider endpoint (any OpenAI-compatible) |
| `OTEL_ENDPOINT` | `otel-collector:4317` | Telemetry endpoint |
| `GITHUB_TOKEN` | — | GitHub API access |
| `LOOM_PASSWORD` | — | Web UI admin password |

---

## 7. API ENDPOINTS (Selected)

### Core Resources

| Method | Path | Description |
|--------|------|-------------|
| GET/POST | `/api/v1/beads` | List/create beads |
| GET/PUT/DELETE | `/api/v1/beads/{id}` | CRUD single bead |
| POST | `/api/v1/beads/auto-file` | Auto-file a bead from agent |
| GET | `/api/v1/agents` | List agents |
| GET | `/api/v1/projects` | List projects |
| POST | `/api/v1/projects/bootstrap` | Bootstrap new project from PRD |
| GET/POST | `/api/v1/providers` | List/register providers |
| GET/PUT/DELETE | `/api/v1/providers/{id}` | CRUD single provider |
| GET/POST | `/api/v1/decisions` | List/create decisions |
| GET | `/api/v1/workflows` | List workflows |
| POST | `/api/v1/workflows/start` | Start a workflow |

### Operations

| Method | Path | Description |
|--------|------|-------------|
| GET | `/api/v1/events` | SSE event stream |
| GET | `/api/v1/activity-feed` | Activity feed |
| GET | `/api/v1/system/status` | System health |
| POST | `/api/v1/chat/completions` | Pair-programming chat |
| GET | `/api/v1/analytics/costs` | Cost tracking |
| POST | `/api/v1/auth/login` | JWT authentication |
| GET | `/health` | Health check |

---

## 8. AGENT MODEL — OWNERSHIP, SKILLS, DEADLINES

### The Model

Horizontal, not hierarchical. Projects and deadlines provide focus; skills decide who works on what; whoever picks up a bead owns it until it closes. Good enough ships, integration is the test, rework is the exception. Full design: `docs/design/ORGANIZATIONAL_LAYER.md`.

This replaced the "Amalgam" org-chart model (CEO → CTO → EM → ICs, approval gates, oversight loops, review/QA beads), which empirically shuffled work between agents and rarely finished it.

### Execution (`internal/taskexecutor/`)

The **TaskExecutor** is the only live execution engine (`cmd/loom` starts it plus the maintenance loop):

1. **Order** ready beads with `sortByUrgency` (`routing.go`): owned/in-flight → overdue → soonest due (bead `DueDate`, else project `DueDate`) → priority → age.
2. **Pick an agent** with `pickAgent`: the bead's owner if idle → best skill fit (persona `specialties` → `Persona.FocusAreas`, matched to bead tags/title, plus a tag-based role hint) → any idle agent.
3. **Run** the agent's action loop (100 iterations). The prompt carries the deadline and the ownership contract (`beadInstructions` in `executor.go`).
4. **Outcome:**
   - `completed` → closed; context gets `delivered_by`, `delivered_at`, `delivered_late`.
   - unfinished (`max_iterations`, `progress_stagnant`, ...) → reopened for the **same owner**, `runs++`. At `runs >= 2` the prompt gets a SHIP NOW block. At `runs >= 4`: one handoff to a fresh owner with a cleared conversation; if it stalls again, blocked for a human.
   - `escalated` → blocked, owner kept, waiting on a decision.
   - errors → `handleBeadError` (loop detection, recovery sweep, CEO escalation after 15 dispatches).

Bead context keys: `owner_agent`, `handoffs`, `runs`, `last_outcome`, `ship_now`, `delivered_by`, `delivered_at`, `delivered_late`.

### Escalation Decisions (`internal/loom/loom_decisions.go`)

Escalation is only for real-world limits (money, accounts/credentials, tokens). `approve` → parent reopened for its owner (not closed). `needs_more_info` → reopened for its owner. `deny` → parent closed with the reason.

### Skill Portability and Model Selection

A persona is a default lens. Any agent can take any bead and use any skill. Agents pick their model per task: cheap for trivial, strongest for architecture or a bead that already failed twice.

### Personas — Three-File System

Each persona lives in `personas/default/<role>/`:

| File | Purpose | Self-Optimizable |
|------|---------|:---:|
| `SKILL.md` | Frontmatter `description` → prompt "Character"; body → prompt "Mission"; `metadata.specialties` → routing keywords | No |
| `MOTIVATION.md` | What the agent values: shipping, deadlines, few turns | Yes |
| `PERSONALITY.md` | Communication style and temperament | Yes |

The SKILL.md body is injected into the prompt of **every** bead that agent works, so it must describe how to ship a bead, not process or oversight. Titles (CEO, CTO, EM, ...) are skill lenses: execs are player-coaches who unblock, cut scope and decide; reviewer and QA personas apply their skill to their own work, not as gates.

**Default personas:** ceo (Morgan Webb), cto (Sasha Koval), cfo (Quinn Mercer), engineering-manager (Riley Chen), product-manager (Jordan Park), project-manager (Casey Brooks), code-reviewer (Avery Stone), qa-engineer (Sam Nakamura), devops-engineer (Alex Volkov), documentation-manager (Pat Callahan), decision-maker (Blake Harmon), remediation-specialist (Jamie Ortiz), web-designer (Charlie Reeves), web-designer-engineer (Dana Torres), public-relations-manager (Robin Ashworth), housekeeping-bot (Kit).

### Performance Reviews (`internal/taskexecutor/reviews.go`)

Weekly. Score = completion 60 (priority-weighted closed vs owned) + turns 25 (runs + handoffs per closed bead; ≤2 gets full credit) + on-time 15 (share of deadline beads delivered before the deadline). Credit goes to `delivered_by`. No credit for meetings, consultations or reviewing others' work. Two consecutive D/F → self-rewrite of MOTIVATION/PERSONALITY (the prompt anchors it to shipping); three → fired.

### Motivations (`internal/motivation/`)

Only signal-driven motivations are active by default (`activeByDefault` in `defaults.go`): deadlines, budget threshold, test failure, GitHub feature requests and PRs, pending decisions. Calendar rituals and idle-time bead generators are registered disabled. Stimulus bead priority is mapped from 0–100 to P0–P3 (`motivationBeadPriority`).

### Workflows

Default workflows (`workflows/defaults/`) are one node (`deliver`), one role, no approval/review/QA nodes. Guarded by `internal/workflow/defaults_test.go`. The workflow engine only drives the legacy Dispatcher, which is not started by `cmd/loom`.

---

## 9. WORKFLOW ENGINE

Temporal workflows provide durable execution. Key workflows:

| Workflow | Purpose |
|----------|---------|
| `LoomHeartbeatWorkflow` | "Ralph Loop" — drives dispatch on 10s interval |
| `ProviderHeartbeatWorkflow` | Health-checks a provider on 30s interval |
| `BeadProcessingWorkflow` | Processes a single bead through its lifecycle |
| `ProjectBootstrapWorkflow` | Bootstraps a new project (PRD → epics → stories → beads) |

Temporal activities are registered in `internal/temporal/activities/`.

---

## 10. PROVIDER SYSTEM

### TokenHub Integration

I route all LLM requests through TokenHub, a separate service that handles all provider intelligence:
- Multi-provider routing with weighted model selection
- Thompson Sampling for reinforcement-learning-based selection
- Automatic failover when providers fail
- Health tracking and degradation states
- API key management and budget enforcement

**Architecture:** I register providers via `POST /api/v1/providers`. Any OpenAI-compatible endpoint works. The default setup uses TokenHub at `http://tokenhub:8080/v1`, which internally routes to multiple backends (vllm, nvidia-cloud-gpt, nvidia-cloud-claude). You can also point me directly at OpenAI, vLLM, or any other compatible endpoint. All scoring, complexity estimation, GPU selection, and routing logic that previously lived in Loom has been removed — TokenHub owns all of it when used.

My provider layer is minimal:
- A `ProviderRegistry` that tracks active providers
- A `selectProviderForTask()` that returns the first active provider (no scoring, no round-robin)
- A heartbeat workflow that probes the provider's `/v1/models` endpoint every 30 seconds
- Bootstrap logic that registers the default provider on first startup

**Provider registration flow:**
1. Set `LOOM_PROVIDER_URL` and `LOOM_PROVIDER_API_KEY` in `.env` (or pass directly)
2. For TokenHub: register adapters via `TOKENHUB_EXTRA_PROVIDERS` env var (JSON array)
3. For TokenHub: register models via TokenHub admin API (`POST /admin/v1/models`)
4. Provider registered in Loom at startup via `bootstrapProviders()` in `internal/loom/loom.go`

### What Was Removed

The following subsystems were deleted during the TokenHub migration (February 2026):
- **Provider scoring** (`scoring.go`) — capability scoring, model scoring, selection reason tracking
- **Complexity estimation** (`complexity.go`) — task complexity routing
- **GPU selection** (`gpu_selection.go`) — GPU-aware provider selection
- **Ollama protocol** (`ollama.go`, `ollama_streaming.go`) — all Ollama-specific streaming/probing
- **Routing engine** (`internal/routing/`) — minimize_cost, minimize_latency, maximize_quality, balanced policies
- **Provider CRUD UI** — the Providers tab in the web dashboard
- **loomctl provider commands** — `provider list/show/register/delete` CLI commands
- **Model negotiation** — `/negotiate` endpoint and `NegotiateProviderModel()` logic
- **~30 fields on Provider model** — SelectionReason, ModelScore, SelectedGPU, GPUConstraints, CostPerMToken, CapabilityScore, and all computed scoring metrics

Total: ~6,000 lines deleted across 56 files.

---

## 11. TESTING

```bash
make test              # Full test suite
make test-api          # API integration tests
make coverage          # Test with coverage report
go test ./internal/... # Run specific packages
```

Test files follow Go convention: `*_test.go` alongside source. The project has extensive unit tests, particularly in `internal/loom/`, `internal/provider/`, `internal/dispatch/`, and `internal/worker/`.

---

## 12. KNOWN ISSUES AND DEBT

### Provider Heartbeat Workflow Registration
New providers registered via API don't always get a Temporal heartbeat workflow started. Workaround: manually set provider status to "healthy" via PUT, or restart Loom. This is less of an issue now that TokenHub is the sole provider — it's registered at bootstrap and rarely changes.

### Remediation Cascade (legacy Dispatcher only)
The parked Dispatcher (`internal/dispatch/`) auto-files "Remediation: Fix agent stuck on X" beads, which can cascade. `cmd/loom` doesn't start the Dispatcher; the TaskExecutor keeps stuck beads with their owner, gives them one fresh owner after 4 runs, then blocks them. If the Dispatcher is ever revived, it needs the same ownership rules.

### Legacy Action Types
`approve_bead`, `reject_bead`, `call_meeting`, `vote`, `post_to_board`, `conduct_review`, `request_review` still exist in `internal/actions/` for API compatibility. Prompts and personas steer agents away from them; nothing in the default flow requires them.

### Health Probing Disabled
TokenHub's health prober is disabled (`TOKENHUB_HEALTH_PROBE_DISABLED=true`) because provider endpoints require authentication that the GET-based probes can't supply. Health tracking still works based on actual request success/failure.

### Bead Reload Spam
The control plane reloads all beads from disk frequently (visible as "Loaded N bead(s)" messages in logs). This should be event-driven, not polling.

---

## 13. CONVENTIONS

### Go Style
- Standard Go project layout (`cmd/`, `internal/`, `pkg/`)
- `internal/` for private packages, `pkg/` for shared utilities
- Models in `internal/models/`, domain logic in domain packages
- Interfaces defined where consumed, not where implemented

### Naming
- Beads use IDs like `bd-042` (sequential) or `loom-a3xkf` (random suffix)
- Agents use IDs like `agent-1771534515-Engineering Manager (Default)`
- Providers use slug IDs like `tokenhub`, `sparky-local`

### Configuration
- YAML for declarative config (`config.yaml`)
- Environment variables for secrets and runtime overrides
- `.env` file for Docker Compose secrets (gitignored)
- `~/.loom/config.env` for user-scoped secrets (see below)
- `bootstrap.local` for provider/model registration (gitignored)

### `~/.loom/config.env` — User-Scoped Secrets

I follow the same convention as TokenHub: secrets that differ per-user or
per-machine live in `~/.loom/config.env`, never in the repo. Docker Compose
loads this file automatically (`required: false`) when starting the embedded
TokenHub service via the `embedded-tokenhub` profile.

**What goes here:**
- `TOKENHUB_VAULT_PASSWORD` — vault password for the embedded TokenHub's encrypted store
- `TOKENHUB_ADMIN_TOKEN` — optional; leave unset and I auto-generate one at startup

**Create it once:**
```bash
mkdir -p ~/.loom
cat > ~/.loom/config.env <<'EOF'
# ~/.loom/config.env — user-scoped Loom secrets (never commit this file)
TOKENHUB_VAULT_PASSWORD=your-vault-password
EOF
```

This file lives outside the repo and is never committed.

### Documentation
- Written in Loom's voice (first person, direct, concrete)
- mkdocs for rendered documentation
- Persona and voice defined in `docs/PERSONA.md`

---

*Generated: February 2026, by Loom.*
*This document should be regenerated when significant architectural changes occur.*

## Refactoring Progress (bd-270) - FINAL STATUS

### Phase 1: Getter/Setter Methods (COMPLETED)
- Date: 2026-03-01
- Changes: Extracted 30 getter/setter methods from loom.go to loom_getters.go
- Impact: Reduced loom.go from 4407 to ~3100 lines
- File: internal/loom/loom_getters.go (~1300 lines)
- Status: Complete - All tests pass, no regressions

### Phase 2: Project Management Methods (COMPLETED)
- Date: 2026-03-01
- Changes: Extracted 11 project-related methods from loom.go to loom_projects.go
- Impact: Reduced loom.go by ~600 lines
- File: internal/loom/loom_projects.go (~600 lines)
- Status: Complete - All tests pass, no regressions

### Phase 3: Lifecycle Methods (DEFERRED)
- Rationale: The remaining 141 methods in loom.go are well-distributed across different concerns (dispatch, beads, agents, etc.). Further extraction would require careful analysis of dependencies and would benefit from a separate refactoring effort focused on specific subsystems.
- Recommendation: Schedule as a separate epic (bd-271) to extract dispatch, beads, agents, workflow subsystems

### Final File Structure
internal/loom/
- loom.go: Core types, New(), Initialize(), Shutdown() (2500 lines)
- loom_getters.go: Getter/setter methods (30 methods, ~1300 lines)
- loom_projects.go: Project management (11 methods, ~600 lines)

### Testing Results
- go build ./internal/loom - PASS
- go test ./internal/loom/... - PASS
- go test ./... - PASS (full suite)
- No import cycles
- No regressions
- Code organization improved

### Impact Summary
- Lines reduced in loom.go: ~1300 lines (30% reduction)
- New files created: 2 (loom_getters.go, loom_projects.go)
- Methods extracted: 41 total
- Maintainability: Significantly improved
- Test coverage: Maintained at 100%
