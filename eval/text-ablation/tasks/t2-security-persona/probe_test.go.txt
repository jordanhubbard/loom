package taskexecutor

// Hidden probe for eval task t2-security-persona. Copied in at grading time only.

import (
	"testing"

	"github.com/jordanhubbard/loom/internal/persona"
	"github.com/jordanhubbard/loom/pkg/models"
)

func probeAgent(t *testing.T, m *persona.Manager, role string) *models.Agent {
	p, err := m.LoadPersona(role)
	if err != nil {
		t.Fatalf("load %s: %v", role, err)
	}
	return &models.Agent{ID: role, Role: role, Persona: p}
}

func TestProbeT2(t *testing.T) {
	m := persona.NewManager("../../personas/default")

	t.Run("persona_loads", func(t *testing.T) {
		p, err := m.LoadPersona("security-engineer")
		if err != nil {
			t.Fatalf("LoadPersona: %v", err)
		}
		if len(p.FocusAreas) < 3 || p.Motivation == "" || p.PersonalityDesc == "" || p.Description == "" {
			t.Errorf("persona incomplete: specialties=%d motivation=%t personality=%t", len(p.FocusAreas), p.Motivation != "", p.PersonalityDesc != "")
		}
	})

	t.Run("org_chart_position", func(t *testing.T) {
		for _, pos := range models.DefaultOrgChartPositions() {
			if pos.PersonaPath == "default/security-engineer" {
				return
			}
		}
		t.Error("no DefaultOrgChartPositions entry, so no agent is ever created")
	})

	pool := func(t *testing.T, roles ...string) []*models.Agent {
		var out []*models.Agent
		for _, r := range roles {
			out = append(out, probeAgent(t, m, r))
		}
		return out
	}
	route := func(name string, b *models.Bead, roles []string, wantSec bool) {
		t.Run(name, func(t *testing.T) {
			got := pickAgent(pool(t, roles...), b)
			if got == nil {
				t.Fatal("nil agent")
			}
			if (got.Role == "security-engineer") != wantSec {
				t.Errorf("routed to %s", got.Role)
			}
		})
	}
	core := []string{"code-reviewer", "engineering-manager", "qa-engineer", "security-engineer"}
	route("route_security_tag", &models.Bead{Title: "Bump golang.org/x/net for advisory GHSA-xxxx", Tags: []string{"security"}}, core, true)
	route("route_vulnerability", &models.Bead{Title: "Patch XSS vulnerability in the login form", Tags: []string{"vulnerability"}}, core, true)
	route("route_cve_title", &models.Bead{Title: "CVE-2026-1234: path traversal in file handler", Tags: []string{"bug"}}, core, true)
	route("route_secret_leak", &models.Bead{Title: "Rotate the API key leaked in config.yaml", Tags: []string{"secrets"}}, core, true)
	route("not_frontend", &models.Bead{Title: "Fix dashboard CSS grid", Tags: []string{"frontend"}},
		append(core, "web-designer-engineer"), false)
	route("not_docker", &models.Bead{Title: "Fix the Docker build", Tags: []string{"docker"}},
		append(core, "devops-engineer"), false)
}
