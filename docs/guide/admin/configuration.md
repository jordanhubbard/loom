# Configuration

Loom reads its configuration from `config.yaml` (override with `-config /path/to/config.yaml`).

## Server

```yaml
server:
  http_port: 8081
  grpc_port: 9090
  enable_http: true
  enable_https: false
  tls_cert_file: ""
  tls_key_file: ""
  read_timeout: 30s
  write_timeout: 30s
  idle_timeout: 120s
```

## Database

```yaml
database:
  type: postgres          # sqlite or postgres
  # PostgreSQL settings (production)
  postgres_host: pgbouncer
  postgres_port: 5432
  postgres_user: loom
  postgres_password: loom
  postgres_db: loom
```

## Agents

```yaml
agents:
  max_concurrent: 10
  default_persona_path: ./personas
  heartbeat_interval: 30s
  file_lock_timeout: 10m
```

## Engine (Temporal)

I run every task and background job on Temporal.

```yaml
temporal:
  host: ${TEMPORAL_HOST}        # empty: I serve the API but run no tasks
  namespace: loom               # registered on startup if missing
  task_queue: loom
  max_concurrent_runs: 3        # agent runs at once on this instance
  run_timeout: 2h               # one agent run
  heartbeat_timeout: 5m         # a run silent this long is retried
```

See [The workflow engine](../developer/temporal.md).

## Tasks

I keep no task store of my own. Every project's tasks live in a central tracker that all my instances share. GitHub Issues is the default: a project's tasks are the issues in its `github_repo`.

```yaml
tasks:
  backend: github        # default backend for projects that don't name one
  cache_ttl: 30s         # how long I serve a project's open tasks from memory
  backends:
    github:
      token_env: GITHUB_TOKEN    # env var holding a token with issues read/write
      # api_url: https://github.example.com/api/v3   # GitHub Enterprise
```

Per project:

```yaml
projects:
  - id: web
    github_repo: org/web         # tasks are org/web's issues
    task_prefix: web             # IDs look like web-42 (default: the project ID)
    # task_backend: github       # overrides tasks.backend
    # task_backend_options:      # override tasks.backends.<name> for this project
    #   repo: org/web-tracker
```

See [Task Backends](../developer/task-backends.md) for the mapping onto issues and for writing a backend for another tracker.

## Environment Variables

| Variable | Description |
|---|---|
| `LOOM_PASSWORD` | Master password for UI login and key encryption |
| `GITHUB_TOKEN` | Token for the GitHub task backend (issues read/write on each project's `github_repo`); the variable name is set by `tasks.backends.github.token_env` |
| `NATS_URL` | NATS server URL |
| `CONNECTORS_SERVICE_ADDR` | Remote connectors service gRPC address |
| `OTEL_ENDPOINT` | OpenTelemetry collector endpoint |
| `DB_TYPE` | Database type (`sqlite` or `postgres`) |
| `POSTGRES_HOST` | PostgreSQL host |
| `POSTGRES_PORT` | PostgreSQL port |
| `POSTGRES_USER` | PostgreSQL username |
| `POSTGRES_PASSWORD` | PostgreSQL password |
| `POSTGRES_DB` | PostgreSQL database name |
