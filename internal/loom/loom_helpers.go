package loom

import (
	"fmt"
	"strings"

	"github.com/jordanhubbard/loom/pkg/models"
)

func isSSHRepo(repo string) bool {
	repo = strings.TrimSpace(repo)
	return strings.HasPrefix(repo, "git@") || strings.HasPrefix(repo, "ssh://")
}
func roleFromPersonaName(personaName string) string {
	personaName = strings.TrimSpace(personaName)
	if strings.HasPrefix(personaName, "default/") {
		return strings.TrimPrefix(personaName, "default/")
	}
	if strings.HasPrefix(personaName, "projects/") {
		parts := strings.Split(personaName, "/")
		if len(parts) >= 3 {
			return parts[2]
		}
	}
	if strings.Contains(personaName, "/") {
		parts := strings.Split(personaName, "/")
		return parts[len(parts)-1]
	}
	return personaName
}

func capitalizeAcronyms(name string) string {
	// Only replace whole words (space-bounded or at start/end)
	words := strings.Split(name, " ")
	acronyms := map[string]string{
		"Ceo": "CEO",
		"Cfo": "CFO",
		"Qa":  "QA",
	}
	for i, word := range words {
		if replacement, ok := acronyms[word]; ok {
			words[i] = replacement
		}
	}
	return strings.Join(words, " ")
}
func normalizeGitAuthMethod(repo string, method models.GitAuthMethod) models.GitAuthMethod {
	if method != "" {
		return method
	}
	if repo == "" || repo == "." {
		return models.GitAuthNone
	}
	return models.GitAuthSSH
}
func normalizeGitStrategy(strategy models.GitStrategy) models.GitStrategy {
	if strategy != "" {
		return strategy
	}
	return models.GitStrategyDirect
}
func (a *Loom) allowedRoleSet() map[string]struct{} {
	roles := a.config.Agents.AllowedRoles
	if len(roles) == 0 {
		roles = rolesForProfile(a.config.Agents.CorpProfile)
	}
	if len(roles) == 0 {
		return nil
	}
	set := make(map[string]struct{}, len(roles))
	for _, role := range roles {
		role = strings.TrimSpace(strings.ToLower(role))
		if role == "" {
			continue
		}
		set[role] = struct{}{}
	}
	if len(set) == 0 {
		return nil
	}
	return set
}
func rolesForProfile(profile string) []string {
	profile = strings.TrimSpace(strings.ToLower(profile))
	switch profile {
	case "startup":
		return []string{"ceo", "engineering-manager", "web-designer"}
	case "solo":
		return []string{"ceo", "engineering-manager"}
	case "full", "enterprise", "":
		return nil
	default:
		return nil
	}
}

func normalizeRole(role string) string {
	role = strings.TrimSpace(strings.ToLower(role))
	if strings.Contains(role, "/") {
		parts := strings.Split(role, "/")
		role = parts[len(parts)-1]
	}
	if idx := strings.Index(role, "("); idx != -1 {
		role = strings.TrimSpace(role[:idx])
	}
	role = strings.ReplaceAll(role, "_", "-")
	role = strings.ReplaceAll(role, " ", "-")
	return role
}

// UnblockDependents unblocks beads that were waiting on a decision
func (a *Loom) UnblockDependents(decisionID string) error {
	blocked := a.decisionManager.GetBlockedBeads(decisionID)

	for _, beadID := range blocked {
		if err := a.taskService.UnblockTask(beadID, decisionID); err != nil {
			return fmt.Errorf("failed to unblock bead %s: %w", beadID, err)
		}
	}

	return nil
}
