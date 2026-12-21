package service

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
)

type supplyChainCandidateParticipationStub struct {
	allowed map[string]bool
	calls   []SupplyChainCandidateParticipationRequest
	err     error
}

type supplyChainCandidateScopeVerifierStub struct {
	requests []SupplyChainMatchScopeRequest
	err      error
}

func (stub *supplyChainCandidateScopeVerifierStub) VerifyMatchScope(_ context.Context, request SupplyChainMatchScopeRequest) error {
	stub.requests = append(stub.requests, request)
	return stub.err
}

func TestSupplyChainCandidateScopeVerifiesPersistedAuthorizationBeforeParticipation(t *testing.T) {
	ctx := supplyChainCandidateTenantContext(t, 17)
	now := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	scope := supplyChainCandidateScopeFixture(now, now.Add(time.Hour))
	candidate := supplyChainCandidateFixture("candidate", 17, "buyer", "account-a", 17, "seller", "account-d")
	verifier := &supplyChainCandidateScopeVerifierStub{err: ErrSupplyChainMatchScopeDenied}
	participation := &supplyChainCandidateParticipationStub{allowed: map[string]bool{"buyer": true, "seller": true}}
	service := NewSupplyChainCandidateScopeService(participation, verifier, func() time.Time { return now })

	got, err := service.FilterAllowed(ctx, scope, []SupplyChainCandidate{candidate})
	if !errors.Is(err, ErrSupplyChainCandidateScopeDenied) || got != nil {
		t.Fatalf("持久化授权失效时必须拒绝整组候选，得到 candidates=%#v error=%v", got, err)
	}
	if len(verifier.requests) != 1 || verifier.requests[0].AuthorizationID != scope.Authorization.ID || verifier.requests[0].ActorUserID != scope.ActorUserID {
		t.Fatalf("候选过滤必须以显式 actor 和冻结授权调用持久化 verifier，得到 %+v", verifier.requests)
	}
	if len(participation.calls) != 0 {
		t.Fatalf("持久化授权失败后不得进入对象参与判断或排名，调用数=%d", len(participation.calls))
	}
}

func (stub *supplyChainCandidateParticipationStub) CanParticipate(_ context.Context, request SupplyChainCandidateParticipationRequest) (bool, error) {
	stub.calls = append(stub.calls, request)
	return stub.allowed[request.Item.ItemID], stub.err
}

func TestSupplyChainCandidateScopeFiltersBeforeRankingUsingParticipation(t *testing.T) {
	ctx := supplyChainCandidateTenantContext(t, 17)
	now := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	scope := supplyChainCandidateScopeFixture(now, now.Add(time.Hour))
	candidates := []SupplyChainCandidate{
		supplyChainCandidateFixture("allowed-cross-group", 17, "buyer-1", "account-a", 17, "seller-1", "account-d"),
		supplyChainCandidateFixture("unauthorized-account", 17, "buyer-2", "account-a", 17, "seller-2", "account-x"),
		supplyChainCandidateFixture("foreign-tenant", 17, "buyer-3", "account-a", 29, "seller-3", "account-d"),
		supplyChainCandidateFixture("missing-group-participation", 17, "buyer-4", "account-a", 17, "seller-4", "account-e"),
	}
	participation := &supplyChainCandidateParticipationStub{allowed: map[string]bool{
		"buyer-1": true, "seller-1": true,
		"buyer-2": true, "seller-2": true,
		"buyer-4": true, "seller-4": false,
	}}
	service := NewSupplyChainCandidateScopeService(participation, &supplyChainCandidateScopeVerifierStub{}, func() time.Time { return now })

	got, err := service.FilterAllowed(ctx, scope, candidates)
	if err != nil {
		t.Fatalf("有效的租户管理员撮合范围应能过滤候选，得到错误 %v", err)
	}
	if len(got) != 1 || got[0].ID != "allowed-cross-group" {
		t.Fatalf("只有当前参与授权通过的候选可进入排序，得到 %#v", got)
	}
	if len(participation.calls) != 4 {
		t.Fatalf("每个同租户且范围内的候选两侧都应核验参与资格，得到 %d 次", len(participation.calls))
	}
	if participation.calls[0].TenantID != 17 || participation.calls[0].ScopeVersion != 4 || participation.calls[0].GroupID != "auto-tenant-17-agent-3" || participation.calls[0].GroupVersion != 8 {
		t.Fatalf("参与判断缺少当前租户范围和组版本，得到 %+v", participation.calls[0])
	}
}

func TestSupplyChainCandidateScopeRejectsInvalidAdminScope(t *testing.T) {
	ctx := supplyChainCandidateTenantContext(t, 17)
	now := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	baseScope := supplyChainCandidateScopeFixture(now, now.Add(time.Hour))
	candidates := []SupplyChainCandidate{supplyChainCandidateFixture("candidate", 17, "buyer", "account-a", 17, "seller", "account-d")}
	cases := []struct {
		name   string
		mutate func(*SupplyChainCandidateActorScope)
	}{
		{name: "scope tenant differs", mutate: func(scope *SupplyChainCandidateActorScope) { scope.TenantID = 29 }},
		{name: "inactive scope", mutate: func(scope *SupplyChainCandidateActorScope) {
			scope.Authorization.Status = model.SupplyChainStatusDisabled
		}},
		{name: "revoked scope", mutate: func(scope *SupplyChainCandidateActorScope) {
			scope.Authorization.Status = model.SupplyChainStatusRevoked
		}},
		{name: "expired scope", mutate: func(scope *SupplyChainCandidateActorScope) { expired := now; scope.Authorization.ExpiresAt = &expired }},
		{name: "malformed authorized accounts", mutate: func(scope *SupplyChainCandidateActorScope) { scope.Authorization.AccountIDsJSON = "{" }},
		{name: "unknown group version", mutate: func(scope *SupplyChainCandidateActorScope) { scope.GroupVersion = 0 }},
		{name: "stale authorization group version", mutate: func(scope *SupplyChainCandidateActorScope) { scope.Authorization.GroupVersion-- }},
		{name: "unknown scope version", mutate: func(scope *SupplyChainCandidateActorScope) { scope.Authorization.Version = 0 }},
		{name: "legacy scope rejected", mutate: func(scope *SupplyChainCandidateActorScope) { scope.Authorization.AgentID = 0 }},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			scope := baseScope
			testCase.mutate(&scope)
			participation := &supplyChainCandidateParticipationStub{allowed: map[string]bool{"buyer": true, "seller": true}}
			service := NewSupplyChainCandidateScopeService(participation, &supplyChainCandidateScopeVerifierStub{}, func() time.Time { return now })
			got, err := service.FilterAllowed(ctx, scope, candidates)
			if !errors.Is(err, ErrSupplyChainCandidateScopeDenied) || got != nil {
				t.Fatalf("无效管理员撮合范围必须整体拒绝，得到 candidates=%#v error=%v", got, err)
			}
			if len(participation.calls) != 0 {
				t.Fatalf("范围无效时不能检验或返回候选，调用数=%d", len(participation.calls))
			}
		})
	}
}

func TestSupplyChainCandidateScopeFailsClosedWhenParticipationUnavailable(t *testing.T) {
	ctx := supplyChainCandidateTenantContext(t, 17)
	now := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	scope := supplyChainCandidateScopeFixture(now, now.Add(time.Hour))
	candidate := supplyChainCandidateFixture("candidate", 17, "buyer", "account-a", 17, "seller", "account-d")
	service := NewSupplyChainCandidateScopeService(nil, &supplyChainCandidateScopeVerifierStub{}, func() time.Time { return now })
	got, err := service.FilterAllowed(ctx, scope, []SupplyChainCandidate{candidate})
	if !errors.Is(err, ErrSupplyChainCandidateAuthorizationUnavailable) || got != nil {
		t.Fatalf("参与资格服务缺失必须无候选失败关闭，得到 candidates=%#v error=%v", got, err)
	}
}

func TestSupplyChainCandidateScopeDropsPartialResultsOnParticipationFailure(t *testing.T) {
	ctx := supplyChainCandidateTenantContext(t, 17)
	now := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	scope := supplyChainCandidateScopeFixture(now, now.Add(time.Hour))
	candidates := []SupplyChainCandidate{
		supplyChainCandidateFixture("allowed-before-error", 17, "buyer-a", "account-a", 17, "seller-a", "account-d"),
		supplyChainCandidateFixture("participation-error", 17, "buyer-b", "account-a", 17, "seller-b", "account-d"),
	}
	participation := &supplyChainCandidateParticipationSequenceStub{allowed: []bool{true, true, true}, errAt: 3}
	service := NewSupplyChainCandidateScopeService(participation, &supplyChainCandidateScopeVerifierStub{}, func() time.Time { return now })
	got, err := service.FilterAllowed(ctx, scope, candidates)
	if !errors.Is(err, ErrSupplyChainCandidateAuthorizationUnavailable) || got != nil {
		t.Fatalf("参与判断故障时不得返回部分候选，得到 candidates=%#v error=%v", got, err)
	}
}

func supplyChainCandidateTenantContext(t *testing.T, tenantID uint) context.Context {
	t.Helper()
	previousMode := tenant.CurrentMode()
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() { tenant.SetMode(previousMode) })
	return tenant.WithTenantID(context.Background(), tenantID)
}

type supplyChainCandidateParticipationSequenceStub struct {
	allowed []bool
	errAt   int
	calls   int
}

func (stub *supplyChainCandidateParticipationSequenceStub) CanParticipate(context.Context, SupplyChainCandidateParticipationRequest) (bool, error) {
	stub.calls++
	if stub.calls == stub.errAt {
		return false, errors.New("participation lookup failed")
	}
	return stub.allowed[stub.calls-1], nil
}

func supplyChainCandidateScopeFixture(now, expiresAt time.Time) SupplyChainCandidateActorScope {
	effectiveAt := now.Add(-time.Minute)
	return SupplyChainCandidateActorScope{
		TenantID: 17, ActorUserID: 23, GroupID: "auto-tenant-17-agent-3", GroupVersion: 8,
		Authorization: model.SupplyChainMatchScopeAuthorization{
			ID: "scope-a", TenantID: 17, AgentID: 3, GrantedToGroupID: "auto-tenant-17-agent-3", GroupVersion: 8,
			AccountIDsJSON: `["account-a","account-d","account-e"]`, Version: 4,
			Status: model.SupplyChainStatusActive, EffectiveAt: &effectiveAt, ExpiresAt: &expiresAt,
		},
	}
}

func supplyChainCandidateFixture(id string, buyerTenantID uint, buyerItemID, buyerAccountID string, sellerTenantID uint, sellerItemID, sellerAccountID string) SupplyChainCandidate {
	return SupplyChainCandidate{
		ID:     id,
		Buyer:  SupplyChainCandidateItem{TenantID: buyerTenantID, ItemID: buyerItemID, SourceAccountID: buyerAccountID},
		Seller: SupplyChainCandidateItem{TenantID: sellerTenantID, ItemID: sellerItemID, SourceAccountID: sellerAccountID},
	}
}

func TestSupplyChainCandidateScopeParticipatesWithoutInitiatorPersonalACL(t *testing.T) {
	ctx := supplyChainCandidateTenantContext(t, 17)
	now := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	scope := supplyChainCandidateScopeFixture(now, now.Add(time.Hour))
	initiatorPersonalReadAccounts := map[string]struct{}{"account-a": {}, "account-b": {}, "account-c": {}}
	participation := &supplyChainCandidateParticipationStub{allowed: map[string]bool{"buyer": true, "seller": true}}
	service := NewSupplyChainCandidateScopeService(participation, &supplyChainCandidateScopeVerifierStub{}, func() time.Time { return now })
	candidate := supplyChainCandidateFixture("candidate", 17, "buyer", "account-a", 17, "seller", "account-d")
	if _, hasPersonalReadAccess := initiatorPersonalReadAccounts[candidate.Seller.SourceAccountID]; hasPersonalReadAccess {
		t.Fatal("fixture must keep the seller source outside the initiator's personal read scope")
	}
	got, err := service.FilterAllowed(ctx, scope, []SupplyChainCandidate{candidate})
	if err != nil || len(got) != 1 {
		t.Fatalf("发起人个人读取范围狭窄也不得过滤租户授权的后台撮合候选，得到 candidates=%#v error=%v", got, err)
	}
	if !reflect.DeepEqual(participation.calls, []SupplyChainCandidateParticipationRequest{
		{TenantID: 17, ScopeID: "scope-a", ScopeVersion: 4, GroupID: "auto-tenant-17-agent-3", GroupVersion: 8, Item: candidate.Buyer},
		{TenantID: 17, ScopeID: "scope-a", ScopeVersion: 4, GroupID: "auto-tenant-17-agent-3", GroupVersion: 8, Item: candidate.Seller},
	}) {
		t.Fatalf("后台参与判断应只依据租户授权和条目来源，得到 %+v", participation.calls)
	}
}
