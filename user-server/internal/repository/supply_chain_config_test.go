package repository_test

import (
	"context"
	"encoding/json"
	"errors"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/repository"

	"gorm.io/gorm"
)

func supplyChainConfigTestDatabase(t *testing.T) (*gorm.DB, context.Context) {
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
		&model.SupplyChainAccountGroupAudit{},
		&model.SupplyChainConfigAudit{},
		&model.SupplyChainMatchScopeAuthorization{},
		&model.SupplyChainNotificationTemplateState{},
		&model.SupplyChainNotificationTemplateRevision{},
	).WithContext(ctx)
	return database, ctx
}

func createSupplyChainConfigUsers(t *testing.T, database *gorm.DB) (model.SystemUser, model.SystemUser, model.SystemUser) {
	t.Helper()
	admin := model.SystemUser{TenantID: 7, Username: "supply-chain-config-admin", Password: "test-password", Role: model.SystemUserRoleAdmin, Status: 1, Enabled: true, WeComUserID: "synthetic-wecom-admin"}
	staff := model.SystemUser{TenantID: 7, Username: "supply-chain-config-staff", Password: "test-password", Role: model.SystemUserRoleUser, Status: 1, Enabled: true, WeComUserID: "synthetic-wecom-staff"}
	foreignAdmin := model.SystemUser{TenantID: 8, Username: "supply-chain-config-foreign-admin", Password: "test-password", Role: model.SystemUserRoleAdmin, Status: 1, Enabled: true, WeComUserID: "synthetic-wecom-foreign"}
	for _, user := range []*model.SystemUser{&admin, &staff, &foreignAdmin} {
		if err := database.Create(user).Error; err != nil {
			t.Fatal(err)
		}
	}
	return admin, staff, foreignAdmin
}

func TestSupplyChainConfigRepository_AgentLifecycleRequiresCurrentTenantAdminAndAudits(t *testing.T) {
	database, ctx := supplyChainConfigTestDatabase(t)
	admin, staff, foreignAdmin := createSupplyChainConfigUsers(t, database)
	configRepository := repository.NewSupplyChainConfigRepositoryWithDB(database)

	if _, err := configRepository.CreateAgent(ctx, staff.ID, model.SupplyChainAgent{TenantID: 7, Name: "合成智能体"}, "staff attempt"); !errors.Is(err, repository.ErrSupplyChainConfigAdminForbidden) {
		t.Fatalf("non-admin create must be forbidden, got %v", err)
	}
	if _, err := configRepository.CreateAgent(ctx, foreignAdmin.ID, model.SupplyChainAgent{TenantID: 7, Name: "合成智能体"}, "cross-tenant attempt"); !errors.Is(err, repository.ErrSupplyChainConfigAdminForbidden) {
		t.Fatalf("cross-tenant administrator must be forbidden, got %v", err)
	}
	var agentCount int64
	if err := database.Model(&model.SupplyChainAgent{}).Count(&agentCount).Error; err != nil {
		t.Fatal(err)
	}
	if agentCount != 0 {
		t.Fatalf("forbidden requests must create no agent, got %d", agentCount)
	}
	created, err := configRepository.CreateAgent(ctx, admin.ID, model.SupplyChainAgent{TenantID: 7, Name: "  合成智能体  ", Status: model.SupplyChainStatusActive, Version: 99}, "initial create")
	if err != nil {
		t.Fatal(err)
	}
	if created.Name != "合成智能体" || created.Status != model.SupplyChainStatusDisabled || created.Version != 1 || created.CreatedBy != admin.ID {
		t.Fatalf("new agent must default disabled version 1 with authenticated creator, got %+v", created)
	}
	if _, err := configRepository.CreateAgent(ctx, admin.ID, model.SupplyChainAgent{TenantID: 7, Name: "合成智能体"}, "duplicate"); !errors.Is(err, repository.ErrSupplyChainConfigVersionConflict) {
		t.Fatalf("duplicate tenant agent name must conflict, got %v", err)
	}
	if _, err := configRepository.UpdateAgent(ctx, admin.ID, model.SupplyChainAgent{ID: created.ID, TenantID: 7, Name: "合成智能体", Status: model.SupplyChainStatusActive}, 9, "stale update"); !errors.Is(err, repository.ErrSupplyChainConfigVersionConflict) {
		t.Fatalf("stale version must conflict, got %v", err)
	}
	updated, err := configRepository.UpdateAgent(ctx, admin.ID, model.SupplyChainAgent{ID: created.ID, TenantID: 7, Name: "合成智能体", Status: model.SupplyChainStatusActive}, 1, "activate")
	if err != nil {
		t.Fatal(err)
	}
	if updated.Status != model.SupplyChainStatusActive || updated.Version != 2 {
		t.Fatalf("update must activate and advance version, got %+v", updated)
	}
	var audits []model.SupplyChainConfigAudit
	if err := database.Order("id ASC").Find(&audits).Error; err != nil {
		t.Fatal(err)
	}
	acceptedAudits := make([]model.SupplyChainConfigAudit, 0, len(audits))
	for _, audit := range audits {
		if audit.Action == "create_agent" || audit.Action == "update_agent" {
			if strings.TrimSpace(audit.Reason) == "forbidden" {
				continue
			}
			acceptedAudits = append(acceptedAudits, audit)
		}
	}
	if len(acceptedAudits) != 2 || acceptedAudits[0].Action != "create_agent" || acceptedAudits[0].OldVersion != 0 || acceptedAudits[0].NewVersion != 1 || acceptedAudits[0].ActorUserID != admin.ID || acceptedAudits[0].Reason != "initial create" || acceptedAudits[1].Action != "update_agent" || acceptedAudits[1].OldVersion != 1 || acceptedAudits[1].NewVersion != 2 {
		t.Fatalf("config audit chain is incorrect: %+v", acceptedAudits)
	}
}

func TestSupplyChainConfigRepository_BindingRequiresActiveAgentAndCurrentGroup(t *testing.T) {
	database, ctx := supplyChainConfigTestDatabase(t)
	admin, _, _ := createSupplyChainConfigUsers(t, database)
	configRepository := repository.NewSupplyChainConfigRepositoryWithDB(database)

	channel := model.Channel{TenantID: 7, Name: "合成渠道", Code: "wecom", Enabled: true}
	if err := database.Create(&channel).Error; err != nil {
		t.Fatal(err)
	}
	account := model.ChannelAccount{TenantID: 7, ChannelID: channel.ID, Name: "合成账号", Type: "dm", Status: 1, DataScope: "{}", OwnerUserIDs: model.JSONStrings{}, IdentifyCode: "synthetic-config-account-7"}
	if err := database.Create(&account).Error; err != nil {
		t.Fatal(err)
	}
	accountID := strconv.FormatUint(uint64(account.ID), 10)
	agent, err := configRepository.CreateAgent(ctx, admin.ID, model.SupplyChainAgent{TenantID: 7, Name: "绑定智能体"}, "create agent")
	if err != nil {
		t.Fatal(err)
	}
	agentGroupID := repository.SupplyChainAgentAutoGroupID(7, agent.ID)
	binding, err := configRepository.UpsertBinding(ctx, admin.ID, model.SupplyChainAccountBinding{TenantID: 7, ChannelAccountID: accountID, AgentID: agent.ID}, false, 0, "create binding")
	if err != nil {
		t.Fatal(err)
	}
	if binding.Enabled || binding.Version != 1 || binding.AccountGroupID != agentGroupID || binding.AccountGroupVersion != 1 {
		t.Fatalf("new binding must default disabled with agent group, got %+v", binding)
	}
	if _, err := configRepository.UpsertBinding(ctx, admin.ID, model.SupplyChainAccountBinding{TenantID: 7, ChannelAccountID: accountID, AgentID: agent.ID}, true, 1, "enable disabled agent"); !errors.Is(err, repository.ErrSupplyChainConfigInvalid) {
		t.Fatalf("enabling disabled agent must fail validation, got %v", err)
	}
	agent, err = configRepository.UpdateAgent(ctx, admin.ID, model.SupplyChainAgent{ID: agent.ID, TenantID: 7, Name: "绑定智能体", Status: model.SupplyChainStatusActive}, 1, "activate agent")
	if err != nil {
		t.Fatal(err)
	}
	enabled, err := configRepository.UpsertBinding(ctx, admin.ID, model.SupplyChainAccountBinding{TenantID: 7, ChannelAccountID: accountID, AgentID: agent.ID}, true, 1, "enable binding")
	if err != nil {
		t.Fatalf("enabling binding with auto agent group must succeed: %v", err)
	}
	if !enabled.Enabled || enabled.Version != 2 || enabled.AccountGroupID != agentGroupID || enabled.AccountGroupVersion != 1 {
		t.Fatalf("enabled binding state is incorrect: %+v", enabled)
	}
	var assignment model.SupplyChainAccountGroupAssignment
	if err := database.Where("tenant_id = ? AND channel_account_id = ?", 7, accountID).First(&assignment).Error; err != nil {
		t.Fatalf("agent group assignment missing: %v", err)
	}
	if assignment.GroupID != agentGroupID || assignment.GroupVersion != 1 {
		t.Fatalf("agent group assignment mismatch: %+v", assignment)
	}
	if _, err := configRepository.UpsertBinding(ctx, admin.ID, model.SupplyChainAccountBinding{TenantID: 7, ChannelAccountID: accountID, AgentID: agent.ID}, false, 1, "stale disable"); !errors.Is(err, repository.ErrSupplyChainConfigVersionConflict) {
		t.Fatalf("stale binding update must conflict, got %v", err)
	}
	disabled, err := configRepository.UpsertBinding(ctx, admin.ID, model.SupplyChainAccountBinding{TenantID: 7, ChannelAccountID: accountID, AgentID: agent.ID}, false, enabled.Version, "disable binding")
	if err != nil {
		t.Fatal(err)
	}
	if disabled.Enabled || disabled.Version != 3 {
		t.Fatalf("disable must advance version and clear enabled, got %+v", disabled)
	}
	if _, err := configRepository.UpsertBinding(ctx, admin.ID, model.SupplyChainAccountBinding{TenantID: 7, ChannelAccountID: "not-a-number", AgentID: agent.ID}, false, 0, "invalid account"); !errors.Is(err, repository.ErrSupplyChainConfigNotFound) {
		t.Fatalf("non-numeric channel account id must be rejected, got %v", err)
	}
	var audits []model.SupplyChainConfigAudit
	if err := database.Where("entity_type = ? AND entity_id = ?", "binding", accountID).Order("id ASC").Find(&audits).Error; err != nil {
		t.Fatal(err)
	}
	if len(audits) != 3 || audits[0].Action != "create_binding" || audits[1].Action != "update_binding" || audits[2].Action != "update_binding" || audits[0].NewVersion != 1 || audits[1].NewVersion != 2 || audits[2].NewVersion != 3 {
		t.Fatalf("binding audit sequence is incorrect: %+v", audits)
	}
}

func TestSupplyChainConfigRepository_RejectsDisabledChannelAccountBinding(t *testing.T) {
	database, ctx := supplyChainConfigTestDatabase(t)
	admin, _, _ := createSupplyChainConfigUsers(t, database)
	configRepository := repository.NewSupplyChainConfigRepositoryWithDB(database)
	channel := model.Channel{TenantID: 7, Name: "合成禁用渠道", Code: "wecom", Enabled: true}
	if err := database.Create(&channel).Error; err != nil {
		t.Fatal(err)
	}
	account := model.ChannelAccount{TenantID: 7, ChannelID: channel.ID, Name: "禁用账号", Type: "dm", Status: 0, DataScope: "{}", OwnerUserIDs: model.JSONStrings{}, IdentifyCode: "synthetic-disabled-config-account"}
	if err := database.Create(&account).Error; err != nil {
		t.Fatal(err)
	}
	agent, err := configRepository.CreateAgent(ctx, admin.ID, model.SupplyChainAgent{TenantID: 7, Name: "禁用账号绑定智能体"}, "create agent")
	if err != nil {
		t.Fatal(err)
	}
	accountID := strconv.FormatUint(uint64(account.ID), 10)
	if _, err := configRepository.UpsertBinding(ctx, admin.ID, model.SupplyChainAccountBinding{TenantID: 7, ChannelAccountID: accountID, AgentID: agent.ID}, false, 0, "disabled account binding"); !errors.Is(err, repository.ErrSupplyChainConfigInvalid) {
		t.Fatalf("disabled channel account must reject binding, got %v", err)
	}
	var bindings int64
	if err := database.Model(&model.SupplyChainAccountBinding{}).Where("tenant_id = ?", 7).Count(&bindings).Error; err != nil {
		t.Fatal(err)
	}
	if bindings != 0 {
		t.Fatalf("disabled account must not persist binding, got %d", bindings)
	}
}

func TestSupplyChainConfigRepository_ListBindingsReturnsAccountMetadataAndTenantIsolation(t *testing.T) {
	database, ctx := supplyChainConfigTestDatabase(t)
	configRepository := repository.NewSupplyChainConfigRepositoryWithDB(database)
	channel := model.Channel{TenantID: 7, Name: "绑定渠道", Code: "wecom", Enabled: true}
	foreignChannel := model.Channel{TenantID: 8, Name: "外租户渠道", Code: "qq", Enabled: true}
	for _, row := range []*model.Channel{&channel, &foreignChannel} {
		if err := database.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	enabledAccount := model.ChannelAccount{TenantID: 7, ChannelID: channel.ID, Name: "启用账号", Type: "dm", Status: 1, DataScope: "{}", OwnerUserIDs: model.JSONStrings{}, IdentifyCode: "joined-binding-enabled"}
	disabledAccount := model.ChannelAccount{TenantID: 7, ChannelID: channel.ID, Name: "停用账号", Type: "dm", Status: 0, DataScope: "{}", OwnerUserIDs: model.JSONStrings{}, IdentifyCode: "joined-binding-disabled"}
	foreignAccount := model.ChannelAccount{TenantID: 8, ChannelID: foreignChannel.ID, Name: "外租户账号", Type: "dm", Status: 1, DataScope: "{}", OwnerUserIDs: model.JSONStrings{}, IdentifyCode: "joined-binding-foreign"}
	for _, row := range []*model.ChannelAccount{&enabledAccount, &disabledAccount, &foreignAccount} {
		if err := database.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	enabledAccountID := strconv.FormatUint(uint64(enabledAccount.ID), 10)
	disabledAccountID := strconv.FormatUint(uint64(disabledAccount.ID), 10)
	orphanAccountID := "999999"
	foreignAccountID := strconv.FormatUint(uint64(foreignAccount.ID), 10)
	seeded := []model.SupplyChainAccountBinding{
		{TenantID: 7, ChannelAccountID: enabledAccountID, AgentID: 11, AccountGroupID: "group-enabled", AccountGroupVersion: 2, Enabled: true, Version: 3},
		{TenantID: 7, ChannelAccountID: disabledAccountID, AgentID: 12, AccountGroupID: "group-disabled", AccountGroupVersion: 1, Enabled: false, Version: 2},
		{TenantID: 7, ChannelAccountID: orphanAccountID, AgentID: 13, AccountGroupID: "group-orphan", AccountGroupVersion: 1, Enabled: false, Version: 1},
		{TenantID: 8, ChannelAccountID: foreignAccountID, AgentID: 21, AccountGroupID: "group-foreign", AccountGroupVersion: 1, Enabled: true, Version: 1},
	}
	for index := range seeded {
		if err := database.Create(&seeded[index]).Error; err != nil {
			t.Fatal(err)
		}
	}
	previousTenantMode := tenant.CurrentMode()
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() { tenant.SetMode(previousTenantMode) })
	if _, err := configRepository.ListBindings(tenant.WithTenantID(context.Background(), 8), 7); !errors.Is(err, repository.ErrSupplyChainConfigUnavailable) {
		t.Fatalf("cross-tenant list must fail closed, got %v", err)
	}
	bindings, err := configRepository.ListBindings(ctx, 7)
	if err != nil {
		t.Fatal(err)
	}
	expectedOrder := []string{enabledAccountID, disabledAccountID, orphanAccountID}
	sort.Strings(expectedOrder)
	if len(bindings) != len(expectedOrder) {
		t.Fatalf("expected %d tenant bindings, got %+v", len(expectedOrder), bindings)
	}
	byAccountID := make(map[string]model.SupplyChainAccountBinding, len(bindings))
	for index, binding := range bindings {
		if binding.ChannelAccountID != expectedOrder[index] {
			t.Fatalf("bindings must stay ordered by channel_account_id, got %+v expected %v", bindings, expectedOrder)
		}
		if binding.TenantID != 7 {
			t.Fatalf("foreign tenant binding leaked: %+v", binding)
		}
		byAccountID[binding.ChannelAccountID] = binding
	}
	enabledBinding := byAccountID[enabledAccountID]
	if enabledBinding.AccountName != "启用账号" || enabledBinding.AccountStatus != 1 || enabledBinding.ChannelCode != "wecom" ||
		enabledBinding.AgentID != 11 || !enabledBinding.Enabled || enabledBinding.Version != 3 ||
		enabledBinding.AccountGroupID != "group-enabled" || enabledBinding.AccountGroupVersion != 2 {
		t.Fatalf("enabled binding metadata mismatch: %+v", enabledBinding)
	}
	disabledBinding := byAccountID[disabledAccountID]
	if disabledBinding.AccountName != "停用账号" || disabledBinding.AccountStatus != 0 || disabledBinding.ChannelCode != "wecom" ||
		disabledBinding.AgentID != 12 || disabledBinding.Enabled || disabledBinding.Version != 2 {
		t.Fatalf("disabled binding metadata mismatch: %+v", disabledBinding)
	}
	orphanBinding := byAccountID[orphanAccountID]
	if orphanBinding.AccountName != "" || orphanBinding.AccountStatus != 0 || orphanBinding.ChannelCode != "" || orphanBinding.AgentID != 13 {
		t.Fatalf("orphan binding must keep empty joined metadata: %+v", orphanBinding)
	}
}

func TestSupplyChainConfigRepository_DeleteAgentRequiresAdminVersionAndNoEnabledBinding(t *testing.T) {
	database, ctx := supplyChainConfigTestDatabase(t)
	admin, staff, foreignAdmin := createSupplyChainConfigUsers(t, database)
	configRepository := repository.NewSupplyChainConfigRepositoryWithDB(database)

	created, err := configRepository.CreateAgent(ctx, admin.ID, model.SupplyChainAgent{TenantID: 7, Name: "待删除智能体", SystemPrompt: "保留业务提示词"}, "initial create")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := configRepository.UpdateAgent(ctx, admin.ID, model.SupplyChainAgent{ID: created.ID, TenantID: 7, Name: "待删除智能体", Status: model.SupplyChainStatusActive, PreserveSystemPrompt: true}, 1, "activate"); err != nil {
		t.Fatal(err)
	}

	if err := configRepository.DeleteAgent(ctx, admin.ID, 7, uint(created.ID), 9, "stale delete"); !errors.Is(err, repository.ErrSupplyChainConfigVersionConflict) {
		t.Fatalf("stale version must conflict, got %v", err)
	}
	if err := configRepository.DeleteAgent(ctx, admin.ID, 7, uint(created.ID), 0, "missing version"); !errors.Is(err, repository.ErrSupplyChainConfigVersionConflict) {
		t.Fatalf("missing expected version must conflict, got %v", err)
	}
	if err := configRepository.DeleteAgent(ctx, admin.ID, 7, uint(created.ID)+9999, 2, "unknown agent"); !errors.Is(err, repository.ErrSupplyChainConfigNotFound) {
		t.Fatalf("unknown agent must be not found, got %v", err)
	}
	if err := configRepository.DeleteAgent(ctx, staff.ID, 7, uint(created.ID), 2, "staff delete"); !errors.Is(err, repository.ErrSupplyChainConfigAdminForbidden) {
		t.Fatalf("non-admin delete must be forbidden, got %v", err)
	}
	if err := configRepository.DeleteAgent(ctx, foreignAdmin.ID, 7, uint(created.ID), 2, "foreign admin delete"); !errors.Is(err, repository.ErrSupplyChainConfigAdminForbidden) {
		t.Fatalf("cross-tenant administrator must be forbidden, got %v", err)
	}
	if err := configRepository.DeleteAgent(ctx, admin.ID, 8, uint(created.ID), 2, "cross tenant"); !errors.Is(err, repository.ErrSupplyChainConfigUnavailable) {
		t.Fatalf("cross-tenant delete must fail closed, got %v", err)
	}
	var rejectedAudits []model.SupplyChainConfigAudit
	if err := database.Where("action = ? AND reason = ?", "delete_agent", "forbidden").Order("id ASC").Find(&rejectedAudits).Error; err != nil {
		t.Fatal(err)
	}
	if len(rejectedAudits) != 2 || rejectedAudits[0].ActorUserID != staff.ID || rejectedAudits[1].ActorUserID != foreignAdmin.ID || rejectedAudits[0].EntityType != "agent" || rejectedAudits[0].EntityID != strconv.FormatUint(uint64(created.ID), 10) {
		t.Fatalf("rejected delete attempts must be audited, got %+v", rejectedAudits)
	}

	binding := model.SupplyChainAccountBinding{TenantID: 7, ChannelAccountID: "77", AgentID: created.ID, AccountGroupID: "group-77", AccountGroupVersion: 1, Enabled: true, Version: 1}
	if err := database.Create(&binding).Error; err != nil {
		t.Fatal(err)
	}
	if err := configRepository.DeleteAgent(ctx, admin.ID, 7, uint(created.ID), 2, "binding still enabled"); !errors.Is(err, repository.ErrSupplyChainConfigInvalid) {
		t.Fatalf("enabled binding must block delete, got %v", err)
	}
	var unchangedAgent model.SupplyChainAgent
	if err := database.Where("tenant_id = ? AND id = ?", 7, created.ID).First(&unchangedAgent).Error; err != nil {
		t.Fatal(err)
	}
	var unchangedBinding model.SupplyChainAccountBinding
	if err := database.Where("tenant_id = ? AND id = ?", 7, binding.ID).First(&unchangedBinding).Error; err != nil {
		t.Fatal(err)
	}
	if unchangedAgent.Status != model.SupplyChainStatusActive || unchangedAgent.Version != 2 || !unchangedBinding.Enabled || unchangedBinding.Version != 1 || unchangedBinding.AgentID != created.ID {
		t.Fatalf("rejected delete must not mutate agent or binding, agent=%+v binding=%+v", unchangedAgent, unchangedBinding)
	}
	var versionsBeforeDelete int64
	if err := database.Model(&model.SupplyChainAgentRevision{}).Where("tenant_id = ? AND agent_id = ?", 7, created.ID).Count(&versionsBeforeDelete).Error; err != nil {
		t.Fatal(err)
	}
	if versionsBeforeDelete != 2 {
		t.Fatalf("rejected delete must not create revisions, got %d", versionsBeforeDelete)
	}
	if err := database.Model(&model.SupplyChainAccountBinding{}).Where("tenant_id = ? AND id = ?", 7, binding.ID).Update("enabled", false).Error; err != nil {
		t.Fatal(err)
	}

	if err := configRepository.DeleteAgent(ctx, admin.ID, 7, uint(created.ID), 2, "release delete"); err != nil {
		t.Fatal(err)
	}
	var deleted model.SupplyChainAgent
	if err := database.Where("tenant_id = ? AND id = ?", 7, created.ID).First(&deleted).Error; err != nil {
		t.Fatal(err)
	}
	if deleted.Status != model.SupplyChainStatusRevoked || deleted.Version != 3 || deleted.SystemPrompt != "保留业务提示词" {
		t.Fatalf("delete must revoke and advance version, got %+v", deleted)
	}
	var bindingRows []model.SupplyChainAccountBinding
	if err := database.Where("tenant_id = ?", 7).Find(&bindingRows).Error; err != nil {
		t.Fatal(err)
	}
	if len(bindingRows) != 1 || bindingRows[0].AgentID != created.ID || bindingRows[0].Enabled || bindingRows[0].Version != 1 || bindingRows[0].AccountGroupID != "group-77" {
		t.Fatalf("revoked agent binding must retain agent reference, enabled and version, got %+v", bindingRows)
	}
	var revisions []model.SupplyChainAgentRevision
	if err := database.Where("tenant_id = ? AND agent_id = ?", 7, created.ID).Order("version ASC").Find(&revisions).Error; err != nil {
		t.Fatal(err)
	}
	if len(revisions) != 3 || revisions[2].Version != 3 || revisions[2].Status != model.SupplyChainStatusRevoked || revisions[2].BusinessPrompt != "保留业务提示词" || revisions[2].Name != "待删除智能体" || revisions[2].CreatedBy != admin.ID {
		t.Fatalf("revocation must append a revoked revision preserving prompt, got %+v", revisions)
	}
	var audits []model.SupplyChainConfigAudit
	if err := database.Where("action = ? AND reason = ?", "delete_agent", "release delete").Find(&audits).Error; err != nil {
		t.Fatal(err)
	}
	if len(audits) != 1 || audits[0].ActorUserID != admin.ID || audits[0].OldVersion != 2 || audits[0].NewVersion != 3 {
		t.Fatalf("delete audit must be recorded once, got %+v", audits)
	}
	detail := map[string]any{}
	if err := json.Unmarshal([]byte(audits[0].DetailJSON), &detail); err != nil {
		t.Fatal(err)
	}
	if detail["name"] != "待删除智能体" || detail["previous_status"] != model.SupplyChainStatusActive || detail["new_status"] != model.SupplyChainStatusRevoked {
		t.Fatalf("delete audit detail is incorrect: %s", audits[0].DetailJSON)
	}
	if err := configRepository.DeleteAgent(ctx, admin.ID, 7, uint(created.ID), 3, "repeat delete"); !errors.Is(err, repository.ErrSupplyChainConfigNotFound) {
		t.Fatalf("already revoked agent must be not found, got %v", err)
	}
	if _, err := configRepository.UpdateAgent(ctx, admin.ID, model.SupplyChainAgent{ID: created.ID, TenantID: 7, Name: "待删除智能体", Status: model.SupplyChainStatusActive, PreserveSystemPrompt: true}, 3, "revive revoked"); !errors.Is(err, repository.ErrSupplyChainConfigNotFound) {
		t.Fatalf("revoked agent must not be revived by update, got %v", err)
	}
	var finalAgent model.SupplyChainAgent
	if err := database.Where("tenant_id = ? AND id = ?", 7, created.ID).First(&finalAgent).Error; err != nil {
		t.Fatal(err)
	}
	var finalRevisions int64
	if err := database.Model(&model.SupplyChainAgentRevision{}).Where("tenant_id = ? AND agent_id = ?", 7, created.ID).Count(&finalRevisions).Error; err != nil {
		t.Fatal(err)
	}
	var finalDeleteAudits int64
	if err := database.Model(&model.SupplyChainConfigAudit{}).Where("action = ? AND reason = ?", "delete_agent", "release delete").Count(&finalDeleteAudits).Error; err != nil {
		t.Fatal(err)
	}
	if finalAgent.Status != model.SupplyChainStatusRevoked || finalAgent.Version != 3 || finalRevisions != 3 || finalDeleteAudits != 1 {
		t.Fatalf("repeat delete and revive attempts must have no side effects, agent=%+v revisions=%d audits=%d", finalAgent, finalRevisions, finalDeleteAudits)
	}
}

func TestSupplyChainConfigRepository_RevokedAgentBindingRules(t *testing.T) {
	database, ctx := supplyChainConfigTestDatabase(t)
	admin, _, _ := createSupplyChainConfigUsers(t, database)
	configRepository := repository.NewSupplyChainConfigRepositoryWithDB(database)
	channel := model.Channel{TenantID: 7, Name: "撤销测试渠道", Code: "wecom", Enabled: true}
	if err := database.Create(&channel).Error; err != nil {
		t.Fatal(err)
	}
	accountIDs := make([]string, 0, 2)
	for index, name := range []string{"撤销账号甲", "撤销账号乙"} {
		account := model.ChannelAccount{TenantID: 7, ChannelID: channel.ID, Name: name, Type: "dm", Status: 1, DataScope: "{}", OwnerUserIDs: model.JSONStrings{}, IdentifyCode: "revoked-binding-account-" + strconv.Itoa(index)}
		if err := database.Create(&account).Error; err != nil {
			t.Fatal(err)
		}
		accountIDs = append(accountIDs, strconv.FormatUint(uint64(account.ID), 10))
	}
	agent, err := configRepository.CreateAgent(ctx, admin.ID, model.SupplyChainAgent{TenantID: 7, Name: "撤销绑定智能体", SystemPrompt: "撤销测试提示词"}, "create agent")
	if err != nil {
		t.Fatal(err)
	}
	agent, err = configRepository.UpdateAgent(ctx, admin.ID, model.SupplyChainAgent{ID: agent.ID, TenantID: 7, Name: "撤销绑定智能体", Status: model.SupplyChainStatusActive, PreserveSystemPrompt: true}, agent.Version, "activate agent")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := configRepository.UpsertBinding(ctx, admin.ID, model.SupplyChainAccountBinding{TenantID: 7, ChannelAccountID: accountIDs[0], AgentID: agent.ID}, false, 0, "create disabled binding"); err != nil {
		t.Fatal(err)
	}
	if err := configRepository.DeleteAgent(ctx, admin.ID, 7, uint(agent.ID), agent.Version, "revoke with disabled binding"); err != nil {
		t.Fatal(err)
	}
	revokedUpsert, err := configRepository.UpsertBinding(ctx, admin.ID, model.SupplyChainAccountBinding{TenantID: 7, ChannelAccountID: accountIDs[0], AgentID: agent.ID}, false, 1, "keep revoked binding disabled")
	if err != nil {
		t.Fatal(err)
	}
	if revokedUpsert.AgentID != agent.ID || revokedUpsert.Enabled || revokedUpsert.Version != 2 {
		t.Fatalf("revoked agent binding must remain savable when disabled, got %+v", revokedUpsert)
	}
	if _, err := configRepository.UpsertBinding(ctx, admin.ID, model.SupplyChainAccountBinding{TenantID: 7, ChannelAccountID: accountIDs[0], AgentID: agent.ID}, true, revokedUpsert.Version, "enable revoked binding"); !errors.Is(err, repository.ErrSupplyChainConfigInvalid) {
		t.Fatalf("enabling binding for revoked agent must be rejected, got %v", err)
	}
	savedDisabled, err := configRepository.SaveAccountBinding(ctx, admin.ID, 7, accountIDs[1], agent.ID, false, "save disabled binding for revoked agent")
	if err != nil {
		t.Fatal(err)
	}
	if savedDisabled.AgentID != agent.ID || savedDisabled.Enabled || savedDisabled.Version != 1 {
		t.Fatalf("revoked agent binding must be savable disabled through account binding save, got %+v", savedDisabled)
	}
	if _, err := configRepository.SaveAccountBinding(ctx, admin.ID, 7, accountIDs[1], agent.ID, true, "enable revoked binding through account save"); !errors.Is(err, repository.ErrSupplyChainConfigInvalid) {
		t.Fatalf("enabling revoked agent binding through account save must be rejected, got %v", err)
	}
	var stored model.SupplyChainAccountBinding
	if err := database.Where("tenant_id = ? AND channel_account_id = ?", 7, accountIDs[1]).First(&stored).Error; err != nil {
		t.Fatal(err)
	}
	if stored.AgentID != agent.ID || stored.Enabled || stored.Version != 1 {
		t.Fatalf("rejected enable must not mutate revoked binding, got %+v", stored)
	}
	var deleted model.SupplyChainAgent
	if err := database.Where("tenant_id = ? AND id = ?", 7, agent.ID).First(&deleted).Error; err != nil {
		t.Fatal(err)
	}
	if deleted.Status != model.SupplyChainStatusRevoked || deleted.Version != 3 {
		t.Fatalf("revoked agent must remain revoked, got %+v", deleted)
	}
}

func TestSupplyChainConfigRepository_DeleteAgentConcurrentWithEnableBindingSerializes(t *testing.T) {
	database, ctx := supplyChainConfigTestDatabase(t)
	admin, _, _ := createSupplyChainConfigUsers(t, database)
	configRepository := repository.NewSupplyChainConfigRepositoryWithDB(database)
	channel := model.Channel{TenantID: 7, Name: "并发撤销渠道", Code: "wecom", Enabled: true}
	if err := database.Create(&channel).Error; err != nil {
		t.Fatal(err)
	}
	account := model.ChannelAccount{TenantID: 7, ChannelID: channel.ID, Name: "并发撤销账号", Type: "dm", Status: 1, DataScope: "{}", OwnerUserIDs: model.JSONStrings{}, IdentifyCode: "concurrent-revoke-account"}
	if err := database.Create(&account).Error; err != nil {
		t.Fatal(err)
	}
	accountID := strconv.FormatUint(uint64(account.ID), 10)
	agent, err := configRepository.CreateAgent(ctx, admin.ID, model.SupplyChainAgent{TenantID: 7, Name: "并发撤销智能体"}, "create agent")
	if err != nil {
		t.Fatal(err)
	}
	agent, err = configRepository.UpdateAgent(ctx, admin.ID, model.SupplyChainAgent{ID: agent.ID, TenantID: 7, Name: "并发撤销智能体", Status: model.SupplyChainStatusActive}, agent.Version, "activate agent")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := configRepository.SaveAccountBinding(ctx, admin.ID, 7, accountID, agent.ID, false, "seed disabled binding"); err != nil {
		t.Fatal(err)
	}

	var barrier, done sync.WaitGroup
	barrier.Add(2)
	done.Add(2)
	var deleteErr, enableErr error
	go func() {
		defer done.Done()
		barrier.Done()
		barrier.Wait()
		deleteErr = configRepository.DeleteAgent(ctx, admin.ID, 7, uint(agent.ID), agent.Version, "concurrent revoke")
	}()
	go func() {
		defer done.Done()
		barrier.Done()
		barrier.Wait()
		_, enableErr = configRepository.SaveAccountBinding(ctx, admin.ID, 7, accountID, agent.ID, true, "concurrent enable")
	}()
	done.Wait()

	var storedAgent model.SupplyChainAgent
	if err := database.Where("tenant_id = ? AND id = ?", 7, agent.ID).First(&storedAgent).Error; err != nil {
		t.Fatal(err)
	}
	var storedBinding model.SupplyChainAccountBinding
	if err := database.Where("tenant_id = ? AND channel_account_id = ?", 7, accountID).First(&storedBinding).Error; err != nil {
		t.Fatal(err)
	}
	switch {
	case deleteErr == nil:
		if !errors.Is(enableErr, repository.ErrSupplyChainConfigInvalid) {
			t.Fatalf("delete winning must reject binding enable, delete=%v enable=%v", deleteErr, enableErr)
		}
		if storedAgent.Status != model.SupplyChainStatusRevoked || storedAgent.Version != 3 || storedBinding.Enabled || storedBinding.AgentID != agent.ID || storedBinding.Version != 1 {
			t.Fatalf("delete winning must preserve disabled binding and revoke agent, agent=%+v binding=%+v", storedAgent, storedBinding)
		}
	case enableErr == nil:
		if !errors.Is(deleteErr, repository.ErrSupplyChainConfigInvalid) {
			t.Fatalf("enable winning must reject delete, delete=%v enable=%v", deleteErr, enableErr)
		}
		if storedAgent.Status != model.SupplyChainStatusActive || storedAgent.Version != 2 || !storedBinding.Enabled || storedBinding.AgentID != agent.ID || storedBinding.Version != 2 {
			t.Fatalf("enable winning must keep active agent and enabled binding, agent=%+v binding=%+v", storedAgent, storedBinding)
		}
	default:
		t.Fatalf("exactly one concurrent operation must succeed, delete=%v enable=%v", deleteErr, enableErr)
	}
}

func TestSupplyChainConfigRepository_AgentDescriptionModelAndDefaultAuditReasons(t *testing.T) {
	database, ctx := supplyChainConfigTestDatabase(t)
	admin, _, _ := createSupplyChainConfigUsers(t, database)
	configRepository := repository.NewSupplyChainConfigRepositoryWithDB(database)

	created, err := configRepository.CreateAgent(ctx, admin.ID, model.SupplyChainAgent{
		TenantID: 7, Name: "  模型配置智能体  ", Description: "  初始说明  ",
		ExtractionModel: "  deepseek-chat  ", SystemPrompt: "  业务提示  ",
	}, "   ")
	if err != nil {
		t.Fatal(err)
	}
	if created.Status != model.SupplyChainStatusDisabled || created.Description != "初始说明" || created.ExtractionModel != "deepseek-chat" {
		t.Fatalf("created agent must default disabled and trim description/model, got %+v", created)
	}
	agents, err := configRepository.ListAgents(ctx, 7)
	if err != nil {
		t.Fatal(err)
	}
	if len(agents) != 1 || agents[0].Description != "初始说明" || agents[0].ExtractionModel != "deepseek-chat" {
		t.Fatalf("list agents must return latest revision description/model, got %+v", agents)
	}
	var createAudit model.SupplyChainConfigAudit
	if err := database.Where("tenant_id = ? AND action = ?", 7, "create_agent").First(&createAudit).Error; err != nil {
		t.Fatal(err)
	}
	if createAudit.Reason != "ui_operation:create" {
		t.Fatalf("empty create reason must use default audit reason, got %q", createAudit.Reason)
	}

	updated, err := configRepository.UpdateAgent(ctx, admin.ID, model.SupplyChainAgent{
		ID: created.ID, TenantID: 7, Name: "模型配置智能体", Status: model.SupplyChainStatusActive,
		Description: "更新说明", ExtractionModel: "gpt-4o-mini", PreserveSystemPrompt: true,
	}, created.Version, "")
	if err != nil {
		t.Fatal(err)
	}
	if updated.Status != model.SupplyChainStatusActive || updated.Description != "更新说明" || updated.ExtractionModel != "gpt-4o-mini" ||
		updated.SystemPrompt != "业务提示" || updated.Version != 2 {
		t.Fatalf("update must persist description/model and preserve omitted prompt, got %+v", updated)
	}
	var revisions []model.SupplyChainAgentRevision
	if err := database.Where("tenant_id = ? AND agent_id = ?", 7, created.ID).Order("version ASC").Find(&revisions).Error; err != nil {
		t.Fatal(err)
	}
	if len(revisions) != 2 || revisions[0].Description != "初始说明" || revisions[0].ExtractionModel != "deepseek-chat" ||
		revisions[1].Description != "更新说明" || revisions[1].ExtractionModel != "gpt-4o-mini" || revisions[1].BusinessPrompt != "业务提示" {
		t.Fatalf("revision history must persist description/model per version, got %+v", revisions)
	}
	var updateAudit model.SupplyChainConfigAudit
	if err := database.Where("tenant_id = ? AND action = ? AND new_version = ?", 7, "update_agent", 2).First(&updateAudit).Error; err != nil {
		t.Fatal(err)
	}
	if updateAudit.Reason != "ui_operation:update" {
		t.Fatalf("empty update reason must use default audit reason, got %q", updateAudit.Reason)
	}

	preserved, err := configRepository.UpdateAgent(ctx, admin.ID, model.SupplyChainAgent{
		ID: created.ID, TenantID: 7, Name: "模型配置智能体", Status: model.SupplyChainStatusDisabled,
		PreserveDescription: true, PreserveExtractionModel: true, PreserveSystemPrompt: true,
	}, updated.Version, "  停用  ")
	if err != nil {
		t.Fatal(err)
	}
	if preserved.Description != "更新说明" || preserved.ExtractionModel != "gpt-4o-mini" || preserved.SystemPrompt != "业务提示" {
		t.Fatalf("omitted fields must preserve latest revision values, got %+v", preserved)
	}
	cleared, err := configRepository.UpdateAgent(ctx, admin.ID, model.SupplyChainAgent{
		ID: created.ID, TenantID: 7, Name: "模型配置智能体", Status: model.SupplyChainStatusActive,
		Description: "", ExtractionModel: "", PreserveSystemPrompt: true,
	}, preserved.Version, "清空配置")
	if err != nil {
		t.Fatal(err)
	}
	if cleared.Description != "" || cleared.ExtractionModel != "" || cleared.Status != model.SupplyChainStatusActive {
		t.Fatalf("explicit empty fields must clear description/model, got %+v", cleared)
	}
	if _, err := configRepository.UpdateAgent(ctx, admin.ID, model.SupplyChainAgent{
		ID: created.ID, TenantID: 7, Name: "模型配置智能体", Status: model.SupplyChainStatusRevoked, PreserveSystemPrompt: true,
	}, cleared.Version, "尝试直接撤销"); !errors.Is(err, repository.ErrSupplyChainConfigInvalid) {
		t.Fatalf("update must reject revoked status, got %v", err)
	}
	agents, err = configRepository.ListAgents(ctx, 7)
	if err != nil {
		t.Fatal(err)
	}
	if len(agents) != 1 || agents[0].Description != "" || agents[0].ExtractionModel != "" {
		t.Fatalf("list agents must reflect cleared latest revision, got %+v", agents)
	}

	if _, err := configRepository.UpdateAgent(ctx, admin.ID, model.SupplyChainAgent{
		ID: created.ID, TenantID: 7, Name: "模型配置智能体", Status: model.SupplyChainStatusActive,
		Description: "撤销前说明", ExtractionModel: "deepseek-chat", PreserveSystemPrompt: true,
	}, cleared.Version, "恢复模型配置"); err != nil {
		t.Fatal(err)
	}
	agents, err = configRepository.ListAgents(ctx, 7)
	if err != nil {
		t.Fatal(err)
	}
	if len(agents) != 1 || agents[0].Version != 5 {
		t.Fatalf("unexpected agent version before delete: %+v", agents)
	}
	if err := configRepository.DeleteAgent(ctx, admin.ID, 7, uint(created.ID), 5, ""); err != nil {
		t.Fatal(err)
	}
	var deleteAudit model.SupplyChainConfigAudit
	if err := database.Where("tenant_id = ? AND action = ?", 7, "delete_agent").First(&deleteAudit).Error; err != nil {
		t.Fatal(err)
	}
	if deleteAudit.Reason != "ui_operation:delete" {
		t.Fatalf("empty delete reason must use default audit reason, got %q", deleteAudit.Reason)
	}
	var revokedRevision model.SupplyChainAgentRevision
	if err := database.Where("tenant_id = ? AND agent_id = ? AND version = ?", 7, created.ID, 6).First(&revokedRevision).Error; err != nil {
		t.Fatal(err)
	}
	if revokedRevision.Status != model.SupplyChainStatusRevoked || revokedRevision.Description != "撤销前说明" || revokedRevision.ExtractionModel != "deepseek-chat" {
		t.Fatalf("revoked revision must preserve latest description/model, got %+v", revokedRevision)
	}
}

func TestSupplyChainConfigRepository_MatchingPromptLifecyclePreservationClearAndDeleteCopy(t *testing.T) {
	database, ctx := supplyChainConfigTestDatabase(t)
	admin, _, _ := createSupplyChainConfigUsers(t, database)
	configRepository := repository.NewSupplyChainConfigRepositoryWithDB(database)
	created, err := configRepository.CreateAgent(ctx, admin.ID, model.SupplyChainAgent{
		TenantID: 7, Name: "匹配提示词智能体", MatchingPrompt: "  排序偏好v1  ", SystemPrompt: "  抽取提示  ",
	}, "create matching prompt agent")
	if err != nil {
		t.Fatal(err)
	}
	if created.MatchingPrompt != "排序偏好v1" || created.SystemPrompt != "抽取提示" {
		t.Fatalf("create must trim matching prompt and keep extraction prompt separate, got %+v", created)
	}
	agents, err := configRepository.ListAgents(ctx, 7)
	if err != nil {
		t.Fatal(err)
	}
	if len(agents) != 1 || agents[0].MatchingPrompt != "排序偏好v1" || agents[0].SystemPrompt != "抽取提示" {
		t.Fatalf("list agents must return matching prompt from latest revision, got %+v", agents)
	}
	var createAudit model.SupplyChainConfigAudit
	if err := database.Where("tenant_id = ? AND action = ?", 7, "create_agent").First(&createAudit).Error; err != nil {
		t.Fatal(err)
	}
	createDetail := map[string]any{}
	if err := json.Unmarshal([]byte(createAudit.DetailJSON), &createDetail); err != nil {
		t.Fatal(err)
	}
	if createDetail["matching_prompt"] != "排序偏好v1" {
		t.Fatalf("create audit must record matching prompt: %s", createAudit.DetailJSON)
	}

	updated, err := configRepository.UpdateAgent(ctx, admin.ID, model.SupplyChainAgent{
		ID: created.ID, TenantID: 7, Name: "匹配提示词智能体", Status: model.SupplyChainStatusActive,
		MatchingPrompt: "排序偏好v2", PreserveSystemPrompt: true,
	}, created.Version, "update matching prompt")
	if err != nil {
		t.Fatal(err)
	}
	if updated.MatchingPrompt != "排序偏好v2" || updated.SystemPrompt != "抽取提示" {
		t.Fatalf("update must persist matching prompt and preserve extraction prompt, got %+v", updated)
	}
	var updateAudit model.SupplyChainConfigAudit
	if err := database.Where("tenant_id = ? AND action = ? AND new_version = ?", 7, "update_agent", 2).First(&updateAudit).Error; err != nil {
		t.Fatal(err)
	}
	updateDetail := map[string]any{}
	if err := json.Unmarshal([]byte(updateAudit.DetailJSON), &updateDetail); err != nil {
		t.Fatal(err)
	}
	if updateDetail["matching_prompt_changed"] != true || updateDetail["prompt_changed"] != false {
		t.Fatalf("update audit must record matching prompt change only: %s", updateAudit.DetailJSON)
	}

	preserved, err := configRepository.UpdateAgent(ctx, admin.ID, model.SupplyChainAgent{
		ID: created.ID, TenantID: 7, Name: "匹配提示词智能体", Status: model.SupplyChainStatusActive,
		PreserveMatchingPrompt: true, PreserveSystemPrompt: true,
	}, updated.Version, "preserve matching prompt")
	if err != nil {
		t.Fatal(err)
	}
	if preserved.MatchingPrompt != "排序偏好v2" || preserved.SystemPrompt != "抽取提示" {
		t.Fatalf("omitted matching prompt must preserve latest revision value, got %+v", preserved)
	}
	var preservedAudit model.SupplyChainConfigAudit
	if err := database.Where("tenant_id = ? AND action = ? AND new_version = ?", 7, "update_agent", 3).First(&preservedAudit).Error; err != nil {
		t.Fatal(err)
	}
	preservedDetail := map[string]any{}
	if err := json.Unmarshal([]byte(preservedAudit.DetailJSON), &preservedDetail); err != nil {
		t.Fatal(err)
	}
	if preservedDetail["matching_prompt_changed"] != false {
		t.Fatalf("preserved matching prompt must not be audited as changed: %s", preservedAudit.DetailJSON)
	}

	cleared, err := configRepository.UpdateAgent(ctx, admin.ID, model.SupplyChainAgent{
		ID: created.ID, TenantID: 7, Name: "匹配提示词智能体", Status: model.SupplyChainStatusActive,
		MatchingPrompt: "", PreserveSystemPrompt: true,
	}, preserved.Version, "clear matching prompt")
	if err != nil {
		t.Fatal(err)
	}
	if cleared.MatchingPrompt != "" || cleared.SystemPrompt != "抽取提示" {
		t.Fatalf("explicit empty matching prompt must clear only matching prompt, got %+v", cleared)
	}
	agents, err = configRepository.ListAgents(ctx, 7)
	if err != nil {
		t.Fatal(err)
	}
	if len(agents) != 1 || agents[0].MatchingPrompt != "" {
		t.Fatalf("list agents must reflect cleared matching prompt, got %+v", agents)
	}

	if _, err := configRepository.UpdateAgent(ctx, admin.ID, model.SupplyChainAgent{
		ID: created.ID, TenantID: 7, Name: "匹配提示词智能体", Status: model.SupplyChainStatusActive,
		MatchingPrompt: "排序偏好v3", PreserveSystemPrompt: true,
	}, cleared.Version, "restore matching prompt"); err != nil {
		t.Fatal(err)
	}
	if err := configRepository.DeleteAgent(ctx, admin.ID, 7, uint(created.ID), 5, "delete matching prompt agent"); err != nil {
		t.Fatal(err)
	}
	var revokedRevision model.SupplyChainAgentRevision
	if err := database.Where("tenant_id = ? AND agent_id = ? AND version = ?", 7, created.ID, 6).First(&revokedRevision).Error; err != nil {
		t.Fatal(err)
	}
	if revokedRevision.Status != model.SupplyChainStatusRevoked || revokedRevision.MatchingPrompt != "排序偏好v3" || revokedRevision.BusinessPrompt != "抽取提示" {
		t.Fatalf("delete must copy latest matching prompt into revoked revision, got %+v", revokedRevision)
	}
}

func TestSupplyChainConfigRepository_MatchingModelLifecyclePreservationClearAndDeleteCopy(t *testing.T) {
	database, ctx := supplyChainConfigTestDatabase(t)
	admin, _, _ := createSupplyChainConfigUsers(t, database)
	configRepository := repository.NewSupplyChainConfigRepositoryWithDB(database)
	created, err := configRepository.CreateAgent(ctx, admin.ID, model.SupplyChainAgent{
		TenantID: 7, Name: "匹配模型智能体", MatchingModel: "  matching-model-v1  ", ExtractionModel: "deepseek-chat",
	}, "create matching model agent")
	if err != nil {
		t.Fatal(err)
	}
	if created.MatchingModel != "matching-model-v1" {
		t.Fatalf("create must trim matching model, got %+v", created)
	}
	agents, err := configRepository.ListAgents(ctx, 7)
	if err != nil {
		t.Fatal(err)
	}
	if len(agents) != 1 || agents[0].MatchingModel != "matching-model-v1" || agents[0].ExtractionModel != "deepseek-chat" {
		t.Fatalf("list agents must backfill matching model from latest revision, got %+v", agents)
	}
	var createAudit model.SupplyChainConfigAudit
	if err := database.Where("tenant_id = ? AND action = ?", 7, "create_agent").First(&createAudit).Error; err != nil {
		t.Fatal(err)
	}
	createDetail := map[string]any{}
	if err := json.Unmarshal([]byte(createAudit.DetailJSON), &createDetail); err != nil {
		t.Fatal(err)
	}
	if createDetail["matching_model"] != "matching-model-v1" {
		t.Fatalf("create audit must record matching model: %s", createAudit.DetailJSON)
	}

	updated, err := configRepository.UpdateAgent(ctx, admin.ID, model.SupplyChainAgent{
		ID: created.ID, TenantID: 7, Name: "匹配模型智能体", Status: model.SupplyChainStatusActive,
		MatchingModel: "matching-model-v2", PreserveExtractionModel: true, PreserveSystemPrompt: true,
	}, created.Version, "update matching model")
	if err != nil {
		t.Fatal(err)
	}
	if updated.MatchingModel != "matching-model-v2" || updated.ExtractionModel != "deepseek-chat" {
		t.Fatalf("update must persist matching model and preserve extraction model, got %+v", updated)
	}
	var updateAudit model.SupplyChainConfigAudit
	if err := database.Where("tenant_id = ? AND action = ? AND new_version = ?", 7, "update_agent", 2).First(&updateAudit).Error; err != nil {
		t.Fatal(err)
	}
	updateDetail := map[string]any{}
	if err := json.Unmarshal([]byte(updateAudit.DetailJSON), &updateDetail); err != nil {
		t.Fatal(err)
	}
	if updateDetail["matching_model_changed"] != true {
		t.Fatalf("update audit must record matching model change: %s", updateAudit.DetailJSON)
	}

	preserved, err := configRepository.UpdateAgent(ctx, admin.ID, model.SupplyChainAgent{
		ID: created.ID, TenantID: 7, Name: "匹配模型智能体", Status: model.SupplyChainStatusActive,
		PreserveDescription: true, PreserveExtractionModel: true, PreserveMatchingModel: true, PreserveSystemPrompt: true,
	}, updated.Version, "preserve matching model")
	if err != nil {
		t.Fatal(err)
	}
	if preserved.MatchingModel != "matching-model-v2" || preserved.ExtractionModel != "deepseek-chat" {
		t.Fatalf("omitted matching model must preserve latest revision value, got %+v", preserved)
	}
	cleared, err := configRepository.UpdateAgent(ctx, admin.ID, model.SupplyChainAgent{
		ID: created.ID, TenantID: 7, Name: "匹配模型智能体", Status: model.SupplyChainStatusActive,
		MatchingModel: "", PreserveExtractionModel: true, PreserveSystemPrompt: true,
	}, preserved.Version, "clear matching model")
	if err != nil {
		t.Fatal(err)
	}
	if cleared.MatchingModel != "" || cleared.ExtractionModel != "deepseek-chat" {
		t.Fatalf("explicit empty matching model must clear only matching model, got %+v", cleared)
	}
	agents, err = configRepository.ListAgents(ctx, 7)
	if err != nil {
		t.Fatal(err)
	}
	if len(agents) != 1 || agents[0].MatchingModel != "" {
		t.Fatalf("list agents must reflect cleared matching model, got %+v", agents)
	}

	if _, err := configRepository.UpdateAgent(ctx, admin.ID, model.SupplyChainAgent{
		ID: created.ID, TenantID: 7, Name: "匹配模型智能体", Status: model.SupplyChainStatusActive,
		MatchingModel: "matching-model-v3", PreserveExtractionModel: true, PreserveSystemPrompt: true,
	}, cleared.Version, "restore matching model"); err != nil {
		t.Fatal(err)
	}
	if err := configRepository.DeleteAgent(ctx, admin.ID, 7, uint(created.ID), 5, "delete matching model agent"); err != nil {
		t.Fatal(err)
	}
	var revokedRevision model.SupplyChainAgentRevision
	if err := database.Where("tenant_id = ? AND agent_id = ? AND version = ?", 7, created.ID, 6).First(&revokedRevision).Error; err != nil {
		t.Fatal(err)
	}
	if revokedRevision.Status != model.SupplyChainStatusRevoked || revokedRevision.MatchingModel != "matching-model-v3" {
		t.Fatalf("delete must copy latest matching model into revoked revision, got %+v", revokedRevision)
	}
}
