package app

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"sort"
	"strconv"
	"strings"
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
	database       *gorm.DB
	tenantIDs      []uint
	extraction     *service.SupplyChainExtractionWorker
	match          *service.SupplyChainMatchWorker
	matchState     repository.SupplyChainMatchTaskStateRepository
	projection     repository.SupplyChainProjectionRepository
	outbox         *service.SupplyChainOutboxDispatcher
	runTenantCycle func(context.Context, uint)
	interval       time.Duration
	limit          int
	cancel         context.CancelFunc
	done           chan struct{}
}

type supplyChainWorkerRuntimeConfig struct {
	enabled   bool
	start     bool
	tenantIDs []uint
}

func supplyChainWorkerRuntimeConfigFromEnv() supplyChainWorkerRuntimeConfig {
	return supplyChainWorkerConfigFromValues(
		supplyChainExtractionWorkerEnvEnabled(os.Getenv("SUPPLY_CHAIN_EXTRACTION_ENABLED")),
		supplyChainWorkerEnvEnabled(os.Getenv("SUPPLY_CHAIN_MATCH_ENABLED")),
		supplyChainWorkerEnvEnabled(os.Getenv("SUPPLY_CHAIN_OUTBOX_ENABLED")),
		os.Getenv("SUPPLY_CHAIN_WORKER_TENANT_IDS"),
	)
}

func supplyChainWorkerConfigFromValues(extractionEnabled, matchEnabled, outboxEnabled bool, tenantIDsValue string) supplyChainWorkerRuntimeConfig {
	config := supplyChainWorkerRuntimeConfig{enabled: extractionEnabled || matchEnabled || outboxEnabled}
	if !config.enabled {
		return config
	}
	tenantIDs, err := parseSupplyChainWorkerTenantIDs(tenantIDsValue)
	if err != nil {
		return config
	}
	config.tenantIDs = tenantIDs
	config.start = true
	return config
}

func InitSupplyChainWorkerRuntime(database *gorm.DB) *SupplyChainWorkerRuntime {
	if database == nil {
		return nil
	}
	workerConfig := supplyChainWorkerRuntimeConfigFromEnv()
	if !workerConfig.start {
		if workerConfig.enabled {
			logger.Warnf("[SupplyChain] worker runtime disabled: tenant allowlist missing or invalid")
		}
		return nil
	}
	taskRepository := repository.NewSupplyChainTaskWorkerRepositoryWithDB(database)
	extraction := service.NewProductionSupplyChainExtractionWorker(service.SupplyChainExtractionWorkerDependencies{
		TaskRepository:   taskRepository,
		SourceAuthorizer: repository.NewSupplyChainExtractionSourceStoreWithDB(database),
		DraftWriter:      repository.NewSupplyChainDraftRepositoryWithDB(database),
	})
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
	liveVerifier := repository.NewSupplyChainNotificationLiveVerifierWithDB(database)
	runtime := &SupplyChainWorkerRuntime{
		database: database, extraction: extraction,
		tenantIDs:  workerConfig.tenantIDs,
		interval:   time.Duration(supplyChainWorkerEnvInt("SUPPLY_CHAIN_WORKER_INTERVAL_SECONDS", 5, 1, 3600)) * time.Second,
		limit:      supplyChainWorkerEnvInt("SUPPLY_CHAIN_WORKER_BATCH_SIZE", 50, 1, 500),
		projection: repository.NewSupplyChainProjectionRepositoryWithDB(database),
	}
	if matchEnabled {
		scopeReader := repository.NewSupplyChainPersistedScopeReaderWithDB(database)
		runtime.matchState = repository.NewSupplyChainMatchTaskStateRepositoryWithDB(database)
		runtime.match = service.NewSupplyChainMatchWorker(service.SupplyChainMatchWorkerConfig{
			Enabled:                      true,
			Store:                        matchRepository,
			ItemTriggers:                 matchRepository,
			Recall:                       matchRepository,
			ScopeVerifier:                service.NewSupplyChainPersistedMatchScopeVerifier(scopeReader, time.Now),
			AccessAuthorizer:             service.NewSupplyChainProductionMatchAccessAuthorizer(matchRepository, scopeReader, sourceStore, time.Now),
			PublicationRepository:        repository.NewSupplyChainNotificationPublicationRepositoryWithDB(database),
			PublicationContextRepository: repository.NewSupplyChainNotificationAccountContextRepositoryWithDB(database),
			VisibilityAuthorizer:         visibilityAuthorizer,
			LiveVerifier:                 liveVerifier,
			Reranker:                     service.NewSupplyChainMatchLLMReranker(),
			MatchingModelResolver:        taskRepository,
			MatchingPromptResolver:       taskRepository,
			Now:                          time.Now,
		})
	}
	if outboxEnabled {
		runtime.outbox = service.NewSupplyChainOutboxDispatcher(service.SupplyChainOutboxDispatcherConfig{
			Enabled:              true,
			Store:                repository.NewSupplyChainOutboxDispatchRepositoryWithDB(database),
			Sender:               service.NewSupplyChainConfiguredChannelSender(supplyChainOutboxSenderConfigFromEnv(database)),
			VisibilityAuthorizer: visibilityAuthorizer,
			LiveVerifier:         liveVerifier,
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
	if runtime == nil || ctx == nil || ctx.Err() != nil {
		return
	}
	runTenantCycle := runtime.runTenantCycle
	if runTenantCycle == nil {
		if runtime.database == nil {
			return
		}
		runTenantCycle = runtime.runTenant
	}
	forEachSupplyChainWorkerTenant(ctx, runtime.tenantIDs, runTenantCycle)
}

func forEachSupplyChainWorkerTenant(ctx context.Context, tenantIDs []uint, runTenant func(context.Context, uint)) {
	if ctx == nil || runTenant == nil {
		return
	}
	for _, tenantID := range tenantIDs {
		if tenantID == 0 || ctx.Err() != nil {
			continue
		}
		runTenant(tenant.WithTenantID(ctx, tenantID), tenantID)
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
	if runtime.projection != nil {
		report, err := runtime.projection.ProcessPendingSupplyChainProjectionEvents(tenantCtx, tenantID, time.Now().UTC(), runtime.limit)
		if err != nil && tenantCtx.Err() == nil {
			logger.Warnf("[SupplyChain] projection worker failed tenant=%d: %v", tenantID, err)
		} else if report.Processed > 0 {
			logger.Infof("[SupplyChain] projection tenant=%d processed=%d succeeded=%d retried=%d failed=%d", tenantID, report.Processed, report.Succeeded, report.Retried, report.Failed)
		}
	}
	if runtime.match != nil && runtime.matchState != nil {
		candidateIDs := append([]string(nil), completed...)
		if due, err := runtime.matchState.ListDueSupplyChainMatchTaskIDs(tenantCtx, tenantID, runtime.limit); err != nil {
			if tenantCtx.Err() == nil {
				logger.Warnf("[SupplyChain] list due match tasks failed tenant=%d: %v", tenantID, err)
			}
		} else {
			candidateIDs = append(candidateIDs, due...)
		}
		seen := make(map[string]struct{}, len(candidateIDs))
		for _, taskID := range candidateIDs {
			if tenantCtx.Err() != nil {
				return
			}
			if taskID == "" {
				continue
			}
			if _, exists := seen[taskID]; exists {
				continue
			}
			seen[taskID] = struct{}{}
			result, err := runtime.match.RunTaskMatch(tenantCtx, tenantID, taskID)
			status, failureCode := supplyChainMatchTaskStateOutcome(result, err)
			if err != nil && tenantCtx.Err() == nil {
				logger.Warnf("[SupplyChain] match worker failed tenant=%d task=%s: %v", tenantID, taskID, err)
			}
			if recordErr := runtime.matchState.RecordSupplyChainMatchTaskState(tenantCtx, tenantID, taskID, status, failureCode); recordErr != nil && tenantCtx.Err() == nil {
				logger.Warnf("[SupplyChain] record match state failed tenant=%d task=%s: %v", tenantID, taskID, recordErr)
			}
		}
	}
	if runtime.match != nil {
		results, err := runtime.match.RunDueItemMatches(tenantCtx, tenantID, runtime.limit)
		if err != nil && tenantCtx.Err() == nil {
			logger.Warnf("[SupplyChain] item match trigger worker failed tenant=%d: %v", tenantID, err)
		} else if len(results) > 0 {
			completed := 0
			retryable := 0
			for _, result := range results {
				if result == nil {
					continue
				}
				if result.TriggerStatus == model.SupplyChainMatchItemTriggerStatusCompleted {
					completed++
				} else if result.TriggerStatus == model.SupplyChainMatchItemTriggerStatusRetryable || result.TriggerStatus == model.SupplyChainMatchItemTriggerStatusExhausted {
					retryable++
				}
			}
			logger.Infof("[SupplyChain] item match triggers tenant=%d processed=%d completed=%d retryable=%d", tenantID, len(results), completed, retryable)
		}
	}
	if runtime.outbox != nil {
		report, err := runtime.outbox.RunOnce(tenantCtx, tenantID)
		if err != nil && tenantCtx.Err() == nil {
			logger.Warnf("[SupplyChain] outbox dispatcher failed tenant=%d: %v", tenantID, err)
		}
		if report.Sent > 0 || report.Delivered > 0 || report.Unknown > 0 || report.Denied > 0 || report.Failed > 0 || report.Recovered > 0 {
			logger.Infof("[SupplyChain] outbox tenant=%d listed=%d sent=%d delivered=%d failed=%d unknown=%d denied=%d blocked=%d recovered=%d", tenantID, report.Listed, report.Sent, report.Delivered, report.Failed, report.Unknown, report.Denied, report.Blocked, report.Recovered)
		}
	}
}

func supplyChainMatchTaskStateOutcome(result *service.SupplyChainMatchWorkerResult, err error) (string, string) {
	if err != nil {
		return model.SupplyChainMatchTaskStateRetryable, "match_worker_error"
	}
	if result == nil {
		return model.SupplyChainMatchTaskStateRetryable, "match_missing_result"
	}
	if result.Status == service.SupplyChainMatchRunStatusTechnicalFailure {
		code := strings.TrimSpace(result.FailureCode)
		if code == "" {
			code = "technical_failure"
		}
		return model.SupplyChainMatchTaskStateRetryable, code
	}
	if len(result.Failures) > 0 {
		code := strings.TrimSpace(result.Failures[0].FailureCode)
		if code == "" {
			code = "publication_failed"
		}
		return model.SupplyChainMatchTaskStateRetryable, code
	}
	switch result.Status {
	case service.SupplyChainMatchRunStatusMatched, service.SupplyChainMatchRunStatusNoMatch,
		service.SupplyChainMatchRunStatusPendingConfirmation, service.SupplyChainMatchRunStatusInsufficientInformation:
		return model.SupplyChainMatchTaskStateCompleted, ""
	default:
		code := strings.TrimSpace(result.FailureCode)
		if code == "" {
			code = "match_not_completed"
		}
		return model.SupplyChainMatchTaskStateRetryable, code
	}
}

func supplyChainWorkerEnvEnabled(value string) bool {
	trimmed := strings.TrimSpace(strings.ToLower(value))
	return trimmed == "true" || trimmed == "1" || trimmed == "yes" || trimmed == "on"
}

func supplyChainExtractionWorkerEnvEnabled(value string) bool {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "1", "true", "on", "yes", "enabled":
		return true
	default:
		return false
	}
}

func parseSupplyChainWorkerTenantIDs(value string) ([]uint, error) {
	if value == "" {
		return nil, errors.New("tenant allowlist is empty")
	}
	unique := make(map[uint]struct{})
	for _, token := range strings.Split(value, ",") {
		if token == "" {
			return nil, errors.New("tenant allowlist contains an empty entry")
		}
		parsed, err := strconv.ParseUint(token, 10, 32)
		if err != nil || parsed == 0 {
			return nil, errors.New("tenant allowlist contains an invalid identifier")
		}
		unique[uint(parsed)] = struct{}{}
	}
	tenantIDs := make([]uint, 0, len(unique))
	for tenantID := range unique {
		tenantIDs = append(tenantIDs, tenantID)
	}
	sort.Slice(tenantIDs, func(left, right int) bool {
		return tenantIDs[left] < tenantIDs[right]
	})
	return tenantIDs, nil
}

func supplyChainOutboxSenderConfigFromEnv(database *gorm.DB) service.SupplyChainConfiguredChannelSenderConfig {
	if !supplyChainWorkerEnvEnabled(os.Getenv("SUPPLY_CHAIN_OUTBOX_SEND_ENABLED")) {
		return service.SupplyChainConfiguredChannelSenderConfig{}
	}
	channels := make(map[service.SupplyChainNotificationTemplateChannel]bool)
	for _, token := range strings.Split(os.Getenv("SUPPLY_CHAIN_OUTBOX_CHANNELS"), ",") {
		channel := service.SupplyChainNotificationTemplateChannel(strings.TrimSpace(strings.ToLower(token)))
		switch channel {
		case service.SupplyChainNotificationChannelInApp, service.SupplyChainNotificationChannelWeCom, service.SupplyChainNotificationChannelFeishu, service.SupplyChainNotificationChannelTelegram:
			channels[channel] = true
		}
	}
	if len(channels) == 0 {
		return service.SupplyChainConfiguredChannelSenderConfig{}
	}
	employeeNotify := repository.NewEmployeeNotifyRepositoryWithDB(database)
	weComAccounts := repository.NewWeComAccountRepository()
	weComAccounts.SetDB(context.Background(), database)
	feishuAccounts := repository.NewFeishuAccountRepositoryWithDB(database)
	telegramAccounts := repository.NewTelegramAccountRepositoryWithDB(database)
	feishuMessages := repository.NewFeishuMessageRepositoryWithDB(database)
	feishuIntegration := service.NewFeishuIntegrationService(feishuAccounts, feishuMessages)
	telegramIntegration := service.NewTelegramIntegrationService(telegramAccounts)
	weComService := service.NewWeComService()
	return service.SupplyChainConfiguredChannelSenderConfig{
		Enabled:  true,
		Channels: channels,
		Transport: service.NewSupplyChainProductionChannelTransport(service.SupplyChainProductionChannelTransportDependencies{
			PreferenceFor:   employeeNotify.GetPreference,
			TenantSenderFor: employeeNotify.GetTenantSender,
			WeComFor:        weComAccounts.GetByID,
			FeishuFor:       feishuAccounts.GetByID,
			TelegramFor:     telegramAccounts.GetByID,
			SendInApp: func(ctx context.Context, request service.SupplyChainOutboxSendRequest) error {
				metadata, err := json.Marshal(struct {
					SchemaVersion  string `json:"schema_version"`
					DeliveryID     uint64 `json:"delivery_id"`
					EventID        string `json:"event_id"`
					NotificationID string `json:"notification_id"`
					PairID         string `json:"pair_id"`
					RecipientID    uint64 `json:"recipient_id"`
				}{
					SchemaVersion: "hivemtk.supply_chain.v1", DeliveryID: request.DeliveryID,
					EventID: request.EventID, NotificationID: request.NotificationID,
					PairID: request.PairID, RecipientID: request.RecipientID,
				})
				if err != nil {
					return err
				}
				if !service.NotifyBusiness(ctx, &model.Notification{
					TenantID: request.TenantID, UserID: request.EmployeeUserID,
					Type: model.NotificationTypeSupplyChainLead, Title: request.Title, Content: request.Body,
					Link: request.DetailLink, Source: model.NotificationSourceLocal,
					Level: model.NotificationLevelInfo, Metadata: string(metadata),
				}) {
					return errors.New("in-app notification notifier unavailable")
				}
				return nil
			},
			SendWeCom: func(ctx context.Context, account *model.WeComAccount, identity, content string) error {
				_, err := weComService.SendAppMessage(ctx, account, &service.WeComSendMessageRequest{ToUser: identity, MsgType: "text", Content: content})
				return err
			},
			SendFeishu: func(ctx context.Context, account *model.FeishuAccount, identity, content string) error {
				receiveType := "open_id"
				if strings.HasPrefix(identity, "oc_") {
					receiveType = "chat_id"
				}
				return feishuIntegration.SendMessage(ctx, account.ID, identity, content, receiveType, "")
			},
			SendTelegram: func(ctx context.Context, account *model.TelegramAccount, identity, content string) error {
				chatID, err := strconv.ParseInt(strings.TrimSpace(identity), 10, 64)
				if err != nil || chatID == 0 {
					return errors.New("invalid telegram recipient identity")
				}
				return telegramIntegration.SendMessage(ctx, account.ID, chatID, content)
			},
		}),
	}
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
