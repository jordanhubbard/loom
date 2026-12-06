package models

import "time"

// Persona represents an agent skill (Agent Skills specification format)
// See: https://agentskills.io/specification
type Persona struct {
	EntityMetadata `json:",inline" yaml:",inline"`

	// Required fields (from Agent Skills spec)
	Name         string `json:"name" yaml:"name"`                 // Skill name (1-64 chars, lowercase, hyphens)
	Description  string `json:"description" yaml:"description"`   // What the skill does and when to use it
	Instructions string `json:"instructions" yaml:"instructions"` // Full markdown body from SKILL.md

	// Optional fields (from Agent Skills spec)
	License       string                 `json:"license,omitempty" yaml:"license,omitempty"`             // License name or reference
	Compatibility string                 `json:"compatibility,omitempty" yaml:"compatibility,omitempty"` // Environment requirements
	Metadata      map[string]interface{} `json:"metadata,omitempty" yaml:"metadata,omitempty"`           // Flexible metadata

	// Deprecated fields (kept for backward compatibility during transition)
	// TODO: Remove these after full migration
	Character            string   `json:"character,omitempty" yaml:"character,omitempty"`                         // DEPRECATED: Use Instructions
	Tone                 string   `json:"tone,omitempty" yaml:"tone,omitempty"`                                   // DEPRECATED: Use Metadata
	FocusAreas           []string `json:"focus_areas,omitempty" yaml:"focus_areas,omitempty"`                     // DEPRECATED: Use Metadata["specialties"]
	AutonomyLevel        string   `json:"autonomy_level,omitempty" yaml:"autonomy_level,omitempty"`               // DEPRECATED: Use Metadata["autonomy_level"]
	Capabilities         []string `json:"capabilities,omitempty" yaml:"capabilities,omitempty"`                   // DEPRECATED: Use Instructions
	DecisionMaking       string   `json:"decision_making,omitempty" yaml:"decision_making,omitempty"`             // DEPRECATED: Use Instructions
	Housekeeping         string   `json:"housekeeping,omitempty" yaml:"housekeeping,omitempty"`                   // DEPRECATED: Use Instructions
	Collaboration        string   `json:"collaboration,omitempty" yaml:"collaboration,omitempty"`                 // DEPRECATED: Use Instructions
	Standards            []string `json:"standards,omitempty" yaml:"standards,omitempty"`                         // DEPRECATED: Use Instructions
	Mission              string   `json:"mission,omitempty" yaml:"mission,omitempty"`                             // DEPRECATED: Use Instructions
	Personality          string   `json:"personality,omitempty" yaml:"personality,omitempty"`                     // DEPRECATED: Use Instructions
	AutonomyInstructions string   `json:"autonomy_instructions,omitempty" yaml:"autonomy_instructions,omitempty"` // DEPRECATED: Use Instructions
	DecisionInstructions string   `json:"decision_instructions,omitempty" yaml:"decision_instructions,omitempty"` // DEPRECATED: Use Instructions
	PersistentTasks      string   `json:"persistent_tasks,omitempty" yaml:"persistent_tasks,omitempty"`           // DEPRECATED: Use Instructions

	// Three-file persona system: SKILL + MOTIVATION + PERSONALITY
	Motivation       string `json:"motivation,omitempty" yaml:"motivation,omitempty"`                 // From MOTIVATION.md: what drives this agent
	PersonalityDesc  string `json:"personality_desc,omitempty" yaml:"personality_desc,omitempty"`     // From PERSONALITY.md: communication style
	AgentDisplayName string `json:"agent_display_name,omitempty" yaml:"agent_display_name,omitempty"` // Unique human-readable name

	// Performance review fields
	CurrentGrade        string   `json:"current_grade,omitempty" yaml:"current_grade,omitempty"`                 // A, B, C, D, F
	GradeHistory        []string `json:"grade_history,omitempty" yaml:"grade_history,omitempty"`                 // Last N review grades
	ConsecutiveLowCount int      `json:"consecutive_low_count,omitempty" yaml:"consecutive_low_count,omitempty"` // Consecutive D/F count
	SelfOptimized       bool     `json:"self_optimized,omitempty" yaml:"self_optimized,omitempty"`               // True if agent rewrote itself
	ClonedFrom          string   `json:"cloned_from,omitempty" yaml:"cloned_from,omitempty"`                     // Parent persona if this is a clone

	// File paths
	PersonaFile      string `json:"persona_file,omitempty" yaml:"persona_file,omitempty"`           // Path to SKILL.md
	MotivationFile   string `json:"motivation_file,omitempty" yaml:"motivation_file,omitempty"`     // Path to MOTIVATION.md
	PersonalityFile  string `json:"personality_file,omitempty" yaml:"personality_file,omitempty"`   // Path to PERSONALITY.md
	InstructionsFile string `json:"instructions_file,omitempty" yaml:"instructions_file,omitempty"` // DEPRECATED: No longer used

	// Timestamps
	CreatedAt time.Time `json:"created_at" yaml:"created_at"`
	UpdatedAt time.Time `json:"updated_at" yaml:"updated_at"`
}

// VersionedEntity interface implementation for Persona
func (p *Persona) GetEntityType() EntityType          { return EntityTypePersona }
func (p *Persona) GetSchemaVersion() SchemaVersion    { return p.EntityMetadata.SchemaVersion }
func (p *Persona) SetSchemaVersion(v SchemaVersion)   { p.EntityMetadata.SchemaVersion = v }
func (p *Persona) GetEntityMetadata() *EntityMetadata { return &p.EntityMetadata }
func (p *Persona) GetID() string                      { return p.Name }

// Agent represents a running agent instance with a specific persona
type Agent struct {
	EntityMetadata `json:",inline"`

	ID          string    `json:"id"`
	Name        string    `json:"name"`
	Role        string    `json:"role,omitempty"`
	PersonaName string    `json:"persona_name"`
	Persona     *Persona  `json:"persona,omitempty"`
	ProviderID  string    `json:"provider_id,omitempty"`
	Status      string    `json:"status"`          // "paused", "idle", "working", "deciding", "blocked"
	Model       string    `json:"model,omitempty"` // Agent's preferred model (can be overridden per task)
	CurrentBead string    `json:"current_bead,omitempty"`
	ProjectID   string    `json:"project_id"`
	PositionID  string    `json:"position_id,omitempty"` // Link to org chart position
	StartedAt   time.Time `json:"started_at"`
	LastActive  time.Time `json:"last_active"`
}

// VersionedEntity interface implementation for Agent
func (a *Agent) GetEntityType() EntityType          { return EntityTypeAgent }
func (a *Agent) GetSchemaVersion() SchemaVersion    { return a.EntityMetadata.SchemaVersion }
func (a *Agent) SetSchemaVersion(v SchemaVersion)   { a.EntityMetadata.SchemaVersion = v }
func (a *Agent) GetEntityMetadata() *EntityMetadata { return &a.EntityMetadata }
func (a *Agent) GetID() string                      { return a.ID }

// ProjectStatus represents the current state of a project
type ProjectStatus string

const (
	ProjectStatusOpen     ProjectStatus = "open"
	ProjectStatusClosed   ProjectStatus = "closed"
	ProjectStatusReopened ProjectStatus = "reopened"
)

// ProjectComment represents a comment on a project's state
type ProjectComment struct {
	ID        string    `json:"id"`
	ProjectID string    `json:"project_id"`
	AuthorID  string    `json:"author_id"` // Agent ID or "user-{id}"
	Comment   string    `json:"comment"`
	Timestamp time.Time `json:"timestamp"`
}

// GitAuthMethod represents the authentication method for git operations
type GitAuthMethod string

const (
	GitAuthNone      GitAuthMethod = "none"       // Public repos, no auth
	GitAuthSSH       GitAuthMethod = "ssh"        // SSH key authentication
	GitAuthToken     GitAuthMethod = "token"      // HTTPS with token (GitHub PAT, etc.)
	GitAuthBasic     GitAuthMethod = "basic"      // HTTPS with username/password
	GitAuthGitHelper GitAuthMethod = "git-helper" // Use git credential helper
)

// GitStrategy represents the strategy for how commits reach the target branch
type GitStrategy string

const (
	GitStrategyDirect GitStrategy = "direct"    // Commit+push directly to configured branch
	GitStrategyBranch GitStrategy = "branch-pr" // Create feature branch, open PR
)

// ProjectMilestone represents a milestone within a project (embedded for simplicity)
type ProjectMilestone struct {
	ID          string     `json:"id"`
	Name        string     `json:"name"`
	Description string     `json:"description,omitempty"`
	Type        string     `json:"type"`   // "release", "sprint_end", "quarterly_review", "annual_review", "custom"
	Status      string     `json:"status"` // "planned", "in_progress", "complete", "missed", "cancelled"
	DueDate     time.Time  `json:"due_date"`
	StartDate   *time.Time `json:"start_date,omitempty"`
	CompletedAt *time.Time `json:"completed_at,omitempty"`
}

// Project represents a project that agents work on
type Project struct {
	EntityMetadata `json:",inline"`

	ID      string `json:"id"`
	Name    string `json:"name"`
	GitRepo string `json:"git_repo"`
	Branch  string `json:"branch"`
	// Tasks live in a central tracker, never in the repo. TaskBackend names
	// it ("github" when empty); TaskBackendOptions override config.yaml's
	// tasks.backends.<name> settings for this project.
	TaskBackend        string            `json:"task_backend,omitempty"`
	TaskBackendOptions map[string]string `json:"task_backend_options,omitempty"`
	TaskPrefix         string            `json:"task_prefix,omitempty"` // Prefix for task IDs (e.g., "loom" for loom-123)
	ParentID           string            `json:"parent_id,omitempty"`   // For sub-projects
	Context            map[string]string `json:"context"`               // Additional context for agents
	Status             ProjectStatus     `json:"status"`                // Current project status
	IsPerpetual        bool              `json:"is_perpetual"`          // If true, project never closes
	IsSticky           bool              `json:"is_sticky"`             // If true, project auto-added on startup
	Comments           []ProjectComment  `json:"comments"`              // Comments on project state
	CreatedAt          time.Time         `json:"created_at"`
	UpdatedAt          time.Time         `json:"updated_at"`
	ClosedAt           *time.Time        `json:"closed_at,omitempty"`
	Agents             []string          `json:"agents"` // Agent IDs working on this project

	// Deadline tracking (motivation system)
	DueDate    *time.Time         `json:"due_date,omitempty"`   // Overall project deadline
	Milestones []ProjectMilestone `json:"milestones,omitempty"` // Project milestones

	// Git management fields
	GitStrategy      GitStrategy       `json:"git_strategy"`                 // How commits reach the target branch
	GitAuthMethod    GitAuthMethod     `json:"git_auth_method"`              // Authentication method
	GitCredentialID  string            `json:"git_credential_id,omitempty"`  // Reference to stored credential
	WorkDir          string            `json:"work_dir,omitempty"`           // Local path where repo is cloned
	LastSyncAt       *time.Time        `json:"last_sync_at,omitempty"`       // Last git pull/fetch
	LastCommitHash   string            `json:"last_commit_hash,omitempty"`   // Last known commit SHA
	GitConfigOptions map[string]string `json:"git_config_options,omitempty"` // Custom git config for this project

	// Container isolation (per-project containers)
	UseContainer bool `json:"use_container"` // If true, project executes in isolated container
	UseWorktrees bool `json:"use_worktrees"` // If true, use git worktrees for parallel agent work

	// GitHub integration
	GitHubRepo    string `json:"github_repo,omitempty"`    // "owner/repo" e.g. "jordanhubbard/loom"
	DefaultBranch string `json:"default_branch,omitempty"` // default: "main"
}

// VersionedEntity interface implementation for Project
func (p *Project) GetEntityType() EntityType          { return EntityTypeProject }
func (p *Project) GetSchemaVersion() SchemaVersion    { return p.EntityMetadata.SchemaVersion }
func (p *Project) SetSchemaVersion(v SchemaVersion)   { p.EntityMetadata.SchemaVersion = v }
func (p *Project) GetEntityMetadata() *EntityMetadata { return &p.EntityMetadata }
func (p *Project) GetID() string                      { return p.ID }

// Credential represents a stored SSH key or other credential for a project
type Credential struct {
	ID                  string     `json:"id"`
	ProjectID           string     `json:"project_id"`
	Type                string     `json:"type"`                  // "ssh_ed25519"
	PrivateKeyEncrypted string     `json:"private_key_encrypted"` // AES-GCM encrypted, base64
	PublicKey           string     `json:"public_key"`            // Plaintext public key
	KeyID               string     `json:"key_id,omitempty"`      // Reference to keymanager key
	Description         string     `json:"description,omitempty"`
	CreatedAt           time.Time  `json:"created_at"`
	UpdatedAt           time.Time  `json:"updated_at"`
	RotatedAt           *time.Time `json:"rotated_at,omitempty"`
}

// TaskStatus represents the status of a bead
type TaskStatus string

const (
	TaskStatusOpen       TaskStatus = "open"
	TaskStatusInProgress TaskStatus = "in_progress"
	TaskStatusBlocked    TaskStatus = "blocked"
	TaskStatusClosed     TaskStatus = "closed"
)

// TaskPriority represents the priority of a bead
type TaskPriority int

const (
	TaskPriorityP0 TaskPriority = 0 // Critical - highest urgency
	TaskPriorityP1 TaskPriority = 1 // High
	TaskPriorityP2 TaskPriority = 2 // Medium
	TaskPriorityP3 TaskPriority = 3 // Low
)

// Task represents a work item or decision point
type Task struct {
	EntityMetadata `json:",inline"`

	ID          string            `json:"id"`
	Type        string            `json:"type"` // "task", "decision", "epic"
	Title       string            `json:"title"`
	Description string            `json:"description"`
	Status      TaskStatus        `json:"status"`
	Priority    TaskPriority      `json:"priority"`
	ProjectID   string            `json:"project_id"`
	AssignedTo  string            `json:"assigned_to,omitempty"` // Agent ID
	BlockedBy   []string          `json:"blocked_by,omitempty"`  // Task IDs
	Blocks      []string          `json:"blocks,omitempty"`      // Task IDs
	RelatedTo   []string          `json:"related_to,omitempty"`  // Task IDs
	Parent      string            `json:"parent,omitempty"`      // Parent bead ID
	Children    []string          `json:"children,omitempty"`    // Child bead IDs
	Tags        []string          `json:"tags,omitempty"`
	Context     map[string]string `json:"context,omitempty"`

	// Deadline tracking (motivation system)
	DueDate       *time.Time `json:"due_date,omitempty"`       // When this bead should be completed
	MilestoneID   string     `json:"milestone_id,omitempty"`   // Associated milestone
	EstimatedTime int        `json:"estimated_time,omitempty"` // Estimated minutes to complete

	CreatedAt time.Time  `json:"created_at"`
	UpdatedAt time.Time  `json:"updated_at"`
	ClosedAt  *time.Time `json:"closed_at,omitempty"`
}

// VersionedEntity interface implementation for Task
func (b *Task) GetEntityType() EntityType          { return EntityTypeBead }
func (b *Task) GetSchemaVersion() SchemaVersion    { return b.EntityMetadata.SchemaVersion }
func (b *Task) SetSchemaVersion(v SchemaVersion)   { b.EntityMetadata.SchemaVersion = v }
func (b *Task) GetEntityMetadata() *EntityMetadata { return &b.EntityMetadata }
func (b *Task) GetID() string                      { return b.ID }

// DecisionBead represents a specific decision point that needs resolution
type DecisionBead struct {
	*Task
	Question       string     `json:"question"`
	Options        []string   `json:"options,omitempty"`
	Recommendation string     `json:"recommendation,omitempty"`
	RequesterID    string     `json:"requester_id"` // Agent ID that filed the decision
	DeciderID      string     `json:"decider_id,omitempty"`
	Decision       string     `json:"decision,omitempty"`
	Rationale      string     `json:"rationale,omitempty"`
	DecidedAt      *time.Time `json:"decided_at,omitempty"`
}

// FileLock represents a lock on a file to prevent merge conflicts
type FileLock struct {
	FilePath  string    `json:"file_path"`
	ProjectID string    `json:"project_id"`
	AgentID   string    `json:"agent_id"`
	BeadID    string    `json:"bead_id"`
	LockedAt  time.Time `json:"locked_at"`
	ExpiresAt time.Time `json:"expires_at,omitempty"`
}

// WorkGraph represents the dependency graph of beads
type WorkGraph struct {
	Tasks     map[string]*Task `json:"tasks"`
	Edges     []Edge           `json:"edges"`
	UpdatedAt time.Time        `json:"updated_at"`
}

// Edge represents a directed edge in the work graph
type Edge struct {
	From         string `json:"from"`
	To           string `json:"to"`
	Relationship string `json:"relationship"` // "blocks", "parent", "related"
}

// AutonomyLevel defines agent decision-making authority
type AutonomyLevel string

const (
	AutonomyFull       AutonomyLevel = "full"       // Can make all non-P0 decisions
	AutonomySemi       AutonomyLevel = "semi"       // Can make routine decisions
	AutonomySupervised AutonomyLevel = "supervised" // Requires approval for all decisions
)

// PerformanceReview represents a performance review for an agent
type PerformanceReview struct {
	EntityMetadata `json:",inline"`

	ID              string    `json:"id"`
	PersonaID       string    `json:"persona_id"`
	ReviewerID      string    `json:"reviewer_id"`
	ReviewPeriod    string    `json:"review_period"`
	Grade           string    `json:"grade"`
	Narrative       string    `json:"narrative"`
	Strengths       []string  `json:"strengths"`
	Weaknesses      []string  `json:"weaknesses"`
	Recommendations []string  `json:"recommendations"`
	ActionTaken     string    `json:"action_taken,omitempty"`
	ReviewDate      time.Time `json:"review_date"`
	CreatedAt       time.Time `json:"created_at"`
	UpdatedAt       time.Time `json:"updated_at"`
}

// VersionedEntity interface implementation for PerformanceReview
func (pr *PerformanceReview) GetEntityType() EntityType          { return EntityTypePerformanceReview }
func (pr *PerformanceReview) GetSchemaVersion() SchemaVersion    { return pr.EntityMetadata.SchemaVersion }
func (pr *PerformanceReview) SetSchemaVersion(v SchemaVersion)   { pr.EntityMetadata.SchemaVersion = v }
func (pr *PerformanceReview) GetEntityMetadata() *EntityMetadata { return &pr.EntityMetadata }
func (pr *PerformanceReview) GetID() string                      { return pr.ID }
