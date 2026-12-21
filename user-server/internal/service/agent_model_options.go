package service

import (
	"context"
	"errors"
	"sort"
	"strings"

	"hivemtk-user/internal/aiagent/llm"
	"hivemtk-user/internal/pkg/tenant"
)

var ErrAgentModelCatalogUnavailable = errors.New("agent model catalog unavailable")

type AgentModelOption struct {
	Model   string `json:"model"`
	Enabled bool   `json:"enabled"`
}

func (s *LLMRoutingService) ListAvailableAgentModels(ctx context.Context) ([]AgentModelOption, error) {
	if s == nil || s.dispatcher == nil {
		return nil, ErrAgentModelCatalogUnavailable
	}
	tenantID, hasTenant := tenant.FromContext(ctx)
	if tenant.IsMultiTenant() && (!hasTenant || tenantID == 0) {
		return nil, ErrAgentModelCatalogUnavailable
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
	return options, nil
}

func (s *LLMRoutingService) ListAgentModels(ctx context.Context) []AgentModelOption {
	options, err := s.ListAvailableAgentModels(ctx)
	if err != nil {
		return []AgentModelOption{}
	}
	return options
}
