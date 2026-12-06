# Scaling

Loom scales horizontally through agent replicas and vertically through provider capacity.

## Agent Scaling

### Docker Compose

```bash
make scale-coders N=3
make scale-reviewers N=2
make scale-qa N=2
# Or all at once:
make scale-agents CODERS=3 REVIEWERS=2 QA=2
```

### Kubernetes

```bash
kubectl scale deployment loom-agent-coder -n loom --replicas=3
```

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

NATS with JetStream handles inter-service messaging. For high-throughput:

- Enable NATS clustering for HA
- Increase JetStream storage limits
- Configure consumer concurrency per agent type

## Observability at Scale

All services export metrics to Prometheus via OpenTelemetry:

- Monitor agent utilization to right-size replicas
- Track provider latency to identify bottlenecks
- Use Grafana dashboards for real-time visibility
