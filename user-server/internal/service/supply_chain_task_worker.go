package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"time"

	"gorm.io/gorm"

	"hivemtk-user/internal/aiagent/llm"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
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
	SupplyChainExtractionWorkerStatusSkipped         = "skipped"
	SupplyChainExtractionWorkerStatusLeaseLost       = "lease_lost"
)

type SupplyChainExtractionWorkerConfig struct {
	Enabled       bool
	ModelVersion  string
	LeaseDuration time.Duration
	ModelTimeout  time.Duration
	MaxAttempts   uint
	Now           func() time.Time
}

type SupplyChainExtractionWorkerDependencies struct {
	TaskRepository   repository.SupplyChainTaskWorkerRepository
	SourceAuthorizer SupplyChainDraftSourceAuthorizer
	DraftWriter      SupplyChainDraftWriter
	Model            SupplyChainExtractionModel
	Config           SupplyChainExtractionWorkerConfig
}

type SupplyChainExtractionWorker struct {
	taskRepository   repository.SupplyChainTaskWorkerRepository
	sourceAuthorizer SupplyChainDraftSourceAuthorizer
	draftWriter      SupplyChainDraftWriter
	model            SupplyChainExtractionModel
	enabled          bool
	modelVersion     string
	leaseDuration    time.Duration
	modelTimeout     time.Duration
	maxAttempts      uint
	now              func() time.Time
}

type SupplyChainExtractionWorkerResult struct {
	TaskID           string
	Status           string
	FailureCode      string
	Attempts         uint
	ModelVersion     string
	ItemIDs          []string
	ItemCount        int
	ReusedExtraction bool
	Retryable        bool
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
		config.LeaseDuration = 2 * time.Minute
	}
	if config.ModelTimeout <= 0 {
		config.ModelTimeout = 30 * time.Second
	}
	if config.MaxAttempts == 0 {
		config.MaxAttempts = 3
	}
	if config.Now == nil {
		config.Now = time.Now
	}
	enabled := config.Enabled && dependencies.TaskRepository != nil && dependencies.SourceAuthorizer != nil &&
		dependencies.DraftWriter != nil && dependencies.Model != nil
	return &SupplyChainExtractionWorker{
		taskRepository:   dependencies.TaskRepository,
		sourceAuthorizer: dependencies.SourceAuthorizer,
		draftWriter:      dependencies.DraftWriter,
		model:            dependencies.Model,
		enabled:          enabled,
		modelVersion:     strings.TrimSpace(config.ModelVersion),
		leaseDuration:    config.LeaseDuration,
		modelTimeout:     config.ModelTimeout,
		maxAttempts:      config.MaxAttempts,
		now:              config.Now,
	}
}

func NewSupplyChainExtractionWorkerFromDB(database *gorm.DB, model SupplyChainExtractionModel, config SupplyChainExtractionWorkerConfig) *SupplyChainExtractionWorker {
	return NewSupplyChainExtractionWorker(SupplyChainExtractionWorkerDependencies{
		TaskRepository:   repository.NewSupplyChainTaskWorkerRepositoryWithDB(database),
		SourceAuthorizer: repository.NewSupplyChainExtractionSourceStoreWithDB(database),
		DraftWriter:      repository.NewSupplyChainDraftRepositoryWithDB(database),
		Model:            model,
		Config:           config,
	})
}

func SupplyChainExtractionWorkerConfigFromEnv() SupplyChainExtractionWorkerConfig {
	return SupplyChainExtractionWorkerConfig{
		Enabled:       supplyChainExtractionEnvEnabled(os.Getenv("SUPPLY_CHAIN_EXTRACTION_ENABLED")),
		ModelVersion:  strings.TrimSpace(os.Getenv("SUPPLY_CHAIN_EXTRACTION_MODEL_VERSION")),
		LeaseDuration: time.Duration(supplyChainExtractionEnvInt("SUPPLY_CHAIN_EXTRACTION_LEASE_SECONDS", 120, 1, 3600)) * time.Second,
		ModelTimeout:  time.Duration(supplyChainExtractionEnvInt("SUPPLY_CHAIN_EXTRACTION_TIMEOUT_MS", 30000, 100, 600000)) * time.Millisecond,
		MaxAttempts:   uint(supplyChainExtractionEnvInt("SUPPLY_CHAIN_EXTRACTION_MAX_ATTEMPTS", 3, 1, 20)),
	}
}

func NewProductionSupplyChainExtractionWorker(database *gorm.DB) *SupplyChainExtractionWorker {
	config := SupplyChainExtractionWorkerConfigFromEnv()
	modelVersion := strings.TrimSpace(config.ModelVersion)
	if database == nil || !config.Enabled || modelVersion == "" {
		return NewSupplyChainExtractionWorker(SupplyChainExtractionWorkerDependencies{Config: SupplyChainExtractionWorkerConfig{Enabled: false}})
	}
	dispatcher := llm.GetGlobalDispatcher()
	if dispatcher == nil || len(dispatcher.GetEnabledProviderNames()) == 0 {
		return NewSupplyChainExtractionWorker(SupplyChainExtractionWorkerDependencies{Config: SupplyChainExtractionWorkerConfig{Enabled: false}})
	}
	model := NewSupplyChainExtractionLLMModel(modelVersion, strings.TrimSpace(os.Getenv("SUPPLY_CHAIN_EXTRACTION_MODEL")), dispatcher)
	return NewSupplyChainExtractionWorkerFromDB(database, model, config)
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
		return &SupplyChainExtractionWorkerResult{TaskID: taskID, Status: SupplyChainExtractionWorkerStatusSkipped}, nil
	}
	if task.ID != taskID || task.TenantID != tenantID {
		return nil, ErrSupplyChainExtractionWorkerUnavailable
	}
	result := &SupplyChainExtractionWorkerResult{TaskID: task.ID, Status: task.Status, Attempts: task.Attempts}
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
		normalized, buildFailure := buildSupplyChainTaskDrafts(task, source, modelVersion, payload)
		if buildFailure != "" {
			return worker.failClaimedTask(ctx, tenantID, task, result, false, buildFailure)
		}
		drafts = normalized
		result.ModelVersion = modelVersion
		result.ReusedExtraction = true
	} else {
		output, modelErr := worker.callModel(ctx, task, source)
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
		normalized, buildFailure := buildSupplyChainTaskDrafts(task, source, modelVersion, payload)
		if buildFailure != "" {
			return worker.failClaimedTask(ctx, tenantID, task, result, false, buildFailure)
		}
		if err := worker.revalidateTaskLease(ctx, tenantID, task); err != nil {
			return worker.handleLeaseRevalidationFailure(ctx, tenantID, task, result, err)
		}
		encoded, marshalErr := json.Marshal(payload)
		if marshalErr != nil {
			return worker.failClaimedTask(ctx, tenantID, task, result, false, SupplyChainExtractionFailureModelOutputInvalid)
		}
		saved, saveErr := worker.taskRepository.SaveSupplyChainExtractionResult(ctx, tenantID, taskID, task.LeaseToken, modelVersion, string(encoded), worker.currentTime())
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
			reusedDrafts, reuseFailure := buildSupplyChainTaskDrafts(task, source, savedVersion, savedPayload)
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
	}
	if err := worker.revalidateTaskLease(ctx, tenantID, task); err != nil {
		return worker.handleLeaseRevalidationFailure(ctx, tenantID, task, result, err)
	}
	if _, failureCode, sourceErr := worker.authorizeTaskSource(ctx, tenantID, task); failureCode == SupplyChainExtractionFailureSourceUnavailable {
		return worker.cancelClaimedTask(ctx, tenantID, task, result, failureCode)
	} else if sourceErr != nil {
		return worker.failClaimedTask(ctx, tenantID, task, result, true, SupplyChainExtractionFailureSourceLoadFailed)
	}
	guard := &supplyChainWorkerDraftGuard{
		worker: worker, ctx: ctx, tenantID: tenantID, taskID: task.ID, leaseToken: task.LeaseToken,
		task: task, baseAuthorizer: worker.sourceAuthorizer,
		state: &supplyChainWorkerDraftGuardState{},
	}
	persistence := NewSupplyChainDraftPersistenceService(guard, &supplyChainWorkerDraftWriterGuard{guard: guard, base: worker.draftWriter})
	result.ItemIDs = make([]string, 0, len(drafts))
	for _, draft := range drafts {
		item, persistErr := persistence.PersistNormalizedDraft(ctx, tenantID, draft)
		if persistErr != nil {
			if guard.state.leaseLost || errors.Is(persistErr, repository.ErrSupplyChainTaskUnavailable) {
				return supplyChainExtractionLeaseLostResult(result, persistErr)
			}
			if guard.state.authorizationRevoked || errors.Is(persistErr, repository.ErrSupplyChainTaskAuthorizationRevoked) {
				result.Status = "cancelled"
				result.FailureCode = SupplyChainExtractionFailureAuthorizationRevoked
				result.Retryable = false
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
	if _, failureCode, sourceErr := worker.authorizeTaskSource(ctx, tenantID, task); failureCode == SupplyChainExtractionFailureSourceUnavailable {
		return worker.cancelClaimedTask(ctx, tenantID, task, result, failureCode)
	} else if sourceErr != nil {
		return worker.failClaimedTask(ctx, tenantID, task, result, true, SupplyChainExtractionFailureSourceLoadFailed)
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

func supplyChainTaskWorkerSourceValid(source *model.MessageHub, tenantID uint, task *model.SupplyChainTask) bool {
	if source == nil || task == nil || tenantID == 0 || source.TenantID != tenantID || source.ID == 0 ||
		uint64(source.ID) != task.SystemMessageID || source.AccountID != task.ChannelAccountID || source.Direction != "inbound" ||
		source.RecalledAt != nil || strings.TrimSpace(source.Platform) == "" || strings.TrimSpace(source.ConversationID) == "" ||
		strings.TrimSpace(source.SenderID) == "" || strings.TrimSpace(source.Content) == "" ||
		supplyChainSourceOccurredAt(source).IsZero() {
		return false
	}
	return true
}

func (worker *SupplyChainExtractionWorker) callModel(ctx context.Context, task *model.SupplyChainTask, source *model.MessageHub) (SupplyChainExtractionModelOutput, error) {
	input := SupplyChainExtractionModelInput{
		TenantID: task.TenantID, TaskID: task.ID, AgentID: task.AgentID,
		AgentConfigurationVersion: task.ConfigurationVersion,
		Messages: []SupplyChainExtractionModelMessage{{
			ID: uint64(source.ID), Ref: fmt.Sprintf("hub:%d", source.ID),
			AuthorID: source.SenderID, OccurredAt: supplyChainSourceOccurredAt(source), Content: source.Content,
		}},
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
	return result, nil
}

func supplyChainExtractionLeaseLostResult(result *SupplyChainExtractionWorkerResult, err error) (*SupplyChainExtractionWorkerResult, error) {
	result.Status = SupplyChainExtractionWorkerStatusLeaseLost
	result.FailureCode = SupplyChainExtractionWorkerStatusLeaseLost
	result.Retryable = false
	if err == nil {
		return result, ErrSupplyChainExtractionLeaseLost
	}
	return result, errors.Join(ErrSupplyChainExtractionLeaseLost, err)
}

func supplyChainExtractionModelVersionValid(version string) bool {
	return version != "" && len(version) <= 128 && supplyChainTextValid(version)
}

func buildSupplyChainTaskDrafts(task *model.SupplyChainTask, source *model.MessageHub, modelVersion string, payload supplyChainExtractionResultPayload) ([]SupplyChainNormalizedDraft, string) {
	if task == nil || source == nil || !supplyChainExtractionModelVersionValid(modelVersion) {
		return nil, SupplyChainExtractionFailureModelOutputInvalid
	}
	drafts := make([]SupplyChainNormalizedDraft, 0, len(payload.Buyers)+len(payload.Sellers))
	ordinal := uint(1)
	appendDrafts := func(role string, items []SupplyChainExtractionModelItem) bool {
		for _, item := range items {
			fields := SupplyChainDraftFields{
				Title: item.Title, ProductServiceType: item.ProductServiceType, Description: item.Description,
				Price: item.Price, TimeWindow: item.TimeWindow,
			}
			for _, specification := range item.Specifications {
				fields.Specifications = append(fields.Specifications, SupplyChainSpecificationDraft{Name: specification.Name, Value: specification.Value})
			}
			for _, evidence := range item.Evidence {
				fields.Evidence = append(fields.Evidence, SupplyChainFieldEvidenceDraft{Field: evidence.Field, Quote: evidence.Quote})
			}
			var draft SupplyChainNormalizedDraft
			var err error
			if role == model.SupplyChainRoleBuyer {
				draft, err = NormalizeSupplyChainBuyerDraft(SupplyChainBuyerDraftInput{Role: model.SupplyChainRoleBuyer, SupplyChainDraftFields: fields}, *source)
			} else {
				draft, err = NormalizeSupplyChainSellerDraft(SupplyChainSellerDraftInput{Role: model.SupplyChainRoleSeller, SupplyChainDraftFields: fields}, *source)
			}
			if err != nil {
				return false
			}
			draft.TaskID = task.ID
			draft.Ordinal = ordinal
			draft.ModelVersion = modelVersion
			if !validateSupplyChainTaskDraftEvidence(draft, source) {
				return false
			}
			drafts = append(drafts, draft)
			ordinal++
		}
		return true
	}
	if !appendDrafts(model.SupplyChainRoleBuyer, payload.Buyers) {
		return nil, SupplyChainExtractionFailureEvidenceInvalid
	}
	if !appendDrafts(model.SupplyChainRoleSeller, payload.Sellers) {
		return nil, SupplyChainExtractionFailureEvidenceInvalid
	}
	return drafts, ""
}

func validateSupplyChainTaskDraftEvidence(draft SupplyChainNormalizedDraft, source *model.MessageHub) bool {
	if source == nil || draft.Status != supplyChainReviewRequired || draft.TaskID == "" || draft.Ordinal == 0 ||
		draft.ModelVersion == "" || draft.SystemMessageID != uint64(source.ID) || draft.SourceAccountID != source.AccountID ||
		draft.ConversationID != source.ConversationID || draft.Platform != source.Platform || draft.SenderID != source.SenderID ||
		(draft.Role != model.SupplyChainRoleBuyer && draft.Role != model.SupplyChainRoleSeller) || len(draft.Evidence) == 0 {
		return false
	}
	allowedFields := []string{"title", "product_service_type", "description"}
	if draft.Price != "" {
		allowedFields = append(allowedFields, "price")
	}
	if draft.TimeWindow != "" {
		allowedFields = append(allowedFields, "time_window")
	}
	for _, specification := range draft.Specifications {
		if specification.Name == "" || specification.Value == "" {
			return false
		}
		allowedFields = append(allowedFields, "specifications."+specification.Name)
	}
	semanticSource := SupplyChainSemanticMessage{
		ID: uint64(source.ID), TenantID: source.TenantID, Platform: source.Platform,
		AccountID: source.AccountID, ConversationID: source.ConversationID, SenderID: source.SenderID,
		Direction: source.Direction, Content: source.Content, OccurredAt: supplyChainSourceOccurredAt(source),
	}
	for _, evidence := range draft.Evidence {
		validated, err := ValidateSupplyChainSemanticEvidence(SupplyChainSemanticEvidence{
			SourceType: SupplyChainSemanticEvidenceModel, Field: evidence.Field, Quote: evidence.Quote,
			SystemMessageID: evidence.SystemMessageID, MessageRef: evidence.MessageRef,
		}, []SupplyChainSemanticMessage{semanticSource}, allowedFields)
		if err != nil || validated.Field != evidence.Field || validated.Quote != evidence.Quote ||
			validated.SystemMessageID != evidence.SystemMessageID || validated.MessageRef != evidence.MessageRef {
			return false
		}
	}
	return true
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
	worker         *SupplyChainExtractionWorker
	ctx            context.Context
	tenantID       uint
	taskID         string
	leaseToken     string
	task           *model.SupplyChainTask
	baseAuthorizer SupplyChainDraftSourceAuthorizer
	state          *supplyChainWorkerDraftGuardState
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
	if !supplyChainTaskWorkerSourceValid(source, tenantID, guard.task) {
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
