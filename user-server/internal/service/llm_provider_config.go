package service

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"hivemtk-user/internal/aiagent/llm"
	"hivemtk-user/internal/pkg/tenant"
)

func providerAccountsForInfo(accounts []llm.LLMProviderAccount, includeSecrets bool) []LLMProviderAccountInfo {
	if len(accounts) == 0 {
		return nil
	}
	out := make([]LLMProviderAccountInfo, 0, len(accounts))
	for _, account := range accounts {
		info := LLMProviderAccountInfo{
			BaseURL:        account.BaseURL,
			APIKeySet:      account.APIKey != "",
			Model:          account.Model,
			APIType:        account.APIType,
			QPS:            account.QPS,
			Burst:          account.Burst,
			MaxConcurrency: account.MaxConcurrency,
			Weight:         account.Weight,
		}
		if includeSecrets {
			info.APIKey = account.APIKey
		}
		out = append(out, info)
	}
	return out
}

func normalizeProviderAccounts(input []LLMProviderAccountInfo, existing []llm.LLMProviderAccount) ([]llm.LLMProviderAccount, error) {
	if input == nil {
		return existing, nil
	}
	if len(input) == 0 {
		return nil, nil
	}
	out := make([]llm.LLMProviderAccount, 0, len(input))
	usedExisting := make([]bool, len(existing))
	for index, account := range input {
		baseURL := strings.TrimSpace(account.BaseURL)
		model := strings.TrimSpace(account.Model)
		if baseURL == "" || model == "" {
			return nil, fmt.Errorf("accounts[%d]: base_url and model are required", index)
		}
		if err := llm.ValidateProviderBaseURL(baseURL); err != nil {
			return nil, fmt.Errorf("accounts[%d]: %w", index, err)
		}
		apiKey := strings.TrimSpace(account.APIKey)
		switch {
		case apiKey == APIKeyClearSentinel:
			apiKey = ""
		case apiKey == "":
			if index < len(existing) && !usedExisting[index] && existing[index].APIKey != "" &&
				strings.TrimSpace(existing[index].BaseURL) == baseURL && strings.TrimSpace(existing[index].Model) == model {
				apiKey = existing[index].APIKey
				usedExisting[index] = true
				break
			}
			for oldIndex, old := range existing {
				if usedExisting[oldIndex] || old.APIKey == "" {
					continue
				}
				if strings.TrimSpace(old.BaseURL) == baseURL && strings.TrimSpace(old.Model) == model {
					apiKey = old.APIKey
					usedExisting[oldIndex] = true
					break
				}
			}
		}
		apiType := strings.ToLower(strings.TrimSpace(account.APIType))
		if apiType == "" {
			apiType = "openai"
		}
		out = append(out, llm.LLMProviderAccount{
			BaseURL:        baseURL,
			APIKey:         apiKey,
			Model:          model,
			APIType:        apiType,
			QPS:            account.QPS,
			Burst:          account.Burst,
			MaxConcurrency: account.MaxConcurrency,
			Weight:         account.Weight,
		})
	}
	return out, nil
}

func (s *LLMRoutingService) findPlatformCatalogProvider(name string, excludeTenantID uint) (llm.ProviderConfig, bool) {
	if s.dispatcher == nil {
		return llm.ProviderConfig{}, false
	}
	for _, provider := range s.dispatcher.GetAllProviders() {
		if !provider.IsPlatformProvider() || provider.Name != name {
			continue
		}
		if excludeTenantID != tenant.DefaultTenantID && provider.TenantID != tenant.DefaultTenantID && provider.TenantID != 0 {
			continue
		}
		return provider, true
	}
	return llm.ProviderConfig{}, false
}

func uniquePlatformModelName(s *LLMRoutingService, requestedName, platformName string, tenantID uint) string {
	name := strings.TrimSpace(requestedName)
	if name != "" && s.dispatcher.GetProvider(name) == nil {
		return name
	}
	candidate := fmt.Sprintf("%s-t%d", platformName, tenantID)
	if s.dispatcher.GetProvider(candidate) == nil {
		return candidate
	}
	for suffix := 2; ; suffix++ {
		candidate = fmt.Sprintf("%s-t%d-%d", platformName, tenantID, suffix)
		if s.dispatcher.GetProvider(candidate) == nil {
			return candidate
		}
	}
}

func (s *LLMRoutingService) ListPlatformLLMProviders(ctx context.Context) []LLMPlatformProviderInfo {
	if s.dispatcher == nil {
		return nil
	}
	seen := make(map[string]bool)
	out := make([]LLMPlatformProviderInfo, 0)
	for _, provider := range s.dispatcher.GetAllProviders() {
		if !provider.IsPlatformProvider() || seen[provider.Name] {
			continue
		}
		if provider.TenantID != tenant.DefaultTenantID && provider.TenantID != 0 {
			continue
		}
		seen[provider.Name] = true
		apiType := provider.APIType
		if apiType == "" {
			apiType = "openai"
		}
		out = append(out, LLMPlatformProviderInfo{
			ProviderName: provider.Name,
			DisplayName:  provider.DisplayName,
			Model:        provider.Model,
			APIType:      apiType,
			Vendor:       vendorOf(provider),
			PlanCode:     provider.PlanCode,
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ProviderName < out[j].ProviderName })
	return out
}

func directAccountsFromInfo(info LLMProviderInfo, existing []llm.LLMProviderAccount) ([]llm.LLMProviderAccount, error) {
	if info.Accounts != nil {
		return normalizeProviderAccounts(info.Accounts, existing)
	}
	if len(existing) > 0 {
		accounts := make([]llm.LLMProviderAccount, len(existing))
		copy(accounts, existing)
		endpointChanged := false
		if trimmedBaseURL := strings.TrimSpace(info.BaseURL); trimmedBaseURL != "" {
			if err := llm.ValidateProviderBaseURL(trimmedBaseURL); err != nil {
				return nil, err
			}
			if trimmedBaseURL != strings.TrimSpace(accounts[0].BaseURL) {
				endpointChanged = true
			}
			accounts[0].BaseURL = trimmedBaseURL
		}
		if trimmedModel := strings.TrimSpace(info.Model); trimmedModel != "" {
			if trimmedModel != strings.TrimSpace(accounts[0].Model) {
				endpointChanged = true
			}
			accounts[0].Model = trimmedModel
		}
		switch {
		case info.APIKey == APIKeyClearSentinel:
			accounts[0].APIKey = ""
		case strings.TrimSpace(info.APIKey) != "":
			accounts[0].APIKey = strings.TrimSpace(info.APIKey)
		case endpointChanged:
			accounts[0].APIKey = ""
		}
		return accounts, nil
	}
	baseURL := strings.TrimSpace(info.BaseURL)
	model := strings.TrimSpace(info.Model)
	if baseURL == "" {
		return nil, fmt.Errorf("base_url is required")
	}
	if model == "" {
		return nil, fmt.Errorf("model is required")
	}
	if err := llm.ValidateProviderBaseURL(baseURL); err != nil {
		return nil, err
	}
	apiKey := info.APIKey
	if apiKey == APIKeyClearSentinel {
		apiKey = ""
	}
	return []llm.LLMProviderAccount{{
		BaseURL: baseURL,
		APIKey:  apiKey,
		Model:   model,
		APIType: "openai",
	}}, nil
}
