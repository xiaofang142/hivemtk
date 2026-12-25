package service

import (
	"context"
	"errors"
	"testing"

	"hivemtk-user/internal/dto"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/edition"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/repository"

	"gorm.io/gorm"
)

const bindingTenantID = uint(117)

type channelBindingFixture struct {
	ctx       context.Context
	database  *gorm.DB
	groupCode string
	accounts  ChannelAccountService
	agents    *repository.AIAgentRepository
}

func newChannelBindingFixture(t *testing.T) channelBindingFixture {
	t.Helper()
	previousMode := tenant.CurrentMode()
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() { tenant.SetMode(previousMode) })
	database := testutil.NewTestDB(t, &model.ChannelGroup{}, &model.ChannelAccount{}, &model.AIAgent{},
		&model.ChannelAgentBinding{}, &model.CustomerServiceAgent{}, &model.LeadMiningRule{}, &model.CustomerProfileRule{})
	ctx := tenant.WithTenantID(edition.WithContext(context.Background(), edition.TypeCustom), bindingTenantID)
	group := model.ChannelGroup{TenantID: 0, Code: "sagex", Name: "SageX", Enabled: true}
	if err := database.WithContext(tenant.WithSystemScope(context.Background())).Create(&group).Error; err != nil {
		t.Fatalf("创建测试渠道分组失败 %v", err)
	}
	return channelBindingFixture{
		ctx: ctx, database: database, groupCode: group.Code,
		accounts: NewChannelAccountServiceWithRepositories(repository.NewChannelAccountRepositoryWithDB(database), repository.NewAIAgentRepositoryWithDB(database)),
		agents:   repository.NewAIAgentRepositoryWithDB(database),
	}
}

func (f channelBindingFixture) createAgent(t *testing.T, code string, agentType model.AgentType) uint {
	t.Helper()
	agent := makeAgent(code, code, string(agentType))
	agent.TenantID = tenant.WriteTenantID(f.ctx)
	if err := f.agents.Create(f.ctx, agent); err != nil {
		t.Fatalf("创建 %s 智能体失败 %v", code, err)
	}
	return agent.ID
}

func (f channelBindingFixture) createAccount(t *testing.T, input dto.ChannelAccountSave) uint {
	t.Helper()
	input.GroupCode = f.groupCode
	account, err := f.accounts.Create(f.ctx, bindingTenantID, &input)
	if err != nil || account == nil || account.ID == 0 {
		t.Fatalf("创建账号 %s 失败 %v", input.Name, err)
	}
	return account.ID
}

func (f channelBindingFixture) detail(t *testing.T, accountID uint) *dto.ChannelAccountDetail {
	t.Helper()
	account, err := f.accounts.GetDetail(f.ctx, bindingTenantID, accountID)
	if err != nil || account == nil {
		t.Fatalf("回读渠道账号 %d 失败 %v", accountID, err)
	}
	return account
}

func TestChannelAccountBinding_RejectsInvalidPolicyOnCreateAndUpdate(t *testing.T) {
	fixture := newChannelBindingFixture(t)
	reply := fixture.createAgent(t, "reply", model.AgentTypeSales)
	lead := fixture.createAgent(t, "lead", model.AgentTypeLeadMining)
	profile := fixture.createAgent(t, "profile", model.AgentTypeCustomerProfile)
	disabledReply := fixture.createAgent(t, "disabled-reply", model.AgentTypeHybrid)
	disabledLead := fixture.createAgent(t, "disabled-lead", model.AgentTypeLeadMining)
	disabledProfile := fixture.createAgent(t, "disabled-profile", model.AgentTypeCustomerProfile)
	for _, id := range []uint{disabledReply, disabledLead, disabledProfile} {
		if err := fixture.agents.UpdateStatus(fixture.ctx, id, 0); err != nil {
			t.Fatalf("停用智能体 %d 失败 %v", id, err)
		}
	}
	otherTenant := fixture
	otherTenant.ctx = tenant.WithTenantID(fixture.ctx, bindingTenantID+1)
	foreignReply := otherTenant.createAgent(t, "foreign-reply", model.AgentTypeSales)
	deletedProfile := fixture.createAgent(t, "deleted-profile", model.AgentTypeCustomerProfile)
	if err := fixture.agents.Delete(fixture.ctx, deletedProfile); err != nil {
		t.Fatalf("预置已删除的画像智能体失败 %v", err)
	}
	on := true
	for _, testCase := range []struct {
		name  string
		input dto.ChannelAccountSave
	}{
		{"group-reply-missing", dto.ChannelAccountSave{GroupReplyEnabled: &on}},
		{"private-reply-missing", dto.ChannelAccountSave{PrivateReplyEnabled: &on}},
		{"group-lead-missing", dto.ChannelAccountSave{GroupLeadEnabled: &on}},
		{"private-lead-missing", dto.ChannelAccountSave{PrivateLeadEnabled: &on}},
		{"group-profile-missing", dto.ChannelAccountSave{GroupProfileEnabled: &on}},
		{"private-profile-missing", dto.ChannelAccountSave{PrivateProfileEnabled: &on}},
		{"zero-id", dto.ChannelAccountSave{PrivateReplyEnabled: &on, AutoReplyAgentID: ptrUint(0)}},
		{"unknown-id", dto.ChannelAccountSave{GroupLeadEnabled: &on, LeadMiningAgentID: ptrUint(999999)}},
		{"deleted-profile", dto.ChannelAccountSave{PrivateProfileEnabled: &on, CustomerProfileAgentID: &deletedProfile}},
		{"other-tenant", dto.ChannelAccountSave{GroupReplyEnabled: &on, AutoReplyAgentID: &foreignReply}},
		{"reply-disabled", dto.ChannelAccountSave{PrivateReplyEnabled: &on, AutoReplyAgentID: &disabledReply}},
		{"lead-disabled", dto.ChannelAccountSave{GroupLeadEnabled: &on, LeadMiningAgentID: &disabledLead}},
		{"profile-disabled", dto.ChannelAccountSave{PrivateProfileEnabled: &on, CustomerProfileAgentID: &disabledProfile}},
		{"reply-wrong-type", dto.ChannelAccountSave{GroupReplyEnabled: &on, AutoReplyAgentID: &lead}},
		{"lead-wrong-type", dto.ChannelAccountSave{PrivateLeadEnabled: &on, LeadMiningAgentID: &profile}},
		{"profile-wrong-type", dto.ChannelAccountSave{GroupProfileEnabled: &on, CustomerProfileAgentID: &reply}},
		{"invalid-second-policy", dto.ChannelAccountSave{GroupReplyEnabled: &on, AutoReplyAgentID: &reply, PrivateProfileEnabled: &on}},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			input := testCase.input
			input.GroupCode = fixture.groupCode
			input.Name = "拒绝保存[" + testCase.name + "]"
			t.Run("Create", func(t *testing.T) {
				if _, err := fixture.accounts.Create(fixture.ctx, bindingTenantID, &input); !errors.Is(err, ErrChannelAccountInvalid) {
					t.Errorf("新建时应拒绝无效绑定，实际错误 %v", err)
				}
				rows, err := fixture.accounts.ListAccounts(fixture.ctx, repository.ChannelAccountListOptions{TenantID: bindingTenantID, Keyword: input.Name})
				if err != nil || len(rows) != 0 {
					t.Fatalf("拒绝后不应留下账号，实际 %d 行，错误 %v", len(rows), err)
				}
			})
			t.Run("Update", func(t *testing.T) {
				accountID := fixture.createAccount(t, dto.ChannelAccountSave{Name: "原账号"})
				if err := fixture.accounts.Update(fixture.ctx, bindingTenantID, accountID, &input); !errors.Is(err, ErrChannelAccountInvalid) {
					t.Errorf("更新时应拒绝无效绑定，实际错误 %v", err)
				}
				stored := fixture.detail(t, accountID)
				if stored.Name != "原账号" || stored.AutoReplyAgentID != nil || stored.LeadMiningAgentID != nil || stored.CustomerProfileAgentID != nil ||
					stored.GroupReplyEnabled || stored.PrivateReplyEnabled || stored.GroupLeadEnabled || stored.PrivateLeadEnabled || stored.GroupProfileEnabled || stored.PrivateProfileEnabled {
					t.Fatal("无效更新不应写入账号名称、策略或绑定")
				}
			})
		})
	}
}

func TestChannelAccountBinding_LegacyUnboundPolicyAllowsUnrelatedEdit(t *testing.T) {
	account := &model.ChannelAccount{ID: 41, TenantID: bindingTenantID, Name: "旧账号", PrivateReplyEnabled: true}
	accounts := &policyAccountRepository{account: account}
	service := &channelAccountService{repo: accounts}
	ctx := tenant.WithTenantID(context.Background(), bindingTenantID)
	edit := dto.ChannelAccountSave{GroupCode: account.GroupCode, Name: "改名后"}
	if err := service.Update(ctx, bindingTenantID, account.ID, &edit); err != nil {
		t.Fatalf("旧账号缺少绑定时仍应允许改名，实际错误 %v", err)
	}
	if accounts.updates["name"] != edit.Name {
		t.Fatalf("期望写入名称 %s，实际 %v", edit.Name, accounts.updates["name"])
	}
	if _, changed := accounts.updates["private_reply_enabled"]; changed {
		t.Fatal("只改名称不应覆盖旧策略开关")
	}
}

func TestChannelAccountBinding_LegacyEditPreservesPoliciesAndBindings(t *testing.T) {
	fixture := newChannelBindingFixture(t)
	reply := fixture.createAgent(t, "sales", model.AgentTypeSales)
	lead := fixture.createAgent(t, "lead", model.AgentTypeLeadMining)
	profile := fixture.createAgent(t, "profile", model.AgentTypeCustomerProfile)
	on := true
	input := dto.ChannelAccountSave{
		GroupCode: fixture.groupCode, Name: "原账号",
		AutoReplyAgentID: &reply, LeadMiningAgentID: &lead, CustomerProfileAgentID: &profile,
		GroupReplyEnabled: &on, PrivateLeadEnabled: &on, GroupProfileEnabled: &on,
	}
	accountID := fixture.createAccount(t, input)
	for _, replyType := range []model.AgentType{model.AgentTypeCustomerService, model.AgentTypeHybrid} {
		replacement := fixture.createAgent(t, string(replyType), replyType)
		input.AutoReplyAgentID = &replacement
		if err := fixture.accounts.Update(fixture.ctx, bindingTenantID, accountID, &input); err != nil {
			t.Fatalf("合法 %s 回复绑定应允许保存，实际错误 %v", replyType, err)
		}
		if current := fixture.detail(t, accountID).AutoReplyAgentID; current == nil || *current != replacement {
			t.Fatalf("换绑后应使用 %s 智能体 %d", replyType, replacement)
		}
	}
	if err := fixture.agents.UpdateStatus(fixture.ctx, lead, 0); err != nil {
		t.Fatalf("停用旧绑定智能体失败 %v", err)
	}
	legacy := dto.ChannelAccountSave{GroupCode: fixture.groupCode, Name: "改名后", Remark: "只改普通属性"}
	if err := fixture.accounts.Update(fixture.ctx, bindingTenantID, accountID, &legacy); err != nil {
		t.Fatalf("未提交策略的旧版编辑应允许保存，实际错误 %v", err)
	}
	stored := fixture.detail(t, accountID)
	if stored.Name != legacy.Name || stored.Remark != legacy.Remark || !stored.GroupReplyEnabled || !stored.PrivateLeadEnabled || !stored.GroupProfileEnabled ||
		stored.AutoReplyAgentID == nil || *stored.AutoReplyAgentID != *input.AutoReplyAgentID || stored.LeadMiningAgentID == nil || *stored.LeadMiningAgentID != lead ||
		stored.CustomerProfileAgentID == nil || *stored.CustomerProfileAgentID != profile {
		t.Fatal("旧版编辑应写入名称和备注并保留三类策略及原绑定")
	}
	if err := fixture.accounts.Update(fixture.ctx, bindingTenantID, accountID, &input); !errors.Is(err, ErrChannelAccountInvalid) {
		t.Fatalf("再次显式启用时应拒绝已停用的旧绑定，实际错误 %v", err)
	}
}

func TestChannelAccountBinding_ManagedUpdateChecksStoredAgent(t *testing.T) {
	fixture := newChannelBindingFixture(t)
	managed := NewChannelAccountManageServiceWithRepositories(repository.NewChannelAccountRepositoryWithDB(fixture.database), nil, fixture.agents)
	accountID := fixture.createAccount(t, dto.ChannelAccountSave{Name: "未绑定账号"})
	on := true
	policy := ChannelAccountManagedSave{PrivateLeadEnabled: &on}
	if err := managed.UpdateManaged(fixture.ctx, bindingTenantID, accountID, &policy); !errors.Is(err, ErrChannelAccountInvalid) {
		t.Fatalf("管理面无绑定时不能启用线索策略，实际错误 %v", err)
	}
	if fixture.detail(t, accountID).PrivateLeadEnabled {
		t.Fatal("管理面拒绝后线索策略应保持关闭")
	}
	lead := fixture.createAgent(t, "lead", model.AgentTypeLeadMining)
	boundID := fixture.createAccount(t, dto.ChannelAccountSave{Name: "已绑定账号", LeadMiningAgentID: &lead})
	if err := managed.UpdateManaged(fixture.ctx, bindingTenantID, boundID, &policy); err != nil {
		t.Fatalf("管理面应允许启用已绑定的线索策略，实际错误 %v", err)
	}
	if !fixture.detail(t, boundID).PrivateLeadEnabled {
		t.Fatal("管理面启用的线索策略未保存")
	}
}
