package service

import (
	"context"
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/repository"
)

var (
	ErrSupplyChainCandidateScopeDenied              = errors.New("supply-chain candidate scope denied")
	ErrSupplyChainCandidateAuthorizationUnavailable = errors.New("supply-chain candidate authorization unavailable")
)

type SupplyChainCandidateItem struct {
	TenantID        uint
	ItemID          string
	SourceAccountID string
}

type SupplyChainCandidate struct {
	ID     string
	Buyer  SupplyChainCandidateItem
	Seller SupplyChainCandidateItem
}

type SupplyChainCandidateActorScope struct {
	TenantID      uint
	ActorUserID   uint
	Authorization model.SupplyChainMatchScopeAuthorization
	GroupID       string
	GroupVersion  uint
}

type SupplyChainCandidateParticipationRequest struct {
	TenantID     uint
	ScopeID      string
	ScopeVersion uint
	GroupID      string
	GroupVersion uint
	Item         SupplyChainCandidateItem
}

type SupplyChainCandidateParticipation interface {
	CanParticipate(context.Context, SupplyChainCandidateParticipationRequest) (bool, error)
}

type SupplyChainCandidateScopeService struct {
	participation SupplyChainCandidateParticipation
	verifier      SupplyChainMatchScopeVerifier
	nowFn         func() time.Time
}

func NewSupplyChainCandidateScopeService(participation SupplyChainCandidateParticipation, verifier SupplyChainMatchScopeVerifier, nowFn func() time.Time) *SupplyChainCandidateScopeService {
	if nowFn == nil {
		nowFn = time.Now
	}
	return &SupplyChainCandidateScopeService{participation: participation, verifier: verifier, nowFn: nowFn}
}

func (service *SupplyChainCandidateScopeService) FilterAllowed(
	ctx context.Context,
	scope SupplyChainCandidateActorScope,
	candidates []SupplyChainCandidate,
) ([]SupplyChainCandidate, error) {
	if service == nil || service.participation == nil || service.verifier == nil || service.nowFn == nil {
		return nil, ErrSupplyChainCandidateAuthorizationUnavailable
	}
	if ctx == nil || tenant.IsSystemScope(ctx) {
		return nil, ErrSupplyChainCandidateScopeDenied
	}
	contextTenantID, ok := tenant.FromContext(ctx)
	if !ok || contextTenantID != scope.TenantID {
		return nil, ErrSupplyChainCandidateScopeDenied
	}
	accountIDs, err := supplyChainCandidateAuthorizedAccounts(scope, service.nowFn())
	if err != nil {
		return nil, err
	}
	if err := service.verifier.VerifyMatchScope(ctx, SupplyChainMatchScopeRequest{
		TenantID: scope.TenantID, ActorUserID: scope.ActorUserID,
		AuthorizationID: scope.Authorization.ID, Version: scope.Authorization.Version,
		ChannelAccountIDs: sortedSupplyChainCandidateAccounts(accountIDs),
	}); err != nil {
		if errors.Is(err, ErrSupplyChainMatchScopeDenied) {
			return nil, ErrSupplyChainCandidateScopeDenied
		}
		return nil, ErrSupplyChainCandidateAuthorizationUnavailable
	}
	allowed := make([]SupplyChainCandidate, 0, len(candidates))
	for _, candidate := range candidates {
		if !supplyChainCandidateTenantAndAccountAllowed(candidate, scope.TenantID, accountIDs) {
			continue
		}
		buyerAllowed, err := service.candidateCanParticipate(ctx, scope, candidate.Buyer)
		if err != nil {
			return nil, ErrSupplyChainCandidateAuthorizationUnavailable
		}
		sellerAllowed, err := service.candidateCanParticipate(ctx, scope, candidate.Seller)
		if err != nil {
			return nil, ErrSupplyChainCandidateAuthorizationUnavailable
		}
		if buyerAllowed && sellerAllowed {
			allowed = append(allowed, candidate)
		}
	}
	return allowed, nil
}

func sortedSupplyChainCandidateAccounts(accountIDs map[string]struct{}) []string {
	accounts := make([]string, 0, len(accountIDs))
	for accountID := range accountIDs {
		accounts = append(accounts, accountID)
	}
	sort.Strings(accounts)
	return accounts
}

func (service *SupplyChainCandidateScopeService) candidateCanParticipate(
	ctx context.Context,
	scope SupplyChainCandidateActorScope,
	item SupplyChainCandidateItem,
) (bool, error) {
	return service.participation.CanParticipate(ctx, SupplyChainCandidateParticipationRequest{
		TenantID: scope.TenantID, ScopeID: scope.Authorization.ID,
		ScopeVersion: scope.Authorization.Version, GroupID: scope.GroupID,
		GroupVersion: scope.GroupVersion, Item: item,
	})
}

func supplyChainCandidateAuthorizedAccounts(scope SupplyChainCandidateActorScope, now time.Time) (map[string]struct{}, error) {
	authorization := scope.Authorization
	if scope.TenantID == 0 || authorization.TenantID != scope.TenantID || authorization.ID == "" ||
		authorization.Version == 0 || authorization.AgentID == 0 || scope.GroupID == "" || scope.GroupVersion == 0 ||
		authorization.GrantedToGroupID != scope.GroupID || authorization.GroupVersion != scope.GroupVersion ||
		authorization.GrantedToGroupID != repository.SupplyChainAgentAutoGroupID(scope.TenantID, authorization.AgentID) ||
		authorization.Status != model.SupplyChainStatusActive ||
		(authorization.EffectiveAt != nil && now.Before(*authorization.EffectiveAt)) ||
		(authorization.ExpiresAt != nil && !now.Before(*authorization.ExpiresAt)) {
		return nil, ErrSupplyChainCandidateScopeDenied
	}
	var authorizedAccountIDs []string
	if err := json.Unmarshal([]byte(authorization.AccountIDsJSON), &authorizedAccountIDs); err != nil || len(authorizedAccountIDs) == 0 {
		return nil, ErrSupplyChainCandidateScopeDenied
	}
	accounts := make(map[string]struct{}, len(authorizedAccountIDs))
	for _, accountID := range authorizedAccountIDs {
		accountID = strings.TrimSpace(accountID)
		if accountID == "" {
			return nil, ErrSupplyChainCandidateScopeDenied
		}
		accounts[accountID] = struct{}{}
	}
	return accounts, nil
}

func supplyChainCandidateTenantAndAccountAllowed(candidate SupplyChainCandidate, tenantID uint, authorizedAccountIDs map[string]struct{}) bool {
	if candidate.ID == "" || candidate.Buyer.TenantID != tenantID || candidate.Seller.TenantID != tenantID ||
		candidate.Buyer.ItemID == "" || candidate.Seller.ItemID == "" ||
		candidate.Buyer.SourceAccountID == "" || candidate.Seller.SourceAccountID == "" {
		return false
	}
	_, buyerAuthorized := authorizedAccountIDs[candidate.Buyer.SourceAccountID]
	_, sellerAuthorized := authorizedAccountIDs[candidate.Seller.SourceAccountID]
	return buyerAuthorized && sellerAuthorized
}
