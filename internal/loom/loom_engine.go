package loom

import (
	"context"
	"errors"
	"fmt"
	"log"
	"time"

	"github.com/jordanhubbard/loom/internal/engine"
	"github.com/jordanhubbard/loom/internal/taskexecutor"
	"github.com/jordanhubbard/loom/pkg/models"
)

// StartEngine connects to Temporal and starts everything that used to run
// on goroutine tickers: a ProjectWorkflow per project (which starts a
// TaskWorkflow per ready task), and Schedules for maintenance, motivations,
// agent reviews and any extra jobs the caller passes.
//
// With temporal.host empty I start nothing and say so: there is no second
// scheduler to fall back to.
func (a *Loom) StartEngine(ctx context.Context, extra []engine.JobSpec) error {
	if a.config.Temporal.Host == "" {
		log.Printf("[Engine] temporal.host is empty: I won't run any tasks or scheduled jobs")
		return nil
	}

	exec := taskexecutor.New(a.providerRegistry, a.taskService, a.actionRouter, a.projectManager, a.database)
	if a.personaManager != nil {
		exec.SetPersonaManager(a.personaManager)
	}
	exec.SetCEOEscalator(loomCEOEscalator{app: a})
	if a.agentManager != nil {
		exec.SetAgentManager(a.agentManager)
	}
	if a.orgChartManager != nil {
		exec.SetOrgChart(taskexecutor.NewOrgChartAdapter(a.orgChartManager))
	}

	acts := &engine.Activities{
		Tasks:     a.taskService,
		Runner:    exec,
		DueDate:   exec.ProjectDueDate,
		Order:     taskexecutor.SortByUrgency,
		Workspace: a.prepareWorkspace,
		Requests:  a.requestHandlers(),
	}
	eng, err := engine.New(a.config.Temporal, acts)
	if err != nil {
		return err
	}

	jobs := []engine.JobSpec{
		{Name: "maintenance", Every: time.Minute, Timeout: 5 * time.Minute, Run: a.RunMaintenance},
		{Name: jobProviderHealth, Every: time.Minute, Timeout: 5 * time.Minute, Run: a.ProbeProviders, RunOnStart: true},
	}
	if a.connectorManager != nil {
		jobs = append(jobs, engine.JobSpec{
			Name: "connector-health", Every: 30 * time.Second, Timeout: time.Minute, Run: a.connectorManager.CheckHealth,
		})
	}
	if a.consensusManager != nil {
		jobs = append(jobs, engine.JobSpec{
			Name: "decision-timeouts", Every: time.Minute, Timeout: time.Minute, Run: a.consensusManager.CheckTimeouts,
		})
	}
	if rm := exec.NewReviewManager(); rm != nil {
		jobs = append(jobs, engine.JobSpec{
			Name: "agent-reviews", Every: taskexecutor.ReviewInterval, Timeout: time.Hour,
			Run: func(ctx context.Context) error { rm.RunReviewCycle(ctx); return nil },
		})
	}
	if a.motivationEngine != nil {
		jobs = append(jobs, engine.JobSpec{
			Name: "motivations", Every: 30 * time.Second, Timeout: 5 * time.Minute,
			Run: func(ctx context.Context) error { _, err := a.motivationEngine.Tick(ctx); return err },
		})
	}
	jobs = append(jobs, extra...)

	if err := eng.Start(ctx, jobs); err != nil {
		return fmt.Errorf("start engine: %w", err)
	}
	a.engine = eng
	log.Printf("[Engine] running on Temporal %s, namespace %s, queue %s", a.config.Temporal.Host, eng.Namespace(), eng.TaskQueue())

	for _, p := range a.projectManager.ListProjects() {
		a.engineAddProject(ctx, p)
	}
	return nil
}

// prepareWorkspace brings up a project's container when it runs in one.
func (a *Loom) prepareWorkspace(ctx context.Context, projectID string) error {
	p, err := a.projectManager.GetProject(projectID)
	if err != nil || p == nil || !p.UseContainer || a.containerOrchestrator == nil {
		return nil
	}
	return a.containerOrchestrator.EnsureProjectContainer(ctx, p)
}

// jobProviderHealth probes providers that aren't active (ProbeProviders).
const jobProviderHealth = "provider-health"

// StopEngine stops this process's workers. Workflows keep their state in
// Temporal and continue when a worker comes back.
func (a *Loom) StopEngine() {
	if a.engine != nil {
		a.engine.Stop()
	}
}

// Engine returns the running engine, or nil.
func (a *Loom) Engine() *engine.Engine { return a.engine }

// engineAddProject starts the project's workspace worker and workflow.
func (a *Loom) engineAddProject(ctx context.Context, p *models.Project) {
	if a.engine == nil || p == nil || p.ID == "" {
		return
	}
	if err := a.engine.AddProject(ctx, p.ID, projectCapacity(p)); err != nil {
		log.Printf("[Engine] project %s: %v", p.ID, err)
	}
}

// projectCapacity is how many of a project's tasks may be active at once.
// Runs share one checkout, so more than one active task only interleaves
// them; projects that work in separate containers can raise it with the
// "max_active_tasks" context key.
func projectCapacity(p *models.Project) int {
	if p.Context != nil {
		var n int
		if _, err := fmt.Sscanf(p.Context["max_active_tasks"], "%d", &n); err == nil && n > 0 {
			return n
		}
	}
	return 1
}

// WakeProject tells the project's workflow its tasks changed.
func (a *Loom) WakeProject(projectID string) {
	if a == nil || a.engine == nil || projectID == "" {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := a.engine.NotifyTasksChanged(ctx, projectID); err != nil {
		log.Printf("[Engine] waking project %s: %v", projectID, err)
	}
}

// signalDecision tells a task waiting on an escalation what was decided.
func (a *Loom) signalDecision(taskID, decision, rationale, decidedBy string) {
	if a.engine == nil || taskID == "" {
		return
	}
	outcome := map[string]string{"approve": "approved", "deny": "denied", "needs_more_info": "needs_more_info"}[decision]
	if outcome == "" {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	err := a.engine.Decide(ctx, taskID, engine.Decision{Outcome: outcome, Rationale: rationale, DecidedBy: decidedBy})
	if err != nil {
		// The workflow re-reads the tracker every 15 minutes, which I've
		// already updated; it will notice.
		log.Printf("[Engine] signalling decision to %s: %v", taskID, err)
	}
}

// AdvanceWorkflowWithCondition serves the approve_bead and reject_bead
// actions: it delivers the decision to the task workflow waiting on one.
func (a *Loom) AdvanceWorkflowWithCondition(taskID, agentID, condition string, data map[string]string) error {
	outcome := map[string]string{"approved": "approved", "rejected": "denied"}[condition]
	if outcome == "" {
		return fmt.Errorf("I only take approved or rejected, not %q", condition)
	}
	if a == nil || a.engine == nil {
		return errEngineOff
	}
	reason := data["approval_reason"]
	if reason == "" {
		reason = data["rejection_reason"]
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return a.engine.Decide(ctx, taskID, engine.Decision{Outcome: outcome, Rationale: reason, DecidedBy: agentID})
}

// UnblockTask releases a task the engine blocked for a person.
func (a *Loom) UnblockTask(ctx context.Context, taskID, by, reason string, freshOwner bool) error {
	if a == nil || a.engine == nil {
		return errEngineOff
	}
	return a.engine.Unblock(ctx, taskID, engine.Unblock{By: by, Reason: reason, FreshOwner: freshOwner})
}

// ReassignTask moves a task to a named agent between runs.
func (a *Loom) ReassignTask(ctx context.Context, taskID, agentID, by string) (engine.TaskState, error) {
	if a == nil || a.engine == nil {
		return engine.TaskState{}, errEngineOff
	}
	return a.engine.Reassign(ctx, taskID, engine.Reassign{AgentID: agentID, By: by})
}

// TaskRunState returns a task workflow's live state.
func (a *Loom) TaskRunState(ctx context.Context, taskID string) (engine.TaskState, error) {
	if a == nil || a.engine == nil {
		return engine.TaskState{}, errEngineOff
	}
	return a.engine.TaskStatus(ctx, taskID)
}

// ProjectRunState returns a project workflow's live state.
func (a *Loom) ProjectRunState(ctx context.Context, projectID string) (engine.ProjectState, error) {
	if a == nil || a.engine == nil {
		return engine.ProjectState{}, errEngineOff
	}
	return a.engine.ProjectStatus(ctx, projectID)
}

// ListTaskRuns lists task workflows through Temporal visibility.
func (a *Loom) ListTaskRuns(ctx context.Context, projectID, filter string, limit int) ([]engine.WorkflowSummary, error) {
	if a == nil || a.engine == nil {
		return nil, errEngineOff
	}
	return a.engine.ListTaskWorkflows(ctx, projectID, filter, limit)
}

var errEngineOff = errors.New("the workflow engine is not running (temporal.host is empty or Temporal is unreachable)")
