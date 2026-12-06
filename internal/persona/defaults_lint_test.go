package persona

import (
	"os"
	"path/filepath"
	"testing"
)

// The SKILL.md body, MOTIVATION.md and PERSONALITY.md are merged into the
// prompt of every bead the persona works. This budget keeps that cost bounded.
const personaPromptBudget = 6000

// The persona files are runtime data. These checks replace the prose
// conventions in personas/templates/ that routing actually depends on.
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
