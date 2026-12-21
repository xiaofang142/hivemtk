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
	err           error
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
	accountIDs, err := json.Marshal([]string{"31", "32"})
	if err != nil {
		t.Fatal(err)
	}
	expiresAt := now.Add(time.Hour)
	authorization := model.SupplyChainMatchScopeAuthorization{
		ID: "scope-17", TenantID: 17, GrantedToGroupID: "group-1", GroupVersion: 3, AccountIDsJSON: string(accountIDs),
		Version: 4, Status: model.SupplyChainStatusActive, ExpiresAt: &expiresAt,
	}
	bindings := []model.SupplyChainAccountBinding{
		{TenantID: 17, ChannelAccountID: "31", AccountGroupID: "group-1", Enabled: true, Version: 2, AccountGroupVersion: 3},
		{TenantID: 17, ChannelAccountID: "32", AccountGroupID: "group-1", Enabled: true, Version: 5, AccountGroupVersion: 3},
	}
	assignments := []model.SupplyChainAccountGroupAssignment{
		{TenantID: 17, ChannelAccountID: "31", GroupID: "group-1", GroupVersion: 3},
		{TenantID: 17, ChannelAccountID: "32", GroupID: "group-1", GroupVersion: 3},
	}
	verifier := NewSupplyChainPersistedMatchScopeVerifier(supplyChainPersistedScopeReaderFake{
		authorization: authorization,
		bindings:      bindings,
		assignments:   assignments,
		group:         model.SupplyChainAccountNotificationGroup{TenantID: 17, GroupID: "group-1", Version: 3},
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
	accountIDs, err := json.Marshal([]string{"31", "32"})
	if err != nil {
		t.Fatal(err)
	}
	expiresAt := now
	authorization := model.SupplyChainMatchScopeAuthorization{
		ID: "scope-17", TenantID: 17, GrantedToGroupID: "group-1", GroupVersion: 3, AccountIDsJSON: string(accountIDs),
		Version: 4, Status: model.SupplyChainStatusActive, ExpiresAt: &expiresAt,
	}
	bindings := []model.SupplyChainAccountBinding{
		{TenantID: 17, ChannelAccountID: "31", AccountGroupID: "group-1", Enabled: true, Version: 2, AccountGroupVersion: 3},
		{TenantID: 17, ChannelAccountID: "32", AccountGroupID: "group-1", Enabled: true, Version: 5, AccountGroupVersion: 3},
	}
	assignments := []model.SupplyChainAccountGroupAssignment{
		{TenantID: 17, ChannelAccountID: "31", GroupID: "group-1", GroupVersion: 3},
		{TenantID: 17, ChannelAccountID: "32", GroupID: "group-1", GroupVersion: 3},
	}
	tests := []struct {
		name          string
		request       SupplyChainMatchScopeRequest
		authorization model.SupplyChainMatchScopeAuthorization
		bindings      []model.SupplyChainAccountBinding
		assignments   []model.SupplyChainAccountGroupAssignment
		group         model.SupplyChainAccountNotificationGroup
		readerError   error
	}{
		{name: "expired grant", request: SupplyChainMatchScopeRequest{TenantID: 17, ActorUserID: 23, AuthorizationID: "scope-17", Version: 4, ChannelAccountIDs: []string{"31", "32"}}, authorization: authorization, bindings: bindings},
		{name: "stale version", request: SupplyChainMatchScopeRequest{TenantID: 17, ActorUserID: 23, AuthorizationID: "scope-17", Version: 3, ChannelAccountIDs: []string{"31", "32"}}, authorization: activeScopeAt(now.Add(time.Hour)), bindings: bindings},
		{name: "revoked grant", request: SupplyChainMatchScopeRequest{TenantID: 17, ActorUserID: 23, AuthorizationID: "scope-17", Version: 4, ChannelAccountIDs: []string{"31", "32"}}, authorization: activeScopeAt(now.Add(time.Hour), func(grant *model.SupplyChainMatchScopeAuthorization) { grant.Status = model.SupplyChainStatusRevoked }), bindings: bindings},
		{name: "binding group changed", request: SupplyChainMatchScopeRequest{TenantID: 17, ActorUserID: 23, AuthorizationID: "scope-17", Version: 4, ChannelAccountIDs: []string{"31", "32"}}, authorization: activeScopeAt(now.Add(time.Hour)), bindings: []model.SupplyChainAccountBinding{bindings[0], {TenantID: 17, ChannelAccountID: "32", AccountGroupID: "other-group", Enabled: true, Version: 5, AccountGroupVersion: 3}}, assignments: assignments},
		{name: "assignment group changed while binding is stale", request: SupplyChainMatchScopeRequest{TenantID: 17, ActorUserID: 23, AuthorizationID: "scope-17", Version: 4, ChannelAccountIDs: []string{"31", "32"}}, authorization: activeScopeAt(now.Add(time.Hour), func(grant *model.SupplyChainMatchScopeAuthorization) { grant.GroupVersion = 3 }), bindings: bindings, assignments: []model.SupplyChainAccountGroupAssignment{{TenantID: 17, ChannelAccountID: "31", GroupID: "group-1", GroupVersion: 3}, {TenantID: 17, ChannelAccountID: "32", GroupID: "other-group", GroupVersion: 4}}},
		{name: "repository unavailable", request: SupplyChainMatchScopeRequest{TenantID: 17, ActorUserID: 23, AuthorizationID: "scope-17", Version: 4, ChannelAccountIDs: []string{"31", "32"}}, authorization: activeScopeAt(now.Add(time.Hour)), bindings: bindings, readerError: errors.New("database unavailable")},
		{name: "notification group version changed", request: SupplyChainMatchScopeRequest{TenantID: 17, ActorUserID: 23, AuthorizationID: "scope-17", Version: 4, ChannelAccountIDs: []string{"31", "32"}}, authorization: activeScopeAt(now.Add(time.Hour), func(grant *model.SupplyChainMatchScopeAuthorization) { grant.GroupVersion = 3 }), bindings: bindings, assignments: assignments, group: model.SupplyChainAccountNotificationGroup{TenantID: 17, GroupID: "group-1", Version: 4}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			verifier := NewSupplyChainPersistedMatchScopeVerifier(supplyChainPersistedScopeReaderFake{
				authorization: test.authorization,
				bindings:      test.bindings,
				assignments:   test.assignments,
				group:         test.group,
				err:           test.readerError,
			}, func() time.Time { return now })
			if err := verifier.VerifyMatchScope(tenant.WithTenantID(context.Background(), 17), test.request); !errors.Is(err, ErrSupplyChainMatchScopeDenied) {
				t.Fatalf("expected fail-closed authorization denial, got %v", err)
			}
		})
	}
}

func activeScopeAt(expiresAt time.Time, modify ...func(*model.SupplyChainMatchScopeAuthorization)) model.SupplyChainMatchScopeAuthorization {
	accountIDs, _ := json.Marshal([]string{"31", "32"})
	authorization := model.SupplyChainMatchScopeAuthorization{
		ID: "scope-17", TenantID: 17, GrantedToGroupID: "group-1", AccountIDsJSON: string(accountIDs),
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
	authorization := activeScopeAt(now.Add(time.Hour), func(grant *model.SupplyChainMatchScopeAuthorization) { grant.GroupVersion = 3 })
	authorization.AccountIDsJSON = `["31","32","33"]`
	verifier := NewSupplyChainPersistedMatchScopeVerifier(supplyChainPersistedScopeReaderFake{
		authorization: authorization,
		bindings: []model.SupplyChainAccountBinding{
			{TenantID: 17, ChannelAccountID: "31", AccountGroupID: "group-1", Enabled: true, Version: 2, AccountGroupVersion: 3},
			{TenantID: 17, ChannelAccountID: "32", AccountGroupID: "group-1", Enabled: false, Version: 5, AccountGroupVersion: 3},
		},
		assignments: []model.SupplyChainAccountGroupAssignment{
			{TenantID: 17, ChannelAccountID: "31", GroupID: "group-1", GroupVersion: 3},
		},
		group: model.SupplyChainAccountNotificationGroup{TenantID: 17, GroupID: "group-1", Version: 3},
	}, func() time.Time { return now })
	request := SupplyChainMatchScopeRequest{
		TenantID: 17, ActorUserID: 23, AuthorizationID: "scope-17", Version: 4,
		ChannelAccountIDs: []string{"31", "32", "33"},
	}
	if err := verifier.VerifyMatchScope(tenant.WithTenantID(context.Background(), 17), request); err != nil {
		t.Fatalf("scope must accept active tenant accounts without enabled bindings: %v", err)
	}
}
