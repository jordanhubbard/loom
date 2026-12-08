package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"go.temporal.io/api/serviceerror"

	"github.com/jordanhubbard/loom/internal/engine"
	"github.com/jordanhubbard/loom/internal/loom"
)

// Engine endpoints: the live state of task and project workflows, and the
// two ways a person steers a task (unblock, reassign).
//
//	GET  /api/v1/tasks/{id}/run              live workflow state
//	POST /api/v1/tasks/{id}/unblock          {"reason": "...", "fresh_owner": false}
//	POST /api/v1/tasks/{id}/reassign         {"agent_id": "..."}
//	GET  /api/v1/engine/runs?project=&phase=&limit=
//	GET  /api/v1/engine/projects/{id}

// handleTaskEngine serves /api/v1/beads/{id}/{run,unblock,reassign}.
func (s *Server) handleTaskEngine(w http.ResponseWriter, r *http.Request, id, op string) {
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	who := "api"
	if u := r.Header.Get("X-User"); u != "" {
		who = u
	}

	switch op {
	case "run":
		if r.Method != http.MethodGet {
			s.respondError(w, http.StatusMethodNotAllowed, "Method not allowed")
			return
		}
		st, err := s.app.TaskRunState(ctx, id)
		if err != nil {
			s.respondEngineError(w, err, "no workflow is running for "+id)
			return
		}
		s.respondJSON(w, http.StatusOK, st)

	case "unblock":
		if r.Method != http.MethodPost {
			s.respondError(w, http.StatusMethodNotAllowed, "Method not allowed")
			return
		}
		var req struct {
			Reason     string `json:"reason"`
			FreshOwner bool   `json:"fresh_owner"`
		}
		if err := s.parseJSON(r, &req); err != nil {
			s.respondError(w, http.StatusBadRequest, "Invalid request body")
			return
		}
		if err := s.app.UnblockTask(ctx, id, who, req.Reason, req.FreshOwner); err != nil {
			s.respondEngineError(w, err, "no workflow is waiting on "+id)
			return
		}
		s.respondJSON(w, http.StatusAccepted, map[string]string{"status": "unblocked"})

	case "reassign":
		if r.Method != http.MethodPost {
			s.respondError(w, http.StatusMethodNotAllowed, "Method not allowed")
			return
		}
		var req struct {
			AgentID string `json:"agent_id"`
		}
		if err := s.parseJSON(r, &req); err != nil || req.AgentID == "" {
			s.respondError(w, http.StatusBadRequest, "agent_id is required")
			return
		}
		st, err := s.app.ReassignTask(ctx, id, req.AgentID, who)
		if err != nil {
			if strings.Contains(err.Error(), "run is in progress") {
				s.respondError(w, http.StatusConflict, err.Error())
				return
			}
			s.respondEngineError(w, err, "no workflow is running for "+id)
			return
		}
		s.respondJSON(w, http.StatusOK, st)
	}
}

// handleEngine serves /api/v1/engine/...
func (s *Server) handleEngine(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		s.respondError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	rest := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/v1/engine"), "/")

	switch {
	case rest == "runs":
		q := r.URL.Query()
		filter := ""
		if phase := q.Get("phase"); phase != "" {
			filter = fmt.Sprintf("%s = %q", engine.SAPhase, phase)
		}
		if owner := q.Get("owner"); owner != "" {
			if filter != "" {
				filter += " AND "
			}
			filter += fmt.Sprintf("%s = %q", engine.SAOwner, owner)
		}
		limit, _ := strconv.Atoi(q.Get("limit"))
		rows, err := s.app.ListTaskRuns(ctx, q.Get("project"), filter, limit)
		if err != nil {
			s.respondEngineError(w, err, "")
			return
		}
		s.respondJSON(w, http.StatusOK, rows)

	case strings.HasPrefix(rest, "projects/"):
		id := strings.TrimPrefix(rest, "projects/")
		st, err := s.app.ProjectRunState(ctx, id)
		if err != nil {
			s.respondEngineError(w, err, "no workflow is running for project "+id)
			return
		}
		s.respondJSON(w, http.StatusOK, st)

	default:
		s.respondError(w, http.StatusNotFound, "not found")
	}
}

func (s *Server) respondEngineError(w http.ResponseWriter, err error, notFound string) {
	var nf *serviceerror.NotFound
	switch {
	case strings.Contains(err.Error(), "engine is not running"):
		s.respondError(w, http.StatusServiceUnavailable, err.Error())
	case errors.Is(err, loom.ErrWorkspaceBusy):
		s.respondError(w, http.StatusConflict, err.Error())
	case notFound != "" && errors.As(err, &nf):
		s.respondError(w, http.StatusNotFound, notFound)
	default:
		s.respondError(w, http.StatusBadGateway, err.Error())
	}
}
