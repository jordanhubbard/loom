package engine

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"log"
	"os"
	"sync"
	"time"

	commonpb "go.temporal.io/api/common/v1"
	enumspb "go.temporal.io/api/enums/v1"
	"go.temporal.io/api/operatorservice/v1"
	"go.temporal.io/api/serviceerror"
	"go.temporal.io/api/workflowservice/v1"
	"go.temporal.io/sdk/activity"
	"go.temporal.io/sdk/client"
	"go.temporal.io/sdk/converter"
	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/worker"
	"google.golang.org/protobuf/types/known/durationpb"

	"github.com/jordanhubbard/loom/pkg/config"
)

// JobSpec schedules a background job.
type JobSpec struct {
	Name     string
	Every    time.Duration
	Timeout  time.Duration
	Run      Job
	Disabled bool
	// RunOnStart runs the job once when I start, instead of waiting a full
	// interval for its first tick.
	RunOnStart bool
}

// Engine is my connection to Temporal: workers, schedules, and the calls the
// API makes into running workflows.
type Engine struct {
	cfg    config.TemporalConfig
	opts   client.Options
	client client.Client
	acts   *Activities

	mu         sync.Mutex
	base       worker.Worker
	workspaces map[string]worker.Worker
	capacity   map[string]int
}

// New connects lazily: I start even if Temporal isn't up yet, and the SDK
// reconnects when it is.
func New(cfg config.TemporalConfig, acts *Activities) (*Engine, error) {
	if cfg.Host == "" {
		return nil, errors.New("temporal.host is empty")
	}
	if cfg.Namespace == "" {
		cfg.Namespace = "loom"
	}
	if cfg.TaskQueue == "" {
		cfg.TaskQueue = "loom"
	}
	if cfg.MaxConcurrentRuns < 1 {
		cfg.MaxConcurrentRuns = 3
	}
	opts := client.Options{HostPort: cfg.Host, Namespace: cfg.Namespace}
	if cfg.APIKeyEnv != "" {
		key := os.Getenv(cfg.APIKeyEnv)
		if key == "" {
			return nil, fmt.Errorf("temporal.api_key_env names %s, which is empty", cfg.APIKeyEnv)
		}
		opts.Credentials = client.NewAPIKeyStaticCredentials(key)
		opts.ConnectionOptions.TLS = &tls.Config{MinVersion: tls.VersionTLS12}
	}
	if cfg.TLSCertFile != "" {
		cert, err := tls.LoadX509KeyPair(cfg.TLSCertFile, cfg.TLSKeyFile)
		if err != nil {
			return nil, fmt.Errorf("temporal mTLS: %w", err)
		}
		opts.ConnectionOptions.TLS = &tls.Config{MinVersion: tls.VersionTLS12, Certificates: []tls.Certificate{cert}}
	}
	c, err := client.NewLazyClient(opts)
	if err != nil {
		return nil, err
	}
	acts.Temporal = c
	if acts.RunSlots == nil {
		acts.RunSlots = make(chan struct{}, cfg.MaxConcurrentRuns)
	}
	return &Engine{cfg: cfg, opts: opts, client: c, acts: acts, workspaces: map[string]worker.Worker{}, capacity: map[string]int{}}, nil
}

// Client exposes the Temporal client (tests, loomctl helpers).
func (e *Engine) Client() client.Client { return e.client }

// Namespace and TaskQueue report what I'm connected to.
func (e *Engine) Namespace() string { return e.cfg.Namespace }
func (e *Engine) TaskQueue() string { return e.cfg.TaskQueue }

// Start prepares the namespace, starts the shared worker and installs the
// schedules. It waits up to a few minutes for Temporal to come up.
func (e *Engine) Start(ctx context.Context, jobs []JobSpec) error {
	if err := e.waitForServer(ctx); err != nil {
		return err
	}
	if err := e.ensureNamespace(ctx); err != nil {
		return fmt.Errorf("namespace %s: %w", e.cfg.Namespace, err)
	}
	if err := e.ensureSearchAttributes(ctx); err != nil {
		// Visibility queries degrade; execution doesn't. Keep going.
		log.Printf("[Engine] could not register search attributes: %v", err)
	}

	if e.acts.Jobs == nil {
		e.acts.Jobs = map[string]Job{}
	}
	for _, j := range jobs {
		if !j.Disabled && j.Run != nil {
			e.acts.Jobs[j.Name] = j.Run
		}
	}

	w := worker.New(e.client, e.cfg.TaskQueue, worker.Options{})
	w.RegisterWorkflow(ProjectWorkflow)
	w.RegisterWorkflow(TaskWorkflow)
	w.RegisterWorkflow(JobWorkflow)
	w.RegisterWorkflow(RequestWorkflow)
	w.RegisterActivity(e.acts)
	if err := w.Start(); err != nil {
		return fmt.Errorf("start worker: %w", err)
	}
	e.mu.Lock()
	e.base = w
	e.mu.Unlock()

	if err := e.ensureSchedules(ctx, jobs); err != nil {
		return err
	}
	for _, j := range jobs {
		if j.RunOnStart && !j.Disabled && j.Run != nil {
			if err := e.TriggerJob(ctx, j.Name); err != nil {
				log.Printf("[Engine] could not run %s on start: %v", j.Name, err)
			}
		}
	}
	return nil
}

// Stop stops every worker and closes the client. Running workflows keep
// their state in Temporal and continue when I come back.
func (e *Engine) Stop() {
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, w := range e.workspaces {
		w.Stop()
	}
	if e.base != nil {
		e.base.Stop()
	}
	e.client.Close()
}

// AddProject starts the project's workspace worker and its ProjectWorkflow.
// Safe to call again (config reloads, new projects).
func (e *Engine) AddProject(ctx context.Context, projectID string, capacity int) error {
	if capacity < 1 {
		capacity = 1
	}
	e.mu.Lock()
	_, have := e.workspaces[projectID]
	e.capacity[projectID] = capacity
	e.mu.Unlock()
	if !have {
		w := worker.New(e.client, WorkspaceQueue(e.cfg.TaskQueue, projectID), worker.Options{
			// One run at a time per checkout.
			MaxConcurrentActivityExecutionSize: 1,
		})
		w.RegisterActivityWithOptions(e.acts.RunAgent, activityName("RunAgent"))
		w.RegisterActivityWithOptions(e.acts.PrepareWorkspace, activityName("PrepareWorkspace"))
		w.RegisterActivityWithOptions(e.acts.HandleRequest, activityName("HandleRequest"))
		if err := w.Start(); err != nil {
			return fmt.Errorf("workspace worker for %s: %w", projectID, err)
		}
		e.mu.Lock()
		e.workspaces[projectID] = w
		e.mu.Unlock()
	}
	return e.NotifyTasksChanged(ctx, projectID)
}

// RemoveProject stops a project's workflow and workspace worker. Its task
// workflows keep running and finish their current runs elsewhere if another
// Loom instance serves the project.
func (e *Engine) RemoveProject(ctx context.Context, projectID string) {
	e.mu.Lock()
	w := e.workspaces[projectID]
	delete(e.workspaces, projectID)
	delete(e.capacity, projectID)
	e.mu.Unlock()
	if w != nil {
		w.Stop()
	}
	_ = e.client.CancelWorkflow(ctx, ProjectWorkflowID(projectID), "")
}

// NotifyTasksChanged wakes the project's workflow, starting it if needed.
func (e *Engine) NotifyTasksChanged(ctx context.Context, projectID string) error {
	e.mu.Lock()
	capacity := e.capacity[projectID]
	e.mu.Unlock()
	if capacity < 1 {
		capacity = 1
	}
	_, err := e.client.SignalWithStartWorkflow(ctx, ProjectWorkflowID(projectID), SignalTasksChanged, nil,
		client.StartWorkflowOptions{
			TaskQueue:                e.cfg.TaskQueue,
			WorkflowIDConflictPolicy: enumspb.WORKFLOW_ID_CONFLICT_POLICY_USE_EXISTING,
			WorkflowIDReusePolicy:    enumspb.WORKFLOW_ID_REUSE_POLICY_ALLOW_DUPLICATE,
		},
		ProjectWorkflow, ProjectInput{ProjectID: projectID, Capacity: capacity, Limits: e.limits()})
	return err
}

func (e *Engine) limits() Limits {
	return Limits{RunTimeout: e.cfg.RunTimeout, HeartbeatTimeout: e.cfg.HeartbeatTimeout}.withDefaults()
}

// Decide delivers a decision to a task waiting on an escalation.
func (e *Engine) Decide(ctx context.Context, taskID string, d Decision) error {
	return e.client.SignalWorkflow(ctx, TaskWorkflowID(taskID), "", SignalDecision, d)
}

// Unblock releases a task blocked for a person.
func (e *Engine) Unblock(ctx context.Context, taskID string, u Unblock) error {
	return e.client.SignalWorkflow(ctx, TaskWorkflowID(taskID), "", SignalUnblock, u)
}

// Reassign moves a task to a named agent between runs.
func (e *Engine) Reassign(ctx context.Context, taskID string, r Reassign) (TaskState, error) {
	h, err := e.client.UpdateWorkflow(ctx, client.UpdateWorkflowOptions{
		WorkflowID:   TaskWorkflowID(taskID),
		UpdateName:   UpdateReassign,
		Args:         []interface{}{r},
		WaitForStage: client.WorkflowUpdateStageCompleted,
	})
	if err != nil {
		return TaskState{}, err
	}
	var st TaskState
	return st, h.Get(ctx, &st)
}

// TaskStatus queries a task workflow's live state.
func (e *Engine) TaskStatus(ctx context.Context, taskID string) (TaskState, error) {
	v, err := e.client.QueryWorkflow(ctx, TaskWorkflowID(taskID), "", QueryState)
	if err != nil {
		return TaskState{}, err
	}
	var st TaskState
	return st, v.Get(&st)
}

// ProjectStatus queries a project workflow's live state.
func (e *Engine) ProjectStatus(ctx context.Context, projectID string) (ProjectState, error) {
	v, err := e.client.QueryWorkflow(ctx, ProjectWorkflowID(projectID), "", QueryState)
	if err != nil {
		return ProjectState{}, err
	}
	var st ProjectState
	return st, v.Get(&st)
}

// WorkflowSummary is one row of ListTaskWorkflows.
type WorkflowSummary struct {
	WorkflowID string     `json:"workflow_id"`
	RunID      string     `json:"run_id"`
	Status     string     `json:"status"`
	TaskID     string     `json:"task_id"`
	ProjectID  string     `json:"project_id"`
	Phase      string     `json:"phase"`
	Owner      string     `json:"owner"`
	Due        *time.Time `json:"due,omitempty"`
	StartedAt  time.Time  `json:"started_at"`
	ClosedAt   *time.Time `json:"closed_at,omitempty"`
}

// ListTaskWorkflows runs a visibility query over task workflows. filter is
// an extra clause, e.g. `LoomPhase = "blocked"`; projectID narrows to one
// project.
func (e *Engine) ListTaskWorkflows(ctx context.Context, projectID, filter string, limit int) ([]WorkflowSummary, error) {
	q := `WorkflowType = "TaskWorkflow"`
	if projectID != "" {
		q += fmt.Sprintf(` AND %s = %q`, SAProject, projectID)
	}
	if filter != "" {
		q += " AND (" + filter + ")"
	}
	if limit <= 0 {
		limit = 100
	}
	resp, err := e.client.ListWorkflow(ctx, &workflowservice.ListWorkflowExecutionsRequest{
		Namespace: e.cfg.Namespace, Query: q, PageSize: int32(limit),
	})
	if err != nil {
		return nil, err
	}
	out := make([]WorkflowSummary, 0, len(resp.Executions))
	for _, x := range resp.Executions {
		s := WorkflowSummary{
			WorkflowID: x.GetExecution().GetWorkflowId(),
			RunID:      x.GetExecution().GetRunId(),
			Status:     x.GetStatus().String(),
			StartedAt:  x.GetStartTime().AsTime(),
		}
		if ct := x.GetCloseTime(); ct != nil {
			t := ct.AsTime()
			s.ClosedAt = &t
		}
		if sa := x.GetSearchAttributes(); sa != nil {
			for k, p := range sa.GetIndexedFields() {
				var v interface{}
				_ = converterFromPayload(p, &v)
				switch k {
				case SATaskID:
					s.TaskID = firstString(v)
				case SAProject:
					s.ProjectID = firstString(v)
				case SAPhase:
					s.Phase = firstString(v)
				case SAOwner:
					s.Owner = firstString(v)
				case SADue:
					if t, err := time.Parse(time.RFC3339Nano, firstString(v)); err == nil {
						s.Due = &t
					}
				}
			}
		}
		out = append(out, s)
	}
	return out, nil
}

func (e *Engine) waitForServer(ctx context.Context) error {
	deadline := time.Now().Add(3 * time.Minute)
	for {
		cctx, cancel := context.WithTimeout(ctx, 5*time.Second)
		_, err := e.client.CheckHealth(cctx, &client.CheckHealthRequest{})
		cancel()
		if err == nil {
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("temporal at %s is not reachable: %w", e.cfg.Host, err)
		}
		log.Printf("[Engine] waiting for Temporal at %s: %v", e.cfg.Host, err)
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(5 * time.Second):
		}
	}
}

func (e *Engine) ensureNamespace(ctx context.Context) error {
	o := e.opts
	o.Namespace = ""
	nc, err := client.NewNamespaceClient(o)
	if err != nil {
		return err
	}
	defer nc.Close()
	if _, err := nc.Describe(ctx, e.cfg.Namespace); err != nil {
		err = nc.Register(ctx, &workflowservice.RegisterNamespaceRequest{
			Namespace:                        e.cfg.Namespace,
			Description:                      "Loom tasks, projects and scheduled jobs",
			WorkflowExecutionRetentionPeriod: durationpb.New(30 * 24 * time.Hour),
		})
		var exists *serviceerror.NamespaceAlreadyExists
		if err != nil && !errors.As(err, &exists) {
			return err
		}
	}
	// Describe reads the database, so it sees a new namespace at once. The
	// frontend serves namespaced calls from a cache that refreshes every few
	// seconds, so I wait until a namespaced call works.
	deadline := time.Now().Add(time.Minute)
	for {
		_, err := e.client.OperatorService().ListSearchAttributes(ctx,
			&operatorservice.ListSearchAttributesRequest{Namespace: e.cfg.Namespace})
		var nf *serviceerror.NamespaceNotFound
		if err == nil || !errors.As(err, &nf) {
			return err
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("registered, but still not usable after a minute: %w", err)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Second):
		}
	}
}

func (e *Engine) ensureSearchAttributes(ctx context.Context) error {
	op := e.client.OperatorService()
	have, err := op.ListSearchAttributes(ctx, &operatorservice.ListSearchAttributesRequest{Namespace: e.cfg.Namespace})
	if err != nil {
		return err
	}
	missing := map[string]enumspb.IndexedValueType{}
	for k, v := range searchAttributeTypes {
		if _, ok := have.GetCustomAttributes()[k]; !ok {
			missing[k] = v
		}
	}
	if len(missing) == 0 {
		return nil
	}
	_, err = op.AddSearchAttributes(ctx, &operatorservice.AddSearchAttributesRequest{
		Namespace: e.cfg.Namespace, SearchAttributes: missing,
	})
	var exists *serviceerror.AlreadyExists
	if errors.As(err, &exists) {
		return nil
	}
	return err
}

// ScheduleID names a job's schedule.
func ScheduleID(job string) string { return "loom-job-" + job }

// TriggerJob runs a scheduled job now, outside its interval. If a run is in
// progress, one more runs after it, so a trigger is never lost.
func (e *Engine) TriggerJob(ctx context.Context, name string) error {
	return e.client.ScheduleClient().GetHandle(ctx, ScheduleID(name)).Trigger(ctx, client.ScheduleTriggerOptions{
		Overlap: enumspb.SCHEDULE_OVERLAP_POLICY_BUFFER_ONE,
	})
}

func (e *Engine) ensureSchedules(ctx context.Context, jobs []JobSpec) error {
	sc := e.client.ScheduleClient()
	for _, j := range jobs {
		id := ScheduleID(j.Name)
		h := sc.GetHandle(ctx, id)
		if j.Disabled || j.Run == nil || j.Every <= 0 {
			if err := h.Delete(ctx); err != nil {
				var nf *serviceerror.NotFound
				if !errors.As(err, &nf) {
					log.Printf("[Engine] removing schedule %s: %v", id, err)
				}
			}
			continue
		}
		spec := client.ScheduleSpec{Intervals: []client.ScheduleIntervalSpec{{Every: j.Every}}}
		action := &client.ScheduleWorkflowAction{
			ID:        "job/" + j.Name,
			Workflow:  JobWorkflow,
			Args:      []interface{}{j.Name, j.Timeout},
			TaskQueue: e.cfg.TaskQueue,
		}
		_, err := sc.Create(ctx, client.ScheduleOptions{
			ID:            id,
			Spec:          spec,
			Action:        action,
			Overlap:       enumspb.SCHEDULE_OVERLAP_POLICY_SKIP,
			CatchupWindow: j.Every,
		})
		if err == nil {
			continue
		}
		if !errors.Is(err, temporal.ErrScheduleAlreadyRunning) {
			return fmt.Errorf("schedule %s: %w", id, err)
		}
		// Exists: bring its interval and arguments up to date.
		if err := h.Update(ctx, client.ScheduleUpdateOptions{
			DoUpdate: func(in client.ScheduleUpdateInput) (*client.ScheduleUpdate, error) {
				s := in.Description.Schedule
				s.Spec = &spec
				s.Action = action
				s.Policy.Overlap = enumspb.SCHEDULE_OVERLAP_POLICY_SKIP
				return &client.ScheduleUpdate{Schedule: &s}, nil
			},
		}); err != nil {
			return fmt.Errorf("update schedule %s: %w", id, err)
		}
	}
	return nil
}

// activityName keeps workspace registrations under the same name the
// workflow uses for a.RunAgent.
func activityName(name string) activity.RegisterOptions { return activity.RegisterOptions{Name: name} }

func converterFromPayload(p *commonpb.Payload, v interface{}) error {
	return converter.GetDefaultDataConverter().FromPayload(p, v)
}

// firstString unwraps a keyword (string) or keyword-list ([]interface{}).
func firstString(v interface{}) string {
	switch x := v.(type) {
	case string:
		return x
	case []interface{}:
		if len(x) > 0 {
			if s, ok := x[0].(string); ok {
				return s
			}
		}
	}
	return ""
}
