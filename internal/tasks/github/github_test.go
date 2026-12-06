package githubtasks

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jordanhubbard/loom/internal/tasks"
	"github.com/jordanhubbard/loom/pkg/models"
)

// fakeGitHub is just enough of the issues API to exercise the backend.
type fakeGitHub struct {
	t        *testing.T
	mu       sync.Mutex
	issues   map[int]*ghIssue
	prs      map[int]bool
	comments map[int][]string
	labels   map[string]bool
	next     int
	pageSize int
	// strictLabels makes issue writes 422 on unknown labels, like a GitHub
	// that doesn't auto-create them.
	strictLabels bool
	listQueries  []string
	srv          *httptest.Server
}

func newFake(t *testing.T) *fakeGitHub {
	f := &fakeGitHub{t: t, issues: map[int]*ghIssue{}, prs: map[int]bool{},
		comments: map[int][]string{}, labels: map[string]bool{}, next: 1, pageSize: 100}
	f.srv = httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakeGitHub) backend(t *testing.T) *Backend {
	t.Helper()
	t.Setenv("FAKE_GH_TOKEN", "test-token")
	b, err := New(tasks.BackendConfig{
		Project: &models.Project{ID: "loom", GitHubRepo: "acme/widgets"},
		Options: map[string]string{"api_url": f.srv.URL, "token_env": "FAKE_GH_TOKEN"},
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return b.(*Backend)
}

func (f *fakeGitHub) addRaw(is ghIssue, pr bool) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := f.next
	f.next++
	is.Number = n
	if is.State == "" {
		is.State = "open"
	}
	is.CreatedAt = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	is.UpdatedAt = is.CreatedAt
	is.HTMLURL = fmt.Sprintf("https://github.com/acme/widgets/issues/%d", n)
	if pr {
		is.PullRequest = json.RawMessage(`{"url":"x"}`)
		f.prs[n] = true
	}
	f.issues[n] = &is
	return n
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func (f *fakeGitHub) setLabels(is *ghIssue, names []string) bool {
	is.Labels = nil
	for _, n := range names {
		if !f.labels[n] {
			if f.strictLabels {
				return false
			}
			f.labels[n] = true
		}
		is.Labels = append(is.Labels, ghLabel{Name: n})
	}
	return true
}

func (f *fakeGitHub) serve(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Authorization") != "Bearer test-token" {
		writeJSON(w, 401, map[string]string{"message": "Bad credentials"})
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	path := strings.TrimPrefix(r.URL.Path, "/repos/acme/widgets")
	if path == r.URL.Path {
		writeJSON(w, 404, map[string]string{"message": "Not Found"})
		return
	}
	parts := strings.Split(strings.Trim(path, "/"), "/")

	var in struct {
		Title  *string   `json:"title"`
		Body   *string   `json:"body"`
		State  string    `json:"state"`
		Labels *[]string `json:"labels"`
		Name   string    `json:"name"`
	}
	if r.Body != nil && (r.Method == http.MethodPost || r.Method == http.MethodPatch) {
		_ = json.NewDecoder(r.Body).Decode(&in)
	}
	now := time.Now().UTC().Truncate(time.Second)

	switch {
	case len(parts) == 1 && parts[0] == "labels" && r.Method == http.MethodPost:
		if f.labels[in.Name] {
			writeJSON(w, 422, map[string]any{"message": "Validation Failed",
				"errors": []map[string]string{{"code": "already_exists"}}})
			return
		}
		f.labels[in.Name] = true
		writeJSON(w, 201, map[string]string{"name": in.Name})

	case len(parts) == 1 && parts[0] == "issues" && r.Method == http.MethodPost:
		is := &ghIssue{Number: f.next, State: "open", CreatedAt: now, UpdatedAt: now,
			HTMLURL: fmt.Sprintf("https://github.com/acme/widgets/issues/%d", f.next)}
		if in.Title != nil {
			is.Title = *in.Title
		}
		is.Body = in.Body
		if in.Labels != nil && !f.setLabels(is, *in.Labels) {
			writeJSON(w, 422, map[string]string{"message": "Validation Failed"})
			return
		}
		f.issues[is.Number] = is
		f.next++
		writeJSON(w, 201, is)

	case len(parts) == 1 && parts[0] == "issues" && r.Method == http.MethodGet:
		f.listQueries = append(f.listQueries, r.URL.RawQuery)
		q := r.URL.Query()
		state := q.Get("state")
		var want []string
		if l := q.Get("labels"); l != "" {
			want = strings.Split(l, ",")
		}
		var nums []int
		for n := range f.issues {
			nums = append(nums, n)
		}
		sort.Ints(nums)
		var all []*ghIssue
		for _, n := range nums {
			is := f.issues[n]
			if state != "all" && is.State != state {
				continue
			}
			have := map[string]bool{}
			for _, l := range is.Labels {
				have[l.Name] = true
			}
			ok := true
			for _, l := range want {
				if !have[l] {
					ok = false
				}
			}
			if ok {
				all = append(all, is)
			}
		}
		page, _ := strconv.Atoi(q.Get("page"))
		if page < 1 {
			page = 1
		}
		start := (page - 1) * f.pageSize
		end := start + f.pageSize
		if start > len(all) {
			start = len(all)
		}
		if end > len(all) {
			end = len(all)
		}
		if end < len(all) {
			q.Set("page", strconv.Itoa(page+1))
			w.Header().Set("Link", fmt.Sprintf(`<%s%s?%s>; rel="next", <%s/x>; rel="last"`,
				f.srv.URL, r.URL.Path, q.Encode(), f.srv.URL))
		}
		writeJSON(w, 200, all[start:end])

	case len(parts) >= 2 && parts[0] == "issues":
		n, _ := strconv.Atoi(parts[1])
		is, ok := f.issues[n]
		if !ok {
			writeJSON(w, 404, map[string]string{"message": "Not Found"})
			return
		}
		switch {
		case len(parts) == 2 && r.Method == http.MethodGet:
			writeJSON(w, 200, is)
		case len(parts) == 2 && r.Method == http.MethodPatch:
			cp := *is
			if in.Title != nil {
				cp.Title = *in.Title
			}
			if in.Body != nil {
				cp.Body = in.Body
			}
			if in.Labels != nil && !f.setLabels(&cp, *in.Labels) {
				writeJSON(w, 422, map[string]string{"message": "Validation Failed"})
				return
			}
			if in.State != "" && in.State != cp.State {
				cp.State = in.State
				if in.State == "closed" {
					cp.ClosedAt = &now
				} else {
					cp.ClosedAt = nil
				}
			}
			cp.UpdatedAt = now
			*is = cp
			writeJSON(w, 200, is)
		case len(parts) == 3 && parts[2] == "comments" && r.Method == http.MethodPost:
			f.comments[n] = append(f.comments[n], *in.Body)
			writeJSON(w, 201, map[string]any{"id": 1})
		default:
			writeJSON(w, 404, map[string]string{"message": "Not Found"})
		}
	default:
		writeJSON(w, 404, map[string]string{"message": "Not Found"})
	}
}

func ptr[T any](v T) *T { return &v }

func TestCreateGetRoundTrip(t *testing.T) {
	f := newFake(t)
	b := f.backend(t)
	ctx := context.Background()
	due := time.Date(2026, 12, 31, 17, 0, 0, 0, time.UTC)

	created, err := b.Create(ctx, &models.Task{
		Type: "epic", Title: "Ship the backend", Description: "Do the thing.\n\nCarefully.",
		Status: models.TaskStatusInProgress, Priority: models.TaskPriorityP1,
		AssignedTo: "agent-7", Parent: "loom-1", Children: []string{"loom-9"},
		BlockedBy: []string{"loom-2"}, Blocks: []string{"loom-3"}, RelatedTo: []string{"loom-4"},
		Tags: []string{"go", "backend"}, DueDate: &due,
		Context: map[string]string{"run": "42"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if created.ID != "loom-1" {
		t.Fatalf("ID = %q", created.ID)
	}

	raw := f.issues[1]
	if !strings.Contains(*raw.Body, "<!-- loom:meta {") || !strings.HasPrefix(*raw.Body, "Do the thing.\n\nCarefully.\n\n") {
		t.Fatalf("body = %q", *raw.Body)
	}
	if got := labelNames(raw.Labels); !sameSet(got, []string{LabelInProgress, "P1", "go", "backend"}) {
		t.Fatalf("labels = %v", got)
	}

	got, err := b.Get(ctx, "loom-1")
	if err != nil {
		t.Fatal(err)
	}
	if got.Description != "Do the thing.\n\nCarefully." {
		t.Errorf("Description = %q", got.Description)
	}
	if got.Type != "epic" || got.AssignedTo != "agent-7" || got.Parent != "loom-1" ||
		got.Status != models.TaskStatusInProgress || got.Priority != models.TaskPriorityP1 ||
		got.ProjectID != "loom" {
		t.Errorf("task = %+v", got)
	}
	if !sameSet(got.Tags, []string{"go", "backend"}) || got.BlockedBy[0] != "loom-2" ||
		got.Blocks[0] != "loom-3" || got.RelatedTo[0] != "loom-4" || got.Children[0] != "loom-9" {
		t.Errorf("lists = %+v", got)
	}
	if got.DueDate == nil || !got.DueDate.Equal(due) {
		t.Errorf("DueDate = %v", got.DueDate)
	}
	if got.Context["run"] != "42" || got.Context["url"] != "https://github.com/acme/widgets/issues/1" {
		t.Errorf("Context = %v", got.Context)
	}
}

func TestDefaultsAndMilestoneDue(t *testing.T) {
	f := newFake(t)
	b := f.backend(t)
	due := time.Date(2027, 2, 1, 0, 0, 0, 0, time.UTC)
	f.addRaw(ghIssue{Title: "human filed", Body: ptr("no meta here"),
		Milestone: &ghMilestone{DueOn: &due}}, false)

	got, err := b.Get(context.Background(), "loom-1")
	if err != nil {
		t.Fatal(err)
	}
	if got.Priority != models.TaskPriorityP2 || got.Status != models.TaskStatusOpen || got.Type != "task" {
		t.Errorf("defaults: %+v", got)
	}
	if got.Description != "no meta here" {
		t.Errorf("Description = %q", got.Description)
	}
	if got.DueDate == nil || !got.DueDate.Equal(due) {
		t.Errorf("milestone due = %v", got.DueDate)
	}
}

func TestUpdatePreservesHumanBodyEdits(t *testing.T) {
	f := newFake(t)
	b := f.backend(t)
	ctx := context.Background()
	if _, err := b.Create(ctx, &models.Task{Title: "t", Description: "original", AssignedTo: "agent-1",
		Priority: models.TaskPriorityP2, Tags: []string{"keep"}}); err != nil {
		t.Fatal(err)
	}
	// A human edits the body on github.com, keeping my block at the end.
	_, m := splitBody(*f.issues[1].Body)
	f.issues[1].Body = ptr(joinBody("original\n\nA human added this.", m))
	// A human also adds a label.
	f.issues[1].Labels = append(f.issues[1].Labels, ghLabel{Name: "needs-docs"})

	got, err := b.Update(ctx, "loom-1", tasks.Patch{AssignedTo: ptr("agent-2"),
		Context: map[string]string{"note": "x"}})
	if err != nil {
		t.Fatal(err)
	}
	if got.Description != "original\n\nA human added this." {
		t.Errorf("Description = %q", got.Description)
	}
	if got.AssignedTo != "agent-2" || got.Context["note"] != "x" {
		t.Errorf("meta not updated: %+v", got)
	}
	if !sameSet(got.Tags, []string{"keep", "needs-docs"}) {
		t.Errorf("Tags = %v", got.Tags)
	}

	// Replacing tags keeps P and loom labels.
	got, err = b.Update(ctx, "loom-1", tasks.Patch{Tags: &[]string{"new"},
		Status: ptr(models.TaskStatusBlocked)})
	if err != nil {
		t.Fatal(err)
	}
	if lbl := labelNames(f.issues[1].Labels); !sameSet(lbl, []string{LabelBlocked, "P2", "new"}) {
		t.Errorf("labels = %v", lbl)
	}
	if got.Status != models.TaskStatusBlocked || got.Description != "original\n\nA human added this." {
		t.Errorf("task = %+v", got)
	}

	// Priority replaces the existing P label.
	if _, err := b.Update(ctx, "loom-1", tasks.Patch{Priority: ptr(models.TaskPriorityP0)}); err != nil {
		t.Fatal(err)
	}
	if lbl := labelNames(f.issues[1].Labels); !sameSet(lbl, []string{LabelBlocked, "P0", "new"}) {
		t.Errorf("labels = %v", lbl)
	}

	// ClearDue / Description replace.
	got, err = b.Update(ctx, "loom-1", tasks.Patch{Description: ptr("rewritten")})
	if err != nil {
		t.Fatal(err)
	}
	if got.Description != "rewritten" || got.AssignedTo != "agent-2" {
		t.Errorf("after description patch: %+v", got)
	}
}

func TestCloseReopenAndInProgressSwap(t *testing.T) {
	f := newFake(t)
	b := f.backend(t)
	ctx := context.Background()
	if _, err := b.Create(ctx, &models.Task{Title: "t", Priority: models.TaskPriorityP3, Tags: []string{"x"}}); err != nil {
		t.Fatal(err)
	}

	got, err := b.Update(ctx, "loom-1", tasks.Patch{Status: ptr(models.TaskStatusInProgress)})
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != models.TaskStatusInProgress || !sameSet(labelNames(f.issues[1].Labels), []string{LabelInProgress, "P3", "x"}) {
		t.Fatalf("in progress: %v %v", got.Status, labelNames(f.issues[1].Labels))
	}

	got, err = b.Update(ctx, "loom-1", tasks.Patch{Status: ptr(models.TaskStatusBlocked)})
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != models.TaskStatusBlocked || !sameSet(labelNames(f.issues[1].Labels), []string{LabelBlocked, "P3", "x"}) {
		t.Fatalf("blocked: %v %v", got.Status, labelNames(f.issues[1].Labels))
	}

	got, err = b.Update(ctx, "loom-1", tasks.Patch{Status: ptr(models.TaskStatusClosed), Comment: "done"})
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != models.TaskStatusClosed || got.ClosedAt == nil || f.issues[1].State != "closed" {
		t.Fatalf("closed: %+v", got)
	}
	if lbl := labelNames(f.issues[1].Labels); !sameSet(lbl, []string{"P3", "x"}) {
		t.Errorf("closed labels = %v", lbl)
	}
	if len(f.comments[1]) != 1 || f.comments[1][0] != "done" {
		t.Errorf("comments = %v", f.comments[1])
	}

	got, err = b.Update(ctx, "loom-1", tasks.Patch{Status: ptr(models.TaskStatusOpen)})
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != models.TaskStatusOpen || got.ClosedAt != nil || f.issues[1].State != "open" {
		t.Fatalf("reopened: %+v", got)
	}
}

func TestCreateClosed(t *testing.T) {
	f := newFake(t)
	b := f.backend(t)
	got, err := b.Create(context.Background(), &models.Task{Title: "t", Status: models.TaskStatusClosed})
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != models.TaskStatusClosed || f.issues[1].State != "closed" {
		t.Fatalf("got %+v", got)
	}
}

func TestListSkipsPRsPaginatesAndFilters(t *testing.T) {
	f := newFake(t)
	f.pageSize = 2
	b := f.backend(t)
	ctx := context.Background()

	mk := func(title, assignee string, status models.TaskStatus, tags ...string) {
		t.Helper()
		if _, err := b.Create(ctx, &models.Task{Title: title, AssignedTo: assignee, Status: status,
			Priority: models.TaskPriorityP2, Tags: tags}); err != nil {
			t.Fatal(err)
		}
	}
	mk("a", "agent-1", models.TaskStatusOpen, "go")             // 1
	f.addRaw(ghIssue{Title: "a PR"}, true)                      // 2
	mk("b", "agent-2", models.TaskStatusInProgress, "go", "ui") // 3
	mk("c", "", models.TaskStatusClosed, "go")                  // 4
	mk("d", "agent-1", models.TaskStatusBlocked)                // 5
	f.addRaw(ghIssue{Title: "another PR"}, true)                // 6
	mk("e", "agent-1", models.TaskStatusInProgress, "ui")       // 7

	ids := func(ts []*models.Task) []string {
		var out []string
		for _, t := range ts {
			out = append(out, t.ID)
		}
		return out
	}
	check := func(name string, flt tasks.Filter, want ...string) {
		t.Helper()
		got, err := b.List(ctx, flt)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if strings.Join(ids(got), ",") != strings.Join(want, ",") {
			t.Errorf("%s: got %v, want %v", name, ids(got), want)
		}
	}

	check("default open", tasks.Filter{}, "loom-1", "loom-3", "loom-5", "loom-7")
	check("all", tasks.Filter{AllStatus: true}, "loom-1", "loom-3", "loom-4", "loom-5", "loom-7")
	check("closed", tasks.Filter{Statuses: []models.TaskStatus{models.TaskStatusClosed}}, "loom-4")
	check("in progress", tasks.Filter{Statuses: []models.TaskStatus{models.TaskStatusInProgress}}, "loom-3", "loom-7")
	check("open only", tasks.Filter{Statuses: []models.TaskStatus{models.TaskStatusOpen}}, "loom-1")
	check("assignee", tasks.Filter{AssignedTo: ptr("agent-1")}, "loom-1", "loom-5", "loom-7")
	check("unassigned all", tasks.Filter{AllStatus: true, AssignedTo: ptr("")}, "loom-4")
	check("tags", tasks.Filter{Tags: []string{"go"}}, "loom-1", "loom-3")
	check("tags and", tasks.Filter{Tags: []string{"go", "ui"}}, "loom-3")
	check("limit", tasks.Filter{Limit: 2}, "loom-1", "loom-3")

	for _, q := range f.listQueries {
		if !strings.Contains(q, "per_page=100") {
			t.Errorf("query without per_page=100: %s", q)
		}
	}
	// "in progress" pushed the status label to the server.
	found := false
	for _, q := range f.listQueries {
		if strings.Contains(q, "labels=loom%3Ain-progress") {
			found = true
		}
	}
	if !found {
		t.Errorf("status label not pushed to server: %v", f.listQueries)
	}
}

func TestNotFound(t *testing.T) {
	f := newFake(t)
	b := f.backend(t)
	ctx := context.Background()
	if _, err := b.Get(ctx, "loom-99"); !errors.Is(err, tasks.ErrNotFound) {
		t.Errorf("missing issue: %v", err)
	}
	if _, err := b.Update(ctx, "loom-99", tasks.Patch{Title: ptr("x")}); !errors.Is(err, tasks.ErrNotFound) {
		t.Errorf("update missing: %v", err)
	}
	for _, id := range []string{"other-1", "loom-", "loom-abc", "loom-0", "loom"} {
		if _, err := b.Get(ctx, id); !errors.Is(err, tasks.ErrNotFound) {
			t.Errorf("Get(%q): %v", id, err)
		}
	}
	f.addRaw(ghIssue{Title: "pr"}, true)
	if _, err := b.Get(ctx, "loom-1"); !errors.Is(err, tasks.ErrNotFound) {
		t.Errorf("PR as task: %v", err)
	}
}

func TestAuthErrorNamesTokenEnv(t *testing.T) {
	f := newFake(t)
	t.Setenv("WRONG_TOKEN", "nope")
	b, err := New(tasks.BackendConfig{
		Project: &models.Project{ID: "loom", GitHubRepo: "acme/widgets"},
		Options: map[string]string{"api_url": f.srv.URL, "token_env": "WRONG_TOKEN"},
	})
	if err != nil {
		t.Fatal(err)
	}
	_, err = b.Get(context.Background(), "loom-1")
	if err == nil || !strings.Contains(err.Error(), "$WRONG_TOKEN") || !strings.Contains(err.Error(), "401") {
		t.Fatalf("err = %v", err)
	}
}

func TestNewErrors(t *testing.T) {
	t.Setenv("EMPTY_TOKEN", "")
	t.Setenv("SOME_TOKEN", "x")
	cases := []struct {
		name string
		cfg  tasks.BackendConfig
		want string
	}{
		{"missing token", tasks.BackendConfig{Project: &models.Project{ID: "p", GitHubRepo: "a/b"},
			Options: map[string]string{"token_env": "EMPTY_TOKEN"}}, "$EMPTY_TOKEN"},
		{"no repo", tasks.BackendConfig{Project: &models.Project{ID: "p"},
			Options: map[string]string{"token_env": "SOME_TOKEN"}}, "no repository"},
		{"bad repo", tasks.BackendConfig{Project: &models.Project{ID: "p"},
			Options: map[string]string{"token_env": "SOME_TOKEN", "repo": "nope"}}, "owner/name"},
	}
	for _, c := range cases {
		if _, err := New(c.cfg); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: err = %v", c.name, err)
		}
	}

	b, err := New(tasks.BackendConfig{Project: &models.Project{ID: "p", GitHubRepo: "a/b", TaskPrefix: "tp"},
		Options: map[string]string{"token_env": "SOME_TOKEN"}})
	if err != nil {
		t.Fatal(err)
	}
	if b.(*Backend).TaskID(5) != "tp-5" {
		t.Errorf("prefix: %s", b.(*Backend).TaskID(5))
	}
}

func TestRegistered(t *testing.T) {
	for _, n := range tasks.Registered() {
		if n == "github" {
			return
		}
	}
	t.Fatal("github backend not registered")
}

func TestLinkChange(t *testing.T) {
	f := newFake(t)
	b := f.backend(t)
	ctx := context.Background()
	if _, err := b.Create(ctx, &models.Task{Title: "t", Description: "body"}); err != nil {
		t.Fatal(err)
	}
	if err := b.LinkChange(ctx, "loom-1", "https://github.com/acme/widgets/pull/9"); err != nil {
		t.Fatal(err)
	}
	got, _ := b.Get(ctx, "loom-1")
	if got.Context["change_url"] != "https://github.com/acme/widgets/pull/9" || got.Description != "body" {
		t.Errorf("task = %+v", got)
	}
	if len(f.comments[1]) != 1 || f.comments[1][0] != "Delivered in https://github.com/acme/widgets/pull/9" {
		t.Errorf("comments = %v", f.comments[1])
	}
}

func TestCreatesMissingLabelsOn422(t *testing.T) {
	f := newFake(t)
	f.strictLabels = true
	f.labels["P2"] = true // already exists: its POST /labels returns 422 already_exists
	b := f.backend(t)
	if _, err := b.Create(context.Background(), &models.Task{Title: "t", Priority: models.TaskPriorityP2,
		Status: models.TaskStatusInProgress, Tags: []string{"fresh"}}); err != nil {
		t.Fatal(err)
	}
	for _, l := range []string{"P2", LabelInProgress, "fresh"} {
		if !f.labels[l] {
			t.Errorf("label %q not created", l)
		}
	}
}

func TestMetaBlockRoundTrip(t *testing.T) {
	m := meta{AssignedTo: "a", Context: map[string]string{"evil": "--> <!-- loom:meta {} -->"}}
	body := joinBody("hello\n", m)
	human, got := splitBody(body)
	if human != "hello" || got.Context["evil"] != m.Context["evil"] || got.AssignedTo != "a" {
		t.Fatalf("human=%q meta=%+v body=%q", human, got, body)
	}
	if strings.Count(body, "\n") != 2 {
		t.Errorf("block is not one line: %q", body)
	}
}
