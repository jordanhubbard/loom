# Your First Project

This guide walks you through adding your first project to Loom, from git setup through your first autonomous agent run.

## Prerequisites

- Loom is running (see [Quick Start](quickstart.md))
- At least one healthy LLM provider registered
- A git repository you want Loom to work on

## 1. Add the Project

Navigate to the **Projects** tab in the Loom UI and click **Add Project**.

Fill in:

- **Name**: A human-readable name (e.g., "My Web App")
- **Git URL**: The SSH clone URL (e.g., `git@github.com:youruser/myapp.git`)
- **Branch**: The branch to work on (default: `main`)
- **GitHub repo**: `owner/name` of the repository whose issues hold the project's tasks. I need `GITHUB_TOKEN` (in `.env`) with issues read/write on it.

Or use the API:

```bash
curl -X POST http://localhost:8080/api/v1/projects \
    -H 'Content-Type: application/json' \
    -d '{
        "name": "My Web App",
        "git_repo": "git@github.com:youruser/myapp.git",
        "branch": "main",
        "github_repo": "youruser/myapp"
    }'
```

## 2. Configure the Deploy Key

Loom generates a unique SSH keypair per project. Retrieve the public key:

```bash
curl -s http://localhost:8080/api/v1/projects/<project-id>/git-key | jq -r '.public_key'
```

Add this key as a **deploy key with write access** in your git hosting service:

- **GitHub**: Repository > Settings > Deploy keys > Add deploy key
- **GitLab**: Settings > Repository > Deploy keys

## 3. Verify Git Connectivity

Once the deploy key is added, Loom will clone the repository before it runs the project's first task. You can check the status:

```bash
curl -s http://localhost:8080/api/v1/projects/<project-id> | jq '.git_status'
```

## 4. Create Agents

Loom auto-creates agents from personas when work needs to be done, but you can also create them explicitly:

```bash
curl -X POST http://localhost:8080/api/v1/agents \
    -H 'Content-Type: application/json' \
    -d '{
        "name": "My Engineer",
        "persona": "default/engineering-manager",
        "project_id": "<project-id>"
    }'
```

## 5. File Your First Task

Tasks are my work items. They live in the project's tracker -- by default the GitHub issues of its `github_repo`. Create one to give my agents something to do:

```bash
curl -X POST http://localhost:8080/api/v1/tasks \
    -H 'Content-Type: application/json' \
    -d '{
        "title": "Add README with project description",
        "description": "Create a comprehensive README.md for the project",
        "priority": 2,
        "type": "task",
        "project_id": "<project-id>"
    }'
```

## 6. Watch It Work

I pick the task up within a minute and give it to a matching agent. Monitor progress:

- **Web UI**: Watch the task move through kanban columns (Open -> In Progress -> Done)
- **Logs**: `make logs` to see agent activity
- **Temporal UI**: http://localhost:8233 shows the task's workflow: runs, owner, signals, timers
- **API**: `loomctl task list --project <id>` to check status

## Next Steps

- [User Guide](../guide/user/index.md) -- Learn all the UI features
- [Tasks](../guide/user/beads.md) -- Task types, priorities, and where tasks live
- [Agents & Personas](../guide/user/agents.md) -- Customize agent behavior
