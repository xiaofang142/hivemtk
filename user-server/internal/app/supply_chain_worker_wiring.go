package app

import (
	"context"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/utils"
	"hivemtk-user/internal/pkg/utils/logger"
	"hivemtk-user/internal/repository"
	"hivemtk-user/internal/service"

	"gorm.io/gorm"
)

type SupplyChainWorkerRuntime struct {
	database   *gorm.DB
	extraction *service.SupplyChainExtractionWorker
	match      *service.SupplyChainMatchWorker
	outbox     *service.SupplyChainOutboxDispatcher
	interval   time.Duration
	limit      int
	cancel     context.CancelFunc
	done       chan struct{}
	mu         sync.Mutex
	matched    map[uint]map[string]struct{}
}

func InitSupplyChainWorkerRuntime(database *gorm.DB) *SupplyChainWorkerRuntime {
	if database == nil {
		return nil
	}
	extraction := service.NewProductionSupplyChainExtractionWorker(database)
	matchEnabled := supplyChainWorkerEnvEnabled(os.Getenv("SUPPLY_CHAIN_MATCH_ENABLED"))
	outboxEnabled := supplyChainWorkerEnvEnabled(os.Getenv("SUPPLY_CHAIN_OUTBOX_ENABLED"))
	if !extraction.Enabled() && !matchEnabled && !outboxEnabled {
		return nil
	}
	permission := service.NewCustomerPermissionService()
	sourceStore := repository.NewSupplyChainQuerySourceStoreWithDB(database)
	sourcePermissions := service.NewSupplyChainQuerySourcePermissionResolver(permission, sourceStore)
	matchRepository := repository.NewSupplyChainMatchRunRepositoryWithDB(database)
	visibilityAuthorizer := service.NewSupplyChainProductionNotificationVisibilityAuthorizer(permission, sourcePermissions, matchRepository, time.Now)
	runtime := &SupplyChainWorkerRuntime{
		database: database, extraction: extraction,
		interval: time.Duration(supplyChainWorkerEnvInt("SUPPLY_CHAIN_WORKER_INTERVAL_SECONDS", 5, 1, 3600)) * time.Second,
		limit:    supplyChainWorkerEnvInt("SUPPLY_CHAIN_WORKER_BATCH_SIZE", 50, 1, 500),
		matched:  make(map[uint]map[string]struct{}),
	}
	if matchEnabled {
		scopeReader := repository.NewSupplyChainPersistedScopeReaderWithDB(database)
		runtime.match = service.NewSupplyChainMatchWorker(service.SupplyChainMatchWorkerConfig{
			Enabled:                      true,
			Store:                        matchRepository,
			Recall:                       matchRepository,
			ScopeVerifier:                service.NewSupplyChainPersistedMatchScopeVerifier(scopeReader, time.Now),
			AccessAuthorizer:             service.NewSupplyChainProductionMatchAccessAuthorizer(matchRepository, scopeReader, sourceStore, time.Now),
			PublicationRepository:        repository.NewSupplyChainNotificationPublicationRepositoryWithDB(database),
			PublicationContextRepository: repository.NewSupplyChainNotificationAccountContextRepositoryWithDB(database),
			VisibilityAuthorizer:         visibilityAuthorizer,
			Now:                          time.Now,
		})
	}
	if outboxEnabled {
		runtime.outbox = service.NewSupplyChainOutboxDispatcher(service.SupplyChainOutboxDispatcherConfig{
			Enabled:              true,
			Store:                repository.NewSupplyChainOutboxDispatchRepositoryWithDB(database),
			Sender:               service.NewSupplyChainConfiguredChannelSender(service.SupplyChainConfiguredChannelSenderConfig{}),
			VisibilityAuthorizer: visibilityAuthorizer,
			Now:                  time.Now,
			BatchSize:            runtime.limit,
		})
	}
	runtime.start()
	logger.Infof("[SupplyChain] worker runtime started extraction=%t match=%t outbox=%t", runtime.extraction.Enabled(), runtime.match != nil, runtime.outbox != nil)
	return runtime
}

func StopSupplyChainWorkerRuntime(runtime *SupplyChainWorkerRuntime) {
	if runtime == nil || runtime.cancel == nil || runtime.done == nil {
		return
	}
	runtime.cancel()
	timer := time.NewTimer(10 * time.Second)
	defer timer.Stop()
	select {
	case <-runtime.done:
	case <-timer.C:
		logger.Warnf("[SupplyChain] worker runtime stop timeout")
	}
}

func (runtime *SupplyChainWorkerRuntime) start() {
	ctx, cancel := context.WithCancel(context.Background())
	runtime.cancel = cancel
	runtime.done = make(chan struct{})
	utils.SafeGo(ctx, "supply_chain.workers.loop", func(loopCtx context.Context) {
		defer close(runtime.done)
		ticker := time.NewTicker(runtime.interval)
		defer ticker.Stop()
		runtime.runOnce(loopCtx)
		for {
			select {
			case <-loopCtx.Done():
				return
			case <-ticker.C:
				runtime.runOnce(loopCtx)
			}
		}
	})
}

func (runtime *SupplyChainWorkerRuntime) runOnce(ctx context.Context) {
	if runtime == nil || runtime.database == nil || ctx == nil || ctx.Err() != nil {
		return
	}
	var tenantIDs []uint
	scanCtx := tenant.WithSystemScope(ctx)
	if err := runtime.database.WithContext(scanCtx).Model(&model.SupplyChainTask{}).
		Distinct("tenant_id").Order("tenant_id ASC").Pluck("tenant_id", &tenantIDs).Error; err != nil {
		if ctx.Err() == nil {
			logger.Warnf("[SupplyChain] list worker tenants failed: %v", err)
		}
		return
	}
	for _, tenantID := range tenantIDs {
		if tenantID == 0 || ctx.Err() != nil {
			continue
		}
		runtime.runTenant(ctx, tenantID)
	}
}

func (runtime *SupplyChainWorkerRuntime) runTenant(ctx context.Context, tenantID uint) {
	tenantCtx := tenant.WithTenantID(ctx, tenantID)
	completed := make([]string, 0)
	if runtime.extraction != nil && runtime.extraction.Enabled() {
		results, err := runtime.extraction.RunSupplyChainExtractionWorkerOnce(tenantCtx, tenantID, runtime.limit)
		if err != nil && tenantCtx.Err() == nil {
			logger.Warnf("[SupplyChain] extraction worker failed tenant=%d: %v", tenantID, err)
		}
		for _, result := range results {
			if result != nil && result.Status == model.SupplyChainStatusComplete && result.TaskID != "" {
				completed = append(completed, result.TaskID)
			}
		}
	}
	if runtime.match != nil {
		var stored []string
		if err := runtime.database.WithContext(tenantCtx).Model(&model.SupplyChainTask{}).
			Where("tenant_id = ? AND status = ?", tenantID, model.SupplyChainStatusComplete).
			Order("updated_at ASC").Order("id ASC").Limit(runtime.limit).Pluck("id", &stored).Error; err != nil {
			if tenantCtx.Err() == nil {
				logger.Warnf("[SupplyChain] list completed tasks failed tenant=%d: %v", tenantID, err)
			}
		}
		candidateIDs := append(completed, stored...)
		for _, taskID := range candidateIDs {
			if tenantCtx.Err() != nil {
				return
			}
			if runtime.matchProcessed(tenantID, taskID) {
				continue
			}
			result, err := runtime.match.RunTaskMatch(tenantCtx, tenantID, taskID)
			if err != nil {
				if tenantCtx.Err() == nil {
					logger.Warnf("[SupplyChain] match worker failed tenant=%d task=%s: %v", tenantID, taskID, err)
				}
				continue
			}
			if result != nil && result.Status != service.SupplyChainMatchRunStatusTechnicalFailure {
				runtime.markMatchProcessed(tenantID, taskID)
			}
		}
	}
	if runtime.outbox != nil {
		report, err := runtime.outbox.RunOnce(tenantCtx, tenantID)
		if err != nil && tenantCtx.Err() == nil {
			logger.Warnf("[SupplyChain] outbox dispatcher failed tenant=%d: %v", tenantID, err)
		}
		if report.Sent > 0 || report.Delivered > 0 || report.Unknown > 0 || report.Denied > 0 || report.Failed > 0 {
			logger.Infof("[SupplyChain] outbox tenant=%d listed=%d sent=%d delivered=%d failed=%d unknown=%d denied=%d blocked=%d", tenantID, report.Listed, report.Sent, report.Delivered, report.Failed, report.Unknown, report.Denied, report.Blocked)
		}
	}
}

func (runtime *SupplyChainWorkerRuntime) matchProcessed(tenantID uint, taskID string) bool {
	runtime.mu.Lock()
	defer runtime.mu.Unlock()
	tasks, ok := runtime.matched[tenantID]
	if !ok {
		return false
	}
	_, exists := tasks[taskID]
	return exists
}

func (runtime *SupplyChainWorkerRuntime) markMatchProcessed(tenantID uint, taskID string) {
	runtime.mu.Lock()
	defer runtime.mu.Unlock()
	tasks, ok := runtime.matched[tenantID]
	if !ok {
		tasks = make(map[string]struct{})
		runtime.matched[tenantID] = tasks
	}
	tasks[taskID] = struct{}{}
}

func supplyChainWorkerEnvEnabled(value string) bool {
	trimmed := strings.TrimSpace(strings.ToLower(value))
	return trimmed == "true" || trimmed == "1" || trimmed == "yes" || trimmed == "on"
}

func supplyChainWorkerEnvInt(name string, fallback, minimum, maximum int) int {
	value := strings.TrimSpace(os.Getenv(name))
	if value == "" {
		return fallback
	}
	parsed, err := strconv.Atoi(value)
	if err != nil || parsed < minimum || parsed > maximum {
		return fallback
	}
	return parsed
}
