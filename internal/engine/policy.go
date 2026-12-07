package engine

import "fmt"

// Run policy. One task workflow owns a task from claim to close; these rules
// decide what it does after each agent run. They are plain functions so the
// workflow stays deterministic and the rules are testable without Temporal.

const (
	// ShipNowAfterRuns: after this many unfinished runs I tell the owner to
	// land what works and file one follow-up for the rest.
	ShipNowAfterRuns = 2
	// MaxRunsPerOwner: after this many unfinished runs the task gets one fresh
	// owner; if that owner stalls too, I block it for a human.
	MaxRunsPerOwner = 4
)

// Terminal reasons an agent run reports (worker.LoopResult.TerminalReason).
const (
	ReasonCompleted     = "completed"
	ReasonEscalated     = "escalated"
	ReasonParseFailures = "parse_failures"
)

// Step is what the task workflow does next.
type Step int

const (
	// StepDeliver: the owner closed the task. Record delivery and finish.
	StepDeliver Step = iota
	// StepRunAgain: same owner, another run, conversation kept.
	StepRunAgain
	// StepFreshOwner: drop the owner and the conversation; route again.
	StepFreshOwner
	// StepAwaitDecision: the owner escalated a real-world limit. Block the
	// task and wait for the decision signal.
	StepAwaitDecision
	// StepBlock: nobody can land this. Block it for a human and wait for an
	// unblock signal.
	StepBlock
)

func (s Step) String() string {
	return [...]string{"deliver", "run_again", "fresh_owner", "await_decision", "block"}[s]
}

// Ownership is the task's ownership record, kept in workflow state and
// mirrored to the tracker's context map.
type Ownership struct {
	Owner    string `json:"owner"`
	Runs     int    `json:"runs"`     // unfinished runs by the current owner
	Handoffs int    `json:"handoffs"` // times ownership moved
	ShipNow  bool   `json:"ship_now"`
}

// Decide applies the run policy to a finished run. escalationLanded reports
// whether the escalation actually reached a decision-maker; a failed
// escalation counts as an unfinished run.
func Decide(o Ownership, reason string, escalationLanded bool) (Ownership, Step, string) {
	switch reason {
	case ReasonCompleted:
		return o, StepDeliver, ""
	case ReasonEscalated:
		if escalationLanded {
			return o, StepAwaitDecision, "escalated: waiting on a decision"
		}
		reason = "escalation_failed"
	}

	o.Runs++
	if o.Runs >= ShipNowAfterRuns {
		o.ShipNow = true
	}
	if o.Runs < MaxRunsPerOwner {
		return o, StepRunAgain, ""
	}
	if o.Handoffs == 0 {
		// Fresh eyes, once.
		return Ownership{Handoffs: 1}, StepFreshOwner, ""
	}
	return o, StepBlock, fmt.Sprintf("stalled: %d runs without landing a change (last: %s)", o.Runs, reason)
}
