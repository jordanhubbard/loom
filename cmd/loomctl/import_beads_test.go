package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestReadLegacyBeads(t *testing.T) {
	dir := t.TempDir()
	write := func(name, body string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("a.yaml", "id: loom-a\ntype: bug\ntitle: Open one\ndescription: d\nstatus: open\npriority: 1\ntags: [go]\ncontext:\n  agent_tokens: \"99\"\n")
	write("b.yaml", "id: loom-b\ntitle: Done one\nstatus: closed\npriority: 2\n")
	write("c.yaml", "id: loom-c\nstatus: open\n") // no title: skipped

	open, err := readLegacyBeads(dir, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(open) != 1 || open[0].ID != "loom-a" {
		t.Fatalf("open beads = %+v", open)
	}
	all, _ := readLegacyBeads(dir, false)
	if len(all) != 2 {
		t.Fatalf("with closed: %d beads, want 2", len(all))
	}

	body := importBody(open[0], "loom")
	if body["project_id"] != "loom" || body["type"] != "bug" || body["priority"] != 1 {
		t.Errorf("body = %v", body)
	}
	ctx := body["context"].(map[string]string)
	if ctx["imported_from"] != "loom-a" || len(ctx) != 1 {
		t.Errorf("run bookkeeping should be dropped, got context %v", ctx)
	}
}
