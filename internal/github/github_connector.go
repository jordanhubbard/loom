// Package github provides integration with GitHub for Loom.
package github

import (
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"

	"github.com/jordanhubbard/loom/pkg/models"
)

// BeadCreator is the interface required to create beads from webhook events.
type BeadCreator interface {
	CreateBead(title, description string, priority models.BeadPriority, beadType, projectID string) (*models.Bead, error)
}

// webhookPayload is the minimal GitHub webhook payload used for bead creation.
type webhookPayload struct {
	Action      string `json:"action"`
	Ref         string `json:"ref"`
	After       string `json:"after"`
	Repository  struct {
		FullName string `json:"full_name"`
		Name     string `json:"name"`
	} `json:"repository"`
	Commits []struct {
		ID      string `json:"id"`
		Message string `json:"message"`
	} `json:"commits"`
	PullRequest struct {
		Number int    `json:"number"`
		Title  string `json:"title"`
		Body   string `json:"body"`
		State  string `json:"state"`
		HTMLURL string `json:"html_url"`
	} `json:"pull_request"`
	Issue struct {
		Number  int    `json:"number"`
		Title   string `json:"title"`
		Body    string `json:"body"`
		State   string `json:"state"`
		HTMLURL string `json:"html_url"`
	} `json:"issue"`
	Sender struct {
		Login string `json:"login"`
	} `json:"sender"`
}

// eventToBeadType maps a GitHub event type to a loom bead type.
// Returns beadType and a suggested title/description prefix.
type beadSpec struct {
	beadType    string
	title       string
	description string
}

// StartWebhookServer starts an HTTP server to receive GitHub webhooks.
// Pass a non-nil BeadCreator to enable automatic bead creation from events.
func StartWebhookServer(creator BeadCreator) {
	http.HandleFunc("/webhook", func(w http.ResponseWriter, r *http.Request) {
		webhookHandler(w, r, creator)
	})
	log.Println("Starting GitHub webhook server on :8080")
	log.Fatal(http.ListenAndServe(":8080", nil))
}

// webhookHandler handles incoming GitHub webhooks.
func webhookHandler(w http.ResponseWriter, r *http.Request, creator BeadCreator) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	eventType := r.Header.Get("X-GitHub-Event")
	if eventType == "" {
		http.Error(w, "missing X-GitHub-Event header", http.StatusBadRequest)
		return
	}

	body, err := io.ReadAll(r.Body)
	if err != nil {
		http.Error(w, "failed to read body", http.StatusBadRequest)
		return
	}
	defer r.Body.Close()

	var payload webhookPayload
	if err := json.Unmarshal(body, &payload); err != nil {
		http.Error(w, "invalid JSON payload", http.StatusBadRequest)
		return
	}

	spec, ok := mapEventToBead(eventType, &payload)
	if !ok {
		// Event not relevant for bead creation
		w.WriteHeader(http.StatusOK)
		fmt.Fprintf(w, `{"status":"ignored"}`)
		return
	}

	log.Printf("[GitHub Webhook] event=%s repo=%s → bead type=%s", eventType, payload.Repository.FullName, spec.beadType)

	if creator == nil {
		w.WriteHeader(http.StatusOK)
		fmt.Fprintf(w, `{"status":"received","bead_id":""}`)
		return
	}

	projectID := repoToProjectID(payload.Repository.FullName)
	bead, err := creator.CreateBead(spec.title, spec.description, models.BeadPriorityP2, spec.beadType, projectID)
	if err != nil {
		log.Printf("[GitHub Webhook] failed to create bead: %v", err)
		http.Error(w, fmt.Sprintf("failed to create bead: %v", err), http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	fmt.Fprintf(w, `{"status":"created","bead_id":%q}`, bead.ID)
}

// mapEventToBead converts a GitHub event type and payload to a beadSpec.
// Returns false if the event type is not handled.
func mapEventToBead(eventType string, p *webhookPayload) (beadSpec, bool) {
	switch eventType {
	case "push":
		branch := strings.TrimPrefix(p.Ref, "refs/heads/")
		msg := "code change"
		if len(p.Commits) > 0 {
			msg = p.Commits[0].Message
			if len(msg) > 80 {
				msg = msg[:80]
			}
		}
		title := fmt.Sprintf("Code change: %s @ %s", p.Repository.Name, branch)
		desc := fmt.Sprintf("Push to %s/%s\nCommit: %s\n\n%s", p.Repository.FullName, branch, p.After, msg)
		return beadSpec{beadType: "code_change", title: title, description: desc}, true

	case "pull_request":
		if p.Action != "opened" && p.Action != "reopened" && p.Action != "ready_for_review" {
			return beadSpec{}, false
		}
		title := fmt.Sprintf("Review: PR #%d - %s", p.PullRequest.Number, p.PullRequest.Title)
		desc := fmt.Sprintf("GitHub pull request #%d in %s\nURL: %s\nAuthor: %s\n\n%s",
			p.PullRequest.Number, p.Repository.FullName, p.PullRequest.HTMLURL,
			p.Sender.Login, p.PullRequest.Body)
		return beadSpec{beadType: "review", title: title, description: desc}, true

	case "issues":
		if p.Action != "opened" {
			return beadSpec{}, false
		}
		title := fmt.Sprintf("Issue #%d: %s", p.Issue.Number, p.Issue.Title)
		desc := fmt.Sprintf("GitHub issue #%d in %s\nURL: %s\nAuthor: %s\n\n%s",
			p.Issue.Number, p.Repository.FullName, p.Issue.HTMLURL,
			p.Sender.Login, p.Issue.Body)
		return beadSpec{beadType: "task", title: title, description: desc}, true
	}

	return beadSpec{}, false
}

// repoToProjectID derives a project ID from a repository full name (owner/repo → repo).
func repoToProjectID(fullName string) string {
	parts := strings.Split(fullName, "/")
	if len(parts) == 2 {
		return parts[1]
	}
	return fullName
}
