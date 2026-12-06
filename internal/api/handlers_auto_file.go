package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/jordanhubbard/loom/pkg/models"
)

// AutoFileBugRequest represents an automatically filed bug report
type AutoFileBugRequest struct {
	Title      string                 `json:"title"`       // User-provided or auto-generated title
	Source     string                 `json:"source"`      // "frontend" or "backend"
	ErrorType  string                 `json:"error_type"`  // e.g., "javascript_error", "api_error", "panic"
	Message    string                 `json:"message"`     // Error message
	StackTrace string                 `json:"stack_trace"` // Stack trace if available
	Context    map[string]interface{} `json:"context"`     // Additional context (URL, user agent, etc.)
	Severity   string                 `json:"severity"`    // "critical", "high", "medium", "low"
	OccurredAt time.Time              `json:"occurred_at"` // When the error occurred
}

// HandleAutoFileBug handles automatic bug report filing
func (s *Server) HandleAutoFileBug(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	var req AutoFileBugRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		s.respondError(w, http.StatusBadRequest, fmt.Sprintf("Invalid request body: %v", err))
		return
	}

	// Validate required fields
	if req.Title == "" {
		req.Title = fmt.Sprintf("%s error", req.ErrorType)
	}
	if req.Source == "" {
		req.Source = "unknown"
	}
	if req.OccurredAt.IsZero() {
		req.OccurredAt = time.Now()
	}

	// Create bead with [auto-filed] prefix
	title := fmt.Sprintf("[auto-filed] [%s] %s", req.Source, req.Title)

	// Build description
	description := fmt.Sprintf(`## Auto-Filed Bug Report

**Source:** %s
**Error Type:** %s
**Severity:** %s
**Occurred At:** %s

### Error Message
%s

### Stack Trace
%s

### Context
%s

---
*This bug was automatically filed by the Loom error tracking system.*
*Will be automatically routed to the appropriate specialist for investigation.*
`,
		req.Source,
		req.ErrorType,
		req.Severity,
		req.OccurredAt.Format(time.RFC3339),
		req.Message,
		req.StackTrace,
		formatContext(req.Context),
	)

	// Determine priority based on severity
	priority := models.TaskPriority(1) // Default P1 (High)
	switch req.Severity {
	case "critical":
		priority = models.TaskPriority(0) // P0 (Critical)
	case "high":
		priority = models.TaskPriority(1) // P1 (High)
	case "medium":
		priority = models.TaskPriority(2) // P2 (Normal)
	case "low":
		priority = models.TaskPriority(3) // P3 (Low)
	}

	// Check circuit breaker before filing
	if s.isAutoFileCircuitOpen() {
		s.respondError(w, http.StatusServiceUnavailable, "Auto-file circuit breaker is open")
		return
	}

	if s.app == nil {
		s.respondError(w, http.StatusServiceUnavailable, "Application not initialized")
		return
	}

	projectID := s.defaultProjectID()
	if projectID == "" {
		s.respondError(w, http.StatusServiceUnavailable, "No projects available for auto-filing")
		return
	}

	// Create the bead
	bead, err := s.app.CreateBead(title, description, priority, "bug", projectID)
	if err != nil {
		s.respondError(w, http.StatusInternalServerError, fmt.Sprintf("Failed to create bead: %v", err))
		return
	}

	// NOTE: Do NOT assign to QA Engineer here - let the auto-bug router
	// analyze the bug and route it to the appropriate specialist agent.
	// The dispatcher will handle assignment after routing.
	//
	// Old code (disabled):
	// if err := s.assignToQAEngineer(bead.ID, projectID); err != nil {
	// 	fmt.Printf("[WARN] Failed to assign auto-filed bead %s to QA Engineer: %v\n", bead.ID, err)
	// }

	// Add tags
	updates := map[string]interface{}{
		"tags": []string{"auto-filed", req.Source, req.ErrorType},
	}
	if _, err := s.app.UpdateBead(bead.ID, updates); err != nil {
		fmt.Printf("[WARN] Failed to update tags for bead %s: %v\n", bead.ID, err)
	}

	s.respondJSON(w, http.StatusCreated, map[string]interface{}{
		"bead_id": bead.ID,
		"message": "Bug report filed automatically. Will be auto-routed to specialist.",
	})
}

// formatContext converts context map to readable string
func formatContext(ctx map[string]interface{}) string {
	if len(ctx) == 0 {
		return "No additional context"
	}

	result := "```json\n"
	data, err := json.MarshalIndent(ctx, "", "  ")
	if err != nil {
		return fmt.Sprintf("Error formatting context: %v", err)
	}
	result += string(data)
	result += "\n```"
	return result
}
