package service

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"testing"

	"hivemtk-user/internal/dto"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/repository"

	"gorm.io/gorm"
)

func (f channelBindingFixture) seedAgentRule(t *testing.T, agentType model.AgentType, agentID uint) func() {
	t.Helper()
	switch agentType {
	case model.AgentTypeLeadMining:
		rules := repository.NewLeadMiningRuleRepository()
		rule := model.LeadMiningRule{Scope: "agent", ScopeID: agentID, Keywords: model.JSONStrings{"报价"}, Enabled: true}
		if err := rules.Create(f.ctx, &rule); err != nil {
			t.Fatalf("创建线索规则失败 %v", err)
		}
		return func() {
			t.Helper()
			stored, err := rules.GetByScope(f.ctx, "agent", agentID)
			if err != nil || stored == nil || stored.ID != rule.ID {
				t.Errorf("删除被拒后应保留原线索规则 %d，实际规则 %v，错误 %v", rule.ID, stored, err)
			}
		}
	case model.AgentTypeCustomerProfile:
		rules := repository.NewCustomerProfileRuleRepository()
		rule := model.CustomerProfileRule{Scope: "agent", ScopeID: agentID, TagPool: model.JSONStrings{"意向"}, Enabled: true}
		if err := rules.Create(f.ctx, &rule); err != nil {
			t.Fatalf("创建画像规则失败 %v", err)
		}
		return func() {
			t.Helper()
			stored, err := rules.GetByScope(f.ctx, "agent", agentID)
			if err != nil || stored == nil || stored.ID != rule.ID {
				t.Errorf("删除被拒后应保留原画像规则 %d，实际规则 %v，错误 %v", rule.ID, stored, err)
			}
		}
	default:
		return func() {}
	}
}

func TestAIAgentDirectBinding_RejectsDeleteAndPreservesRules(t *testing.T) {
	for _, testCase := range []struct {
		name        string
		agentType   model.AgentType
		independent bool
	}{
		{"reply", model.AgentTypeCustomerService, false},
		{"lead", model.AgentTypeLeadMining, false},
		{"profile", model.AgentTypeCustomerProfile, false},
		{"lead-independent", model.AgentTypeLeadMining, true},
		{"profile-independent", model.AgentTypeCustomerProfile, true},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newChannelBindingFixture(t)
			agentID := fixture.createAgent(t, testCase.name, testCase.agentType)
			assertRulePreserved := fixture.seedAgentRule(t, testCase.agentType, agentID)
			disabled := 0
			input := dto.ChannelAccountSave{Name: "停用中的测试账号", Status: &disabled}
			deleteAgent := NewAIAgentServiceWithRepo(fixture.agents).Delete
			switch testCase.agentType {
			case model.AgentTypeCustomerService:
				input.AutoReplyAgentID = &agentID
			case model.AgentTypeLeadMining:
				input.LeadMiningAgentID = &agentID
				if testCase.independent {
					deleteAgent = NewLeadMiningAgentServiceWithRepo(fixture.agents).Delete
				}
			case model.AgentTypeCustomerProfile:
				input.CustomerProfileAgentID = &agentID
				if testCase.independent {
					deleteAgent = NewCustomerProfileAgentServiceWithRepo(fixture.agents).Delete
				}
			}
			accountID := fixture.createAccount(t, input)
			if err := deleteAgent(fixture.ctx, agentID); err == nil || !strings.Contains(err.Error(), input.Name) {
				t.Errorf("停用账号 %d 仍直接绑定智能体，应拒绝删除并列出账号 %s，实际错误 %v", accountID, input.Name, err)
			}
			if _, err := fixture.agents.GetByID(fixture.ctx, agentID); err != nil {
				t.Errorf("被引用的智能体 %d 应仍可读取，实际错误 %v", agentID, err)
			}
			assertRulePreserved()
			stored := fixture.detail(t, accountID)
			binding := stored.AutoReplyAgentID
			if testCase.agentType == model.AgentTypeLeadMining {
				binding = stored.LeadMiningAgentID
			} else if testCase.agentType == model.AgentTypeCustomerProfile {
				binding = stored.CustomerProfileAgentID
			}
			if binding == nil || *binding != agentID {
				t.Fatalf("删除被拒后账号应保留对智能体 %d 的直接绑定", agentID)
			}
		})
	}
}

func TestAIAgentDirectBinding_ListsOnlyReferencingAccountsAndAllowsUnbind(t *testing.T) {
	fixture := newChannelBindingFixture(t)
	agentID := fixture.createAgent(t, "shared", model.AgentTypeHybrid)
	on, off := true, false
	first := dto.ChannelAccountSave{ChannelID: fixture.channelID, Name: "渠道甲", AutoReplyAgentID: &agentID, PrivateReplyEnabled: &on}
	second := dto.ChannelAccountSave{Name: "渠道乙", AutoReplyAgentID: &agentID}
	firstID := fixture.createAccount(t, first)
	secondID := fixture.createAccount(t, second)
	fixture.createAccount(t, dto.ChannelAccountSave{Name: "无关账号"})
	service := NewAIAgentServiceWithRepo(fixture.agents)
	err := service.Delete(fixture.ctx, agentID)
	if err == nil || !strings.Contains(err.Error(), first.Name) || !strings.Contains(err.Error(), second.Name) || strings.Contains(err.Error(), "无关账号") {
		t.Fatalf("删除应提示两个实际引用账号，实际错误 %v", err)
	}
	bindings := NewChannelAgentBindingService()
	accountKey := strconv.FormatUint(uint64(firstID), 10)
	loaded, err := bindings.LoadAgentForChannel(fixture.ctx, "telegram", accountKey)
	if err != nil || loaded == nil || loaded.AgentID != agentID {
		t.Fatalf("解绑前应能加载回复智能体 %d，实际错误 %v", agentID, err)
	}
	first.AutoReplyAgentID = nil
	first.GroupReplyEnabled, first.PrivateReplyEnabled = &off, &off
	if err := fixture.accounts.Update(fixture.ctx, bindingTenantID, firstID, &first); err != nil {
		t.Fatalf("关闭回复并解绑应成功，实际错误 %v", err)
	}
	if fixture.detail(t, firstID).AutoReplyAgentID != nil {
		t.Fatal("显式关闭并解绑后不应残留回复智能体 ID")
	}
	if loaded, err := bindings.LoadAgentForChannel(fixture.ctx, "telegram", accountKey); err != nil || loaded != nil {
		t.Fatalf("解绑后不应再解析出回复智能体，实际命中 %t，错误 %v", loaded != nil, err)
	}
	if err := service.Delete(fixture.ctx, agentID); err == nil || !strings.Contains(err.Error(), second.Name) || strings.Contains(err.Error(), first.Name) {
		t.Fatalf("解除首个引用后应只提示渠道乙，实际错误 %v", err)
	}
	if err := fixture.accounts.Delete(fixture.ctx, bindingTenantID, secondID); err != nil {
		t.Fatalf("删除最后一个引用账号失败 %v", err)
	}
	if err := service.Delete(fixture.ctx, agentID); err != nil {
		t.Fatalf("解除全部引用后应允许删除，实际错误 %v", err)
	}
}

func TestAIAgentDirectBinding_DeleteInvalidatesRuntimeCache(t *testing.T) {
	for _, testCase := range []struct {
		name      string
		agentType model.AgentType
	}{
		{"reply", model.AgentTypeSales},
		{"lead-independent", model.AgentTypeLeadMining},
		{"profile-independent", model.AgentTypeCustomerProfile},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newChannelBindingFixture(t)
			agentID := fixture.createAgent(t, testCase.name, testCase.agentType)
			runtime := NewAIAgentService()
			if loaded, err := runtime.LoadContext(fixture.ctx, agentID); err != nil || loaded == nil || loaded.AgentID != agentID {
				t.Fatalf("删除前应能加载智能体 %d，实际错误 %v", agentID, err)
			}
			deleteAgent := NewAIAgentServiceWithRepo(fixture.agents).Delete
			switch testCase.agentType {
			case model.AgentTypeLeadMining:
				deleteAgent = NewLeadMiningAgentServiceWithRepo(fixture.agents).Delete
			case model.AgentTypeCustomerProfile:
				deleteAgent = NewCustomerProfileAgentServiceWithRepo(fixture.agents).Delete
			}
			if err := deleteAgent(fixture.ctx, agentID); err != nil {
				t.Fatalf("删除未绑定智能体失败 %v", err)
			}
			if _, err := fixture.agents.GetByID(fixture.ctx, agentID); !errors.Is(err, gorm.ErrRecordNotFound) {
				t.Fatalf("已删智能体应不可见，实际错误 %v", err)
			}
			if loaded, err := runtime.LoadContext(fixture.ctx, agentID); err != nil || loaded != nil {
				t.Fatalf("独立运行实例仍返回已删除智能体 %d，缓存命中 %t，错误 %v", agentID, loaded != nil, err)
			}
		})
	}
}

func TestAIAgentDirectBinding_DeleteFailureRollsBackRuleRemoval(t *testing.T) {
	fixture := newChannelBindingFixture(t)
	for _, testCase := range []struct {
		name      string
		code      string
		agentType model.AgentType
		remove    func(context.Context, uint) error
	}{
		{
			name: "lead", code: "lead-delete-failure", agentType: model.AgentTypeLeadMining,
			remove: NewLeadMiningAgentServiceWithRepo(fixture.agents).Delete,
		},
		{
			name: "profile", code: "profile-delete-failure", agentType: model.AgentTypeCustomerProfile,
			remove: NewCustomerProfileAgentServiceWithRepo(fixture.agents).Delete,
		},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			agentID := fixture.createAgent(t, testCase.code, testCase.agentType)
			assertRulePreserved := fixture.seedAgentRule(t, testCase.agentType, agentID)
			injectedError := errors.New("智能体软删除失败")
			const callbackName = "x02:reject_agent_soft_delete"
			if err := fixture.database.Callback().Delete().Before("gorm:delete").Register(callbackName, func(transaction *gorm.DB) {
				if transaction.Statement.Table == "ai_agents" {
					transaction.AddError(injectedError)
				}
			}); err != nil {
				t.Fatalf("注册智能体删除失败回调失败 %v", err)
			}
			t.Cleanup(func() {
				if err := fixture.database.Callback().Delete().Remove(callbackName); err != nil {
					t.Errorf("移除智能体删除失败回调失败 %v", err)
				}
			})
			if err := testCase.remove(fixture.ctx, agentID); !errors.Is(err, injectedError) {
				t.Fatalf("智能体软删除应返回注入的错误，实际错误 %v", err)
			}
			assertRulePreserved()
			if _, err := fixture.agents.GetByID(fixture.ctx, agentID); err != nil {
				t.Fatalf("删除失败后智能体应保留，实际错误 %v", err)
			}
		})
	}
}

func TestAIAgentDirectBinding_OtherTenantReferenceDoesNotBlockDelete(t *testing.T) {
	fixture := newChannelBindingFixture(t)
	agentID := fixture.createAgent(t, "tenant-local", model.AgentTypeSales)
	otherTenantID := bindingTenantID + 1
	otherCtx := tenant.WithTenantID(context.Background(), otherTenantID)
	otherChannel := model.Channel{TenantID: otherTenantID, Name: "其他租户渠道", Code: "telegram", Enabled: true}
	if err := fixture.database.WithContext(otherCtx).Create(&otherChannel).Error; err != nil {
		t.Fatalf("准备其他租户的渠道失败 %v", err)
	}
	account := model.ChannelAccount{
		TenantID: otherTenantID, ChannelID: otherChannel.ID, Name: "其他租户账号", DataScope: "{}",
		IdentifyCode: "other-tenant-binding", AutoReplyAgentID: &agentID,
	}
	if err := repository.NewChannelAccountRepository().Create(otherCtx, &account); err != nil {
		t.Fatalf("准备其他租户的历史错绑失败 %v", err)
	}
	if err := NewAIAgentServiceWithRepo(fixture.agents).Delete(fixture.ctx, agentID); err != nil {
		t.Fatalf("其他租户的历史错绑不应阻止本租户删除，实际错误 %v", err)
	}
}
