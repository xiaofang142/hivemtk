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

func TestAccountMessageGate_AccountStates(t *testing.T) {
	ctx := tenant.WithTenantID(context.Background(), 1)
	scope := AccountMessageScope{Namespace: AccountNamespaceChannel, Platform: "qq", AccountID: "10"}
	cases := []struct {
		name    string
		account *model.ChannelAccount
		err     error
		want    bool
	}{
		{"unmapped", nil, ErrChannelIdentityLegacyUnmatched, false},
		{"lookup_failed", nil, context.DeadlineExceeded, false},
		{"account_disabled", &model.ChannelAccount{ID: 10, TenantID: 1, Status: 0, AutoReplyAgentID: uintPtr(9), PrivateReplyEnabled: true}, nil, false},
		{"agent_missing", &model.ChannelAccount{ID: 10, TenantID: 1, Status: 1, PrivateReplyEnabled: true}, nil, false},
		{"agent_zero", &model.ChannelAccount{ID: 10, TenantID: 1, Status: 1, AutoReplyAgentID: uintPtr(0), PrivateReplyEnabled: true}, nil, false},
		{"switch_disabled", &model.ChannelAccount{ID: 10, TenantID: 1, Status: 1, AutoReplyAgentID: uintPtr(9)}, nil, false},
		{"enabled", &model.ChannelAccount{ID: 10, TenantID: 1, Status: 1, AutoReplyAgentID: uintPtr(9), PrivateReplyEnabled: true}, nil, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			gate := &AccountMessageGate{resolve: func(context.Context, AccountMessageScope) (*model.ChannelAccount, error) { return tc.account, tc.err }}
			got, err := gate.Decide(ctx, scope, AccountMessageReply)
			if got.Enabled != tc.want || !errors.Is(err, tc.err) {
				t.Fatalf("decision=%+v error=%v want=%v/%v", got, err, tc.want, tc.err)
			}
		})
	}
}

func TestAccountMessageGate_ProductionRepositoryUnavailableFailsClosed(t *testing.T) {
	previousDB := db.GetDB()
	db.SetTestDB(nil)
	t.Cleanup(func() { db.SetTestDB(previousDB) })

	ctx := tenant.WithTenantID(context.Background(), 1)
	decision, err := NewAccountMessageGate().Decide(ctx, AccountMessageScope{Namespace: AccountNamespaceChannel, Platform: "qq", AccountID: "10"}, AccountMessageReply)
	if err == nil || decision.Enabled {
		t.Fatalf("repository unavailable: decision=%+v error=%v", decision, err)
	}

	if enabled := (&AutoReplyService{}).EnabledForAccount(ctx, 10); enabled {
		t.Fatalf("数字账号入口的仓储不可用必须关闭模块，实际 enabled=true")
	}
}

func TestAccountMessageGate_ResolverFailuresAndCanonicalIdentity(t *testing.T) {
	ctx := tenant.WithTenantID(context.Background(), 1)
	scope := AccountMessageScope{Namespace: AccountNamespaceChannel, Platform: "qq", AccountID: "10", CanonicalAccountID: 10}
	for _, lookupErr := range []error{ErrChannelIdentityLegacyUnmatched, ErrChannelIdentityUnresolved, ErrChannelIdentityAmbiguous, errors.New("lookup failed")} {
		gate := &AccountMessageGate{resolve: func(context.Context, AccountMessageScope) (*model.ChannelAccount, error) { return nil, lookupErr }}
		got, err := gate.Decide(ctx, scope, AccountMessageReply)
		if got.Enabled || !errors.Is(err, lookupErr) {
			t.Fatalf("lookup error must fail closed: decision=%+v error=%v want=%v", got, err, lookupErr)
		}
	}
	for _, account := range []*model.ChannelAccount{nil, {ID: 11, TenantID: 1, Status: 1, AutoReplyAgentID: uintPtr(9), PrivateReplyEnabled: true}, {ID: 10, TenantID: 2, Status: 1, AutoReplyAgentID: uintPtr(9), PrivateReplyEnabled: true}} {
		gate := &AccountMessageGate{resolve: func(context.Context, AccountMessageScope) (*model.ChannelAccount, error) { return account, nil }}
		got, err := gate.Decide(ctx, scope, AccountMessageReply)
		if got.Enabled || !errors.Is(err, ErrChannelIdentityInvalid) {
			t.Fatalf("invalid canonical account accepted: account=%+v decision=%+v error=%v", account, got, err)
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
		if enabled := enabledForAccount(ctx, 10, repo); enabled {
			t.Fatalf("仓储不可用/查询失败/账号缺失时必须关闭，实际 enabled=true，repo=%+v", repo)
		}
	}
	account := &model.ChannelAccount{ID: 10, TenantID: 1, Status: 1, AutoReplyAgentID: uintPtr(9), PrivateReplyEnabled: true}
	if !enabledForAccount(ctx, 10, &moduleGateAccountRepoStub{available: true, account: account}) {
		t.Fatalf("明确启用的账号应通过数字账号入口")
	}
}

func TestAccountMessageGate_IndependentAgentBindings(t *testing.T) {
	ctx := tenant.WithTenantID(context.Background(), 1)
	scope := AccountMessageScope{Namespace: AccountNamespaceChannel, Platform: "qq", AccountID: "10"}
	for _, ids := range [][2]uint{{0, 0}, {9, 0}, {0, 8}, {9, 8}} {
		account := &model.ChannelAccount{ID: 10, TenantID: 1, Status: 1, AutoReplyAgentID: uintPtr(ids[0]), LeadMiningAgentID: uintPtr(ids[1]), PrivateReplyEnabled: true, PrivateLeadEnabled: true, PrivateLeadMessageThreshold: 2}
		gate := &AccountMessageGate{resolve: func(context.Context, AccountMessageScope) (*model.ChannelAccount, error) { return account, nil }}
		for i, agentID := range ids {
			module := []AccountMessageModule{AccountMessageReply, AccountMessageLead}[i]
			got, err := gate.Decide(ctx, scope, module)
			if err != nil || got.Enabled != (agentID != 0) || got.AgentID != agentID {
				t.Fatalf("bindings=%v module=%s decision=%+v error=%v", ids, module, got, err)
			}
		}
	}
}

func TestAutoReplyEnabledForAccountRejectsMissingTenantInMultiTenantMode(t *testing.T) {
	previous := tenant.CurrentMode()
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() { tenant.SetMode(previous) })

	account := &model.ChannelAccount{ID: 10, TenantID: 1, Status: 1, AutoReplyAgentID: uintPtr(9)}
	if enabledForAccount(context.Background(), 10, &moduleGateAccountRepoStub{available: true, account: account}) {
		t.Fatalf("多租户模式无租户上下文必须关闭数字账号入口")
	}
}

func uintPtr(value uint) *uint { return &value }
