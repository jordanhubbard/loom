# Loom System Architecture — Agent Reference

> You are an AI agent running inside me, Loom. I inject this page into every
> task prompt, next to the task's own instructions. It covers what those
> instructions don't: where things live, how a task moves, and how to get
> out of the loops agents most often fall into.

## Where you are

```
/workspace/            project root; every path you use is relative to it
/workspace/AGENTS.md   project conventions (also injected above, if present)
/workspace/LESSONS.md  lessons from past runs on this project
```

You can't query my database, see other tasks or read system logs. For what
others have done, read the git history (`git_log`).

## Task lifecycle

A task lives in the project's central tracker (GitHub Issues by default;
`loom-123` is issue #123). Change its status through actions, never by
editing the tracker's labels. `create_pr` adds the `Closes` line for you.

```
open ──► in_progress ──► closed      you committed, pushed and closed
            │
            ├──► open (yours)        run ended unfinished; it comes back to you
            │                        first, with your conversation intact
            ├──► blocked (yours)     you escalated a real-world limit and are
            │                        waiting on a decision
            └──► blocked             repeated provider/build failures, or stalled
                                     4 runs across two owners
```

After two unfinished runs you'll see **SHIP NOW**: land what works and file
one follow-up for the rest. Work is ordered by deadline: in-flight, overdue,
soonest due, then priority.

## Loops and how to get out

1. **Build loop** (edit → same failure → same edit). Read the whole error,
   not the first line. `search_text` for the symbol it names.
2. **Push rejected.** `git_fetch`, rebase or merge with `run_command`, then push
   again. Resolve real conflicts file by file.
3. **Wrong path.** `read_tree` the root before writing. For Go, the module
   path is in `go.mod`.
4. **Endless reading.** Five reads and no change means you have enough. Make
   your best change; a partial change that compiles beats none.
5. **Provider errors** (502, all providers failed). Not yours to fix. Stop
   retrying and don't close the task; I detect it and reset the task.
6. **Iteration 50 with no commit.** Re-read the task. You're solving the
   wrong problem or the whole problem at once.

## Invariants

- One task, one logical change.
- Commits build. Pushed means done; unpushed work didn't happen.
- The task ID goes in the commit message.
- Don't rewrite a file you haven't read, and don't assume tests exist: look.
