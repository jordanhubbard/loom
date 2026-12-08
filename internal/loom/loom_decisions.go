package loom

import (
	"fmt"
	"strings"
	"time"

	"github.com/jordanhubbard/loom/internal/decision"
	"github.com/jordanhubbard/loom/internal/eventbus"
	"github.com/jordanhubbard/loom/pkg/models"
)

func (a *Loom) GetDecisionManager() *decision.Manager {
	return a.decisionManager
}
func (a *Loom) MakeDecision(decisionID, deciderID, decisionText, rationale string) error {
	// Verify decider exists (could be agent or user)
	// For users, we'll allow any decider ID starting with "user-"
	if !strings.HasPrefix(deciderID, "user-") {
		if _, err := a.agentManager.GetAgent(deciderID); err != nil {
			return fmt.Errorf("decider not found: %w", err)
		}
	}

	// Make decision
	if err := a.decisionManager.MakeDecision(decisionID, deciderID, decisionText, rationale); err != nil {
		return fmt.Errorf("failed to make decision: %w", err)
	}

	// Unblock dependent beads
	if err := a.UnblockDependents(decisionID); err != nil {
		return fmt.Errorf("failed to unblock dependents: %w", err)
	}

	if a.eventBus != nil {
		if d, err := a.decisionManager.GetDecision(decisionID); err == nil && d != nil {
			_ = a.eventBus.Publish(&eventbus.Event{
				Type:      eventbus.EventTypeDecisionResolved,
				Source:    "decision-manager",
				ProjectID: d.ProjectID,
				Data: map[string]interface{}{
					"decision_id": decisionID,
					"decision":    decisionText,
					"decider_id":  deciderID,
				},
			})
		}
	}

	_ = a.applyCEODecisionToParent(decisionID)

	return nil
}
func (a *Loom) applyCEODecisionToParent(decisionID string) error {
	d, err := a.decisionManager.GetDecision(decisionID)
	if err != nil || d == nil || d.Context == nil {
		return nil
	}
	if d.Context["escalated_to"] != "ceo" {
		return nil
	}
	parentID := d.Parent
	if parentID == "" {
		return nil
	}

	// The parent bead goes back to its owner in every case except "deny".
	// Escalations are for real-world constraints (money, accounts, tokens);
	// "approve" means "go ahead", not "the work is done". The owner is
	// tracked in context, so reopening without an assignee keeps it.
	decision := strings.ToLower(strings.TrimSpace(d.Decision))
	now := time.Now().UTC().Format(time.RFC3339)
	reopen := func(extra map[string]string) {
		ctx := map[string]string{"ceo_comment": d.Rationale, "blocked_reason": ""}
		if owner := d.Context["returned_to"]; owner != "" {
			ctx["owner_agent"] = owner
		}
		for k, v := range extra {
			ctx[k] = v
		}
		_, _ = a.UpdateBead(parentID, map[string]interface{}{
			"status":  models.TaskStatusOpen,
			"context": ctx,
		})
	}
	switch decision {
	case "approve":
		reopen(map[string]string{"ceo_approved_at": now})
	case "deny":
		// Denied means we're not doing it. Close it with the reason rather
		// than bouncing it to another agent who'll hit the same wall.
		_, _ = a.UpdateBead(parentID, map[string]interface{}{
			"status": models.TaskStatusClosed,
			"context": map[string]string{
				"ceo_denied_at": now,
				"ceo_comment":   d.Rationale,
				"close_reason":  "denied: " + d.Rationale,
			},
		})
	case "needs_more_info":
		reopen(map[string]string{"ceo_needs_more_info_at": now})
	}
	a.signalDecision(parentID, decision, d.Rationale, d.DeciderID)
	return nil
}
func (a *Loom) GetPendingDecisions() ([]string, error) {
	if a.decisionManager == nil {
		return nil, fmt.Errorf("decision manager not available")
	}
	decisions, err := a.decisionManager.GetPendingDecisions(nil)
	if err != nil {
		return nil, fmt.Errorf("failed to get pending decisions: %w", err)
	}
	ids := make([]string, 0, len(decisions))
	for _, d := range decisions {
		ids = append(ids, d.ID)
	}
	return ids, nil
}
