package audit

import (
	"testing"
)

func TestNewRunner_Defaults(t *testing.T) {
	mock := &mockBeadCreator{}
	runner := NewRunner("loom", "/tmp/test", 0, mock)

	if runner.projectID != "loom" {
		t.Errorf("projectID = %q, want %q", runner.projectID, "loom")
	}
	if runner.projectPath != "/tmp/test" {
		t.Errorf("projectPath = %q, want %q", runner.projectPath, "/tmp/test")
	}
	if runner.intervalMinutes != 30 {
		t.Errorf("intervalMinutes = %d, want 30 (default)", runner.intervalMinutes)
	}
	if runner.activity == nil {
		t.Error("expected non-nil activity")
	}
	if runner.beadCreator == nil {
		t.Error("expected non-nil beadCreator")
	}
}

func TestNewRunner_CustomInterval(t *testing.T) {
	runner := NewRunner("proj", ".", 15, nil)
	if runner.intervalMinutes != 15 {
		t.Errorf("intervalMinutes = %d, want 15", runner.intervalMinutes)
	}
}
