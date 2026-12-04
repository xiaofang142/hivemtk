package llm

import (
	"context"
	"errors"

	"hivemtk-user/internal/pkg/tenant"
)

func (d *Dispatcher) InputTokenBudget(ctx context.Context, request DispatchRequest) (int, error) {
	route := d.GetRoute(request.Scenario)
	if route == nil {
		return 0, errors.New("summary route is unavailable")
	}
	if canary := DecideCanaryRoute(route, request.CanaryKey); canary != nil {
		route = canary
	}
	candidates := append([]string{route.Provider}, route.Fallbacks...)
	candidates = append(candidates, d.fallbackCandidates(route)...)
	requestTenant, _ := tenant.FromContext(ctx)
	seen := make(map[string]bool)
	inputLimit := 0
	for _, name := range candidates {
		if seen[name] {
			continue
		}
		seen[name] = true
		registered := d.GetProvider(name)
		if registered == nil || !ProviderVisibleToTenant(registered.TenantID, requestTenant) {
			continue
		}
		provider := providerWithGlobalOverride(registered)
		if !provider.Enabled || (provider.IsPlatformProvider() && !IsPlatformProxyConfigured()) || provider.QualityScore < route.MinQuality {
			continue
		}
		capabilityConfig := *provider
		if provider.Model != registered.Model {
			capabilityConfig = ProviderConfig{Model: provider.Model}
		}
		if capabilityConfig.ReasoningReserveTokens < 0 {
			return 0, errors.New("invalid model reasoning reserve")
		}
		capabilities := ResolveProviderCapabilities(capabilityConfig)
		budget, err := NewContextBudget(ProviderConfig{
			ContextWindow: capabilities.ContextWindow, MaxInputTokens: capabilities.MaxInputTokens,
			ProtocolInputLimit: capabilities.ProtocolInputLimit, MaxOutputTokens: capabilities.MaxOutputTokens,
			ReasoningReserveTokens: capabilities.ReasoningReserveTokens,
		}, request.MaxTokens)
		if err != nil {
			return 0, err
		}
		if inputLimit == 0 || budget.TotalInputBudget() < inputLimit {
			inputLimit = budget.TotalInputBudget()
		}
	}
	if inputLimit == 0 {
		return 0, errors.New("no eligible model input budget")
	}
	return inputLimit, nil
}
