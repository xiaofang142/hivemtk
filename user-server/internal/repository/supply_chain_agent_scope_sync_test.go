package repository_test

import (
	"context"
	"encoding/json"
	"testing"

	"gorm.io/gorm"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/repository"
)

type supplyChainAgentScopeFixture struct {
	t          *testing.T
	db         *gorm.DB
	ctx        context.Context
	adminID    uint
	agentOneID uint64
	agentTwoID uint64
	configRepo repository.SupplyChainConfigRepository
	scopeRepo  repository.SupplyChainScopeAdminRepository
}

func newSupplyChainAgentScopeFixture(t *testing.T) *supplyChainAgentScopeFixture {
	t.Helper()
	ctx := tenant.WithTenantID(context.Background(), 7)
	database := testutil.NewTestDB(t,
		&model.SystemUser{},
		&model.EmployeeNotifyPreference{},
		&model.Channel{},
		&model.ChannelAccount{},
		&model.SupplyChainAgent{},
		&model.SupplyChainAgentRevision{},
		&model.SupplyChainAccountBinding{},
		&model.SupplyChainAccountNotificationGroup{},
		&model.SupplyChainAccountGroupAssignment{},
		&model.SupplyChainAccountGroupSnapshot{},
		&model.SupplyChainConfigAudit{},
		&model.SupplyChainMatchScopeAuthorization{},
		&model.SupplyChainMatchScopeAuditEvent{},
		&model.SupplyChainMatchPair{},
		&model.SupplyChainTask{},
		&model.SupplyChainNotificationEvent{},
		&model.SupplyChainNotificationRecipient{},
		&model.SupplyChainOutboxDelivery{},
		&model.SupplyChainOutboxDeliveryHistory{},
	).WithContext(ctx)
	t.Cleanup(func() {
		_ = database.WithContext(tenant.WithSystemScope(context.Background())).Exec("TRUNCATE TABLE supply_chain_match_scope_audit_events, supply_chain_match_scope_authorizations, supply_chain_notification_recipients, supply_chain_notification_events, supply_chain_outbox_deliveries, supply_chain_outbox_delivery_history, supply_chain_match_pairs, supply_chain_tasks, supply_chain_account_group_assignments, supply_chain_account_notification_groups, supply_chain_account_bindings, supply_chain_agents, supply_chain_config_audits, employee_notify_preferences, channel_accounts, channels, system_users RESTART IDENTITY CASCADE").Error
	})
	admin := model.SystemUser{TenantID: 7, Username: "agent-scope-admin", Password: "x", Role: model.SystemUserRoleAdmin, Status: 1, Enabled: true}
	owner := model.SystemUser{TenantID: 7, Username: "agent-scope-owner", Password: "x", Role: model.SystemUserRoleUser, Status: 1, Enabled: true, WeComUserID: "agent-scope-wecom"}
	for _, user := range []*model.SystemUser{&admin, &owner} {
		if err := database.Create(user).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := database.Create(&model.EmployeeNotifyPreference{TenantID: 7, UserID: owner.ID, Channels: model.JSONStrings{model.LeadNotifyChannelWeCom}}).Error; err != nil {
		t.Fatal(err)
	}
	channel := model.Channel{TenantID: 7, Name: "wecom", Code: "wecom", Enabled: true}
	if err := database.Create(&channel).Error; err != nil {
		t.Fatal(err)
	}
	for _, spec := range []struct {
		id   uint
		name string
	}{
		{31, "agent-scope-a"},
		{32, "agent-scope-b"},
		{33, "agent-scope-c"},
	} {
		account := model.ChannelAccount{
			ID: spec.id, TenantID: 7, ChannelID: channel.ID, Name: spec.name, Type: "dm", Status: 1,
			IdentifyCode: "agent-scope-" + spec.name, DataScope: "{}", OwnerUserIDs: model.JSONStrings{"1"},
		}
		if err := database.Create(&account).Error; err != nil {
			t.Fatal(err)
		}
	}
	for _, agent := range []model.SupplyChainAgent{
		{ID: 10, TenantID: 7, Name: "agent-ten", Status: model.SupplyChainStatusActive, Version: 2},
		{ID: 11, TenantID: 7, Name: "agent-eleven", Status: model.SupplyChainStatusActive, Version: 1},
	} {
		agent := agent
		if err := database.Create(&agent).Error; err != nil {
			t.Fatal(err)
		}
	}
	return &supplyChainAgentScopeFixture{
		t: t, db: database, ctx: ctx, adminID: admin.ID,
		agentOneID: 10, agentTwoID: 11,
		configRepo: repository.NewSupplyChainConfigRepositoryWithDB(database),
		scopeRepo:  repository.NewSupplyChainScopeAdminRepositoryWithDB(database),
	}
}

func (fixture *supplyChainAgentScopeFixture) grant(scopeID string, agentID uint64, explicit []string, effective []string) model.SupplyChainMatchScopeAuthorization {
	fixture.t.Helper()
	explicitJSON, err := json.Marshal(explicit)
	if err != nil {
		fixture.t.Fatal(err)
	}
	effectiveJSON, err := json.Marshal(effective)
	if err != nil {
		fixture.t.Fatal(err)
	}
	groupID := repository.SupplyChainAgentAutoGroupID(7, agentID)
	group, err := fixture.scopeRepo.EnsureAgentNotificationGroup(fixture.ctx, 7, agentID, fixture.adminID)
	if err != nil {
		fixture.t.Fatal(err)
	}
	if group.GroupID != groupID {
		fixture.t.Fatalf("unexpected group: %+v", group)
	}
	scope, err := fixture.scopeRepo.Grant(fixture.ctx, model.SupplyChainMatchScopeAuthorization{
		ID: scopeID, TenantID: 7, AgentID: agentID, GrantedByUserID: fixture.adminID,
		GrantedToGroupID: groupID, GroupVersion: group.Version,
		ExplicitAccountIDsJSON: string(explicitJSON), AccountIDsJSON: string(effectiveJSON),
		Version: 1, Status: model.SupplyChainStatusActive,
	}, model.SupplyChainMatchScopeAuditEvent{
		ID: "audit-" + scopeID, TenantID: 7, AuthorizationID: scopeID, AgentID: agentID,
		GroupID: groupID, AccountIDsJSON: string(effectiveJSON), ExplicitAccountIDsJSON: string(explicitJSON),
		ActorUserID: fixture.adminID, Action: "grant", Reason: "test grant", ScopeVersion: 1, GroupVersion: group.Version,
	})
	if err != nil {
		fixture.t.Fatalf("grant scope %s: %v", scopeID, err)
	}
	return *scope
}

func (fixture *supplyChainAgentScopeFixture) activeScopes(agentID uint64) []model.SupplyChainMatchScopeAuthorization {
	fixture.t.Helper()
	var scopes []model.SupplyChainMatchScopeAuthorization
	if err := fixture.db.WithContext(fixture.ctx).
		Where("tenant_id = ? AND agent_id = ? AND status = ?", 7, agentID, model.SupplyChainStatusActive).
		Find(&scopes).Error; err != nil {
		fixture.t.Fatal(err)
	}
	return scopes
}

func decodeAgentScopeAccounts(t *testing.T, raw string) []string {
	t.Helper()
	var values []string
	if err := json.Unmarshal([]byte(raw), &values); err != nil {
		t.Fatalf("decode accounts %q: %v", raw, err)
	}
	return values
}

func sameAgentScopeAccounts(got []string, expected ...string) bool {
	if len(got) != len(expected) {
		return false
	}
	for index := range expected {
		if got[index] != expected[index] {
			return false
		}
	}
	return true
}

func TestSupplyChainAgentScopeSync_SaveAccountBindingRotatesOnlyAffectedAgents(t *testing.T) {
	fixture := newSupplyChainAgentScopeFixture(t)
	if _, err := fixture.configRepo.SaveAccountBinding(fixture.ctx, fixture.adminID, 7, "31", fixture.agentOneID, true, "bind a"); err != nil {
		t.Fatal(err)
	}
	if _, err := fixture.configRepo.SaveAccountBinding(fixture.ctx, fixture.adminID, 7, "32", fixture.agentOneID, true, "bind b"); err != nil {
		t.Fatal(err)
	}
	first := fixture.grant("scope-a1", fixture.agentOneID, []string{"33"}, []string{"31", "32", "33"})
	if _, err := fixture.configRepo.SaveAccountBinding(fixture.ctx, fixture.adminID, 7, "33", fixture.agentTwoID, true, "bind c agent two"); err != nil {
		t.Fatal(err)
	}
	agentOneScopes := fixture.activeScopes(fixture.agentOneID)
	if len(agentOneScopes) != 1 || agentOneScopes[0].ID == first.ID || agentOneScopes[0].Version != 1 ||
		agentOneScopes[0].ExplicitAccountIDsJSON != `[]` ||
		!sameAgentScopeAccounts(decodeAgentScopeAccounts(t, agentOneScopes[0].AccountIDsJSON), "31", "32") {
		t.Fatalf("agent one scope must rotate removing newly bound explicit account: %+v", agentOneScopes)
	}
	if len(fixture.activeScopes(fixture.agentTwoID)) != 0 {
		t.Fatalf("binding change must not create authorization for agent two")
	}
	var revokedFirst model.SupplyChainMatchScopeAuthorization
	if err := fixture.db.WithContext(fixture.ctx).Where("tenant_id = ? AND id = ?", 7, first.ID).First(&revokedFirst).Error; err != nil {
		t.Fatal(err)
	}
	if revokedFirst.Status != model.SupplyChainStatusRevoked || revokedFirst.Version != 2 {
		t.Fatalf("old scope must be revoked with version+1: %+v", revokedFirst)
	}
	var grantAudit model.SupplyChainMatchScopeAuditEvent
	if err := fixture.db.WithContext(fixture.ctx).
		Where("tenant_id = ? AND authorization_id = ? AND action = ?", 7, agentOneScopes[0].ID, "grant").
		First(&grantAudit).Error; err != nil {
		t.Fatal(err)
	}
	if grantAudit.AgentID != fixture.agentOneID || grantAudit.ExplicitAccountIDsJSON != `[]` ||
		grantAudit.ActorUserID != fixture.adminID || grantAudit.Reason != "bind c agent two" {
		t.Fatalf("rotation grant audit mismatch: %+v", grantAudit)
	}
	second := fixture.grant("scope-b1", fixture.agentTwoID, nil, []string{"33"})
	if _, err := fixture.configRepo.SaveAccountBinding(fixture.ctx, fixture.adminID, 7, "31", fixture.agentTwoID, true, "move a to agent two"); err != nil {
		t.Fatal(err)
	}
	agentOneScopes = fixture.activeScopes(fixture.agentOneID)
	if len(agentOneScopes) != 1 || !sameAgentScopeAccounts(decodeAgentScopeAccounts(t, agentOneScopes[0].AccountIDsJSON), "32") ||
		agentOneScopes[0].ExplicitAccountIDsJSON != `[]` {
		t.Fatalf("old agent scope must remove moved binding account: %+v", agentOneScopes)
	}
	agentTwoScopes := fixture.activeScopes(fixture.agentTwoID)
	if len(agentTwoScopes) != 1 || agentTwoScopes[0].ID == second.ID ||
		!sameAgentScopeAccounts(decodeAgentScopeAccounts(t, agentTwoScopes[0].AccountIDsJSON), "31", "33") ||
		agentTwoScopes[0].ExplicitAccountIDsJSON != `[]` {
		t.Fatalf("new agent scope must include moved binding account: %+v", agentTwoScopes)
	}
	unaffectedAgentOneScope := agentOneScopes[0]
	unchangedAgentTwo := agentTwoScopes[0]
	if _, err := fixture.configRepo.SaveAccountBinding(fixture.ctx, fixture.adminID, 7, "31", fixture.agentTwoID, false, "disable moved a"); err != nil {
		t.Fatal(err)
	}
	agentTwoScopes = fixture.activeScopes(fixture.agentTwoID)
	if len(agentTwoScopes) != 1 || agentTwoScopes[0].ID == unchangedAgentTwo.ID ||
		!sameAgentScopeAccounts(decodeAgentScopeAccounts(t, agentTwoScopes[0].AccountIDsJSON), "33") {
		t.Fatalf("disabling binding must rotate new agent scope: %+v", agentTwoScopes)
	}
	agentOneScopes = fixture.activeScopes(fixture.agentOneID)
	if len(agentOneScopes) != 1 || agentOneScopes[0].ID != unaffectedAgentOneScope.ID {
		t.Fatalf("disabling another agent binding must not change unaffected agent scope: %+v", agentOneScopes)
	}
	if _, err := fixture.configRepo.SaveAccountBinding(fixture.ctx, fixture.adminID, 7, "32", fixture.agentOneID, false, "disable last b"); err != nil {
		t.Fatal(err)
	}
	if len(fixture.activeScopes(fixture.agentOneID)) != 0 {
		t.Fatalf("disabling last effective account must revoke active scope")
	}
	var revokedLast model.SupplyChainMatchScopeAuthorization
	if err := fixture.db.WithContext(fixture.ctx).Where("tenant_id = ? AND id = ?", 7, unaffectedAgentOneScope.ID).First(&revokedLast).Error; err != nil {
		t.Fatal(err)
	}
	if revokedLast.Status != model.SupplyChainStatusRevoked || revokedLast.Version != 2 {
		t.Fatalf("last scope must revoke with version+1: %+v", revokedLast)
	}
}

func TestSupplyChainAgentScopeSync_UpsertBindingRotatesActiveScope(t *testing.T) {
	fixture := newSupplyChainAgentScopeFixture(t)
	binding, err := fixture.configRepo.UpsertBinding(fixture.ctx, fixture.adminID, model.SupplyChainAccountBinding{
		TenantID: 7, ChannelAccountID: "31", AgentID: fixture.agentOneID,
	}, false, 0, "create disabled binding")
	if err != nil {
		t.Fatal(err)
	}
	if binding.AccountGroupID != repository.SupplyChainAgentAutoGroupID(7, fixture.agentOneID) || binding.AccountGroupVersion != 1 {
		t.Fatalf("new binding must target agent group: %+v", binding)
	}
	enabled, err := fixture.configRepo.UpsertBinding(fixture.ctx, fixture.adminID, model.SupplyChainAccountBinding{
		TenantID: 7, ChannelAccountID: "31", AgentID: fixture.agentOneID,
	}, true, binding.Version, "enable binding")
	if err != nil {
		t.Fatal(err)
	}
	initial := fixture.grant("scope-upsert", fixture.agentOneID, []string{"33"}, []string{"31", "33"})
	disabled, err := fixture.configRepo.UpsertBinding(fixture.ctx, fixture.adminID, model.SupplyChainAccountBinding{
		TenantID: 7, ChannelAccountID: "31", AgentID: fixture.agentOneID,
	}, false, enabled.Version, "disable binding")
	if err != nil {
		t.Fatal(err)
	}
	if disabled.Enabled || disabled.Version != enabled.Version+1 {
		t.Fatalf("disable binding mismatch: %+v", disabled)
	}
	scopes := fixture.activeScopes(fixture.agentOneID)
	if len(scopes) != 1 || scopes[0].ID == initial.ID || scopes[0].ExplicitAccountIDsJSON != `["33"]` ||
		!sameAgentScopeAccounts(decodeAgentScopeAccounts(t, scopes[0].AccountIDsJSON), "33") {
		t.Fatalf("upsert disable must rotate scope keeping explicit accounts: %+v", scopes)
	}
	var revokedInitial model.SupplyChainMatchScopeAuthorization
	if err := fixture.db.WithContext(fixture.ctx).Where("tenant_id = ? AND id = ?", 7, initial.ID).First(&revokedInitial).Error; err != nil {
		t.Fatal(err)
	}
	if revokedInitial.Status != model.SupplyChainStatusRevoked || revokedInitial.Version != 2 {
		t.Fatalf("initial scope must be revoked: %+v", revokedInitial)
	}
}
