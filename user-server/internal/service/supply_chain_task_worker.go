package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"hivemtk-user/internal/aiagent/llm"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/utils/logger"
	"hivemtk-user/internal/repository"
)

var (
	ErrSupplyChainExtractionWorkerDisabled    = errors.New("supply-chain extraction worker disabled")
	ErrSupplyChainExtractionWorkerUnavailable = errors.New("supply-chain extraction worker unavailable")
	ErrSupplyChainExtractionLeaseLost         = errors.New("supply-chain extraction task lease lost")
)

const (
	SupplyChainExtractionFailureAuthorizationRevoked = "authorization_revoked"
	SupplyChainExtractionFailureSourceUnavailable    = "source_unavailable"
	SupplyChainExtractionFailureSourceLoadFailed     = "source_load_failed"
	SupplyChainExtractionFailureModelUnavailable     = "model_unavailable"
	SupplyChainExtractionFailureModelTimeout         = "model_timeout"
	SupplyChainExtractionFailureModelOutputInvalid   = "model_output_invalid"
	SupplyChainExtractionFailureEvidenceInvalid      = "evidence_invalid"
	SupplyChainExtractionFailureModelVersionMissing  = "model_version_missing"
	SupplyChainExtractionFailurePersistenceFailed    = "persistence_failed"
	SupplyChainExtractionFailurePersistenceDenied    = "persistence_denied"
	SupplyChainExtractionFailureContextUnavailable   = "context_unavailable"
	SupplyChainExtractionWorkerStatusSkipped         = "skipped"
	SupplyChainExtractionWorkerStatusLeaseLost       = "lease_lost"
	SupplyChainExtractionContractStatusPending       = "pending"
	SupplyChainExtractionContractStatusRunning       = "running"
	SupplyChainExtractionContractStatusSucceeded     = "succeeded"
	SupplyChainExtractionContractStatusRetryableFail = "retryable_failed"
	SupplyChainExtractionContractStatusFailed        = "failed"
	SupplyChainExtractionContractStatusCancelled     = "cancelled"
)

type SupplyChainExtractionWorkerConfig struct {
	Enabled                bool
	ModelVersion           string
	LeaseDuration          time.Duration
	ModelTimeout           time.Duration
	MaxAttempts            uint
	ContextCharacterBudget int
	Now                    func() time.Time
}

type SupplyChainExtractionWorkerDependencies struct {
	TaskRepository   repository.SupplyChainTaskWorkerRepository
	SourceAuthorizer SupplyChainDraftSourceAuthorizer
	DraftWriter      SupplyChainDraftWriter
	Model            SupplyChainExtractionModel
	Config           SupplyChainExtractionWorkerConfig
}

type SupplyChainExtractionWorker struct {
	taskRepository         repository.SupplyChainTaskWorkerRepository
	sourceAuthorizer       SupplyChainDraftSourceAuthorizer
	draftWriter            SupplyChainDraftWriter
	model                  SupplyChainExtractionModel
	enabled                bool
	modelVersion           string
	leaseDuration          time.Duration
	modelTimeout           time.Duration
	maxAttempts            uint
	contextCharacterBudget int
	now                    func() time.Time
}

type SupplyChainExtractionWorkerResult struct {
	TaskID              string
	Status              string
	FailureCode         string
	Attempts            uint
	ModelVersion        string
	Provider            string
	ActualModel         string
	RequestedModel      string
	ModelFallbackReason string
	ItemIDs             []string
	ItemCount           int
	ReusedExtraction    bool
	Retryable           bool
	ContractStatus      string
}

type supplyChainExtractionResultPayload struct {
	Buyers  []SupplyChainExtractionModelItem `json:"buyers"`
	Sellers []SupplyChainExtractionModelItem `json:"sellers"`
}

type supplyChainExtractionStructuredResultPayload struct {
	Buyers  *[]SupplyChainExtractionModelItem `json:"buyers"`
	Sellers *[]SupplyChainExtractionModelItem `json:"sellers"`
}

func NewSupplyChainExtractionWorker(dependencies SupplyChainExtractionWorkerDependencies) *SupplyChainExtractionWorker {
	config := dependencies.Config
	if config.LeaseDuration <= 0 {
		config.LeaseDuration = 5 * time.Minute
	}
	if config.ModelTimeout <= 0 {
		config.ModelTimeout = 120 * time.Second
	}
	if config.ModelTimeout >= config.LeaseDuration {
		config.LeaseDuration = config.ModelTimeout + time.Minute
	}
	if config.MaxAttempts == 0 {
		config.MaxAttempts = 3
	}
	if config.ContextCharacterBudget <= 0 {
		config.ContextCharacterBudget = 12000
	}
	if config.Now == nil {
		config.Now = time.Now
	}
	enabled := config.Enabled && dependencies.TaskRepository != nil && dependencies.SourceAuthorizer != nil &&
		dependencies.DraftWriter != nil && dependencies.Model != nil
	return &SupplyChainExtractionWorker{
		taskRepository:         dependencies.TaskRepository,
		sourceAuthorizer:       dependencies.SourceAuthorizer,
		draftWriter:            dependencies.DraftWriter,
		model:                  dependencies.Model,
		enabled:                enabled,
		modelVersion:           strings.TrimSpace(config.ModelVersion),
		leaseDuration:          config.LeaseDuration,
		modelTimeout:           config.ModelTimeout,
		maxAttempts:            config.MaxAttempts,
		contextCharacterBudget: config.ContextCharacterBudget,
		now:                    config.Now,
	}
}

func SupplyChainExtractionWorkerConfigFromEnv() SupplyChainExtractionWorkerConfig {
	return SupplyChainExtractionWorkerConfig{
		Enabled:                supplyChainExtractionEnvEnabled(os.Getenv("SUPPLY_CHAIN_EXTRACTION_ENABLED")),
		ModelVersion:           strings.TrimSpace(os.Getenv("SUPPLY_CHAIN_EXTRACTION_MODEL_VERSION")),
		LeaseDuration:          time.Duration(supplyChainExtractionEnvInt("SUPPLY_CHAIN_EXTRACTION_LEASE_SECONDS", 300, 1, 3600)) * time.Second,
		ModelTimeout:           time.Duration(supplyChainExtractionEnvInt("SUPPLY_CHAIN_EXTRACTION_TIMEOUT_MS", 120000, 100, 600000)) * time.Millisecond,
		MaxAttempts:            uint(supplyChainExtractionEnvInt("SUPPLY_CHAIN_EXTRACTION_MAX_ATTEMPTS", 3, 1, 20)),
		ContextCharacterBudget: supplyChainExtractionEnvInt("SUPPLY_CHAIN_EXTRACTION_CONTEXT_CHARS", 12000, 256, 1000000),
	}
}

func NewProductionSupplyChainExtractionWorker(dependencies SupplyChainExtractionWorkerDependencies) *SupplyChainExtractionWorker {
	config := SupplyChainExtractionWorkerConfigFromEnv()
	modelVersion := strings.TrimSpace(config.ModelVersion)
	if !config.Enabled || modelVersion == "" || dependencies.TaskRepository == nil || dependencies.SourceAuthorizer == nil || dependencies.DraftWriter == nil {
		return NewSupplyChainExtractionWorker(SupplyChainExtractionWorkerDependencies{Config: SupplyChainExtractionWorkerConfig{Enabled: false}})
	}
	dispatcher := llm.GetGlobalDispatcher()
	if dependencies.Model == nil && (dispatcher == nil || len(dispatcher.GetEnabledProviderNames()) == 0) {
		return NewSupplyChainExtractionWorker(SupplyChainExtractionWorkerDependencies{Config: SupplyChainExtractionWorkerConfig{Enabled: false}})
	}
	if dependencies.Model == nil {
		dependencies.Model = NewSupplyChainExtractionLLMModel(modelVersion, strings.TrimSpace(os.Getenv("SUPPLY_CHAIN_EXTRACTION_MODEL")), dispatcher)
	}
	dependencies.Config = config
	return NewSupplyChainExtractionWorker(dependencies)
}

func RunSupplyChainExtractionTaskOnce(ctx context.Context, worker *SupplyChainExtractionWorker, tenantID uint, taskID string) (*SupplyChainExtractionWorkerResult, error) {
	if worker == nil {
		return nil, ErrSupplyChainExtractionWorkerDisabled
	}
	return worker.RunSupplyChainExtractionTaskOnce(ctx, tenantID, taskID)
}

func (worker *SupplyChainExtractionWorker) Enabled() bool {
	return worker.ready()
}

func (worker *SupplyChainExtractionWorker) ready() bool {
	return worker != nil && worker.enabled && worker.taskRepository != nil && worker.sourceAuthorizer != nil && worker.draftWriter != nil && worker.model != nil
}

func (worker *SupplyChainExtractionWorker) currentTime() time.Time {
	if worker != nil && worker.now != nil {
		return worker.now()
	}
	return time.Now()
}

func supplyChainExtractionWorkerTenantValid(ctx context.Context, tenantID uint) bool {
	if ctx == nil || tenantID == 0 || tenant.IsSystemScope(ctx) {
		return false
	}
	contextTenantID, ok := tenant.FromContext(ctx)
	return ok && contextTenantID != 0 && contextTenantID == tenantID
}

func (worker *SupplyChainExtractionWorker) RunSupplyChainExtractionTaskOnce(ctx context.Context, tenantID uint, taskID string) (*SupplyChainExtractionWorkerResult, error) {
	if !worker.ready() {
		return nil, ErrSupplyChainExtractionWorkerDisabled
	}
	taskID = strings.TrimSpace(taskID)
	if !supplyChainExtractionWorkerTenantValid(ctx, tenantID) || taskID == "" || len(taskID) > 64 {
		return nil, ErrSupplyChainExtractionWorkerUnavailable
	}
	now := worker.currentTime()
	task, err := worker.taskRepository.ClaimSupplyChainTask(ctx, tenantID, taskID, now, worker.leaseDuration)
	if err != nil {
		return nil, err
	}
	if task == nil {
		return &SupplyChainExtractionWorkerResult{TaskID: taskID, Status: SupplyChainExtractionWorkerStatusSkipped, ContractStatus: SupplyChainExtractionContractStatusRunning}, nil
	}
	if task.ID != taskID || task.TenantID != tenantID {
		return nil, ErrSupplyChainExtractionWorkerUnavailable
	}
	result := &SupplyChainExtractionWorkerResult{TaskID: task.ID, Status: task.Status, Attempts: task.Attempts}
	setSupplyChainExtractionContractStatus(result)
	if task.Status == "cancelled" {
		result.FailureCode = task.FailureCode
		return result, nil
	}
	if task.Status != model.SupplyChainStatusRunning || task.LeaseToken == "" || task.SystemMessageID == 0 ||
		strings.TrimSpace(task.ChannelAccountID) == "" || task.ChannelAccountID == "default" || task.AgentID == 0 ||
		task.ConfigurationVersion == 0 || strings.TrimSpace(task.AuthorizationID) == "" || task.AuthorizationVersion == 0 ||
		strings.TrimSpace(task.AccountGroupID) == "" || task.AccountGroupVersion == 0 {
		return worker.cancelClaimedTask(ctx, tenantID, task, result, SupplyChainExtractionFailureAuthorizationRevoked)
	}
	if err := worker.revalidateTaskLease(ctx, tenantID, task); err != nil {
		return worker.handleLeaseRevalidationFailure(ctx, tenantID, task, result, err)
	}
	source, failureCode, sourceErr := worker.authorizeTaskSource(ctx, tenantID, task)
	if failureCode == SupplyChainExtractionFailureSourceUnavailable {
		return worker.cancelClaimedTask(ctx, tenantID, task, result, failureCode)
	}
	if sourceErr != nil {
		return worker.failClaimedTask(ctx, tenantID, task, result, true, SupplyChainExtractionFailureSourceLoadFailed)
	}
	contextMessages, contextErr := worker.prepareSupplyChainExtractionContext(ctx, tenantID, task, source)
	if contextErr != nil {
		return worker.cancelClaimedTask(ctx, tenantID, task, result, SupplyChainExtractionFailureContextUnavailable)
	}
	if failureCode, sourceErr := worker.reauthorizeFrozenContext(ctx, tenantID, task, contextMessages); failureCode == SupplyChainExtractionFailureSourceUnavailable {
		return worker.cancelClaimedTask(ctx, tenantID, task, result, failureCode)
	} else if sourceErr != nil {
		return worker.failClaimedTask(ctx, tenantID, task, result, true, failureCode)
	}
	existingItems := worker.loadExistingSemanticItems(ctx, tenantID, source)
	snapshot, err := worker.taskRepository.LoadSupplyChainExtractionResult(ctx, tenantID, taskID)
	if err != nil {
		return worker.failClaimedTask(ctx, tenantID, task, result, true, SupplyChainExtractionFailurePersistenceFailed)
	}
	var drafts []SupplyChainNormalizedDraft
	if snapshot != nil {
		modelVersion := strings.TrimSpace(snapshot.ModelVersion)
		if !supplyChainExtractionModelVersionValid(modelVersion) {
			return worker.failClaimedTask(ctx, tenantID, task, result, false, SupplyChainExtractionFailureModelVersionMissing)
		}
		payload, decodeErr := decodeSupplyChainExtractionResultPayload(snapshot.ResultJSON)
		if decodeErr != nil {
			return worker.failClaimedTask(ctx, tenantID, task, result, false, SupplyChainExtractionFailureModelOutputInvalid)
		}
		normalized, buildFailure := buildSupplyChainTaskDrafts(ctx, task, source, contextMessages, modelVersion, payload, existingItems)
		if buildFailure != "" {
			return worker.failClaimedTask(ctx, tenantID, task, result, false, buildFailure)
		}
		drafts = normalized
		result.ModelVersion = modelVersion
		result.Provider = strings.TrimSpace(snapshot.Provider)
		result.ActualModel = strings.TrimSpace(snapshot.ActualModel)
		result.RequestedModel = strings.TrimSpace(snapshot.RequestedModel)
		result.ModelFallbackReason = strings.TrimSpace(snapshot.ModelFallbackReason)
		result.ReusedExtraction = true
	} else {
		if failureCode, sourceErr := worker.reauthorizeFrozenContext(ctx, tenantID, task, contextMessages); failureCode == SupplyChainExtractionFailureSourceUnavailable {
			return worker.cancelClaimedTask(ctx, tenantID, task, result, failureCode)
		} else if sourceErr != nil {
			return worker.failClaimedTask(ctx, tenantID, task, result, true, failureCode)
		}
		output, modelErr := worker.callModel(ctx, task, contextMessages)
		if modelErr != nil {
			failureCode, retryable := classifySupplyChainExtractionModelFailure(modelErr)
			return worker.failClaimedTask(ctx, tenantID, task, result, retryable, failureCode)
		}
		modelVersion := strings.TrimSpace(output.ModelVersion)
		if modelVersion == "" {
			modelVersion = worker.modelVersion
		}
		if !supplyChainExtractionModelVersionValid(modelVersion) {
			return worker.failClaimedTask(ctx, tenantID, task, result, false, SupplyChainExtractionFailureModelVersionMissing)
		}
		payload := supplyChainExtractionResultPayload{Buyers: output.Buyers, Sellers: output.Sellers}
		if payload.Buyers == nil {
			payload.Buyers = []SupplyChainExtractionModelItem{}
		}
		if payload.Sellers == nil {
			payload.Sellers = []SupplyChainExtractionModelItem{}
		}
		normalized, buildFailure := buildSupplyChainTaskDrafts(ctx, task, source, contextMessages, modelVersion, payload, existingItems)
		if buildFailure != "" {
			return worker.failClaimedTask(ctx, tenantID, task, result, false, buildFailure)
		}
		if err := worker.revalidateTaskLease(ctx, tenantID, task); err != nil {
			return worker.handleLeaseRevalidationFailure(ctx, tenantID, task, result, err)
		}
		if failureCode, sourceErr := worker.reauthorizeFrozenContext(ctx, tenantID, task, contextMessages); failureCode == SupplyChainExtractionFailureSourceUnavailable {
			return worker.cancelClaimedTask(ctx, tenantID, task, result, failureCode)
		} else if sourceErr != nil {
			return worker.failClaimedTask(ctx, tenantID, task, result, true, failureCode)
		}
		encoded, marshalErr := json.Marshal(payload)
		if marshalErr != nil {
			return worker.failClaimedTask(ctx, tenantID, task, result, false, SupplyChainExtractionFailureModelOutputInvalid)
		}
		trace := model.SupplyChainExtractionTrace{
			Provider: output.Provider, ActualModel: output.ActualModel,
			RequestedModel: output.RequestedModel, ModelFallbackReason: output.ModelFallbackReason,
		}
		saved, saveErr := worker.taskRepository.SaveSupplyChainExtractionResult(ctx, tenantID, taskID, task.LeaseToken, modelVersion, string(encoded), trace, worker.currentTime())
		if saveErr != nil {
			if errors.Is(saveErr, repository.ErrSupplyChainTaskUnavailable) {
				return supplyChainExtractionLeaseLostResult(result, saveErr)
			}
			return worker.failClaimedTask(ctx, tenantID, task, result, true, SupplyChainExtractionFailurePersistenceFailed)
		}
		if saved == nil {
			return worker.failClaimedTask(ctx, tenantID, task, result, true, SupplyChainExtractionFailurePersistenceFailed)
		}
		if saved.ModelVersion != modelVersion || saved.ResultJSON != string(encoded) {
			savedVersion := strings.TrimSpace(saved.ModelVersion)
			if !supplyChainExtractionModelVersionValid(savedVersion) {
				return worker.failClaimedTask(ctx, tenantID, task, result, false, SupplyChainExtractionFailureModelVersionMissing)
			}
			savedPayload, decodeErr := decodeSupplyChainExtractionResultPayload(saved.ResultJSON)
			if decodeErr != nil {
				return worker.failClaimedTask(ctx, tenantID, task, result, false, SupplyChainExtractionFailureModelOutputInvalid)
			}
			reusedDrafts, reuseFailure := buildSupplyChainTaskDrafts(ctx, task, source, contextMessages, savedVersion, savedPayload, existingItems)
			if reuseFailure != "" {
				return worker.failClaimedTask(ctx, tenantID, task, result, false, reuseFailure)
			}
			modelVersion = savedVersion
			drafts = reusedDrafts
			result.ReusedExtraction = true
		} else {
			drafts = normalized
		}
		result.ModelVersion = modelVersion
		result.Provider = strings.TrimSpace(saved.Provider)
		result.ActualModel = strings.TrimSpace(saved.ActualModel)
		result.RequestedModel = strings.TrimSpace(saved.RequestedModel)
		result.ModelFallbackReason = strings.TrimSpace(saved.ModelFallbackReason)
	}
	if err := worker.revalidateTaskLease(ctx, tenantID, task); err != nil {
		return worker.handleLeaseRevalidationFailure(ctx, tenantID, task, result, err)
	}
	if failureCode, sourceErr := worker.reauthorizeFrozenContext(ctx, tenantID, task, contextMessages); failureCode == SupplyChainExtractionFailureSourceUnavailable {
		return worker.cancelClaimedTask(ctx, tenantID, task, result, failureCode)
	} else if sourceErr != nil {
		return worker.failClaimedTask(ctx, tenantID, task, result, true, SupplyChainExtractionFailureSourceLoadFailed)
	}
	guard := &supplyChainWorkerDraftGuard{
		worker: worker, ctx: ctx, tenantID: tenantID, taskID: task.ID, leaseToken: task.LeaseToken,
		task: task, contextMessages: contextMessages, baseAuthorizer: worker.sourceAuthorizer,
		state: &supplyChainWorkerDraftGuardState{},
	}
	persistence := NewSupplyChainDraftPersistenceService(guard, &supplyChainWorkerDraftWriterGuard{guard: guard, base: worker.draftWriter})
	result.ItemIDs = make([]string, 0, len(drafts))
	for _, draft := range drafts {
		draft.LeaseToken = task.LeaseToken
		draft.LeaseCheckedAt = worker.currentTime()
		draft.AgentID = task.AgentID
		draft.AgentVersion = task.AgentVersion
		draft.ConfigurationVersion = task.ConfigurationVersion
		draft.AuthorizationID = task.AuthorizationID
		draft.AuthorizationVersion = task.AuthorizationVersion
		draft.AccountGroupID = task.AccountGroupID
		draft.AccountGroupVersion = task.AccountGroupVersion
		item, persistErr := persistence.PersistNormalizedDraft(ctx, tenantID, draft)
		if persistErr != nil {
			if guard.state.leaseLost || errors.Is(persistErr, repository.ErrSupplyChainTaskUnavailable) {
				return supplyChainExtractionLeaseLostResult(result, persistErr)
			}
			if guard.state.authorizationRevoked || errors.Is(persistErr, repository.ErrSupplyChainTaskAuthorizationRevoked) {
				result.Status = "cancelled"
				result.FailureCode = SupplyChainExtractionFailureAuthorizationRevoked
				result.Retryable = false
				setSupplyChainExtractionContractStatus(result)
				return result, nil
			}
			if guard.state.sourceUnavailable {
				return worker.cancelClaimedTask(ctx, tenantID, task, result, SupplyChainExtractionFailureSourceUnavailable)
			}
			if guard.state.sourceLoadFailed {
				return worker.failClaimedTask(ctx, tenantID, task, result, true, SupplyChainExtractionFailureSourceLoadFailed)
			}
			if errors.Is(persistErr, ErrSupplyChainDraftPersistenceDenied) {
				return worker.failClaimedTask(ctx, tenantID, task, result, false, SupplyChainExtractionFailurePersistenceDenied)
			}
			return worker.failClaimedTask(ctx, tenantID, task, result, true, SupplyChainExtractionFailurePersistenceFailed)
		}
		if item == nil || item.ID == "" {
			return worker.failClaimedTask(ctx, tenantID, task, result, true, SupplyChainExtractionFailurePersistenceFailed)
		}
		result.ItemIDs = append(result.ItemIDs, item.ID)
		result.ItemCount = len(result.ItemIDs)
	}
	if err := worker.revalidateTaskLease(ctx, tenantID, task); err != nil {
		return worker.handleLeaseRevalidationFailure(ctx, tenantID, task, result, err)
	}
	if failureCode, sourceErr := worker.reauthorizeFrozenContext(ctx, tenantID, task, contextMessages); failureCode == SupplyChainExtractionFailureSourceUnavailable {
		return worker.cancelClaimedTask(ctx, tenantID, task, result, failureCode)
	} else if sourceErr != nil {
		return worker.failClaimedTask(ctx, tenantID, task, result, true, failureCode)
	}
	if err := worker.taskRepository.CompleteSupplyChainTask(ctx, tenantID, taskID, task.LeaseToken, worker.currentTime()); err != nil {
		if errors.Is(err, repository.ErrSupplyChainTaskUnavailable) {
			return supplyChainExtractionLeaseLostResult(result, err)
		}
		return result, err
	}
	result.Status = model.SupplyChainStatusComplete
	result.FailureCode = ""
	result.Retryable = false
	result.ItemCount = len(drafts)
	setSupplyChainExtractionContractStatus(result)
	return result, nil
}

func (worker *SupplyChainExtractionWorker) RunSupplyChainExtractionWorkerOnce(ctx context.Context, tenantID uint, limit int) ([]*SupplyChainExtractionWorkerResult, error) {
	if !worker.ready() {
		return nil, ErrSupplyChainExtractionWorkerDisabled
	}
	if !supplyChainExtractionWorkerTenantValid(ctx, tenantID) {
		return nil, ErrSupplyChainExtractionWorkerUnavailable
	}
	taskIDs, err := worker.taskRepository.ListDueSupplyChainTaskIDs(ctx, tenantID, worker.currentTime(), limit)
	if err != nil {
		return nil, err
	}
	results := make([]*SupplyChainExtractionWorkerResult, 0, len(taskIDs))
	var firstErr error
	for _, taskID := range taskIDs {
		result, runErr := worker.RunSupplyChainExtractionTaskOnce(ctx, tenantID, taskID)
		if result != nil {
			results = append(results, result)
		}
		if runErr != nil && firstErr == nil {
			firstErr = runErr
		}
	}
	return results, firstErr
}

func (worker *SupplyChainExtractionWorker) RunSupplyChainExtractionWorkerLoop(ctx context.Context, tenantID uint, interval time.Duration, limit int) error {
	if !worker.ready() {
		return ErrSupplyChainExtractionWorkerDisabled
	}
	if ctx == nil || !supplyChainExtractionWorkerTenantValid(ctx, tenantID) {
		return ErrSupplyChainExtractionWorkerUnavailable
	}
	if interval <= 0 {
		interval = time.Second
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		if _, err := worker.RunSupplyChainExtractionWorkerOnce(ctx, tenantID, limit); err != nil {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
		}
	}
}

func (worker *SupplyChainExtractionWorker) revalidateTaskLease(ctx context.Context, tenantID uint, task *model.SupplyChainTask) error {
	return worker.taskRepository.RevalidateSupplyChainTaskLease(ctx, tenantID, task.ID, task.LeaseToken, worker.currentTime())
}

func (worker *SupplyChainExtractionWorker) handleLeaseRevalidationFailure(ctx context.Context, tenantID uint, task *model.SupplyChainTask, result *SupplyChainExtractionWorkerResult, err error) (*SupplyChainExtractionWorkerResult, error) {
	if errors.Is(err, repository.ErrSupplyChainTaskAuthorizationRevoked) {
		result.Status = "cancelled"
		result.FailureCode = SupplyChainExtractionFailureAuthorizationRevoked
		result.Retryable = false
		setSupplyChainExtractionContractStatus(result)
		return result, nil
	}
	if errors.Is(err, repository.ErrSupplyChainTaskUnavailable) {
		return supplyChainExtractionLeaseLostResult(result, err)
	}
	return worker.failClaimedTask(ctx, tenantID, task, result, true, SupplyChainExtractionFailurePersistenceFailed)
}

func (worker *SupplyChainExtractionWorker) authorizeTaskSource(ctx context.Context, tenantID uint, task *model.SupplyChainTask) (*model.MessageHub, string, error) {
	source, err := worker.sourceAuthorizer.ReauthorizeSupplyChainSource(ctx, tenantID, task.ChannelAccountID, task.SystemMessageID)
	if err != nil {
		if errors.Is(err, repository.ErrSupplyChainExtractionSourceUnavailable) {
			return nil, SupplyChainExtractionFailureSourceUnavailable, nil
		}
		return nil, SupplyChainExtractionFailureSourceLoadFailed, err
	}
	if !supplyChainTaskWorkerSourceValid(source, tenantID, task) {
		return nil, SupplyChainExtractionFailureSourceUnavailable, nil
	}
	return source, "", nil
}

func (worker *SupplyChainExtractionWorker) reauthorizeFrozenContext(ctx context.Context, tenantID uint, task *model.SupplyChainTask, contextMessages []model.MessageHub) (string, error) {
	if worker == nil || worker.sourceAuthorizer == nil || task == nil || len(contextMessages) == 0 {
		return SupplyChainExtractionFailureSourceUnavailable, nil
	}
	for _, contextMessage := range contextMessages {
		if contextMessage.ID == 0 || contextMessage.TenantID != tenantID || strings.TrimSpace(contextMessage.AccountID) == "" {
			return SupplyChainExtractionFailureSourceUnavailable, nil
		}
		source, err := worker.sourceAuthorizer.ReauthorizeSupplyChainSource(ctx, tenantID, contextMessage.AccountID, uint64(contextMessage.ID))
		if err != nil {
			if errors.Is(err, repository.ErrSupplyChainExtractionSourceUnavailable) {
				return SupplyChainExtractionFailureSourceUnavailable, nil
			}
			return SupplyChainExtractionFailureSourceLoadFailed, err
		}
		validSource := false
		if uint64(contextMessage.ID) == task.SystemMessageID {
			validSource = supplyChainTaskWorkerSourceValid(source, tenantID, task)
		} else {
			validSource = supplyChainTaskWorkerContextSourceValid(source, tenantID, task, contextMessages)
		}
		if !validSource {
			return SupplyChainExtractionFailureSourceUnavailable, nil
		}
	}
	return "", nil
}

func (worker *SupplyChainExtractionWorker) prepareSupplyChainExtractionContext(ctx context.Context, tenantID uint, task *model.SupplyChainTask, trigger *model.MessageHub) ([]model.MessageHub, error) {
	if task == nil || trigger == nil || trigger.ID == 0 || worker == nil || worker.taskRepository == nil {
		return nil, repository.ErrSupplyChainContextUnavailable
	}
	now := worker.currentTime()
	if strings.TrimSpace(task.ContextSnapshotJSON) != "" && task.ContextSnapshotJSON != "{}" {
		return worker.taskRepository.LoadFrozenSupplyChainContext(ctx, tenantID, task.ID, task.LeaseToken, now)
	}
	history, err := worker.taskRepository.ListRecentSupplyChainContextMessages(ctx, trigger, 100)
	if err != nil {
		return nil, err
	}
	triggerOccurredAt := supplyChainSourceOccurredAt(trigger)
	if triggerOccurredAt.IsZero() {
		return nil, repository.ErrSupplyChainContextUnavailable
	}
	byID := make(map[uint]model.MessageHub, len(history)+1)
	for _, message := range history {
		if message.ID == 0 || message.TenantID != tenantID || message.RecalledAt != nil || strings.TrimSpace(message.Content) == "" {
			continue
		}
		occurredAt := supplyChainSourceOccurredAt(&message)
		if occurredAt.IsZero() || occurredAt.After(triggerOccurredAt) {
			continue
		}
		byID[message.ID] = message
	}
	byID[trigger.ID] = *trigger
	messages := make([]model.MessageHub, 0, len(byID))
	for _, message := range byID {
		messages = append(messages, message)
	}
	sort.SliceStable(messages, func(left, right int) bool {
		leftAt := supplyChainSourceOccurredAt(&messages[left])
		rightAt := supplyChainSourceOccurredAt(&messages[right])
		if leftAt.Equal(rightAt) {
			return messages[left].ID < messages[right].ID
		}
		return leftAt.Before(rightAt)
	})
	triggerIndex := -1
	for index := range messages {
		if messages[index].ID == trigger.ID {
			triggerIndex = index
			break
		}
	}
	if triggerIndex < 0 {
		return nil, repository.ErrSupplyChainContextUnavailable
	}
	messages = append(messages[:triggerIndex], messages[triggerIndex+1:]...)
	messages = append(messages, *trigger)
	if utf8.RuneCountInString(messages[len(messages)-1].Content) > worker.contextCharacterBudget {
		return nil, repository.ErrSupplyChainContextUnavailable
	}
	olderMessages := messages[:len(messages)-1]
	selectedOlderStart := len(olderMessages)
	usedCharacters := utf8.RuneCountInString(trigger.Content)
	for index := len(olderMessages) - 1; index >= 0; index-- {
		messageCharacters := utf8.RuneCountInString(olderMessages[index].Content)
		if usedCharacters+messageCharacters > worker.contextCharacterBudget {
			break
		}
		usedCharacters += messageCharacters
		selectedOlderStart = index
	}
	selected := make([]model.MessageHub, 0, len(olderMessages)-selectedOlderStart+1)
	selected = append(selected, olderMessages[selectedOlderStart:]...)
	selected = append(selected, *trigger)
	truncatedCount := selectedOlderStart
	snapshot := model.SupplyChainContextSnapshot{
		Messages: make([]model.SupplyChainContextMessage, 0, len(selected)),
		Coverage: "complete", StartAt: supplyChainSourceOccurredAt(&selected[0]), EndAt: triggerOccurredAt,
	}
	if truncatedCount > 0 {
		snapshot.Coverage = "truncated"
		snapshot.Truncated = true
		snapshot.Unprocessed = fmt.Sprintf("messages_before_selected=%d", truncatedCount)
	}
	for _, message := range selected {
		occurredAt := supplyChainSourceOccurredAt(&message)
		contentHash := sha256.Sum256([]byte(message.Content))
		snapshot.Messages = append(snapshot.Messages, model.SupplyChainContextMessage{
			ID: uint64(message.ID), Ref: fmt.Sprintf("hub:%d", message.ID), ContentHash: hex.EncodeToString(contentHash[:]),
			GroupCode: message.GroupCode, AccountID: message.AccountID, ConversationID: message.ConversationID,
			SenderID: message.SenderID, Direction: message.Direction, OccurredAt: occurredAt,
		})
	}
	if _, err := worker.taskRepository.FreezeSupplyChainTaskContext(ctx, tenantID, task.ID, task.LeaseToken, snapshot, now); err != nil {
		return nil, err
	}
	return worker.taskRepository.LoadFrozenSupplyChainContext(ctx, tenantID, task.ID, task.LeaseToken, now)
}

func supplyChainTaskWorkerSourceValid(source *model.MessageHub, tenantID uint, task *model.SupplyChainTask) bool {
	if source == nil || task == nil || tenantID == 0 || source.TenantID != tenantID || source.ID == 0 ||
		uint64(source.ID) != task.SystemMessageID || source.AccountID != task.ChannelAccountID || source.Direction != "inbound" ||
		source.RecalledAt != nil || strings.TrimSpace(source.GroupCode) == "" || strings.TrimSpace(source.ConversationID) == "" ||
		strings.TrimSpace(source.SenderID) == "" || strings.TrimSpace(source.Content) == "" ||
		supplyChainSourceOccurredAt(source).IsZero() {
		return false
	}
	return true
}

func supplyChainTaskWorkerContextSourceValid(source *model.MessageHub, tenantID uint, task *model.SupplyChainTask, contextMessages []model.MessageHub) bool {
	if source == nil || task == nil || tenantID == 0 || source.TenantID != tenantID || source.ID == 0 ||
		source.AccountID != task.ChannelAccountID || source.Direction != "inbound" || source.RecalledAt != nil ||
		strings.TrimSpace(source.GroupCode) == "" || strings.TrimSpace(source.ConversationID) == "" ||
		strings.TrimSpace(source.SenderID) == "" || strings.TrimSpace(source.Content) == "" ||
		supplyChainSourceOccurredAt(source).IsZero() {
		return false
	}
	contentDigest := sha256.Sum256([]byte(source.Content))
	contentHash := hex.EncodeToString(contentDigest[:])
	occurredAt := supplyChainSourceOccurredAt(source)
	for _, contextMessage := range contextMessages {
		if contextMessage.ID != source.ID || contextMessage.TenantID != tenantID ||
			contextMessage.AccountID != source.AccountID || contextMessage.GroupCode != source.GroupCode ||
			contextMessage.ConversationID != source.ConversationID || contextMessage.SenderID != source.SenderID ||
			contextMessage.Direction != source.Direction || strings.TrimSpace(contextMessage.Content) == "" ||
			supplyChainSourceOccurredAt(&contextMessage).IsZero() ||
			!supplyChainSourceOccurredAt(&contextMessage).Equal(occurredAt) {
			continue
		}
		frozenDigest := sha256.Sum256([]byte(contextMessage.Content))
		if hex.EncodeToString(frozenDigest[:]) == contentHash {
			return true
		}
	}
	return false
}

func (worker *SupplyChainExtractionWorker) loadExistingSemanticItems(ctx context.Context, tenantID uint, source *model.MessageHub) []SupplyChainExistingSemanticItem {
	if source == nil {
		return nil
	}
	items := make([]SupplyChainExistingSemanticItem, 0, 8)
	for _, role := range []string{model.SupplyChainRoleBuyer, model.SupplyChainRoleSeller} {
		rows, err := worker.taskRepository.ListSupplyChainExistingSemanticItems(ctx, tenantID, strings.TrimSpace(source.SenderID), role, strings.TrimSpace(source.AccountID))
		if err != nil {
			continue
		}
		for _, row := range rows {
			items = append(items, SupplyChainExistingSemanticItem{
				TenantID: tenantID, ItemID: row.ItemID, CustomerID: row.CustomerID, Role: row.Role,
				SourceAccountID: row.SourceAccountID, Title: row.Title, CurrentRevision: row.CurrentRevision, Status: row.Status,
				ConversationID: row.ConversationID,
			})
		}
	}
	return items
}

func (worker *SupplyChainExtractionWorker) callModel(ctx context.Context, task *model.SupplyChainTask, sources []model.MessageHub) (SupplyChainExtractionModelOutput, error) {
	runtimeConfig, configErr := worker.taskRepository.LoadSupplyChainAgentRuntimeConfig(ctx, task.TenantID, task.AgentID, task.AgentVersion)
	if configErr != nil {
		return SupplyChainExtractionModelOutput{}, fmt.Errorf("%w: load agent config: %v", ErrSupplyChainExtractionModelUnavailable, configErr)
	}
	input := SupplyChainExtractionModelInput{
		TenantID: task.TenantID, TaskID: task.ID, AgentID: task.AgentID,
		AgentConfigurationVersion: task.ConfigurationVersion,
		UserPrompt:                runtimeConfig.SystemPrompt,
		RequestModel:              runtimeConfig.ExtractionModel,
		Messages:                  make([]SupplyChainExtractionModelMessage, 0, len(sources)),
	}
	for _, source := range sources {
		input.Messages = append(input.Messages, SupplyChainExtractionModelMessage{
			ID: uint64(source.ID), Ref: fmt.Sprintf("hub:%d", source.ID),
			AuthorID: source.SenderID, OccurredAt: supplyChainSourceOccurredAt(&source), Content: source.Content,
		})
	}
	callCtx := ctx
	var cancel context.CancelFunc
	if worker.modelTimeout > 0 {
		callCtx, cancel = context.WithTimeout(ctx, worker.modelTimeout)
		defer cancel()
	}
	output, err := worker.model.ExtractSupplyChainExtraction(callCtx, input)
	if err != nil && callCtx.Err() == context.DeadlineExceeded && !errors.Is(err, context.DeadlineExceeded) {
		err = errors.Join(context.DeadlineExceeded, err)
	}
	return output, err
}

func classifySupplyChainExtractionModelFailure(err error) (string, bool) {
	if errors.Is(err, ErrSupplyChainExtractionModelOutputInvalid) || errors.Is(err, llm.ErrLLMOutputInvalid) ||
		errors.Is(err, llm.ErrLLMOutputTruncated) || errors.Is(err, llm.ErrLLMOutputFiltered) ||
		llm.ModelDispatchFailure(err) == "invalid_response" {
		return SupplyChainExtractionFailureModelOutputInvalid, false
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return SupplyChainExtractionFailureModelTimeout, true
	}
	return SupplyChainExtractionFailureModelUnavailable, true
}

func (worker *SupplyChainExtractionWorker) failClaimedTask(ctx context.Context, tenantID uint, task *model.SupplyChainTask, result *SupplyChainExtractionWorkerResult, retryable bool, failureCode string) (*SupplyChainExtractionWorkerResult, error) {
	nextStatus := model.SupplyChainStatusFailed
	if retryable && task.Attempts < worker.maxAttempts {
		nextStatus = model.SupplyChainStatusPending
	}
	err := worker.taskRepository.FailSupplyChainTask(ctx, tenantID, task.ID, task.LeaseToken, nextStatus, failureCode, worker.currentTime())
	if err != nil {
		if errors.Is(err, repository.ErrSupplyChainTaskUnavailable) {
			return supplyChainExtractionLeaseLostResult(result, err)
		}
		result.FailureCode = failureCode
		return result, err
	}
	result.Status = nextStatus
	result.FailureCode = failureCode
	result.Retryable = nextStatus == model.SupplyChainStatusPending
	result.Attempts = task.Attempts
	setSupplyChainExtractionContractStatus(result)
	return result, nil
}

func (worker *SupplyChainExtractionWorker) cancelClaimedTask(ctx context.Context, tenantID uint, task *model.SupplyChainTask, result *SupplyChainExtractionWorkerResult, failureCode string) (*SupplyChainExtractionWorkerResult, error) {
	err := worker.taskRepository.CancelSupplyChainTask(ctx, tenantID, task.ID, task.LeaseToken, failureCode, worker.currentTime())
	if err != nil {
		if errors.Is(err, repository.ErrSupplyChainTaskUnavailable) {
			return supplyChainExtractionLeaseLostResult(result, err)
		}
		result.FailureCode = failureCode
		return result, err
	}
	result.Status = "cancelled"
	result.FailureCode = failureCode
	result.Retryable = false
	setSupplyChainExtractionContractStatus(result)
	return result, nil
}

func supplyChainExtractionLeaseLostResult(result *SupplyChainExtractionWorkerResult, err error) (*SupplyChainExtractionWorkerResult, error) {
	result.Status = SupplyChainExtractionWorkerStatusLeaseLost
	result.FailureCode = SupplyChainExtractionWorkerStatusLeaseLost
	result.Retryable = false
	setSupplyChainExtractionContractStatus(result)
	if err == nil {
		return result, ErrSupplyChainExtractionLeaseLost
	}
	return result, errors.Join(ErrSupplyChainExtractionLeaseLost, err)
}

func supplyChainExtractionModelVersionValid(version string) bool {
	return version != "" && len(version) <= 128 && supplyChainTextValid(version)
}

func buildSupplyChainTaskDrafts(ctx context.Context, task *model.SupplyChainTask, source *model.MessageHub, contextMessages []model.MessageHub, modelVersion string, payload supplyChainExtractionResultPayload, existingItems []SupplyChainExistingSemanticItem) ([]SupplyChainNormalizedDraft, string) {
	if task == nil || source == nil || len(contextMessages) == 0 || !supplyChainExtractionModelVersionValid(modelVersion) {
		return nil, SupplyChainExtractionFailureModelOutputInvalid
	}
	totalItems := len(payload.Buyers) + len(payload.Sellers)
	drafts := make([]SupplyChainNormalizedDraft, 0, totalItems)
	ordinal := uint(1)
	appendDrafts := func(role string, items []SupplyChainExtractionModelItem) string {
		for _, item := range items {
			fields, failure := supplyChainModelItemDraftFields(role, item, source)
			if failure != "" {
				logSupplyChainExtractionBuildFailure(ctx, task, role, failure, item)
				return failure
			}
			var draft SupplyChainNormalizedDraft
			var err error
			if role == model.SupplyChainRoleBuyer {
				draft, err = NormalizeSupplyChainBuyerDraftWithContext(SupplyChainBuyerDraftInput{Role: model.SupplyChainRoleBuyer, SupplyChainDraftFields: fields}, *source, contextMessages)
			} else {
				draft, err = NormalizeSupplyChainSellerDraftWithContext(SupplyChainSellerDraftInput{Role: model.SupplyChainRoleSeller, SupplyChainDraftFields: fields}, *source, contextMessages)
			}
			if err != nil {
				encoded, _ := json.Marshal(item)
				logger.Ctx(ctx).Warn().Str("task_id", task.ID).Str("role", role).Err(err).RawJSON("item", encoded).Msg("[SupplyChainExtraction] draft normalization failed")
				return SupplyChainExtractionFailureEvidenceInvalid
			}
			draft.TaskID = task.ID
			draft.Ordinal = ordinal
			draft.ModelVersion = modelVersion
			if failure := applySupplyChainExtractionSemantics(&draft, item, source, totalItems, task, existingItems); failure != "" {
				logSupplyChainExtractionBuildFailure(ctx, task, role, failure, item)
				return failure
			}
			if !validateSupplyChainTaskDraftEvidence(draft, source, contextMessages) {
				encoded, _ := json.Marshal(draft)
				logger.Ctx(ctx).Warn().Str("task_id", task.ID).Str("role", role).RawJSON("draft", encoded).Msg("[SupplyChainExtraction] draft evidence validation failed")
				return SupplyChainExtractionFailureEvidenceInvalid
			}
			hasTriggerEvidence := false
			for _, evidence := range draft.Evidence {
				if evidence.SystemMessageID == uint64(source.ID) {
					hasTriggerEvidence = true
					break
				}
			}
			statusUpdate := draft.AssociationAction == SupplyChainAssociationActionCorrectItem &&
				(draft.Status == SupplyChainSemanticStatusFulfilled || draft.Status == SupplyChainSemanticStatusWithdrawn)
			existingTarget, _ := supplyChainAssociationTarget(draft.Title, source.Content, role, source, existingItems)
			if !hasTriggerEvidence && !statusUpdate && existingTarget != nil {
				continue
			}
			draft.Ordinal = ordinal
			drafts = append(drafts, draft)
			ordinal++
		}
		return ""
	}
	if failure := appendDrafts(model.SupplyChainRoleBuyer, payload.Buyers); failure != "" {
		return nil, failure
	}
	if failure := appendDrafts(model.SupplyChainRoleSeller, payload.Sellers); failure != "" {
		return nil, failure
	}
	return drafts, ""
}

func logSupplyChainExtractionBuildFailure(ctx context.Context, task *model.SupplyChainTask, role, failure string, item SupplyChainExtractionModelItem) {
	encoded, _ := json.Marshal(item)
	logger.Ctx(ctx).Warn().Str("task_id", task.ID).Str("role", role).Str("failure", failure).RawJSON("item", encoded).Msg("[SupplyChainExtraction] task draft build failed")
}

func validateSupplyChainTaskDraftEvidence(draft SupplyChainNormalizedDraft, source *model.MessageHub, contextMessages []model.MessageHub) bool {
	if source == nil || !supplyChainSemanticStatusKnown(draft.Status) || !supplyChainPrincipalTypeKnown(draft.PrincipalType) ||
		draft.TaskID == "" || draft.Ordinal == 0 ||
		draft.ModelVersion == "" || draft.SystemMessageID != uint64(source.ID) || draft.SourceAccountID != source.AccountID ||
		draft.ConversationID != source.ConversationID || draft.GroupCode != source.GroupCode || draft.SenderID != source.SenderID ||
		(draft.Role != model.SupplyChainRoleBuyer && draft.Role != model.SupplyChainRoleSeller) || len(draft.Evidence) == 0 || len(contextMessages) == 0 {
		return false
	}
	for _, specification := range draft.Specifications {
		if specification.Name == "" || specification.Value == "" {
			return false
		}
	}
	allowedFields := supplyChainDraftAllowedEvidenceFields(draft)
	semanticSources := make([]SupplyChainSemanticMessage, 0, len(contextMessages))
	for index := range contextMessages {
		contextMessage := &contextMessages[index]
		semanticSources = append(semanticSources, SupplyChainSemanticMessage{
			ID: uint64(contextMessage.ID), TenantID: contextMessage.TenantID, GroupCode: contextMessage.GroupCode,
			AccountID: contextMessage.AccountID, ConversationID: contextMessage.ConversationID, SenderID: contextMessage.SenderID,
			Direction: contextMessage.Direction, Content: contextMessage.Content, OccurredAt: supplyChainSourceOccurredAt(contextMessage),
		})
	}
	seenFields := make(map[string]struct{}, len(draft.Evidence))
	for _, evidence := range draft.Evidence {
		validated, err := ValidateSupplyChainSemanticEvidence(SupplyChainSemanticEvidence{
			SourceType: SupplyChainSemanticEvidenceModel, Field: evidence.Field, Quote: evidence.Quote,
			SystemMessageID: evidence.SystemMessageID, MessageRef: evidence.MessageRef,
		}, semanticSources, allowedFields)
		if err != nil || validated.Field != evidence.Field || validated.Quote != evidence.Quote ||
			validated.SystemMessageID != evidence.SystemMessageID || validated.MessageRef != evidence.MessageRef {
			return false
		}
		if _, exists := seenFields[validated.Field]; exists {
			return false
		}
		seenFields[validated.Field] = struct{}{}
	}
	for _, field := range supplyChainDraftRequiredEvidenceFields(draft) {
		if _, exists := seenFields[field]; !exists {
			return false
		}
	}
	return true
}

func setSupplyChainExtractionContractStatus(result *SupplyChainExtractionWorkerResult) {
	if result == nil {
		return
	}
	switch result.Status {
	case model.SupplyChainStatusComplete:
		result.ContractStatus = SupplyChainExtractionContractStatusSucceeded
	case "cancelled":
		result.ContractStatus = SupplyChainExtractionContractStatusCancelled
	case model.SupplyChainStatusFailed, SupplyChainExtractionWorkerStatusLeaseLost:
		result.ContractStatus = SupplyChainExtractionContractStatusFailed
	case model.SupplyChainStatusPending:
		if result.Retryable {
			result.ContractStatus = SupplyChainExtractionContractStatusRetryableFail
		} else {
			result.ContractStatus = SupplyChainExtractionContractStatusPending
		}
	case model.SupplyChainStatusRunning:
		result.ContractStatus = SupplyChainExtractionContractStatusRunning
	default:
		result.ContractStatus = result.Status
	}
}

func supplyChainModelItemDraftFields(role string, item SupplyChainExtractionModelItem, source *model.MessageHub) (SupplyChainDraftFields, string) {
	fields := SupplyChainDraftFields{
		Title: item.Title, ProductServiceType: item.ProductServiceType, Description: item.Description,
		Price: item.Price, TimeWindow: item.TimeWindow,
	}
	for _, specification := range item.Specifications {
		fields.Specifications = append(fields.Specifications, SupplyChainSpecificationDraft(specification))
	}
	for _, evidence := range item.Evidence {
		fields.Evidence = append(fields.Evidence, SupplyChainFieldEvidenceDraft(evidence))
	}
	if item.PriceFact != nil {
		raw := item.PriceFact.RawExpression
		if strings.TrimSpace(raw) == "" {
			raw = item.Price
		}
		billingPeriod := item.PriceFact.BillingPeriod
		if strings.TrimSpace(billingPeriod) == "" {
			billingPeriod = item.PriceFact.BillingBasis
		}
		priceKind := strings.ToLower(strings.TrimSpace(item.PriceFact.Kind))
		if priceKind == "quoted" {
			priceKind = string(SupplyChainPriceKindQuote)
		}
		taxIncluded := strings.ToLower(strings.TrimSpace(item.PriceFact.TaxIncluded))
		if taxIncluded == "" {
			taxIncluded = SupplyChainPriceTaxUnknown
		}
		fact, err := NormalizeSupplyChainPrice(SupplyChainPriceDraft{
			Kind:          SupplyChainPriceKind(priceKind),
			Currency:      item.PriceFact.Currency,
			Amount:        item.PriceFact.Amount,
			MinAmount:     item.PriceFact.MinAmount,
			MaxAmount:     item.PriceFact.MaxAmount,
			Unit:          item.PriceFact.Unit,
			BillingPeriod: billingPeriod,
			TaxIncluded:   taxIncluded,
			RawExpression: raw,
		})
		if err != nil {
			return SupplyChainDraftFields{}, SupplyChainExtractionFailureModelOutputInvalid
		}
		fields.PriceFact = &fact
		if strings.TrimSpace(fields.Price) == "" {
			fields.Price = normalizeSupplyChainText(fact.RawExpression)
		}
	}
	if item.TimeWindowFact != nil {
		raw := item.TimeWindowFact.RawExpression
		if strings.TrimSpace(raw) == "" {
			raw = item.TimeWindow
		}
		if strings.TrimSpace(raw) != "" && !supplyChainTextValid(raw) {
			return SupplyChainDraftFields{}, SupplyChainExtractionFailureModelOutputInvalid
		}
		if strings.TrimSpace(fields.TimeWindow) == "" && strings.TrimSpace(raw) != "" {
			fields.TimeWindow = normalizeSupplyChainText(raw)
		}
		if !item.TimeWindowFact.Unknown && strings.TrimSpace(raw) != "" {
			occurredAt := supplyChainSourceOccurredAt(source)
			location := occurredAt.Location()
			if location == nil {
				location = time.UTC
			}
			if !occurredAt.IsZero() {
				window, err := ResolveSupplyChainTimeWindow(SupplyChainTimeWindowInput{
					Expression: raw, MessageTime: occurredAt, Location: location,
				})
				if err == nil {
					fields.TimeWindowFact = &window
				} else if item.TimeWindowFact.Start != "" && item.TimeWindowFact.End != "" {
					start, startErr := time.Parse(time.RFC3339, item.TimeWindowFact.Start)
					end, endErr := time.Parse(time.RFC3339, item.TimeWindowFact.End)
					if startErr == nil && endErr == nil && end.After(start) {
						granularity := item.TimeWindowFact.Granularity
						if granularity == "" {
							granularity = SupplyChainTimeGranularityDay
						}
						timeZone := item.TimeWindowFact.TimeZone
						if timeZone == "" {
							timeZone = location.String()
						}
						window := SupplyChainTimeWindow{
							RawExpression: raw, Earliest: start.In(location), Latest: end.In(location),
							Granularity: granularity, TimeZone: timeZone,
						}
						if supplyChainTimeWindowFactValid(window) {
							fields.TimeWindowFact = &window
						}
					}
				}
			}
		}
	}
	if item.QuantityDelivery != nil {
		values := map[string]string{}
		if strings.TrimSpace(item.QuantityDelivery.Quantity) != "" {
			values["quantity"] = item.QuantityDelivery.Quantity
		} else {
			if strings.TrimSpace(item.QuantityDelivery.MinQuantity) != "" {
				values["min_quantity"] = item.QuantityDelivery.MinQuantity
			}
			if strings.TrimSpace(item.QuantityDelivery.MaxQuantity) != "" {
				values["max_quantity"] = item.QuantityDelivery.MaxQuantity
			}
		}
		if strings.TrimSpace(item.QuantityDelivery.Unit) != "" {
			values["unit"] = item.QuantityDelivery.Unit
		}
		if item.QuantityDelivery.QuantityUnknown {
			values["quantity_unknown"] = "true"
		}
		normalized, err := NormalizeSupplyChainQuantityDelivery(values)
		if err != nil {
			return SupplyChainDraftFields{}, SupplyChainExtractionFailureModelOutputInvalid
		}
		fields.QuantityDelivery = normalized
	}
	if item.LocationRemote != nil {
		values := map[string]string{}
		if strings.TrimSpace(item.LocationRemote.Location) != "" {
			values["location"] = item.LocationRemote.Location
		}
		if strings.TrimSpace(item.LocationRemote.DeliveryMode) != "" {
			values["delivery_mode"] = item.LocationRemote.DeliveryMode
		}
		if item.LocationRemote.LocationUnknown {
			values["location_unknown"] = "true"
		}
		normalized, err := NormalizeSupplyChainLocationRemote(role, values)
		if err != nil {
			return SupplyChainDraftFields{}, SupplyChainExtractionFailureModelOutputInvalid
		}
		fields.LocationRemote = normalized
	}
	if item.Constraints != nil {
		values := map[string]any{}
		if len(item.Constraints.Preferences) > 0 {
			values["preferences"] = append([]string(nil), item.Constraints.Preferences...)
		}
		if len(item.Constraints.Attributes) > 0 {
			values["attributes"] = append([]string(nil), item.Constraints.Attributes...)
		}
		if len(item.Constraints.HardConstraints) > 0 {
			values["hard_constraints"] = append([]string(nil), item.Constraints.HardConstraints...)
		}
		if item.Constraints.CategoryUnknown {
			values["category_unknown"] = true
		}
		if item.Constraints.LocationUnknown {
			values["location_unknown"] = true
		}
		if item.Constraints.QuantityUnknown {
			values["quantity_unknown"] = true
		}
		if item.Constraints.TimeWindowUnknown {
			values["time_window_unknown"] = true
		}
		normalized, err := NormalizeSupplyChainConstraints(values)
		if err != nil {
			return SupplyChainDraftFields{}, SupplyChainExtractionFailureModelOutputInvalid
		}
		fields.Constraints = normalized
	}
	return fields, ""
}

func supplyChainAssociationTitleText(value string) string {
	text := strings.ToLower(strings.TrimSpace(value))
	for _, suffix := range []string{"（价格更正）", "(价格更正)", "价格更正", "（更正）", "(更正)"} {
		text = strings.ReplaceAll(text, suffix, "")
	}
	text = strings.TrimSpace(text)
	for _, prefix := range []string{"求推荐", "我想找", "我需要", "需要", "求购", "求", "找", "提供", "承接"} {
		if strings.HasPrefix(text, prefix) && utf8.RuneCountInString(strings.TrimPrefix(text, prefix)) >= 2 {
			text = strings.TrimPrefix(text, prefix)
			break
		}
	}
	var builder strings.Builder
	for _, r := range text {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			builder.WriteRune(r)
		}
	}
	return builder.String()
}

func supplyChainTitleBigrams(value string) map[string]bool {
	runes := []rune(value)
	result := make(map[string]bool)
	for index := 0; index+1 < len(runes); index++ {
		result[string(runes[index:index+2])] = true
	}
	return result
}

func supplyChainTitleMatches(left, right string) bool {
	a := supplyChainAssociationTitleText(left)
	b := supplyChainAssociationTitleText(right)
	if a == "" || b == "" {
		return false
	}
	if a == b {
		return true
	}
	if utf8.RuneCountInString(a) >= 4 && strings.Contains(b, a) {
		return true
	}
	if utf8.RuneCountInString(b) >= 4 && strings.Contains(a, b) {
		return true
	}
	leftGrams := supplyChainTitleBigrams(a)
	rightGrams := supplyChainTitleBigrams(b)
	if len(leftGrams) == 0 || len(rightGrams) == 0 {
		return false
	}
	shared := 0
	for gram := range leftGrams {
		if rightGrams[gram] {
			shared++
		}
	}
	total := len(leftGrams) + len(rightGrams) - shared
	return total > 0 && shared*10 >= total*7
}

func supplyChainTitleRelated(left, right string) bool {
	if supplyChainTitleMatches(left, right) {
		return true
	}
	a := supplyChainAssociationTitleText(left)
	b := supplyChainAssociationTitleText(right)
	leftGrams := supplyChainTitleBigrams(a)
	rightGrams := supplyChainTitleBigrams(b)
	shortest := len(leftGrams)
	if len(rightGrams) < shortest {
		shortest = len(rightGrams)
	}
	if shortest < 3 {
		return false
	}
	shared := 0
	for gram := range leftGrams {
		if rightGrams[gram] {
			shared++
		}
	}
	return shared >= 3 && shared*10 >= shortest*6
}

func supplyChainSourceClauses(value string) []string {
	return strings.FieldsFunc(value, func(r rune) bool {
		switch r {
		case '，', ',', '。', '.', '；', ';', '！', '!', '？', '?', '\n', '\r':
			return true
		}
		return false
	})
}

func supplyChainSourceTopicTitleMatch(sourceText, title string) bool {
	normalizedTitle := supplyChainAssociationTitleText(title)
	if normalizedTitle == "" {
		return false
	}
	titleRunes := map[rune]bool{}
	for _, r := range normalizedTitle {
		titleRunes[r] = true
	}
	cues := []string{"已经找到了", "已经找到", "找到了", "已解决", "已经解决", "解决了", "找到", "说错了", "写错了", "更正", "纠正", "改一下", "改成", "改了", "不要了", "不需要了", "不用了", "不要", "不需要", "不用", "取消", "撤销", "停了", "别再", "刚才", "刚刚", "之前", "已经", "报价", "预算", "费用", "价格", "也", "了"}
	for _, rawClause := range supplyChainSourceClauses(sourceText) {
		clause := strings.ToLower(strings.TrimSpace(rawClause))
		if clause == "" {
			continue
		}
		cueFound := false
		for _, cue := range cues {
			if strings.Contains(clause, cue) {
				cueFound = true
				break
			}
		}
		if !cueFound {
			continue
		}
		subject := clause
		for _, token := range cues {
			subject = strings.ReplaceAll(subject, token, "")
		}
		var builder strings.Builder
		for _, r := range subject {
			if unicode.IsLetter(r) || unicode.IsDigit(r) {
				builder.WriteRune(r)
			}
		}
		subject = builder.String()
		if subject == "" {
			continue
		}
		if strings.Contains(normalizedTitle, subject) || strings.Contains(subject, normalizedTitle) {
			return true
		}
		unique := map[rune]bool{}
		matched := 0
		for _, r := range subject {
			if unique[r] {
				continue
			}
			unique[r] = true
			if titleRunes[r] {
				matched++
			}
		}
		if matched >= 2 && matched*4 >= len(unique)*3 {
			return true
		}
	}
	return false
}

func supplyChainSourceAddsNewItem(value string) bool {
	for _, marker := range []string{"另外", "还想", "再找", "再要", "再加", "新增", "还有一个", "还有一"} {
		if strings.Contains(value, marker) {
			return true
		}
	}
	return false
}

func supplyChainAssociationTarget(title, sourceText, role string, source *model.MessageHub, existingItems []SupplyChainExistingSemanticItem) (*SupplyChainExistingSemanticItem, bool) {
	if source == nil || strings.TrimSpace(title) == "" {
		return nil, false
	}
	matches := make([]SupplyChainExistingSemanticItem, 0, 2)
	for _, existing := range existingItems {
		if existing.TenantID != source.TenantID || existing.CustomerID != source.SenderID || existing.Role != role ||
			existing.SourceAccountID != source.AccountID || existing.ItemID == "" || existing.CurrentRevision == 0 {
			continue
		}
		if existing.ConversationID != "" && source.ConversationID != "" && existing.ConversationID != source.ConversationID {
			continue
		}
		if !supplyChainTitleMatches(existing.Title, title) {
			continue
		}
		matches = append(matches, existing)
	}
	if len(matches) == 0 {
		return nil, false
	}
	topicMatches := make([]SupplyChainExistingSemanticItem, 0, len(matches))
	for _, candidate := range matches {
		if supplyChainSourceTopicTitleMatch(sourceText, candidate.Title) {
			topicMatches = append(topicMatches, candidate)
		}
	}
	if len(topicMatches) == 1 {
		candidate := topicMatches[0]
		return &candidate, true
	}
	if len(matches) == 1 {
		candidate := matches[0]
		return &candidate, len(topicMatches) == 1
	}
	return nil, false
}

func supplyChainSingleConversationExistingItem(role string, source *model.MessageHub, existingItems []SupplyChainExistingSemanticItem) *SupplyChainExistingSemanticItem {
	if source == nil || strings.TrimSpace(source.ConversationID) == "" {
		return nil
	}
	var found *SupplyChainExistingSemanticItem
	for index := range existingItems {
		existing := existingItems[index]
		if existing.TenantID != source.TenantID || existing.CustomerID != source.SenderID || existing.Role != role ||
			existing.SourceAccountID != source.AccountID || existing.ConversationID != source.ConversationID || existing.ItemID == "" {
			continue
		}
		if found != nil {
			return nil
		}
		candidate := existing
		found = &candidate
	}
	return found
}

func applySupplyChainExtractionSemantics(draft *SupplyChainNormalizedDraft, item SupplyChainExtractionModelItem, source *model.MessageHub, totalItems int, task *model.SupplyChainTask, existingItems []SupplyChainExistingSemanticItem) string {
	if draft == nil || source == nil || task == nil {
		return SupplyChainExtractionFailureModelOutputInvalid
	}
	targetCandidate, targetTopicMatched := supplyChainAssociationTarget(draft.Title, source.Content, draft.Role, source, existingItems)
	candidates := []string{}
	if totalItems == 1 {
		candidates = []string{fmt.Sprintf("candidate:%s:1", task.ID)}
	}
	if targetCandidate != nil && targetTopicMatched && len(candidates) == 0 {
		candidates = []string{targetCandidate.ItemID}
	}
	decision, err := EvaluateSupplyChainUtterance(SupplyChainUtteranceInput{
		Text: source.Content, CandidateItemIDs: candidates,
	})
	if err != nil {
		return SupplyChainExtractionFailureModelOutputInvalid
	}
	effectiveKind := decision.Kind
	modelKind := SupplyChainUtteranceKind(strings.ToLower(strings.TrimSpace(item.UtteranceKind)))
	if modelKind != "" && !supplyChainUtteranceKindKnown(modelKind) {
		return SupplyChainExtractionFailureModelOutputInvalid
	}
	desiredStatus := decision.DesiredStatus
	allowsActivation := decision.AllowsActivation && decision.CurrentIntent && !decision.RequiresReview &&
		decision.DesiredStatus == SupplyChainSemanticStatusActive
	requiresReview := decision.RequiresReview
	if modelKind != "" && modelKind != decision.Kind {
		if decision.Kind == SupplyChainUtteranceActiveNeed || decision.Kind == SupplyChainUtteranceContinuationAdd {
			switch modelKind {
			case SupplyChainUtteranceActiveNeed, SupplyChainUtteranceWithdrawal, SupplyChainUtteranceResolved:
			default:
				effectiveKind = modelKind
				allowsActivation = false
				desiredStatus = SupplyChainSemanticStatusReviewRequired
				requiresReview = true
			}
		}
	}
	principalType := decision.PrincipalType
	relation := decision.PrincipalRelation
	if principalType == "" {
		principalType = SupplyChainSemanticPrincipalUnknown
	}
	if relation == "" {
		if principalType == SupplyChainSemanticPrincipalSelf {
			relation = "self"
		} else {
			relation = "unknown"
		}
	}
	deterministicProxyAuthorized := decision.AllowsActivation &&
		decision.PrincipalType != SupplyChainSemanticPrincipalSelf &&
		decision.PrincipalType != SupplyChainSemanticPrincipalUnknown
	modelPrincipal := strings.ToLower(strings.TrimSpace(item.PrincipalType))
	modelRelation := strings.ToLower(strings.TrimSpace(item.PrincipalRelation))
	if modelPrincipal != "" {
		if !supplyChainPrincipalTypeKnown(modelPrincipal) {
			return SupplyChainExtractionFailureModelOutputInvalid
		}
		if modelRelation == "" {
			if modelPrincipal == SupplyChainSemanticPrincipalSelf {
				modelRelation = "self"
			} else if decision.PrincipalRelation != "" && decision.PrincipalRelation != "self" {
				modelRelation = decision.PrincipalRelation
			} else {
				modelRelation = "third_party"
			}
		}
		principalDecision, principalErr := EvaluateSupplyChainPrincipal(SupplyChainPrincipalInput{
			PrincipalType: modelPrincipal, Relation: modelRelation,
			ProxyAuthorization: deterministicProxyAuthorized, ClearProxyIntent: deterministicProxyAuthorized,
		})
		if principalErr != nil {
			return SupplyChainExtractionFailureModelOutputInvalid
		}
		if modelPrincipal == SupplyChainSemanticPrincipalSelf {
			if principalType == SupplyChainSemanticPrincipalSelf {
				relation = modelRelation
				if principalDecision.RequiresReview || !principalDecision.AllowsActivation {
					allowsActivation = false
				}
			}
		} else {
			principalType = principalDecision.PrincipalType
			relation = modelRelation
			if principalDecision.RequiresReview || !principalDecision.AllowsActivation {
				allowsActivation = false
				requiresReview = true
			}
		}
	} else {
		principalDecision, principalErr := EvaluateSupplyChainPrincipal(SupplyChainPrincipalInput{
			PrincipalType: principalType, Relation: relation,
			ProxyAuthorization: deterministicProxyAuthorized, ClearProxyIntent: deterministicProxyAuthorized,
		})
		if principalErr != nil {
			return SupplyChainExtractionFailureModelOutputInvalid
		}
		if principalDecision.RequiresReview || !principalDecision.AllowsActivation {
			allowsActivation = false
			requiresReview = true
		}
	}
	modelDesired := strings.TrimSpace(item.DesiredStatus)
	if strings.EqualFold(modelDesired, "open") {
		modelDesired = SupplyChainSemanticStatusActive
	}
	if modelDesired != "" {
		if !supplyChainSemanticStatusKnown(modelDesired) {
			return SupplyChainExtractionFailureModelOutputInvalid
		}
		if modelDesired == SupplyChainSemanticStatusReviewRequired {
			allowsActivation = false
			desiredStatus = SupplyChainSemanticStatusReviewRequired
			requiresReview = true
		}
	}
	associationIntent := SupplyChainAssociationIntent(strings.TrimSpace(item.AssociationIntent))
	if associationIntent == "" {
		associationIntent = SupplyChainAssociationCreateNew
	}
	switch associationIntent {
	case SupplyChainAssociationCreateNew, SupplyChainAssociationCorrectItem, SupplyChainAssociationAddLinkedItem:
	default:
		return SupplyChainExtractionFailureModelOutputInvalid
	}
	continueAssociation := false
	statusUpdateAssociation := false
	uniqueConversationItem := supplyChainSingleConversationExistingItem(draft.Role, source, existingItems)
	if strings.TrimSpace(item.LinkedItemID) == "" && targetCandidate == nil && uniqueConversationItem != nil &&
		(decision.Kind == SupplyChainUtteranceResolved || decision.Kind == SupplyChainUtteranceWithdrawal) {
		targetCandidate = uniqueConversationItem
		targetTopicMatched = true
	}
	if strings.TrimSpace(item.LinkedItemID) == "" && targetCandidate == nil && uniqueConversationItem != nil &&
		(decision.Kind == SupplyChainUtteranceActiveNeed || decision.Kind == SupplyChainUtteranceContinuationAdd) &&
		!supplyChainSourceAddsNewItem(source.Content) &&
		(uniqueConversationItem.Status == SupplyChainSemanticStatusActive || uniqueConversationItem.Status == SupplyChainSemanticStatusReviewRequired) &&
		supplyChainTitleRelated(uniqueConversationItem.Title, draft.Title) {
		targetCandidate = uniqueConversationItem
	}
	if targetCandidate != nil && strings.TrimSpace(item.LinkedItemID) == "" {
		switch {
		case decision.Kind == SupplyChainUtteranceCorrection || associationIntent == SupplyChainAssociationCorrectItem:
			if targetTopicMatched || (uniqueConversationItem != nil && uniqueConversationItem.ItemID == targetCandidate.ItemID) {
				item.LinkedItemID = targetCandidate.ItemID
				item.ExpectedRevision = targetCandidate.CurrentRevision
				associationIntent = SupplyChainAssociationCorrectItem
			}
		case decision.Kind == SupplyChainUtteranceResolved || decision.Kind == SupplyChainUtteranceWithdrawal:
			if targetTopicMatched || (uniqueConversationItem != nil && uniqueConversationItem.ItemID == targetCandidate.ItemID) {
				item.LinkedItemID = targetCandidate.ItemID
				item.ExpectedRevision = targetCandidate.CurrentRevision
				associationIntent = SupplyChainAssociationCorrectItem
				statusUpdateAssociation = true
			}
		case (associationIntent == SupplyChainAssociationCreateNew || associationIntent == SupplyChainAssociationAddLinkedItem) &&
			!supplyChainSourceAddsNewItem(source.Content) &&
			(targetCandidate.Status == SupplyChainSemanticStatusActive || targetCandidate.Status == SupplyChainSemanticStatusReviewRequired):
			if decision.Kind == SupplyChainUtteranceActiveNeed || decision.Kind == SupplyChainUtteranceContinuationAdd {
				item.LinkedItemID = targetCandidate.ItemID
				item.ExpectedRevision = targetCandidate.CurrentRevision
				associationIntent = SupplyChainAssociationCorrectItem
				continueAssociation = true
			}
		}
	}
	associationDecision, associationErr := ResolveSupplyChainAssociation(SupplyChainAssociationInput{
		TenantID: task.TenantID, CustomerID: source.SenderID, Role: draft.Role, SourceAccountID: source.AccountID,
		Title: draft.Title, Intent: associationIntent,
		LinkedItemID: item.LinkedItemID, ExpectedRevision: item.ExpectedRevision,
		ExistingItems: existingItems,
	})
	if associationErr != nil {
		if associationIntent == SupplyChainAssociationCreateNew {
			return SupplyChainExtractionFailureModelOutputInvalid
		}
		allowsActivation = false
		desiredStatus = SupplyChainSemanticStatusReviewRequired
		requiresReview = true
	} else {
		draft.AssociationAction = associationDecision.Action
		if associationDecision.PreservesLinkedItem {
			draft.LinkedItemID = associationDecision.LinkedItemID
		}
		if associationDecision.VerifiedRevision {
			draft.ExpectedRevision = item.ExpectedRevision
		}
		if associationDecision.Action == SupplyChainAssociationActionCorrectItem && continueAssociation {
			draft.AssociationAction = SupplyChainAssociationActionContinueItem
			if targetCandidate == nil || targetCandidate.Status == SupplyChainSemanticStatusReviewRequired ||
				!allowsActivation || requiresReview || desiredStatus == SupplyChainSemanticStatusReviewRequired {
				allowsActivation = false
				desiredStatus = SupplyChainSemanticStatusReviewRequired
				requiresReview = true
			} else {
				desiredStatus = SupplyChainSemanticStatusActive
				requiresReview = false
			}
		} else if associationDecision.Action == SupplyChainAssociationActionCorrectItem && statusUpdateAssociation &&
			(decision.Kind == SupplyChainUtteranceResolved || decision.Kind == SupplyChainUtteranceWithdrawal) {
			allowsActivation = false
			requiresReview = false
			if decision.Kind == SupplyChainUtteranceResolved {
				desiredStatus = SupplyChainSemanticStatusFulfilled
			} else {
				desiredStatus = SupplyChainSemanticStatusWithdrawn
			}
		} else if associationDecision.RequiresReview || associationDecision.Action == SupplyChainAssociationActionReviewRequired ||
			associationDecision.Action == SupplyChainAssociationActionCorrectItem {
			allowsActivation = false
			desiredStatus = SupplyChainSemanticStatusReviewRequired
			requiresReview = true
		}
	}
	if decision.RequiresLinkedItem && strings.TrimSpace(item.LinkedItemID) == "" {
		allowsActivation = false
		desiredStatus = SupplyChainSemanticStatusReviewRequired
		requiresReview = true
	}
	if effectiveKind == SupplyChainUtteranceCorrection {
		if correctionField := strings.TrimSpace(item.CorrectionField); correctionField != "" {
			normalizedField, normalizeErr := normalizeSupplyChainSemanticField(correctionField)
			if normalizeErr != nil || !supplyChainSemanticCorrectionFieldSupported(normalizedField) {
				return SupplyChainExtractionFailureModelOutputInvalid
			}
		}
		allowsActivation = false
		desiredStatus = SupplyChainSemanticStatusReviewRequired
		requiresReview = true
	}
	if targetItemID := strings.TrimSpace(item.TargetItemID); targetItemID != "" && !supplyChainSemanticTextValid(targetItemID) {
		return SupplyChainExtractionFailureModelOutputInvalid
	}
	if (effectiveKind == SupplyChainUtteranceThirdPartyResource || effectiveKind == SupplyChainUtteranceProxyRequest) &&
		principalType == SupplyChainSemanticPrincipalSelf {
		if effectiveKind == SupplyChainUtteranceThirdPartyResource {
			principalType = SupplyChainSemanticPrincipalThirdParty
			if relation == "self" || relation == "" {
				relation = "third_party"
			}
		} else {
			principalType = SupplyChainSemanticPrincipalAuthorizedProxy
			if relation == "self" || relation == "" {
				relation = "unknown"
			}
		}
		allowsActivation = false
		desiredStatus = SupplyChainSemanticStatusReviewRequired
		requiresReview = true
	}
	finalStatus := SupplyChainSemanticStatusReviewRequired
	if allowsActivation && !requiresReview && desiredStatus == SupplyChainSemanticStatusActive {
		transition, transitionErr := EvaluateSupplyChainStatusTransition(SupplyChainStatusTransitionInput{
			CurrentStatus: SupplyChainSemanticStatusReviewRequired, TargetStatus: SupplyChainSemanticStatusActive,
			Trigger: SupplyChainStatusTriggerReviewPassed, CurrentRevision: 1,
			EvidenceValid: true, OwnershipResolved: true, CurrentIntent: true,
		})
		if transitionErr != nil {
			return SupplyChainExtractionFailureModelOutputInvalid
		}
		if transition.Allowed {
			finalStatus = transition.NextStatus
		}
	} else if !allowsActivation && !requiresReview &&
		(decision.Kind == SupplyChainUtteranceWithdrawal || decision.Kind == SupplyChainUtteranceResolved) {
		switch desiredStatus {
		case SupplyChainSemanticStatusWithdrawn:
			if decision.Kind != SupplyChainUtteranceWithdrawal {
				break
			}
			transition, transitionErr := EvaluateSupplyChainStatusTransition(SupplyChainStatusTransitionInput{
				CurrentStatus: SupplyChainSemanticStatusReviewRequired, TargetStatus: SupplyChainSemanticStatusWithdrawn,
				Trigger: SupplyChainStatusTriggerWithdrawalObserved, CurrentRevision: 1,
				EvidenceValid: true, OwnershipResolved: true, CurrentIntent: true,
			})
			if transitionErr != nil {
				return SupplyChainExtractionFailureModelOutputInvalid
			}
			if transition.Allowed {
				finalStatus = transition.NextStatus
			}
		case SupplyChainSemanticStatusFulfilled:
			if decision.Kind != SupplyChainUtteranceResolved {
				break
			}
			transition, transitionErr := EvaluateSupplyChainStatusTransition(SupplyChainStatusTransitionInput{
				CurrentStatus: SupplyChainSemanticStatusReviewRequired, TargetStatus: SupplyChainSemanticStatusFulfilled,
				Trigger: SupplyChainStatusTriggerResolvedObserved, CurrentRevision: 1,
				EvidenceValid: true, OwnershipResolved: true, CurrentIntent: true,
			})
			if transitionErr != nil {
				return SupplyChainExtractionFailureModelOutputInvalid
			}
			if transition.Allowed {
				finalStatus = transition.NextStatus
			}
		}
	}
	draft.Status = finalStatus
	draft.StatusReason = "normalized_" + finalStatus
	draft.PrincipalType = principalType
	draft.PrincipalRelation = relation
	if relation != "" && relation != "self" && relation != "unknown" {
		if draft.Constraints == nil {
			draft.Constraints = map[string]any{}
		}
		draft.Constraints["principal_relation"] = relation
	}
	return ""
}

func decodeSupplyChainExtractionResultPayload(content string) (supplyChainExtractionResultPayload, error) {
	decoder := json.NewDecoder(strings.NewReader(content))
	decoder.DisallowUnknownFields()
	var wire supplyChainExtractionStructuredResultPayload
	if err := decoder.Decode(&wire); err != nil {
		return supplyChainExtractionResultPayload{}, err
	}
	if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		if err == nil {
			return supplyChainExtractionResultPayload{}, errors.New("trailing json content")
		}
		return supplyChainExtractionResultPayload{}, err
	}
	if wire.Buyers == nil || wire.Sellers == nil {
		return supplyChainExtractionResultPayload{}, errors.New("extraction payload arrays missing")
	}
	return supplyChainExtractionResultPayload{Buyers: append([]SupplyChainExtractionModelItem{}, (*wire.Buyers)...), Sellers: append([]SupplyChainExtractionModelItem{}, (*wire.Sellers)...)}, nil
}

type supplyChainWorkerDraftGuardState struct {
	leaseLost            bool
	authorizationRevoked bool
	sourceUnavailable    bool
	sourceLoadFailed     bool
}

type supplyChainWorkerDraftGuard struct {
	worker          *SupplyChainExtractionWorker
	ctx             context.Context
	tenantID        uint
	taskID          string
	leaseToken      string
	task            *model.SupplyChainTask
	contextMessages []model.MessageHub
	baseAuthorizer  SupplyChainDraftSourceAuthorizer
	state           *supplyChainWorkerDraftGuardState
}

func (guard *supplyChainWorkerDraftGuard) checkLease() error {
	now := guard.worker.currentTime()
	err := guard.worker.taskRepository.RevalidateSupplyChainTaskLease(guard.ctx, guard.tenantID, guard.taskID, guard.leaseToken, now)
	if err != nil {
		if errors.Is(err, repository.ErrSupplyChainTaskAuthorizationRevoked) {
			guard.state.authorizationRevoked = true
		} else if errors.Is(err, repository.ErrSupplyChainTaskUnavailable) {
			guard.state.leaseLost = true
		}
	}
	return err
}

func (guard *supplyChainWorkerDraftGuard) ReauthorizeSupplyChainSource(ctx context.Context, tenantID uint, accountID string, systemMessageID uint64) (*model.MessageHub, error) {
	if err := guard.checkLease(); err != nil {
		return nil, err
	}
	source, err := guard.baseAuthorizer.ReauthorizeSupplyChainSource(ctx, tenantID, accountID, systemMessageID)
	if err != nil {
		if errors.Is(err, repository.ErrSupplyChainExtractionSourceUnavailable) {
			guard.state.sourceUnavailable = true
		} else {
			guard.state.sourceLoadFailed = true
		}
		return nil, err
	}
	validSource := false
	if systemMessageID == guard.task.SystemMessageID {
		validSource = supplyChainTaskWorkerSourceValid(source, tenantID, guard.task)
	} else {
		validSource = supplyChainTaskWorkerContextSourceValid(source, tenantID, guard.task, guard.contextMessages)
	}
	if !validSource {
		guard.state.sourceUnavailable = true
		return nil, repository.ErrSupplyChainExtractionSourceUnavailable
	}
	return source, nil
}

type supplyChainWorkerDraftWriterGuard struct {
	guard *supplyChainWorkerDraftGuard
	base  SupplyChainDraftWriter
}

func (writer *supplyChainWorkerDraftWriterGuard) SaveNormalizedSupplyChainDraft(ctx context.Context, tenantID uint, draft repository.SupplyChainDraftWrite) (*model.SupplyChainItem, error) {
	if err := writer.guard.checkLease(); err != nil {
		return nil, err
	}
	return writer.base.SaveNormalizedSupplyChainDraft(ctx, tenantID, draft)
}

func supplyChainExtractionEnvEnabled(value string) bool {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "1", "true", "on", "yes", "enabled":
		return true
	default:
		return false
	}
}

func supplyChainExtractionEnvInt(name string, fallback, minimum, maximum int) int {
	raw := strings.TrimSpace(os.Getenv(name))
	if raw == "" {
		return fallback
	}
	parsed, err := strconv.Atoi(raw)
	if err != nil || parsed < minimum || parsed > maximum {
		return fallback
	}
	return parsed
}
