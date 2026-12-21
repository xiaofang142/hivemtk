package migrations

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"hivemtk-user/internal/migration"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
)

func TestSupplyChainPerAgentScopeMigrationSplitsScopesAndMovesBindings(t *testing.T) {
	database := testutil.NewTestDB(t,
		&model.SystemUser{},
		&model.ChannelAccount{},
		&model.SupplyChainAgent{},
		&model.SupplyChainAccountBinding{},
		&model.SupplyChainAccountNotificationGroup{},
		&model.SupplyChainAccountGroupAssignment{},
		&model.SupplyChainMatchScopeAuthorization{},
		&model.SupplyChainMatchScopeAuditEvent{},
	)
	t.Cleanup(func() {
		_ = database.WithContext(tenant.WithSystemScope(context.Background())).Exec("TRUNCATE TABLE supply_chain_match_scope_audit_events, supply_chain_match_scope_authorizations, supply_chain_account_group_assignments, supply_chain_account_notification_groups, supply_chain_account_bindings, supply_chain_agents, channel_accounts, system_users RESTART IDENTITY CASCADE").Error
	})
	ctx := tenant.WithSystemScope(context.Background())
	now := time.Now().UTC()
	expires := now.Add(24 * time.Hour)
	effective := now.Add(-time.Hour)
	mustCreate := func(value any) {
		t.Helper()
		if err := database.WithContext(ctx).Create(value).Error; err != nil {
			t.Fatalf("create fixture %T: %v", value, err)
		}
	}
	for _, account := range []model.ChannelAccount{
		{ID: 101, TenantID: 18, ChannelID: 1, Name: "a101", Type: "dm", Status: 1, IdentifyCode: "per-agent-101", DataScope: "{}", OwnerUserIDs: model.JSONStrings{}},
		{ID: 102, TenantID: 18, ChannelID: 1, Name: "a102", Type: "dm", Status: 1, IdentifyCode: "per-agent-102", DataScope: "{}", OwnerUserIDs: model.JSONStrings{}},
		{ID: 103, TenantID: 18, ChannelID: 1, Name: "a103", Type: "dm", Status: 1, IdentifyCode: "per-agent-103", DataScope: "{}", OwnerUserIDs: model.JSONStrings{}},
		{ID: 104, TenantID: 18, ChannelID: 1, Name: "a104", Type: "dm", Status: 1, IdentifyCode: "per-agent-104", DataScope: "{}", OwnerUserIDs: model.JSONStrings{}},
		{ID: 105, TenantID: 18, ChannelID: 1, Name: "a105", Type: "dm", Status: 1, IdentifyCode: "per-agent-105", DataScope: "{}", OwnerUserIDs: model.JSONStrings{}},
	} {
		account := account
		mustCreate(&account)
	}
	for _, agent := range []model.SupplyChainAgent{
		{ID: 1, TenantID: 18, Name: "agent-1", Status: model.SupplyChainStatusActive, Version: 1},
		{ID: 2, TenantID: 18, Name: "agent-2", Status: model.SupplyChainStatusActive, Version: 1},
	} {
		agent := agent
		mustCreate(&agent)
	}
	mustCreate(&model.SupplyChainAccountNotificationGroup{TenantID: 18, GroupID: "auto-tenant-18", Version: 1, CreatedBy: 0})
	legacyScope := model.SupplyChainMatchScopeAuthorization{
		ID: "legacy-scope-18", TenantID: 18, AgentID: 0, GrantedByUserID: 0, GrantedToGroupID: "auto-tenant-18",
		GroupVersion: 1, ExplicitAccountIDsJSON: "[]", AccountIDsJSON: `["101","103","102","104","105"]`,
		Version: 1, Status: model.SupplyChainStatusActive, EffectiveAt: &effective, ExpiresAt: &expires,
	}
	mustCreate(&legacyScope)
	for _, binding := range []model.SupplyChainAccountBinding{
		{TenantID: 18, ChannelAccountID: "101", AgentID: 1, AccountGroupID: "auto-tenant-18", AccountGroupVersion: 1, Enabled: true, Version: 5},
		{TenantID: 18, ChannelAccountID: "102", AgentID: 1, AccountGroupID: "auto-tenant-18", AccountGroupVersion: 1, Enabled: true, Version: 1},
		{TenantID: 18, ChannelAccountID: "103", AgentID: 2, AccountGroupID: "auto-tenant-18", AccountGroupVersion: 1, Enabled: true, Version: 2},
		{TenantID: 18, ChannelAccountID: "104", AgentID: 2, AccountGroupID: "auto-tenant-18", AccountGroupVersion: 1, Enabled: false, Version: 3},
		{TenantID: 18, ChannelAccountID: "105", AgentID: 99, AccountGroupID: "auto-tenant-18", AccountGroupVersion: 1, Enabled: true, Version: 4},
	} {
		binding := binding
		mustCreate(&binding)
	}
	migration := NewSupplyChainPerAgentScopeMigration(database)
	for attempt := 1; attempt <= 2; attempt++ {
		if err := migration.Up(ctx); err != nil {
			t.Fatalf("migration Up attempt %d: %v", attempt, err)
		}
	}
	var oldScope model.SupplyChainMatchScopeAuthorization
	if err := database.WithContext(ctx).Where("tenant_id = ? AND id = ?", 18, "legacy-scope-18").First(&oldScope).Error; err != nil {
		t.Fatal(err)
	}
	var oldAccounts, originalAccounts []string
	if err := json.Unmarshal([]byte(oldScope.AccountIDsJSON), &oldAccounts); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(legacyScope.AccountIDsJSON), &originalAccounts); err != nil {
		t.Fatal(err)
	}
	if oldScope.AgentID != 0 || oldScope.Status != model.SupplyChainStatusActive || oldScope.Version != 1 ||
		oldScope.GrantedToGroupID != "auto-tenant-18" || len(oldAccounts) != len(originalAccounts) || len(oldAccounts) != 5 {
		t.Fatalf("legacy scope must remain unchanged and readable: %+v accounts=%v", oldScope, oldAccounts)
	}
	group1 := model.SupplyChainAccountNotificationGroup{}
	if err := database.WithContext(ctx).Where("tenant_id = ? AND group_id = ?", 18, "auto-tenant-18-agent-1").First(&group1).Error; err != nil {
		t.Fatal(err)
	}
	if group1.Version != 1 {
		t.Fatalf("agent 1 group version must be 1: %+v", group1)
	}
	var bindings []model.SupplyChainAccountBinding
	if err := database.WithContext(ctx).Where("tenant_id = ?", 18).Order("channel_account_id ASC").Find(&bindings).Error; err != nil {
		t.Fatal(err)
	}
	if len(bindings) != 5 {
		t.Fatalf("expected 5 bindings, got %d", len(bindings))
	}
	expectedGroup := map[string]string{
		"101": "auto-tenant-18-agent-1",
		"102": "auto-tenant-18-agent-1",
		"103": "auto-tenant-18-agent-2",
		"104": "auto-tenant-18-agent-2",
		"105": "auto-tenant-18",
	}
	expectedVersion := map[string]uint{"101": 5, "102": 1, "103": 2, "104": 3, "105": 4}
	for _, binding := range bindings {
		if binding.AccountGroupID != expectedGroup[binding.ChannelAccountID] || binding.AccountGroupVersion != 1 ||
			binding.Version != expectedVersion[binding.ChannelAccountID] {
			t.Fatalf("binding migration mismatch: %+v", binding)
		}
	}
	var assignments []model.SupplyChainAccountGroupAssignment
	if err := database.WithContext(ctx).Where("tenant_id = ?", 18).Order("channel_account_id ASC").Find(&assignments).Error; err != nil {
		t.Fatal(err)
	}
	if len(assignments) != 3 {
		t.Fatalf("expected assignments for enabled migrated bindings only, got %+v", assignments)
	}
	for _, assignment := range assignments {
		if assignment.GroupVersion != 1 || assignment.GroupID != expectedGroup[assignment.ChannelAccountID] {
			t.Fatalf("assignment mismatch: %+v", assignment)
		}
	}
	var scopes []model.SupplyChainMatchScopeAuthorization
	if err := database.WithContext(ctx).Where("tenant_id = ? AND agent_id > 0 AND status = ?", 18, model.SupplyChainStatusActive).Order("agent_id ASC").Find(&scopes).Error; err != nil {
		t.Fatal(err)
	}
	if len(scopes) != 2 {
		t.Fatalf("expected one active scope per agent, got %+v", scopes)
	}
	scopeByAgent := map[uint64]model.SupplyChainMatchScopeAuthorization{}
	for _, scope := range scopes {
		scopeByAgent[scope.AgentID] = scope
	}
	for agentID, wantGroup := range map[uint64]string{1: "auto-tenant-18-agent-1", 2: "auto-tenant-18-agent-2"} {
		scope, exists := scopeByAgent[agentID]
		if !exists {
			t.Fatalf("missing active scope for agent %d", agentID)
		}
		if scope.GrantedToGroupID != wantGroup || scope.GroupVersion != 1 || scope.Version != 1 ||
			scope.ExplicitAccountIDsJSON != "[]" || scope.Status != model.SupplyChainStatusActive ||
			scope.ExpiresAt == nil || !scope.ExpiresAt.Equal(expires) || scope.EffectiveAt == nil || !scope.EffectiveAt.Equal(effective) {
			t.Fatalf("agent scope fields mismatch: %+v", scope)
		}
	}
	assertScopeAccounts := func(scope model.SupplyChainMatchScopeAuthorization, expected []string) {
		t.Helper()
		var got []string
		if err := json.Unmarshal([]byte(scope.AccountIDsJSON), &got); err != nil {
			t.Fatal(err)
		}
		if len(got) != len(expected) {
			t.Fatalf("scope accounts mismatch: got=%v want=%v", got, expected)
		}
		for index := range expected {
			if got[index] != expected[index] {
				t.Fatalf("scope accounts mismatch: got=%v want=%v", got, expected)
			}
		}
	}
	assertScopeAccounts(scopeByAgent[1], []string{"101", "102"})
	assertScopeAccounts(scopeByAgent[2], []string{"103"})
	var auditCount int64
	if err := database.WithContext(ctx).Model(&model.SupplyChainMatchScopeAuditEvent{}).
		Where("tenant_id = ? AND action = ? AND reason = ? AND agent_id > 0", 18, "grant", "migrated_from_legacy_scope").
		Count(&auditCount).Error; err != nil {
		t.Fatal(err)
	}
	if auditCount != 2 {
		t.Fatalf("expected two migration audits after repeated runs, got %d", auditCount)
	}
}

func TestSupplyChainPerAgentScopeMigrationFailSafeSkipsMissingData(t *testing.T) {
	database := testutil.NewTestDB(t,
		&model.SystemUser{},
		&model.ChannelAccount{},
		&model.SupplyChainAgent{},
		&model.SupplyChainAccountBinding{},
		&model.SupplyChainAccountNotificationGroup{},
		&model.SupplyChainAccountGroupAssignment{},
		&model.SupplyChainMatchScopeAuthorization{},
		&model.SupplyChainMatchScopeAuditEvent{},
	)
	t.Cleanup(func() {
		_ = database.WithContext(tenant.WithSystemScope(context.Background())).Exec("TRUNCATE TABLE supply_chain_match_scope_audit_events, supply_chain_match_scope_authorizations, supply_chain_account_group_assignments, supply_chain_account_notification_groups, supply_chain_account_bindings, supply_chain_agents, channel_accounts, system_users RESTART IDENTITY CASCADE").Error
	})
	ctx := tenant.WithSystemScope(context.Background())
	now := time.Now().UTC()
	mustCreate := func(value any) {
		t.Helper()
		if err := database.WithContext(ctx).Create(value).Error; err != nil {
			t.Fatalf("create fixture %T: %v", value, err)
		}
	}
	mustCreate(&model.SupplyChainAgent{ID: 5, TenantID: 19, Name: "agent-5", Status: model.SupplyChainStatusActive, Version: 1})
	mustCreate(&model.ChannelAccount{ID: 201, TenantID: 19, ChannelID: 1, Name: "a201", Type: "dm", Status: 1, IdentifyCode: "per-agent-201", DataScope: "{}", OwnerUserIDs: model.JSONStrings{}})
	mustCreate(&model.SupplyChainAccountBinding{TenantID: 19, ChannelAccountID: "201", AgentID: 5, AccountGroupID: "auto-tenant-19", AccountGroupVersion: 1, Enabled: true, Version: 2})
	mustCreate(&model.SupplyChainMatchScopeAuthorization{ID: "legacy-20", TenantID: 20, AgentID: 0, GrantedByUserID: 0, GrantedToGroupID: "auto-tenant-20", GroupVersion: 1, ExplicitAccountIDsJSON: "[]", AccountIDsJSON: `["301"]`, Version: 1, Status: model.SupplyChainStatusActive, EffectiveAt: &now})
	mustCreate(&model.SupplyChainAgent{ID: 6, TenantID: 21, Name: "agent-6", Status: model.SupplyChainStatusActive, Version: 1})
	mustCreate(&model.ChannelAccount{ID: 401, TenantID: 21, ChannelID: 1, Name: "a401", Type: "dm", Status: 0, IdentifyCode: "per-agent-401", DataScope: "{}", OwnerUserIDs: model.JSONStrings{}})
	mustCreate(&model.SupplyChainAccountBinding{TenantID: 21, ChannelAccountID: "401", AgentID: 6, AccountGroupID: "auto-tenant-21", AccountGroupVersion: 1, Enabled: true, Version: 1})
	mustCreate(&model.SupplyChainMatchScopeAuthorization{ID: "legacy-21", TenantID: 21, AgentID: 0, GrantedByUserID: 0, GrantedToGroupID: "auto-tenant-21", GroupVersion: 1, ExplicitAccountIDsJSON: "[]", AccountIDsJSON: `["401"]`, Version: 1, Status: model.SupplyChainStatusActive, EffectiveAt: &now})
	if err := NewSupplyChainPerAgentScopeMigration(database).Up(ctx); err != nil {
		t.Fatalf("migration fail-safe skipped cases must succeed: %v", err)
	}
	var scopeCount int64
	if err := database.WithContext(ctx).Model(&model.SupplyChainMatchScopeAuthorization{}).
		Where("tenant_id IN ? AND agent_id > 0", []uint{19, 20, 21}).Count(&scopeCount).Error; err != nil {
		t.Fatal(err)
	}
	if scopeCount != 0 {
		t.Fatalf("tenants without complete data must not get split scopes, got %d", scopeCount)
	}
	var auditCount int64
	if err := database.WithContext(ctx).Model(&model.SupplyChainMatchScopeAuditEvent{}).
		Where("tenant_id IN ? AND reason = ?", []uint{19, 20, 21}, "migrated_from_legacy_scope").Count(&auditCount).Error; err != nil {
		t.Fatal(err)
	}
	if auditCount != 0 {
		t.Fatalf("skipped tenants must not get migration audits, got %d", auditCount)
	}
	var moved model.SupplyChainAccountBinding
	if err := database.WithContext(ctx).Where("tenant_id = ? AND channel_account_id = ?", 19, "201").First(&moved).Error; err != nil {
		t.Fatal(err)
	}
	if moved.AccountGroupID != "auto-tenant-19-agent-5" || moved.AccountGroupVersion != 1 || moved.Version != 2 {
		t.Fatalf("binding must move to agent group even without legacy scope: %+v", moved)
	}
}

func TestSupplyChainPerAgentScopeMigrationRegisteredAndMeta(t *testing.T) {
	registry := migration.NewMigrationRegistry()
	RegisterMigrations(registry, nil)
	registered, ok := registry.Get("v3.190.0")
	if !ok {
		t.Fatal("v3.190.0 is not registered")
	}
	if _, ok := registered.(*SupplyChainPerAgentScopeMigration); !ok {
		t.Fatalf("v3.190.0 has unexpected type %T", registered)
	}
	m := NewSupplyChainPerAgentScopeMigration(nil)
	if m.Version() != "v3.190.0" || m.Name() == "" || m.Description() == "" {
		t.Fatalf("migration metadata invalid")
	}
	if err := m.Up(context.Background()); err == nil {
		t.Fatal("nil db must be rejected")
	}
	if err := m.Down(context.Background()); err != nil {
		t.Fatalf("down must be a no-op: %v", err)
	}
}
