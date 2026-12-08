// Package engine runs my work on Temporal. It replaces the goroutine loops
// that used to claim tasks, reclaim zombies, sweep blocked tasks and back off
// from provider errors; Temporal's durable workflows, retries, heartbeats and
// timers do that now.
//
//   - ProjectWorkflow ("project/<id>"), one per project: watches the tracker,
//     orders ready tasks by deadline and starts a TaskWorkflow for each, up to
//     the project's concurrency.
//   - TaskWorkflow ("task/<id>"), one per task: claims it, routes it to an
//     owner, runs the owner until the task closes, applies SHIP NOW, fresh
//     owner and block, and waits on decision signals. Temporal allows one
//     running workflow per ID, so a task can't have two owners at once, even
//     across Loom instances.
//   - Schedules run maintenance (tracker refresh, agent reviews,
//     motivations) instead of tickers.
//
// The workflows are deterministic and hold no I/O; everything that touches
// the tracker, git or an LLM is an activity (activities.go).
package engine

import "time"

// Workflow IDs. Temporal's ID uniqueness is what enforces single ownership.
func ProjectWorkflowID(projectID string) string { return "project/" + projectID }
func TaskWorkflowID(taskID string) string       { return "task/" + taskID }

// WorkspaceQueue is the task queue for activities that use a project's
// checkout. Its worker has one activity slot, so runs on one project never
// share a working tree.
func WorkspaceQueue(base, projectID string) string { return base + "-ws-" + projectID }

// Signals.
const (
	// SignalTasksChanged tells a ProjectWorkflow to re-read the tracker now
	// (a task was created, closed, unblocked, or a webhook fired).
	SignalTasksChanged = "tasks-changed"
	// SignalTaskFinished tells a ProjectWorkflow one of its tasks finished,
	// freeing a slot. Payload: TaskFinished.
	SignalTaskFinished = "task-finished"
	// SignalDecision delivers a decision to a TaskWorkflow waiting on an
	// escalation. Payload: Decision.
	SignalDecision = "decision"
	// SignalUnblock releases a TaskWorkflow blocked for a human.
	// Payload: Unblock.
	SignalUnblock = "unblock"
)

// Queries.
const (
	// QueryState returns a TaskWorkflow's TaskState or a ProjectWorkflow's
	// ProjectState.
	QueryState = "state"
)

// Updates (validated, synchronous changes).
const (
	// UpdateReassign moves a task to a named agent. Rejected while a run is
	// in progress; the current owner finishes or stalls first.
	UpdateReassign = "reassign"
)

// Search attributes I register on the namespace so the UI and loomctl can
// list work with visibility queries, e.g.
//
//	LoomProject = "loom" AND LoomPhase = "awaiting_decision"
const (
	SAProject = "LoomProject" // keyword
	SATaskID  = "LoomTaskID"  // keyword
	SAOwner   = "LoomOwner"   // keyword
	SAPhase   = "LoomPhase"   // keyword
	SADue     = "LoomDue"     // datetime
)

// Phases a TaskWorkflow moves through (SAPhase and TaskState.Phase).
const (
	PhaseRouting = "routing"
	PhaseRunning = "running"
	// PhaseWaitingWorkspace: the project's container didn't come up.
	PhaseWaitingWorkspace = "waiting_workspace"
	PhaseAwaitingDecision = "awaiting_decision"
	PhaseBlocked          = "blocked"
	PhaseWaitingProvider  = "waiting_provider"
	PhaseDelivered        = "delivered"
	PhaseClosedElsewhere  = "closed_elsewhere"
)

// TaskFinished is the payload of SignalTaskFinished.
type TaskFinished struct {
	TaskID string `json:"task_id"`
	Phase  string `json:"phase"`
}

// Decision is the payload of SignalDecision.
type Decision struct {
	// Outcome is "approved", "denied" or "needs_more_info".
	Outcome   string `json:"outcome"`
	Rationale string `json:"rationale"`
	DecidedBy string `json:"decided_by"`
}

// Unblock is the payload of SignalUnblock.
type Unblock struct {
	By     string `json:"by"`
	Reason string `json:"reason"`
	// FreshOwner drops the current owner and conversation.
	FreshOwner bool `json:"fresh_owner"`
}

// Reassign is the argument of UpdateReassign.
type Reassign struct {
	AgentID string `json:"agent_id"`
	By      string `json:"by"`
}

// TaskState is what QueryState returns for a TaskWorkflow.
type TaskState struct {
	TaskID      string     `json:"task_id"`
	ProjectID   string     `json:"project_id"`
	Phase       string     `json:"phase"`
	Ownership   Ownership  `json:"ownership"`
	TotalRuns   int        `json:"total_runs"`
	LastOutcome string     `json:"last_outcome,omitempty"`
	BlockedWhy  string     `json:"blocked_why,omitempty"`
	Due         *time.Time `json:"due,omitempty"`
	Overdue     bool       `json:"overdue"`
}

// ProjectState is what QueryState returns for a ProjectWorkflow.
type ProjectState struct {
	ProjectID   string   `json:"project_id"`
	Running     []string `json:"running"`
	Capacity    int      `json:"capacity"`
	LastScanAt  string   `json:"last_scan_at,omitempty"`
	Generation  int      `json:"generation"` // continue-as-new count
	PendingScan bool     `json:"pending_scan"`
}
