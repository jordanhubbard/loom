// Package tasks is my virtual task layer. A models.Task carries every
// attribute I need to schedule and track work (status, priority, owner,
// deadline, tags, dependencies, context). Where the task physically lives is
// a Backend's business: a central tracker that every Loom project shares as
// its single source of truth. GitHub Issues is the default.
//
// I keep no task storage of my own. Local-only stores (files in a repo,
// per-machine databases) are not backends: two Loom instances could not
// agree on what's open.
package tasks

import (
	"context"
	"errors"
	"time"

	"github.com/jordanhubbard/loom/pkg/models"
)

var (
	// ErrNotFound is returned when a backend has no task with the given ID.
	ErrNotFound = errors.New("task not found")
	// ErrAlreadyClaimed is returned when another agent owns the task.
	ErrAlreadyClaimed = errors.New("task already claimed")
	// ErrNoBackend is returned when a project has no usable backend.
	ErrNoBackend = errors.New("no task backend for project")
)

// Backend is a central task tracker. Implementations must be safe for
// concurrent use and must persist every write on the remote server before
// returning; I treat the backend as the source of truth and my cache as
// disposable.
type Backend interface {
	// Name identifies the backend kind ("github", "memory", ...).
	Name() string
	// Create stores a new task and returns it with its backend-assigned ID,
	// URL and timestamps filled in. t.ProjectID is set by the caller.
	Create(ctx context.Context, t *models.Task) (*models.Task, error)
	// Get returns one task or ErrNotFound.
	Get(ctx context.Context, id string) (*models.Task, error)
	// List returns tasks matching the filter.
	List(ctx context.Context, f Filter) ([]*models.Task, error)
	// Update applies a patch and returns the task as stored.
	Update(ctx context.Context, id string, p Patch) (*models.Task, error)
}

// ChangeLinker is implemented by backends that can attach a code change
// (a pull request, a merge request) to a task, so the tracker shows the
// work that delivered it.
type ChangeLinker interface {
	LinkChange(ctx context.Context, id, changeURL string) error
}

// CloseReferencer is implemented by backends whose code host closes a task
// when a change that mentions it merges (GitHub's "Closes #123").
type CloseReferencer interface {
	CloseReference(id string) (string, error)
}

// Filter narrows List. Zero values mean "any".
type Filter struct {
	ProjectID  string
	Statuses   []models.TaskStatus // empty = every status except closed
	AllStatus  bool                // include closed tasks too
	Type       string
	AssignedTo *string // nil = any; pointer to "" = unassigned
	Tags       []string
	Limit      int
}

// Patch is a partial update. Nil fields are left unchanged.
type Patch struct {
	Title       *string
	Description *string
	Type        *string
	Status      *models.TaskStatus
	Priority    *models.TaskPriority
	AssignedTo  *string
	Tags        *[]string // replaces the whole set
	Parent      *string
	BlockedBy   *[]string // replaces the whole set
	Blocks      *[]string
	RelatedTo   *[]string
	Children    *[]string
	DueDate     *time.Time
	ClearDue    bool
	// Context entries are merged in; an empty value deletes the key.
	Context map[string]string
	// Comment, when set, is posted to the task's discussion along with the
	// update (closing reasons, run summaries). Backends without comments
	// may append it to the description or drop it.
	Comment string
}

// IsEmpty reports whether the patch changes nothing.
func (p Patch) IsEmpty() bool {
	return p.Title == nil && p.Description == nil && p.Type == nil && p.Status == nil &&
		p.Priority == nil && p.AssignedTo == nil && p.Tags == nil && p.Parent == nil &&
		p.BlockedBy == nil && p.Blocks == nil && p.RelatedTo == nil && p.Children == nil &&
		p.DueDate == nil && !p.ClearDue && len(p.Context) == 0 && p.Comment == ""
}

// Apply writes the patch onto t in place. Backends that hold whole task
// records (memory, document stores) use it so the merge rules live in one
// place.
func (p Patch) Apply(t *models.Task) {
	if p.Title != nil {
		t.Title = *p.Title
	}
	if p.Description != nil {
		t.Description = *p.Description
	}
	if p.Type != nil {
		t.Type = *p.Type
	}
	if p.Status != nil {
		t.Status = *p.Status
		if *p.Status == models.TaskStatusClosed {
			if t.ClosedAt == nil {
				now := time.Now()
				t.ClosedAt = &now
			}
		} else {
			t.ClosedAt = nil
		}
	}
	if p.Priority != nil {
		t.Priority = *p.Priority
	}
	if p.AssignedTo != nil {
		t.AssignedTo = *p.AssignedTo
	}
	if p.Tags != nil {
		t.Tags = append([]string(nil), (*p.Tags)...)
	}
	if p.Parent != nil {
		t.Parent = *p.Parent
	}
	if p.BlockedBy != nil {
		t.BlockedBy = append([]string(nil), (*p.BlockedBy)...)
	}
	if p.Blocks != nil {
		t.Blocks = append([]string(nil), (*p.Blocks)...)
	}
	if p.RelatedTo != nil {
		t.RelatedTo = append([]string(nil), (*p.RelatedTo)...)
	}
	if p.Children != nil {
		t.Children = append([]string(nil), (*p.Children)...)
	}
	if p.ClearDue {
		t.DueDate = nil
	} else if p.DueDate != nil {
		d := *p.DueDate
		t.DueDate = &d
	}
	if len(p.Context) > 0 {
		if t.Context == nil {
			t.Context = map[string]string{}
		}
		for k, v := range p.Context {
			if v == "" {
				delete(t.Context, k)
			} else {
				t.Context[k] = v
			}
		}
	}
	t.UpdatedAt = time.Now()
}

// Matches reports whether t passes the filter. Backends that filter in
// memory use it; remote backends may push some of it to the server and use
// this for the rest.
func (f Filter) Matches(t *models.Task) bool {
	if f.ProjectID != "" && t.ProjectID != f.ProjectID {
		return false
	}
	if len(f.Statuses) > 0 {
		ok := false
		for _, s := range f.Statuses {
			if t.Status == s {
				ok = true
				break
			}
		}
		if !ok {
			return false
		}
	} else if !f.AllStatus && t.Status == models.TaskStatusClosed {
		return false
	}
	if f.Type != "" && t.Type != f.Type {
		return false
	}
	if f.AssignedTo != nil && t.AssignedTo != *f.AssignedTo {
		return false
	}
	for _, want := range f.Tags {
		found := false
		for _, have := range t.Tags {
			if have == want {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}

// BackendConfig is what a factory gets to build a backend for one project.
type BackendConfig struct {
	// Project is the project the backend serves.
	Project *models.Project
	// Options are the backend's settings from config.yaml
	// (tasks.backends.<name>) merged with the project's overrides.
	Options map[string]string
}

// Factory builds a backend for a project.
type Factory func(cfg BackendConfig) (Backend, error)
