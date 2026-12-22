package repository

import (
	"context"
	"errors"
	"testing"
	"time"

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
	if err := database.Create(&model.SupplyChainAgent{ID: 7, TenantID: 41, Name: "synthetic-agent", Status: model.SupplyChainStatusActive, Version: 1}).Error; err != nil {
		t.Fatal(err)
	}
	agentGroup := SupplyChainAgentAutoGroupID(41, 7)
	if err := database.Create(&model.SupplyChainAccountBinding{TenantID: 41, ChannelAccountID: "31", AgentID: 7, AccountGroupID: agentGroup, AccountGroupVersion: 3, Enabled: true, Version: 4}).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.Create(&model.SupplyChainAccountNotificationGroup{TenantID: 41, GroupID: agentGroup, Version: 4, CreatedBy: 23}).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.Create(&model.SupplyChainAccountGroupAssignment{TenantID: 41, ChannelAccountID: "31", GroupID: agentGroup, GroupVersion: 4}).Error; err != nil {
		t.Fatal(err)
	}

	repository := NewSupplyChainScopeAdminRepositoryWithDB(database)
	_, err := repository.Grant(ctx, model.SupplyChainMatchScopeAuthorization{
		ID: "scope-41", TenantID: 41, AgentID: 7, GrantedByUserID: 23, GrantedToGroupID: agentGroup,
		GroupVersion: 3, ExplicitAccountIDsJSON: "[]", AccountIDsJSON: `["31"]`, Version: 1, Status: model.SupplyChainStatusActive,
	}, model.SupplyChainMatchScopeAuditEvent{
		ID: "audit-41", TenantID: 41, AuthorizationID: "scope-41", ActorUserID: 23, Action: "grant",
	})
	if err == nil {
		t.Fatal("scope grant must reject a stale group version inside its transaction")
	}
}

func TestSupplyChainScopeAdminRepository_GrantAndRevokeCascadeActiveScopeWork(t *testing.T) {
	database := testutil.NewTestDB(t,
		&model.SystemUser{},
		&model.ChannelAccount{},
		&model.SupplyChainAgent{},
		&model.SupplyChainAccountBinding{},
		&model.SupplyChainAccountNotificationGroup{},
		&model.SupplyChainAccountGroupAssignment{},
		&model.SupplyChainMatchScopeAuthorization{},
		&model.SupplyChainMatchScopeAuditEvent{},
		&model.SupplyChainMatchPair{},
		&model.SupplyChainTask{},
		&model.SupplyChainNotificationEvent{},
		&model.SupplyChainNotificationRecipient{},
		&model.SupplyChainOutboxDelivery{},
		&model.SupplyChainOutboxDeliveryHistory{},
		&model.SupplyChainConfigAudit{},
	)
	ctx := tenant.OnlyTenant(context.Background(), 41)
	t.Cleanup(func() {
		_ = database.WithContext(tenant.WithSystemScope(context.Background())).Exec("TRUNCATE TABLE supply_chain_match_scope_audit_events, supply_chain_match_scope_authorizations, supply_chain_notification_recipients, supply_chain_notification_events, supply_chain_outbox_deliveries, supply_chain_outbox_delivery_history, supply_chain_match_pairs, supply_chain_tasks, supply_chain_account_group_assignments, supply_chain_account_notification_groups, supply_chain_account_bindings, supply_chain_agents, supply_chain_config_audits, channel_accounts, system_users").Error
	})
	if err := database.Create(&model.SystemUser{ID: 23, TenantID: 41, Username: "scope-admin", Password: "synthetic", Role: model.SystemUserRoleAdmin, Status: 1, Enabled: true}).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.Create(&model.ChannelAccount{ID: 31, TenantID: 41, ChannelID: 1, Name: "synthetic-31", Type: "dm", Status: 1, IdentifyCode: "synthetic-scope-31", DataScope: "{}", OwnerUserIDs: model.JSONStrings{}}).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.Create(&model.ChannelAccount{ID: 32, TenantID: 41, ChannelID: 1, Name: "synthetic-32", Type: "dm", Status: 1, IdentifyCode: "synthetic-scope-32", DataScope: "{}", OwnerUserIDs: model.JSONStrings{}}).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.Create(&model.SupplyChainAgent{ID: 7, TenantID: 41, Name: "synthetic-agent", Status: model.SupplyChainStatusActive, Version: 2}).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.Create(&model.SupplyChainAgent{ID: 8, TenantID: 41, Name: "other-agent", Status: model.SupplyChainStatusActive, Version: 1}).Error; err != nil {
		t.Fatal(err)
	}
	agentGroup := SupplyChainAgentAutoGroupID(41, 7)
	otherGroup := SupplyChainAgentAutoGroupID(41, 8)
	if err := database.Create(&model.SupplyChainAccountNotificationGroup{TenantID: 41, GroupID: agentGroup, Version: 1, CreatedBy: 23}).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.Create(&model.SupplyChainAccountNotificationGroup{TenantID: 41, GroupID: otherGroup, Version: 1, CreatedBy: 23}).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.Create(&model.SupplyChainAccountGroupAssignment{TenantID: 41, ChannelAccountID: "31", GroupID: agentGroup, GroupVersion: 1}).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.Create(&model.SupplyChainAccountBinding{TenantID: 41, ChannelAccountID: "31", AgentID: 7, AccountGroupID: agentGroup, AccountGroupVersion: 1, Enabled: true, Version: 4}).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.Create(&model.SupplyChainAccountBinding{TenantID: 41, ChannelAccountID: "32", AgentID: 8, AccountGroupID: otherGroup, AccountGroupVersion: 1, Enabled: true, Version: 1}).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.Create(&model.SupplyChainMatchScopeAuthorization{
		ID: "legacy-scope-41", TenantID: 41, AgentID: 0, GrantedByUserID: 23,
		GrantedToGroupID: "auto-tenant-41", GroupVersion: 1, ExplicitAccountIDsJSON: "[]",
		AccountIDsJSON: `["31"]`, Version: 1, Status: model.SupplyChainStatusActive,
	}).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.Create(&model.SupplyChainMatchScopeAuthorization{
		ID: "other-scope-41", TenantID: 41, AgentID: 8, GrantedByUserID: 23,
		GrantedToGroupID: otherGroup, GroupVersion: 1, ExplicitAccountIDsJSON: "[]",
		AccountIDsJSON: `["31"]`, Version: 1, Status: model.SupplyChainStatusActive,
	}).Error; err != nil {
		t.Fatal(err)
	}
	repository := NewSupplyChainScopeAdminRepositoryWithDB(database)
	first, err := repository.Grant(ctx, model.SupplyChainMatchScopeAuthorization{
		ID: "scope-first", TenantID: 41, AgentID: 7, GrantedByUserID: 23, GrantedToGroupID: agentGroup,
		GroupVersion: 1, ExplicitAccountIDsJSON: "[]", AccountIDsJSON: `["31"]`, Version: 1, Status: model.SupplyChainStatusActive,
	}, model.SupplyChainMatchScopeAuditEvent{
		ID: "audit-first", TenantID: 41, AuthorizationID: "scope-first", AgentID: 7, GroupID: agentGroup,
		AccountIDsJSON: `["31"]`, ExplicitAccountIDsJSON: "[]", ActorUserID: 23, Action: "grant", Reason: "first grant", ScopeVersion: 1, GroupVersion: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	scopeID := first.ID
	scopeVersion := first.Version
	if err := database.Create(&model.SupplyChainMatchPair{ID: "pair-first", TenantID: 41, BuyerItemID: "buyer", BuyerRevision: 1, SellerItemID: "seller", SellerRevision: 1, MatchScopeID: &scopeID, MatchScopeVersion: &scopeVersion, Status: "pending"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.Create(&model.SupplyChainTask{ID: "task-first", TenantID: 41, EventID: "event-first", SystemMessageID: 1, ChannelAccountID: "31", AgentID: 7, AgentVersion: 2, ConfigurationVersion: 4, AuthorizationID: "scope-first", AuthorizationVersion: 1, AccountGroupID: agentGroup, AccountGroupVersion: 1, Status: model.SupplyChainStatusPending}).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.Create(&model.SupplyChainNotificationEvent{ID: "notification-first", TenantID: 41, PairID: "pair-first", ChannelAccountID: "31", GroupVersion: 1, ViewLevel: "safe_task", TemplateVersion: 1, Status: "pending"}).Error; err != nil {
		t.Fatal(err)
	}
	recipient := model.SupplyChainNotificationRecipient{TenantID: 41, NotificationID: "notification-first", EmployeeUserID: 24, ChannelIdentity: "synthetic-identity", IdentityVersion: 1}
	if err := database.Create(&recipient).Error; err != nil {
		t.Fatal(err)
	}
	delivery := model.SupplyChainOutboxDelivery{TenantID: 41, RecipientID: recipient.ID, IdempotencyKey: "first-delivery", Status: "pending"}
	if err := database.Create(&delivery).Error; err != nil {
		t.Fatal(err)
	}
	claimedRecipient := model.SupplyChainNotificationRecipient{TenantID: 41, NotificationID: "notification-first", EmployeeUserID: 25, ChannelIdentity: "synthetic-claimed-identity", IdentityVersion: 1}
	if err := database.Create(&claimedRecipient).Error; err != nil {
		t.Fatal(err)
	}
	claimedLease := time.Now().UTC().Add(time.Minute)
	claimedDelivery := model.SupplyChainOutboxDelivery{
		TenantID: 41, RecipientID: claimedRecipient.ID, IdempotencyKey: "claimed-delivery",
		Status: "pending", ClaimToken: "in-flight-claim", LeaseUntil: &claimedLease,
	}
	if err := database.Create(&claimedDelivery).Error; err != nil {
		t.Fatal(err)
	}
	second, err := repository.Grant(ctx, model.SupplyChainMatchScopeAuthorization{
		ID: "scope-second", TenantID: 41, AgentID: 7, GrantedByUserID: 23, GrantedToGroupID: agentGroup,
		GroupVersion: 1, ExplicitAccountIDsJSON: `["32"]`, AccountIDsJSON: `["31","32"]`, Version: 1, Status: model.SupplyChainStatusActive,
	}, model.SupplyChainMatchScopeAuditEvent{
		ID: "audit-second", TenantID: 41, AuthorizationID: "scope-second", AgentID: 7, GroupID: agentGroup,
		AccountIDsJSON: `["31","32"]`, ExplicitAccountIDsJSON: `["32"]`, ActorUserID: 23, Action: "grant", Reason: "second grant", ScopeVersion: 1, GroupVersion: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	if second.ExplicitAccountIDsJSON != `["32"]` || second.AccountIDsJSON != `["31","32"]` {
		t.Fatalf("other-agent bound account must be explicit in grant: %+v", second)
	}
	var firstAfter model.SupplyChainMatchScopeAuthorization
	if err := database.Where("tenant_id = ? AND id = ?", 41, "scope-first").First(&firstAfter).Error; err != nil {
		t.Fatal(err)
	}
	if firstAfter.Status != model.SupplyChainStatusRevoked || firstAfter.Version != 2 {
		t.Fatalf("new grant must revoke prior active scope: %+v", firstAfter)
	}
	if second.Status != model.SupplyChainStatusActive || second.ID != "scope-second" || second.AgentID != 7 {
		t.Fatalf("new scope must be active: %+v", second)
	}
	var legacyScope, otherScope model.SupplyChainMatchScopeAuthorization
	if err := database.Where("tenant_id = ? AND id = ?", 41, "legacy-scope-41").First(&legacyScope).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.Where("tenant_id = ? AND id = ?", 41, "other-scope-41").First(&otherScope).Error; err != nil {
		t.Fatal(err)
	}
	if legacyScope.Status != model.SupplyChainStatusActive || legacyScope.Version != 1 || legacyScope.AgentID != 0 {
		t.Fatalf("legacy scope must remain untouched by new grants: %+v", legacyScope)
	}
	if otherScope.Status != model.SupplyChainStatusActive || otherScope.Version != 1 {
		t.Fatalf("other agent scope must remain untouched by new grant: %+v", otherScope)
	}
	var scopeRevokeAudit model.SupplyChainMatchScopeAuditEvent
	if err := database.Where("tenant_id = ? AND authorization_id = ? AND action = ?", 41, "scope-first", "revoke").First(&scopeRevokeAudit).Error; err != nil {
		t.Fatal(err)
	}
	if scopeRevokeAudit.ActorUserID != 23 || scopeRevokeAudit.Reason != "superseded_by_grant" || scopeRevokeAudit.ScopeVersion != 2 || scopeRevokeAudit.AgentID != 7 || scopeRevokeAudit.ExplicitAccountIDsJSON != "[]" {
		t.Fatalf("superseded scope audit mismatch: %+v", scopeRevokeAudit)
	}
	var pair model.SupplyChainMatchPair
	if err := database.Where("tenant_id = ? AND id = ?", 41, "pair-first").First(&pair).Error; err != nil || pair.Status != "invalidated" || pair.InvalidatedAt == nil {
		t.Fatalf("prior scope pair must be invalidated: %+v err=%v", pair, err)
	}
	var task model.SupplyChainTask
	if err := database.Where("tenant_id = ? AND id = ?", 41, "task-first").First(&task).Error; err != nil || task.Status != "cancelled" || task.FailureCode != "authorization_revoked" || task.LeaseToken != "" {
		t.Fatalf("prior scope task must be cancelled: %+v err=%v", task, err)
	}
	var stoppedDelivery model.SupplyChainOutboxDelivery
	if err := database.Where("tenant_id = ? AND id = ?", 41, delivery.ID).First(&stoppedDelivery).Error; err != nil || stoppedDelivery.Status != "failed" || stoppedDelivery.FailureCode != "authorization_revoked" {
		t.Fatalf("pending outbox must be stopped: %+v err=%v", stoppedDelivery, err)
	}
	var history model.SupplyChainOutboxDeliveryHistory
	if err := database.Where("tenant_id = ? AND delivery_id = ?", 41, delivery.ID).First(&history).Error; err != nil {
		t.Fatal(err)
	}
	if history.PreviousStatus != "pending" || history.NextStatus != "failed" || history.Outcome != "permanent" || history.ActorUserID != 23 || history.AuditAction != "delivery_cancelled_scope_revoked" {
		t.Fatalf("stopped outbox history mismatch: %+v", history)
	}
	var claimedAfter model.SupplyChainOutboxDelivery
	if err := database.Where("tenant_id = ? AND id = ?", 41, claimedDelivery.ID).First(&claimedAfter).Error; err != nil {
		t.Fatal(err)
	}
	if claimedAfter.Status != "pending" || claimedAfter.ClaimToken != "in-flight-claim" || claimedAfter.LeaseUntil == nil || !claimedAfter.LeaseUntil.Equal(claimedLease) {
		t.Fatalf("claimed in-flight delivery must be skipped on scope revocation: %+v", claimedAfter)
	}
	var claimedHistoryCount int64
	if err := database.Model(&model.SupplyChainOutboxDeliveryHistory{}).
		Where("tenant_id = ? AND delivery_id = ?", 41, claimedDelivery.ID).Count(&claimedHistoryCount).Error; err != nil {
		t.Fatal(err)
	}
	if claimedHistoryCount != 0 {
		t.Fatalf("claimed in-flight delivery must not get cancellation history, got %d", claimedHistoryCount)
	}
	var event model.SupplyChainNotificationEvent
	if err := database.Where("tenant_id = ? AND id = ?", 41, "notification-first").First(&event).Error; err != nil || event.Status != "failed" {
		t.Fatalf("pending notification event must fail on scope revocation: %+v err=%v", event, err)
	}
	if _, err := repository.Revoke(ctx, 41, "scope-second", 23, "revoke second", 1); err != nil {
		t.Fatal(err)
	}
	var revoked model.SupplyChainMatchScopeAuthorization
	if err := database.Where("tenant_id = ? AND id = ?", 41, "scope-second").First(&revoked).Error; err != nil || revoked.Status != model.SupplyChainStatusRevoked || revoked.Version != 2 {
		t.Fatalf("scope revocation mismatch: %+v err=%v", revoked, err)
	}
}

func TestSupplyChainScopeAdminRepository_RejectsDisabledChannelAccount(t *testing.T) {
	database := testutil.NewTestDB(t,
		&model.SystemUser{},
		&model.ChannelAccount{},
		&model.SupplyChainAgent{},
		&model.SupplyChainAccountBinding{},
		&model.SupplyChainAccountNotificationGroup{},
		&model.SupplyChainAccountGroupAssignment{},
		&model.SupplyChainMatchScopeAuthorization{},
		&model.SupplyChainMatchScopeAuditEvent{},
		&model.SupplyChainConfigAudit{},
	)
	ctx := tenant.OnlyTenant(context.Background(), 41)
	t.Cleanup(func() {
		_ = database.WithContext(tenant.WithSystemScope(context.Background())).Exec("TRUNCATE TABLE supply_chain_match_scope_audit_events, supply_chain_match_scope_authorizations, supply_chain_account_group_assignments, supply_chain_account_notification_groups, supply_chain_account_bindings, supply_chain_agents, supply_chain_config_audits, channel_accounts, system_users").Error
	})
	if err := database.Create(&model.SystemUser{ID: 23, TenantID: 41, Username: "scope-admin", Password: "synthetic", Role: model.SystemUserRoleAdmin, Status: 1, Enabled: true}).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.Create(&model.ChannelAccount{ID: 31, TenantID: 41, ChannelID: 1, Name: "disabled-31", Type: "dm", Status: 0, IdentifyCode: "synthetic-disabled-31", DataScope: "{}", OwnerUserIDs: model.JSONStrings{}}).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.Create(&model.SupplyChainAgent{ID: 7, TenantID: 41, Name: "synthetic-agent", Status: model.SupplyChainStatusActive, Version: 1}).Error; err != nil {
		t.Fatal(err)
	}
	agentGroup := SupplyChainAgentAutoGroupID(41, 7)
	if err := database.Create(&model.SupplyChainAccountNotificationGroup{TenantID: 41, GroupID: agentGroup, Version: 1, CreatedBy: 23}).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.Create(&model.SupplyChainAccountGroupAssignment{TenantID: 41, ChannelAccountID: "31", GroupID: agentGroup, GroupVersion: 1}).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.Create(&model.SupplyChainAccountBinding{TenantID: 41, ChannelAccountID: "31", AgentID: 7, AccountGroupID: agentGroup, AccountGroupVersion: 1, Enabled: true, Version: 1}).Error; err != nil {
		t.Fatal(err)
	}
	repository := NewSupplyChainScopeAdminRepositoryWithDB(database)
	_, err := repository.Grant(ctx, model.SupplyChainMatchScopeAuthorization{
		ID: "scope-disabled", TenantID: 41, AgentID: 7, GrantedByUserID: 23, GrantedToGroupID: agentGroup,
		GroupVersion: 1, ExplicitAccountIDsJSON: "[]", AccountIDsJSON: `["31"]`, Version: 1, Status: model.SupplyChainStatusActive,
	}, model.SupplyChainMatchScopeAuditEvent{
		ID: "audit-disabled", TenantID: 41, AuthorizationID: "scope-disabled", AgentID: 7, GroupID: agentGroup,
		AccountIDsJSON: `["31"]`, ExplicitAccountIDsJSON: "[]", ActorUserID: 23, Action: "grant", Reason: "disabled account attempt", ScopeVersion: 1, GroupVersion: 1,
	})
	if err == nil {
		t.Fatal("disabled channel account must be rejected for scope grant")
	}
	var count int64
	if err := database.Model(&model.SupplyChainMatchScopeAuthorization{}).Where("tenant_id = ?", 41).Count(&count).Error; err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatalf("rejected grant must not persist scope rows, got %d", count)
	}
}

func TestSupplyChainWorkerRuntimeRejectsDisabledChannelAccountContext(t *testing.T) {
	database := testutil.NewTestDB(t,
		&model.Channel{},
		&model.ChannelAccount{},
		&model.SupplyChainAgent{},
		&model.SupplyChainAccountBinding{},
		&model.SupplyChainAccountNotificationGroup{},
		&model.SupplyChainAccountGroupAssignment{},
		&model.SupplyChainAccountGroupSnapshot{},
	)
	ctx := tenant.OnlyTenant(context.Background(), 41)
	t.Cleanup(func() {
		_ = database.WithContext(tenant.WithSystemScope(context.Background())).Exec("TRUNCATE TABLE channel_accounts, channels, supply_chain_agents, supply_chain_account_bindings, supply_chain_account_notification_groups, supply_chain_account_group_assignments, supply_chain_account_group_snapshots").Error
	})
	if err := database.Create(&model.Channel{ID: 1, TenantID: 41, Name: "wecom", Code: "wecom", Enabled: true}).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.Create(&model.ChannelAccount{ID: 31, TenantID: 41, ChannelID: 1, Name: "disabled-31", Type: "dm", Status: 0, IdentifyCode: "synthetic-runtime-disabled-31", DataScope: "{}", OwnerUserIDs: model.JSONStrings{}}).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.Create(&model.SupplyChainAgent{ID: 7, TenantID: 41, Name: "synthetic-agent", Status: model.SupplyChainStatusActive, Version: 1}).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.Create(&model.SupplyChainAccountNotificationGroup{TenantID: 41, GroupID: "group-41", Version: 1, CreatedBy: 23}).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.Create(&model.SupplyChainAccountGroupAssignment{TenantID: 41, ChannelAccountID: "31", GroupID: "group-41", GroupVersion: 1}).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.Create(&model.SupplyChainAccountBinding{TenantID: 41, ChannelAccountID: "31", AgentID: 7, AccountGroupID: "group-41", AccountGroupVersion: 1, Enabled: true, Version: 1}).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := loadSupplyChainNotificationAccountContext(ctx, database, 41, "31"); !errors.Is(err, ErrSupplyChainWorkerRuntimeNotFound) {
		t.Fatalf("disabled channel account must fail worker account context, got %v", err)
	}
}

func TestSupplyChainScopeAdminRepository_GrantAllowsActiveTenantAccountWithoutBinding(t *testing.T) {
	database := testutil.NewTestDB(t,
		&model.SystemUser{}, &model.ChannelAccount{}, &model.SupplyChainAgent{}, &model.SupplyChainAccountNotificationGroup{},
		&model.SupplyChainMatchScopeAuthorization{}, &model.SupplyChainMatchScopeAuditEvent{},
	)
	ctx := tenant.OnlyTenant(context.Background(), 41)
	t.Cleanup(func() {
		_ = database.WithContext(tenant.WithSystemScope(context.Background())).Exec("TRUNCATE TABLE supply_chain_match_scope_audit_events, supply_chain_match_scope_authorizations, supply_chain_account_notification_groups, channel_accounts, supply_chain_agents, system_users").Error
	})
	if err := database.Create(&model.SystemUser{ID: 23, TenantID: 41, Username: "scope-admin-unbound", Password: "synthetic", Role: model.SystemUserRoleAdmin, Status: 1, Enabled: true}).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.Create(&model.ChannelAccount{ID: 31, TenantID: 41, ChannelID: 1, Name: "synthetic-31", Type: "dm", Status: 1, IdentifyCode: "synthetic-unbound-31", DataScope: "{}", OwnerUserIDs: model.JSONStrings{}}).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.Create(&model.ChannelAccount{ID: 32, TenantID: 41, ChannelID: 1, Name: "synthetic-32", Type: "dm", Status: 1, IdentifyCode: "synthetic-unbound-32", DataScope: "{}", OwnerUserIDs: model.JSONStrings{}}).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.Create(&model.SupplyChainAgent{ID: 7, TenantID: 41, Name: "synthetic-agent", Status: model.SupplyChainStatusActive, Version: 1}).Error; err != nil {
		t.Fatal(err)
	}
	agentGroup := SupplyChainAgentAutoGroupID(41, 7)
	if err := database.Create(&model.SupplyChainAccountNotificationGroup{TenantID: 41, GroupID: agentGroup, Version: 1, CreatedBy: 23}).Error; err != nil {
		t.Fatal(err)
	}
	repository := NewSupplyChainScopeAdminRepositoryWithDB(database)
	if _, err := repository.Grant(ctx, model.SupplyChainMatchScopeAuthorization{
		ID: "scope-unbound", TenantID: 41, AgentID: 7, GrantedByUserID: 23, GrantedToGroupID: agentGroup,
		GroupVersion: 1, ExplicitAccountIDsJSON: `["31","32"]`, AccountIDsJSON: `["31","32"]`, Version: 1, Status: model.SupplyChainStatusActive,
	}, model.SupplyChainMatchScopeAuditEvent{
		ID: "audit-unbound", TenantID: 41, AuthorizationID: "scope-unbound", AgentID: 7, GroupID: agentGroup,
		AccountIDsJSON: `["31","32"]`, ExplicitAccountIDsJSON: `["31","32"]`, ActorUserID: 23, Action: "grant", Reason: "unbound allow", ScopeVersion: 1, GroupVersion: 1,
	}); err != nil {
		t.Fatalf("scope grant must allow active tenant accounts without bindings: %v", err)
	}
}

func TestSupplyChainScopeAdminRepository_ListFiltersAndIncludesAgentName(t *testing.T) {
	database := testutil.NewTestDB(t,
		&model.SupplyChainAgent{},
		&model.SupplyChainMatchScopeAuthorization{},
	)
	t.Cleanup(func() {
		_ = database.WithContext(tenant.WithSystemScope(context.Background())).Exec("TRUNCATE TABLE supply_chain_match_scope_authorizations, supply_chain_agents RESTART IDENTITY CASCADE").Error
	})
	ctx := tenant.OnlyTenant(context.Background(), 41)
	if err := database.Create(&model.SupplyChainAgent{ID: 7, TenantID: 41, Name: "alpha-agent", Status: model.SupplyChainStatusActive, Version: 1}).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.Create(&model.SupplyChainAgent{ID: 8, TenantID: 41, Name: "beta-agent", Status: model.SupplyChainStatusActive, Version: 1}).Error; err != nil {
		t.Fatal(err)
	}
	for _, scope := range []model.SupplyChainMatchScopeAuthorization{
		{ID: "scope-7", TenantID: 41, AgentID: 7, GrantedByUserID: 23, GrantedToGroupID: SupplyChainAgentAutoGroupID(41, 7), GroupVersion: 1, ExplicitAccountIDsJSON: "[]", AccountIDsJSON: `["31"]`, Version: 1, Status: model.SupplyChainStatusActive},
		{ID: "scope-8", TenantID: 41, AgentID: 8, GrantedByUserID: 23, GrantedToGroupID: SupplyChainAgentAutoGroupID(41, 8), GroupVersion: 1, ExplicitAccountIDsJSON: "[]", AccountIDsJSON: `["32"]`, Version: 1, Status: model.SupplyChainStatusActive},
		{ID: "scope-legacy", TenantID: 41, AgentID: 0, GrantedByUserID: 23, GrantedToGroupID: "auto-tenant-41", GroupVersion: 1, ExplicitAccountIDsJSON: "[]", AccountIDsJSON: `["31"]`, Version: 1, Status: model.SupplyChainStatusActive},
	} {
		scope := scope
		if err := database.Create(&scope).Error; err != nil {
			t.Fatal(err)
		}
	}
	repository := NewSupplyChainScopeAdminRepositoryWithDB(database)
	all, err := repository.List(ctx, 41, 0)
	if err != nil || len(all) != 3 {
		t.Fatalf("list all scopes mismatch: %+v err=%v", all, err)
	}
	filtered, err := repository.List(ctx, 41, 7)
	if err != nil || len(filtered) != 1 || filtered[0].ID != "scope-7" || filtered[0].AgentName != "alpha-agent" {
		t.Fatalf("filtered list mismatch: %+v err=%v", filtered, err)
	}
}
