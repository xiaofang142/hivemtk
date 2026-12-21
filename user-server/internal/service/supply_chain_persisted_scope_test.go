package service

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
)

type supplyChainPersistedScopeReaderFake struct {
	authorization model.SupplyChainMatchScopeAuthorization
	bindings      []model.SupplyChainAccountBinding
	assignments   []model.SupplyChainAccountGroupAssignment
	group         model.SupplyChainAccountNotificationGroup
	agent         model.SupplyChainAgent
	err           error
}

func (fake supplyChainPersistedScopeReaderFake) FindAgent(context.Context, uint, uint64) (*model.SupplyChainAgent, error) {
	if fake.err != nil {
		return nil, fake.err
	}
	return &fake.agent, nil
}

func (fake supplyChainPersistedScopeReaderFake) FindScope(context.Context, uint, string, uint) (*model.SupplyChainMatchScopeAuthorization, error) {
	if fake.err != nil {
		return nil, fake.err
	}
	return &fake.authorization, nil
}

func (fake supplyChainPersistedScopeReaderFake) FindBindings(context.Context, uint, []string) ([]model.SupplyChainAccountBinding, error) {
	return fake.bindings, fake.err
}

func (fake supplyChainPersistedScopeReaderFake) FindAssignments(context.Context, uint, []string) ([]model.SupplyChainAccountGroupAssignment, error) {
	return fake.assignments, fake.err
}

func (fake supplyChainPersistedScopeReaderFake) FindNotificationGroup(context.Context, uint, string) (*model.SupplyChainAccountNotificationGroup, error) {
	if fake.err != nil {
		return nil, fake.err
	}
	return &fake.group, nil
}

func TestSupplyChainPersistedScopeVerifier_RechecksCurrentGrantAndBindings(t *testing.T) {
	previous := tenant.CurrentMode()
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() { tenant.SetMode(previous) })

	now := time.Date(2026, time.December, 18, 12, 0, 0, 0, time.UTC)
	groupID := "auto-tenant-17-agent-3"
	accountIDs, err := json.Marshal([]string{"31", "32"})
	if err != nil {
		t.Fatal(err)
	}
	expiresAt := now.Add(time.Hour)
	authorization := model.SupplyChainMatchScopeAuthorization{
		ID: "scope-17", TenantID: 17, AgentID: 3, GrantedToGroupID: groupID, GroupVersion: 3,
		ExplicitAccountIDsJSON: "[]", AccountIDsJSON: string(accountIDs),
		Version: 4, Status: model.SupplyChainStatusActive, ExpiresAt: &expiresAt,
	}
	bindings := []model.SupplyChainAccountBinding{
		{TenantID: 17, ChannelAccountID: "31", AgentID: 3, AccountGroupID: groupID, Enabled: true, Version: 2, AccountGroupVersion: 3},
		{TenantID: 17, ChannelAccountID: "32", AgentID: 3, AccountGroupID: groupID, Enabled: true, Version: 5, AccountGroupVersion: 3},
	}
	assignments := []model.SupplyChainAccountGroupAssignment{
		{TenantID: 17, ChannelAccountID: "31", GroupID: groupID, GroupVersion: 3},
		{TenantID: 17, ChannelAccountID: "32", GroupID: groupID, GroupVersion: 3},
	}
	verifier := NewSupplyChainPersistedMatchScopeVerifier(supplyChainPersistedScopeReaderFake{
		authorization: authorization,
		bindings:      bindings,
		assignments:   assignments,
		group:         model.SupplyChainAccountNotificationGroup{TenantID: 17, GroupID: groupID, Version: 3},
		agent:         model.SupplyChainAgent{ID: 3, TenantID: 17, Status: model.SupplyChainStatusActive, Version: 1},
	}, func() time.Time { return now })
	ctx := tenant.WithTenantID(context.Background(), 17)
	request := SupplyChainMatchScopeRequest{
		TenantID: 17, ActorUserID: 23, AuthorizationID: "scope-17", Version: 4,
		ChannelAccountIDs: []string{"31", "32"},
	}
	if err := verifier.VerifyMatchScope(ctx, request); err != nil {
		t.Fatalf("valid active grant and enabled account bindings rejected: %v", err)
	}
}

func TestSupplyChainPersistedScopeVerifier_RejectsStaleOrIncompleteAuthorization(t *testing.T) {
	previous := tenant.CurrentMode()
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() { tenant.SetMode(previous) })

	now := time.Date(2026, time.December, 18, 12, 0, 0, 0, time.UTC)
	groupID := "auto-tenant-17-agent-3"
	expiresAt := now
	authorization := model.SupplyChainMatchScopeAuthorization{
		ID: "scope-17", TenantID: 17, AgentID: 3, GrantedToGroupID: groupID, GroupVersion: 3,
		ExplicitAccountIDsJSON: "[]", AccountIDsJSON: `["31","32"]`,
		Version: 4, Status: model.SupplyChainStatusActive, ExpiresAt: &expiresAt,
	}
	bindings := []model.SupplyChainAccountBinding{
		{TenantID: 17, ChannelAccountID: "31", AgentID: 3, AccountGroupID: groupID, Enabled: true, Version: 2, AccountGroupVersion: 3},
		{TenantID: 17, ChannelAccountID: "32", AgentID: 3, AccountGroupID: groupID, Enabled: true, Version: 5, AccountGroupVersion: 3},
	}
	assignments := []model.SupplyChainAccountGroupAssignment{
		{TenantID: 17, ChannelAccountID: "31", GroupID: groupID, GroupVersion: 3},
		{TenantID: 17, ChannelAccountID: "32", GroupID: groupID, GroupVersion: 3},
	}
	activeAgent := model.SupplyChainAgent{ID: 3, TenantID: 17, Status: model.SupplyChainStatusActive, Version: 1}
	tests := []struct {
		name          string
		request       SupplyChainMatchScopeRequest
		authorization model.SupplyChainMatchScopeAuthorization
		bindings      []model.SupplyChainAccountBinding
		assignments   []model.SupplyChainAccountGroupAssignment
		group         model.SupplyChainAccountNotificationGroup
		agent         model.SupplyChainAgent
		readerError   error
	}{
		{name: "expired grant", request: SupplyChainMatchScopeRequest{TenantID: 17, ActorUserID: 23, AuthorizationID: "scope-17", Version: 4, ChannelAccountIDs: []string{"31", "32"}}, authorization: authorization, bindings: bindings, agent: activeAgent},
		{name: "stale version", request: SupplyChainMatchScopeRequest{TenantID: 17, ActorUserID: 23, AuthorizationID: "scope-17", Version: 3, ChannelAccountIDs: []string{"31", "32"}}, authorization: activeScopeAt(now.Add(time.Hour)), bindings: bindings, agent: activeAgent},
		{name: "revoked grant", request: SupplyChainMatchScopeRequest{TenantID: 17, ActorUserID: 23, AuthorizationID: "scope-17", Version: 4, ChannelAccountIDs: []string{"31", "32"}}, authorization: activeScopeAt(now.Add(time.Hour), func(grant *model.SupplyChainMatchScopeAuthorization) { grant.Status = model.SupplyChainStatusRevoked }), bindings: bindings, agent: activeAgent},
		{name: "legacy agent missing", request: SupplyChainMatchScopeRequest{TenantID: 17, ActorUserID: 23, AuthorizationID: "scope-17", Version: 4, ChannelAccountIDs: []string{"31", "32"}}, authorization: activeScopeAt(now.Add(time.Hour), func(grant *model.SupplyChainMatchScopeAuthorization) {
			grant.AgentID = 0
			grant.GrantedToGroupID = "auto-tenant-17"
			grant.GroupVersion = 1
		}), bindings: bindings, agent: activeAgent},
		{name: "binding group changed", request: SupplyChainMatchScopeRequest{TenantID: 17, ActorUserID: 23, AuthorizationID: "scope-17", Version: 4, ChannelAccountIDs: []string{"31", "32"}}, authorization: activeScopeAt(now.Add(time.Hour)), bindings: []model.SupplyChainAccountBinding{bindings[0], {TenantID: 17, ChannelAccountID: "32", AgentID: 3, AccountGroupID: "other-group", Enabled: true, Version: 5, AccountGroupVersion: 3}}, assignments: assignments, agent: activeAgent},
		{name: "binding agent changed", request: SupplyChainMatchScopeRequest{TenantID: 17, ActorUserID: 23, AuthorizationID: "scope-17", Version: 4, ChannelAccountIDs: []string{"31", "32"}}, authorization: activeScopeAt(now.Add(time.Hour)), bindings: []model.SupplyChainAccountBinding{bindings[0], {TenantID: 17, ChannelAccountID: "32", AgentID: 4, AccountGroupID: groupID, Enabled: true, Version: 5, AccountGroupVersion: 3}}, assignments: assignments, agent: activeAgent},
		{name: "assignment group changed while binding is stale", request: SupplyChainMatchScopeRequest{TenantID: 17, ActorUserID: 23, AuthorizationID: "scope-17", Version: 4, ChannelAccountIDs: []string{"31", "32"}}, authorization: activeScopeAt(now.Add(time.Hour), func(grant *model.SupplyChainMatchScopeAuthorization) { grant.GroupVersion = 3 }), bindings: bindings, assignments: []model.SupplyChainAccountGroupAssignment{{TenantID: 17, ChannelAccountID: "31", GroupID: groupID, GroupVersion: 3}, {TenantID: 17, ChannelAccountID: "32", GroupID: "other-group", GroupVersion: 4}}, agent: activeAgent},
		{name: "inactive agent", request: SupplyChainMatchScopeRequest{TenantID: 17, ActorUserID: 23, AuthorizationID: "scope-17", Version: 4, ChannelAccountIDs: []string{"31", "32"}}, authorization: activeScopeAt(now.Add(time.Hour)), bindings: bindings, agent: model.SupplyChainAgent{ID: 3, TenantID: 17, Status: model.SupplyChainStatusDisabled, Version: 1}},
		{name: "legacy group not matching agent binding is rejected by account set mismatch", request: SupplyChainMatchScopeRequest{TenantID: 17, ActorUserID: 23, AuthorizationID: "scope-17", Version: 4, ChannelAccountIDs: []string{"31"}}, authorization: activeScopeAt(now.Add(time.Hour)), bindings: bindings, agent: activeAgent},
		{name: "repository unavailable", request: SupplyChainMatchScopeRequest{TenantID: 17, ActorUserID: 23, AuthorizationID: "scope-17", Version: 4, ChannelAccountIDs: []string{"31", "32"}}, authorization: activeScopeAt(now.Add(time.Hour)), bindings: bindings, readerError: errors.New("database unavailable"), agent: activeAgent},
		{name: "notification group version changed", request: SupplyChainMatchScopeRequest{TenantID: 17, ActorUserID: 23, AuthorizationID: "scope-17", Version: 4, ChannelAccountIDs: []string{"31", "32"}}, authorization: activeScopeAt(now.Add(time.Hour), func(grant *model.SupplyChainMatchScopeAuthorization) { grant.GroupVersion = 3 }), bindings: bindings, assignments: assignments, group: model.SupplyChainAccountNotificationGroup{TenantID: 17, GroupID: groupID, Version: 4}, agent: activeAgent},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			verifier := NewSupplyChainPersistedMatchScopeVerifier(supplyChainPersistedScopeReaderFake{
				authorization: test.authorization,
				bindings:      test.bindings,
				assignments:   test.assignments,
				group:         test.group,
				agent:         test.agent,
				err:           test.readerError,
			}, func() time.Time { return now })
			if err := verifier.VerifyMatchScope(tenant.WithTenantID(context.Background(), 17), test.request); !errors.Is(err, ErrSupplyChainMatchScopeDenied) {
				t.Fatalf("expected fail-closed authorization denial, got %v", err)
			}
		})
	}
}

func activeScopeAt(expiresAt time.Time, modify ...func(*model.SupplyChainMatchScopeAuthorization)) model.SupplyChainMatchScopeAuthorization {
	authorization := model.SupplyChainMatchScopeAuthorization{
		ID: "scope-17", TenantID: 17, AgentID: 3, GrantedToGroupID: "auto-tenant-17-agent-3", GroupVersion: 3,
		ExplicitAccountIDsJSON: "[]", AccountIDsJSON: `["31","32"]`,
		Version: 4, Status: model.SupplyChainStatusActive, ExpiresAt: &expiresAt,
	}
	for _, update := range modify {
		update(&authorization)
	}
	return authorization
}

func TestSupplyChainPersistedScopeVerifier_AllowsTenantAccountsWithoutEnabledBindings(t *testing.T) {
	previous := tenant.CurrentMode()
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() { tenant.SetMode(previous) })
	now := time.Date(2026, time.December, 18, 12, 0, 0, 0, time.UTC)
	groupID := "auto-tenant-17-agent-3"
	authorization := activeScopeAt(now.Add(time.Hour), func(grant *model.SupplyChainMatchScopeAuthorization) {
		grant.GroupVersion = 3
		grant.GrantedToGroupID = groupID
	})
	authorization.AccountIDsJSON = `["31","32","33"]`
	verifier := NewSupplyChainPersistedMatchScopeVerifier(supplyChainPersistedScopeReaderFake{
		authorization: authorization,
		bindings: []model.SupplyChainAccountBinding{
			{TenantID: 17, ChannelAccountID: "31", AgentID: 3, AccountGroupID: groupID, Enabled: true, Version: 2, AccountGroupVersion: 3},
			{TenantID: 17, ChannelAccountID: "32", AgentID: 3, AccountGroupID: groupID, Enabled: false, Version: 5, AccountGroupVersion: 3},
		},
		assignments: []model.SupplyChainAccountGroupAssignment{
			{TenantID: 17, ChannelAccountID: "31", GroupID: groupID, GroupVersion: 3},
		},
		group: model.SupplyChainAccountNotificationGroup{TenantID: 17, GroupID: groupID, Version: 3},
		agent: model.SupplyChainAgent{ID: 3, TenantID: 17, Status: model.SupplyChainStatusActive, Version: 1},
	}, func() time.Time { return now })
	request := SupplyChainMatchScopeRequest{
		TenantID: 17, ActorUserID: 23, AuthorizationID: "scope-17", Version: 4,
		ChannelAccountIDs: []string{"31", "32", "33"},
	}
	if err := verifier.VerifyMatchScope(tenant.WithTenantID(context.Background(), 17), request); err != nil {
		t.Fatalf("scope must accept active tenant accounts without enabled bindings: %v", err)
	}
}

func TestSupplyChainPersistedScopeVerifier_AcceptsLegacyScopeWithCurrentBindingChecks(t *testing.T) {
	previous := tenant.CurrentMode()
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() { tenant.SetMode(previous) })
	now := time.Date(2026, time.December, 18, 12, 0, 0, 0, time.UTC)
	authorization := model.SupplyChainMatchScopeAuthorization{
		ID: "legacy-scope-17", TenantID: 17, AgentID: 0, GrantedToGroupID: "auto-tenant-17", GroupVersion: 1,
		ExplicitAccountIDsJSON: "[]", AccountIDsJSON: `["31","32"]`,
		Version: 2, Status: model.SupplyChainStatusActive, ExpiresAt: func() *time.Time { value := now.Add(time.Hour); return &value }(),
	}
	bindings := []model.SupplyChainAccountBinding{
		{TenantID: 17, ChannelAccountID: "31", AgentID: 3, AccountGroupID: "auto-tenant-17-agent-3", Enabled: true, Version: 2, AccountGroupVersion: 1},
		{TenantID: 17, ChannelAccountID: "32", AgentID: 3, AccountGroupID: "auto-tenant-17-agent-3", Enabled: true, Version: 5, AccountGroupVersion: 1},
	}
	assignments := []model.SupplyChainAccountGroupAssignment{
		{TenantID: 17, ChannelAccountID: "31", GroupID: "auto-tenant-17-agent-3", GroupVersion: 1},
		{TenantID: 17, ChannelAccountID: "32", GroupID: "auto-tenant-17-agent-3", GroupVersion: 1},
	}
	verifier := NewSupplyChainPersistedMatchScopeVerifier(supplyChainPersistedScopeReaderFake{
		authorization: authorization,
		bindings:      bindings,
		assignments:   assignments,
		group:         model.SupplyChainAccountNotificationGroup{TenantID: 17, GroupID: "auto-tenant-17", Version: 1},
		agent:         model.SupplyChainAgent{ID: 3, TenantID: 17, Status: model.SupplyChainStatusActive, Version: 1},
	}, func() time.Time { return now })
	ctx := tenant.WithTenantID(context.Background(), 17)
	request := SupplyChainMatchScopeRequest{TenantID: 17, ActorUserID: 23, AuthorizationID: "legacy-scope-17", Version: 2, ChannelAccountIDs: []string{"31", "32"}}
	if err := verifier.VerifyMatchScope(ctx, request); err != nil {
		t.Fatalf("legacy scope with current bindings and active agent must be accepted for historical task verification: %v", err)
	}
	inactive := NewSupplyChainPersistedMatchScopeVerifier(supplyChainPersistedScopeReaderFake{
		authorization: authorization,
		bindings:      bindings,
		assignments:   assignments,
		group:         model.SupplyChainAccountNotificationGroup{TenantID: 17, GroupID: "auto-tenant-17", Version: 1},
		agent:         model.SupplyChainAgent{ID: 3, TenantID: 17, Status: model.SupplyChainStatusDisabled, Version: 1},
	}, func() time.Time { return now })
	if err := inactive.VerifyMatchScope(ctx, request); !errors.Is(err, ErrSupplyChainMatchScopeDenied) {
		t.Fatalf("legacy scope with inactive agent must be denied, got %v", err)
	}
	disabledBinding := NewSupplyChainPersistedMatchScopeVerifier(supplyChainPersistedScopeReaderFake{
		authorization: authorization,
		bindings:      []model.SupplyChainAccountBinding{bindings[0], {TenantID: 17, ChannelAccountID: "32", AgentID: 3, AccountGroupID: "auto-tenant-17-agent-3", Enabled: false, Version: 5, AccountGroupVersion: 1}},
		assignments:   assignments,
		group:         model.SupplyChainAccountNotificationGroup{TenantID: 17, GroupID: "auto-tenant-17", Version: 1},
		agent:         model.SupplyChainAgent{ID: 3, TenantID: 17, Status: model.SupplyChainStatusActive, Version: 1},
	}, func() time.Time { return now })
	if err := disabledBinding.VerifyMatchScope(ctx, request); err != nil {
		t.Fatalf("legacy scope disabled binding account is treated as explicit historical account, got %v", err)
	}
}
