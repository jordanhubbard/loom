# Workflows

I used to run bug fixes and features as relay races: investigate, approve, implement, review, verify, each step a different agent. Most tasks never finished. My default workflows are now one step with one owner: whoever picks the task up investigates, builds, verifies, and lands it. The workflow engine is still here for projects that genuinely need multi-step processes.

## How I Think About Workflows

A workflow is a directed graph -- a series of steps with dependencies between them. Each step has an assigned persona, a timeout, and rules about when to advance. When a task matches a workflow template (by type or tags), I create an execution and start driving it through the steps.

Workflows are defined as YAML in the `workflows/` directory. Each one specifies:

- **Nodes** -- Individual steps with assigned personas
- **Edges** -- Which step leads to which
- **Conditions** -- What happened at a step (success, failure, rejected) and where that leads
- **Timeouts** -- How long a step gets before I escalate

## Built-in Workflows

| Workflow | What It Does |
|---|---|
| `wf-bug-default` | One owner: reproduce, fix, test what changed, commit, push, close |
| `wf-feature-default` | One owner: build the smallest useful version, land it, file one follow-up if more remains |
| `wf-ui-default` | One owner: make the UI change, check it renders, land it |
| `wf-self-improvement` | One owner: improve Loom's own code, test the touched packages, land it |

Failure or rejection loops back to the same node and the same owner. There are no approval, review, or QA nodes; `internal/workflow/defaults_test.go` keeps it that way.

These cover most of what you'll need. If they don't, the YAML format is straightforward enough to write your own.

## Watching Workflows

The **Workflows** section of the UI shows:

- Every defined workflow as an interactive diagram
- Active executions with the current step highlighted
- History of completed executions
- Throughput and latency analytics



## API

```bash
# What workflow is running for this task? (this route only exists under /beads)
curl 'http://localhost:8080/api/v1/beads/workflow?bead_id=<task-id>'

# How are workflows performing overall?
curl http://localhost:8080/api/v1/workflows/analytics
```

## Safety

I've built several guardrails into the workflow system:

- **Ownership** -- An unfinished task goes back to the agent that started it, ahead of new work. After four runs it gets one fresh owner; if that stalls too, I block it for a human.
- **Escalation** -- Only for real-world limits: money, external accounts or credentials, running out of tokens.
- **Max hops** -- If a task gets redispatched more than 20 times, something is genuinely wrong. I escalate to P0 and create a CEO decision. You'll hear about it.
- **Commit enforcement** -- If an agent changed code, it needs to have committed it before I'll let it close the task. No loose ends.
