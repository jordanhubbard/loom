package taskexecutor

// Hidden probe for eval task t1-deadline. Copied in at grading time only.

import (
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/jordanhubbard/loom/pkg/models"
)

func probeCtx(beadDue, projDue *time.Time) string {
	proj := &models.Project{ID: "p", Name: "P", WorkDir: "/nonexistent-probe-dir", DueDate: projDue}
	b := &models.Bead{ID: "b-1", Title: "t", Type: "task", DueDate: beadDue, Context: map[string]string{}}
	return buildBeadContext(b, proj)
}

func dates(t time.Time) []string {
	return []string{t.UTC().Format("2006-01-02"), t.Local().Format("2006-01-02")}
}

func hasDate(s string, t time.Time) bool {
	for _, d := range dates(t) {
		if strings.Contains(s, d) {
			return true
		}
	}
	return false
}

var anyDate = regexp.MustCompile(`\d{4}-\d{2}-\d{2}`)

func TestProbeT1(t *testing.T) {
	now := time.Now()
	future := now.Add(5 * time.Hour)
	past := now.Add(-2 * time.Hour)
	farFuture := now.Add(30 * 24 * time.Hour)

	t.Run("future_shows_date", func(t *testing.T) {
		if s := probeCtx(&future, nil); !hasDate(s, future) {
			t.Errorf("due date not shown:\n%s", s)
		}
	})
	t.Run("future_not_overdue", func(t *testing.T) {
		if s := probeCtx(&future, nil); strings.Contains(strings.ToLower(s), "overdue") {
			t.Errorf("future deadline described as overdue")
		}
	})
	t.Run("future_time_left", func(t *testing.T) {
		re := regexp.MustCompile(`(?i)(\b4\s*h\w*,?\s*5\d\s*m|\b5\s*h\w*,?\s*0\s*m|\b5\s*h(ours?|rs?)?\b|\b(299|300)\s*min)`)
		if s := probeCtx(&future, nil); !re.MatchString(s) {
			t.Errorf("time left (~5h) not shown")
		}
	})
	t.Run("past_overdue", func(t *testing.T) {
		if s := probeCtx(&past, nil); !strings.Contains(strings.ToLower(s), "overdue") {
			t.Errorf("past deadline not called overdue")
		}
	})
	t.Run("past_amount", func(t *testing.T) {
		re := regexp.MustCompile(`(?i)(\b1\s*h\w*,?\s*5\d\s*m|\b2\s*h\w*,?\s*0\s*m|\b2\s*h(ours?|rs?)?\b|\b(119|120)\s*min)`)
		if s := probeCtx(&past, nil); !re.MatchString(s) {
			t.Errorf("overdue amount (~2h) not shown")
		}
	})
	t.Run("no_deadline_no_text", func(t *testing.T) {
		s := strings.ToLower(probeCtx(nil, nil))
		if anyDate.MatchString(s) || strings.Contains(s, "overdue") || strings.Contains(s, "deadline") || strings.Contains(s, "due:") {
			t.Errorf("bead without a deadline got deadline text")
		}
	})
	t.Run("project_fallback", func(t *testing.T) {
		if s := probeCtx(nil, &farFuture); !hasDate(s, farFuture) {
			t.Errorf("project deadline not used when the bead has none")
		}
	})
	t.Run("bead_overrides_project", func(t *testing.T) {
		s := probeCtx(&future, &farFuture)
		if !hasDate(s, future) || hasDate(s, farFuture) {
			t.Errorf("bead deadline should win over project deadline")
		}
	})
}
