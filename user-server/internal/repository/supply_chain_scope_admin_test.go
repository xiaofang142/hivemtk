package repository

import (
	"context"
	"errors"
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
)

func TestSupplyChainScopeAdminRepository_GrantRequiresCurrentTenantAdminInsideTransaction(t *testing.T) {
	database := testutil.NewTestDB(t, &model.SystemUser{}, &model.SupplyChainMatchScopeAuthorization{}, &model.SupplyChainMatchScopeAuditEvent{})
	ctx := tenant.OnlyTenant(context.Background(), 41)
	if err := database.Create(&model.SystemUser{ID: 23, TenantID: 41, Username: "scope-admin-test", Password: "synthetic", Role: model.SystemUserRoleUser, Status: 1, Enabled: true}).Error; err != nil {
		t.Fatal(err)
	}

	repository := NewSupplyChainScopeAdminRepositoryWithDB(database)
	_, err := repository.Grant(ctx, model.SupplyChainMatchScopeAuthorization{
		ID: "scope-41", TenantID: 41, GrantedByUserID: 23, GrantedToGroupID: "group-41",
		AccountIDsJSON: `[]`, Version: 1, Status: model.SupplyChainStatusActive,
	}, model.SupplyChainMatchScopeAuditEvent{
		ID: "audit-41", TenantID: 41, AuthorizationID: "scope-41", ActorUserID: 23, Action: "grant",
	})
	if !errors.Is(err, ErrSupplyChainScopeAdminForbidden) {
		t.Fatalf("grant by non-admin should be rejected in transaction, got %v", err)
	}
}

func TestSupplyChainScopeAdminRepository_RevokeRequiresCurrentTenantAdminInsideTransaction(t *testing.T) {
	database := testutil.NewTestDB(t, &model.SystemUser{}, &model.SupplyChainMatchScopeAuthorization{}, &model.SupplyChainMatchScopeAuditEvent{})
	ctx := tenant.OnlyTenant(context.Background(), 41)
	if err := database.Create(&model.SystemUser{ID: 23, TenantID: 41, Username: "scope-user-test", Password: "synthetic", Role: model.SystemUserRoleUser, Status: 1, Enabled: true}).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.Create(&model.SupplyChainMatchScopeAuthorization{
		ID: "scope-41", TenantID: 41, GrantedByUserID: 23, GrantedToGroupID: "group-41",
		AccountIDsJSON: `[]`, Version: 1, Status: model.SupplyChainStatusActive,
	}).Error; err != nil {
		t.Fatal(err)
	}

	repository := NewSupplyChainScopeAdminRepositoryWithDB(database)
	_, err := repository.Revoke(ctx, 41, "scope-41", 23, "synthetic revocation", 1)
	if !errors.Is(err, ErrSupplyChainScopeAdminForbidden) {
		t.Fatalf("revoke by non-admin should be rejected in transaction, got %v", err)
	}
}

func TestSupplyChainScopeAdminRepository_GrantRechecksCurrentGroupBindingInsideTransaction(t *testing.T) {
	database := testutil.NewTestDB(t,
		&model.SystemUser{},
		&model.SupplyChainAgent{},
		&model.SupplyChainAccountBinding{},
		&model.SupplyChainAccountNotificationGroup{},
		&model.SupplyChainAccountGroupAssignment{},
		&model.SupplyChainMatchScopeAuthorization{},
		&model.SupplyChainMatchScopeAuditEvent{},
	)
	ctx := tenant.OnlyTenant(context.Background(), 41)
	if err := database.Create(&model.SystemUser{ID: 23, TenantID: 41, Username: "scope-admin-test", Password: "synthetic", Role: model.SystemUserRoleAdmin, Status: 1, Enabled: true}).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.Create(&model.SupplyChainAgent{ID: 7, TenantID: 41, Name: "synthetic-agent", Status: model.SupplyChainStatusDisabled}).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.Create(&model.SupplyChainAccountBinding{TenantID: 41, ChannelAccountID: "31", AgentID: 7, AccountGroupID: "group-current", AccountGroupVersion: 3, Enabled: true, Version: 4}).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.Create(&model.SupplyChainAccountNotificationGroup{TenantID: 41, GroupID: "group-current", Version: 4, CreatedBy: 23}).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.Create(&model.SupplyChainAccountGroupAssignment{TenantID: 41, ChannelAccountID: "31", GroupID: "group-current", GroupVersion: 4}).Error; err != nil {
		t.Fatal(err)
	}

	repository := NewSupplyChainScopeAdminRepositoryWithDB(database)
	_, err := repository.Grant(ctx, model.SupplyChainMatchScopeAuthorization{
		ID: "scope-41", TenantID: 41, GrantedByUserID: 23, GrantedToGroupID: "group-current",
		GroupVersion: 3, AccountIDsJSON: `["31"]`, Version: 1, Status: model.SupplyChainStatusActive,
	}, model.SupplyChainMatchScopeAuditEvent{
		ID: "audit-41", TenantID: 41, AuthorizationID: "scope-41", ActorUserID: 23, Action: "grant",
	})
	if err == nil {
		t.Fatal("scope grant must reject a stale group version inside its transaction")
	}
}
