package engine

import (
	"sort"
	"time"

	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/workflow"
)

// JobWorkflow runs one named background job. Temporal Schedules start it
// (schedules.go); a job that's still running when the next tick comes is
// skipped, not doubled.
func JobWorkflow(ctx workflow.Context, name string, timeout time.Duration) error {
	if timeout <= 0 {
		timeout = 10 * time.Minute
	}
	var a *Activities
	ctx = workflow.WithActivityOptions(ctx, workflow.ActivityOptions{
		StartToCloseTimeout: timeout,
		RetryPolicy: &temporal.RetryPolicy{
			InitialInterval:        5 * time.Second,
			BackoffCoefficient:     2,
			MaximumAttempts:        3,
			NonRetryableErrorTypes: []string{"UnknownJob"},
		},
	})
	return workflow.ExecuteActivity(ctx, a.RunJob, name).Get(ctx, nil)
}

func sortStrings(s []string) { sort.Strings(s) }
