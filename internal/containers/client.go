package containers

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"
)

// ProjectAgentClient talks to the workspace server in a project container.
type ProjectAgentClient struct {
	baseURL    string
	projectID  string
	httpClient *http.Client
}

// AgentStatus is the workspace state a project agent reports on /status.
type AgentStatus struct {
	ProjectID string `json:"project_id"`
	WorkDir   string `json:"work_dir"`
	GitRepo   bool   `json:"git_repo"`
}

// NewProjectAgentClient creates a new project agent client
func NewProjectAgentClient(baseURL, projectID string) *ProjectAgentClient {
	return &ProjectAgentClient{
		baseURL:   baseURL,
		projectID: projectID,
		httpClient: &http.Client{
			Timeout: 60 * time.Second,
		},
	}
}

// Health checks if the project agent is healthy
func (c *ProjectAgentClient) Health(ctx context.Context) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+"/health", nil)
	if err != nil {
		return err
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("unhealthy status: %d", resp.StatusCode)
	}

	return nil
}

// Status returns the current status of the project agent
func (c *ProjectAgentClient) Status(ctx context.Context) (*AgentStatus, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+"/status", nil)
	if err != nil {
		return nil, err
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("status request failed: %d - %s", resp.StatusCode, body)
	}

	var status AgentStatus
	if err := json.NewDecoder(resp.Body).Decode(&status); err != nil {
		return nil, err
	}

	return &status, nil
}

// ExecSync executes a command synchronously in the container via the /exec endpoint
// and returns stdout, stderr, exit code, and duration directly.
func (c *ProjectAgentClient) ExecSync(ctx context.Context, command, workingDir string, timeout int) (*ExecResult, error) {
	payload := map[string]interface{}{
		"command":     command,
		"working_dir": workingDir,
		"timeout":     timeout,
	}

	body, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/exec", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	httpReq.Header.Set("Content-Type", "application/json")

	// Use a longer timeout for the HTTP client since the command may take a while
	client := &http.Client{Timeout: time.Duration(timeout+30) * time.Second}
	resp, err := client.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("exec request failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		respBody, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("exec failed with status %d: %s", resp.StatusCode, respBody)
	}

	var result struct {
		Stdout     string `json:"stdout"`
		Stderr     string `json:"stderr"`
		ExitCode   int    `json:"exit_code"`
		DurationMs int64  `json:"duration_ms"`
		Success    bool   `json:"success"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, fmt.Errorf("failed to decode exec response: %w", err)
	}

	return &ExecResult{
		Stdout:     result.Stdout,
		Stderr:     result.Stderr,
		ExitCode:   result.ExitCode,
		DurationMs: result.DurationMs,
	}, nil
}
