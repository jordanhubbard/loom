# Scaling

I scale through concurrent agent runs and provider capacity.

## Agent Scaling

I run agents inside the `loom` process, as Temporal activities; there are no separate agent containers to scale. Two settings decide how much runs at once:

- `temporal.max_concurrent_runs` (default 3): agent runs per Loom process, across projects.
- `max_active_tasks` in a project's context (default 1): tasks running at once in that project. Its runs share one checkout, so raise it only if the tasks don't touch the same files.

Every Loom instance that shares the Temporal namespace shares the work; Temporal keeps each task to one owner. See [The workflow engine](../developer/temporal.md).

## Provider Scaling

Add multiple providers to increase LLM throughput. Loom load-balances across healthy providers using weighted round-robin.

## Database Scaling

- **PgBouncer** connection pooler is included by default (max 100 client connections, 20 pool size)
- PostgreSQL can be scaled to a managed service (RDS, Cloud SQL) by updating connection settings

## Tasks Across Instances

I keep no task store of my own, so every instance pointed at the same tracker sees the same tasks. Three things to know when you run more than one:

- **Cache window.** Each instance serves a project's open tasks from memory for `tasks.cache_ttl` (30s by default) and writes through to the tracker immediately. A change made by another instance, or by hand on GitHub, shows up within that window. `loomctl project reload-tasks <id>` drops the cache now.
- **Claims can race.** Before claiming, I re-read the task from the tracker, so I see a claim another instance already made. GitHub has no compare-and-swap, though: two claims inside one round trip can both succeed, and the later write wins.
- **Rate limits.** Every instance spends the same token's GitHub API budget. If you hit the limit, raise `tasks.cache_ttl` or give each instance its own token via `tasks.backends.github.token_env`.

## Message Bus

NATS with JetStream carries events. For high-throughput:

- Enable NATS clustering for HA
- Increase JetStream storage limits

## Observability at Scale

All services export metrics to Prometheus via OpenTelemetry:

- Monitor agent utilization to right-size replicas
- Track provider latency to identify bottlenecks
- Use Grafana dashboards for real-time visibility
