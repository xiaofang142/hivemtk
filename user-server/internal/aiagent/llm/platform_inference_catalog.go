package llm

import (
	"strings"
	"sync"
)

type PlatformInferenceProviderInfo struct {
	ProviderName string `json:"provider_name"`
	DisplayName  string `json:"display_name"`
	Model        string `json:"model"`
	Protocol     string `json:"protocol"`
	Vendor       string `json:"vendor"`
	Source       string `json:"source"`
}

const (
	PlatformCatalogCapabilityEmbedding = "embedding"
	PlatformCatalogCapabilityRerank    = "rerank"
)

var platformInferenceCatalog = struct {
	sync.RWMutex
	providers map[string][]PlatformInferenceProviderInfo
}{providers: map[string][]PlatformInferenceProviderInfo{}}

func SetPlatformInferenceCatalog(capability string, providers []PlatformInferenceProviderInfo) {
	cp := append([]PlatformInferenceProviderInfo(nil), providers...)
	platformInferenceCatalog.Lock()
	platformInferenceCatalog.providers[capability] = cp
	platformInferenceCatalog.Unlock()
}

func platformInferenceCatalogProviders(capability string) []PlatformInferenceProviderInfo {
	platformInferenceCatalog.RLock()
	defer platformInferenceCatalog.RUnlock()
	return append([]PlatformInferenceProviderInfo(nil), platformInferenceCatalog.providers[capability]...)
}

func PlatformEmbeddingCatalog() []PlatformInferenceProviderInfo {
	return platformInferenceCatalogProviders(PlatformCatalogCapabilityEmbedding)
}

func PlatformRerankCatalog() []PlatformInferenceProviderInfo {
	return platformInferenceCatalogProviders(PlatformCatalogCapabilityRerank)
}

func FirstPlatformInferenceProvider(capability string) (PlatformInferenceProviderInfo, bool) {
	for _, p := range platformInferenceCatalogProviders(capability) {
		if p.ProviderName != "" && p.Model != "" {
			return p, true
		}
	}
	return PlatformInferenceProviderInfo{}, false
}

func MatchPlatformInferenceProvider(capability, providerName, model string) (PlatformInferenceProviderInfo, bool) {
	providerName = strings.TrimSpace(providerName)
	model = strings.TrimSpace(model)
	for _, p := range platformInferenceCatalogProviders(capability) {
		if strings.TrimSpace(p.ProviderName) == providerName && strings.TrimSpace(p.Model) == model {
			return p, true
		}
	}
	return PlatformInferenceProviderInfo{}, false
}
