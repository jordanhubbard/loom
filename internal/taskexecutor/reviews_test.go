package taskexecutor

import (
	"testing"
	"time"

	"github.com/jordanhubbard/loom/pkg/models"
)

type fakeReviewBeads struct{ beads []*models.Task }

func (f *fakeReviewBeads) ListTasks(map[string]interface{}) ([]*models.Task, error) {
	return f.beads, nil
}
func (f *fakeReviewBeads) CreateTask(title, description string, priority models.TaskPriority, beadType, projectID string) (*models.Task, error) {
	return &models.Task{ID: "new"}, nil
}

func closedBead(id, agent string, ctx map[string]string, due *time.Time) *models.Task {
	c := map[string]string{ctxDeliveredBy: agent}
	for k, v := range ctx {
		c[k] = v
	}
	return &models.Task{ID: id, Status: models.TaskStatusClosed, Priority: models.TaskPriorityP2,
		UpdatedAt: time.Now(), Context: c, DueDate: due}
}

func TestReviewRewardsShippingNotChurn(t *testing.T) {
	ag := &models.Agent{ID: "a1", Name: "Shipper"}
	past := time.Now().Add(-time.Hour)

	shipper := &ReviewManager{reviews: map[string][]*AgentReview{}, beadManager: &fakeReviewBeads{beads: []*models.Task{
		closedBead("b1", "a1", nil, nil),
		closedBead("b2", "a1", nil, nil),
		closedBead("b3", "a1", map[string]string{ctxDeliveredLate: "false"}, &past),
	}}}
	r := shipper.reviewAgent(ag, nil)
	if r == nil || r.Grade != "A" {
		t.Fatalf("one-run, on-time deliveries should grade A, got %+v", r)
	}

	churner := &ReviewManager{reviews: map[string][]*AgentReview{}, beadManager: &fakeReviewBeads{beads: []*models.Task{
		closedBead("b1", "a1", map[string]string{ctxRuns: "4", ctxHandoffs: "2"}, nil),
		closedBead("b2", "a1", map[string]string{ctxRuns: "5", ctxHandoffs: "1"}, nil),
		closedBead("b3", "a1", map[string]string{ctxRuns: "3", ctxDeliveredLate: "true"}, &past),
	}}}
	r2 := churner.reviewAgent(ag, nil)
	if r2 == nil || r2.WeightedScore >= r.WeightedScore {
		t.Fatalf("bouncing, late work should score below clean shipping: %v vs %v", r2, r)
	}
	if r2.Handoffs != 3 || r2.OnTimeRate != 0 {
		t.Errorf("handoffs=%d on_time=%.2f, want 3 and 0", r2.Handoffs, r2.OnTimeRate)
	}

	someoneElse := &ReviewManager{reviews: map[string][]*AgentReview{}, beadManager: &fakeReviewBeads{beads: []*models.Task{
		closedBead("b1", "a2", map[string]string{ctxOwnerAgent: "a1"}, nil),
		closedBead("b2", "a2", nil, nil),
		closedBead("b3", "a2", nil, nil),
	}}}
	if r3 := someoneElse.reviewAgent(ag, nil); r3 != nil {
		t.Errorf("credit goes to whoever delivered, not a previous owner; got %+v", r3)
	}
}
