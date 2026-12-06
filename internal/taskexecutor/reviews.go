package taskexecutor

import (
	"context"
	"fmt"
	"log"
	"math"
	"strings"
	"sync"
	"time"

	"github.com/jordanhubbard/loom/internal/persona"
	"github.com/jordanhubbard/loom/pkg/models"
)

const (
	reviewInterval    = 7 * 24 * time.Hour
	fireThreshold     = 2 // Consecutive D/F cycles before termination
	minBeadsForReview = 3
)

// Priority weights: P0 work counts more than P3 work.
var priorityWeight = map[models.TaskPriority]float64{
	models.TaskPriorityP0: 4.0,
	models.TaskPriorityP1: 2.5,
	models.TaskPriorityP2: 1.5,
	models.TaskPriorityP3: 1.0,
}

// turnsForFullCredit is how many runs a bead may take before efficiency
// credit starts dropping. One run is ideal; two is fine. Beyond that the
// work is bouncing.
const turnsForFullCredit = 2.0

// AgentReview is the outcome of a single performance review cycle.
type AgentReview struct {
	AgentID        string    `json:"agent_id"`
	AgentName      string    `json:"agent_name"`
	PersonaName    string    `json:"persona_name"`
	Grade          string    `json:"grade"`
	WeightedScore  float64   `json:"weighted_score"`
	BeadsAttempted int       `json:"beads_attempted"`
	BeadsClosed    int       `json:"beads_closed"`
	BeadsBlocked   int       `json:"beads_blocked"`
	OnTimeRate     float64   `json:"on_time_rate"` // closed-on-time / closed-with-deadline
	Handoffs       int       `json:"handoffs"`     // times beads this agent closed changed hands
	Efficiency     float64   `json:"efficiency"`
	ReviewedAt     time.Time `json:"reviewed_at"`
	Action         string    `json:"action"`
	Breakdown      string    `json:"breakdown"` // Human-readable explanation
}

// ReviewManager runs weekly performance reviews for all agents.
type ReviewManager struct {
	agentManager   AgentManager
	beadManager    BeadManagerForReview
	personaManager *persona.Manager
	ceoEscalator   CEOEscalator
	reviews        map[string][]*AgentReview
	mu             sync.RWMutex
}

// BeadManagerForReview is the subset of the bead manager needed for reviews.
type BeadManagerForReview interface {
	ListTasks(filter map[string]interface{}) ([]*models.Task, error)
	CreateTask(title, description string, priority models.TaskPriority, taskType, projectID string) (*models.Task, error)
}

func NewReviewManager(am AgentManager, bm BeadManagerForReview, pm *persona.Manager) *ReviewManager {
	return &ReviewManager{
		agentManager:   am,
		beadManager:    bm,
		personaManager: pm,
		reviews:        make(map[string][]*AgentReview),
	}
}

func (rm *ReviewManager) SetCEOEscalator(esc CEOEscalator) {
	rm.mu.Lock()
	defer rm.mu.Unlock()
	rm.ceoEscalator = esc
}

// StartReviewLoop runs the weekly performance review cycle.
func (rm *ReviewManager) StartReviewLoop(ctx context.Context) {
	log.Printf("[Reviews] Performance review system started (interval: %v)", reviewInterval)

	select {
	case <-ctx.Done():
		return
	case <-time.After(24 * time.Hour):
	}

	rm.RunReviewCycle(ctx)

	ticker := time.NewTicker(reviewInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			rm.RunReviewCycle(ctx)
		}
	}
}

// RunReviewCycle reviews all agents and takes action on poor performers.
func (rm *ReviewManager) RunReviewCycle(ctx context.Context) {
	if rm.agentManager == nil {
		return
	}

	agents := rm.agentManager.ListAgents()
	if len(agents) == 0 {
		return
	}

	log.Printf("[Reviews] Starting performance review cycle for %d agents", len(agents))

	var reviewed, warned, optimized, fired int
	for _, ag := range agents {
		if ag == nil {
			continue
		}

		review := rm.reviewAgent(ag, agents)
		if review == nil {
			continue
		}

		rm.mu.Lock()
		rm.reviews[ag.ID] = append(rm.reviews[ag.ID], review)
		if len(rm.reviews[ag.ID]) > 12 {
			rm.reviews[ag.ID] = rm.reviews[ag.ID][len(rm.reviews[ag.ID])-12:]
		}
		rm.mu.Unlock()

		reviewed++

		switch review.Action {
		case "warning":
			warned++
			log.Printf("[Reviews] %s (%s): grade %s (score %.1f) — WARNING\n  %s",
				review.AgentName, review.PersonaName, review.Grade, review.WeightedScore, review.Breakdown)
		case "self_optimize":
			optimized++
			log.Printf("[Reviews] %s (%s): grade %s (score %.1f) — self-optimization triggered\n  %s",
				review.AgentName, review.PersonaName, review.Grade, review.WeightedScore, review.Breakdown)
			rm.triggerSelfOptimization(ctx, ag, review)
		case "fired":
			fired++
			log.Printf("[Reviews] %s (%s): grade %s (score %.1f) — TERMINATED\n  %s",
				review.AgentName, review.PersonaName, review.Grade, review.WeightedScore, review.Breakdown)
			rm.fireAgent(ctx, ag, review)
		default:
			log.Printf("[Reviews] %s (%s): grade %s (score %.1f)\n  %s",
				review.AgentName, review.PersonaName, review.Grade, review.WeightedScore, review.Breakdown)
		}
	}

	log.Printf("[Reviews] Review cycle complete: %d reviewed, %d warned, %d self-optimized, %d fired",
		reviewed, warned, optimized, fired)
}

// reviewAgent scores a single agent over the review window.
// The scoring rewards shipping, and nothing else:
//
//  1. Completion (60%): closed beads weighted by priority, against everything
//     the agent owned (closed + blocked + still open).
//  2. Turns (25%): how many runs each closed bead took. One or two runs gets
//     full credit; work that bounces between runs or agents loses it.
//  3. On time (15%): share of closed beads with a deadline that landed before
//     it. Beads without a deadline don't count against anyone.
//
// There is no credit for meetings, consultations, or reviewing other agents'
// work. Those only matter if they get something shipped.
func (rm *ReviewManager) reviewAgent(ag *models.Agent, allAgents []*models.Agent) *AgentReview {
	allBeads, err := rm.beadManager.ListTasks(map[string]interface{}{
		"project_id": ag.ProjectID,
	})
	if err != nil {
		return nil
	}

	windowStart := time.Now().Add(-reviewInterval)

	var (
		attempted       int
		closed          int
		blocked         int
		weightedClosed  float64
		weightedBlocked float64
		efficiencySum   float64
		efficiencyCount int
		withDeadline    int
		onTime          int
		handoffs        int
	)

	for _, b := range allBeads {
		if b == nil || b.UpdatedAt.Before(windowStart) {
			continue
		}
		if !isOwnedBy(b, ag) {
			continue
		}

		pw := priorityWeight[b.Priority]
		if pw == 0 {
			pw = 1.0
		}

		attempted++
		switch b.Status {
		case models.TaskStatusClosed:
			closed++
			weightedClosed += pw

			turns := 1.0
			if b.Context != nil {
				turns += float64(atoiSafe(b.Context[ctxRuns]) + atoiSafe(b.Context["dispatch_count"]))
				h := atoiSafe(b.Context[ctxHandoffs])
				handoffs += h
				turns += float64(h)
			}
			efficiencySum += math.Min(1.0, turnsForFullCredit/turns)
			efficiencyCount++

			if b.DueDate != nil {
				withDeadline++
				if b.Context == nil || b.Context[ctxDeliveredLate] != "true" {
					onTime++
				}
			}

		case models.TaskStatusBlocked:
			blocked++
			weightedBlocked += pw
		}
	}

	if attempted < minBeadsForReview {
		return nil
	}

	efficiency := 1.0
	if efficiencyCount > 0 {
		efficiency = efficiencySum / float64(efficiencyCount)
	}
	onTimeRate := 1.0
	if withDeadline > 0 {
		onTimeRate = float64(onTime) / float64(withDeadline)
	}

	weightedAttempted := weightedClosed + weightedBlocked + float64(attempted-closed-blocked)
	completionScore := 0.0
	if weightedAttempted > 0 {
		completionScore = (weightedClosed / weightedAttempted) * 60.0
	}
	efficiencyScore := efficiency * 25.0
	onTimeScore := onTimeRate * 15.0
	totalScore := completionScore + efficiencyScore + onTimeScore

	grade := scoreToGrade(totalScore)

	breakdown := fmt.Sprintf("owned=%d closed=%d(wt=%.1f) blocked=%d(wt=%.1f) handoffs=%d eff=%.0f%% on_time=%d/%d | completion=%.1f/60 turns=%.1f/25 on_time=%.1f/15 → total=%.1f/100",
		attempted, closed, weightedClosed, blocked, weightedBlocked,
		handoffs, efficiency*100, onTime, withDeadline,
		completionScore, efficiencyScore, onTimeScore, totalScore)

	review := &AgentReview{
		AgentID:        ag.ID,
		AgentName:      ag.Name,
		PersonaName:    ag.PersonaName,
		Grade:          grade,
		WeightedScore:  totalScore,
		BeadsAttempted: attempted,
		BeadsClosed:    closed,
		BeadsBlocked:   blocked,
		OnTimeRate:     onTimeRate,
		Handoffs:       handoffs,
		Efficiency:     efficiency,
		ReviewedAt:     time.Now().UTC(),
		Breakdown:      breakdown,
	}

	consecutiveLow := rm.consecutiveLowCount(ag.ID)
	switch {
	case grade == "D" || grade == "F":
		if consecutiveLow >= fireThreshold {
			review.Action = "fired"
		} else if consecutiveLow >= 1 {
			review.Action = "self_optimize"
		} else {
			review.Action = "warning"
		}
	default:
		review.Action = "none"
	}

	return review
}

func isOwnedBy(b *models.Task, ag *models.Agent) bool {
	if b.Context != nil {
		// Whoever delivered it gets the credit; otherwise the current owner
		// carries it.
		if by := b.Context[ctxDeliveredBy]; by != "" {
			return by == ag.ID
		}
		if owner := b.Context[ctxOwnerAgent]; owner != "" {
			return owner == ag.ID
		}
		if b.Context["last_assigned_to"] == ag.ID {
			return true
		}
	}
	if b.AssignedTo == ag.ID {
		return true
	}
	return ag.Name != "" && strings.Contains(b.AssignedTo, ag.Name)
}

// scoreToGrade converts a 0-100 composite score to a letter grade.
func scoreToGrade(score float64) string {
	switch {
	case score >= 80:
		return "A"
	case score >= 65:
		return "B"
	case score >= 45:
		return "C"
	case score >= 25:
		return "D"
	default:
		return "F"
	}
}

func (rm *ReviewManager) consecutiveLowCount(agentID string) int {
	rm.mu.RLock()
	defer rm.mu.RUnlock()

	history := rm.reviews[agentID]
	count := 0
	for i := len(history) - 1; i >= 0; i-- {
		if history[i].Grade == "D" || history[i].Grade == "F" {
			count++
		} else {
			break
		}
	}
	return count
}

// triggerSelfOptimization lets an agent rewrite its own MOTIVATION.md or
// PERSONALITY.md. SKILL.md stays fixed — capabilities don't change, but
// approach and communication style can.
func (rm *ReviewManager) triggerSelfOptimization(ctx context.Context, ag *models.Agent, review *AgentReview) {
	_ = ctx
	if rm.beadManager == nil || ag.PersonaName == "" {
		return
	}

	title := "[self-optimize] Rewrite motivation or personality to improve performance"
	desc := fmt.Sprintf("Agent %s received grade %s (score %.0f/100).\n\nBreakdown: %s\n\nRewrite MOTIVATION.md or PERSONALITY.md to address weaknesses and improve performance.",
		ag.Name, review.Grade, review.WeightedScore, review.Breakdown)

	bead, err := rm.beadManager.CreateTask(title, desc, models.TaskPriorityP1, "self-optimization", ag.ProjectID)
	if err != nil {
		log.Printf("[Reviews] Failed to create self-optimization bead for %s: %v", ag.Name, err)
		return
	}

	if bead != nil {
		if bead.Context == nil {
			bead.Context = make(map[string]string)
		}
		bead.Context["self_optimization_for"] = ag.ID
		bead.Context["trigger_grade"] = review.Grade
		bead.Context["trigger_score"] = fmt.Sprintf("%.0f", review.WeightedScore)
		bead.AssignedTo = ag.ID
		log.Printf("[Reviews] Created self-optimization bead %s for %s", bead.ID, ag.Name)
	}
}

func (rm *ReviewManager) fireAgent(ctx context.Context, ag *models.Agent, review *AgentReview) {
	_ = ctx

	reason := fmt.Sprintf("Agent %s (%s) terminated after %d consecutive poor reviews (last: %s, score: %.0f/100). %s",
		ag.Name, ag.PersonaName, fireThreshold+1, review.Grade, review.WeightedScore, review.Breakdown)

	rm.mu.RLock()
	esc := rm.ceoEscalator
	rm.mu.RUnlock()

	if esc != nil {
		_ = esc.EscalateBeadToCEO("", reason, ag.ID)
	}

	if rm.agentManager != nil {
		_ = rm.agentManager.UpdateAgentStatus(ag.ID, "fired")
	}

	log.Printf("[Reviews] FIRED: %s", reason)
}

func (rm *ReviewManager) GetReviews(agentID string) []*AgentReview {
	rm.mu.RLock()
	defer rm.mu.RUnlock()
	return rm.reviews[agentID]
}

func (rm *ReviewManager) GetAllReviews() []*AgentReview {
	rm.mu.RLock()
	defer rm.mu.RUnlock()

	var latest []*AgentReview
	for _, history := range rm.reviews {
		if len(history) > 0 {
			latest = append(latest, history[len(history)-1])
		}
	}
	return latest
}
