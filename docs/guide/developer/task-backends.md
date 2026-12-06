# Task Backends

I keep no task store of my own. A task is a `models.Task` record that I schedule on: status, priority, owner (`assigned_to`), deadline (`due_date`), tags, dependencies (`blocked_by`, `blocks`, `parent`, `children`, `related_to`) and a `context` map for my bookkeeping. Where that record lives is a backend's business.

This page covers the backend interface, the registry, the GitHub backend I ship as the default, configuration, and how to write a new backend.

## The rule: a backend is a central tracker

Every backend must be a tracker that every Loom instance and every project shares as one source of truth. I enforce single ownership through the tracker: if two Loom instances read two different stores, they disagree about who owns a task, and ownership stops meaning anything.

So local stores are not backends: no files in the repo, no per-machine database. That is why beads (`bd`, Dolt, the `beads-sync` branch, `.beads/`, federation between instances) were removed rather than wrapped. The `memory` backend exists for tests only; nothing in it survives a restart and no other instance can see it.

If you still have a `.beads/` directory, move its open beads into the tracker once:

```bash
loomctl task import-beads --project loom            # dry run: prints what I'd file
loomctl task import-beads --project loom --execute
```

## Layout

```
internal/tasks/
├── backend.go      # Backend, ChangeLinker, CloseReferencer, Filter, Patch
├── registry.go     # Register, Build, Registered
├── service.go      # tasks.Service: routing, cache, claim/ready/dependencies
├── patch.go        # PatchFromMap: API/action field maps → Patch
├── memory.go       # "memory" backend (tests only)
└── github/
    ├── github.go   # "github" backend (default)
    └── SKILL.md    # what agents need to know about GitHub-backed tasks
```

Nothing outside `internal/tasks` talks to a tracker. The API, the TaskExecutor, actions and bootstrap all go through `tasks.Service`.

## The interface

```go
type Backend interface {
    Name() string
    Create(ctx context.Context, t *models.Task) (*models.Task, error)
    Get(ctx context.Context, id string) (*models.Task, error)        // tasks.ErrNotFound if missing
    List(ctx context.Context, f Filter) ([]*models.Task, error)
    Update(ctx context.Context, id string, p Patch) (*models.Task, error)
}
```

What I expect from an implementation:

- **Writes are durable on return.** Every write lands on the remote tracker before the call returns. I treat the tracker as the truth and my cache as disposable.
- **Safe for concurrent use.**
- **`Create` assigns the ID** and fills in URL and timestamps. The caller sets `ProjectID`. IDs look like `<prefix>-<something>` so I can route an ID back to its project.
- **`List` with an empty `Filter.Statuses`** returns every task except closed ones, unless `AllStatus` is set. `Filter.Matches(t)` implements the full filter; push what you can to the server and use `Matches` for the rest.
- **`Update` applies a `Patch`.** Nil fields stay unchanged; `Tags` and the dependency lists replace the whole set; `Context` entries merge, and an empty value deletes a key; `ClearDue` removes the deadline; `Comment` goes to the task's discussion if the tracker has one. Backends that store whole records can call `p.Apply(t)` so the merge rules live in one place.

Two optional interfaces:

| Interface | Method | Used for |
|---|---|---|
| `ChangeLinker` | `LinkChange(ctx, id, changeURL) error` | Attaching a PR (or merge request) to the task after `create_pr` |
| `CloseReferencer` | `CloseReference(id) (string, error)` | Text that closes the task when a change merges; `create_pr` appends it to the PR body |

If a backend implements neither, `create_pr` still works; the PR just isn't linked to the task.

## The registry

Backends register themselves by name from `init()`:

```go
func init() { tasks.Register("hub", New) }
```

`tasks.Register` panics on a duplicate name. `tasks.Build(name, cfg)` constructs one, and `tasks.Registered()` lists the names. A backend package only registers if something imports it, so `cmd/loom/main.go` imports each one for the side effect:

```go
_ "github.com/jordanhubbard/loom/internal/tasks/github" // default task backend
```

A factory gets a `tasks.BackendConfig`: the `*models.Project` it serves, and `Options`, which are `tasks.backends.<name>` from `config.yaml` overlaid with the project's `task_backend_options`.

## tasks.Service

`tasks.Service` is what the rest of me calls. It:

- **Binds each project to a backend** (`AttachProject`): the project's `task_backend`, else `tasks.backend`, else `github`.
- **Routes task IDs** to their project by the longest matching `<prefix>-`. The prefix is the `prefix` option, else the project's `task_prefix`, else the project ID.
- **Caches each project's open tasks** for `tasks.cache_ttl` (default 30s), so the scheduler's tick doesn't hammer the tracker. My own writes update the cache immediately. Queries that include closed tasks always go to the backend. `loomctl project reload-tasks <id>` drops a project's cache now.
- **Implements scheduling semantics** on top of plain CRUD:
    - `ClaimTask` re-reads the task from the backend, refuses it if another agent owns it, then sets the owner and `in_progress`.
    - `GetReadyTasks` returns open and in-progress tasks whose blockers are all closed. A blocker I can't find counts as resolved.
    - `AddDependency` (`blocks`, `parent`, `related`) and `UnblockTask` keep both ends of an edge in sync.
    - `GetWorkGraph` builds the graph for a project's open tasks.

One limit: trackers have no compare-and-swap, so two Loom instances that claim the same task inside one round trip can both succeed, and the later write wins.

## The GitHub backend

`internal/tasks/github` is the default. A project's tasks are the issues in its `github_repo`.

| Task field | On GitHub |
|---|---|
| `id` | `<prefix>-<issue number>`, e.g. `loom-123` for issue #123 |
| `title`, `description` | Issue title and body (my metadata line stripped) |
| `status` | Closed issue = `closed`. Open issue with label `loom:in-progress` or `loom:blocked` = that status. Otherwise `open`. |
| `priority` | Label `P0`–`P3`. No label means P2. |
| `tags` | Every other label |
| `type`, `assigned_to`, `parent`, `children`, `blocked_by`, `blocks`, `related_to`, `due_date`, `context` | A hidden last line of the body: `<!-- loom:meta {json} -->` |
| `due_date` fallback | The issue milestone's `due_on` |
| `context["url"]` | The issue's `html_url` (read-only) |

- **Pull requests.** `create_pr` appends `Closes owner/repo#123` to the PR body, so merging it closes the issue and the task. After the PR opens, I record its URL in the task context (`change_url`) and comment "Delivered in <PR URL>" on the issue.
- **Assignees.** Agent IDs aren't GitHub users, so I don't use GitHub assignees. The owner lives in the metadata line.
- **Labels.** I create any label I write that the repository doesn't have yet. I leave alone `loom:*` labels other than the two status labels.

Options (`tasks.backends.github` or a project's `task_backend_options`):

| Option | Default | Meaning |
|---|---|---|
| `repo` | the project's `github_repo` | `owner/name` of the repository whose issues are the tasks |
| `token_env` | `GITHUB_TOKEN` | Environment variable that holds a token with issues read/write on the repo |
| `api_url` | `https://api.github.com` | API base; set it for GitHub Enterprise, e.g. `https://github.example.com/api/v3` |
| `prefix` | project `task_prefix`, else project ID | Task ID prefix |

If the repo or the token is missing, the backend refuses to attach and says which one. A project without a tracker has no tasks.

Agents learn these conventions from `internal/tasks/github/SKILL.md`: don't hand-edit the status labels or the `loom:meta` line, and put `Closes #123` in the PR body.

## Configuration

```yaml
# config.yaml
tasks:
  backend: github        # default for every project
  cache_ttl: 30s
  backends:
    github:
      token_env: GITHUB_TOKEN
      # api_url: https://github.example.com/api/v3

projects:
  - id: loom
    git_repo: https://github.com/jordanhubbard/loom.git
    github_repo: jordanhubbard/loom     # its issues are loom's tasks
    task_prefix: loom                   # default: project ID
  - id: billing
    git_repo: https://git.example.com/billing.git
    task_backend: hub                   # overrides tasks.backend
    task_backend_options:               # overrides tasks.backends.hub
      url: https://hub.example.com/api
      token_env: HUB_TOKEN
```

```bash
export GITHUB_TOKEN=ghp_...   # issues read/write on every github_repo
```

## Writing a backend

1. Create a package under `internal/tasks/<name>/` that implements `tasks.Backend`.
2. Call `tasks.Register("<name>", New)` in `init()`.
3. Import the package for its side effect in `cmd/loom/main.go`.
4. Select it with `tasks.backend` or a project's `task_backend`.
5. Ship a `SKILL.md` next to it that teaches agents the tracker's conventions: how a task ID maps to the tracker, what not to edit by hand, and how a change closes a task.
6. Implement `ChangeLinker` and `CloseReferencer` if the tracker can link and auto-close.

Before you write one, check it passes the rule: it must be a server that every Loom instance reaches. Jira, or a hub task manager with a server, are the next backends I expect.

### Example: a hypothetical HTTP tracker

A tracker at `https://hub.example.com/api` stores JSON task records: `POST /tasks` creates one, `GET /tasks?project=` lists, `GET` and `PUT /tasks/{id}` read and replace one. It assigns IDs itself.

```go
// Package hubtasks keeps Loom tasks in the "hub" tracker.
package hubtasks

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"os"

	"github.com/jordanhubbard/loom/internal/tasks"
	"github.com/jordanhubbard/loom/pkg/models"
)

func init() { tasks.Register("hub", New) }

type Backend struct{ base, token, project string }

func New(cfg tasks.BackendConfig) (tasks.Backend, error) {
	base := cfg.Options["url"]
	if base == "" {
		return nil, fmt.Errorf("hub task backend: set the url option")
	}
	return &Backend{base: base, token: os.Getenv(cfg.Options["token_env"]), project: cfg.Project.ID}, nil
}

func (b *Backend) Name() string { return "hub" }

func (b *Backend) Create(ctx context.Context, t *models.Task) (*models.Task, error) {
	var out models.Task
	return &out, b.do(ctx, http.MethodPost, "/tasks", t, &out)
}

func (b *Backend) Get(ctx context.Context, id string) (*models.Task, error) {
	var out models.Task
	return &out, b.do(ctx, http.MethodGet, "/tasks/"+url.PathEscape(id), nil, &out)
}

func (b *Backend) List(ctx context.Context, f tasks.Filter) ([]*models.Task, error) {
	var all, out []*models.Task
	if err := b.do(ctx, http.MethodGet, "/tasks?project="+url.QueryEscape(b.project), nil, &all); err != nil {
		return nil, err
	}
	for _, t := range all {
		if f.Matches(t) { // filter locally
			out = append(out, t)
		}
	}
	return out, nil
}

func (b *Backend) Update(ctx context.Context, id string, p tasks.Patch) (*models.Task, error) {
	t, err := b.Get(ctx, id) // the hub replaces whole records
	if err != nil {
		return nil, err
	}
	p.Apply(t)
	var out models.Task
	return &out, b.do(ctx, http.MethodPut, "/tasks/"+url.PathEscape(id), t, &out)
}
```

`do` is the usual JSON-over-HTTP helper. The one thing it must get right is mapping a 404 to `tasks.ErrNotFound`:

```go
func (b *Backend) do(ctx context.Context, method, path string, in, out any) error {
	var body bytes.Buffer // add "bytes" and "encoding/json" to the imports
	if in != nil {
		if err := json.NewEncoder(&body).Encode(in); err != nil {
			return err
		}
	}
	req, err := http.NewRequestWithContext(ctx, method, b.base+path, &body)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+b.token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusNotFound:
		return tasks.ErrNotFound
	case resp.StatusCode >= 300:
		return fmt.Errorf("hub: %s %s: %s", method, path, resp.Status)
	}
	return json.NewDecoder(resp.Body).Decode(out)
}
```

Then wire it in and select it:

```go
// cmd/loom/main.go
_ "github.com/jordanhubbard/loom/internal/tasks/hub"
```

```yaml
tasks:
  backends:
    hub:
      url: https://hub.example.com/api
      token_env: HUB_TOKEN
```

What this skeleton skips, and a real backend shouldn't:

- **Prefixes.** It trusts the hub to issue IDs that start with the project's prefix. If the tracker has its own numbering (an issue number, a Jira key), build the ID as `<prefix>-<native id>` the way the GitHub backend does.
- **Server-side filtering.** It lists every task in the project and filters locally. Push `Statuses` and `Tags` to the server once projects get large.
- **Comments.** It drops `Patch.Comment`. Post it to the tracker's discussion if there is one.

### Testing

Test the backend against a fake server (`httptest.NewServer`), the way `internal/tasks/github/github_test.go` does, and cover at least: create → get round trip, status and priority changes, list filtering, `ErrNotFound`, and a patch that only touches `Context`. To test code that uses `tasks.Service` without a tracker, bind a project to the memory backend:

```go
svc := tasks.NewService(tasks.Options{})
svc.SetBackend("proj", "proj", tasks.NewMemory("proj"))
```
