package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"hivemtk-user/internal/model"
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
)

type SupplyChainMatchWorkerConfig struct {
	Enabled                      bool
	Store                        SupplyChainMatchRunStore
	Recall                       SupplyChainMatchRecall
	ScopeVerifier                SupplyChainMatchScopeVerifier
	AccessAuthorizer             SupplyChainMatchAccessAuthorizer
	PublicationRepository        repository.SupplyChainNotificationPublicationRepository
	PublicationContextRepository repository.SupplyChainNotificationAccountContextRepository
	VisibilityAuthorizer         SupplyChainNotificationVisibilityAuthorizer
	Reranker                     SupplyChainMatchReranker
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
	TenantID   uint
	TaskID     string
	Candidates []SupplyChainMatchRerankCandidate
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
	TenantID     uint
	TaskID       string
	Status       string
	FailureCode  string
	MatchResult  *SupplyChainMatchRunResult
	Publications []SupplyChainMatchWorkerPublication
	Failures     []SupplyChainMatchWorkerPairFailure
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
	if matchResult == nil {
		result.FailureCode = SupplyChainMatchRunFailureServiceUnavailable
		return result, nil
	}
	result.Status = matchResult.Status
	result.FailureCode = matchResult.FailureCode
	if matchResult.Status != SupplyChainMatchRunStatusMatched && matchResult.Status != SupplyChainMatchRunStatusPendingConfirmation {
		return result, nil
	}
	if len(matchResult.Pairs) == 0 {
		return result, nil
	}
	pairs := append([]SupplyChainMatchPairResult(nil), matchResult.Pairs...)
	if worker.config.Reranker != nil {
		ordered, rerankFailure := worker.rerankPairs(ctx, tenantID, result.TaskID, pairs)
		if rerankFailure != "" {
			result.Status = SupplyChainMatchRunStatusTechnicalFailure
			result.FailureCode = rerankFailure
			return result, nil
		}
		pairs = ordered
	}
	for _, pair := range pairs {
		publication, failureCode := worker.publishPair(ctx, tenantID, result.TaskID, matchResult, pair, now)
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
	return result, nil
}

func (worker *SupplyChainMatchWorker) rerankPairs(ctx context.Context, tenantID uint, taskID string, pairs []SupplyChainMatchPairResult) ([]SupplyChainMatchPairResult, string) {
	candidates := make([]SupplyChainMatchRerankCandidate, 0, len(pairs))
	for _, pair := range pairs {
		candidates = append(candidates, SupplyChainMatchRerankCandidate{
			PairID: pair.PairID, BuyerItemID: pair.BuyerItemID, BuyerRevision: pair.BuyerRevision,
			SellerItemID: pair.SellerItemID, SellerRevision: pair.SellerRevision,
			FitClass: pair.FitClass, QualificationJSON: pair.QualificationJSON,
		})
	}
	orders, err := worker.config.Reranker.RerankSupplyChainMatches(ctx, SupplyChainMatchRerankRequest{
		TenantID: tenantID, TaskID: taskID, Candidates: candidates,
	})
	if err != nil {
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
	ordered := append([]SupplyChainMatchPairResult(nil), pairs...)
	for _, pair := range ordered {
		if _, exists := ranks[pair.PairID]; !exists {
			return nil, SupplyChainMatchWorkerFailureRerankInvalid
		}
	}
	sort.SliceStable(ordered, func(left, right int) bool {
		if ranks[ordered[left].PairID] != ranks[ordered[right].PairID] {
			return ranks[ordered[left].PairID] < ranks[ordered[right].PairID]
		}
		return ordered[left].PairID < ordered[right].PairID
	})
	return ordered, ""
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
		BuyerItemID: buyerStored.Item.ID, BuyerRevision: buyerStored.Item.CurrentRevision,
		SellerItemID: sellerStored.Item.ID, SellerRevision: sellerStored.Item.CurrentRevision,
		MatchScopeID: matchResult.ScopeID, MatchScopeVersion: matchResult.ScopeVersion,
		MaterialEventID: supplyChainMatchWorkerMaterialEventID(pair.PairID, buyerStored.Item.CurrentRevision, sellerStored.Item.CurrentRevision),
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
	if stored.Item.TenantID != tenantID || stored.Item.ID != itemID || stored.Item.Role != role ||
		stored.Item.CurrentRevision != revision || stored.Revision.TenantID != tenantID ||
		stored.Revision.ItemID != stored.Item.ID || stored.Revision.Revision != stored.Item.CurrentRevision {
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
	switch SupplyChainNotificationTemplateChannel(accountContext.ChannelCode) {
	case SupplyChainNotificationChannelWeCom, SupplyChainNotificationChannelFeishu, SupplyChainNotificationChannelTelegram:
	default:
		return nil, SupplyChainMatchWorkerFailureAccountNotReady
	}
	if len(accountContext.Snapshots) == 0 {
		return nil, SupplyChainMatchWorkerFailureAccountNotReady
	}
	if accountContext.ActiveTemplate == nil || accountContext.ActiveTemplate.TenantID != tenantID ||
		accountContext.ActiveTemplate.TemplateKey != accountContext.ChannelCode || accountContext.ActiveTemplate.Version == 0 ||
		strings.TrimSpace(accountContext.ActiveTemplate.Title) == "" || strings.TrimSpace(accountContext.ActiveTemplate.Body) == "" {
		return nil, SupplyChainMatchWorkerFailureTemplateMissing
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
	for _, side := range sides {
		accountContext := side.context
		template := accountContext.ActiveTemplate
		if template == nil || template.TemplateKey != accountContext.ChannelCode || template.Version == 0 {
			return nil, SupplyChainMatchWorkerFailureTemplateMissing
		}
		recipients := make([]repository.SupplyChainNotificationRecipientWrite, 0, len(accountContext.Snapshots))
		seenEmployees := make(map[uint]bool, len(accountContext.Snapshots))
		for _, snapshot := range accountContext.Snapshots {
			if snapshot.TenantID != tenantID || snapshot.ChannelAccountID != side.accountID ||
				snapshot.GroupID != accountContext.Group.GroupID || snapshot.GroupVersion != accountContext.Group.Version ||
				snapshot.EmployeeUserID == 0 || seenEmployees[snapshot.EmployeeUserID] ||
				strings.TrimSpace(snapshot.ChannelIdentity) == "" || snapshot.IdentitySource != accountContext.ChannelCode {
				return nil, SupplyChainMatchWorkerFailureAccountNotReady
			}
			seenEmployees[snapshot.EmployeeUserID] = true
			visibility, err := worker.config.VisibilityAuthorizer.AuthorizeSupplyChainNotificationVisibility(ctx, SupplyChainNotificationVisibilityRequest{
				TenantID: tenantID, EmployeeUserID: snapshot.EmployeeUserID,
				GroupID: accountContext.Group.GroupID, GroupVersion: accountContext.Group.Version,
				Buyer: buyerTarget, Seller: sellerTarget,
			})
			if err != nil {
				return nil, SupplyChainMatchWorkerFailureVisibility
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
		}
		if len(recipients) == 0 {
			return nil, SupplyChainMatchWorkerFailureAccountNotReady
		}
		notifications = append(notifications, repository.SupplyChainNotificationEventWrite{
			NotificationID:   supplyChainMatchWorkerNotificationID(tenantID, buyerStored.Item.ID, buyerStored.Item.CurrentRevision, sellerStored.Item.ID, sellerStored.Item.CurrentRevision, side.accountID, accountContext.Group.GroupID, accountContext.Group.Version),
			ChannelAccountID: side.accountID, GroupID: accountContext.Group.GroupID,
			GroupVersion: accountContext.Group.Version, TemplateVersion: template.Version,
			Channel: accountContext.ChannelCode, Recipients: recipients,
		})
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
		if evidence.SourceType != "system_message" {
			continue
		}
		side.Sources = append(side.Sources, SupplyChainNotificationVisibilitySource{
			AccountID: evidence.ChannelAccountID, SessionID: evidence.ConversationID,
			MessageID: strconv.FormatUint(evidence.SystemMessageID, 10), AuthorID: evidence.AuthorID,
		})
	}
	return side
}

func supplyChainPublicationVisibilityProof(tenantID uint, side SupplyChainNotificationVisibilitySide, result SupplyChainNotificationVisibilitySideResult) (repository.SupplyChainNotificationVisibilityProof, bool) {
	if !result.Proven || len(result.Sources) != len(side.Sources) {
		return repository.SupplyChainNotificationVisibilityProof{}, false
	}
	proof := repository.SupplyChainNotificationVisibilityProof{
		TenantID: tenantID, Current: true, Proven: true, Customer: result.Customer, Item: result.Item,
		Sources: make([]repository.SupplyChainNotificationSourceVisibilityProof, len(side.Sources)),
	}
	for index, source := range side.Sources {
		proof.Sources[index] = repository.SupplyChainNotificationSourceVisibilityProof{
			SessionID: source.SessionID, MessageID: source.MessageID, Visible: result.Sources[index],
		}
	}
	return proof, true
}

func supplyChainMatchWorkerNotificationID(tenantID uint, buyerItemID string, buyerRevision uint, sellerItemID string, sellerRevision uint, accountID, groupID string, groupVersion uint) string {
	material := fmt.Sprintf("%d|%s|%d|%s|%d|%s|%s|%d", tenantID, buyerItemID, buyerRevision, sellerItemID, sellerRevision, accountID, groupID, groupVersion)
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
