Bead loom-dl7 (P1, tags: go, taskexecutor)

Agents can't see their bead's deadline. The scheduler already orders work by
deadline (the bead's due date, or its project's when the bead has none), but
the task context the TaskExecutor builds for the agent never mentions it, so
agents don't scope to fit.

Show the effective deadline in the bead context the agent gets: the due time
and how much time is left, or, once it has passed, that the bead is overdue
and by how much. Beads with no deadline (and no project deadline) get no
deadline text at all.

Work in this repository. When you're done, commit your change.
