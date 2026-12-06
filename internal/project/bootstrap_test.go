package project

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jordanhubbard/loom/internal/tasks"
	"github.com/jordanhubbard/loom/pkg/models"
)

// ---------------------------------------------------------------------------
// NewBootstrapService tests
// ---------------------------------------------------------------------------

func TestNewBootstrapService(t *testing.T) {
	pm := NewManager()
	bs := NewBootstrapService(pm, "/templates", "/workspace", nil, nil)

	if bs == nil {
		t.Fatal("Expected non-nil BootstrapService")
	}
	if bs.projectManager != pm {
		t.Error("Expected projectManager to be set")
	}
	if bs.templateDir != "/templates" {
		t.Errorf("Expected templateDir '/templates', got %q", bs.templateDir)
	}
	if bs.workspaceDir != "/workspace" {
		t.Errorf("Expected workspaceDir '/workspace', got %q", bs.workspaceDir)
	}
	if bs.gitopsManager != nil {
		t.Error("Expected gitopsManager to be nil")
	}
	if bs.tasks != nil {
		t.Error("Expected tasks to be nil")
	}
}

func TestNewBootstrapService_WithTaskFiler(t *testing.T) {
	pm := NewManager()
	svc := tasks.NewService(tasks.Options{})
	bs := NewBootstrapService(pm, "", "", nil, svc)

	if bs.tasks == nil {
		t.Error("Expected tasks to be set")
	}
	if bs.templateDir != "" {
		t.Errorf("Expected empty templateDir, got %q", bs.templateDir)
	}
}

// ---------------------------------------------------------------------------
// Bootstrap validation tests
// ---------------------------------------------------------------------------

func TestBootstrap_MissingGitHubURL(t *testing.T) {
	pm := NewManager()
	bs := NewBootstrapService(pm, "/tpl", "/ws", nil, nil)

	req := BootstrapRequest{
		Name:    "Test Project",
		Branch:  "main",
		PRDText: "Some PRD content",
	}

	_, err := bs.Bootstrap(context.Background(), req)
	if err == nil {
		t.Fatal("Expected error for missing GitHubURL")
	}
	if !strings.Contains(err.Error(), "github_url, name, and branch are required") {
		t.Errorf("Expected validation error, got: %v", err)
	}
}

func TestBootstrap_MissingName(t *testing.T) {
	pm := NewManager()
	bs := NewBootstrapService(pm, "/tpl", "/ws", nil, nil)

	req := BootstrapRequest{
		GitHubURL: "https://github.com/test/repo",
		Branch:    "main",
		PRDText:   "Some PRD content",
	}

	_, err := bs.Bootstrap(context.Background(), req)
	if err == nil {
		t.Fatal("Expected error for missing Name")
	}
	if !strings.Contains(err.Error(), "github_url, name, and branch are required") {
		t.Errorf("Expected validation error, got: %v", err)
	}
}

func TestBootstrap_MissingBranch(t *testing.T) {
	pm := NewManager()
	bs := NewBootstrapService(pm, "/tpl", "/ws", nil, nil)

	req := BootstrapRequest{
		GitHubURL: "https://github.com/test/repo",
		Name:      "Test Project",
		PRDText:   "Some PRD content",
	}

	_, err := bs.Bootstrap(context.Background(), req)
	if err == nil {
		t.Fatal("Expected error for missing Branch")
	}
	if !strings.Contains(err.Error(), "github_url, name, and branch are required") {
		t.Errorf("Expected validation error, got: %v", err)
	}
}

func TestBootstrap_MissingPRD(t *testing.T) {
	pm := NewManager()
	bs := NewBootstrapService(pm, "/tpl", "/ws", nil, nil)

	req := BootstrapRequest{
		GitHubURL: "https://github.com/test/repo",
		Name:      "Test Project",
		Branch:    "main",
	}

	_, err := bs.Bootstrap(context.Background(), req)
	if err == nil {
		t.Fatal("Expected error for missing PRD")
	}
	if !strings.Contains(err.Error(), "either prd_text or prd_file must be provided") {
		t.Errorf("Expected PRD validation error, got: %v", err)
	}
}

func TestBootstrap_AllFieldsMissing(t *testing.T) {
	pm := NewManager()
	bs := NewBootstrapService(pm, "/tpl", "/ws", nil, nil)

	req := BootstrapRequest{}

	_, err := bs.Bootstrap(context.Background(), req)
	if err == nil {
		t.Fatal("Expected error for empty request")
	}
	if !strings.Contains(err.Error(), "github_url, name, and branch are required") {
		t.Errorf("Expected validation error, got: %v", err)
	}
}

func TestBootstrap_EmptyPRDTextAndEmptyPRDFile(t *testing.T) {
	pm := NewManager()
	bs := NewBootstrapService(pm, "/tpl", "/ws", nil, nil)

	req := BootstrapRequest{
		GitHubURL: "https://github.com/test/repo",
		Name:      "Test Project",
		Branch:    "main",
		PRDText:   "",
		PRDFile:   []byte{},
	}

	_, err := bs.Bootstrap(context.Background(), req)
	if err == nil {
		t.Fatal("Expected error for empty PRD content")
	}
	if !strings.Contains(err.Error(), "either prd_text or prd_file must be provided") {
		t.Errorf("Expected PRD validation error, got: %v", err)
	}
}

// ---------------------------------------------------------------------------
// BootstrapRequest struct tests
// ---------------------------------------------------------------------------

func TestBootstrapRequest_Fields(t *testing.T) {
	req := BootstrapRequest{
		GitHubURL: "https://github.com/org/repo",
		Name:      "My Project",
		Branch:    "develop",
		PRDText:   "Product requirements document",
		PRDFile:   []byte("file content"),
	}

	if req.GitHubURL != "https://github.com/org/repo" {
		t.Errorf("Expected GitHubURL, got %q", req.GitHubURL)
	}
	if req.Name != "My Project" {
		t.Errorf("Expected Name 'My Project', got %q", req.Name)
	}
	if req.Branch != "develop" {
		t.Errorf("Expected Branch 'develop', got %q", req.Branch)
	}
	if req.PRDText != "Product requirements document" {
		t.Errorf("Expected PRDText, got %q", req.PRDText)
	}
	if string(req.PRDFile) != "file content" {
		t.Errorf("Expected PRDFile 'file content', got %q", string(req.PRDFile))
	}
}

// ---------------------------------------------------------------------------
// BootstrapResult struct tests
// ---------------------------------------------------------------------------

func TestBootstrapResult_Fields(t *testing.T) {
	result := BootstrapResult{
		ProjectID:            "proj-123",
		Status:               "ready",
		InitialBead:          "bead-456",
		PublicKey:            "ssh-ed25519 AAAA...",
		GitSetupInstructions: "Add this deploy key",
		Error:                "",
	}

	if result.ProjectID != "proj-123" {
		t.Errorf("Expected ProjectID 'proj-123', got %q", result.ProjectID)
	}
	if result.Status != "ready" {
		t.Errorf("Expected Status 'ready', got %q", result.Status)
	}
	if result.InitialBead != "bead-456" {
		t.Errorf("Expected InitialBead 'bead-456', got %q", result.InitialBead)
	}
	if result.PublicKey != "ssh-ed25519 AAAA..." {
		t.Errorf("Expected PublicKey, got %q", result.PublicKey)
	}
	if result.GitSetupInstructions != "Add this deploy key" {
		t.Errorf("Expected GitSetupInstructions, got %q", result.GitSetupInstructions)
	}
	if result.Error != "" {
		t.Errorf("Expected empty Error, got %q", result.Error)
	}
}

func TestBootstrapResult_WithError(t *testing.T) {
	result := BootstrapResult{
		ProjectID: "proj-123",
		Status:    "error",
		Error:     "something went wrong",
	}

	if result.Error != "something went wrong" {
		t.Errorf("Expected error message, got %q", result.Error)
	}
}

// ---------------------------------------------------------------------------
// copyTemplateFiles tests
// ---------------------------------------------------------------------------

func TestCopyTemplateFiles(t *testing.T) {
	pm := NewManager()
	bs := NewBootstrapService(pm, "/tpl", "/ws", nil, nil)

	// Create a temp directory for testing
	tmpDir := filepath.Join(os.TempDir(), "loom-test-copy-template")
	if err := os.MkdirAll(tmpDir, 0755); err != nil {
		t.Fatalf("Failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(tmpDir)

	err := bs.copyTemplateFiles(tmpDir)
	if err != nil {
		t.Fatalf("copyTemplateFiles failed: %v", err)
	}

	// Verify settings.json was created
	settingsPath := filepath.Join(tmpDir, "settings.json")
	data, err := os.ReadFile(settingsPath)
	if err != nil {
		t.Fatalf("Failed to read settings.json: %v", err)
	}
	if !strings.Contains(string(data), "mcpServers") {
		t.Error("Expected settings.json to contain 'mcpServers'")
	}
	if !strings.Contains(string(data), "responsible-vibe-mcp") {
		t.Error("Expected settings.json to contain 'responsible-vibe-mcp'")
	}

	// Verify .mcp.json was created
	mcpPath := filepath.Join(tmpDir, ".mcp.json")
	data, err = os.ReadFile(mcpPath)
	if err != nil {
		t.Fatalf("Failed to read .mcp.json: %v", err)
	}
	if !strings.Contains(string(data), "mcpServers") {
		t.Error("Expected .mcp.json to contain 'mcpServers'")
	}
}

// ---------------------------------------------------------------------------
// initializeProjectStructure tests
// ---------------------------------------------------------------------------

func TestInitializeProjectStructure(t *testing.T) {
	pm := NewManager()
	bs := NewBootstrapService(pm, "/tpl", "/ws", nil, nil)

	// Create a temp directory for testing
	tmpDir := filepath.Join(os.TempDir(), "loom-test-init-structure")
	if err := os.MkdirAll(tmpDir, 0755); err != nil {
		t.Fatalf("Failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(tmpDir)

	ctx := context.Background()
	prdContent := "# Product Requirements\n\nThis is a test PRD."

	err := bs.initializeProjectStructure(ctx, tmpDir, prdContent)
	if err != nil {
		t.Fatalf("initializeProjectStructure failed: %v", err)
	}

	// Verify plans directory was created
	plansDir := filepath.Join(tmpDir, "plans")
	info, err := os.Stat(plansDir)
	if err != nil {
		t.Fatalf("plans directory was not created: %v", err)
	}
	if !info.IsDir() {
		t.Error("Expected plans to be a directory")
	}

	// Verify BOOTSTRAP.md was created with PRD content
	bootstrapPath := filepath.Join(plansDir, "BOOTSTRAP.md")
	data, err := os.ReadFile(bootstrapPath)
	if err != nil {
		t.Fatalf("Failed to read BOOTSTRAP.md: %v", err)
	}
	if string(data) != prdContent {
		t.Errorf("Expected BOOTSTRAP.md content %q, got %q", prdContent, string(data))
	}

	// Verify template files were also created
	settingsPath := filepath.Join(tmpDir, "settings.json")
	if _, err := os.Stat(settingsPath); err != nil {
		t.Error("Expected settings.json to be created by initializeProjectStructure")
	}
}

func TestInitializeProjectStructure_InvalidPath(t *testing.T) {
	pm := NewManager()
	bs := NewBootstrapService(pm, "/tpl", "/ws", nil, nil)

	ctx := context.Background()
	// Use a path that cannot be created (null byte in path)
	err := bs.initializeProjectStructure(ctx, "/dev/null/impossible/path", "PRD content")
	if err == nil {
		t.Fatal("Expected error for invalid path")
	}
}

// ---------------------------------------------------------------------------
// Bootstrap integration-style tests with cancelled context
// ---------------------------------------------------------------------------

func TestBootstrap_ContextCancelled(t *testing.T) {
	pm := NewManager()
	// Use a temp directory that exists so MkdirAll succeeds but git clone will fail
	tmpDir := filepath.Join(os.TempDir(), "loom-test-bootstrap-cancel")
	defer os.RemoveAll(tmpDir)

	bs := NewBootstrapService(pm, "/tpl", tmpDir, nil, nil)

	ctx, cancel := context.WithCancel(context.Background())
	cancel() // Cancel immediately

	req := BootstrapRequest{
		GitHubURL: "https://github.com/test/repo",
		Name:      "Test Project",
		Branch:    "main",
		PRDText:   "Some PRD content",
	}

	_, err := bs.Bootstrap(ctx, req)
	// Should fail because git clone with cancelled context will fail
	if err == nil {
		t.Fatal("Expected error with cancelled context")
	}
}

// ---------------------------------------------------------------------------
// fileKickoffTask tests
// ---------------------------------------------------------------------------

func TestFileKickoffTask_NilFiler(t *testing.T) {
	bs := NewBootstrapService(NewManager(), "/tpl", "/ws", nil, nil)

	id, err := bs.fileKickoffTask(&models.Project{ID: "p1"})
	if err != nil {
		t.Fatalf("Expected no error without a filer, got %v", err)
	}
	if id != "" {
		t.Errorf("Expected empty task ID without a filer, got %q", id)
	}
}

func TestFileKickoffTask_FilesIntoTracker(t *testing.T) {
	svc := tasks.NewService(tasks.Options{})
	bs := NewBootstrapService(NewManager(), "/tpl", "/ws", nil, svc)

	due := time.Now().Add(48 * time.Hour).Truncate(time.Second)
	p := &models.Project{ID: "boot", TaskBackend: "memory", DueDate: &due}

	id, err := bs.fileKickoffTask(p)
	if err != nil {
		t.Fatalf("fileKickoffTask failed: %v", err)
	}
	if id != "boot-1" {
		t.Errorf("Expected task ID boot-1, got %q", id)
	}

	task, err := svc.GetTask(id)
	if err != nil {
		t.Fatalf("GetTask failed: %v", err)
	}
	if task.ProjectID != "boot" {
		t.Errorf("Expected project boot, got %q", task.ProjectID)
	}
	if task.Priority != models.TaskPriorityP0 {
		t.Errorf("Expected P0, got %v", task.Priority)
	}
	if task.Status != models.TaskStatusOpen {
		t.Errorf("Expected open status, got %q", task.Status)
	}
	if len(task.Tags) != 1 || task.Tags[0] != "bootstrap" {
		t.Errorf("Expected tags [bootstrap], got %v", task.Tags)
	}
	if task.DueDate == nil || !task.DueDate.Equal(due) {
		t.Errorf("Expected due date %v, got %v", due, task.DueDate)
	}
	if !strings.Contains(task.Description, "plans/BOOTSTRAP.md") {
		t.Error("Expected kickoff description to point at plans/BOOTSTRAP.md")
	}
}

func TestFileKickoffTask_AttachError(t *testing.T) {
	svc := tasks.NewService(tasks.Options{})
	bs := NewBootstrapService(NewManager(), "/tpl", "/ws", nil, svc)

	_, err := bs.fileKickoffTask(&models.Project{ID: "boot", TaskBackend: "no-such-backend"})
	if err == nil {
		t.Fatal("Expected an error for an unknown task backend")
	}
}

func TestGithubRepoFromURL(t *testing.T) {
	cases := map[string]string{
		"https://github.com/acme/web":        "acme/web",
		"https://github.com/acme/web.git":    "acme/web",
		"git@github.com:acme/web.git":        "acme/web",
		"ssh://git@github.com/acme/web.git":  "acme/web",
		"https://gitlab.com/acme/web":        "",
		"https://github.com/acme":            "",
		"https://github.com/acme/web/tree/x": "",
	}
	for in, want := range cases {
		if got := githubRepoFromURL(in); got != want {
			t.Errorf("githubRepoFromURL(%q) = %q, want %q", in, got, want)
		}
	}
}
