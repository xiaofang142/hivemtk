package service

import (
	"context"
	"sort"
	"strings"

	"hivemtk-user/internal/aiagent/llm"
	"hivemtk-user/internal/pkg/tenant"
)

type AgentModelOption struct {
	Model   string `json:"model"`
	Enabled bool   `json:"enabled"`
}

func (s *LLMRoutingService) ListAgentModels(ctx context.Context) []AgentModelOption {
	tenantID, hasTenant := tenant.FromContext(ctx)
	if s.dispatcher == nil || (tenant.IsMultiTenant() && !hasTenant) {
		return []AgentModelOption{}
	}
	options := make([]AgentModelOption, 0)
	seen := make(map[string]bool)
	for _, provider := range s.dispatcher.GetAllProviders() {
		if !provider.Enabled || provider.KeyInvalid || !llm.ProviderVisibleToTenant(provider.TenantID, tenantID) {
			continue
		}
		if provider.IsPlatformProvider() && !llm.IsPlatformProxyConfigured() {
			continue
		}
		model := strings.TrimSpace(provider.Model)
		if model == "" || seen[model] {
			continue
		}
		seen[model] = true
		options = append(options, AgentModelOption{Model: model, Enabled: true})
	}
	sort.Slice(options, func(i, j int) bool { return options[i].Model < options[j].Model })
	return options
}
