package llm

import (
	"context"
	"sort"
	"strings"

	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/utils/logger"
)

func globalLLMOverrideActive(override *GlobalLLMOverride) bool {
	return override != nil && override.Enabled && strings.TrimSpace(override.BaseURL) != ""
}

func (d *Dispatcher) modelPreferredCandidates(ctx context.Context, model string, candidates []string, override *GlobalLLMOverride) []string {
	if model == "" || globalLLMOverrideActive(override) {
		return candidates
	}
	requestTenantID, _ := tenant.FromContext(ctx)
	d.mu.RLock()
	defer d.mu.RUnlock()
	matching := make(map[string]bool)
	for name, provider := range d.providers {
		if provider.Enabled && strings.TrimSpace(provider.Model) == model && ProviderVisibleToTenant(provider.TenantID, requestTenantID) {
			matching[name] = true
		}
	}
	preferred := make([]string, 0, len(matching)+len(candidates))
	for _, name := range candidates {
		if matching[name] {
			preferred = append(preferred, name)
			delete(matching, name)
		}
	}
	remaining := make([]string, 0, len(matching))
	for name := range matching {
		remaining = append(remaining, name)
	}
	sort.Strings(remaining)
	preferred = append(preferred, remaining...)
	seen := make(map[string]bool, len(preferred)+len(candidates))
	for _, name := range preferred {
		seen[name] = true
	}
	for _, name := range candidates {
		if !seen[name] {
			preferred = append(preferred, name)
			seen[name] = true
		}
	}
	return preferred
}

func recordDispatchModelSelection(model string, override *GlobalLLMOverride, result *DispatchResult) {
	if model == "" || result == nil {
		return
	}
	result.RequestedModel = model
	if result.Model == model {
		return
	}
	result.IsFallback = true
	result.ModelFallbackReason = "requested_model_unavailable"
	if globalLLMOverrideActive(override) {
		result.ModelFallbackReason = "global_override"
	}
	logger.Warnf("[LLM] model selection requested_model=%q actual_model=%q provider=%q reason=%s",
		model, result.Model, result.Provider, result.ModelFallbackReason)
}
