package main

import (
	"fmt"
	"net/url"
	"strconv"

	"github.com/spf13/cobra"
)

func newTaskRunCommand() *cobra.Command {
	return &cobra.Command{
		Use:     "run <task-id>",
		Short:   "Show the live state of a task's workflow: phase, owner, runs, deadline",
		Args:    cobra.ExactArgs(1),
		Example: `  loomctl task run loom-123`,
		RunE: func(cmd *cobra.Command, args []string) error {
			data, err := newClient().get(fmt.Sprintf("/api/v1/tasks/%s/run", args[0]), nil)
			if err != nil {
				return err
			}
			outputJSON(data)
			return nil
		},
	}
}

func newTaskReassignCommand() *cobra.Command {
	var agentID string
	cmd := &cobra.Command{
		Use:   "reassign <task-id>",
		Short: "Give a task to a named agent (between runs, never during one)",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			data, err := newClient().post(fmt.Sprintf("/api/v1/tasks/%s/reassign", args[0]),
				map[string]interface{}{"agent_id": agentID})
			if err != nil {
				return err
			}
			outputJSON(data)
			return nil
		},
	}
	cmd.Flags().StringVarP(&agentID, "agent", "a", "", "Agent ID (required)")
	_ = cmd.MarkFlagRequired("agent")
	return cmd
}

func newEngineCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "engine",
		Short: "Inspect the Temporal workflows that run tasks",
	}
	var project, phase, owner string
	var limit int
	runs := &cobra.Command{
		Use:   "runs",
		Short: "List task workflows (Temporal visibility)",
		Example: `  loomctl engine runs --project loom --phase blocked
  loomctl engine runs --phase awaiting_decision`,
		RunE: func(cmd *cobra.Command, args []string) error {
			q := url.Values{}
			for k, v := range map[string]string{"project": project, "phase": phase, "owner": owner} {
				if v != "" {
					q.Set(k, v)
				}
			}
			if limit > 0 {
				q.Set("limit", strconv.Itoa(limit))
			}
			data, err := newClient().get("/api/v1/engine/runs", q)
			if err != nil {
				return err
			}
			outputJSON(data)
			return nil
		},
	}
	runs.Flags().StringVarP(&project, "project", "p", "", "Project ID")
	runs.Flags().StringVar(&phase, "phase", "", "routing, running, waiting_provider, awaiting_decision, blocked, delivered, closed_elsewhere")
	runs.Flags().StringVar(&owner, "owner", "", "Owner agent ID")
	runs.Flags().IntVar(&limit, "limit", 100, "Maximum rows")
	cmd.AddCommand(runs)

	cmd.AddCommand(&cobra.Command{
		Use:   "project <project-id>",
		Short: "Show a project workflow: running tasks, capacity, last scan",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			data, err := newClient().get("/api/v1/engine/projects/"+args[0], nil)
			if err != nil {
				return err
			}
			outputJSON(data)
			return nil
		},
	})
	return cmd
}
