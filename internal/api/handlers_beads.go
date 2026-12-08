package api

import (
	"errors"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"

	loominternal "github.com/jordanhubbard/loom/internal/loom"
	"github.com/jordanhubbard/loom/pkg/models"
)

// handleBeads handles GET/POST /api/v1/beads
func (s *Server) handleBeads(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		// Parse query parameters
		projectID := r.URL.Query().Get("project_id")
		statusStr := r.URL.Query().Get("status")
		beadType := r.URL.Query().Get("type")
		assignedTo := r.URL.Query().Get("assigned_to")
		priorityStr := r.URL.Query().Get("priority")

		filters := make(map[string]interface{})
		if projectID != "" {
			filters["project_id"] = projectID
		}
		if statusStr != "" {
			filters["status"] = models.TaskStatus(statusStr)
		}
		if beadType != "" {
			filters["type"] = beadType
		}
		if priorityStr != "" {
			if p, err := strconv.Atoi(priorityStr); err == nil {
				filters["priority"] = models.TaskPriority(p)
			}
		}
		if assignedTo != "" {
			if strings.Contains(assignedTo, ",") {
				parts := strings.Split(assignedTo, ",")
				values := make([]string, 0, len(parts))
				for _, part := range parts {
					value := strings.TrimSpace(part)
					if value != "" {
						values = append(values, value)
					}
				}
				if len(values) > 0 {
					filters["assigned_to"] = values
				}
			} else {
				filters["assigned_to"] = assignedTo
			}
		}

		beads, err := s.app.TaskService().ListTasks(filters)
		if err != nil {
			s.respondError(w, http.StatusInternalServerError, err.Error())
			return
		}

		s.respondJSON(w, http.StatusOK, beads)

	case http.MethodPost:
		var req struct {
			Type        string            `json:"type"`
			Title       string            `json:"title"`
			Description string            `json:"description"`
			Priority    *int              `json:"priority,omitempty"`
			ProjectID   string            `json:"project_id"`
			Parent      string            `json:"parent"`
			Tags        []string          `json:"tags"`
			Context     map[string]string `json:"context"`
			DueDate     *time.Time        `json:"due_date,omitempty"`
		}
		if err := s.parseJSON(r, &req); err != nil {
			s.respondError(w, http.StatusBadRequest, "Invalid request body")
			return
		}

		if req.Title == "" || req.ProjectID == "" {
			s.respondError(w, http.StatusBadRequest, "title and project_id are required")
			return
		}

		if req.Type == "" {
			req.Type = "task"
		}
		priority := 2
		if req.Priority != nil {
			priority = *req.Priority
		}

		bead, err := s.app.CreateBead(req.Title, req.Description, models.TaskPriority(priority), req.Type, req.ProjectID)
		if err != nil {
			s.respondError(w, http.StatusInternalServerError, err.Error())
			return
		}

		// Tags drive skill-based routing and the due date drives ordering;
		// both used to be silently dropped here.
		extra := map[string]interface{}{}
		if len(req.Tags) > 0 {
			extra["tags"] = req.Tags
		}
		if req.Parent != "" {
			extra["parent"] = req.Parent
		}
		if len(req.Context) > 0 {
			extra["context"] = req.Context
		}
		if req.DueDate != nil {
			extra["due_date"] = req.DueDate
		}
		if len(extra) > 0 {
			if updated, uerr := s.app.UpdateBead(bead.ID, extra); uerr == nil && updated != nil {
				bead = updated
			}
		}

		// Wake the executor for this project in case workers are sleeping
		s.app.WakeProject(req.ProjectID)

		s.respondJSON(w, http.StatusCreated, bead)

	case http.MethodPatch:
		var req struct {
			Filter  map[string]interface{} `json:"filter"`
			Updates map[string]interface{} `json:"updates"`
		}
		if err := s.parseJSON(r, &req); err != nil {
			s.respondError(w, http.StatusBadRequest, "Invalid request body")
			return
		}

		if len(req.Filter) == 0 || len(req.Updates) == 0 {
			s.respondError(w, http.StatusBadRequest, "filter and updates are required")
			return
		}

		s.respondError(w, http.StatusNotImplemented, "bulk update not implemented")

	default:
		s.respondError(w, http.StatusMethodNotAllowed, "Method not allowed")
	}
}

// handleBead handles GET/PATCH /api/v1/beads/{id}, POST /api/v1/beads/{id}/claim, and PATCH /api/v1/beads for bulk operations
func (s *Server) handleBead(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimPrefix(r.URL.Path, "/api/v1/beads/")
	parts := strings.Split(path, "/")
	id := parts[0]

	// Engine: live run state, unblock, reassign.
	if len(parts) > 1 && (parts[1] == "run" || parts[1] == "unblock" || parts[1] == "reassign") {
		s.handleTaskEngine(w, r, id, parts[1])
		return
	}

	// Handle /conversation endpoint
	if len(parts) > 1 && parts[1] == "conversation" {
		s.handleBeadConversation(w, r)
		return
	}

	// Handle /comments endpoint
	if len(parts) > 1 && parts[1] == "comments" {
		s.handleBeadComments(w, r)
		return
	}

	// Handle /claim endpoint
	if len(parts) > 1 && parts[1] == "claim" {
		if r.Method != http.MethodPost {
			s.respondError(w, http.StatusMethodNotAllowed, "Method not allowed")
			return
		}

		var req struct {
			AgentID string `json:"agent_id"`
		}
		if err := s.parseJSON(r, &req); err != nil {
			s.respondError(w, http.StatusBadRequest, "Invalid request body")
			return
		}

		if req.AgentID == "" {
			s.respondError(w, http.StatusBadRequest, "agent_id is required")
			return
		}

		if err := s.app.ClaimBead(id, req.AgentID); err != nil {
			if strings.Contains(err.Error(), "already claimed") || strings.Contains(err.Error(), "already assigned") {
				s.respondError(w, http.StatusConflict, err.Error())
			} else {
				s.respondError(w, http.StatusInternalServerError, err.Error())
			}
			return
		}

		s.respondJSON(w, http.StatusOK, map[string]string{"status": "claimed"})
		return
	}

	// Handle /redispatch endpoint
	if len(parts) > 1 && parts[1] == "redispatch" {
		if r.Method != http.MethodPost {
			s.respondError(w, http.StatusMethodNotAllowed, "Method not allowed")
			return
		}

		var req struct {
			Reason string `json:"reason"`
		}
		if err := s.parseJSON(r, &req); err != nil {
			s.respondError(w, http.StatusBadRequest, "Invalid request body")
			return
		}

		// Clear loop detection state and reset error history so the bead
		// gets a clean slate. Also delete accumulated conversation history
		// which can confuse the model if it grew large across prior failed runs.
		if db := s.app.GetDatabase(); db != nil {
			if _, dbErr := db.DB().Exec(
				"DELETE FROM conversation_contexts WHERE bead_id = $1", id,
			); dbErr != nil {
				log.Printf("[API] Failed to clear conversation history for bead %s: %v", id, dbErr)
			}
		}

		updates := map[string]interface{}{
			"status": models.TaskStatusOpen,
			"context": map[string]string{
				"redispatch_requested":    "true",
				"redispatch_requested_at": time.Now().UTC().Format(time.RFC3339),
				"redispatch_reason":       req.Reason,
				"loop_detected":           "false",
				"loop_detected_reason":    "",
				"loop_detected_at":        "",
				"error_history":           "[]",
				"dispatch_count":          "0",
				"ralph_blocked_at":        "",
				"ralph_blocked_reason":    "",
			},
		}

		bead, err := s.app.UpdateBead(id, updates)
		if err != nil {
			if strings.Contains(err.Error(), "not found") {
				s.respondError(w, http.StatusNotFound, err.Error())
			} else {
				s.respondError(w, http.StatusInternalServerError, err.Error())
			}
			return
		}
		// If its workflow is parked, release it with a fresh owner now
		// instead of waiting for its next tracker check.
		_ = s.app.UnblockTask(r.Context(), id, "api", "redispatch: "+req.Reason, true)
		s.app.WakeProject(bead.ProjectID)
		s.respondJSON(w, http.StatusOK, bead)
		return
	}

	// Handle /escalate endpoint (human-in-the-loop)
	if len(parts) > 1 && parts[1] == "escalate" {
		if r.Method != http.MethodPost {
			s.respondError(w, http.StatusMethodNotAllowed, "Method not allowed")
			return
		}

		var req struct {
			Reason     string `json:"reason"`
			ReturnedTo string `json:"returned_to"`
		}
		if err := s.parseJSON(r, &req); err != nil {
			s.respondError(w, http.StatusBadRequest, "Invalid request body")
			return
		}

		decision, err := s.app.EscalateBeadToCEO(id, req.Reason, req.ReturnedTo)
		if err != nil {
			if strings.Contains(err.Error(), "not found") {
				s.respondError(w, http.StatusNotFound, err.Error())
			} else {
				s.respondError(w, http.StatusInternalServerError, err.Error())
			}
			return
		}
		s.respondJSON(w, http.StatusOK, decision)
		return
	}

	// Handle regular bead operations
	switch r.Method {
	case http.MethodGet:
		bead, err := s.app.TaskService().GetTask(id)
		if err != nil {
			s.respondError(w, http.StatusNotFound, "Bead not found")
			return
		}
		s.respondJSON(w, http.StatusOK, bead)

	case http.MethodDelete:
		// The tracker is the source of truth and keeps history; I close the
		// task rather than destroy it.
		if err := s.app.TaskService().UpdateTask(id, map[string]interface{}{
			"status":  string(models.TaskStatusClosed),
			"comment": "Closed via DELETE /api/v1/tasks/" + id,
		}); err != nil {
			s.respondError(w, http.StatusNotFound, err.Error())
			return
		}
		w.WriteHeader(http.StatusNoContent)

	case http.MethodPatch, http.MethodPut:
		var req struct {
			Title       *string           `json:"title"`
			Type        *string           `json:"type"`
			Status      *string           `json:"status"`
			Priority    *int              `json:"priority"`
			ProjectID   *string           `json:"project_id"`
			AssignedTo  *string           `json:"assigned_to"`
			Description *string           `json:"description"`
			Parent      *string           `json:"parent"`
			Tags        *[]string         `json:"tags"`
			BlockedBy   *[]string         `json:"blocked_by"`
			Blocks      *[]string         `json:"blocks"`
			RelatedTo   *[]string         `json:"related_to"`
			Children    *[]string         `json:"children"`
			Context     map[string]string `json:"context"`
			DueDate     *time.Time        `json:"due_date"`
			ClearDue    bool              `json:"clear_due_date"`
		}
		if err := s.parseJSON(r, &req); err != nil {
			s.respondError(w, http.StatusBadRequest, "Invalid request body")
			return
		}

		updates := make(map[string]interface{})
		if req.DueDate != nil {
			updates["due_date"] = req.DueDate
		} else if req.ClearDue {
			updates["due_date"] = nil
		}
		if req.Title != nil {
			updates["title"] = *req.Title
		}
		if req.Type != nil {
			updates["type"] = *req.Type
		}
		if req.Status != nil {
			updates["status"] = models.TaskStatus(*req.Status)
		}
		if req.Priority != nil {
			updates["priority"] = models.TaskPriority(*req.Priority)
		}
		if req.ProjectID != nil {
			updates["project_id"] = *req.ProjectID
		}
		if req.AssignedTo != nil {
			updates["assigned_to"] = *req.AssignedTo
		}
		if req.Description != nil {
			updates["description"] = *req.Description
		}
		if req.Parent != nil {
			updates["parent"] = *req.Parent
		}
		if req.Tags != nil {
			updates["tags"] = *req.Tags
		}
		if req.BlockedBy != nil {
			updates["blocked_by"] = *req.BlockedBy
		}
		if req.Blocks != nil {
			updates["blocks"] = *req.Blocks
		}
		if req.RelatedTo != nil {
			updates["related_to"] = *req.RelatedTo
		}
		if req.Children != nil {
			updates["children"] = *req.Children
		}
		if req.Context != nil {
			updates["context"] = req.Context
		}

		bead, err := s.app.UpdateBead(id, updates)
		if err != nil {
			if strings.Contains(err.Error(), "not found") {
				s.respondError(w, http.StatusNotFound, err.Error())
			} else {
				s.respondError(w, http.StatusInternalServerError, err.Error())
			}
			return
		}

		// Moving a bead to in_progress is an implicit "start working on this."
		// Wake the project executor so a worker claims the bead immediately
		// instead of waiting for the next poll cycle.
		if req.Status != nil && models.TaskStatus(*req.Status) == models.TaskStatusInProgress {
			s.app.WakeProject(bead.ProjectID)
		}

		s.respondJSON(w, http.StatusOK, bead)

	default:
		s.respondError(w, http.StatusMethodNotAllowed, "Method not allowed")
	}
}

// handleDecisions handles GET /api/v1/decisions
func (s *Server) handleDecisions(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		s.respondError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}

	// Parse query parameters
	statusStr := r.URL.Query().Get("status")
	priorityStr := r.URL.Query().Get("priority")

	filters := make(map[string]interface{})
	if statusStr != "" {
		filters["status"] = models.TaskStatus(statusStr)
	}
	if priorityStr != "" {
		if priority, err := strconv.Atoi(priorityStr); err == nil {
			filters["priority"] = models.TaskPriority(priority)
		}
	}

	decisions, err := s.app.GetDecisionManager().ListDecisions(filters)
	if err != nil {
		s.respondError(w, http.StatusInternalServerError, err.Error())
		return
	}

	s.respondJSON(w, http.StatusOK, decisions)
}

// handleDecision handles GET /api/v1/decisions/{id} and POST /api/v1/decisions/{id}/decide
func (s *Server) handleDecision(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimPrefix(r.URL.Path, "/api/v1/decisions/")
	parts := strings.Split(path, "/")
	id := parts[0]

	// Handle /decide endpoint
	if len(parts) > 1 && parts[1] == "decide" {
		if r.Method != http.MethodPost {
			s.respondError(w, http.StatusMethodNotAllowed, "Method not allowed")
			return
		}

		var req struct {
			DeciderID string `json:"decider_id"`
			Decision  string `json:"decision"`
			Rationale string `json:"rationale"`
		}
		if err := s.parseJSON(r, &req); err != nil {
			s.respondError(w, http.StatusBadRequest, "Invalid request body")
			return
		}

		if req.Decision == "" || req.Rationale == "" {
			s.respondError(w, http.StatusBadRequest, "decision and rationale are required")
			return
		}

		if err := s.app.MakeDecision(id, req.DeciderID, req.Decision, req.Rationale); err != nil {
			s.respondError(w, http.StatusInternalServerError, err.Error())
			return
		}

		s.respondJSON(w, http.StatusOK, map[string]string{"status": "decided"})
		return
	}

	// Handle regular decision operations
	if r.Method != http.MethodGet {
		s.respondError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}

	decision, err := s.app.GetDecisionManager().GetDecision(id)
	if err != nil {
		s.respondError(w, http.StatusNotFound, "Decision not found")
		return
	}
	s.respondJSON(w, http.StatusOK, decision)
}

// handleFileLocks handles GET/POST /api/v1/file-locks
func (s *Server) handleFileLocks(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		projectID := r.URL.Query().Get("project_id")

		var locks []*models.FileLock
		if projectID != "" {
			locks = s.app.GetFileLockManager().ListLocksByProject(projectID)
		} else {
			locks = s.app.GetFileLockManager().ListLocks()
		}

		s.respondJSON(w, http.StatusOK, locks)

	case http.MethodPost:
		var req struct {
			FilePath  string `json:"file_path"`
			ProjectID string `json:"project_id"`
			AgentID   string `json:"agent_id"`
			BeadID    string `json:"bead_id"`
		}
		if err := s.parseJSON(r, &req); err != nil {
			s.respondError(w, http.StatusBadRequest, "Invalid request body")
			return
		}

		if req.FilePath == "" || req.ProjectID == "" || req.AgentID == "" {
			s.respondError(w, http.StatusBadRequest, "file_path, project_id, and agent_id are required")
			return
		}

		lock, err := s.app.RequestFileAccess(req.ProjectID, req.FilePath, req.AgentID, req.BeadID)
		if err != nil {
			if errors.Is(err, loominternal.ErrFileLocked) {
				s.respondError(w, http.StatusConflict, err.Error())
			} else {
				s.respondError(w, http.StatusInternalServerError, err.Error())
			}
			return
		}

		s.respondJSON(w, http.StatusCreated, lock)

	default:
		s.respondError(w, http.StatusMethodNotAllowed, "Method not allowed")
	}
}

// handleFileLock handles DELETE /api/v1/file-locks/{project_id}/{path}
func (s *Server) handleFileLock(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodDelete {
		s.respondError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}

	path := strings.TrimPrefix(r.URL.Path, "/api/v1/file-locks/")
	parts := strings.SplitN(path, "/", 2)

	if len(parts) < 2 {
		s.respondError(w, http.StatusBadRequest, "Invalid path")
		return
	}

	projectID := parts[0]
	filePath := parts[1]

	// Get agent ID from request (could be from body or query)
	agentID := r.URL.Query().Get("agent_id")
	if agentID == "" {
		s.respondError(w, http.StatusBadRequest, "agent_id is required")
		return
	}

	if err := s.app.ReleaseFileAccess(projectID, filePath, agentID); err != nil {
		s.respondError(w, http.StatusNotFound, err.Error())
		return
	}

	w.WriteHeader(http.StatusNoContent)
}

// handleWorkGraph handles GET /api/v1/work-graph
func (s *Server) handleWorkGraph(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		s.respondError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}

	projectID := r.URL.Query().Get("project_id")

	graph, err := s.app.GetWorkGraph(projectID)
	if err != nil {
		s.respondError(w, http.StatusInternalServerError, err.Error())
		return
	}

	s.respondJSON(w, http.StatusOK, graph)
}
