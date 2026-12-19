package repository_test

import (
	"context"
	"errors"
	"strconv"
	"strings"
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
	groupRepository := repository.NewSupplyChainAccountGroupRepositoryWithDB(database)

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
	binding, err := configRepository.UpsertBinding(ctx, admin.ID, model.SupplyChainAccountBinding{TenantID: 7, ChannelAccountID: accountID, AgentID: agent.ID}, false, 0, "create binding")
	if err != nil {
		t.Fatal(err)
	}
	if binding.Enabled || binding.Version != 1 || binding.AccountGroupID != "" || binding.AccountGroupVersion != 0 {
		t.Fatalf("new binding must default disabled without group, got %+v", binding)
	}
	if _, err := configRepository.UpsertBinding(ctx, admin.ID, model.SupplyChainAccountBinding{TenantID: 7, ChannelAccountID: accountID, AgentID: agent.ID}, true, 1, "enable before group"); !errors.Is(err, repository.ErrSupplyChainConfigInvalid) {
		t.Fatalf("enabling disabled agent must fail validation, got %v", err)
	}
	agent, err = configRepository.UpdateAgent(ctx, admin.ID, model.SupplyChainAgent{ID: agent.ID, TenantID: 7, Name: "绑定智能体", Status: model.SupplyChainStatusActive}, 1, "activate agent")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := configRepository.UpsertBinding(ctx, admin.ID, model.SupplyChainAccountBinding{TenantID: 7, ChannelAccountID: accountID, AgentID: agent.ID}, true, 1, "enable before group"); !errors.Is(err, repository.ErrSupplyChainConfigInvalid) {
		t.Fatalf("enabling without current group assignment must fail validation, got %v", err)
	}
	group, err := groupRepository.ReplaceMembers(ctx, admin.ID, model.SupplyChainAccountNotificationGroup{TenantID: 7, Version: 1}, []string{accountID}, []uint{admin.ID}, "assign group")
	if err != nil {
		t.Fatal(err)
	}
	current, err := configRepository.FindBinding(ctx, 7, accountID)
	if err != nil || current == nil {
		t.Fatalf("binding lookup failed: %v", err)
	}
	if current.AccountGroupID != group.GroupID || current.AccountGroupVersion != group.Version || current.Version != 2 {
		t.Fatalf("account group assignment must advance binding state, got %+v group=%+v", current, group)
	}
	enabled, err := configRepository.UpsertBinding(ctx, admin.ID, model.SupplyChainAccountBinding{TenantID: 7, ChannelAccountID: accountID, AgentID: agent.ID}, true, current.Version, "enable binding")
	if err != nil {
		t.Fatal(err)
	}
	if !enabled.Enabled || enabled.Version != 3 || enabled.AccountGroupID != group.GroupID {
		t.Fatalf("enabled binding state is incorrect: %+v", enabled)
	}
	if _, err := configRepository.UpsertBinding(ctx, admin.ID, model.SupplyChainAccountBinding{TenantID: 7, ChannelAccountID: accountID, AgentID: agent.ID}, false, 2, "stale disable"); !errors.Is(err, repository.ErrSupplyChainConfigVersionConflict) {
		t.Fatalf("stale binding update must conflict, got %v", err)
	}
	disabled, err := configRepository.UpsertBinding(ctx, admin.ID, model.SupplyChainAccountBinding{TenantID: 7, ChannelAccountID: accountID, AgentID: agent.ID}, false, 3, "disable binding")
	if err != nil {
		t.Fatal(err)
	}
	if disabled.Enabled || disabled.Version != 4 {
		t.Fatalf("disable must advance version and clear enabled, got %+v", disabled)
	}
	if _, err := configRepository.UpsertBinding(ctx, admin.ID, model.SupplyChainAccountBinding{TenantID: 7, ChannelAccountID: "not-a-number", AgentID: agent.ID}, false, 0, "invalid account"); !errors.Is(err, repository.ErrSupplyChainConfigNotFound) {
		t.Fatalf("non-numeric channel account id must be rejected, got %v", err)
	}
	var audits []model.SupplyChainConfigAudit
	if err := database.Where("entity_type = ? AND entity_id = ?", "binding", accountID).Order("id ASC").Find(&audits).Error; err != nil {
		t.Fatal(err)
	}
	if len(audits) != 3 || audits[0].Action != "create_binding" || audits[1].Action != "update_binding" || audits[2].Action != "update_binding" || audits[0].NewVersion != 1 || audits[1].NewVersion != 3 || audits[2].NewVersion != 4 {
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

func TestSupplyChainConfigRepository_DeleteAgentRequiresAdminVersionAndNoEnabledBinding(t *testing.T) {
	database, ctx := supplyChainConfigTestDatabase(t)
	admin, _, _ := createSupplyChainConfigUsers(t, database)
	configRepository := repository.NewSupplyChainConfigRepositoryWithDB(database)

	created, err := configRepository.CreateAgent(ctx, admin.ID, model.SupplyChainAgent{TenantID: 7, Name: "待删除智能体"}, "initial create")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := configRepository.UpdateAgent(ctx, admin.ID, model.SupplyChainAgent{ID: created.ID, TenantID: 7, Name: "待删除智能体", Status: model.SupplyChainStatusActive}, 1, "activate"); err != nil {
		t.Fatal(err)
	}

	if err := configRepository.DeleteAgent(ctx, admin.ID, 7, uint(created.ID), 9, "stale delete"); !errors.Is(err, repository.ErrSupplyChainConfigVersionConflict) {
		t.Fatalf("stale version must conflict, got %v", err)
	}
	if err := configRepository.DeleteAgent(ctx, admin.ID, 7, uint(created.ID), 0, "missing version"); !errors.Is(err, repository.ErrSupplyChainConfigVersionConflict) {
		t.Fatalf("missing expected version must conflict, got %v", err)
	}
	if err := configRepository.DeleteAgent(ctx, admin.ID, 7, uint(created.ID)+9999, 1, "unknown agent"); !errors.Is(err, repository.ErrSupplyChainConfigNotFound) {
		t.Fatalf("unknown agent must be not found, got %v", err)
	}

	binding := model.SupplyChainAccountBinding{TenantID: 7, ChannelAccountID: "77", AgentID: created.ID, AccountGroupID: "group-77", AccountGroupVersion: 1, Enabled: true, Version: 1}
	if err := database.Create(&binding).Error; err != nil {
		t.Fatal(err)
	}
	if err := configRepository.DeleteAgent(ctx, admin.ID, 7, uint(created.ID), 2, "binding still enabled"); !errors.Is(err, repository.ErrSupplyChainConfigInvalid) {
		t.Fatalf("enabled binding must block delete, got %v", err)
	}
	if err := database.Model(&model.SupplyChainAccountBinding{}).Where("tenant_id = ? AND id = ?", 7, binding.ID).Update("enabled", false).Error; err != nil {
		t.Fatal(err)
	}

	if err := configRepository.DeleteAgent(ctx, admin.ID, 8, uint(created.ID), 2, "cross tenant"); !errors.Is(err, repository.ErrSupplyChainConfigUnavailable) {
		t.Fatalf("cross-tenant delete must fail closed, got %v", err)
	}
	if err := configRepository.DeleteAgent(ctx, admin.ID, 7, uint(created.ID), 2, "release delete"); err != nil {
		t.Fatal(err)
	}
	var deleted model.SupplyChainAgent
	if err := database.Where("tenant_id = ? AND id = ?", 7, created.ID).First(&deleted).Error; err != nil {
		t.Fatal(err)
	}
	if deleted.Status != model.SupplyChainStatusRevoked || deleted.Version != 3 {
		t.Fatalf("delete must revoke and advance version, got %+v", deleted)
	}
	var bindingRows []model.SupplyChainAccountBinding
	if err := database.Where("tenant_id = ?", 7).Find(&bindingRows).Error; err != nil {
		t.Fatal(err)
	}
	if len(bindingRows) != 1 || bindingRows[0].AgentID != 0 {
		t.Fatalf("disabled binding referencing deleted agent must be released, got %+v", bindingRows)
	}
	var audits []model.SupplyChainConfigAudit
	if err := database.Where("action = ?", "delete_agent").Find(&audits).Error; err != nil {
		t.Fatal(err)
	}
	if len(audits) != 1 || audits[0].ActorUserID != admin.ID || audits[0].OldVersion != 2 || audits[0].NewVersion != 3 {
		t.Fatalf("delete audit must be recorded once, got %+v", audits)
	}
	if err := configRepository.DeleteAgent(ctx, admin.ID, 7, uint(created.ID), 3, "repeat delete"); !errors.Is(err, repository.ErrSupplyChainConfigNotFound) {
		t.Fatalf("already revoked agent must be not found, got %v", err)
	}
}
