package tasks

import (
	"context"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jordanhubbard/loom/pkg/models"
)

// Memory is an in-process backend for tests and throwaway local runs. It is
// NOT a source of truth: nothing survives a restart and no other Loom
// instance can see it. Select it explicitly with `tasks.backend: memory`.
type Memory struct {
	prefix string
	mu     sync.Mutex
	next   int
	tasks  map[string]*models.Task
}

func init() {
	Register("memory", func(cfg BackendConfig) (Backend, error) {
		p := cfg.Options["prefix"]
		if p == "" && cfg.Project != nil {
			p = cfg.Project.TaskPrefix
			if p == "" {
				p = cfg.Project.ID
			}
		}
		return NewMemory(p), nil
	})
}

// NewMemory returns an empty in-memory backend whose IDs are "<prefix>-<n>".
func NewMemory(prefix string) *Memory {
	return &Memory{prefix: prefix, tasks: map[string]*models.Task{}}
}

func (m *Memory) Name() string { return "memory" }

func (m *Memory) Create(_ context.Context, t *models.Task) (*models.Task, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.next++
	cp := *t
	if cp.ID == "" {
		cp.ID = m.prefix + "-" + strconv.Itoa(m.next)
	} else if _, dup := m.tasks[cp.ID]; dup {
		return nil, fmt.Errorf("task %s already exists", cp.ID)
	}
	now := time.Now()
	cp.CreatedAt, cp.UpdatedAt = now, now
	if cp.Status == "" {
		cp.Status = models.TaskStatusOpen
	}
	cp.Context = cloneMap(cp.Context)
	m.tasks[cp.ID] = &cp
	out := cp
	out.Context = cloneMap(cp.Context)
	return &out, nil
}

func (m *Memory) Get(_ context.Context, id string) (*models.Task, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	t, ok := m.tasks[id]
	if !ok {
		return nil, fmt.Errorf("%w: %s", ErrNotFound, id)
	}
	cp := *t
	cp.Context = cloneMap(t.Context)
	return &cp, nil
}

func (m *Memory) List(_ context.Context, f Filter) ([]*models.Task, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []*models.Task
	for _, t := range m.tasks {
		if f.Matches(t) {
			cp := *t
			cp.Context = cloneMap(t.Context)
			out = append(out, &cp)
		}
	}
	sort.Slice(out, func(i, j int) bool { return idLess(out[i].ID, out[j].ID) })
	if f.Limit > 0 && len(out) > f.Limit {
		out = out[:f.Limit]
	}
	return out, nil
}

func (m *Memory) Update(_ context.Context, id string, p Patch) (*models.Task, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	t, ok := m.tasks[id]
	if !ok {
		return nil, fmt.Errorf("%w: %s", ErrNotFound, id)
	}
	p.Apply(t)
	if p.Comment != "" {
		if t.Context == nil {
			t.Context = map[string]string{}
		}
		t.Context["last_comment"] = p.Comment
	}
	cp := *t
	cp.Context = cloneMap(t.Context)
	return &cp, nil
}

func cloneMap(m map[string]string) map[string]string {
	if m == nil {
		return nil
	}
	out := make(map[string]string, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

// idLess orders "<prefix>-<n>" IDs numerically when the prefixes match.
func idLess(a, b string) bool {
	ai, bi := strings.LastIndexByte(a, '-'), strings.LastIndexByte(b, '-')
	if ai > 0 && bi > 0 && a[:ai] == b[:bi] {
		an, aerr := strconv.Atoi(a[ai+1:])
		bn, berr := strconv.Atoi(b[bi+1:])
		if aerr == nil && berr == nil {
			return an < bn
		}
	}
	return a < b
}
