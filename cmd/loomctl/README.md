# loomctl - Loom CLI

A command-line interface for interacting with Loom servers.

## Installation

```bash
go build -o loomctl ./cmd/loomctl
# Optionally install globally
sudo cp loomctl /usr/local/bin/
```

## Configuration

Set your Loom server URL:

```bash
export LOOM_SERVER=http://localhost:8080
```

Or use the `--server` flag with each command.

## Commands

### Tasks

A task lives in its project's tracker (GitHub Issues by default); its ID is `<prefix>-<number>`. `loomctl task ...` still works as an alias for `loomctl task ...`.

```bash
# List open tasks
loomctl task list

# Filter
loomctl task list --project=loom-self
loomctl task list --status=open
loomctl task list --assigned-to=agent-123

# Show one task
loomctl task show loom-1

# Create a task
loomctl task create --title="Fix bug" --project=loom-self
loomctl task create --title="Ship login page" --project=web --priority=0 --due=48h --tags=frontend,auth

# Claim, update, unblock, redispatch
loomctl task claim loom-1 --agent=agent-123
loomctl task update loom-1 --status=closed
loomctl task unblock loom-1 --reason="dependency landed"
loomctl task poke loom-1 --reason="agent stalled"

# Move tasks from a legacy .beads/ directory into the tracker
loomctl task import-beads --project=loom            # dry run
loomctl task import-beads --project=loom --execute
```

### Workflows

```bash
# List workflows
loomctl workflow list

# Show workflow details
loomctl workflow show wf-ui-default

# Start a workflow
loomctl workflow start --workflow=wf-ui-default --bead=loom-1 --project=loom-self
```

### Agents

```bash
# List agents
loomctl agent list

# Show agent details
loomctl agent show agent-123
```

### Projects

```bash
# List projects
loomctl project list

# Show project details
loomctl project show loom-self

# Drop my cached tasks for a project and re-read them from the tracker
# (reset-beads is the old name and still works)
loomctl project reload-tasks loom-self
```

## Output Formats

Use `--output` or `-o` to change output format:

```bash
# JSON output (default)
loomctl task list

# Table output
loomctl task list --output table

# Show one task as JSON
loomctl task show loom-1 -o json
```

## Examples

### Daily Workflow

```bash
# Check open tasks
loomctl task list --status=open

# Show one task
loomctl task show loom-5

# File a bug fix
loomctl task create \
  --title="Fix authentication timeout" \
  --description="Users experiencing timeout on login" \
  --priority=0 \
  --project=loom-self

# List available agents
loomctl agent list

# Check project status
loomctl project show loom-self
```

### With Different Server

```bash
# Use remote server
loomctl --server=https://loom.example.com task list

# Or set environment variable
export LOOM_SERVER=https://loom.example.com
loomctl task list
```

## Priority Levels

- `0` = P0 (Critical)
- `1` = P1 (High)
- `2` = P2 (Medium - default)
- `3` = P3 (Low)
- `4` = P4 (Backlog)

## Shell Completion

Generate shell completion scripts:

```bash
# Bash
loomctl completion bash > /etc/bash_completion.d/loomctl

# Zsh
loomctl completion zsh > "${fpath[1]}/_loomctl"

# Fish
loomctl completion fish > ~/.config/fish/completions/loomctl.fish
```
