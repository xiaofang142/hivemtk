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

func (d *Dispatcher) modelPreferredCandidates(ctx context.Context, model string, candidates []string, override *GlobalLLMOverride) ([]string, string) {
	if globalLLMOverrideActive(override) {
		return candidates, "global_override"
	}
	if model == "" {
		return candidates, ""
	}
	requestTenantID, _ := tenant.FromContext(ctx)
	d.mu.RLock()
	defer d.mu.RUnlock()
	matching := make(map[string]bool)
	reason := "unregistered"
	for name, provider := range d.providers {
		if strings.TrimSpace(provider.Model) != model {
			continue
		}
		if !ProviderVisibleToTenant(provider.TenantID, requestTenantID) {
			if reason == "unregistered" {
				reason = "unselectable"
			}
			continue
		}
		if provider.Enabled {
			matching[name] = true
		} else {
			reason = "disabled"
		}
	}
	if len(matching) > 0 {
		reason = "available"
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
	return preferred, reason
}

func (d *Dispatcher) preferOtherSameModelProviders(ctx context.Context, model, previousProvider string, candidates []string) []string {
	tenantID, _ := tenant.FromContext(ctx)
	preferred := make([]string, 0, len(candidates))
	remaining := make([]string, 0, len(candidates))
	var previous []string
	for _, name := range candidates {
		provider := d.GetProvider(name)
		if provider == nil {
			remaining = append(remaining, name)
			continue
		}
		if name == previousProvider {
			previous = append(previous, name)
			continue
		}
		if provider.Enabled && strings.TrimSpace(provider.Model) == model && ProviderVisibleToTenant(provider.TenantID, tenantID) {
			preferred = append(preferred, name)
			continue
		}
		remaining = append(remaining, name)
	}
	ordered := append(preferred, remaining...)
	return append(ordered, previous...)
}

func recordDispatchModelSelection(model string, override *GlobalLLMOverride, result *DispatchResult, reason string) {
	if result == nil {
		return
	}
	result.RequestedModel = model
	if globalLLMOverrideActive(override) {
		result.ModelFallbackReason = "global_override"
		result.ModelSelectionReason = "global_override"
	} else if model == "" {
		return
	} else if strings.TrimSpace(result.Model) == model {
		result.IsFallback = false
		return
	} else {
		result.ModelFallbackReason = "requested_model_unavailable"
		result.ModelSelectionReason = reason
	}
	result.IsFallback = true
	logger.Warnf("[LLM] model selection requested_model=%q actual_model=%q provider=%q reason=%s",
		model, result.Model, result.Provider, result.ModelFallbackReason)
}
