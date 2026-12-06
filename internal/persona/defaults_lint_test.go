package persona

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/jordanhubbard/loom/pkg/models"
)

// The SKILL.md body, MOTIVATION.md and PERSONALITY.md are merged into the
// prompt of every bead the persona works. This budget keeps that cost bounded.
const personaPromptBudget = 6000

// The persona files are runtime data. These checks hold the conventions that
// routing and agent creation actually depend on.
func TestDefaultPersonasAreRoutable(t *testing.T) {
	const dir = "../../personas/default"
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	m := NewManager(dir)
	displayNames := map[string]string{}
	count := 0
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		count++
		name := e.Name()
		p, err := m.LoadPersona(name)
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		raw, _ := os.ReadFile(filepath.Join(dir, name, "SKILL.md"))
		fm, _, err := m.parseSkillMd(string(raw))
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if fm.Name != name {
			t.Errorf("%s: frontmatter name %q must match the directory", name, fm.Name)
		}
		if len(p.Description) < 40 {
			t.Errorf("%s: description is the prompt's Character line and the router's summary; %d chars is too thin", name, len(p.Description))
		}
		if len(p.FocusAreas) < 3 {
			t.Errorf("%s: metadata.specialties has %d entries; pickAgent routes on them, list at least 3", name, len(p.FocusAreas))
		}
		if p.AgentDisplayName == "" {
			t.Errorf("%s: metadata.display_name is empty", name)
		} else if other, dup := displayNames[p.AgentDisplayName]; dup {
			t.Errorf("%s: display_name %q already used by %s", name, p.AgentDisplayName, other)
		} else {
			displayNames[p.AgentDisplayName] = name
		}
		if p.Motivation == "" || p.PersonalityDesc == "" {
			t.Errorf("%s: MOTIVATION.md and PERSONALITY.md are both required", name)
		}
		if n := len(p.Instructions); n > personaPromptBudget {
			t.Errorf("%s: merged persona prompt is %d bytes, budget %d", name, n, personaPromptBudget)
		}
	}
	if count == 0 {
		t.Fatal("no default personas found")
	}
}

// Eval finding: an agent added a persona, ran only this package's tests, and
// missed the org-chart position, so no agent would ever be created for it.
// The check lives here because this is the package persona work runs.
func TestDefaultPersonasHaveOrgChartPositions(t *testing.T) {
	entries, err := os.ReadDir("../../personas/default")
	if err != nil {
		t.Fatal(err)
	}
	positions := map[string]bool{}
	for _, p := range models.DefaultOrgChartPositions() {
		positions[p.PersonaPath] = true
	}
	for _, e := range entries {
		if e.IsDir() && !positions["default/"+e.Name()] {
			t.Errorf("personas/default/%s has no entry in models.DefaultOrgChartPositions, so no agent is ever created for it", e.Name())
		}
	}
}

// Frontmatter metadata may only carry keys that something reads (the loader
// or routing) or that plainly describe the persona. reports_to and level
// encoded a hierarchy nothing enforced, so they are not allowed back.
func TestDefaultPersonaMetadataKeys(t *testing.T) {
	allowed := map[string]bool{
		"specialties": true, "display_name": true, "autonomy_level": true, // read by LoadPersona
		"role": true, "author": true, "version": true, // descriptive
	}
	const dir = "../../personas/default"
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	m := NewManager(dir)
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(dir, e.Name(), "SKILL.md"))
		if err != nil {
			t.Fatal(err)
		}
		fm, _, err := m.parseSkillMd(string(raw))
		if err != nil {
			t.Errorf("%s: %v", e.Name(), err)
			continue
		}
		for k := range fm.Metadata {
			if !allowed[k] {
				t.Errorf("%s: metadata.%s is read by nothing; drop it or teach the loader to use it", e.Name(), k)
			}
		}
	}
}
