package service

import (
	"context"
	"errors"
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/db"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/repository"
)

type moduleGateAccountRepoStub struct {
	repository.ChannelAccountRepository
	available bool
	account   *model.ChannelAccount
	err       error
}

func (r *moduleGateAccountRepoStub) Available() bool { return r.available }
func (r *moduleGateAccountRepoStub) GetByID(context.Context, uint, uint) (*model.ChannelAccount, error) {
	return r.account, r.err
}

func TestAccountMessageGate_RepositoryUnavailableFailsClosed(t *testing.T) {
	previousDB := db.GetDB()
	db.SetTestDB(nil)
	t.Cleanup(func() { db.SetTestDB(previousDB) })
	ctx := tenant.WithTenantID(context.Background(), 1)
	scope := AccountMessageScope{Namespace: AccountNamespaceChannel, GroupCode: "qq", AccountID: "10"}
	decision, err := NewAccountMessageGate().Decide(ctx, scope, AccountMessageReply)
	if err == nil || decision.Enabled {
		t.Fatalf("仓储不可用必须关闭模块，实际 %+v，错误 %v", decision, err)
	}
	if (&AutoReplyService{}).EnabledForAccount(ctx, 10) {
		t.Fatal("数字账号入口的仓储不可用必须关闭模块")
	}
}

func TestAccountMessageGate_IdentityLookupFailuresRemainClosed(t *testing.T) {
	ctx := tenant.WithTenantID(context.Background(), 1)
	scope := AccountMessageScope{Namespace: AccountNamespaceChannel, GroupCode: "qq", AccountID: "10", CanonicalAccountID: 10}
	for _, tc := range []struct {
		name    string
		account *model.ChannelAccount
		err     error
	}{
		{"历史账号未匹配", nil, ErrChannelIdentityLegacyUnmatched},
		{"身份未确认", nil, ErrChannelIdentityUnresolved},
		{"身份歧义", nil, ErrChannelIdentityAmbiguous},
		{"查询失败", nil, errors.New("lookup failed")},
		{"账号消失", nil, nil},
		{"账号ID漂移", &model.ChannelAccount{ID: 11, TenantID: 1, Status: 1, AutoReplyAgentID: uintPtr(9), PrivateReplyEnabled: true}, nil},
		{"账号租户漂移", &model.ChannelAccount{ID: 10, TenantID: 2, Status: 1, AutoReplyAgentID: uintPtr(9), PrivateReplyEnabled: true}, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			gate := &AccountMessageGate{resolve: func(context.Context, AccountMessageScope) (*model.ChannelAccount, error) {
				return tc.account, tc.err
			}}
			decision, err := gate.Decide(ctx, scope, AccountMessageReply)
			if err == nil || decision.Enabled {
				t.Fatalf("身份不可验证时必须关闭，实际 %+v，错误 %v", decision, err)
			}
		})
	}
}

func TestAccountMessageGate_BindingsRemainIndependent(t *testing.T) {
	ctx := tenant.WithTenantID(context.Background(), 1)
	scope := AccountMessageScope{Namespace: AccountNamespaceChannel, GroupCode: "qq", AccountID: "10"}
	for _, ids := range [][2]uint{{0, 0}, {9, 0}, {0, 8}, {9, 8}} {
		account := &model.ChannelAccount{
			ID: 10, TenantID: 1, Status: 1,
			AutoReplyAgentID: uintPtr(ids[0]), LeadMiningAgentID: uintPtr(ids[1]),
			PrivateReplyEnabled: true, PrivateLeadEnabled: true, PrivateReplyMessageThreshold: 1,
			PrivateLeadMessageThreshold: 2,
		}
		gate := &AccountMessageGate{resolve: func(context.Context, AccountMessageScope) (*model.ChannelAccount, error) { return account, nil }}
		for i, module := range []AccountMessageModule{AccountMessageReply, AccountMessageLead} {
			decision, err := gate.Decide(ctx, scope, module)
			if err != nil || decision.Enabled != (ids[i] != 0) || decision.AgentID != ids[i] {
				t.Fatalf("两模块绑定必须独立生效，绑定=%v，模块=%s，决策=%+v，错误=%v", ids, module, decision, err)
			}
			account.Status = 0
			disabled, err := gate.Decide(ctx, scope, module)
			if err != nil || disabled.Enabled {
				t.Fatalf("停用账号必须关闭模块，实际 %+v，错误 %v", disabled, err)
			}
			account.Status = 1
		}
	}
}

func TestAutoReplyEnabledForAccountFailsClosedOnRepositoryFailure(t *testing.T) {
	ctx := tenant.WithTenantID(context.Background(), 1)
	for _, repo := range []*moduleGateAccountRepoStub{
		{available: false},
		{available: true, err: errors.New("lookup failed")},
		{available: true},
		{available: true, account: &model.ChannelAccount{ID: 11, TenantID: 1, Status: 1, AutoReplyAgentID: uintPtr(9)}},
		{available: true, account: &model.ChannelAccount{ID: 10, TenantID: 2, Status: 1, AutoReplyAgentID: uintPtr(9)}},
		{available: true, account: &model.ChannelAccount{ID: 10, TenantID: 1, Status: 0, AutoReplyAgentID: uintPtr(9)}},
		{available: true, account: &model.ChannelAccount{ID: 10, TenantID: 1, Status: 1}},
	} {
		if enabledForAccount(ctx, 10, repo) {
			t.Fatalf("仓储不可用、查询失败或账号缺失时必须关闭，实际仓储=%+v", repo)
		}
	}
	account := &model.ChannelAccount{ID: 10, TenantID: 1, Status: 1, AutoReplyAgentID: uintPtr(9), PrivateReplyEnabled: true}
	if !enabledForAccount(ctx, 10, &moduleGateAccountRepoStub{available: true, account: account}) {
		t.Fatal("明确启用的账号应通过数字账号入口")
	}
}

func TestAutoReplyEnabledForAccountRejectsMissingTenantInMultiTenantMode(t *testing.T) {
	previous := tenant.CurrentMode()
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() { tenant.SetMode(previous) })
	account := &model.ChannelAccount{ID: 10, TenantID: 1, Status: 1, AutoReplyAgentID: uintPtr(9)}
	if enabledForAccount(context.Background(), 10, &moduleGateAccountRepoStub{available: true, account: account}) {
		t.Fatal("多租户模式无租户上下文必须关闭数字账号入口")
	}
}

func uintPtr(value uint) *uint { return &value }
