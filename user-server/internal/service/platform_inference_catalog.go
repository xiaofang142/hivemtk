package service

import (
	"context"
	"errors"
	"strings"
	"sync"
	"time"

	"hivemtk-user/internal/aiagent/llm"
	"hivemtk-user/internal/config"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/utils"
	"hivemtk-user/internal/pkg/utils/logger"
	"hivemtk-user/internal/platform"
	"hivemtk-user/internal/repository"
)

const platformInferenceSyncInterval = 10 * time.Minute

var replacePlatformInferenceProviders = func(ctx context.Context, capability string, rows []model.PlatformInferenceProvider) (int, error) {
	return repository.NewPlatformInferenceCatalogRepository().ReplaceProviders(ctx, capability, rows)
}

var listPlatformInferenceProviders = func(ctx context.Context, capability string) ([]model.PlatformInferenceProvider, error) {
	return repository.NewPlatformInferenceCatalogRepository().ListProviders(ctx, capability)
}

func SyncPlatformInferenceCatalogs(ctx context.Context) (int, int, error) {
	if !config.PlatformEnabled() {
		return 0, 0, nil
	}
	client := platform.NewModuleClient()
	sysCtx := tenant.WithSystemScope(context.Background())
	var firstErr error

	embeddingRows, err := client.EmbeddingProviders(ctx)
	embeddingCount := 0
	if err != nil {
		logger.Warnf("[platform-inference] 拉取平台 embedding 目录失败，保留现有目录: %v", err)
		firstErr = err
	} else {
		models := platformInferenceRowsToModels(model.PlatformInferenceCapabilityEmbedding, embeddingRows)
		if _, replaceErr := replacePlatformInferenceProviders(sysCtx, model.PlatformInferenceCapabilityEmbedding, models); replaceErr != nil {
			logger.Warnf("[platform-inference] 平台 embedding 目录落库失败: %v", replaceErr)
			firstErr = replaceErr
		} else {
			llm.SetPlatformInferenceCatalog(llm.PlatformCatalogCapabilityEmbedding, platformInferenceInfoModels(embeddingRows))
			embeddingCount = len(models)
		}
	}

	rerankRows, err := client.RerankProviders(ctx)
	rerankCount := 0
	if err != nil {
		logger.Warnf("[platform-inference] 拉取平台 rerank 目录失败，保留现有目录: %v", err)
		if firstErr == nil {
			firstErr = err
		}
	} else {
		models := platformInferenceRowsToModels(model.PlatformInferenceCapabilityRerank, rerankRows)
		if _, replaceErr := replacePlatformInferenceProviders(sysCtx, model.PlatformInferenceCapabilityRerank, models); replaceErr != nil {
			logger.Warnf("[platform-inference] 平台 rerank 目录落库失败: %v", replaceErr)
			if firstErr == nil {
				firstErr = replaceErr
			}
		} else {
			llm.SetPlatformInferenceCatalog(llm.PlatformCatalogCapabilityRerank, platformInferenceInfoModels(rerankRows))
			rerankCount = len(models)
		}
	}

	if embeddingCount > 0 || rerankCount > 0 {
		logger.Infof("[platform-inference] 平台推理目录同步完成：embedding=%d rerank=%d", embeddingCount, rerankCount)
	}
	return embeddingCount, rerankCount, firstErr
}

func LoadPlatformInferenceCatalogsFromDB() error {
	sysCtx := tenant.WithSystemScope(context.Background())
	var firstErr error
	for _, item := range []struct {
		capability string
		cacheKey   string
	}{
		{model.PlatformInferenceCapabilityEmbedding, llm.PlatformCatalogCapabilityEmbedding},
		{model.PlatformInferenceCapabilityRerank, llm.PlatformCatalogCapabilityRerank},
	} {
		rows, err := listPlatformInferenceProviders(sysCtx, item.capability)
		if err != nil {
			if !errors.Is(err, repository.ErrDBNotReady) {
				logger.Warnf("[platform-inference] 读取本地 %s 目录失败: %v", item.capability, err)
				if firstErr == nil {
					firstErr = err
				}
			}
			continue
		}
		infos := make([]llm.PlatformInferenceProviderInfo, 0, len(rows))
		for _, row := range rows {
			infos = append(infos, modelToPlatformInferenceInfo(row))
		}
		llm.SetPlatformInferenceCatalog(item.cacheKey, infos)
	}
	return firstErr
}

func platformInferenceRowsToModels(capability string, rows []platform.PlatformInferenceProvider) []model.PlatformInferenceProvider {
	out := make([]model.PlatformInferenceProvider, 0, len(rows))
	seen := make(map[string]bool, len(rows))
	for _, row := range rows {
		name := strings.TrimSpace(row.ProviderName)
		if name == "" || seen[name] {
			continue
		}
		seen[name] = true
		source := strings.TrimSpace(row.Source)
		if source == "" {
			source = model.LLMSourcePlatform
		}
		out = append(out, model.PlatformInferenceProvider{
			Capability:   capability,
			ProviderName: name,
			DisplayName:  strings.TrimSpace(row.DisplayName),
			Model:        strings.TrimSpace(row.Model),
			Protocol:     strings.ToLower(strings.TrimSpace(row.Protocol)),
			Vendor:       strings.TrimSpace(row.Vendor),
			Source:       source,
		})
	}
	return out
}

func platformInferenceInfoModels(rows []platform.PlatformInferenceProvider) []llm.PlatformInferenceProviderInfo {
	out := make([]llm.PlatformInferenceProviderInfo, 0, len(rows))
	seen := make(map[string]bool, len(rows))
	for _, row := range rows {
		name := strings.TrimSpace(row.ProviderName)
		if name == "" || seen[name] {
			continue
		}
		seen[name] = true
		source := strings.TrimSpace(row.Source)
		if source == "" {
			source = model.LLMSourcePlatform
		}
		out = append(out, llm.PlatformInferenceProviderInfo{
			ProviderName: name,
			DisplayName:  strings.TrimSpace(row.DisplayName),
			Model:        strings.TrimSpace(row.Model),
			Protocol:     strings.ToLower(strings.TrimSpace(row.Protocol)),
			Vendor:       strings.TrimSpace(row.Vendor),
			Source:       source,
		})
	}
	return out
}

func modelToPlatformInferenceInfo(row model.PlatformInferenceProvider) llm.PlatformInferenceProviderInfo {
	return llm.PlatformInferenceProviderInfo{
		ProviderName: row.ProviderName,
		DisplayName:  row.DisplayName,
		Model:        row.Model,
		Protocol:     row.Protocol,
		Vendor:       row.Vendor,
		Source:       row.Source,
	}
}

type PlatformInferenceSyncRunner struct {
	cancel context.CancelFunc
	done   chan struct{}
	once   sync.Once
}

func StartPlatformInferenceSync(ctx context.Context) *PlatformInferenceSyncRunner {
	runCtx, cancel := context.WithCancel(ctx)
	r := &PlatformInferenceSyncRunner{cancel: cancel, done: make(chan struct{})}
	utils.SafeGo(runCtx, "platform-inference.sync", func(runCtx context.Context) {
		defer close(r.done)
		ticker := time.NewTicker(platformInferenceSyncInterval)
		defer ticker.Stop()
		for {
			select {
			case <-runCtx.Done():
				return
			case <-ticker.C:
				refreshPlatformInference(runCtx)
			}
		}
	})
	return r
}

func (r *PlatformInferenceSyncRunner) Stop() {
	if r == nil {
		return
	}
	r.once.Do(func() {
		r.cancel()
		<-r.done
	})
}

func refreshPlatformInference(ctx context.Context) {
	if !config.PlatformEnabled() {
		return
	}
	n, err := SyncPlatformProviders(ctx)
	if err != nil {
		logger.Warnf("[platform-inference] 周期刷新平台 LLM provider 失败: %v", err)
	} else if dispatcher := llm.GetGlobalDispatcher(); dispatcher != nil && n >= 0 {
		if loadErr := dispatcher.LoadProvidersFromDB(); loadErr != nil {
			logger.Warnf("[platform-inference] 周期刷新后重载 LLM provider 失败: %v", loadErr)
		}
	}
	if _, _, err := SyncPlatformInferenceCatalogs(ctx); err != nil {
		logger.Warnf("[platform-inference] 周期刷新平台推理目录失败: %v", err)
	}
}
