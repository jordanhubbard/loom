package tasks

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/jordanhubbard/loom/pkg/models"
)

// Options configures a Service.
type Options struct {
	// DefaultBackend is used for projects that don't name one. Empty means
	// DefaultBackend ("github").
	DefaultBackend string
	// BackendOptions holds per-backend settings from config.yaml
	// (tasks.backends.<name>.*).
	BackendOptions map[string]map[string]string
	// CacheTTL is how long a project's open-task list is served from memory
	// before I ask the backend again. Writes update the cache immediately.
	// Zero means 30s.
	CacheTTL time.Duration
	// CallTimeout bounds each backend call. Zero means 30s.
	CallTimeout time.Duration
}

type binding struct {
	backend Backend
	prefix  string
}

// Service is the only thing the rest of Loom talks to about tasks. It routes
// each project to its backend, caches open tasks so the scheduler's tick
// doesn't hammer a remote tracker, and implements the scheduling semantics
// (claim, ready, dependencies) on top of the plain Backend CRUD.
type Service struct {
	opts Options

	mu       sync.RWMutex
	projects map[string]*binding     // projectID → backend
	cache    map[string]*models.Task // taskID → last known state
	owner    map[string]string       // taskID → projectID
	listedAt map[string]time.Time    // projectID → last full list
	edges    []models.Edge
}

// NewService returns an empty service. Attach projects before use.
func NewService(opts Options) *Service {
	if opts.DefaultBackend == "" {
		opts.DefaultBackend = DefaultBackend
	}
	if opts.CacheTTL == 0 {
		opts.CacheTTL = 30 * time.Second
	}
	if opts.CallTimeout == 0 {
		opts.CallTimeout = 30 * time.Second
	}
	return &Service{
		opts:     opts,
		projects: map[string]*binding{},
		cache:    map[string]*models.Task{},
		owner:    map[string]string{},
		listedAt: map[string]time.Time{},
	}
}

// AttachProject builds the project's backend from its settings. The project
// picks a backend with Project.TaskBackend; options come from config.yaml,
// overridden by Project.TaskBackendOptions.
func (s *Service) AttachProject(p *models.Project) error {
	if p == nil || p.ID == "" {
		return errors.New("tasks: project without an ID")
	}
	name := p.TaskBackend
	if name == "" {
		name = s.opts.DefaultBackend
	}
	opts := map[string]string{}
	for k, v := range s.opts.BackendOptions[name] {
		opts[k] = v
	}
	for k, v := range p.TaskBackendOptions {
		opts[k] = v
	}
	b, err := Build(name, BackendConfig{Project: p, Options: opts})
	if err != nil {
		return fmt.Errorf("project %s: %w", p.ID, err)
	}
	s.SetBackend(p.ID, prefixFor(p, opts), b)
	return nil
}

func prefixFor(p *models.Project, opts map[string]string) string {
	if v := opts["prefix"]; v != "" {
		return v
	}
	if p.TaskPrefix != "" {
		return p.TaskPrefix
	}
	return p.ID
}

// SetBackend binds a project to a ready-made backend. Tests and embedders
// use it; production code goes through AttachProject.
func (s *Service) SetBackend(projectID, prefix string, b Backend) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if prefix == "" {
		prefix = projectID
	}
	s.projects[projectID] = &binding{backend: b, prefix: prefix}
	delete(s.listedAt, projectID)
}

// DetachProject forgets a project and its cached tasks.
func (s *Service) DetachProject(projectID string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.projects, projectID)
	delete(s.listedAt, projectID)
	for id, pid := range s.owner {
		if pid == projectID {
			delete(s.owner, id)
			delete(s.cache, id)
		}
	}
}

// Reset detaches every project and drops the cache.
func (s *Service) Reset() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.projects = map[string]*binding{}
	s.cache = map[string]*models.Task{}
	s.owner = map[string]string{}
	s.listedAt = map[string]time.Time{}
	s.edges = nil
}

// Projects lists attached project IDs.
func (s *Service) Projects() []string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]string, 0, len(s.projects))
	for id := range s.projects {
		out = append(out, id)
	}
	sort.Strings(out)
	return out
}

// BackendName reports which backend a project uses ("" if not attached).
func (s *Service) BackendName(projectID string) string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if b := s.projects[projectID]; b != nil {
		return b.backend.Name()
	}
	return ""
}

// Refresh drops a project's cache so the next read goes to the backend.
// An empty projectID refreshes everything.
func (s *Service) Refresh(projectID string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if projectID == "" {
		s.listedAt = map[string]time.Time{}
		return
	}
	delete(s.listedAt, projectID)
}

func (s *Service) ctx() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), s.opts.CallTimeout)
}

func (s *Service) backend(projectID string) (*binding, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	b := s.projects[projectID]
	if b == nil {
		return nil, fmt.Errorf("%w %q", ErrNoBackend, projectID)
	}
	return b, nil
}

// projectOf finds the project that owns a task ID: from the cache, else by
// the longest matching "<prefix>-" among attached projects.
func (s *Service) projectOf(id string) (string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if pid, ok := s.owner[id]; ok {
		return pid, nil
	}
	best, bestLen := "", -1
	for pid, b := range s.projects {
		if strings.HasPrefix(id, b.prefix+"-") && len(b.prefix) > bestLen {
			best, bestLen = pid, len(b.prefix)
		}
	}
	if best == "" {
		return "", fmt.Errorf("%w: %s (no attached project claims this ID)", ErrNotFound, id)
	}
	return best, nil
}

func (s *Service) remember(t *models.Task) {
	if t == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	cp := *t
	s.cache[t.ID] = &cp
	s.owner[t.ID] = t.ProjectID
}

// Create stores a new task in its project's backend.
func (s *Service) Create(t *models.Task) (*models.Task, error) {
	if t == nil || t.ProjectID == "" {
		return nil, errors.New("tasks: create needs a project_id")
	}
	if strings.TrimSpace(t.Title) == "" {
		return nil, errors.New("tasks: create needs a title")
	}
	b, err := s.backend(t.ProjectID)
	if err != nil {
		return nil, err
	}
	if t.Status == "" {
		t.Status = models.TaskStatusOpen
	}
	if t.Type == "" {
		t.Type = "task"
	}
	ctx, cancel := s.ctx()
	defer cancel()
	out, err := b.backend.Create(ctx, t)
	if err != nil {
		return nil, fmt.Errorf("create task in %s: %w", b.backend.Name(), err)
	}
	out.ProjectID = t.ProjectID
	s.remember(out)
	return out, nil
}

// CreateTask is the short form most callers want.
func (s *Service) CreateTask(title, description string, priority models.TaskPriority, taskType, projectID string) (*models.Task, error) {
	return s.Create(&models.Task{
		Title:       title,
		Description: description,
		Priority:    priority,
		Type:        taskType,
		ProjectID:   projectID,
	})
}

// GetTask returns a task, from cache when the project's list is fresh.
func (s *Service) GetTask(id string) (*models.Task, error) {
	pid, err := s.projectOf(id)
	if err != nil {
		return nil, err
	}
	s.mu.RLock()
	fresh := time.Since(s.listedAt[pid]) < s.opts.CacheTTL
	cached := s.cache[id]
	s.mu.RUnlock()
	if fresh && cached != nil {
		cp := *cached
		return &cp, nil
	}
	return s.fetch(pid, id)
}

func (s *Service) fetch(projectID, id string) (*models.Task, error) {
	b, err := s.backend(projectID)
	if err != nil {
		return nil, err
	}
	ctx, cancel := s.ctx()
	defer cancel()
	t, err := b.backend.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	t.ProjectID = projectID
	s.remember(t)
	return t, nil
}

// List returns tasks matching f across one project (f.ProjectID) or all.
// Open-task lists are served from cache within CacheTTL; anything that
// asks for closed tasks goes to the backend.
func (s *Service) List(f Filter) ([]*models.Task, error) {
	pids := []string{f.ProjectID}
	if f.ProjectID == "" {
		pids = s.Projects()
	}
	var out []*models.Task
	var errs []error
	for _, pid := range pids {
		ts, err := s.listProject(pid, f)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		out = append(out, ts...)
	}
	if len(out) == 0 && len(errs) > 0 {
		return nil, errors.Join(errs...)
	}
	return out, nil
}

func wantsClosed(f Filter) bool {
	if f.AllStatus {
		return true
	}
	for _, st := range f.Statuses {
		if st == models.TaskStatusClosed {
			return true
		}
	}
	return false
}

func (s *Service) listProject(pid string, f Filter) ([]*models.Task, error) {
	b, err := s.backend(pid)
	if err != nil {
		return nil, err
	}
	pf := f
	pf.ProjectID = pid

	if wantsClosed(pf) {
		ctx, cancel := s.ctx()
		defer cancel()
		ts, err := b.backend.List(ctx, pf)
		if err != nil {
			return nil, err
		}
		for _, t := range ts {
			t.ProjectID = pid
			s.remember(t)
		}
		return ts, nil
	}

	if err := s.ensureListed(pid, b); err != nil {
		return nil, err
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	var out []*models.Task
	for id, t := range s.cache {
		if s.owner[id] != pid || !pf.Matches(t) {
			continue
		}
		cp := *t
		out = append(out, &cp)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	if pf.Limit > 0 && len(out) > pf.Limit {
		out = out[:pf.Limit]
	}
	return out, nil
}

// ensureListed refreshes a project's open tasks if the cache is stale.
func (s *Service) ensureListed(pid string, b *binding) error {
	s.mu.RLock()
	fresh := time.Since(s.listedAt[pid]) < s.opts.CacheTTL
	s.mu.RUnlock()
	if fresh {
		return nil
	}
	ctx, cancel := s.ctx()
	defer cancel()
	ts, err := b.backend.List(ctx, Filter{ProjectID: pid})
	if err != nil {
		return fmt.Errorf("list tasks for %s from %s: %w", pid, b.backend.Name(), err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	// Drop this project's open entries; anything not returned was closed
	// or deleted elsewhere.
	for id, t := range s.cache {
		if s.owner[id] == pid && t.Status != models.TaskStatusClosed {
			delete(s.cache, id)
		}
	}
	for _, t := range ts {
		t.ProjectID = pid
		cp := *t
		s.cache[t.ID] = &cp
		s.owner[t.ID] = pid
	}
	s.listedAt[pid] = time.Now()
	return nil
}

// Update applies a patch through the backend and refreshes the cache.
func (s *Service) Update(id string, p Patch) (*models.Task, error) {
	pid, err := s.projectOf(id)
	if err != nil {
		return nil, err
	}
	b, err := s.backend(pid)
	if err != nil {
		return nil, err
	}
	if p.IsEmpty() {
		return s.GetTask(id)
	}
	ctx, cancel := s.ctx()
	defer cancel()
	t, err := b.backend.Update(ctx, id, p)
	if err != nil {
		return nil, fmt.Errorf("update task %s in %s: %w", id, b.backend.Name(), err)
	}
	t.ProjectID = pid
	s.remember(t)
	return t, nil
}

// UpdateTask applies a field map (the shape the API and agent actions
// speak). Unknown keys are an error, not silently dropped.
func (s *Service) UpdateTask(id string, updates map[string]interface{}) error {
	p, err := PatchFromMap(updates)
	if err != nil {
		return err
	}
	_, err = s.Update(id, p)
	return err
}

// ClaimTask gives a task to an agent and marks it in progress. It re-reads
// the task from the backend first, so a claim made by another Loom instance
// is seen; the backend has no compare-and-swap, so two claims inside one
// round trip can still race and the later one wins.
func (s *Service) ClaimTask(id, agentID string) error {
	pid, err := s.projectOf(id)
	if err != nil {
		return err
	}
	cur, err := s.fetch(pid, id)
	if err != nil {
		return err
	}
	if cur.AssignedTo != "" && cur.AssignedTo != agentID {
		return fmt.Errorf("%w: %s is held by %s", ErrAlreadyClaimed, id, cur.AssignedTo)
	}
	st := models.TaskStatusInProgress
	_, err = s.Update(id, Patch{AssignedTo: &agentID, Status: &st})
	return err
}

// ReassignTask moves a task to another agent.
func (s *Service) ReassignTask(id, newAgentID, _ string) error {
	st := models.TaskStatusInProgress
	_, err := s.Update(id, Patch{AssignedTo: &newAgentID, Status: &st})
	return err
}

// AddDependency records a relationship between two tasks in the same
// tracker: "blocks" (parentID blocks childID), "parent" or "related".
func (s *Service) AddDependency(childID, parentID, relationship string) error {
	child, err := s.GetTask(childID)
	if err != nil {
		return fmt.Errorf("child %s: %w", childID, err)
	}
	parent, err := s.GetTask(parentID)
	if err != nil {
		return fmt.Errorf("parent %s: %w", parentID, err)
	}
	var cp, pp Patch
	switch relationship {
	case "blocks":
		cp.BlockedBy = addOnce(child.BlockedBy, parentID)
		pp.Blocks = addOnce(parent.Blocks, childID)
		if child.Status == models.TaskStatusInProgress {
			st := models.TaskStatusBlocked
			cp.Status = &st
		}
	case "parent":
		cp.Parent = &parentID
		pp.Children = addOnce(parent.Children, childID)
	case "related":
		cp.RelatedTo = addOnce(child.RelatedTo, parentID)
		pp.RelatedTo = addOnce(parent.RelatedTo, childID)
	default:
		return fmt.Errorf("unknown relationship %q (want blocks, parent or related)", relationship)
	}
	if _, err := s.Update(childID, cp); err != nil {
		return err
	}
	if _, err := s.Update(parentID, pp); err != nil {
		return err
	}
	s.mu.Lock()
	s.edges = append(s.edges, models.Edge{From: childID, To: parentID, Relationship: relationship})
	s.mu.Unlock()
	return nil
}

func addOnce(list []string, v string) *[]string {
	out := append([]string(nil), list...)
	for _, x := range out {
		if x == v {
			return &out
		}
	}
	out = append(out, v)
	return &out
}

// UnblockTask removes one blocker from a task.
func (s *Service) UnblockTask(id, blockerID string) error {
	t, err := s.GetTask(id)
	if err != nil {
		return err
	}
	var rest []string
	for _, b := range t.BlockedBy {
		if b != blockerID {
			rest = append(rest, b)
		}
	}
	p := Patch{BlockedBy: &rest}
	if len(rest) == 0 && t.Status == models.TaskStatusBlocked {
		st := models.TaskStatusOpen
		p.Status = &st
	}
	_, err = s.Update(id, p)
	return err
}

// GetReadyTasks returns open or in-progress tasks whose blockers are all
// closed. A blocker I can't find counts as resolved: it was closed or
// deleted in the tracker. A project with no tracker has no ready work; the
// scheduler polls every project, and project readiness reports the missing
// tracker once instead of an error on every tick.
func (s *Service) GetReadyTasks(projectID string) ([]*models.Task, error) {
	ts, err := s.List(Filter{
		ProjectID: projectID,
		Statuses:  []models.TaskStatus{models.TaskStatusOpen, models.TaskStatusInProgress},
	})
	if errors.Is(err, ErrNoBackend) {
		return []*models.Task{}, nil
	}
	if err != nil {
		return nil, err
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	ready := make([]*models.Task, 0, len(ts))
	for _, t := range ts {
		blocked := false
		for _, bid := range t.BlockedBy {
			if b, ok := s.cache[bid]; ok && b.Status != models.TaskStatusClosed {
				blocked = true
				break
			}
		}
		if !blocked {
			ready = append(ready, t)
		}
	}
	return ready, nil
}

// GetWorkGraph returns a project's open tasks and the edges between them.
func (s *Service) GetWorkGraph(projectID string) (*models.WorkGraph, error) {
	ts, err := s.List(Filter{ProjectID: projectID})
	if err != nil {
		return nil, err
	}
	g := &models.WorkGraph{Tasks: map[string]*models.Task{}, UpdatedAt: time.Now()}
	for _, t := range ts {
		g.Tasks[t.ID] = t
	}
	add := func(from, to, rel string) {
		if _, ok := g.Tasks[from]; !ok {
			return
		}
		if _, ok := g.Tasks[to]; !ok {
			return
		}
		g.Edges = append(g.Edges, models.Edge{From: from, To: to, Relationship: rel})
	}
	for _, t := range ts {
		for _, b := range t.BlockedBy {
			add(t.ID, b, "blocks")
		}
		if t.Parent != "" {
			add(t.ID, t.Parent, "parent")
		}
		for _, r := range t.RelatedTo {
			if t.ID < r {
				add(t.ID, r, "related")
			}
		}
	}
	return g, nil
}

// LinkChange attaches a pull request (or equivalent) to a task when the
// backend supports it. It is a no-op otherwise.
func (s *Service) LinkChange(id, changeURL string) error {
	pid, err := s.projectOf(id)
	if err != nil {
		return err
	}
	b, err := s.backend(pid)
	if err != nil {
		return err
	}
	l, ok := b.backend.(ChangeLinker)
	if !ok {
		return nil
	}
	ctx, cancel := s.ctx()
	defer cancel()
	return l.LinkChange(ctx, id, changeURL)
}

// CloseReference returns the text a change description should carry so
// that merging it closes the task, or "" when the backend has no such
// convention.
func (s *Service) CloseReference(id string) string {
	pid, err := s.projectOf(id)
	if err != nil {
		return ""
	}
	b, err := s.backend(pid)
	if err != nil {
		return ""
	}
	cr, ok := b.backend.(CloseReferencer)
	if !ok {
		return ""
	}
	ref, err := cr.CloseReference(id)
	if err != nil {
		return ""
	}
	return ref
}
