package service

import (
	"context"
	"errors"
	"testing"
	"time"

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
func (fake matchScopeAccountRepositoryFake) DeleteByChannel(context.Context, uint, uint) error {
	return nil
}
func (fake matchScopeAccountRepositoryFake) SetIdentifyCodeByChannel(context.Context, uint, uint, string) error {
	return nil
}

type matchScopeAdminRepositoryFake struct {
	grant         model.SupplyChainMatchScopeAuthorization
	audit         model.SupplyChainMatchScopeAuditEvent
	tenantAdmin   bool
	adminTenantID uint
	adminUserID   uint
	bindings      []model.SupplyChainAccountBinding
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

func (fake *matchScopeAdminRepositoryFake) List(context.Context, uint) ([]model.SupplyChainMatchScopeAuthorization, error) {
	return []model.SupplyChainMatchScopeAuthorization{fake.grant}, nil
}
func (fake *matchScopeAdminRepositoryFake) FindScope(context.Context, uint, string, uint) (*model.SupplyChainMatchScopeAuthorization, error) {
	return nil, nil
}
func (fake *matchScopeAdminRepositoryFake) FindBindings(context.Context, uint, []string) ([]model.SupplyChainAccountBinding, error) {
	return fake.bindings, nil
}

func TestSupplyChainScopeAdmin_GrantValidatesContextAndAccountIDs(t *testing.T) {
	previous := tenant.CurrentMode()
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() { tenant.SetMode(previous) })

	repo := &matchScopeAdminRepositoryFake{
		tenantAdmin: true, adminTenantID: 17, adminUserID: 23,
		bindings: []model.SupplyChainAccountBinding{
			{TenantID: 17, ChannelAccountID: "31", AccountGroupID: "group-1", AccountGroupVersion: 3, Enabled: true, Version: 1},
			{TenantID: 17, ChannelAccountID: "32", AccountGroupID: "group-1", AccountGroupVersion: 3, Enabled: true, Version: 1},
		},
	}
	accounts := matchScopeAccountRepositoryFake{rows: []model.ChannelAccount{{ID: 31, TenantID: 17, Status: 1}, {ID: 32, TenantID: 17, Status: 1}}}
	svc := NewSupplyChainScopeAdminService(repo, accounts)
	expires := time.Now().Add(time.Hour)
	result, err := svc.Grant(tenant.WithTenantID(context.Background(), 17), 23, SupplyChainScopeGrantRequest{
		TenantID: 17, GroupID: "group-1", GroupVersion: 3, AccountIDs: []string{" 031 ", "32"}, Reason: "approved", ExpiresAt: &expires, Version: 1,
	})
	if err != nil {
		t.Fatalf("valid grant failed: %v", err)
	}
	if result.GrantedByUserID != 23 || result.TenantID != 17 || repo.audit.ActorUserID != 23 || repo.audit.Action != "grant" {
		t.Fatalf("grant/audit identity mismatch: grant=%+v audit=%+v", result, repo.audit)
	}
	if repo.grant.AccountIDsJSON != `["31","32"]` || result.Version != 1 || result.GroupVersion != 3 ||
		repo.audit.ScopeVersion != 1 || repo.audit.GroupVersion != 3 {
		t.Fatalf("grant scope/version mismatch: %+v", result)
	}
}

func TestSupplyChainScopeAdmin_RejectsSystemScopeAndForeignAccounts(t *testing.T) {
	previous := tenant.CurrentMode()
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() { tenant.SetMode(previous) })

	tests := []struct {
		name        string
		ctx         context.Context
		accounts    matchScopeAccountRepositoryFake
		tenantAdmin bool
		want        error
	}{
		{name: "system scope", ctx: tenant.WithSystemScope(tenant.WithTenantID(context.Background(), 17)), accounts: matchScopeAccountRepositoryFake{rows: []model.ChannelAccount{{ID: 31, TenantID: 17, Status: 1}}}, tenantAdmin: true, want: ErrSupplyChainMatchSystemScopeForbidden},
		{name: "foreign account", ctx: tenant.WithTenantID(context.Background(), 17), accounts: matchScopeAccountRepositoryFake{rows: []model.ChannelAccount{}}, tenantAdmin: true, want: ErrSupplyChainMatchAccountInvalid},
		{name: "non admin actor", ctx: tenant.WithTenantID(context.Background(), 17), accounts: matchScopeAccountRepositoryFake{rows: []model.ChannelAccount{{ID: 31, TenantID: 17, Status: 1}}}, want: ErrSupplyChainScopeAdminForbidden},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			repository := &matchScopeAdminRepositoryFake{
				tenantAdmin: test.tenantAdmin, adminTenantID: 17, adminUserID: 23,
				bindings: []model.SupplyChainAccountBinding{{TenantID: 17, ChannelAccountID: "31", AccountGroupID: "group-1", AccountGroupVersion: 3, Enabled: true, Version: 1}},
			}
			svc := NewSupplyChainScopeAdminService(repository, test.accounts)
			_, err := svc.Grant(test.ctx, 23, SupplyChainScopeGrantRequest{TenantID: 17, GroupID: "group-1", GroupVersion: 3, AccountIDs: []string{"31"}, Reason: "approved", Version: 1})
			if !errors.Is(err, test.want) {
				t.Fatalf("期望拒绝原因 %v，实际 %v", test.want, err)
			}
		})
	}
}

func TestSupplyChainScopeAdmin_RejectsClientGroupVersionThatDoesNotMatchBinding(t *testing.T) {
	previous := tenant.CurrentMode()
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() { tenant.SetMode(previous) })
	adminRepository := &matchScopeAdminRepositoryFake{
		tenantAdmin: true, adminTenantID: 17, adminUserID: 23,
		bindings: []model.SupplyChainAccountBinding{{TenantID: 17, ChannelAccountID: "31", AccountGroupID: "group-1", AccountGroupVersion: 4, Enabled: true, Version: 1}},
	}
	service := NewSupplyChainScopeAdminService(adminRepository, matchScopeAccountRepositoryFake{rows: []model.ChannelAccount{{ID: 31, TenantID: 17, Status: 1}}})
	_, err := service.Grant(tenant.WithTenantID(context.Background(), 17), 23, SupplyChainScopeGrantRequest{
		TenantID: 17, GroupID: "group-1", GroupVersion: 3, AccountIDs: []string{"31"}, Reason: "approved", Version: 1,
	})
	if !errors.Is(err, ErrSupplyChainScopeVersionInvalid) {
		t.Fatalf("expected stale group version rejection, got %v", err)
	}
}

func TestSupplyChainScopeAdmin_RecordsForbiddenRejectionAudit(t *testing.T) {
	previous := tenant.CurrentMode()
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() { tenant.SetMode(previous) })
	repo := &matchScopeAdminRepositoryFake{tenantAdmin: false, adminTenantID: 17, adminUserID: 23}
	service := NewSupplyChainScopeAdminService(repo, matchScopeAccountRepositoryFake{})
	_, err := service.Grant(tenant.WithTenantID(context.Background(), 17), 23, SupplyChainScopeGrantRequest{
		TenantID: 17, GroupID: "group-1", GroupVersion: 3, AccountIDs: []string{"31"}, Reason: "sensitive business reason body", Version: 1,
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

func TestSupplyChainScopeAdmin_AllowsActiveTenantAccountWithoutBinding(t *testing.T) {
	previous := tenant.CurrentMode()
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() { tenant.SetMode(previous) })
	adminRepository := &matchScopeAdminRepositoryFake{
		tenantAdmin: true, adminTenantID: 17, adminUserID: 23,
		bindings: []model.SupplyChainAccountBinding{
			{TenantID: 17, ChannelAccountID: "31", AccountGroupID: "auto-tenant-17", AccountGroupVersion: 1, Enabled: true, Version: 1},
		},
	}
	accounts := matchScopeAccountRepositoryFake{rows: []model.ChannelAccount{
		{ID: 31, TenantID: 17, Status: 1},
		{ID: 32, TenantID: 17, Status: 1},
	}}
	svc := NewSupplyChainScopeAdminService(adminRepository, accounts)
	result, err := svc.Grant(tenant.WithTenantID(context.Background(), 17), 23, SupplyChainScopeGrantRequest{
		TenantID: 17, GroupID: "auto-tenant-17", GroupVersion: 1, AccountIDs: []string{"31", "32"}, Reason: "允许未绑定账号", Version: 1,
	})
	if err != nil {
		t.Fatalf("unbound active tenant account must be allowed in scope grant: %v", err)
	}
	if result.AccountIDsJSON != `["31","32"]` {
		t.Fatalf("unexpected scope accounts: %+v", result)
	}
}
