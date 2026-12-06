package project

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/jordanhubbard/loom/internal/gitops"
	"github.com/jordanhubbard/loom/pkg/models"
)

// BootstrapRequest contains the parameters for bootstrapping a new project
type BootstrapRequest struct {
	GitHubURL string `json:"github_url"`
	Name      string `json:"name"`
	Branch    string `json:"branch"`
	PRDText   string `json:"prd_text,omitempty"` // PRD as text
	PRDFile   []byte `json:"prd_file,omitempty"` // Or uploaded file content
}

// BootstrapResult contains the result of a bootstrap operation
type BootstrapResult struct {
	ProjectID            string `json:"project_id"`
	Status               string `json:"status"`
	InitialBead          string `json:"initial_bead_id,omitempty"`        // PM's PRD expansion bead
	PublicKey            string `json:"public_key,omitempty"`             // SSH public key for deploy key setup
	GitSetupInstructions string `json:"git_setup_instructions,omitempty"` // Instructions for adding deploy key
	Error                string `json:"error,omitempty"`
}

// BootstrapService handles project bootstrap operations
type BootstrapService struct {
	projectManager *Manager
	templateDir    string
	workspaceDir   string
	gitopsManager  *gitops.Manager
	tasks          TaskFiler
}

// TaskFiler is the slice of tasks.Service bootstrap needs: bind the new
// project to its tracker, then file its first task there.
type TaskFiler interface {
	AttachProject(p *models.Project) error
	Create(t *models.Task) (*models.Task, error)
}

// NewBootstrapService creates a new bootstrap service.
// gitopsMgr is optional — pass nil to skip SSH key generation during bootstrap.
// taskSvc is optional too — pass nil to skip filing the first task.
func NewBootstrapService(pm *Manager, templateDir, workspaceDir string, gitopsMgr *gitops.Manager, taskSvc TaskFiler) *BootstrapService {
	return &BootstrapService{
		projectManager: pm,
		templateDir:    templateDir,
		workspaceDir:   workspaceDir,
		gitopsManager:  gitopsMgr,
		tasks:          taskSvc,
	}
}

// uniqueSlug returns a project ID based on the slug, appending -2, -3, etc. if
// a project or workspace directory with that name already exists.
func (bs *BootstrapService) uniqueSlug(base string) string {
	candidate := base
	for i := 2; ; i++ {
		// Check workspace directory
		if _, err := os.Stat(filepath.Join(bs.workspaceDir, candidate)); os.IsNotExist(err) {
			// Also check in-memory project manager
			if _, err := bs.projectManager.GetProject(candidate); err != nil {
				return candidate
			}
		}
		candidate = fmt.Sprintf("%s-%d", base, i)
	}
}

// slugifyName converts a project name into a URL/filesystem-safe slug.
// "My Awesome Project" → "my-awesome-project"
var nonAlphanumRE = regexp.MustCompile(`[^a-z0-9]+`)

func slugifyName(name string) string {
	s := strings.ToLower(strings.TrimSpace(name))
	s = nonAlphanumRE.ReplaceAllString(s, "-")
	s = strings.Trim(s, "-")
	if len(s) > 48 {
		s = s[:48]
		s = strings.TrimRight(s, "-")
	}
	if s == "" {
		s = fmt.Sprintf("project-%d", time.Now().Unix())
	}
	return s
}

// Bootstrap creates a new project from a short description
func (bs *BootstrapService) Bootstrap(ctx context.Context, req BootstrapRequest) (*BootstrapResult, error) {
	// Validate request
	if req.GitHubURL == "" || req.Name == "" || req.Branch == "" {
		return nil, fmt.Errorf("github_url, name, and branch are required")
	}
	if req.PRDText == "" && len(req.PRDFile) == 0 {
		return nil, fmt.Errorf("either prd_text or prd_file must be provided")
	}

	// Extract description content (the short description / initial PRD)
	prdContent := req.PRDText
	if prdContent == "" {
		prdContent = string(req.PRDFile)
	}

	// Generate project ID from the project name slug
	baseSlug := slugifyName(req.Name)
	projectID := bs.uniqueSlug(baseSlug)

	// Create project directory in workspace
	projectPath := filepath.Join(bs.workspaceDir, projectID)
	if err := os.MkdirAll(projectPath, 0755); err != nil {
		return nil, fmt.Errorf("failed to create project directory: %w", err)
	}

	// Clone or initialize repository
	if err := bs.cloneRepository(ctx, req.GitHubURL, req.Branch, projectPath); err != nil {
		return nil, fmt.Errorf("failed to clone repository: %w", err)
	}

	// Initialize project structure
	if err := bs.initializeProjectStructure(ctx, projectPath, prdContent); err != nil {
		return nil, fmt.Errorf("failed to initialize project structure: %w", err)
	}

	// Commit initial structure
	if err := bs.commitInitialStructure(ctx, projectPath); err != nil {
		return nil, fmt.Errorf("failed to commit initial structure: %w", err)
	}

	// Register project with Loom using the slug as the project ID
	project, err := bs.projectManager.CreateProjectWithID(projectID, req.Name, projectPath, req.Branch, map[string]string{
		"bootstrap":   "true",
		"github_url":  req.GitHubURL,
		"description": prdContent,
	})

	if err != nil {
		return nil, fmt.Errorf("failed to register project: %w", err)
	}

	// Generate SSH keypair for the project so the admin can register the deploy key
	var publicKey, setupInstructions string
	if bs.gitopsManager != nil {
		pubKey, keyErr := bs.gitopsManager.EnsureProjectSSHKey(project.ID)
		if keyErr != nil {
			fmt.Printf("Warning: Failed to generate SSH key for project %s: %v\n", project.ID, keyErr)
		} else {
			publicKey = pubKey
			setupInstructions = fmt.Sprintf(
				"Add this public key as a deploy key (with write access) to your repository:\n\n%s\n\n"+
					"GitHub: Repository Settings > Deploy keys > Add deploy key\n"+
					"GitLab: Repository Settings > Repository > Deploy Keys > Add key",
				pubKey,
			)
		}
	}

	// The default tracker is the repo's GitHub Issues; name it if the URL
	// points at GitHub.
	if repo := githubRepoFromURL(req.GitHubURL); repo != "" && project.GitHubRepo == "" {
		if err := bs.projectManager.UpdateProject(project.ID, map[string]interface{}{"github_repo": repo}); err == nil {
			project, _ = bs.projectManager.GetProject(project.ID)
		}
	}

	// File the first task in the project's tracker.
	initialBeadID, err := bs.fileKickoffTask(project)
	if err != nil {
		// The project exists either way; someone can file the task by hand.
		fmt.Printf("Warning: failed to file kickoff task for %s: %v\n", project.ID, err)
	}

	return &BootstrapResult{
		ProjectID:            project.ID,
		Status:               "ready",
		InitialBead:          initialBeadID,
		PublicKey:            publicKey,
		GitSetupInstructions: setupInstructions,
	}, nil
}

// cloneRepository clones or initializes a git repository
func (bs *BootstrapService) cloneRepository(ctx context.Context, gitURL, branch, destPath string) error {
	// Try to clone the repository
	cmd := exec.CommandContext(ctx, "git", "clone", "--branch", branch, "--single-branch", gitURL, destPath)
	if err := cmd.Run(); err != nil {
		// If clone fails, try to initialize and set remote
		cmd = exec.CommandContext(ctx, "git", "init", destPath)
		if err := cmd.Run(); err != nil {
			return fmt.Errorf("failed to initialize git repository: %w", err)
		}

		// Set remote
		cmd = exec.CommandContext(ctx, "git", "-C", destPath, "remote", "add", "origin", gitURL)
		if err := cmd.Run(); err != nil {
			return fmt.Errorf("failed to add remote: %w", err)
		}

		// Create initial branch
		cmd = exec.CommandContext(ctx, "git", "-C", destPath, "checkout", "-b", branch)
		if err := cmd.Run(); err != nil {
			return fmt.Errorf("failed to create branch: %w", err)
		}
	}

	return nil
}

// initializeProjectStructure creates the project directory structure and template files
func (bs *BootstrapService) initializeProjectStructure(ctx context.Context, projectPath, prdContent string) error {
	// Create plans directory
	plansDir := filepath.Join(projectPath, "plans")
	if err := os.MkdirAll(plansDir, 0755); err != nil {
		return fmt.Errorf("failed to create plans directory: %w", err)
	}

	// Write BOOTSTRAP.md with initial PRD
	bootstrapPath := filepath.Join(plansDir, "BOOTSTRAP.md")
	if err := os.WriteFile(bootstrapPath, []byte(prdContent), 0644); err != nil {
		return fmt.Errorf("failed to write BOOTSTRAP.md: %w", err)
	}

	// Copy template files
	if err := bs.copyTemplateFiles(projectPath); err != nil {
		return fmt.Errorf("failed to copy template files: %w", err)
	}

	return nil
}

// copyTemplateFiles copies template configuration files to the project
func (bs *BootstrapService) copyTemplateFiles(projectPath string) error {
	// Create settings.json from template
	settingsContent := `{
  "mcpServers": {
    "responsible-vibe-mcp": {
      "command": "npx",
      "args": ["-y", "responsible-vibe-mcp"]
    }
  },
  "workflowMode": "guided",
  "enableReviews": true
}
`
	settingsPath := filepath.Join(projectPath, "settings.json")
	if err := os.WriteFile(settingsPath, []byte(settingsContent), 0644); err != nil {
		return fmt.Errorf("failed to write settings.json: %w", err)
	}

	// Create .mcp.json from template
	mcpContent := `{
  "mcpServers": {
    "responsible-vibe-mcp": {
      "command": "npx",
      "args": ["-y", "responsible-vibe-mcp"]
    }
  }
}
`
	mcpPath := filepath.Join(projectPath, ".mcp.json")
	if err := os.WriteFile(mcpPath, []byte(mcpContent), 0644); err != nil {
		return fmt.Errorf("failed to write .mcp.json: %w", err)
	}

	return nil
}

// commitInitialStructure commits the initial project structure
func (bs *BootstrapService) commitInitialStructure(ctx context.Context, projectPath string) error {
	// Stage all files
	cmd := exec.CommandContext(ctx, "git", "-C", projectPath, "add", ".")
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("failed to stage files: %w", err)
	}

	// Commit
	commitMsg := "chore: initialize project with initial PRD\n\nBootstrapped by Loom\nCo-Authored-By: Loom <noreply@loom.dev>"
	cmd = exec.CommandContext(ctx, "git", "-C", projectPath, "commit", "-m", commitMsg)
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("failed to commit: %w", err)
	}

	return nil
}

// kickoffDescription is the first task of a bootstrapped project. One owner
// takes it from a short description to working code: no PRD → SRD → epics
// relay between roles.
const kickoffDescription = `Turn the short description in plans/BOOTSTRAP.md into a running first slice of the product.

1. Write plans/PRD.md: who it's for, the MVP features with acceptance criteria, and what's out of scope. Keep it to what you need to build.
2. Build the smallest end-to-end slice that proves the core idea works. Build it, test it, commit it, push it.
3. File one task per remaining MVP feature in this tracker: concrete title, acceptance criteria, skill tags (frontend, backend, infra, docs, ...), and a due date if the project has one. Don't file planning, review or approval tasks.
4. Close this task.`

// fileKickoffTask binds the project to its task tracker and files the
// kickoff task there.
func (bs *BootstrapService) fileKickoffTask(project *models.Project) (string, error) {
	if bs.tasks == nil {
		return "", nil
	}
	if err := bs.tasks.AttachProject(project); err != nil {
		return "", err
	}
	t, err := bs.tasks.Create(&models.Task{
		Title:       "[Bootstrap] Build the first slice from the description",
		Description: kickoffDescription,
		Type:        "task",
		Priority:    models.TaskPriorityP0,
		ProjectID:   project.ID,
		Tags:        []string{"bootstrap"},
		DueDate:     project.DueDate,
	})
	if err != nil {
		return "", err
	}
	return t.ID, nil
}

// githubRepoFromURL returns "owner/name" for a github.com clone URL in
// HTTPS or SSH form, or "" for anything else.
func githubRepoFromURL(u string) string {
	u = strings.TrimSpace(u)
	for _, p := range []string{"https://github.com/", "http://github.com/", "git@github.com:", "ssh://git@github.com/"} {
		if rest, ok := strings.CutPrefix(u, p); ok {
			rest = strings.TrimSuffix(strings.TrimSuffix(rest, "/"), ".git")
			parts := strings.Split(rest, "/")
			if len(parts) == 2 && parts[0] != "" && parts[1] != "" {
				return parts[0] + "/" + parts[1]
			}
			return ""
		}
	}
	return ""
}
