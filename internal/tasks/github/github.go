// Package githubtasks is my default task backend: every Loom task is a
// GitHub issue. GitHub is the source of truth that every Loom instance
// shares; I keep nothing locally and every write lands on GitHub before I
// return.
//
// Mapping:
//
//   - title / body          -> issue title / body (my metadata block stripped)
//   - status                -> closed issue = closed; open issue with label
//     loom:in-progress or loom:blocked; otherwise open
//   - priority              -> labels P0..P3 (none = P2)
//   - tags                  -> every other label
//   - type, assigned_to, parent, children, blocked_by, blocks, related_to,
//     due_date, context     -> one hidden line at the end of the body:
//     <!-- loom:meta {json} -->
//   - due date fallback     -> the issue milestone's due_on
//   - Context["url"]        -> the issue's html_url (read-only)
package githubtasks

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/jordanhubbard/loom/internal/tasks"
	"github.com/jordanhubbard/loom/pkg/models"
)

// BackendName is the name I register under.
const BackendName = "github"

// Label names I own on the issue.
const (
	LabelInProgress = "loom:in-progress"
	LabelBlocked    = "loom:blocked"
)

const (
	defaultAPIURL   = "https://api.github.com"
	defaultTokenEnv = "GITHUB_TOKEN"
	clientTimeout   = 30 * time.Second
	metaOpen        = "<!-- loom:meta "
	metaClose       = " -->"
)

func init() {
	tasks.Register(BackendName, New)
}

// Backend talks to one GitHub repository. It is immutable after New and safe
// for concurrent use.
type Backend struct {
	client    *http.Client
	apiURL    string
	owner     string
	repo      string
	token     string
	tokenEnv  string
	prefix    string
	projectID string
}

var (
	_ tasks.Backend         = (*Backend)(nil)
	_ tasks.ChangeLinker    = (*Backend)(nil)
	_ tasks.CloseReferencer = (*Backend)(nil)
)

// New builds a GitHub backend for cfg.Project. Options: repo ("owner/name",
// default Project.GitHubRepo), api_url (default https://api.github.com),
// token_env (default GITHUB_TOKEN), prefix (default Project.TaskPrefix,
// then Project.ID).
func New(cfg tasks.BackendConfig) (tasks.Backend, error) {
	opt := func(k string) string { return strings.TrimSpace(cfg.Options[k]) }
	var projectID, projectRepo, projectPrefix string
	if cfg.Project != nil {
		projectID = cfg.Project.ID
		projectRepo = cfg.Project.GitHubRepo
		projectPrefix = cfg.Project.TaskPrefix
	}

	repo := opt("repo")
	if repo == "" {
		repo = projectRepo
	}
	if repo == "" {
		return nil, errors.New("github task backend: no repository (set the repo option or the project's github_repo)")
	}
	owner, name, ok := strings.Cut(repo, "/")
	if !ok || owner == "" || name == "" || strings.Contains(name, "/") {
		return nil, fmt.Errorf("github task backend: repo %q is not owner/name", repo)
	}

	apiURL := opt("api_url")
	if apiURL == "" {
		apiURL = defaultAPIURL
	}
	apiURL = strings.TrimRight(apiURL, "/")

	tokenEnv := opt("token_env")
	if tokenEnv == "" {
		tokenEnv = defaultTokenEnv
	}
	token := strings.TrimSpace(os.Getenv(tokenEnv))
	if token == "" {
		return nil, fmt.Errorf("github task backend: $%s is empty; I need a GitHub token with issues read/write on %s", tokenEnv, repo)
	}

	// Same precedence as tasks.Service: option, Project.TaskPrefix, Project.ID.
	prefix := opt("prefix")
	if prefix == "" {
		prefix = projectPrefix
	}
	if prefix == "" {
		prefix = projectID
	}
	if prefix == "" {
		return nil, errors.New("github task backend: no task ID prefix (set the prefix option or the project ID)")
	}

	return &Backend{
		client:    &http.Client{Timeout: clientTimeout},
		apiURL:    apiURL,
		owner:     owner,
		repo:      name,
		token:     token,
		tokenEnv:  tokenEnv,
		prefix:    prefix,
		projectID: projectID,
	}, nil
}

// Name implements tasks.Backend.
func (b *Backend) Name() string { return BackendName }

// TaskID returns the task ID for an issue number.
func (b *Backend) TaskID(number int) string { return b.prefix + "-" + strconv.Itoa(number) }

// IssueNumber parses a task ID back to its issue number. IDs with another
// prefix wrap tasks.ErrNotFound.
func (b *Backend) IssueNumber(id string) (int, error) {
	rest, ok := strings.CutPrefix(id, b.prefix+"-")
	if !ok {
		return 0, fmt.Errorf("%w: %q is not a %s- task", tasks.ErrNotFound, id, b.prefix)
	}
	n, err := strconv.Atoi(rest)
	if err != nil || n <= 0 {
		return 0, fmt.Errorf("%w: %q has no issue number", tasks.ErrNotFound, id)
	}
	return n, nil
}

// CloseReference returns the line a pull request body needs so that merging
// it closes the issue: "Closes owner/repo#123". The qualified form works
// whether the PR is in the same repository or another one.
func (b *Backend) CloseReference(id string) (string, error) {
	n, err := b.IssueNumber(id)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("Closes %s/%s#%d", b.owner, b.repo, n), nil
}

// ---- GitHub wire types ----

type ghLabel struct {
	Name string `json:"name"`
}

type ghMilestone struct {
	DueOn *time.Time `json:"due_on"`
}

type ghIssue struct {
	Number      int             `json:"number"`
	Title       string          `json:"title"`
	Body        *string         `json:"body"`
	State       string          `json:"state"`
	Labels      []ghLabel       `json:"labels"`
	HTMLURL     string          `json:"html_url"`
	Milestone   *ghMilestone    `json:"milestone"`
	PullRequest json.RawMessage `json:"pull_request,omitempty"`
	CreatedAt   time.Time       `json:"created_at"`
	UpdatedAt   time.Time       `json:"updated_at"`
	ClosedAt    *time.Time      `json:"closed_at"`
}

// issueWrite is the body of POST/PATCH /issues. Labels is never nil when
// sent so that an empty set clears labels.
type issueWrite struct {
	Title  *string   `json:"title,omitempty"`
	Body   *string   `json:"body,omitempty"`
	State  string    `json:"state,omitempty"`
	Labels *[]string `json:"labels,omitempty"`
}

// meta is what I keep in the hidden body block.
type meta struct {
	Type       string            `json:"type,omitempty"`
	AssignedTo string            `json:"assigned_to,omitempty"`
	Parent     string            `json:"parent,omitempty"`
	Children   []string          `json:"children,omitempty"`
	BlockedBy  []string          `json:"blocked_by,omitempty"`
	Blocks     []string          `json:"blocks,omitempty"`
	RelatedTo  []string          `json:"related_to,omitempty"`
	DueDate    string            `json:"due_date,omitempty"`
	Context    map[string]string `json:"context,omitempty"`
}

// ---- body / meta block ----

// splitBody separates the human-written body from my metadata block. A
// missing or unparseable block yields zero meta and the body unchanged.
func splitBody(body string) (string, meta) {
	var m meta
	i := strings.LastIndex(body, metaOpen)
	if i < 0 {
		return body, m
	}
	rest := body[i+len(metaOpen):]
	j := strings.Index(rest, metaClose)
	if j < 0 {
		return body, m
	}
	if err := json.Unmarshal([]byte(rest[:j]), &m); err != nil {
		return body, meta{}
	}
	human := body[:i] + rest[j+len(metaClose):]
	return strings.TrimRight(human, " \t\r\n"), m
}

// joinBody appends the metadata block as the body's last line. json.Marshal
// escapes '<' and '>', so the JSON can never contain the closing "-->".
func joinBody(human string, m meta) string {
	human = strings.TrimRight(human, " \t\r\n")
	raw, _ := json.Marshal(m)
	line := metaOpen + string(raw) + metaClose
	if human == "" {
		return line
	}
	return human + "\n\n" + line
}

func metaFromTask(t *models.Task) meta {
	m := meta{
		Type:       t.Type,
		AssignedTo: t.AssignedTo,
		Parent:     t.Parent,
		Children:   t.Children,
		BlockedBy:  t.BlockedBy,
		Blocks:     t.Blocks,
		RelatedTo:  t.RelatedTo,
	}
	if t.DueDate != nil {
		m.DueDate = t.DueDate.UTC().Format(time.RFC3339)
	}
	for k, v := range t.Context {
		if k == "url" || v == "" { // url is derived from html_url on read
			continue
		}
		if m.Context == nil {
			m.Context = map[string]string{}
		}
		m.Context[k] = v
	}
	return m
}

// ---- labels ----

var priorityLabel = regexp.MustCompile(`^P([0-3])$`)

func isLoomLabel(name string) bool { return strings.HasPrefix(name, "loom:") }

func labelNames(ls []ghLabel) []string {
	out := make([]string, 0, len(ls))
	for _, l := range ls {
		out = append(out, l.Name)
	}
	return out
}

func statusLabel(s models.TaskStatus) string {
	switch s {
	case models.TaskStatusInProgress:
		return LabelInProgress
	case models.TaskStatusBlocked:
		return LabelBlocked
	}
	return ""
}

func priorityName(p models.TaskPriority) string {
	if p < models.TaskPriorityP0 || p > models.TaskPriorityP3 {
		p = models.TaskPriorityP2
	}
	return "P" + strconv.Itoa(int(p))
}

// labelSet assembles labels from their three parts: status, priority, tags.
func labelSet(status, priority string, tags []string) []string {
	out := []string{}
	if status != "" {
		out = append(out, status)
	}
	if priority != "" {
		out = append(out, priority)
	}
	seen := map[string]bool{}
	for _, t := range tags {
		t = strings.TrimSpace(t)
		if t == "" || seen[t] || isLoomLabel(t) || priorityLabel.MatchString(t) {
			continue
		}
		seen[t] = true
		out = append(out, t)
	}
	return out
}

// ---- issue -> task ----

func (b *Backend) toTask(is *ghIssue) *models.Task {
	body := ""
	if is.Body != nil {
		body = *is.Body
	}
	human, m := splitBody(body)

	t := &models.Task{
		ID:          b.TaskID(is.Number),
		Type:        m.Type,
		Title:       is.Title,
		Description: human,
		Status:      models.TaskStatusOpen,
		Priority:    models.TaskPriorityP2,
		ProjectID:   b.projectID,
		AssignedTo:  m.AssignedTo,
		Parent:      m.Parent,
		Children:    m.Children,
		BlockedBy:   m.BlockedBy,
		Blocks:      m.Blocks,
		RelatedTo:   m.RelatedTo,
		Context:     map[string]string{},
		CreatedAt:   is.CreatedAt,
		UpdatedAt:   is.UpdatedAt,
		ClosedAt:    is.ClosedAt,
	}
	if t.Type == "" {
		t.Type = "task"
	}
	for k, v := range m.Context {
		t.Context[k] = v
	}
	if is.HTMLURL != "" {
		t.Context["url"] = is.HTMLURL
	}

	bestP := -1
	var inProgress, blocked bool
	for _, name := range labelNames(is.Labels) {
		switch {
		case name == LabelInProgress:
			inProgress = true
		case name == LabelBlocked:
			blocked = true
		case isLoomLabel(name):
		case priorityLabel.MatchString(name):
			p := int(name[1] - '0')
			if bestP < 0 || p < bestP {
				bestP = p
			}
		default:
			t.Tags = append(t.Tags, name)
		}
	}
	if bestP >= 0 {
		t.Priority = models.TaskPriority(bestP)
	}
	switch {
	case strings.EqualFold(is.State, "closed"):
		t.Status = models.TaskStatusClosed
	case blocked:
		t.Status = models.TaskStatusBlocked
	case inProgress:
		t.Status = models.TaskStatusInProgress
	}

	if m.DueDate != "" {
		if d, err := time.Parse(time.RFC3339, m.DueDate); err == nil {
			t.DueDate = &d
		}
	}
	if t.DueDate == nil && is.Milestone != nil && is.Milestone.DueOn != nil {
		d := *is.Milestone.DueOn
		t.DueDate = &d
	}
	return t
}

// ---- tasks.Backend ----

// Create opens an issue for t.
func (b *Backend) Create(ctx context.Context, t *models.Task) (*models.Task, error) {
	if t == nil {
		return nil, errors.New("github task backend: nil task")
	}
	if strings.TrimSpace(t.Title) == "" {
		return nil, errors.New("github task backend: task title is empty")
	}
	title := t.Title
	body := joinBody(t.Description, metaFromTask(t))
	labels := labelSet(statusLabel(t.Status), priorityName(t.Priority), t.Tags)
	w := issueWrite{Title: &title, Body: &body, Labels: &labels}

	var is ghIssue
	if err := b.writeIssue(ctx, http.MethodPost, b.repoPath("/issues"), w, &is); err != nil {
		return nil, err
	}
	if t.Status == models.TaskStatusClosed {
		if err := b.writeIssue(ctx, http.MethodPatch, b.issuePath(is.Number), issueWrite{State: "closed"}, &is); err != nil {
			return nil, err
		}
	}
	return b.toTask(&is), nil
}

// Get fetches one issue.
func (b *Backend) Get(ctx context.Context, id string) (*models.Task, error) {
	n, err := b.IssueNumber(id)
	if err != nil {
		return nil, err
	}
	is, err := b.getIssue(ctx, n)
	if err != nil {
		return nil, err
	}
	return b.toTask(is), nil
}

func (b *Backend) getIssue(ctx context.Context, n int) (*ghIssue, error) {
	var is ghIssue
	if _, err := b.do(ctx, http.MethodGet, b.issuePath(n), nil, &is); err != nil {
		return nil, err
	}
	if len(is.PullRequest) > 0 && string(is.PullRequest) != "null" {
		return nil, fmt.Errorf("%w: #%d is a pull request, not a task", tasks.ErrNotFound, n)
	}
	return &is, nil
}

// List pages through the repository's issues, skipping pull requests.
func (b *Backend) List(ctx context.Context, f tasks.Filter) ([]*models.Task, error) {
	q := url.Values{}
	q.Set("per_page", "100")
	q.Set("state", listState(f))
	if labels := serverLabels(f); len(labels) > 0 {
		q.Set("labels", strings.Join(labels, ","))
	}
	next := b.repoPath("/issues") + "?" + q.Encode()

	out := []*models.Task{}
	for next != "" {
		var page []ghIssue
		hdr, err := b.do(ctx, http.MethodGet, next, nil, &page)
		if err != nil {
			return nil, err
		}
		for i := range page {
			if len(page[i].PullRequest) > 0 && string(page[i].PullRequest) != "null" {
				continue
			}
			t := b.toTask(&page[i])
			if !f.Matches(t) {
				continue
			}
			out = append(out, t)
			if f.Limit > 0 && len(out) >= f.Limit {
				return out, nil
			}
		}
		next = nextLink(hdr.Get("Link"))
	}
	return out, nil
}

func listState(f tasks.Filter) string {
	if len(f.Statuses) == 0 {
		if f.AllStatus {
			return "all"
		}
		return "open"
	}
	closed, open := false, false
	for _, s := range f.Statuses {
		if s == models.TaskStatusClosed {
			closed = true
		} else {
			open = true
		}
	}
	switch {
	case closed && open:
		return "all"
	case closed:
		return "closed"
	}
	return "open"
}

// serverLabels returns labels GitHub can filter on (it ANDs them): every tag,
// plus the status label when exactly one labelled status is requested.
func serverLabels(f tasks.Filter) []string {
	var out []string
	for _, t := range f.Tags {
		if t == "" || strings.Contains(t, ",") {
			continue // can't express in the comma-separated param; Matches handles it
		}
		out = append(out, t)
	}
	if len(f.Statuses) == 1 {
		if l := statusLabel(f.Statuses[0]); l != "" {
			out = append(out, l)
		}
	}
	return out
}

var linkNext = regexp.MustCompile(`<([^>]+)>\s*;\s*rel="?next"?`)

func nextLink(h string) string {
	for _, part := range strings.Split(h, ",") {
		if m := linkNext.FindStringSubmatch(part); m != nil {
			return m[1]
		}
	}
	return ""
}

// Update reads the issue, applies p, and writes it back in one PATCH. The
// human part of the body is kept unless p.Description replaces it.
func (b *Backend) Update(ctx context.Context, id string, p tasks.Patch) (*models.Task, error) {
	n, err := b.IssueNumber(id)
	if err != nil {
		return nil, err
	}
	is, err := b.getIssue(ctx, n)
	if err != nil {
		return nil, err
	}

	var w issueWrite
	cur := b.toTask(is)

	if p.Title != nil && *p.Title != is.Title {
		w.Title = p.Title
	}

	// Body: human text + meta block.
	oldBody := ""
	if is.Body != nil {
		oldBody = *is.Body
	}
	human, _ := splitBody(oldBody)
	if p.Description != nil {
		human = *p.Description
	}
	next := *cur
	next.Context = map[string]string{}
	for k, v := range cur.Context {
		next.Context[k] = v
	}
	// A milestone due date isn't mine to copy into the block.
	if _, m := splitBody(oldBody); m.DueDate == "" {
		next.DueDate = nil
	}
	metaPatch := p
	metaPatch.Status, metaPatch.Priority, metaPatch.Tags, metaPatch.Title, metaPatch.Description = nil, nil, nil, nil, nil
	metaPatch.Apply(&next)
	newBody := joinBody(human, metaFromTask(&next))
	if newBody != oldBody {
		w.Body = &newBody
	}

	// Labels and state.
	if p.Status != nil || p.Priority != nil || p.Tags != nil {
		status := statusLabel(cur.Status)
		if p.Status != nil {
			status = statusLabel(*p.Status)
		}
		prio := ""
		for _, l := range labelNames(is.Labels) {
			if priorityLabel.MatchString(l) && (prio == "" || l < prio) {
				prio = l
			}
		}
		if p.Priority != nil {
			prio = priorityName(*p.Priority)
		}
		tags := cur.Tags
		if p.Tags != nil {
			tags = *p.Tags
		}
		labels := labelSet(status, prio, tags)
		// Keep loom:* labels I don't manage (anything but the two status ones).
		for _, l := range labelNames(is.Labels) {
			if isLoomLabel(l) && l != LabelInProgress && l != LabelBlocked {
				labels = append(labels, l)
			}
		}
		if !sameSet(labels, labelNames(is.Labels)) {
			w.Labels = &labels
		}
	}
	if p.Status != nil {
		want := "open"
		if *p.Status == models.TaskStatusClosed {
			want = "closed"
		}
		if !strings.EqualFold(is.State, want) {
			w.State = want
		}
	}

	if w.Title != nil || w.Body != nil || w.State != "" || w.Labels != nil {
		var updated ghIssue
		if err := b.writeIssue(ctx, http.MethodPatch, b.issuePath(n), w, &updated); err != nil {
			return nil, err
		}
		is = &updated
	}
	if strings.TrimSpace(p.Comment) != "" {
		if err := b.comment(ctx, n, p.Comment); err != nil {
			return nil, err
		}
	}
	return b.toTask(is), nil
}

// LinkChange records the change URL on the task and comments on the issue.
func (b *Backend) LinkChange(ctx context.Context, id, changeURL string) error {
	if strings.TrimSpace(changeURL) == "" {
		return errors.New("github task backend: empty change URL")
	}
	_, err := b.Update(ctx, id, tasks.Patch{
		Context: map[string]string{"change_url": changeURL},
		Comment: "Delivered in " + changeURL,
	})
	return err
}

func (b *Backend) comment(ctx context.Context, n int, body string) error {
	_, err := b.do(ctx, http.MethodPost, b.issuePath(n)+"/comments", map[string]string{"body": body}, nil)
	return err
}

func sameSet(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	x := append([]string(nil), a...)
	y := append([]string(nil), b...)
	sort.Strings(x)
	sort.Strings(y)
	for i := range x {
		if x[i] != y[i] {
			return false
		}
	}
	return true
}

// ---- HTTP ----

func (b *Backend) repoPath(suffix string) string {
	return b.apiURL + "/repos/" + url.PathEscape(b.owner) + "/" + url.PathEscape(b.repo) + suffix
}

func (b *Backend) issuePath(n int) string { return b.repoPath("/issues/" + strconv.Itoa(n)) }

// writeIssue sends an issue create/update. GitHub normally creates labels
// that don't exist yet when they're set on an issue; if it rejects the write
// with 422 instead, I create the labels explicitly and retry once.
func (b *Backend) writeIssue(ctx context.Context, method, u string, w issueWrite, out *ghIssue) error {
	_, err := b.do(ctx, method, u, w, out)
	var ae *APIError
	if err == nil || w.Labels == nil || !errors.As(err, &ae) || ae.Status != http.StatusUnprocessableEntity {
		return err
	}
	if lerr := b.ensureLabels(ctx, *w.Labels); lerr != nil {
		return lerr
	}
	_, err = b.do(ctx, method, u, w, out)
	return err
}

func labelColor(name string) string {
	switch {
	case name == LabelInProgress:
		return "0e8a16"
	case name == LabelBlocked:
		return "b60205"
	case priorityLabel.MatchString(name):
		return "fbca04"
	}
	return "ededed"
}

func (b *Backend) ensureLabels(ctx context.Context, names []string) error {
	for _, name := range names {
		_, err := b.do(ctx, http.MethodPost, b.repoPath("/labels"),
			map[string]string{"name": name, "color": labelColor(name)}, nil)
		var ae *APIError
		if err != nil && !(errors.As(err, &ae) && ae.Status == http.StatusUnprocessableEntity) {
			return err
		}
	}
	return nil
}

// APIError is a non-2xx response from GitHub.
type APIError struct {
	Method  string
	URL     string
	Status  int
	Message string
	hint    string
	wrapped error
}

func (e *APIError) Error() string {
	s := fmt.Sprintf("github %s %s: %d %s", e.Method, e.URL, e.Status, e.Message)
	if e.hint != "" {
		s += " (" + e.hint + ")"
	}
	return s
}

func (e *APIError) Unwrap() error { return e.wrapped }

func (b *Backend) do(ctx context.Context, method, u string, in, out any) (http.Header, error) {
	var rd io.Reader
	if in != nil {
		raw, err := json.Marshal(in)
		if err != nil {
			return nil, err
		}
		rd = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, u, rd)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("Authorization", "Bearer "+b.token)
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	req.Header.Set("User-Agent", "loom-tasks")
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	resp, err := b.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("github %s %s: %w", method, u, err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	if err != nil {
		return nil, fmt.Errorf("github %s %s: reading response: %w", method, u, err)
	}

	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		var msg struct {
			Message string `json:"message"`
		}
		_ = json.Unmarshal(body, &msg)
		if msg.Message == "" {
			msg.Message = http.StatusText(resp.StatusCode)
		}
		ae := &APIError{Method: method, URL: u, Status: resp.StatusCode, Message: msg.Message}
		switch resp.StatusCode {
		case http.StatusNotFound:
			ae.wrapped = tasks.ErrNotFound
		case http.StatusUnauthorized:
			ae.hint = fmt.Sprintf("GitHub rejected the token in $%s; check that it is valid", b.tokenEnv)
		case http.StatusForbidden:
			ae.hint = fmt.Sprintf("the token in $%s lacks access to %s/%s, or I hit a rate limit", b.tokenEnv, b.owner, b.repo)
		}
		return resp.Header, ae
	}
	if out != nil && len(bytes.TrimSpace(body)) > 0 {
		if err := json.Unmarshal(body, out); err != nil {
			return nil, fmt.Errorf("github %s %s: decoding response: %w", method, u, err)
		}
	}
	return resp.Header, nil
}
