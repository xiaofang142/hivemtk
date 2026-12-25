package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"gorm.io/gorm"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/repository"
)

type matchScopeAccountRepositoryFake struct {
	rows []model.ChannelAccount
	err  error
}

func (fake matchScopeAccountRepositoryFake) Available() bool { return true }
func (fake matchScopeAccountRepositoryFake) Create(context.Context, *model.ChannelAccount) error {
	return nil
}
func (fake matchScopeAccountRepositoryFake) GetByID(context.Context, uint, uint) (*model.ChannelAccount, error) {
	return nil, nil
}
func (fake matchScopeAccountRepositoryFake) List(context.Context, repository.ChannelAccountListOptions) ([]model.ChannelAccount, error) {
	return nil, nil
}
func (fake matchScopeAccountRepositoryFake) GetByIDs(context.Context, uint, []uint) ([]model.ChannelAccount, error) {
	return fake.rows, fake.err
}
func (fake matchScopeAccountRepositoryFake) GetByIdentifyCode(context.Context, string) (*model.ChannelAccount, error) {
	return nil, nil
}
func (fake matchScopeAccountRepositoryFake) ValidIdentifyCodes(context.Context) ([]string, error) {
	return nil, nil
}
func (fake matchScopeAccountRepositoryFake) Update(context.Context, uint, uint, map[string]any) error {
	return nil
}
func (fake matchScopeAccountRepositoryFake) Delete(context.Context, uint, uint) error { return nil }
func (fake matchScopeAccountRepositoryFake) DeleteByGroup(context.Context, uint, string) error {
	return nil
}
func (fake matchScopeAccountRepositoryFake) SetIdentifyCodeByGroup(context.Context, uint, string, string) error {
	return nil
}

type matchScopeAdminRepositoryFake struct {
	grant         model.SupplyChainMatchScopeAuthorization
	audit         model.SupplyChainMatchScopeAuditEvent
	tenantAdmin   bool
	adminTenantID uint
	adminUserID   uint
	agent         *model.SupplyChainAgent
	agentErr      error
	groupVersion  uint
	bindings      []model.SupplyChainAccountBinding
	listRows      []model.SupplyChainMatchScopeAuthorization
	listAgentID   uint64
	rejections    []supplyChainRejectionRecord
}

type supplyChainRejectionRecord struct {
	tenantID   uint
	entityType string
	entityID   string
	actorID    uint
	action     string
	code       string
}

func (fake *matchScopeAdminRepositoryFake) IsTenantAdmin(_ context.Context, tenantID, actorUserID uint) (bool, error) {
	return fake.tenantAdmin && tenantID == fake.adminTenantID && actorUserID == fake.adminUserID, nil
}

func (fake *matchScopeAdminRepositoryFake) Grant(_ context.Context, grant model.SupplyChainMatchScopeAuthorization, audit model.SupplyChainMatchScopeAuditEvent) (*model.SupplyChainMatchScopeAuthorization, error) {
	fake.grant, fake.audit = grant, audit
	return &grant, nil
}
func (fake *matchScopeAdminRepositoryFake) Revoke(_ context.Context, _ uint, id string, actor uint, reason string, version uint) (*model.SupplyChainMatchScopeAuthorization, error) {
	fake.grant.Status = model.SupplyChainStatusRevoked
	fake.grant.Version++
	fake.audit = model.SupplyChainMatchScopeAuditEvent{TenantID: fake.grant.TenantID, AuthorizationID: id, ActorUserID: actor, Action: "revoke", Reason: reason}
	return &fake.grant, nil
}
func (fake *matchScopeAdminRepositoryFake) RecordRejectedAction(_ context.Context, tenantID uint, entityType, entityID string, actorUserID uint, action, code string) error {
	fake.rejections = append(fake.rejections, supplyChainRejectionRecord{tenantID: tenantID, entityType: entityType, entityID: entityID, actorID: actorUserID, action: action, code: code})
	return nil
}
func (fake *matchScopeAdminRepositoryFake) List(_ context.Context, _ uint, agentID uint64) ([]model.SupplyChainMatchScopeAuthorization, error) {
	fake.listAgentID = agentID
	if fake.listRows != nil {
		return fake.listRows, nil
	}
	return []model.SupplyChainMatchScopeAuthorization{fake.grant}, nil
}
func (fake *matchScopeAdminRepositoryFake) FindScope(context.Context, uint, string, uint) (*model.SupplyChainMatchScopeAuthorization, error) {
	return nil, nil
}
func (fake *matchScopeAdminRepositoryFake) FindBindings(context.Context, uint, []string) ([]model.SupplyChainAccountBinding, error) {
	return fake.bindings, nil
}
func (fake *matchScopeAdminRepositoryFake) ListBindings(context.Context, uint) ([]model.SupplyChainAccountBinding, error) {
	return fake.bindings, nil
}
func (fake *matchScopeAdminRepositoryFake) FindAgent(context.Context, uint, uint64) (*model.SupplyChainAgent, error) {
	if fake.agentErr != nil {
		return nil, fake.agentErr
	}
	if fake.agent != nil {
		return fake.agent, nil
	}
	return &model.SupplyChainAgent{ID: 7, TenantID: 17, Status: model.SupplyChainStatusActive, Version: 1}, nil
}
func (fake *matchScopeAdminRepositoryFake) EnsureAgentNotificationGroup(_ context.Context, tenantID uint, agentID uint64, actorUserID uint) (*model.SupplyChainAccountNotificationGroup, error) {
	version := fake.groupVersion
	if version == 0 {
		version = 1
	}
	return &model.SupplyChainAccountNotificationGroup{TenantID: tenantID, GroupID: repository.SupplyChainAgentAutoGroupID(tenantID, agentID), Version: version, CreatedBy: actorUserID}, nil
}

func TestSupplyChainScopeAdmin_GrantDerivesAgentGroupAndSplitsExplicitAccounts(t *testing.T) {
	previous := tenant.CurrentMode()
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() { tenant.SetMode(previous) })

	repo := &matchScopeAdminRepositoryFake{
		tenantAdmin: true, adminTenantID: 17, adminUserID: 23,
		bindings: []model.SupplyChainAccountBinding{
			{TenantID: 17, ChannelAccountID: "31", AgentID: 7, AccountGroupID: repository.SupplyChainAgentAutoGroupID(17, 7), AccountGroupVersion: 1, Enabled: true, Version: 1},
			{TenantID: 17, ChannelAccountID: "33", AgentID: 8, AccountGroupID: repository.SupplyChainAgentAutoGroupID(17, 8), AccountGroupVersion: 1, Enabled: true, Version: 1},
		},
	}
	accounts := matchScopeAccountRepositoryFake{rows: []model.ChannelAccount{
		{ID: 31, TenantID: 17, Status: 1},
		{ID: 32, TenantID: 17, Status: 1},
	}}
	svc := NewSupplyChainScopeAdminService(repo, accounts)
	expires := time.Now().Add(time.Hour)
	result, err := svc.Grant(tenant.WithTenantID(context.Background(), 17), 23, SupplyChainScopeGrantRequest{
		TenantID: 17, AgentID: 7, GroupID: "ignored-client-group", GroupVersion: 99, Version: 9,
		AccountIDs: []string{" 031 ", "32"}, Reason: "approved", ExpiresAt: &expires,
	})
	if err != nil {
		t.Fatalf("valid grant failed: %v", err)
	}
	expectedGroup := repository.SupplyChainAgentAutoGroupID(17, 7)
	if result.GrantedByUserID != 23 || result.TenantID != 17 || result.AgentID != 7 ||
		result.GrantedToGroupID != expectedGroup || result.GroupVersion != 1 || result.Version != 1 {
		t.Fatalf("grant identity/group mismatch: %+v", result)
	}
	if result.AccountIDsJSON != `["31","32"]` || result.ExplicitAccountIDsJSON != `["32"]` {
		t.Fatalf("grant effective/explicit accounts mismatch: %+v", result)
	}
	if repo.audit.ActorUserID != 23 || repo.audit.Action != "grant" || repo.audit.AgentID != 7 ||
		repo.audit.ExplicitAccountIDsJSON != `["32"]` || repo.audit.GroupID != expectedGroup ||
		repo.audit.ScopeVersion != 1 || repo.audit.GroupVersion != 1 {
		t.Fatalf("grant audit mismatch: %+v", repo.audit)
	}
}

func TestSupplyChainScopeAdmin_GrantAllowsBoundAccountsWithoutExplicitRequest(t *testing.T) {
	previous := tenant.CurrentMode()
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() { tenant.SetMode(previous) })
	repo := &matchScopeAdminRepositoryFake{
		tenantAdmin: true, adminTenantID: 17, adminUserID: 23,
		bindings: []model.SupplyChainAccountBinding{
			{TenantID: 17, ChannelAccountID: "31", AgentID: 7, AccountGroupID: repository.SupplyChainAgentAutoGroupID(17, 7), AccountGroupVersion: 1, Enabled: true, Version: 1},
		},
	}
	svc := NewSupplyChainScopeAdminService(repo, matchScopeAccountRepositoryFake{rows: []model.ChannelAccount{{ID: 31, TenantID: 17, Status: 1}}})
	result, err := svc.Grant(tenant.WithTenantID(context.Background(), 17), 23, SupplyChainScopeGrantRequest{
		TenantID: 17, AgentID: 7, Reason: "bound only",
	})
	if err != nil {
		t.Fatalf("bound accounts only grant must succeed: %v", err)
	}
	if result.AccountIDsJSON != `["31"]` || result.ExplicitAccountIDsJSON != `[]` {
		t.Fatalf("bound only grant accounts mismatch: %+v", result)
	}
}

func TestSupplyChainScopeAdmin_GrantAllowsEnabledOtherAgentBindingAsExplicitAccount(t *testing.T) {
	previous := tenant.CurrentMode()
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() { tenant.SetMode(previous) })
	repo := &matchScopeAdminRepositoryFake{
		tenantAdmin: true, adminTenantID: 17, adminUserID: 23,
		bindings: []model.SupplyChainAccountBinding{
			{TenantID: 17, ChannelAccountID: "31", AgentID: 7, AccountGroupID: repository.SupplyChainAgentAutoGroupID(17, 7), AccountGroupVersion: 1, Enabled: true, Version: 1},
			{TenantID: 17, ChannelAccountID: "32", AgentID: 8, AccountGroupID: repository.SupplyChainAgentAutoGroupID(17, 8), AccountGroupVersion: 1, Enabled: true, Version: 3},
		},
	}
	svc := NewSupplyChainScopeAdminService(repo, matchScopeAccountRepositoryFake{rows: []model.ChannelAccount{
		{ID: 31, TenantID: 17, Status: 1},
		{ID: 32, TenantID: 17, Status: 1},
	}})
	result, err := svc.Grant(tenant.WithTenantID(context.Background(), 17), 23, SupplyChainScopeGrantRequest{
		TenantID: 17, AgentID: 7, AccountIDs: []string{"32"}, Reason: "cross-agent explicit account",
	})
	if err != nil {
		t.Fatalf("enabled other-agent binding must be grantable explicitly: %v", err)
	}
	if result.AccountIDsJSON != `["31","32"]` || result.ExplicitAccountIDsJSON != `["32"]` {
		t.Fatalf("cross-agent explicit account mismatch: %+v", result)
	}
}

func TestSupplyChainScopeAdmin_GrantAllowsDisabledOtherAgentBindingAsExplicitAccount(t *testing.T) {
	previous := tenant.CurrentMode()
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() { tenant.SetMode(previous) })
	repo := &matchScopeAdminRepositoryFake{
		tenantAdmin: true, adminTenantID: 17, adminUserID: 23,
		bindings: []model.SupplyChainAccountBinding{
			{TenantID: 17, ChannelAccountID: "31", AgentID: 7, AccountGroupID: repository.SupplyChainAgentAutoGroupID(17, 7), AccountGroupVersion: 1, Enabled: true, Version: 1},
			{TenantID: 17, ChannelAccountID: "32", AgentID: 8, AccountGroupID: repository.SupplyChainAgentAutoGroupID(17, 8), AccountGroupVersion: 1, Enabled: false, Version: 2},
			{TenantID: 17, ChannelAccountID: "33", AgentID: 7, AccountGroupID: repository.SupplyChainAgentAutoGroupID(17, 7), AccountGroupVersion: 1, Enabled: false, Version: 2},
		},
	}
	svc := NewSupplyChainScopeAdminService(repo, matchScopeAccountRepositoryFake{rows: []model.ChannelAccount{
		{ID: 31, TenantID: 17, Status: 1},
		{ID: 32, TenantID: 17, Status: 1},
		{ID: 33, TenantID: 17, Status: 1},
	}})
	result, err := svc.Grant(tenant.WithTenantID(context.Background(), 17), 23, SupplyChainScopeGrantRequest{
		TenantID: 17, AgentID: 7, AccountIDs: []string{"31", "32", "33"}, Reason: "disabled bindings stay explicit",
	})
	if err != nil {
		t.Fatalf("disabled binding explicit grant must succeed: %v", err)
	}
	if result.AccountIDsJSON != `["31","32","33"]` || result.ExplicitAccountIDsJSON != `["32","33"]` {
		t.Fatalf("disabled bindings must stay explicit while enabled same-agent binding auto-includes: %+v", result)
	}
}

func TestSupplyChainScopeAdmin_RejectsInvalidGrantContextsAgentsAndAccounts(t *testing.T) {
	previous := tenant.CurrentMode()
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() { tenant.SetMode(previous) })
	ctx := tenant.WithTenantID(context.Background(), 17)
	validAccounts := matchScopeAccountRepositoryFake{rows: []model.ChannelAccount{
		{ID: 31, TenantID: 17, Status: 1},
		{ID: 32, TenantID: 17, Status: 1},
	}}
	validBindings := []model.SupplyChainAccountBinding{
		{TenantID: 17, ChannelAccountID: "31", AgentID: 7, AccountGroupID: repository.SupplyChainAgentAutoGroupID(17, 7), AccountGroupVersion: 1, Enabled: true, Version: 1},
		{TenantID: 17, ChannelAccountID: "32", AgentID: 8, AccountGroupID: repository.SupplyChainAgentAutoGroupID(17, 8), AccountGroupVersion: 1, Enabled: true, Version: 1},
	}
	tests := []struct {
		name        string
		reqCtx      context.Context
		tenantAdmin bool
		agent       *model.SupplyChainAgent
		agentErr    error
		accounts    matchScopeAccountRepositoryFake
		bindings    []model.SupplyChainAccountBinding
		request     SupplyChainScopeGrantRequest
		want        error
	}{
		{name: "system scope", reqCtx: tenant.WithSystemScope(ctx), tenantAdmin: true, accounts: validAccounts, request: SupplyChainScopeGrantRequest{TenantID: 17, AgentID: 7, AccountIDs: []string{"31"}, Reason: "approved"}, want: ErrSupplyChainMatchSystemScopeForbidden},
		{name: "non admin actor", reqCtx: ctx, accounts: validAccounts, request: SupplyChainScopeGrantRequest{TenantID: 17, AgentID: 7, AccountIDs: []string{"31"}, Reason: "approved"}, want: ErrSupplyChainScopeAdminForbidden},
		{name: "missing agent", reqCtx: ctx, tenantAdmin: true, accounts: validAccounts, request: SupplyChainScopeGrantRequest{TenantID: 17, AccountIDs: []string{"31"}, Reason: "approved"}, want: ErrSupplyChainScopeAgentRequired},
		{name: "agent not found", reqCtx: ctx, tenantAdmin: true, agentErr: gorm.ErrRecordNotFound, accounts: validAccounts, request: SupplyChainScopeGrantRequest{TenantID: 17, AgentID: 7, AccountIDs: []string{"31"}, Reason: "approved"}, want: ErrSupplyChainScopeAgentNotFound},
		{name: "revoked agent", reqCtx: ctx, tenantAdmin: true, agent: &model.SupplyChainAgent{ID: 7, TenantID: 17, Status: model.SupplyChainStatusRevoked, Version: 2}, accounts: validAccounts, request: SupplyChainScopeGrantRequest{TenantID: 17, AgentID: 7, AccountIDs: []string{"31"}, Reason: "approved"}, want: ErrSupplyChainScopeAgentInvalid},
		{name: "foreign account", reqCtx: ctx, tenantAdmin: true, accounts: matchScopeAccountRepositoryFake{rows: []model.ChannelAccount{}}, request: SupplyChainScopeGrantRequest{TenantID: 17, AgentID: 7, AccountIDs: []string{"31"}, Reason: "approved"}, want: ErrSupplyChainMatchAccountInvalid},
		{name: "missing reason", reqCtx: ctx, tenantAdmin: true, accounts: validAccounts, request: SupplyChainScopeGrantRequest{TenantID: 17, AgentID: 7, AccountIDs: []string{"31"}, Reason: " "}, want: ErrSupplyChainScopeReasonRequired},
		{name: "expired", reqCtx: ctx, tenantAdmin: true, accounts: validAccounts, request: SupplyChainScopeGrantRequest{TenantID: 17, AgentID: 7, AccountIDs: []string{"31"}, Reason: "approved", ExpiresAt: func() *time.Time { value := time.Now().Add(-time.Minute); return &value }()}, want: ErrSupplyChainScopeExpiryInvalid},
		{name: "empty effective accounts", reqCtx: ctx, tenantAdmin: true, accounts: validAccounts, bindings: []model.SupplyChainAccountBinding{}, request: SupplyChainScopeGrantRequest{TenantID: 17, AgentID: 7, Reason: "approved"}, want: ErrSupplyChainMatchAccountsRequired},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			bindings := test.bindings
			if bindings == nil {
				bindings = validBindings
			}
			repo := &matchScopeAdminRepositoryFake{
				tenantAdmin: test.tenantAdmin, adminTenantID: 17, adminUserID: 23,
				agent: test.agent, agentErr: test.agentErr, bindings: bindings,
			}
			svc := NewSupplyChainScopeAdminService(repo, test.accounts)
			_, err := svc.Grant(test.reqCtx, 23, test.request)
			if !errors.Is(err, test.want) {
				t.Fatalf("期望拒绝原因 %v，实际 %v", test.want, err)
			}
		})
	}
}

func TestSupplyChainScopeAdmin_GrantRequiresActiveAccountRows(t *testing.T) {
	previous := tenant.CurrentMode()
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() { tenant.SetMode(previous) })
	repo := &matchScopeAdminRepositoryFake{tenantAdmin: true, adminTenantID: 17, adminUserID: 23, bindings: []model.SupplyChainAccountBinding{{TenantID: 17, ChannelAccountID: "31", AgentID: 7, Enabled: true, AccountGroupID: repository.SupplyChainAgentAutoGroupID(17, 7), AccountGroupVersion: 1, Version: 1}}}
	svc := NewSupplyChainScopeAdminService(repo, matchScopeAccountRepositoryFake{rows: []model.ChannelAccount{{ID: 31, TenantID: 17, Status: 0}}})
	if _, err := svc.Grant(tenant.WithTenantID(context.Background(), 17), 23, SupplyChainScopeGrantRequest{TenantID: 17, AgentID: 7, AccountIDs: []string{"31"}, Reason: "approved"}); !errors.Is(err, ErrSupplyChainMatchAccountInvalid) {
		t.Fatalf("disabled account must be rejected, got %v", err)
	}
}

func TestSupplyChainScopeAdmin_RecordsForbiddenRejectionAudit(t *testing.T) {
	previous := tenant.CurrentMode()
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() { tenant.SetMode(previous) })
	repo := &matchScopeAdminRepositoryFake{tenantAdmin: false, adminTenantID: 17, adminUserID: 23}
	svc := NewSupplyChainScopeAdminService(repo, matchScopeAccountRepositoryFake{})
	_, err := svc.Grant(tenant.WithTenantID(context.Background(), 17), 23, SupplyChainScopeGrantRequest{
		TenantID: 17, AgentID: 7, AccountIDs: []string{"31"}, Reason: "sensitive business reason body",
	})
	if !errors.Is(err, ErrSupplyChainScopeAdminForbidden) {
		t.Fatalf("non-admin grant must remain forbidden, got %v", err)
	}
	if len(repo.rejections) != 1 {
		t.Fatalf("forbidden grant must record one rejection audit, got %+v", repo.rejections)
	}
	rejection := repo.rejections[0]
	if rejection.tenantID != 17 || rejection.entityType != "scope" || rejection.actorID != 23 || rejection.action != "grant" || rejection.code != "forbidden" {
		t.Fatalf("rejection audit identity mismatch: %+v", rejection)
	}
	if rejection.entityID == "sensitive business reason body" || rejection.code == "sensitive business reason body" {
		t.Fatalf("rejection audit must not carry request body: %+v", rejection)
	}
}

func TestSupplyChainScopeAdmin_ListFiltersByAgent(t *testing.T) {
	previous := tenant.CurrentMode()
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() { tenant.SetMode(previous) })
	repo := &matchScopeAdminRepositoryFake{
		tenantAdmin: true, adminTenantID: 17, adminUserID: 23,
		listRows: []model.SupplyChainMatchScopeAuthorization{{ID: "scope-7", TenantID: 17, AgentID: 7, AgentName: "agent-seven"}},
	}
	svc := NewSupplyChainScopeAdminService(repo, matchScopeAccountRepositoryFake{})
	rows, err := svc.List(tenant.WithTenantID(context.Background(), 17), 23, 17, 7)
	if err != nil {
		t.Fatal(err)
	}
	if repo.listAgentID != 7 || len(rows) != 1 || rows[0].AgentName != "agent-seven" {
		t.Fatalf("list agent filter/name mismatch: agentID=%d rows=%+v", repo.listAgentID, rows)
	}
}
