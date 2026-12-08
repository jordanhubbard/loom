// Package taskexecutor runs one agent on one task: it builds the prompt,
// picks the provider and drives the worker's action loop to a terminal
// reason. Scheduling (who runs what, when, how often, and what happens after)
// is the engine's job (internal/engine), on Temporal.
package taskexecutor

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"go.temporal.io/sdk/activity"

	"github.com/jordanhubbard/loom/internal/actions"
	"github.com/jordanhubbard/loom/internal/database"
	"github.com/jordanhubbard/loom/internal/engine"
	"github.com/jordanhubbard/loom/internal/persona"
	"github.com/jordanhubbard/loom/internal/project"
	"github.com/jordanhubbard/loom/internal/provider"
	"github.com/jordanhubbard/loom/internal/tasks"
	"github.com/jordanhubbard/loom/internal/worker"
	"github.com/jordanhubbard/loom/pkg/models"
)

// anonPrefix marks an agent ID that isn't a named agent: a persona-only
// worker I build when the project has no idle agent that fits.
const anonPrefix = "persona:"

// CEOEscalator files a decision when a task needs a person.
type CEOEscalator interface {
	EscalateBeadToCEO(beadID, reason, returnedTo string) error
}

// AgentManager is the part of the WorkerManager I use to find and mark agents.
type AgentManager interface {
	ListAgentsByProject(projectID string) []*models.Agent
	ListAgents() []*models.Agent
	GetAgent(id string) (*models.Agent, error)
	UpdateAgentStatus(id, status string) error
	AssignBead(agentID, beadID string) error
	GetIdleAgentsByProject(projectID string) []*models.Agent
}

// OrgChartProvider gives access to the org chart.
type OrgChartProvider interface {
	GetOrgChart(projectID string) *models.OrgChart
	GetDefaultOrgChart() *models.OrgChart
}

// Executor implements engine.AgentRunner.
type Executor struct {
	providerRegistry *provider.Registry
	taskService      *tasks.Service
	actionRouter     *actions.Router
	projectManager   *project.Manager
	personaManager   *persona.Manager
	agentManager     AgentManager
	orgChart         OrgChartProvider
	ceoEscalator     CEOEscalator
	db               *database.Database
	lessonsProvider  worker.LessonsProvider
	mu               sync.Mutex
}

var _ engine.AgentRunner = (*Executor)(nil)

// New creates an Executor.
func New(
	providerRegistry *provider.Registry,
	taskService *tasks.Service,
	actionRouter *actions.Router,
	projectManager *project.Manager,
	db *database.Database,
) *Executor {
	return &Executor{
		providerRegistry: providerRegistry,
		taskService:      taskService,
		actionRouter:     actionRouter,
		projectManager:   projectManager,
		db:               db,
	}
}

func (e *Executor) SetPersonaManager(pm *persona.Manager) {
	e.mu.Lock()
	e.personaManager = pm
	e.mu.Unlock()
}
func (e *Executor) SetCEOEscalator(c CEOEscalator)  { e.mu.Lock(); e.ceoEscalator = c; e.mu.Unlock() }
func (e *Executor) SetAgentManager(am AgentManager) { e.mu.Lock(); e.agentManager = am; e.mu.Unlock() }
func (e *Executor) SetOrgChart(oc OrgChartProvider) { e.mu.Lock(); e.orgChart = oc; e.mu.Unlock() }
func (e *Executor) SetLessonsProvider(lp worker.LessonsProvider) {
	e.mu.Lock()
	e.lessonsProvider = lp
	e.mu.Unlock()
}

// NewReviewManager builds the weekly agent review, run by a Schedule.
func (e *Executor) NewReviewManager() *ReviewManager {
	e.mu.Lock()
	am, pm, esc := e.agentManager, e.personaManager, e.ceoEscalator
	e.mu.Unlock()
	if am == nil {
		return nil
	}
	rm := NewReviewManager(am, e.taskService, pm)
	if esc != nil {
		rm.SetCEOEscalator(esc)
	}
	return rm
}

// ProjectDueDate returns a project's deadline, or nil.
func (e *Executor) ProjectDueDate(projectID string) *time.Time {
	if e.projectManager == nil {
		return nil
	}
	proj, err := e.projectManager.GetProject(projectID)
	if err != nil || proj == nil {
		return nil
	}
	return proj.DueDate
}

// SortByUrgency orders ready tasks: in-flight, overdue, soonest due,
// priority, age.
func SortByUrgency(ts []*models.Task, projectDue *time.Time, now time.Time) {
	sortByUrgency(ts, projectDue, now)
}

// Route picks the task's owner: the preferred owner if it's idle, otherwise
// the idle agent whose skills fit best. Without named agents I fall back to
// a persona-only worker, so a project with no agents still gets work done.
func (e *Executor) Route(ctx context.Context, task *models.Task, preferredOwner string) (string, error) {
	e.mu.Lock()
	am := e.agentManager
	e.mu.Unlock()
	if strings.HasPrefix(preferredOwner, anonPrefix) {
		return preferredOwner, nil
	}
	if am == nil {
		return anonPrefix + personaForBead(task), nil
	}
	if preferredOwner != "" {
		if ag, err := am.GetAgent(preferredOwner); err == nil && ag != nil && ag.Status != "working" {
			return e.claimAgent(ag.ID, task.ID)
		}
	}
	idle := am.GetIdleAgentsByProject(task.ProjectID)
	if len(idle) == 0 {
		idle = am.GetIdleAgentsByProject("")
	}
	if ag := pickAgent(idle, task); ag != nil {
		return e.claimAgent(ag.ID, task.ID)
	}
	if len(am.ListAgentsByProject(task.ProjectID)) == 0 {
		return anonPrefix + personaForBead(task), nil
	}
	return "", nil // everyone's busy; the workflow waits and asks again
}

func (e *Executor) claimAgent(agentID, taskID string) (string, error) {
	e.mu.Lock()
	am := e.agentManager
	e.mu.Unlock()
	if am != nil {
		if err := am.AssignBead(agentID, taskID); err != nil {
			return "", err
		}
	}
	return agentID, nil
}

func (e *Executor) touchAgent(agentID string) {
	e.mu.Lock()
	am := e.agentManager
	e.mu.Unlock()
	if am != nil && !strings.HasPrefix(agentID, anonPrefix) {
		_ = am.UpdateAgentStatus(agentID, "working")
	}
}

// ReleaseAgent marks a named agent idle.
func (e *Executor) ReleaseAgent(agentID string) {
	e.mu.Lock()
	am := e.agentManager
	e.mu.Unlock()
	if am != nil && agentID != "" && !strings.HasPrefix(agentID, anonPrefix) {
		_ = am.UpdateAgentStatus(agentID, "idle")
	}
}

// ClearConversation drops a task's saved conversation.
func (e *Executor) ClearConversation(taskID string) {
	if e.db == nil {
		return
	}
	if _, err := e.db.DB().Exec("DELETE FROM conversation_contexts WHERE bead_id = $1", taskID); err != nil {
		log.Printf("[TaskExecutor] clearing conversation for %s: %v", taskID, err)
	}
}

// Run drives one full action loop for task as agentID and returns its
// terminal reason. Inside a Temporal activity it heartbeats every iteration.
func (e *Executor) Run(ctx context.Context, task *models.Task, agentID string, shipNow bool, runs int) (string, error) {
	providers := e.providerRegistry.ListActive()
	if len(providers) == 0 {
		return "", engine.ErrNoProvider
	}
	prov := providers[0]

	agentObj, err := e.agentFor(task, agentID, prov)
	if err != nil {
		return "", err
	}
	if agentObj.ProviderID != "" {
		if p, err := e.providerRegistry.Get(agentObj.ProviderID); err == nil {
			prov = p
		}
	}

	// The prompt reads ownership state from the task's context.
	t := *task
	t.Context = map[string]string{}
	for k, v := range task.Context {
		t.Context[k] = v
	}
	t.Context[ctxRuns] = fmt.Sprintf("%d", runs)
	if shipNow {
		t.Context[ctxShipNow] = "true"
	} else {
		delete(t.Context, ctxShipNow)
	}

	var proj *models.Project
	if e.projectManager != nil {
		proj, _ = e.projectManager.GetProject(task.ProjectID)
	}

	w := worker.NewWorker(agentID, agentObj, prov)
	if e.db != nil {
		w.SetDatabase(e.db)
	}
	e.mu.Lock()
	lessons := e.lessonsProvider
	e.mu.Unlock()

	inActivity := activity.IsActivity(ctx)
	iteration := 0
	cfg := &worker.LoopConfig{
		MaxIterations: BeadIterationBudget,
		Router:        e.actionRouter,
		ActionContext: actions.ActionContext{
			AgentID:   agentID,
			BeadID:    task.ID,
			ProjectID: task.ProjectID,
			Model:     modelOf(prov),
		},
		LessonsProvider: lessons,
		DB:              e.db,
		TextMode:        !isFullModeCapable(prov),
		OnProgress: func() {
			iteration++
			if inActivity {
				activity.RecordHeartbeat(ctx, iteration)
			}
			// Keep the agent's LastActive fresh, or maintenance takes a busy
			// agent for a stuck one and frees it for a second task.
			e.touchAgent(agentID)
		},
	}

	res, err := w.ExecuteTaskWithLoop(ctx, &worker.Task{
		ID:          fmt.Sprintf("task-%s-%d", task.ID, time.Now().UnixNano()),
		Description: buildBeadDescription(&t),
		Context:     buildBeadContext(&t, proj),
		BeadID:      task.ID,
		ProjectID:   task.ProjectID,
	}, cfg)
	if err != nil {
		return "", classifyRunError(err)
	}
	log.Printf("[TaskExecutor] %s finished: %s (%d iterations) as %s", task.ID, res.TerminalReason, res.Iterations, agentID)
	return res.TerminalReason, nil
}

// agentFor returns the named agent, or builds a persona-only one.
func (e *Executor) agentFor(task *models.Task, agentID string, prov *provider.RegisteredProvider) (*models.Agent, error) {
	e.mu.Lock()
	am, pm := e.agentManager, e.personaManager
	e.mu.Unlock()
	if !strings.HasPrefix(agentID, anonPrefix) {
		if am == nil {
			return nil, fmt.Errorf("agent %s: no agent manager", agentID)
		}
		ag, err := am.GetAgent(agentID)
		if err != nil {
			return nil, err
		}
		_ = am.UpdateAgentStatus(agentID, "working")
		return ag, nil
	}
	name := strings.TrimPrefix(agentID, anonPrefix)
	var p *models.Persona
	if pm != nil {
		p, _ = pm.LoadPersona(name)
	}
	if p == nil {
		p = &models.Persona{Name: name, Character: personas[name]}
	}
	return &models.Agent{
		ID: agentID, Name: name, PersonaName: name, ProjectID: task.ProjectID,
		ProviderID: prov.Config.ID, Status: "working", Persona: p,
	}, nil
}

func modelOf(prov *provider.RegisteredProvider) string {
	if prov == nil || prov.Config == nil {
		return ""
	}
	if prov.Config.SelectedModel != "" {
		return prov.Config.SelectedModel
	}
	return prov.Config.Model
}

// classifyRunError maps a loop error to what the engine needs to know: is it
// the provider (retry later, not the owner's fault), our credentials (a person
// must fix config), or the run itself?
func classifyRunError(err error) error {
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	msg := strings.ToLower(err.Error())
	has := func(subs ...string) bool {
		for _, s := range subs {
			if strings.Contains(msg, s) {
				return true
			}
		}
		return false
	}
	switch {
	case has("401", "403", "unauthorized", "invalid api key", "authentication"):
		return fmt.Errorf("%w: %v", engine.ErrBadCredential, err)
	case has("429", "rate limit", "502", "503", "504", "all providers", "connection refused",
		"no such host", "i/o timeout", "dial tcp", "eof", "budget exceeded", "quota"):
		return fmt.Errorf("%w: %v", engine.ErrProviderLimit, err)
	}
	return err
}

func projectDue(proj *models.Project) *time.Time {
	if proj == nil {
		return nil
	}
	return proj.DueDate
}

// roleHintForBead returns the role whose lens best fits a task's tags, a
// security title or its type, or "" when nothing points anywhere in particular. It is a hint for
// skill scoring, not a gate: any agent can take any bead.
func roleHintForBead(bead *models.Task) string {
	for _, tag := range bead.Tags {
		switch strings.ToLower(tag) {
		case "devops", "infra", "infrastructure", "ci", "cd", "pipeline":
			return "devops-engineer"
		case "review", "pr", "code-review", "security":
			return "code-reviewer"
		case "qa", "test", "testing":
			return "qa-engineer"
		case "docs", "documentation":
			return "documentation-manager"
		case "design", "ui", "ux":
			return "web-designer"
		case "frontend", "web":
			return "web-designer-engineer"
		case "product", "feature", "roadmap":
			return "product-manager"
		case "project", "release", "milestone":
			return "project-manager"
		case "remediation", "stuck", "meta":
			return "remediation-specialist"
		case "assistant", "errand", "follow-up", "followup":
			return "personal-assistant"
		}
	}

	if titleNamesSecurityIssue(bead.Title) {
		return "code-reviewer"
	}

	switch bead.Type {
	case "decision":
		return "decision-maker"
	case "feedback":
		return "product-manager"
	case "delegated":
		if role := bead.Context["delegate_to_role"]; role != "" {
			return role
		}
	}
	return ""
}

// securityTitleWords mark a security issue no matter how the task is tagged.
// Only unambiguous words belong here: "secure" or "auth" alone don't.
var securityTitleWords = map[string]bool{
	"cve": true, "ghsa": true, "vulnerability": true, "vulnerabilities": true,
	"vuln": true, "xss": true, "csrf": true, "ssrf": true, "rce": true,
	"secret": true, "secrets": true,
}

var credentialWords = map[string]bool{
	"key": true, "token": true, "password": true, "credential": true, "credentials": true,
}

// titleNamesSecurityIssue reports whether a task title names a security
// problem: a CVE or advisory, a vulnerability class, or a leaked credential.
// Filers often tag such tasks "bug" and put the real signal in the title.
func titleNamesSecurityIssue(title string) bool {
	words := strings.FieldsFunc(strings.ToLower(title), func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9')
	})
	leaked, credential := false, false
	for _, w := range words {
		if securityTitleWords[w] {
			return true
		}
		leaked = leaked || w == "leak" || w == "leaked" || w == "exposed"
		credential = credential || credentialWords[w]
	}
	return leaked && credential
}

// roleMatches checks if an agent's role matches a target role, handling
// different naming conventions (kebab-case vs Title Case).
func roleMatches(agentRole, targetRole string) bool {
	normalize := func(s string) string {
		s = strings.ToLower(s)
		s = strings.ReplaceAll(s, " ", "-")
		s = strings.ReplaceAll(s, "_", "-")
		return s
	}
	return normalize(agentRole) == normalize(targetRole)
}

// personaForBead picks a persona name for an anonymous fallback worker.
func personaForBead(bead *models.Task) string {
	if hint := roleHintForBead(bead); hint != "" {
		if _, ok := personas[hint]; ok {
			return hint
		}
	}
	return fallbackPersona
}

// buildBeadDescription formats a bead as a task description for the LLM.
func buildBeadDescription(bead *models.Task) string {
	return fmt.Sprintf("Work on bead %s: %s\n\n%s", bead.ID, bead.Title, bead.Description)
}

// buildBeadContext builds the context string for a bead, including project info,
// architecture reference, and lessons learned from past executions.
func buildBeadContext(bead *models.Task, proj *models.Project) string {
	var sb strings.Builder

	if proj != nil {
		sb.WriteString(fmt.Sprintf("Project: %s (%s)\nBranch: %s\n", proj.Name, proj.ID, proj.Branch))
		if len(proj.Context) > 0 {
			for k, v := range proj.Context {
				sb.WriteString(fmt.Sprintf("%s: %s\n", k, v))
			}
		}
		sb.WriteString("\n")

		workDir := proj.WorkDir
		if workDir == "" {
			workDir = filepath.Join("data", "projects", proj.ID)
		}

		// Architecture reference: gives agents system-level context about how
		// Loom works, bead lifecycle, deadlock patterns, and key invariants.
		// Injected before AGENTS.md so it provides baseline system understanding.
		if archMD := readSystemArchitecture(); archMD != "" {
			sb.WriteString("## Loom System Architecture\n\n")
			sb.WriteString(archMD)
			sb.WriteString("\n\n")
		}

		if agentsMD := readProjectFile(workDir, "AGENTS.md", AgentsMDBudget); agentsMD != "" {
			sb.WriteString("## Project Instructions (AGENTS.md)\n\n")
			sb.WriteString(agentsMD)
			sb.WriteString("\n\n")
		}

		// Project lessons: accumulated lessons from past executions in this project.
		if lessonsMD := readProjectFile(workDir, "LESSONS.md", lessonsMDBudget); lessonsMD != "" {
			sb.WriteString("## Lessons Learned (LESSONS.md)\n\n")
			sb.WriteString(lessonsMD)
			sb.WriteString("\n\n")
		}
	}

	sb.WriteString(fmt.Sprintf("Bead: %s (P%d %s)\n", bead.ID, bead.Priority, bead.Type))
	sb.WriteString(deadlineLine(effectiveDueDate(bead, projectDue(proj)), time.Now()))
	if len(bead.Context) > 0 {
		for k, v := range bead.Context {
			// Skip internal executor fields from the prompt to reduce noise.
			switch k {
			case "dispatch_count", "error_history", "loop_detected",
				"loop_detected_reason", "loop_detected_at", "ralph_blocked_reason",
				ctxOwnerAgent, ctxHandoffs, ctxRuns, ctxShipNow, ctxLastOutcome:
				continue
			}
			sb.WriteString(fmt.Sprintf("- %s: %s\n", k, v))
		}
	}

	sb.WriteString(beadInstructions)

	if bead.Context[ctxShipNow] == "true" {
		sb.WriteString(fmt.Sprintf(`
## SHIP NOW

This is run %d on this bead (last run ended: %s). Stop polishing.
1. If what you have builds, commit it, push it, and close the bead.
2. File ONE follow-up bead (create_bead) for whatever is genuinely left, with a concrete description.
3. If nothing useful exists yet, make the smallest change that moves the bead forward and land that.
`, atoiSafe(bead.Context[ctxRuns])+1, bead.Context[ctxLastOutcome]))
	}

	return sb.String()
}

// Budgets for text injected into every bead prompt. Files longer than their
// budget are truncated, so the tail is invisible to agents. The lints in
// internal/agentdocs hold this repo's own files to them.
const (
	BeadIterationBudget   = 100
	AgentsMDBudget        = 4000
	lessonsMDBudget       = 3000
	ArchitectureDocBudget = 10000
)

// beadInstructions is the operating contract for every bead. It is the same
// for every agent regardless of title: whoever holds the bead ships it.
var beadInstructions = fmt.Sprintf(`
## Instructions

You own this bead until it is closed. Your job is to MAKE THE CHANGE, COMMIT, PUSH, and CLOSE.

WORKFLOW:
1. Locate: read AGENTS.md, LESSONS.md, and only the files you need (iterations 1-3)
2. Change: edit or write files (iterations 4-15)
3. Verify: build, and run the tests that cover what you changed (iterations 16-18)
4. Land: git_commit, git_push, close_bead/done (iterations 19-21)

GOOD ENOUGH IS THE BAR:
- Ship the smallest change that satisfies the bead and builds. Don't gold-plate.
- Integration with everyone else's work is the real test. If it breaks there, it comes back to you
  as a bug. That's expected and cheaper than polishing in isolation.
- If the bead is bigger than one run, land a working slice, close the bead, and file ONE follow-up
  bead describing exactly what's left.

DON'T:
- Don't hand this bead to someone else (delegate_task / send_agent_message) to avoid the hard part.
  Delegate only a genuinely separate piece that another skill can do in parallel.
- Don't create review, QA, approval, or "investigate" beads for your own work. Verify it yourself.
- Don't escalate unless you hit a real-world limit: money, external accounts or credentials,
  or no tokens. Ambiguity is yours to resolve: pick the reasonable option, note why, move on.

CRITICAL RULES:
- You have %d iterations. Use them.
- ALWAYS git_commit after making changes, with the bead ID in the message.
- ALWAYS git_push after committing.
- ALWAYS close_bead or done when the task is complete.
- See "Loom System Architecture" above for deadlock patterns and escape strategies.
`, BeadIterationBudget)

// deadlineLine renders the bead's deadline for the prompt so agents feel the
// pressure the scheduler already applies.
func deadlineLine(due *time.Time, now time.Time) string {
	if due == nil {
		return ""
	}
	left := due.Sub(now)
	if left < 0 {
		return fmt.Sprintf("Due: %s — OVERDUE by %s. Land a working change on this run.\n",
			due.UTC().Format(time.RFC3339), (-left).Round(time.Minute))
	}
	return fmt.Sprintf("Due: %s (%s left). Scope to fit.\n",
		due.UTC().Format(time.RFC3339), left.Round(time.Minute))
}

// readSystemArchitecture reads the global LOOM_ARCHITECTURE.md document from the
// loom server's docs directory. Returns empty string if not found.
// This document is injected into every agent's context to provide system-level
// awareness: bead lifecycle, deadlock patterns, agent roles, key invariants.
func readSystemArchitecture() string {
	// Try paths relative to the binary location and common deployment paths.
	candidates := []string{
		"docs/LOOM_ARCHITECTURE.md",
		"/app/docs/LOOM_ARCHITECTURE.md",
		filepath.Join(os.Getenv("HOME"), "docs/LOOM_ARCHITECTURE.md"),
	}
	for _, p := range candidates {
		data, err := os.ReadFile(p) // #nosec G304 G703 -- fixed doc locations
		if err == nil {
			content := string(data)
			if len(content) > ArchitectureDocBudget {
				content = content[:ArchitectureDocBudget] + "\n... (see full docs/LOOM_ARCHITECTURE.md)"
			}
			return content
		}
	}
	return ""
}

// readProjectFile reads a file from a project work directory, capped at maxLen bytes.
func readProjectFile(workDir, filename string, maxLen int) string {
	path := filepath.Join(workDir, filename)
	data, err := os.ReadFile(path) // #nosec G304 -- callers pass fixed file names inside the project checkout
	if err != nil {
		return ""
	}
	content := string(data)
	if len(content) > maxLen {
		content = content[:maxLen] + "\n... (truncated)"
	}
	return content
}

// isFullModeCapable returns true for frontier/large models that support
// the full 60+ action JSON schema. Small/local models use text mode (14 actions).
func isFullModeCapable(prov *provider.RegisteredProvider) bool {
	if prov == nil || prov.Config == nil {
		return false
	}
	name := strings.ToLower(prov.Config.SelectedModel)
	if name == "" {
		name = strings.ToLower(prov.Config.Model)
	}
	for _, prefix := range []string{
		"claude", "anthropic/claude",
		"gpt-4", "gpt-5", "o1", "o3", "o4",
		"gemini-pro", "gemini-1.5", "gemini-2",
	} {
		if strings.HasPrefix(name, prefix) || strings.Contains(name, "/"+prefix) {
			return true
		}
	}
	// Large context window as proxy for frontier model capability
	return prov.Config.ContextWindow > 32768
}
