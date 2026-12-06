# Agent Instructions

## Project Knowledge

Machine-readable project context is maintained in [`MEMORY.md`](MEMORY.md). Consult it for architecture, conventions, key abstractions, and known issues before making changes.

---

## Issue Tracking

This project uses **beads** for issue tracking. Beads are git-backed work items that survive context compaction. Use the Loom API or `loomctl` to manage them.

```bash
loomctl bead list --project loom          # List beads
loomctl bead create --project loom \
    --title "Fix dispatch loop" --priority 0 \
    --due 24h --tags go,dispatch            # File a bead with a deadline
loomctl bead update <id> --status closed  # Close a bead
```
