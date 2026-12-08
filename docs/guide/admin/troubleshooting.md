# Troubleshooting

## Common Issues

### Loom won't start

```bash
# Check container status
docker compose ps

# Check logs for errors
make logs
```

Common causes: PostgreSQL connection failure, port conflicts.

### Agents not picking up tasks

1. Check provider health: `curl http://localhost:8080/api/v1/providers | jq '.[] | {id,status}'`
2. Check agent status: `curl http://localhost:8080/api/v1/agents | jq '.[] | {name,status}'`
3. Verify project git readiness: `curl http://localhost:8080/api/v1/projects/<id> | jq '.readiness_ok'`
4. Check for blocked tasks: `curl http://localhost:8080/api/v1/tasks?status=blocked`
5. If a project shows no tasks at all, check the log for `github task backend:` errors (missing `github_repo`, empty `$GITHUB_TOKEN`), then re-read the tracker: `loomctl project reload-tasks <id>`

### Provider shows "failed" status

```bash
# Check the error
curl http://localhost:8080/api/v1/providers | jq '.[] | {id, last_heartbeat_error}'
```

Common causes: Wrong endpoint URL, network unreachable, model not loaded, API key invalid.

### Git operations failing

```bash
# Check SSH key is deployed
curl -s http://localhost:8080/api/v1/projects/<id>/git-key | jq -r '.public_key'

# Test SSH access from inside the container
docker compose exec loom ssh -T git@github.com
```

### Task stuck in in_progress

If a task stays in `in_progress` indefinitely:

1. Check its run: `loomctl task run <id>` shows phase, owner, runs and deadline; the Temporal UI (http://localhost:8233) shows its full history
2. Use the **Redispatch** button in the task modal
3. An owner gets 4 unfinished runs, then one fresh owner gets 4 more; after that I block the task for a person. `loomctl task unblock <id>` restarts it

### Out of memory

Builds and tests run in the project's workspace container (`loom-project-<id>`), which I start without a memory limit. If the host runs out, give Docker more memory or lower `temporal.max_concurrent_runs` so fewer agent runs overlap.

## Diagnostic Commands

```bash
make logs           # All container logs
make test           # Run test suite
docker compose ps   # Container status
```
