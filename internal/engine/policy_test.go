package engine

import "testing"

func TestDecideFollowsTheOwnershipRules(t *testing.T) {
	o := Ownership{Owner: "a1"}
	var step Step

	o, step, _ = Decide(o, ReasonCompleted, false)
	if step != StepDeliver {
		t.Fatalf("completed -> %v", step)
	}

	// Two unfinished runs: SHIP NOW, same owner.
	o, step, _ = Decide(o, "max_iterations", false)
	if step != StepRunAgain || o.ShipNow || o.Runs != 1 {
		t.Fatalf("run 1: %v %+v", step, o)
	}
	o, step, _ = Decide(o, "max_iterations", false)
	if step != StepRunAgain || !o.ShipNow {
		t.Fatalf("run 2 should set SHIP NOW: %v %+v", step, o)
	}
	o, _, _ = Decide(o, "stalled", false)
	o, step, _ = Decide(o, "stalled", false)
	if step != StepFreshOwner || o.Owner != "" || o.Runs != 0 || o.Handoffs != 1 || o.ShipNow {
		t.Fatalf("run 4 should hand to a fresh owner once: %v %+v", step, o)
	}

	o.Owner = "a2"
	for i := 0; i < MaxRunsPerOwner-1; i++ {
		o, _, _ = Decide(o, "stalled", false)
	}
	_, step, why := Decide(o, "stalled", false)
	if step != StepBlock || why == "" {
		t.Fatalf("second owner stalling should block: %v %q", step, why)
	}
}

func TestDecideEscalation(t *testing.T) {
	_, step, why := Decide(Ownership{Owner: "a"}, ReasonEscalated, true)
	if step != StepAwaitDecision || why == "" {
		t.Fatalf("landed escalation -> %v %q", step, why)
	}
	o, step, _ := Decide(Ownership{Owner: "a"}, ReasonEscalated, false)
	if step != StepRunAgain || o.Runs != 1 {
		t.Fatalf("failed escalation counts as an unfinished run: %v %+v", step, o)
	}
}
