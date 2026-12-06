# Git Operations for Managed Projects

I manage a git clone of every registered project: clone, pull, commit and push, inside my container. The repository holds code only. Tasks live in the project's central tracker (GitHub Issues by default), not in the repo; see [Task backends](../developer/task-backends.md).

## Overview

When you register a project, I:

1. **Clone** its repository into `/app/src/<project-id>`
2. **Attach** its task backend and read its open tasks from the tracker
3. **Assign** agents to those tasks
4. **Commit** agent changes with the task ID in the message
5. **Push** the work back to the remote, or open a pull request that closes the task

Every git operation goes through `gitops.Manager` (`internal/gitops/gitops.go`), which handles authentication and per-project isolation.

## Project Git Configuration

### Basic Configuration

```yaml
id: myapp
name: My Application
git_repo: https://github.com/user/myapp
github_repo: user/myapp      # owner/repo; also where the project's tasks live
branch: main
task_prefix: myapp           # task IDs look like myapp-42
git_auth_method: ssh
git_credential_id: myapp-deploy-key
```

### Git Authentication Methods

Loom supports multiple authentication methods:

| Method | Use Case | Configuration |
|--------|----------|---------------|
| `none` | Public repositories | No credentials needed |
| `ssh` | Private repos with SSH keys | Requires deploy key in keymanager |
| `token` | GitHub/GitLab personal access tokens | HTTPS with token injection |
| `basic` | Username/password | Stored in secrets manager |
| `git-helper` | Use system git credential helper | Inherits from container |

### SSH Key Authentication (Recommended)

```yaml
git_auth_method: ssh
git_credential_id: myapp-deploy-key
```

**Setup:**
1. Generate SSH key pair: `ssh-keygen -t ed25519 -f ~/.ssh/myapp-deploy`
2. Add public key to GitHub/GitLab as deploy key (read/write access)
3. Store private key in Loom keymanager with ID `myapp-deploy-key`
4. Configure project to use that credential ID

### Token Authentication

```yaml
git_auth_method: token
git_credential_id: github-pat-myapp
```

**Setup:**
1. Generate personal access token (GitHub Settings → Developer Settings → PAT)
2. Grant repo access
3. Store token in keymanager with ID `github-pat-myapp`
4. Configure project to use that credential

## Project Work Directory Structure

Each project gets an isolated work directory:

```
/app/src/
├── myapp/                    # Project ID
│   ├── .git/                 # Git metadata
│   ├── src/                 # Project source code
│   └── ...                  # Project files
└── another-project/
    └── ...
```

## Git Operations

### Clone on Registration

When a project is registered with `git_repo` configured, Loom automatically:

```go
// Performed by gitops.Manager.CloneProject()
git clone --single-branch --branch main https://github.com/user/myapp /app/src/myapp
```

**Metadata updated:**
- `work_dir`: `/app/src/myapp`
- `last_sync_at`: Current timestamp
- `last_commit_hash`: HEAD commit SHA

### Pull for Updates

Periodically or on demand, Loom syncs with remote:

```go
// Performed by gitops.Manager.PullProject()
cd /app/src/myapp
git pull --rebase
```

**Use cases:**
- Before agent starts new work
- On schedule (e.g., every hour)
- Triggered via API/UI

### Commit Agent Work

When an agent finishes a task:

```go
// Performed by gitops.Manager.CommitChanges()
cd /app/src/myapp
git add .
git commit -m "feat: Implement authentication (myapp-123)

Completed by agent-eng-001
"
```

**Commit metadata:**
- Author: Agent name and ID
- Message: Descriptive, with the task ID
- Timestamp: When work completed

### Push to Remote

After commit, changes are pushed back:

```go
// Performed by gitops.Manager.PushChanges()
cd /app/src/myapp
git push origin main
```

**Error handling:**
- Conflicts: the task stays open and the agent rebases on its next turn
- Auth failure: Retry with credential refresh
- Network issues: Retry with exponential backoff

## API Endpoints

### Sync Project Repository

```bash
POST /api/v1/projects/git/sync?project_id={project_id}
```

Pulls latest changes from remote.

**Response:**
```json
{
  "success": true,
  "last_commit_hash": "abc123def456",
  "last_sync_at": "2026-01-21T01:00:00Z"
}
```

### Commit Project Changes

```bash
POST /api/v1/projects/git/commit?project_id={project_id}
Content-Type: application/json

{
  "message": "Update configuration",
  "author_name": "Agent PM",
  "author_email": "agent-pm@loom.local"
}
```

### Push Project Changes

```bash
POST /api/v1/projects/git/push?project_id={project_id}
```

### Get Git Status

```bash
GET /api/v1/projects/git/status?project_id={project_id}
```

**Response:**
```json
{
  "work_dir": "/app/src/myapp",
  "branch": "main",
  "last_commit_hash": "abc123",
  "last_sync_at": "2026-01-21T01:00:00Z",
  "uncommitted_changes": true,
  "ahead_by": 2,
  "behind_by": 0
}
```

## Agent Git Workflow

1. **The agent claims a task** from the project's tracker (owner set, status `in_progress`)
2. **It changes files** in the work directory
3. **It verifies the change**: reads the diff, builds, runs the covering tests
4. **It commits** with the task ID in the message
5. **It pushes**, or opens a pull request. On GitHub, `create_pr` appends `Closes owner/repo#N` to the PR body and comments the PR link on the issue
6. **The task closes**: directly, or when the PR merges

## Security Considerations

### Credential Management

- **SSH keys** stored encrypted in keymanager
- **Tokens** never logged or exposed
- **Credentials** scoped per project
- **Rotation** supported without downtime

### Container Isolation

- Each project's work dir is isolated
- Git operations run with limited privileges
- No cross-project access
- Ephemeral clones on container restart (unless persisted)

### Audit Trail

All git operations are logged:
```
[gitops] Project: myapp, Operation: commit, Agent: agent-001, Hash: abc123
[gitops] Project: myapp, Operation: push, Status: success, Duration: 1.2s
```

## Troubleshooting

### Clone Failures

**Symptom**: Project shows "git clone failed" error

**Common causes:**
- Invalid repository URL
- Authentication failure (wrong key/token)
- Network connectivity
- Repository doesn't exist

**Solution:**
1. Verify `git_repo` URL is correct
2. Check credential is valid and has access
3. Test connectivity: `docker exec loom ping github.com`
4. Check logs: `docker logs loom | grep gitops`

### Merge Conflicts

**Symptom**: `git pull` fails with conflict errors

**Solution:**
1. Resolve the conflict in the work dir, or let the task's owner rebase on its next turn
2. If the task is stuck, reopen it with `loomctl task update <id> --status open`

### Authentication Issues

**Symptom**: "Permission denied" or "Authentication failed"

**For SSH:**
1. Verify public key added to GitHub/GitLab
2. Check private key in keymanager
3. Ensure deploy key has write access

**For Token:**
1. Verify token hasn't expired
2. Check token has `repo` scope
3. Regenerate token if needed

## Best Practices

### Repository Organization

```
your-project/
├── src/                # Source code
├── docs/               # Documentation
└── README.md
```

### Branch Strategy

- **main/master**: Protected, requires PR reviews
- **loom**: Branch for agent work (recommended)
- **feature/***: Per-task feature branches

Configure Loom to work on dedicated branch:
```yaml
git_repo: https://github.com/user/myapp
branch: loom  # Agents work here, not main
```

### Commit Messages

Format: `<type>: <description> (<task-id>)`

```
feat: Add user authentication (myapp-123)
fix: Resolve login timeout issue (myapp-124)
docs: Update API documentation (myapp-125)
refactor: Simplify database queries (myapp-126)
```

### Task References

Always include the task ID in commits:
- Links commits to work items
- Enables impact analysis
- Supports rollback scenarios

## Integration Status

✅ **Fully Integrated** (as of v0.2)

- ✅ Clone, pull, commit, push operations
- ✅ SSH and token authentication
- ✅ Automatic clone/pull on startup for sticky projects
- ✅ API endpoints for all git operations
- ✅ Project work directory management
- ✅ Git metadata tracking (commit hash, sync time)

## Limitations (Current)

- ⚠️ No git LFS support yet
- ⚠️ No submodule support yet
- ⚠️ No merge conflict auto-resolution
- ⚠️ No branch creation/deletion APIs yet
- ⚠️ No UI controls yet (API only)

See future milestones for planned enhancements.

## Related Documentation

- [Task backends](../developer/task-backends.md)
- [Git & Deploy Keys](../admin/git.md)
- [Security](../admin/security.md)
