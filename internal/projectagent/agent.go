// Package projectagent is the workspace server I run inside a project
// container. The engine on the control plane runs the agent loop and calls me
// over HTTP to run commands, read and write files, and drive git in the
// project's workspace. I run no tasks, call no LLMs and start no background
// work of my own.
package projectagent

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"time"
)

// Config holds the configuration for a project agent.
type Config struct {
	ProjectID string
	WorkDir   string
}

// Agent serves a project workspace over HTTP.
type Agent struct {
	config Config
}

// New creates a project agent.
func New(config Config) (*Agent, error) {
	if config.ProjectID == "" {
		return nil, fmt.Errorf("project_id is required")
	}
	if config.WorkDir == "" {
		config.WorkDir = "/workspace"
	}
	return &Agent{config: config}, nil
}

// RegisterHandlers registers the workspace endpoints on mux.
func (a *Agent) RegisterHandlers(mux *http.ServeMux) {
	mux.HandleFunc("/health", a.handleHealth)
	mux.HandleFunc("/status", a.handleStatus)
	mux.HandleFunc("/exec", a.handleExec)
	mux.HandleFunc("/files/write", a.handleFileWrite)
	mux.HandleFunc("/files/read", a.handleFileRead)
	mux.HandleFunc("/files/tree", a.handleFileTree)
	mux.HandleFunc("/files/search", a.handleFileSearch)
	mux.HandleFunc("/git/commit", a.handleGitCommit)
	mux.HandleFunc("/git/push", a.handleGitPush)
	mux.HandleFunc("/git/status", a.handleGitStatus)
	mux.HandleFunc("/git/diff", a.handleGitDiff)
}

// handleExec executes a command synchronously and returns stdout/stderr/exit-code inline.
func (a *Agent) handleExec(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	var req struct {
		Command    string `json:"command"`
		WorkingDir string `json:"working_dir"`
		Timeout    int    `json:"timeout"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "Invalid request", http.StatusBadRequest)
		return
	}
	if req.Command == "" {
		http.Error(w, "command is required", http.StatusBadRequest)
		return
	}

	timeout := req.Timeout
	if timeout <= 0 {
		timeout = 300
	}

	ctx, cancel := context.WithTimeout(r.Context(), time.Duration(timeout)*time.Second)
	defer cancel()

	workDir := req.WorkingDir
	if workDir == "" {
		workDir = a.config.WorkDir
	}

	cmd := exec.CommandContext(ctx, "bash", "-c", req.Command) // #nosec G204 -- running the agent's command in the checkout is what this endpoint is for
	cmd.Dir = workDir

	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	startTime := time.Now()
	runErr := cmd.Run()
	durationMs := time.Since(startTime).Milliseconds()

	exitCode := 0
	if runErr != nil {
		if exitErr, ok := runErr.(*exec.ExitError); ok {
			exitCode = exitErr.ExitCode()
		} else {
			exitCode = -1
		}
	}

	log.Printf("[exec] command=%q exit=%d dur=%dms", req.Command, exitCode, durationMs)

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]interface{}{
		"stdout":      stdout.String(),
		"stderr":      stderr.String(),
		"exit_code":   exitCode,
		"duration_ms": durationMs,
		"success":     exitCode == 0,
	})
}

// handleHealth returns agent health status
func (a *Agent) handleHealth(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]interface{}{
		"status":     "ok",
		"project_id": a.config.ProjectID,
		"work_dir":   a.config.WorkDir,
	})
}

// handleStatus reports the workspace state: where it lives and whether it is
// a git checkout.
func (a *Agent) handleStatus(w http.ResponseWriter, r *http.Request) {
	_, err := os.Stat(filepath.Join(a.config.WorkDir, ".git"))
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]interface{}{
		"project_id": a.config.ProjectID,
		"work_dir":   a.config.WorkDir,
		"git_repo":   err == nil,
	})
}
