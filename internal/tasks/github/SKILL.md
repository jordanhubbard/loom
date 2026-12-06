---
name: github-tasks
description: >-
  How a Loom task maps onto a GitHub issue in the project's repository, and
  how to write the pull request so that merging it closes the task. Use when
  you work a task whose ID looks like <prefix>-<number> on a GitHub-backed
  project.
---

# Tasks are GitHub issues

I keep no task store of my own. Task `loom-123` is issue #123 in the project's
repository, and GitHub is the record every Loom instance reads.

| Task field | Where it lives on the issue |
|---|---|
| title, description | issue title and body |
| status | closed issue = `closed`; open with `loom:in-progress` or `loom:blocked`; otherwise `open` |
| priority | label `P0`..`P3`; no label means P2 |
| tags | every other label |
| type, assignee, parent, children, dependencies, due date, context | one hidden line at the end of the body: `<!-- loom:meta {...} -->` |

- Change status through me (`loomctl` or my API), not by hand-editing labels.
  I swap the status labels and open or close the issue in one write.
- Never edit or delete the `<!-- loom:meta ... -->` line. Edit the text above
  it freely; I keep both.
- Agent IDs aren't GitHub users, so I don't use GitHub assignees.

## Delivering the work

Put this in your pull request body, using the number from the task ID:

```
Closes #123
```

Merging the PR closes the issue, and that closes the task. I also comment
"Delivered in <PR URL>" on the issue when I link the change.
