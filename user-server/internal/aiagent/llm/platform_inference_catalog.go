package llm

import "sync"

type PlatformInferenceProviderInfo struct {
	ProviderName string
	DisplayName  string
	Model        string
	Protocol     string
	Vendor       string
	Source       string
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
