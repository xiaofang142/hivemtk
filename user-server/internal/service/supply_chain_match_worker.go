package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"sort"
	"strconv"
	"strings"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/utils/logger"
	"hivemtk-user/internal/repository"
)

var (
	ErrSupplyChainMatchWorkerDisabled    = errors.New("supply-chain match worker disabled")
	ErrSupplyChainMatchWorkerUnavailable = errors.New("supply-chain match worker unavailable")
)

const (
	SupplyChainMatchWorkerStatusDisabled         = "disabled"
	SupplyChainMatchWorkerFailureRerankFailed    = "model_rerank_failed"
	SupplyChainMatchWorkerFailureRerankInvalid   = "model_rerank_invalid"
	SupplyChainMatchWorkerFailurePermission      = "permission_denied"
	SupplyChainMatchWorkerFailureItemNotCurrent  = "item_not_current"
	SupplyChainMatchWorkerFailureAccountNotReady = "account_not_current"
	SupplyChainMatchWorkerFailureTemplateMissing = "template_unavailable"
	SupplyChainMatchWorkerFailureVisibility      = "visibility_unproven"
	SupplyChainMatchWorkerFailurePublication     = "publication_failed"
	SupplyChainMatchWorkerFailureBinding         = "binding_unavailable"
	SupplyChainMatchWorkerFailureScope           = "scope_unavailable"
)

type SupplyChainMatchingModelResolver interface {
	ResolveSupplyChainMatchingModel(ctx context.Context, tenantID uint, agentID uint64, agentVersion uint) (string, error)
}

type SupplyChainMatchingPromptResolver interface {
	ResolveSupplyChainMatchingPrompt(ctx context.Context, tenantID uint, agentID uint64, agentVersion uint) (string, error)
}

type SupplyChainMatchWorkerConfig struct {
	Enabled                      bool
	Store                        SupplyChainMatchRunStore
	ItemTriggers                 repository.SupplyChainMatchItemTriggerRepository
	Recall                       SupplyChainMatchRecall
	ScopeVerifier                SupplyChainMatchScopeVerifier
	AccessAuthorizer             SupplyChainMatchAccessAuthorizer
	PublicationRepository        repository.SupplyChainNotificationPublicationRepository
	PublicationContextRepository repository.SupplyChainNotificationAccountContextRepository
	VisibilityAuthorizer         SupplyChainNotificationVisibilityAuthorizer
	LiveVerifier                 SupplyChainNotificationLiveVerifier
	Reranker                     SupplyChainMatchReranker
	MatchingModelResolver        SupplyChainMatchingModelResolver
	MatchingPromptResolver       SupplyChainMatchingPromptResolver
	Now                          func() time.Time
}

type SupplyChainMatchRerankCandidate struct {
	PairID            string
	BuyerItemID       string
	BuyerRevision     uint
	SellerItemID      string
	SellerRevision    uint
	FitClass          string
	QualificationJSON string
}

type SupplyChainMatchRerankRequest struct {
	TenantID       uint
	TaskID         string
	ItemID         string
	ItemRevision   uint
	AgentID        uint64
	AgentVersion   uint
	Model          string
	MatchingPrompt string
	Candidates     []SupplyChainMatchRerankCandidate
}

type SupplyChainMatchRerankOrder struct {
	PairID string
	Rank   int
}

type SupplyChainMatchReranker interface {
	RerankSupplyChainMatches(context.Context, SupplyChainMatchRerankRequest) ([]SupplyChainMatchRerankOrder, error)
}

type SupplyChainMatchWorkerPublication struct {
	PairID string
	Result *repository.SupplyChainNotificationPublicationResult
}

type SupplyChainMatchWorkerPairFailure struct {
	PairID      string
	FailureCode string
}

type SupplyChainMatchWorkerResult struct {
	TenantID           uint
	TaskID             string
	ItemID             string
	Status             string
	FailureCode        string
	TriggerStatus      string
	TriggerFailureCode string
	MatchResult        *SupplyChainMatchRunResult
	Publications       []SupplyChainMatchWorkerPublication
	Failures           []SupplyChainMatchWorkerPairFailure
}

type SupplyChainMatchWorker struct {
	config SupplyChainMatchWorkerConfig
}

func NewSupplyChainMatchWorker(config SupplyChainMatchWorkerConfig) *SupplyChainMatchWorker {
	if config.Now == nil {
		config.Now = time.Now
	}
	return &SupplyChainMatchWorker{config: config}
}

func (worker *SupplyChainMatchWorker) RunTaskMatch(ctx context.Context, tenantID uint, taskID string) (*SupplyChainMatchWorkerResult, error) {
	result := &SupplyChainMatchWorkerResult{TenantID: tenantID, TaskID: strings.TrimSpace(taskID), Status: SupplyChainMatchRunStatusTechnicalFailure}
	if worker == nil || !worker.config.Enabled {
		result.Status = SupplyChainMatchWorkerStatusDisabled
		return result, ErrSupplyChainMatchWorkerDisabled
	}
	if worker.config.Store == nil || worker.config.Recall == nil || worker.config.ScopeVerifier == nil ||
		worker.config.AccessAuthorizer == nil || worker.config.PublicationRepository == nil ||
		worker.config.PublicationContextRepository == nil || worker.config.VisibilityAuthorizer == nil ||
		worker.config.Now == nil {
		result.FailureCode = SupplyChainMatchRunFailureServiceUnavailable
		return result, ErrSupplyChainMatchWorkerUnavailable
	}
	if !supplyChainMatchRunTenantContext(ctx, tenantID) {
		result.Status = SupplyChainMatchRunStatusPermissionDenied
		result.FailureCode = SupplyChainMatchRunFailureTenantDenied
		return result, nil
	}
	now := worker.config.Now().UTC()
	runtimeService := NewSupplyChainMatchRuntimeService(
		worker.config.Store, worker.config.Recall, worker.config.ScopeVerifier, worker.config.AccessAuthorizer, worker.config.Now,
	)
	matchResult, err := runtimeService.RunTaskMatch(ctx, tenantID, taskID)
	if err != nil {
		result.FailureCode = SupplyChainMatchRunFailureServiceUnavailable
		return result, err
	}
	result.MatchResult = matchResult
	worker.applyMatchPublications(ctx, tenantID, result.TaskID, result, matchResult, now)
	return result, nil
}

func (worker *SupplyChainMatchWorker) applyMatchPublications(ctx context.Context, tenantID uint, rerankTaskID string, result *SupplyChainMatchWorkerResult, matchResult *SupplyChainMatchRunResult, now time.Time) {
	if matchResult == nil {
		result.Status = SupplyChainMatchRunStatusTechnicalFailure
		result.FailureCode = SupplyChainMatchRunFailureServiceUnavailable
		return
	}
	result.Status = matchResult.Status
	result.FailureCode = matchResult.FailureCode
	if matchResult.Status != SupplyChainMatchRunStatusMatched && matchResult.Status != SupplyChainMatchRunStatusPendingConfirmation {
		return
	}
	if len(matchResult.Pairs) == 0 {
		return
	}
	pairs := append([]SupplyChainMatchPairResult(nil), matchResult.Pairs...)
	if worker.config.Reranker != nil {
		matchingModel := ""
		if worker.config.MatchingModelResolver != nil {
			resolvedModel, resolveErr := worker.config.MatchingModelResolver.ResolveSupplyChainMatchingModel(ctx, tenantID, matchResult.AgentID, matchResult.AgentVersion)
			if resolveErr != nil {
				result.Status = SupplyChainMatchRunStatusTechnicalFailure
				result.FailureCode = SupplyChainMatchWorkerFailureRerankFailed
				return
			}
			matchingModel = strings.TrimSpace(resolvedModel)
		}
		if worker.config.MatchingModelResolver == nil || matchingModel != "" {
			matchingPrompt := ""
			if worker.config.MatchingPromptResolver != nil {
				resolvedPrompt, promptErr := worker.config.MatchingPromptResolver.ResolveSupplyChainMatchingPrompt(ctx, tenantID, matchResult.AgentID, matchResult.AgentVersion)
				if promptErr != nil {
					result.Status = SupplyChainMatchRunStatusTechnicalFailure
					result.FailureCode = SupplyChainMatchWorkerFailureRerankFailed
					return
				}
				matchingPrompt = strings.TrimSpace(resolvedPrompt)
			}
			ordered, rerankFailure := worker.rerankPairsForMatch(ctx, tenantID, rerankTaskID, matchResult, matchingModel, matchingPrompt, pairs)
			if rerankFailure != "" {
				result.Status = SupplyChainMatchRunStatusTechnicalFailure
				result.FailureCode = rerankFailure
				return
			}
			pairs = ordered
		}
	}
	for _, pair := range pairs {
		publication, failureCode := worker.publishPair(ctx, tenantID, rerankTaskID, matchResult, pair, now)
		if failureCode != "" {
			result.Failures = append(result.Failures, SupplyChainMatchWorkerPairFailure{PairID: pair.PairID, FailureCode: failureCode})
			continue
		}
		result.Publications = append(result.Publications, SupplyChainMatchWorkerPublication{PairID: pair.PairID, Result: publication})
	}
	if len(result.Failures) > 0 && len(result.Publications) == 0 {
		result.Status = SupplyChainMatchRunStatusTechnicalFailure
		result.FailureCode = result.Failures[0].FailureCode
	}
}

func (worker *SupplyChainMatchWorker) RunDueItemMatches(ctx context.Context, tenantID uint, limit int) ([]*SupplyChainMatchWorkerResult, error) {
	if worker == nil || !worker.config.Enabled {
		return nil, ErrSupplyChainMatchWorkerDisabled
	}
	if worker.config.Store == nil || worker.config.ItemTriggers == nil || worker.config.Recall == nil || worker.config.ScopeVerifier == nil ||
		worker.config.AccessAuthorizer == nil || worker.config.PublicationRepository == nil ||
		worker.config.PublicationContextRepository == nil || worker.config.VisibilityAuthorizer == nil ||
		worker.config.Now == nil || limit <= 0 {
		return nil, ErrSupplyChainMatchWorkerUnavailable
	}
	if !supplyChainMatchRunTenantContext(ctx, tenantID) {
		return nil, ErrSupplyChainMatchWorkerUnavailable
	}
	now := worker.config.Now().UTC()
	triggers, err := worker.config.ItemTriggers.ClaimDueSupplyChainMatchItemTriggers(ctx, tenantID, limit, now)
	if err != nil {
		return nil, err
	}
	results := make([]*SupplyChainMatchWorkerResult, 0, len(triggers))
	for _, trigger := range triggers {
		if ctx.Err() != nil {
			break
		}
		results = append(results, worker.runItemTrigger(ctx, tenantID, trigger, now))
	}
	return results, nil
}

func (worker *SupplyChainMatchWorker) runItemTrigger(ctx context.Context, tenantID uint, trigger model.SupplyChainMatchItemTrigger, now time.Time) *SupplyChainMatchWorkerResult {
	result := &SupplyChainMatchWorkerResult{TenantID: tenantID, ItemID: trigger.ItemID, Status: SupplyChainMatchRunStatusTechnicalFailure}
	stored, err := worker.config.Store.LoadSupplyChainMatchStoredItem(ctx, tenantID, trigger.ItemID)
	if err != nil {
		if errors.Is(err, repository.ErrSupplyChainMatchRunNotFound) || errors.Is(err, repository.ErrSupplyChainMatchRunInvalid) {
			result.FailureCode = SupplyChainMatchWorkerFailureItemNotCurrent
			return worker.finishItemTrigger(ctx, tenantID, trigger, model.SupplyChainMatchItemTriggerStatusRetryable, SupplyChainMatchWorkerFailureItemNotCurrent, now, result)
		}
		result.FailureCode = SupplyChainMatchRunFailureServiceUnavailable
		return worker.finishItemTrigger(ctx, tenantID, trigger, model.SupplyChainMatchItemTriggerStatusRetryable, SupplyChainMatchRunFailureServiceUnavailable, now, result)
	}
	if stored == nil || stored.Item.TenantID != tenantID || stored.Item.ID != trigger.ItemID {
		result.FailureCode = SupplyChainMatchWorkerFailureItemNotCurrent
		return worker.finishItemTrigger(ctx, tenantID, trigger, model.SupplyChainMatchItemTriggerStatusRetryable, SupplyChainMatchWorkerFailureItemNotCurrent, now, result)
	}
	visibleRevision := repository.SupplyChainItemVisibleRevision(stored.Item)
	if visibleRevision == 0 || stored.Revision.TenantID != tenantID || stored.Revision.ItemID != stored.Item.ID || stored.Revision.Revision != visibleRevision {
		result.FailureCode = SupplyChainMatchWorkerFailureItemNotCurrent
		return worker.finishItemTrigger(ctx, tenantID, trigger, model.SupplyChainMatchItemTriggerStatusRetryable, SupplyChainMatchWorkerFailureItemNotCurrent, now, result)
	}
	if visibleRevision != trigger.ItemRevision {
		result.Status = SupplyChainMatchRunStatusNoMatch
		result.FailureCode = SupplyChainMatchRunFailureStaleRevision
		return worker.finishItemTrigger(ctx, tenantID, trigger, model.SupplyChainMatchItemTriggerStatusCompleted, "", now, result)
	}
	if reason := supplyChainMatchRuntimeStoredItemStateReason(stored, tenantID, now); reason != "" {
		if _, invalidateErr := worker.config.Store.InvalidateSupplyChainMatchPairs(ctx, repository.SupplyChainMatchPairInvalidation{
			TenantID: tenantID, ItemID: trigger.ItemID, Reason: reason, Now: now,
		}); invalidateErr != nil {
			result.FailureCode = SupplyChainMatchRunFailureServiceUnavailable
			return worker.finishItemTrigger(ctx, tenantID, trigger, model.SupplyChainMatchItemTriggerStatusRetryable, SupplyChainMatchRunFailureServiceUnavailable, now, result)
		}
		result.Status = SupplyChainMatchRunStatusNoMatch
		result.FailureCode = reason
		return worker.finishItemTrigger(ctx, tenantID, trigger, model.SupplyChainMatchItemTriggerStatusCompleted, "", now, result)
	}
	authorization, resolveErr := worker.config.ItemTriggers.ResolveSupplyChainMatchItemAuthorization(ctx, tenantID, trigger.ItemID, trigger.ItemRevision, now)
	if resolveErr != nil {
		switch {
		case errors.Is(resolveErr, repository.ErrSupplyChainMatchItemRevisionStale):
			result.Status = SupplyChainMatchRunStatusNoMatch
			result.FailureCode = SupplyChainMatchRunFailureStaleRevision
			return worker.finishItemTrigger(ctx, tenantID, trigger, model.SupplyChainMatchItemTriggerStatusCompleted, "", now, result)
		case errors.Is(resolveErr, repository.ErrSupplyChainMatchItemBindingUnavailable):
			result.FailureCode = SupplyChainMatchWorkerFailureBinding
			return worker.finishItemTrigger(ctx, tenantID, trigger, model.SupplyChainMatchItemTriggerStatusRetryable, SupplyChainMatchWorkerFailureBinding, now, result)
		case errors.Is(resolveErr, repository.ErrSupplyChainMatchItemScopeUnavailable):
			result.FailureCode = SupplyChainMatchWorkerFailureScope
			return worker.finishItemTrigger(ctx, tenantID, trigger, model.SupplyChainMatchItemTriggerStatusRetryable, SupplyChainMatchWorkerFailureScope, now, result)
		case errors.Is(resolveErr, repository.ErrSupplyChainMatchRunNotFound), errors.Is(resolveErr, repository.ErrSupplyChainMatchRunInvalid), errors.Is(resolveErr, repository.ErrSupplyChainMatchItemNotCurrent):
			result.FailureCode = SupplyChainMatchWorkerFailureItemNotCurrent
			return worker.finishItemTrigger(ctx, tenantID, trigger, model.SupplyChainMatchItemTriggerStatusRetryable, SupplyChainMatchWorkerFailureItemNotCurrent, now, result)
		default:
			result.FailureCode = SupplyChainMatchRunFailureServiceUnavailable
			return worker.finishItemTrigger(ctx, tenantID, trigger, model.SupplyChainMatchItemTriggerStatusRetryable, SupplyChainMatchRunFailureServiceUnavailable, now, result)
		}
	}
	runtimeService := NewSupplyChainMatchRuntimeService(
		worker.config.Store, worker.config.Recall, worker.config.ScopeVerifier, worker.config.AccessAuthorizer, worker.config.Now,
	)
	matchResult, err := runtimeService.RunItemMatch(ctx, tenantID, trigger.ItemID, trigger.ItemRevision, authorization)
	if err != nil {
		result.FailureCode = SupplyChainMatchRunFailureServiceUnavailable
		return worker.finishItemTrigger(ctx, tenantID, trigger, model.SupplyChainMatchItemTriggerStatusRetryable, SupplyChainMatchRunFailureServiceUnavailable, now, result)
	}
	result.MatchResult = matchResult
	worker.applyMatchPublications(ctx, tenantID, "", result, matchResult, now)
	if result.Status == SupplyChainMatchRunStatusTechnicalFailure {
		failureCode := strings.TrimSpace(result.FailureCode)
		if failureCode == "" {
			failureCode = SupplyChainMatchRunFailureTechnicalFailure
		}
		return worker.finishItemTrigger(ctx, tenantID, trigger, model.SupplyChainMatchItemTriggerStatusRetryable, failureCode, now, result)
	}
	if result.Status == SupplyChainMatchRunStatusPermissionDenied {
		failureCode := strings.TrimSpace(result.FailureCode)
		switch failureCode {
		case SupplyChainMatchRunFailureScopeDenied, SupplyChainMatchRunFailureScopeAccountDenied:
			result.FailureCode = SupplyChainMatchWorkerFailureScope
			return worker.finishItemTrigger(ctx, tenantID, trigger, model.SupplyChainMatchItemTriggerStatusRetryable, SupplyChainMatchWorkerFailureScope, now, result)
		case SupplyChainMatchRunFailureAuthorizationUnavailable:
			return worker.finishItemTrigger(ctx, tenantID, trigger, model.SupplyChainMatchItemTriggerStatusRetryable, SupplyChainMatchRunFailureAuthorizationUnavailable, now, result)
		default:
			if failureCode == "" {
				failureCode = SupplyChainMatchRunFailureItemAuthorizationDenied
			}
			result.FailureCode = failureCode
			return worker.finishItemTrigger(ctx, tenantID, trigger, model.SupplyChainMatchItemTriggerStatusCompleted, "", now, result)
		}
	}
	if len(result.Failures) > 0 {
		failureCode := strings.TrimSpace(result.Failures[0].FailureCode)
		if failureCode == "" {
			failureCode = SupplyChainMatchWorkerFailurePublication
		}
		result.FailureCode = failureCode
		return worker.finishItemTrigger(ctx, tenantID, trigger, model.SupplyChainMatchItemTriggerStatusRetryable, failureCode, now, result)
	}
	return worker.finishItemTrigger(ctx, tenantID, trigger, model.SupplyChainMatchItemTriggerStatusCompleted, "", now, result)
}

func (worker *SupplyChainMatchWorker) finishItemTrigger(ctx context.Context, tenantID uint, trigger model.SupplyChainMatchItemTrigger, status, failureCode string, now time.Time, result *SupplyChainMatchWorkerResult) *SupplyChainMatchWorkerResult {
	failureCode = strings.TrimSpace(failureCode)
	if status == model.SupplyChainMatchItemTriggerStatusCompleted {
		failureCode = ""
	}
	finalStatus := status
	if finalStatus == model.SupplyChainMatchItemTriggerStatusRetryable && trigger.Attempts >= model.SupplyChainMatchItemTriggerMaxAttempts {
		finalStatus = model.SupplyChainMatchItemTriggerStatusExhausted
	}
	if len(failureCode) > 64 {
		failureCode = failureCode[:64]
	}
	if _, err := worker.config.ItemTriggers.RecordSupplyChainMatchItemTriggerOutcome(
		ctx, tenantID, trigger.ItemID, trigger.ItemRevision, trigger.Attempts, finalStatus, failureCode, now,
	); err != nil {
		result.Status = SupplyChainMatchRunStatusTechnicalFailure
		if result.FailureCode == "" {
			result.FailureCode = SupplyChainMatchRunFailureServiceUnavailable
		}
	}
	result.TriggerStatus = finalStatus
	result.TriggerFailureCode = failureCode
	return result
}

func (worker *SupplyChainMatchWorker) rerankPairs(ctx context.Context, tenantID uint, taskID string, pairs []SupplyChainMatchPairResult, triggers []SupplyChainMatchTriggerResult) ([]SupplyChainMatchPairResult, string) {
	return worker.rerankPairsWithContext(ctx, SupplyChainMatchRerankRequest{TenantID: tenantID, TaskID: taskID}, pairs, triggers)
}

func (worker *SupplyChainMatchWorker) rerankPairsForMatch(ctx context.Context, tenantID uint, taskID string, matchResult *SupplyChainMatchRunResult, matchingModel, matchingPrompt string, pairs []SupplyChainMatchPairResult) ([]SupplyChainMatchPairResult, string) {
	request := SupplyChainMatchRerankRequest{
		TenantID: tenantID, TaskID: taskID, Model: strings.TrimSpace(matchingModel), MatchingPrompt: strings.TrimSpace(matchingPrompt),
	}
	if matchResult != nil {
		request.AgentID = matchResult.AgentID
		request.AgentVersion = matchResult.AgentVersion
		if request.TaskID == "" {
			request.ItemID = matchResult.ItemID
			if len(matchResult.Triggers) > 0 && matchResult.Triggers[0].Revision > 0 {
				request.ItemRevision = uint(matchResult.Triggers[0].Revision)
			}
		}
		return worker.rerankPairsWithContext(ctx, request, pairs, matchResult.Triggers)
	}
	return worker.rerankPairsWithContext(ctx, request, pairs, nil)
}

func (worker *SupplyChainMatchWorker) rerankPairsWithContext(ctx context.Context, request SupplyChainMatchRerankRequest, pairs []SupplyChainMatchPairResult, triggers []SupplyChainMatchTriggerResult) ([]SupplyChainMatchPairResult, string) {
	candidates := make([]SupplyChainMatchRerankCandidate, 0, len(pairs))
	for _, pair := range pairs {
		candidates = append(candidates, SupplyChainMatchRerankCandidate{
			PairID: pair.PairID, BuyerItemID: pair.BuyerItemID, BuyerRevision: pair.BuyerRevision,
			SellerItemID: pair.SellerItemID, SellerRevision: pair.SellerRevision,
			FitClass: pair.FitClass, QualificationJSON: pair.QualificationJSON,
		})
	}
	request.Candidates = candidates
	orders, err := worker.config.Reranker.RerankSupplyChainMatches(ctx, request)
	if err != nil {
		if errors.Is(err, ErrSupplyChainMatchRerankOutputInvalid) || errors.Is(err, ErrSupplyChainMatchRerankInvalid) {
			return nil, SupplyChainMatchWorkerFailureRerankInvalid
		}
		return nil, SupplyChainMatchWorkerFailureRerankFailed
	}
	if len(orders) != len(candidates) {
		return nil, SupplyChainMatchWorkerFailureRerankInvalid
	}
	ranks := make(map[string]int, len(orders))
	for _, order := range orders {
		if strings.TrimSpace(order.PairID) == "" || order.Rank <= 0 {
			return nil, SupplyChainMatchWorkerFailureRerankInvalid
		}
		if _, exists := ranks[order.PairID]; exists {
			return nil, SupplyChainMatchWorkerFailureRerankInvalid
		}
		ranks[order.PairID] = order.Rank
	}
	pairByID := make(map[string]SupplyChainMatchPairResult, len(pairs))
	for _, pair := range pairs {
		if _, exists := pairByID[pair.PairID]; exists {
			return nil, SupplyChainMatchWorkerFailureRerankInvalid
		}
		pairByID[pair.PairID] = pair
		if _, exists := ranks[pair.PairID]; !exists {
			return nil, SupplyChainMatchWorkerFailureRerankInvalid
		}
	}
	fitOrderByPair := make(map[string]int, len(pairs))
	evaluationByPairID := make(map[string]SupplyChainMatchEvaluation, len(pairs))
	for _, pair := range pairs {
		evaluation, err := supplyChainMatchPairEvaluation(pair)
		if err != nil {
			return nil, SupplyChainMatchWorkerFailureRerankInvalid
		}
		fitOrder, validFit := supplyChainMatchWorkerFitOrder(pair.FitClass)
		if !validFit || supplyChainMatchRuntimeFitClass(evaluation.RankingGroup) != pair.FitClass {
			return nil, SupplyChainMatchWorkerFailureRerankInvalid
		}
		fitOrderByPair[pair.PairID] = fitOrder
		evaluationByPairID[pair.PairID] = evaluation
	}
	type candidatePriority struct {
		triggerIndex int
		role         string
		evaluation   SupplyChainMatchEvaluation
	}
	priorityByPairID := make(map[string]candidatePriority, len(pairs))
	for triggerIndex, trigger := range triggers {
		for _, candidate := range trigger.Candidates {
			if !candidate.Publishable {
				continue
			}
			if _, exists := pairByID[candidate.PairID]; !exists {
				continue
			}
			pair := pairByID[candidate.PairID]
			if candidate.Evaluation == nil || supplyChainMatchRuntimeFitClass(candidate.Evaluation.RankingGroup) != pair.FitClass ||
				candidate.BuyerItemID != pair.BuyerItemID || candidate.BuyerRevision != pair.BuyerRevision ||
				candidate.SellerItemID != pair.SellerItemID || candidate.SellerRevision != pair.SellerRevision ||
				candidate.Evaluation.BuyerItemID != pair.BuyerItemID || candidate.Evaluation.BuyerRevision != int64(pair.BuyerRevision) ||
				candidate.Evaluation.SellerItemID != pair.SellerItemID || candidate.Evaluation.SellerRevision != int64(pair.SellerRevision) {
				return nil, SupplyChainMatchWorkerFailureRerankInvalid
			}
			if _, exists := priorityByPairID[pair.PairID]; !exists {
				priorityByPairID[pair.PairID] = candidatePriority{
					triggerIndex: triggerIndex,
					role:         trigger.Role,
					evaluation:   evaluationByPairID[pair.PairID],
				}
			}
		}
	}
	if len(priorityByPairID) != len(pairs) {
		return nil, SupplyChainMatchWorkerFailureRerankInvalid
	}
	priceDimensionOrder := make(map[string]int)
	for _, priority := range priorityByPairID {
		dimension := supplyChainMatchWorkerPriceDimension(priority.role, priority.evaluation)
		if dimension == "" {
			continue
		}
		if order, exists := priceDimensionOrder[dimension]; !exists || priority.triggerIndex < order {
			priceDimensionOrder[dimension] = priority.triggerIndex
		}
	}
	result := append([]SupplyChainMatchPairResult(nil), pairs...)
	sort.SliceStable(result, func(firstIndex, secondIndex int) bool {
		firstPair, secondPair := result[firstIndex], result[secondIndex]
		if fitOrderByPair[firstPair.PairID] != fitOrderByPair[secondPair.PairID] {
			return fitOrderByPair[firstPair.PairID] < fitOrderByPair[secondPair.PairID]
		}
		firstPriority, secondPriority := priorityByPairID[firstPair.PairID], priorityByPairID[secondPair.PairID]
		if firstPriority.evaluation.Price.Comparable != secondPriority.evaluation.Price.Comparable {
			return firstPriority.evaluation.Price.Comparable
		}
		firstPriceDimension := supplyChainMatchWorkerPriceDimension(firstPriority.role, firstPriority.evaluation)
		secondPriceDimension := supplyChainMatchWorkerPriceDimension(secondPriority.role, secondPriority.evaluation)
		if firstPriceDimension != secondPriceDimension {
			firstDimensionOrder := firstPriority.triggerIndex
			if order, exists := priceDimensionOrder[firstPriceDimension]; exists {
				firstDimensionOrder = order
			}
			secondDimensionOrder := secondPriority.triggerIndex
			if order, exists := priceDimensionOrder[secondPriceDimension]; exists {
				secondDimensionOrder = order
			}
			if firstDimensionOrder != secondDimensionOrder {
				return firstDimensionOrder < secondDimensionOrder
			}
			return firstPriceDimension < secondPriceDimension
		}
		if firstPriority.role == secondPriority.role && firstPriceDimension != "" {
			if priceOrder := supplyChainMatchWorkerPricePriority(firstPriority.role, firstPriority.evaluation, secondPriority.evaluation); priceOrder != 0 {
				return priceOrder < 0
			}
		}
		if firstPriority.triggerIndex != secondPriority.triggerIndex {
			return firstPriority.triggerIndex < secondPriority.triggerIndex
		}
		if ranks[firstPair.PairID] != ranks[secondPair.PairID] {
			return ranks[firstPair.PairID] < ranks[secondPair.PairID]
		}
		return firstPair.PairID < secondPair.PairID
	})
	return result, ""
}

func supplyChainMatchWorkerPriceDimension(role string, evaluation SupplyChainMatchEvaluation) string {
	if !evaluation.Price.Comparable {
		return ""
	}
	return strings.ToLower(strings.Join([]string{
		role,
		strings.TrimSpace(evaluation.Price.Currency),
		strings.TrimSpace(evaluation.Price.Unit),
		strings.TrimSpace(evaluation.Price.BillingBasis),
	}, "\x00"))
}

func supplyChainMatchWorkerPricePriority(role string, first, second SupplyChainMatchEvaluation) int {
	if first.Price.Comparable != second.Price.Comparable {
		if first.Price.Comparable {
			return -1
		}
		return 1
	}
	if !first.Price.Comparable {
		return 0
	}
	if role == model.SupplyChainRoleSeller {
		firstBudgetFitOrder := supplyChainMatchWorkerBudgetFitOrder(first.Price.WithinBudget)
		secondBudgetFitOrder := supplyChainMatchWorkerBudgetFitOrder(second.Price.WithinBudget)
		if firstBudgetFitOrder != secondBudgetFitOrder {
			return firstBudgetFitOrder - secondBudgetFitOrder
		}
		firstBudget, firstSet := supplyChainMatchRuntimeBuyerBudgetKey(first)
		secondBudget, secondSet := supplyChainMatchRuntimeBuyerBudgetKey(second)
		return supplyChainMatchWorkerCompareDecimalPriority(firstBudget, firstSet, secondBudget, secondSet, true)
	}
	firstPrice, firstSet := supplyChainMatchEvaluationPriceKey(first)
	secondPrice, secondSet := supplyChainMatchEvaluationPriceKey(second)
	return supplyChainMatchWorkerCompareDecimalPriority(firstPrice, firstSet, secondPrice, secondSet, false)
}

func supplyChainMatchWorkerBudgetFitOrder(withinBudget *bool) int {
	if withinBudget == nil {
		return 1
	}
	if *withinBudget {
		return 0
	}
	return 2
}

func supplyChainMatchWorkerCompareDecimalPriority(first *big.Rat, firstSet bool, second *big.Rat, secondSet bool, descending bool) int {
	if firstSet != secondSet {
		if firstSet {
			return -1
		}
		return 1
	}
	if !firstSet || first == nil || second == nil {
		return 0
	}
	comparison := first.Cmp(second)
	if descending {
		return -comparison
	}
	return comparison
}

func supplyChainMatchWorkerFitOrder(fitClass string) (int, bool) {
	switch strings.TrimSpace(fitClass) {
	case "exact":
		return 0, true
	case "partial":
		return 1, true
	case "pending":
		return 2, true
	default:
		return 0, false
	}
}

func supplyChainMatchPairEvaluation(pair SupplyChainMatchPairResult) (SupplyChainMatchEvaluation, error) {
	var evaluation SupplyChainMatchEvaluation
	if strings.TrimSpace(pair.QualificationJSON) == "" {
		return evaluation, errors.New("qualification is empty")
	}
	if err := json.Unmarshal([]byte(pair.QualificationJSON), &evaluation); err != nil {
		return evaluation, err
	}
	if evaluation.BuyerItemID != pair.BuyerItemID || evaluation.BuyerRevision != int64(pair.BuyerRevision) ||
		evaluation.SellerItemID != pair.SellerItemID || evaluation.SellerRevision != int64(pair.SellerRevision) ||
		supplyChainMatchRuntimeFitClass(evaluation.RankingGroup) != pair.FitClass {
		return evaluation, errors.New("qualification does not match pair")
	}
	return evaluation, nil
}

func (worker *SupplyChainMatchWorker) publishPair(ctx context.Context, tenantID uint, taskID string, matchResult *SupplyChainMatchRunResult, pair SupplyChainMatchPairResult, now time.Time) (*repository.SupplyChainNotificationPublicationResult, string) {
	if strings.TrimSpace(pair.PairID) == "" || strings.TrimSpace(pair.BuyerItemID) == "" || strings.TrimSpace(pair.SellerItemID) == "" ||
		pair.BuyerItemID == pair.SellerItemID || pair.BuyerRevision == 0 || pair.SellerRevision == 0 {
		return nil, SupplyChainMatchRunFailureItemUnavailable
	}
	if failure := worker.verifyCurrentScope(ctx, tenantID, matchResult); failure != "" {
		return nil, failure
	}
	buyerStored, failure := worker.loadCurrentPairItem(ctx, tenantID, pair.BuyerItemID, pair.BuyerRevision, model.SupplyChainRoleBuyer, now)
	if failure != "" {
		return nil, failure
	}
	sellerStored, failure := worker.loadCurrentPairItem(ctx, tenantID, pair.SellerItemID, pair.SellerRevision, model.SupplyChainRoleSeller, now)
	if failure != "" {
		return nil, failure
	}
	buyerContext, failure := worker.loadAccountContext(ctx, tenantID, buyerStored)
	if failure != "" {
		return nil, failure
	}
	sellerContext := buyerContext
	if sellerStored.Item.SourceAccountID != buyerStored.Item.SourceAccountID {
		sellerContext, failure = worker.loadAccountContext(ctx, tenantID, sellerStored)
		if failure != "" {
			return nil, failure
		}
	}
	sideProof := func(accountID string, accountContext *repository.SupplyChainNotificationAccountContext) repository.SupplyChainNotificationSideProof {
		return repository.SupplyChainNotificationSideProof{
			TenantID: tenantID, AccountID: accountID,
			GroupID:        accountContext.Binding.AccountGroupID,
			GroupVersion:   accountContext.Binding.AccountGroupVersion,
			BindingVersion: accountContext.Binding.Version,
			Current:        true,
		}
	}
	buyerProof := sideProof(buyerStored.Item.SourceAccountID, buyerContext)
	sellerProof := sideProof(sellerStored.Item.SourceAccountID, sellerContext)
	buyerTarget := supplyChainVisibilitySideForStored(buyerStored)
	sellerTarget := supplyChainVisibilitySideForStored(sellerStored)
	notifications, failure := worker.buildNotifications(ctx, tenantID, buyerStored, sellerStored, buyerContext, sellerContext, buyerTarget, sellerTarget, buyerStored.Item.SourceAccountID, sellerStored.Item.SourceAccountID)
	if failure != "" {
		return nil, failure
	}
	write := repository.SupplyChainNotificationPublicationWrite{
		TenantID: tenantID, PairID: pair.PairID,
		BuyerItemID: buyerStored.Item.ID, BuyerRevision: buyerStored.Revision.Revision,
		SellerItemID: sellerStored.Item.ID, SellerRevision: sellerStored.Revision.Revision,
		MatchScopeID: matchResult.ScopeID, MatchScopeVersion: matchResult.ScopeVersion,
		MaterialEventID: supplyChainMatchWorkerMaterialEventID(pair.PairID, buyerStored.Revision.Revision, sellerStored.Revision.Revision),
		BuyerProof:      buyerProof, SellerProof: sellerProof, Notifications: notifications, Now: now,
	}
	publication, err := worker.config.PublicationRepository.PublishSupplyChainNotification(ctx, write)
	if err != nil {
		return nil, supplyChainMatchWorkerPublicationFailureCode(err)
	}
	return publication, ""
}

func (worker *SupplyChainMatchWorker) verifyCurrentScope(ctx context.Context, tenantID uint, matchResult *SupplyChainMatchRunResult) string {
	if matchResult == nil || strings.TrimSpace(matchResult.ScopeID) == "" || matchResult.ScopeVersion == 0 {
		return SupplyChainMatchRunFailureScopeDenied
	}
	scope, err := worker.config.Store.LoadSupplyChainMatchScopeAuthorization(ctx, tenantID, matchResult.ScopeID, matchResult.ScopeVersion)
	if err != nil || scope == nil || scope.TenantID != tenantID || scope.ID != matchResult.ScopeID || scope.Version != matchResult.ScopeVersion ||
		scope.GrantedByUserID == 0 || scope.Status != model.SupplyChainStatusActive {
		return SupplyChainMatchRunFailureScopeDenied
	}
	var rawAccounts []string
	if err := json.Unmarshal([]byte(scope.AccountIDsJSON), &rawAccounts); err != nil {
		return SupplyChainMatchRunFailureScopeDenied
	}
	accountList, err := canonicalSupplyChainAccountIDs(rawAccounts)
	if err != nil || len(accountList) == 0 {
		return SupplyChainMatchRunFailureScopeDenied
	}
	if err := worker.config.ScopeVerifier.VerifyMatchScope(ctx, SupplyChainMatchScopeRequest{
		TenantID: tenantID, ActorUserID: scope.GrantedByUserID,
		AuthorizationID: scope.ID, Version: scope.Version, ChannelAccountIDs: accountList,
	}); err != nil {
		return SupplyChainMatchRunFailureScopeDenied
	}
	return ""
}

func (worker *SupplyChainMatchWorker) loadCurrentPairItem(ctx context.Context, tenantID uint, itemID string, revision uint, role string, now time.Time) (*repository.SupplyChainMatchStoredItem, string) {
	stored, err := worker.config.Store.LoadSupplyChainMatchStoredItem(ctx, tenantID, strings.TrimSpace(itemID))
	if err != nil || stored == nil {
		return nil, SupplyChainMatchWorkerFailureItemNotCurrent
	}
	if stored.Item.TenantID != tenantID || stored.Item.ID != itemID || stored.Item.Role != role {
		return nil, SupplyChainMatchWorkerFailureItemNotCurrent
	}
	if repository.SupplyChainItemVisibleRevision(stored.Item) != revision || stored.Revision.TenantID != tenantID ||
		stored.Revision.ItemID != stored.Item.ID || stored.Revision.Revision != revision {
		return nil, SupplyChainMatchWorkerFailureItemNotCurrent
	}
	if supplyChainMatchRuntimeStoredItemStateReason(stored, tenantID, now) != "" {
		return nil, SupplyChainMatchWorkerFailureItemNotCurrent
	}
	return stored, ""
}

func (worker *SupplyChainMatchWorker) loadAccountContext(ctx context.Context, tenantID uint, stored *repository.SupplyChainMatchStoredItem) (*repository.SupplyChainNotificationAccountContext, string) {
	accountID := strings.TrimSpace(stored.Item.SourceAccountID)
	if accountID == "" {
		return nil, SupplyChainMatchWorkerFailureAccountNotReady
	}
	accountContext, err := worker.config.PublicationContextRepository.LoadSupplyChainNotificationAccountContext(ctx, tenantID, accountID)
	if err != nil || accountContext == nil {
		return nil, SupplyChainMatchWorkerFailureAccountNotReady
	}
	if accountContext.Binding.TenantID != tenantID || accountContext.Binding.ChannelAccountID != accountID ||
		!accountContext.Binding.Enabled || accountContext.Binding.Version == 0 ||
		strings.TrimSpace(accountContext.Binding.AccountGroupID) == "" || accountContext.Binding.AccountGroupVersion == 0 ||
		accountContext.Agent.TenantID != tenantID || accountContext.Agent.ID != accountContext.Binding.AgentID ||
		accountContext.Agent.Status != model.SupplyChainStatusActive || accountContext.Agent.Version == 0 ||
		accountContext.Group.TenantID != tenantID || accountContext.Group.GroupID != accountContext.Binding.AccountGroupID ||
		accountContext.Group.Version != accountContext.Binding.AccountGroupVersion ||
		accountContext.Assignment.TenantID != tenantID || accountContext.Assignment.ChannelAccountID != accountID ||
		accountContext.Assignment.GroupID != accountContext.Group.GroupID || accountContext.Assignment.GroupVersion != accountContext.Group.Version ||
		accountContext.Account.TenantID != tenantID || accountContext.Account.ID == 0 ||
		strconv.FormatUint(uint64(accountContext.Account.ID), 10) != accountID {
		return nil, SupplyChainMatchWorkerFailureAccountNotReady
	}
	if len(accountContext.Snapshots) == 0 {
		return nil, SupplyChainMatchWorkerFailureAccountNotReady
	}
	for _, snapshot := range accountContext.Snapshots {
		channel := strings.ToLower(strings.TrimSpace(snapshot.IdentitySource))
		if snapshot.TenantID != tenantID || snapshot.ChannelAccountID != accountID ||
			snapshot.GroupID != accountContext.Group.GroupID || snapshot.GroupVersion != accountContext.Group.Version ||
			snapshot.EmployeeUserID == 0 || strings.TrimSpace(snapshot.ChannelIdentity) == "" {
			return nil, SupplyChainMatchWorkerFailureAccountNotReady
		}
		switch SupplyChainNotificationTemplateChannel(channel) {
		case SupplyChainNotificationChannelInApp, SupplyChainNotificationChannelWeCom, SupplyChainNotificationChannelFeishu, SupplyChainNotificationChannelTelegram:
		default:
			return nil, SupplyChainMatchWorkerFailureAccountNotReady
		}
	}
	return accountContext, ""
}

func (worker *SupplyChainMatchWorker) buildNotifications(
	ctx context.Context,
	tenantID uint,
	buyerStored, sellerStored *repository.SupplyChainMatchStoredItem,
	buyerContext, sellerContext *repository.SupplyChainNotificationAccountContext,
	buyerTarget, sellerTarget SupplyChainNotificationVisibilitySide,
	buyerAccountID, sellerAccountID string,
) ([]repository.SupplyChainNotificationEventWrite, string) {
	type accountSide struct {
		accountID string
		context   *repository.SupplyChainNotificationAccountContext
	}
	sides := []accountSide{{accountID: buyerAccountID, context: buyerContext}}
	if sellerAccountID != buyerAccountID {
		sides = append(sides, accountSide{accountID: sellerAccountID, context: sellerContext})
	}
	notifications := make([]repository.SupplyChainNotificationEventWrite, 0, len(sides))
	notifiedRecipients := make(map[string]bool)
	autoOwnerVisibilityReady := false
	var autoOwnerVisibility SupplyChainNotificationVisibilityResult
	for _, side := range sides {
		accountContext := side.context
		channels := make(map[string][]model.SupplyChainAccountGroupSnapshot)
		for _, snapshot := range accountContext.Snapshots {
			channel := strings.ToLower(strings.TrimSpace(snapshot.IdentitySource))
			channels[channel] = append(channels[channel], snapshot)
		}
		channelNames := make([]string, 0, len(channels))
		for channel := range channels {
			channelNames = append(channelNames, channel)
		}
		sort.Strings(channelNames)
		configuredChannels := 0
		for _, channel := range channelNames {
			template := accountContext.ActiveTemplates[channel]
			if template == nil {
				logger.Ctx(ctx).Warn().
					Uint("tenant_id", tenantID).
					Uint64("agent_id", accountContext.Agent.ID).
					Str("channel_account_id", side.accountID).
					Str("channel", channel).
					Msg("[SupplyChainNotification] template unavailable; channel skipped")
				continue
			}
			if template.TenantID != tenantID || template.TemplateKey != channel || template.Version == 0 ||
				strings.TrimSpace(template.Title) == "" || strings.TrimSpace(template.Body) == "" {
				return nil, SupplyChainMatchWorkerFailureTemplateMissing
			}
			configuredChannels++
			recipients := make([]repository.SupplyChainNotificationRecipientWrite, 0, len(channels[channel]))
			seenEmployees := make(map[uint]bool, len(channels[channel]))
			for _, snapshot := range channels[channel] {
				if snapshot.TenantID != tenantID || snapshot.ChannelAccountID != side.accountID ||
					snapshot.GroupID != accountContext.Group.GroupID || snapshot.GroupVersion != accountContext.Group.Version ||
					snapshot.EmployeeUserID == 0 || seenEmployees[snapshot.EmployeeUserID] ||
					strings.TrimSpace(snapshot.ChannelIdentity) == "" || strings.ToLower(strings.TrimSpace(snapshot.IdentitySource)) != channel {
					return nil, SupplyChainMatchWorkerFailureAccountNotReady
				}
				seenEmployees[snapshot.EmployeeUserID] = true
				dedupeKey := strconv.FormatUint(uint64(snapshot.EmployeeUserID), 10) + "|" + channel
				if repository.IsSupplyChainAutoGroupIDForTenant(tenantID, accountContext.Group.GroupID) && notifiedRecipients[dedupeKey] {
					continue
				}
				var visibility SupplyChainNotificationVisibilityResult
				if repository.IsSupplyChainAutoGroupIDForTenant(tenantID, accountContext.Group.GroupID) {
					if !autoOwnerVisibilityReady {
						buyerVisibility, buyerErr := worker.supplyChainAutoOwnerSideVisibility(ctx, tenantID, buyerStored)
						if buyerErr != nil {
							return nil, SupplyChainMatchWorkerFailureVisibility
						}
						sellerVisibility, sellerErr := worker.supplyChainAutoOwnerSideVisibility(ctx, tenantID, sellerStored)
						if sellerErr != nil {
							return nil, SupplyChainMatchWorkerFailureVisibility
						}
						autoOwnerVisibility = SupplyChainNotificationVisibilityResult{Buyer: buyerVisibility, Seller: sellerVisibility}
						autoOwnerVisibilityReady = true
					}
					visibility = autoOwnerVisibility
				} else {
					var err error
					visibility, err = worker.config.VisibilityAuthorizer.AuthorizeSupplyChainNotificationVisibility(ctx, SupplyChainNotificationVisibilityRequest{
						TenantID: tenantID, EmployeeUserID: snapshot.EmployeeUserID,
						GroupID: accountContext.Group.GroupID, GroupVersion: accountContext.Group.Version,
						Buyer: buyerTarget, Seller: sellerTarget,
					})
					if err != nil {
						return nil, SupplyChainMatchWorkerFailureVisibility
					}
				}
				buyerProof, ok := supplyChainPublicationVisibilityProof(tenantID, buyerTarget, visibility.Buyer)
				if !ok {
					return nil, SupplyChainMatchWorkerFailureVisibility
				}
				sellerProof, ok := supplyChainPublicationVisibilityProof(tenantID, sellerTarget, visibility.Seller)
				if !ok {
					return nil, SupplyChainMatchWorkerFailureVisibility
				}
				recipients = append(recipients, repository.SupplyChainNotificationRecipientWrite{
					EmployeeUserID: snapshot.EmployeeUserID, ChannelIdentity: snapshot.ChannelIdentity,
					IdentityVersion: 1, BuyerVisibility: buyerProof, SellerVisibility: sellerProof,
				})
				notifiedRecipients[dedupeKey] = true
			}
			if len(recipients) == 0 {
				if repository.IsSupplyChainAutoGroupIDForTenant(tenantID, accountContext.Group.GroupID) {
					continue
				}
				return nil, SupplyChainMatchWorkerFailureAccountNotReady
			}
			notifications = append(notifications, repository.SupplyChainNotificationEventWrite{
				NotificationID:   supplyChainMatchWorkerNotificationID(tenantID, buyerStored.Item.ID, buyerStored.Revision.Revision, sellerStored.Item.ID, sellerStored.Revision.Revision, side.accountID, accountContext.Group.GroupID, accountContext.Group.Version, channel),
				ChannelAccountID: side.accountID, GroupID: accountContext.Group.GroupID,
				GroupVersion: accountContext.Group.Version, TemplateVersion: template.Version,
				Channel: channel, Recipients: recipients,
			})
		}
		if configuredChannels == 0 {
			return nil, SupplyChainMatchWorkerFailureTemplateMissing
		}
	}
	return notifications, ""
}

func supplyChainVisibilitySideForStored(stored *repository.SupplyChainMatchStoredItem) SupplyChainNotificationVisibilitySide {
	if stored == nil {
		return SupplyChainNotificationVisibilitySide{}
	}
	side := SupplyChainNotificationVisibilitySide{
		CustomerID: stored.Item.CustomerID, ItemID: stored.Item.ID, SourceAccountID: stored.Item.SourceAccountID,
	}
	for _, evidence := range stored.Evidence {
		source := SupplyChainNotificationVisibilitySource{
			EvidenceID: evidence.ID, AccountID: evidence.ChannelAccountID, SourceType: evidence.SourceType,
			SessionID: evidence.ConversationID, ExternalEventID: evidence.ExternalEventID, AuthorID: evidence.AuthorID,
		}
		if evidence.SystemMessageID > 0 {
			source.MessageID = strconv.FormatUint(evidence.SystemMessageID, 10)
		}
		if evidence.SourceType == "manual" && strings.TrimSpace(source.AccountID) == "" {
			source.AccountID = stored.Item.SourceAccountID
		}
		side.Sources = append(side.Sources, source)
	}
	return side
}

func (worker *SupplyChainMatchWorker) supplyChainAutoOwnerSideVisibility(
	ctx context.Context,
	tenantID uint,
	stored *repository.SupplyChainMatchStoredItem,
) (SupplyChainNotificationVisibilitySideResult, error) {
	if worker == nil || worker.config.LiveVerifier == nil {
		return SupplyChainNotificationVisibilitySideResult{}, errors.New("supply-chain notification live verifier unavailable")
	}
	if stored == nil {
		return SupplyChainNotificationVisibilitySideResult{Proven: true}, nil
	}
	result := SupplyChainNotificationVisibilitySideResult{
		Proven: true, Customer: true, Item: true,
		Sources: make([]bool, len(stored.Evidence)),
	}
	for index, evidence := range stored.Evidence {
		current, err := worker.config.LiveVerifier.VerifySupplyChainNotificationSourceCurrent(
			ctx, tenantID, stored.Item, stored.Revision.Revision, evidence,
		)
		if err != nil {
			return SupplyChainNotificationVisibilitySideResult{}, err
		}
		result.Sources[index] = current
	}
	return result, nil
}

func supplyChainPublicationVisibilityProof(tenantID uint, side SupplyChainNotificationVisibilitySide, result SupplyChainNotificationVisibilitySideResult) (repository.SupplyChainNotificationVisibilityProof, bool) {
	proven := result.Proven && len(result.Sources) == len(side.Sources)
	proof := repository.SupplyChainNotificationVisibilityProof{
		TenantID: tenantID, Current: true, Proven: proven,
		Customer: proven && result.Customer, Item: proven && result.Item,
		Sources: make([]repository.SupplyChainNotificationSourceVisibilityProof, len(side.Sources)),
	}
	for index, source := range side.Sources {
		visible := proven && index < len(result.Sources) && result.Sources[index]
		proof.Sources[index] = repository.SupplyChainNotificationSourceVisibilityProof{
			EvidenceID: source.EvidenceID, AccountID: source.AccountID, SourceType: source.SourceType,
			SessionID: source.SessionID, MessageID: source.MessageID,
			ExternalEventID: source.ExternalEventID, AuthorID: source.AuthorID, Visible: visible,
		}
	}
	return proof, true
}

func supplyChainMatchWorkerNotificationID(tenantID uint, buyerItemID string, buyerRevision uint, sellerItemID string, sellerRevision uint, accountID, groupID string, groupVersion uint, channel string) string {
	material := fmt.Sprintf("%d|%s|%d|%s|%d|%s|%s|%d|%s", tenantID, buyerItemID, buyerRevision, sellerItemID, sellerRevision, accountID, groupID, groupVersion, channel)
	sum := sha256.Sum256([]byte(material))
	return "scn-" + hex.EncodeToString(sum[:16])
}

func supplyChainMatchWorkerMaterialEventID(pairID string, buyerRevision uint, sellerRevision uint) string {
	material := fmt.Sprintf("%s|%d|%d", pairID, buyerRevision, sellerRevision)
	if len(material) <= 128 {
		return material
	}
	sum := sha256.Sum256([]byte(material))
	return "sce-" + hex.EncodeToString(sum[:32])
}

func supplyChainMatchWorkerPublicationFailureCode(err error) string {
	switch {
	case errors.Is(err, repository.ErrSupplyChainNotificationPublicationConflict):
		return "publication_conflict"
	case errors.Is(err, repository.ErrSupplyChainNotificationPublicationInvalid):
		return "publication_invalid"
	case errors.Is(err, repository.ErrSupplyChainNotificationPublicationUnavailable):
		return "publication_unavailable"
	default:
		return SupplyChainMatchWorkerFailurePublication
	}
}
