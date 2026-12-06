# Tasks

Tasks are how I track work. Every bug, feature, chore and decision is a task: a title, a description, a status, a priority, one owner, a deadline, skill tags, and the tasks it depends on.

I don't store tasks myself. Each project's tasks live in a central tracker that every one of my instances reads and writes -- by default, the GitHub issues of the project's `github_repo`. Task `web-42` is issue #42 in that repository. If you edit the issue on GitHub, I see the change within `tasks.cache_ttl` (30 seconds by default). To pick a different tracker, see [Task Backends](../developer/task-backends.md).

You'll still see the old name, "bead", in a few places: `/api/v1/beads` and `loomctl bead` work as aliases, and some events and permissions keep `bead` in their names.

## Creating Tasks

```bash
loomctl task create --project my-project --title "Set up CI/CD pipeline" \
    --priority 2 --due 48h --tags infra,ci
```

Or through the API:

```bash
curl -X POST http://localhost:8080/api/v1/tasks \
  -H "Content-Type: application/json" \
  -d '{
    "title": "Set up CI/CD pipeline",
    "description": "Create GitHub Actions workflow for build and test",
    "priority": 2,
    "type": "task",
    "project_id": "my-project"
  }'
```

You can also create them from the UI. Opening an issue on GitHub by hand works too; I pick it up on my next read.

## Types

| Type | What It Is |
|---|---|
| `task` | Something that needs doing |
| `bug` | Something that's broken |
| `feature` | Something new to build |
| `epic` | Something big, broken down into smaller tasks |
| `decision` | Something I need a human to weigh in on |

## Statuses

| Status | What It Means | On a GitHub issue |
|---|---|---|
| `open` | Ready. No blockers. I'll assign it when I have an agent available. | open, no status label |
| `in_progress` | An agent is on it right now. | open, label `loom:in-progress` |
| `blocked` | Waiting on another task to finish first. | open, label `loom:blocked` |
| `closed` | Done. | closed |

Change status through me (`loomctl task update <id> --status ...`, the UI, or the API), not by editing labels by hand. I swap the labels and open or close the issue in one write.

## Priorities

I dispatch work in priority order, after deadlines: overdue first, then due soonest.

| Priority | Meaning | What I Do |
|----------|---------|-----------|
| P0 | Critical | I dispatch this immediately to whatever agent I can get |
| P1 | High | Next in line after P0s are handled |
| P2 | Normal | Standard work queue. This is the default. |
| P3 | Low | Backlog. I'll get to it when there's nothing more urgent. |

On GitHub, priority is a label `P0`..`P3`. An issue without one is P2.

## Dependencies

Tasks can depend on each other:

- **blocked_by** -- These tasks must close before I'll dispatch this one
- **blocks** -- These tasks are waiting on this one

I respect the dependency graph. If a task has unresolved blockers, it sits until they're done. I won't waste an agent's time on work that can't proceed. Dependencies, owner, type and deadline have no native slot on a GitHub issue, so I keep them in a hidden `<!-- loom:meta {...} -->` line at the end of the issue body. Don't edit or delete that line.

## Auto-Filed Bugs

I keep an eye on things. When I detect problems -- frontend JavaScript errors, backend panics, API 500s, build failures -- I file a bug automatically. These get tagged `[auto-filed]` and I route them to the right specialist based on what broke.

You didn't have to tell me to do this. I just think it's the responsible thing to do.
