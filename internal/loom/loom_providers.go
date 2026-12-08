package loom

import (
	"context"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/jordanhubbard/loom/internal/eventbus"
	internalmodels "github.com/jordanhubbard/loom/internal/models"
	"github.com/jordanhubbard/loom/internal/provider"
)

func (a *Loom) setupProviderMetrics() {
	if a.metrics == nil || a.providerRegistry == nil {
		return
	}

	a.providerRegistry.SetMetricsCallback(func(providerID string, success bool, latencyMs int64, totalTokens int64, errorCount int64) {
		if a.metrics != nil {
			a.metrics.RecordProviderRequest(providerID, "", success, latencyMs, totalTokens)
		}

		if a.database == nil {
			return
		}
		provider, err := a.database.GetProvider(providerID)
		if err != nil || provider == nil {
			return
		}
		if success {
			provider.RecordSuccess(latencyMs, totalTokens)
		} else {
			provider.RecordFailure()
		}
		_ = a.database.UpsertProvider(provider)

		if a.eventBus != nil {
			_ = a.eventBus.Publish(&eventbus.Event{
				Type: eventbus.EventTypeProviderUpdated,
				Data: map[string]interface{}{
					"provider_id":  providerID,
					"success":      success,
					"latency_ms":   latencyMs,
					"total_tokens": totalTokens,
				},
			})
		}
	})
}
func (a *Loom) GetProviderRegistry() *provider.Registry {
	return a.providerRegistry
}
func (a *Loom) ListProviders() ([]*internalmodels.Provider, error) {
	if a.database == nil {
		return []*internalmodels.Provider{}, nil
	}
	return a.database.ListProviders()
}
func (a *Loom) RegisterProvider(ctx context.Context, p *internalmodels.Provider, apiKeys ...string) (*internalmodels.Provider, error) {
	log.Printf("RegisterProvider called for: %s (type: %s, endpoint: %s)", p.ID, p.Type, p.Endpoint)
	if a.database == nil {
		return nil, fmt.Errorf("database not configured")
	}
	if p.ID == "" {
		return nil, fmt.Errorf("provider id is required")
	}
	if p.Name == "" {
		p.Name = p.ID
	}
	if p.Type == "" {
		p.Type = "local"
	}
	if p.Status == "" {
		p.Status = "pending"
	}
	// Endpoint is bootstrapped via heartbeats (port/protocol discovery), but keep the existing
	// OpenAI default normalization for compatibility.
	if p.Type != "ollama" {
		p.Endpoint = normalizeProviderEndpoint(p.Endpoint)
	}
	p.LastHeartbeatError = ""
	if p.ConfiguredModel == "" {
		p.ConfiguredModel = p.Model
	}
	if p.ConfiguredModel == "" {
		p.ConfiguredModel = "nvidia/NVIDIA-Nemotron-3-Nano-30B-A3B-FP8"
	}
	if p.SelectedModel == "" {
		p.SelectedModel = p.ConfiguredModel
	}
	p.Model = p.SelectedModel

	if err := a.database.UpsertProvider(p); err != nil {
		return nil, err
	}

	// Pass API key to the registry so the Protocol gets authentication.
	// Also persist it on the model so it survives restarts.
	regAPIKey := ""
	if len(apiKeys) > 0 {
		regAPIKey = apiKeys[0]
	}
	if regAPIKey != "" && p.APIKey == "" {
		p.APIKey = regAPIKey
		// Re-persist with the key now populated
		_ = a.database.UpsertProvider(p)
	}
	_ = a.providerRegistry.Upsert(&provider.ProviderConfig{
		ID:                     p.ID,
		Name:                   p.Name,
		Type:                   p.Type,
		Endpoint:               p.Endpoint,
		APIKey:                 regAPIKey,
		Model:                  p.SelectedModel,
		ConfiguredModel:        p.ConfiguredModel,
		SelectedModel:          p.SelectedModel,
		Status:                 p.Status,
		LastHeartbeatAt:        p.LastHeartbeatAt,
		LastHeartbeatLatencyMs: p.LastHeartbeatLatencyMs,
	})
	if a.eventBus != nil {
		_ = a.eventBus.Publish(&eventbus.Event{
			Type:   eventbus.EventTypeProviderRegistered,
			Source: "provider-manager",
			Data: map[string]interface{}{
				"provider_id": p.ID,
				"name":        p.Name,
				"endpoint":    p.Endpoint,
				"model":       p.SelectedModel,
				"configured":  p.ConfiguredModel,
			},
		})
	}

	// The provider-health job probes it and activates it if it answers.
	a.requestProviderProbe(p.ID)

	return p, nil
}
func (a *Loom) UpdateProvider(ctx context.Context, p *internalmodels.Provider) (*internalmodels.Provider, error) {
	if a.database == nil {
		return nil, fmt.Errorf("database not configured")
	}
	if p == nil {
		return nil, fmt.Errorf("provider cannot be nil")
	}
	if p.ID == "" {
		return nil, fmt.Errorf("provider id is required")
	}
	if p.Name == "" {
		p.Name = p.ID
	}
	if p.Type == "" {
		p.Type = "local"
	}
	if p.Status == "" {
		p.Status = "pending"
	}
	if p.Type != "ollama" {
		p.Endpoint = normalizeProviderEndpoint(p.Endpoint)
	}
	// If the operator edits a provider, we treat it as needing re-validation.
	p.LastHeartbeatError = ""
	if p.ConfiguredModel == "" {
		p.ConfiguredModel = p.Model
	}
	if p.ConfiguredModel == "" {
		p.ConfiguredModel = "nvidia/NVIDIA-Nemotron-3-Nano-30B-A3B-FP8"
	}
	if p.SelectedModel == "" {
		p.SelectedModel = p.ConfiguredModel
	}
	p.Model = p.SelectedModel

	if err := a.database.UpsertProvider(p); err != nil {
		return nil, err
	}

	// The DB preserves the existing api_key when the incoming value is empty
	// (see UpsertProvider SQL). Read back the persisted row so the registry
	// and the return value both carry the correct key.
	if p.APIKey == "" {
		if dbProvider, err := a.database.GetProvider(p.ID); err == nil && dbProvider != nil {
			p.APIKey = dbProvider.APIKey
		}
	}

	_ = a.providerRegistry.Upsert(&provider.ProviderConfig{
		ID:                     p.ID,
		Name:                   p.Name,
		Type:                   p.Type,
		Endpoint:               p.Endpoint,
		APIKey:                 p.APIKey,
		Model:                  p.SelectedModel,
		ConfiguredModel:        p.ConfiguredModel,
		SelectedModel:          p.SelectedModel,
		Status:                 p.Status,
		LastHeartbeatAt:        p.LastHeartbeatAt,
		LastHeartbeatLatencyMs: p.LastHeartbeatLatencyMs,
	})
	// Re-probe whenever a provider is updated, so its status reflects the
	// new config without waiting for a restart.
	a.requestProviderProbe(p.ID)

	if a.eventBus != nil {
		_ = a.eventBus.Publish(&eventbus.Event{
			Type:   eventbus.EventTypeProviderUpdated,
			Source: "provider-manager",
			Data: map[string]interface{}{
				"provider_id": p.ID,
				"name":        p.Name,
				"endpoint":    p.Endpoint,
				"model":       p.SelectedModel,
				"configured":  p.ConfiguredModel,
			},
		})
	}

	return p, nil
}
func (a *Loom) DeleteProvider(ctx context.Context, providerID string) error {
	if a.database == nil {
		return fmt.Errorf("database not configured")
	}
	_ = a.providerRegistry.Unregister(providerID)
	err := a.database.DeleteProvider(providerID)
	if a.eventBus != nil {
		_ = a.eventBus.Publish(&eventbus.Event{
			Type:   eventbus.EventTypeProviderDeleted,
			Source: "provider-manager",
			Data: map[string]interface{}{
				"provider_id": providerID,
			},
		})
	}
	return err
}
func (a *Loom) GetProviderModels(ctx context.Context, providerID string) ([]provider.Model, error) {
	return a.providerRegistry.GetModels(ctx, providerID)
}
func normalizeProviderEndpoint(endpoint string) string {
	if endpoint == "" {
		return ""
	}
	// vLLM is typically OpenAI-compatible at /v1.
	if len(endpoint) >= 3 && endpoint[len(endpoint)-3:] == "/v1" {
		return endpoint
	}
	return fmt.Sprintf("%s/v1", strings.TrimSuffix(endpoint, "/"))
}

// requestProviderProbe queues a provider for the next provider-health run and
// runs that job now.
func (a *Loom) requestProviderProbe(providerID string) {
	a.probeMu.Lock()
	if a.probePending == nil {
		a.probePending = map[string]bool{}
	}
	a.probePending[providerID] = true
	a.probeMu.Unlock()
	if a.engine != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := a.engine.TriggerJob(ctx, jobProviderHealth); err != nil {
			log.Printf("[Engine] could not trigger %s: %v", jobProviderHealth, err)
		}
	}
}

// ProbeProviders is the provider-health job: it probes every provider that
// isn't active, plus any that were registered or changed since the last run,
// and activates the ones that answer.
func (a *Loom) ProbeProviders(ctx context.Context) error {
	a.probeMu.Lock()
	ids := a.probePending
	a.probePending = nil
	a.probeMu.Unlock()
	if ids == nil {
		ids = map[string]bool{}
	}
	if a.database != nil {
		providers, err := a.database.ListProviders()
		if err != nil {
			return err
		}
		for _, p := range providers {
			if p.Status != "healthy" && p.Status != "active" {
				ids[p.ID] = true
			}
		}
	}
	for id := range ids {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		a.checkProviderHealthAndActivate(ctx, id)
	}
	return nil
}

func (a *Loom) checkProviderHealthAndActivate(ctx context.Context, providerID string) {
	log.Printf("Checking health for provider: %s", providerID)

	// Use a lightweight chat completion as the health probe. This verifies
	// end-to-end connectivity, authentication, and model availability — all
	// better signals than the /v1/models endpoint, which some proxies
	// (e.g. TokenHub) restrict behind a different scope.
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()

	registered, err := a.providerRegistry.Get(providerID)
	if err != nil {
		log.Printf("Provider %s health check failed: %v", providerID, err)
		return
	}
	_, err = registered.Protocol.CreateChatCompletion(ctx, &provider.ChatCompletionRequest{
		Model:     registered.Config.SelectedModel,
		Messages:  []provider.ChatMessage{{Role: "user", Content: "ping"}},
		MaxTokens: 1,
	})
	if err != nil {
		log.Printf("Provider %s health probe failed: %v", providerID, err)
		return
	}

	log.Printf("Provider %s is healthy, activating", providerID)
	if dbProvider, err := a.database.GetProvider(providerID); err == nil && dbProvider != nil {
		dbProvider.Status = "active"
		_ = a.database.UpsertProvider(dbProvider)
		_ = a.providerRegistry.Upsert(&provider.ProviderConfig{
			ID:                     dbProvider.ID,
			Name:                   dbProvider.Name,
			Type:                   dbProvider.Type,
			Endpoint:               dbProvider.Endpoint,
			APIKey:                 dbProvider.APIKey,
			Model:                  dbProvider.SelectedModel,
			ConfiguredModel:        dbProvider.ConfiguredModel,
			SelectedModel:          dbProvider.SelectedModel,
			Status:                 "active",
			LastHeartbeatAt:        dbProvider.LastHeartbeatAt,
			LastHeartbeatLatencyMs: dbProvider.LastHeartbeatLatencyMs,
		})
		log.Printf("Provider %s activated successfully", providerID)
	}

	a.attachProviderToPausedAgents(ctx, providerID)
}

// attachProviderToPausedAgents assigns a newly active provider to any paused agents that lack one.
func (a *Loom) attachProviderToPausedAgents(ctx context.Context, providerID string) {
	if a.agentManager == nil || a.database == nil || providerID == "" {
		return
	}
	if !a.providerRegistry.IsActive(providerID) {
		return
	}
	agents, err := a.database.ListAgents()
	if err != nil {
		log.Printf("Failed to list agents for provider attachment: %v", err)
		return
	}
	attachedCount := 0
	for _, ag := range agents {
		if ag == nil {
			continue
		}
		if ag.ProviderID != "" && a.providerRegistry.IsActive(ag.ProviderID) {
			continue
		}
		if ag.Persona == nil && ag.PersonaName != "" {
			p, err := a.personaManager.LoadPersona(ag.PersonaName)
			if err != nil {
				continue
			}
			ag.Persona = p
		}
		ag.ProviderID = providerID
		ag.Status = "idle"
		ag.LastActive = time.Now()
		if err := a.database.UpsertAgent(ag); err != nil {
			continue
		}
		if _, err := a.agentManager.RestoreAgentWorker(ctx, ag); err != nil {
			continue
		}
		if ag.ProjectID != "" {
			_ = a.projectManager.AddAgentToProject(ag.ProjectID, ag.ID)
		}
		attachedCount++
	}
	if attachedCount > 0 {
		log.Printf("Provider %s: attached to %d agent(s)", providerID, attachedCount)
	}
}
