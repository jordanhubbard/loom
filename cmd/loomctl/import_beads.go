package main

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"gopkg.in/yaml.v3"
)

// legacyBead is the on-disk shape of a .beads/beads/*.yaml file.
type legacyBead struct {
	ID          string            `yaml:"id"`
	Type        string            `yaml:"type"`
	Title       string            `yaml:"title"`
	Description string            `yaml:"description"`
	Status      string            `yaml:"status"`
	Priority    int               `yaml:"priority"`
	ProjectID   string            `yaml:"projectid"`
	Tags        []string          `yaml:"tags"`
	DueDate     *time.Time        `yaml:"duedate"`
	Context     map[string]string `yaml:"context"`
}

// readLegacyBeads loads beads from dir; with openOnly it skips closed ones.
func readLegacyBeads(dir string, openOnly bool) ([]legacyBead, error) {
	files, err := filepath.Glob(filepath.Join(dir, "*.yaml"))
	if err != nil {
		return nil, err
	}
	sort.Strings(files)
	var out []legacyBead
	for _, f := range files {
		raw, err := os.ReadFile(f)
		if err != nil {
			return nil, err
		}
		var b legacyBead
		if err := yaml.Unmarshal(raw, &b); err != nil {
			return nil, fmt.Errorf("%s: %w", f, err)
		}
		if b.Title == "" {
			continue
		}
		if openOnly && b.Status == "closed" {
			continue
		}
		out = append(out, b)
	}
	return out, nil
}

// importBody is the POST /api/v1/tasks payload for one legacy bead. It
// keeps what a person needs and drops my old run bookkeeping.
func importBody(b legacyBead, projectID string) map[string]interface{} {
	body := map[string]interface{}{
		"title":       b.Title,
		"description": strings.TrimSpace(b.Description + "\n\n_Imported from bead " + b.ID + "._"),
		"priority":    b.Priority,
		"project_id":  projectID,
		"context":     map[string]string{"imported_from": b.ID},
	}
	if b.Type != "" {
		body["type"] = b.Type
	}
	if len(b.Tags) > 0 {
		body["tags"] = b.Tags
	}
	if b.DueDate != nil {
		body["due_date"] = b.DueDate.UTC().Format(time.RFC3339)
	}
	return body
}

func newTaskImportBeadsCommand() *cobra.Command {
	var (
		dir     string
		project string
		all     bool
		execute bool
	)
	cmd := &cobra.Command{
		Use:   "import-beads",
		Short: "File the beads from a legacy .beads/ directory as tasks in the project's tracker",
		Long: `Reads .beads/beads/*.yaml and files each open bead as a new task in the
project's tracker (GitHub Issues by default). Closed beads are skipped unless
--all is set. Without --execute I only print what I would file.`,
		Example: `  loomctl task import-beads --project loom            # dry run
  loomctl task import-beads --project loom --execute`,
		RunE: func(cmd *cobra.Command, args []string) error {
			beads, err := readLegacyBeads(dir, !all)
			if err != nil {
				return err
			}
			if len(beads) == 0 {
				fmt.Println("No beads to import.")
				return nil
			}
			client := newClient()
			for _, b := range beads {
				if !execute {
					fmt.Printf("would file  %-12s P%d %-11s %s\n", b.ID, b.Priority, b.Status, b.Title)
					continue
				}
				data, err := client.post("/api/v1/tasks", importBody(b, project))
				if err != nil {
					return fmt.Errorf("filing %s: %w (already filed beads stay filed)", b.ID, err)
				}
				fmt.Printf("filed       %-12s → %s\n", b.ID, strings.TrimSpace(string(data)))
			}
			if !execute {
				fmt.Printf("\n%d bead(s). Re-run with --execute to file them.\n", len(beads))
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&dir, "dir", ".beads/beads", "Directory holding the legacy bead YAML files")
	cmd.Flags().StringVarP(&project, "project", "p", "", "Project whose tracker receives the tasks (required)")
	cmd.Flags().BoolVar(&all, "all", false, "Also import closed beads")
	cmd.Flags().BoolVar(&execute, "execute", false, "Actually file the tasks (default is a dry run)")
	cmd.MarkFlagRequired("project")
	return cmd
}
