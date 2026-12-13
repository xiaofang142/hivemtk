package repository

import (
	"context"
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"

	"gorm.io/gorm"
)

const launchRuleTenantID = uint(103)

func launchSetupDB(t *testing.T) *gorm.DB {
	t.Helper()
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() {
		tenant.ResetRegistryForTest()
		tenant.SetMode(tenant.ModeOff)
	})
	database := testutil.NewTestDB(t, &model.AIAgent{}, &model.LeadMiningRule{})
	if database == nil {
		t.Fatal("测试库不可达：删除范围判不了")
	}
	return database
}

func launchSeedAgent(t *testing.T, database *gorm.DB, agentCode, agentType string) *model.AIAgent {
	t.Helper()
	row := &model.AIAgent{
		TenantID:  launchRuleTenantID,
		AgentCode: agentCode,
		Name:      "智能体-" + agentCode,
		Persona:   "persona",
		AgentType: agentType,
		Status:    1,
	}
	if err := database.WithContext(tenant.WithSystemScope(context.Background())).Create(row).Error; err != nil {
		t.Fatalf("预置智能体失败: %v", err)
	}
	return row
}

func launchSeedAgentRule(t *testing.T, database *gorm.DB, agentID uint) *model.LeadMiningRule {
	t.Helper()
	rule := &model.LeadMiningRule{
		TenantID:          launchRuleTenantID,
		Scope:             "agent",
		ScopeID:           agentID,
		Keywords:          model.JSONStrings{"预约", "报价"},
		SemanticKeywords:  model.JSONStrings{"问价"},
		SystemDescription: "判定说明",
		Enabled:           true,
	}
	if err := database.WithContext(tenant.WithSystemScope(context.Background())).Create(rule).Error; err != nil {
		t.Fatalf("预置规则失败: %v", err)
	}
	return rule
}

func TestAIAgentRepository_DeleteLeadMiningAgentRemovesRule(t *testing.T) {
	database := launchSetupDB(t)
	agent := launchSeedAgent(t, database, "lm-delete-with-rule", string(model.AgentTypeLeadMining))
	rule := launchSeedAgentRule(t, database, agent.ID)
	repo := NewAIAgentRepositoryWithDB(database)
	ctx := tenant.WithTenantID(context.Background(), launchRuleTenantID)

	if err := repo.DeleteLeadMiningAgent(ctx, agent.ID); err != nil {
		t.Fatalf("DeleteLeadMiningAgent 失败: %v", err)
	}

	var survivingRuleCount int64
	if err := database.WithContext(tenant.WithSystemScope(context.Background())).
		Model(&model.LeadMiningRule{}).Where("id = ?", rule.ID).Count(&survivingRuleCount).Error; err != nil {
		t.Fatalf("回读规则失败: %v", err)
	}
	if survivingRuleCount != 0 {
		t.Fatalf("agent 粒度规则行必须随智能体一起删除，实际仍有 %d 行", survivingRuleCount)
	}

	if _, err := repo.GetByID(ctx, agent.ID); err == nil {
		t.Fatal("智能体应已软删，按 id 仍可读到")
	}
}

func TestAIAgentRepository_DeleteLeadMiningAgentKeepsOtherScopeRules(t *testing.T) {
	database := launchSetupDB(t)
	agent := launchSeedAgent(t, database, "lm-delete-keep-tenant", string(model.AgentTypeLeadMining))
	if err := database.WithContext(tenant.WithSystemScope(context.Background())).Create(&model.LeadMiningRule{
		TenantID: launchRuleTenantID,
		Scope:    "tenant",
		ScopeID:  0,
		Keywords: model.JSONStrings{"租户级"},
		Enabled:  true,
	}).Error; err != nil {
		t.Fatalf("预置租户级规则失败: %v", err)
	}
	repo := NewAIAgentRepositoryWithDB(database)
	ctx := tenant.WithTenantID(context.Background(), launchRuleTenantID)

	if err := repo.DeleteLeadMiningAgent(ctx, agent.ID); err != nil {
		t.Fatalf("DeleteLeadMiningAgent 失败: %v", err)
	}

	var tenantScopeCount int64
	if err := database.WithContext(tenant.WithSystemScope(context.Background())).
		Model(&model.LeadMiningRule{}).Where("scope = ?", "tenant").Count(&tenantScopeCount).Error; err != nil {
		t.Fatalf("回读租户级规则失败: %v", err)
	}
	if tenantScopeCount != 1 {
		t.Fatalf("租户级规则不属于该智能体，必须保留，实际 %d 行", tenantScopeCount)
	}
}

func TestAIAgentRepository_ListExcludingTypeHidesLeadMining(t *testing.T) {
	database := launchSetupDB(t)
	launchSeedAgent(t, database, "lm-hidden", string(model.AgentTypeLeadMining))
	launchSeedAgent(t, database, "sales-visible", string(model.AgentTypeSales))
	repo := NewAIAgentRepositoryWithDB(database)
	ctx := tenant.WithTenantID(context.Background(), launchRuleTenantID)

	rows, err := repo.ListExcludingType(ctx, string(model.AgentTypeLeadMining), -1, "")
	if err != nil {
		t.Fatalf("ListExcludingType 失败: %v", err)
	}
	if len(rows) != 1 || rows[0].AgentType != string(model.AgentTypeSales) {
		t.Fatalf("通用列表应只含销售智能体，实际 %+v", rows)
	}

	all, err := repo.List(ctx, "", -1, "")
	if err != nil {
		t.Fatalf("List 失败: %v", err)
	}
	if len(all) != 2 {
		t.Fatalf("按类型精确查询与全量查询必须保持原语义，期望 2 条，实际 %d", len(all))
	}
}

// 客户画像智能体与线索发现智能体都有独立管理入口，二者都不得出现在
// 通用列表与启用列表（/api/ai-agents-enabled 是全站「选择智能体」下拉的唯一数据源）。
func TestAIAgentRepository_ListExcludingTypesHidesProfileAndLeadMining(t *testing.T) {
	database := launchSetupDB(t)
	launchSeedAgent(t, database, "profile-hidden", string(model.AgentTypeCustomerProfile))
	launchSeedAgent(t, database, "lm-hidden-2", string(model.AgentTypeLeadMining))
	launchSeedAgent(t, database, "sales-visible-2", string(model.AgentTypeSales))
	launchSeedAgent(t, database, "service-visible-2", string(model.AgentTypeCustomerService))
	repo := NewAIAgentRepositoryWithDB(database)
	ctx := tenant.WithTenantID(context.Background(), launchRuleTenantID)

	rows, err := repo.ListExcludingTypes(ctx, model.AgentTypesWithOwnManagementPage, -1, "")
	if err != nil {
		t.Fatalf("ListExcludingTypes 失败: %v", err)
	}
	got := make(map[string]struct{}, len(rows))
	for _, row := range rows {
		got[row.AgentType] = struct{}{}
	}
	if len(rows) != 2 {
		t.Fatalf("通用列表应只含销售与客服智能体，实际 %d 条 %+v", len(rows), got)
	}
	for _, hidden := range []string{string(model.AgentTypeCustomerProfile), string(model.AgentTypeLeadMining)} {
		if _, exists := got[hidden]; exists {
			t.Fatalf("通用列表不得包含 %s 类型", hidden)
		}
	}

	enabled, err := repo.ListEnabled(ctx)
	if err != nil {
		t.Fatalf("ListEnabled 失败: %v", err)
	}
	if len(enabled) != 2 {
		t.Fatalf("启用列表应只含可回复的销售与客服智能体，实际 %d 条", len(enabled))
	}
	for _, row := range enabled {
		if row.AgentType == string(model.AgentTypeCustomerProfile) || row.AgentType == string(model.AgentTypeLeadMining) {
			t.Fatalf("启用列表不得包含 %s 类型", row.AgentType)
		}
	}
}
