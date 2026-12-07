package api

import "net/http"

// handleSystemStatus handles GET /api/v1/system/status: whether the engine is
// running work.
func (s *Server) handleSystemStatus(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		s.respondError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}
	s.respondJSON(w, http.StatusOK, s.engineStatus())
}

// engineStatus describes the Temporal engine for the status endpoints.
func (s *Server) engineStatus() map[string]interface{} {
	if s.app == nil || s.app.Engine() == nil {
		return map[string]interface{}{
			"state":  "stopped",
			"reason": "the Temporal engine is not running; no task will run until it is",
		}
	}
	e := s.app.Engine()
	return map[string]interface{}{
		"state":      "running",
		"reason":     "tasks run as Temporal workflows",
		"namespace":  e.Namespace(),
		"task_queue": e.TaskQueue(),
	}
}
