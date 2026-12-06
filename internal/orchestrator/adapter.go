package orchestrator

import (
	"github.com/jordanhubbard/loom/internal/tasks"
	"github.com/jordanhubbard/loom/pkg/models"
)

// TaskServiceAdapter adapts tasks.Service to the BeadCreator/BeadUpdater
// interfaces expected by the PDA orchestrator.
type TaskServiceAdapter struct {
	svc *tasks.Service
}

// NewTaskServiceAdapter wraps a tasks.Service for use by the orchestrator.
func NewTaskServiceAdapter(svc *tasks.Service) *TaskServiceAdapter {
	return &TaskServiceAdapter{svc: svc}
}

// CreateBead creates a task with its tags and parent in one write.
func (a *TaskServiceAdapter) CreateBead(projectID, title, description, taskType string, priority int, tags []string, parentID string) (string, error) {
	t, err := a.svc.Create(&models.Task{
		Title:       title,
		Description: description,
		Type:        taskType,
		Priority:    models.TaskPriority(priority),
		ProjectID:   projectID,
		Tags:        tags,
		Parent:      parentID,
	})
	if err != nil {
		return "", err
	}
	return t.ID, nil
}

// UpdateBead delegates to the task service.
func (a *TaskServiceAdapter) UpdateBead(id string, updates map[string]interface{}) error {
	return a.svc.UpdateTask(id, updates)
}
