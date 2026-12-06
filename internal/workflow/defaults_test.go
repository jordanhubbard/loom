package workflow

import (
	"path/filepath"
	"testing"
)

// The default workflows are single-owner: one node, no approval gates, no
// review or QA hand-offs. Relay-race workflows are what kept beads from
// finishing.
func TestDefaultWorkflowsAreSingleOwner(t *testing.T) {
	files, err := filepath.Glob("../../workflows/defaults/*.yaml")
	if err != nil || len(files) == 0 {
		t.Fatalf("no default workflows found: %v", err)
	}
	for _, f := range files {
		wf, err := LoadWorkflowFromFile(f)
		if err != nil {
			t.Fatalf("%s: %v", f, err)
		}
		roles := map[string]bool{}
		for _, n := range wf.Nodes {
			if n.NodeType == NodeTypeApproval {
				t.Errorf("%s: node %s is an approval gate", wf.ID, n.NodeKey)
			}
			roles[n.RoleRequired] = true
		}
		if len(roles) != 1 {
			t.Errorf("%s: %d roles touch one bead, want 1", wf.ID, len(roles))
		}
	}
}
