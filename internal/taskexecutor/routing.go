package taskexecutor

import (
	"sort"
	"strings"
	"time"

	"github.com/jordanhubbard/loom/pkg/models"
)

// Bead context keys that carry ownership and delivery state. Ownership is
// tracked in context rather than AssignedTo because AssignedTo holds the
// ephemeral executor goroutine ID while a bead is running.
const (
	ctxOwnerAgent    = "owner_agent"    // named agent that owns the bead until it closes
	ctxHandoffs      = "handoffs"       // times ownership moved to a different agent
	ctxRuns          = "runs"           // executions that ended without closing the bead
	ctxLastOutcome   = "last_outcome"   // terminal reason of the most recent run
	ctxShipNow       = "ship_now"       // set when the owner has had enough runs; ship what works
	ctxDeliveredBy   = "delivered_by"   // agent that closed the bead
	ctxDeliveredAt   = "delivered_at"   // RFC3339 close time
	ctxDeliveredLate = "delivered_late" // "true" when closed after its due date
)

// shipNowAfterRuns is how many non-closing runs an owner gets before I tell it
// to stop polishing: commit what works, close, and file a follow-up for the rest.
const shipNowAfterRuns = 2

// maxRunsPerOwner caps how long one owner holds a bead that isn't landing.
// Past it, the bead goes to a fresh agent once (that's the "send back for
// refinement" exception); if that owner stalls too, I block it for a human
// rather than let it hog the front of the queue.
const maxRunsPerOwner = 4

// effectiveDueDate returns the deadline that applies to a bead: its own due
// date if set, otherwise the project's. Nil means no deadline.
func effectiveDueDate(b *models.Bead, projectDue *time.Time) *time.Time {
	if b != nil && b.DueDate != nil && !b.DueDate.IsZero() {
		return b.DueDate
	}
	if projectDue != nil && !projectDue.IsZero() {
		return projectDue
	}
	return nil
}

// sortByUrgency orders ready beads the way a deadline-driven team works:
//
//  1. Beads already in flight with an owner (finish before starting).
//  2. Overdue beads, most overdue first.
//  3. Beads with a deadline, soonest first.
//  4. Priority (P0 first).
//  5. Oldest first, so nothing starves.
//
// A P0 bug with no deadline still outranks a P3 with no deadline, but a P2
// due tomorrow outranks a P1 with no date. Deadlines are the focus.
func sortByUrgency(beads []*models.Bead, projectDue *time.Time, now time.Time) {
	sort.SliceStable(beads, func(i, j int) bool {
		a, b := beads[i], beads[j]
		if a == nil || b == nil {
			return a != nil
		}

		aOwned, bOwned := hasOwner(a), hasOwner(b)
		if aOwned != bOwned {
			return aOwned
		}

		aDue, bDue := effectiveDueDate(a, projectDue), effectiveDueDate(b, projectDue)
		aOver := aDue != nil && aDue.Before(now)
		bOver := bDue != nil && bDue.Before(now)
		if aOver != bOver {
			return aOver
		}
		if (aDue != nil) != (bDue != nil) {
			return aDue != nil
		}
		if aDue != nil && bDue != nil && !aDue.Equal(*bDue) {
			return aDue.Before(*bDue)
		}

		if a.Priority != b.Priority {
			return a.Priority < b.Priority
		}
		return a.CreatedAt.Before(b.CreatedAt)
	})
}

func hasOwner(b *models.Bead) bool {
	return b != nil && b.Context != nil && b.Context[ctxOwnerAgent] != ""
}

// skillScore rates how well an agent's skills fit a bead. Routing is by
// skill, not by org-chart box: a bead tagged "ci" goes to whoever lists CI as
// a specialty, whatever their title.
func skillScore(ag *models.Agent, b *models.Bead) int {
	if ag == nil || b == nil {
		return 0
	}
	haystack := strings.ToLower(b.Title + " " + strings.Join(b.Tags, " "))
	tags := make(map[string]bool, len(b.Tags))
	for _, t := range b.Tags {
		tags[normalizeSkill(t)] = true
	}

	score := 0
	if ag.Persona != nil {
		for _, s := range ag.Persona.FocusAreas {
			n := normalizeSkill(s)
			if n == "" {
				continue
			}
			if tags[n] {
				score += 3
			} else if strings.Contains(haystack, strings.ToLower(s)) {
				score += 2
			}
		}
	}
	// Tag/type hints still say something about the right lens.
	if roleMatches(ag.Role, roleHintForBead(b)) {
		score += 2
	}
	return score
}

func normalizeSkill(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	s = strings.ReplaceAll(s, " ", "-")
	s = strings.ReplaceAll(s, "_", "-")
	return s
}

// pickAgent chooses who works a bead from the idle agents:
//
//  1. The bead's owner, if idle. Whoever started it finishes it.
//  2. The idle agent with the best skill fit.
//  3. Any idle agent. Everyone can build.
//
// Ties go to the agent listed first, which keeps routing stable.
func pickAgent(idle []*models.Agent, b *models.Bead) *models.Agent {
	if len(idle) == 0 || b == nil {
		return nil
	}
	if owner := ownerOf(b); owner != "" {
		for _, ag := range idle {
			if ag != nil && ag.ID == owner {
				return ag
			}
		}
	}
	var best *models.Agent
	bestScore := -1
	for _, ag := range idle {
		if ag == nil {
			continue
		}
		if s := skillScore(ag, b); s > bestScore {
			best, bestScore = ag, s
		}
	}
	return best
}

func ownerOf(b *models.Bead) string {
	if b == nil || b.Context == nil {
		return ""
	}
	return b.Context[ctxOwnerAgent]
}

func atoiSafe(s string) int {
	n := 0
	for _, r := range s {
		if r < '0' || r > '9' {
			return 0
		}
		n = n*10 + int(r-'0')
	}
	return n
}
