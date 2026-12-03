package service

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
)

func TestAccountMessageGate_LegacyHelpersFailClosed(t *testing.T) {
	gate := &AccountMessageGate{resolve: func(context.Context, AccountMessageScope) (*model.ChannelAccount, error) {
		return nil, ErrChannelIdentityLegacyUnmatched
	}}
	decision, err := gate.Decide(tenant.WithTenantID(context.Background(), 7), AccountMessageScope{Namespace: AccountNamespaceChannel, Platform: "qq", AccountID: "missing"}, AccountMessageReply)
	if !errors.Is(err, ErrChannelIdentityLegacyUnmatched) || decision.Enabled {
		t.Fatalf("unmapped account must fail closed: %+v %v", decision, err)
	}
	account := &model.ChannelAccount{ID: 41, TenantID: 7, Status: 1, AutoReplyAgentID: uintPtr(9)}
	repo := &moduleGateAccountRepoStub{available: true, account: account}
	ctx := tenant.WithTenantID(context.Background(), 7)
	if enabledForAccount(ctx, 41, repo) {
		t.Fatal("binding without conversation switch must remain disabled")
	}
	account.PrivateReplyEnabled = true
	if !enabledForAccount(ctx, 41, repo) {
		t.Fatal("explicit enabled private reply must pass")
	}
	if enabledForAccount(context.Background(), 41, repo) {
		t.Fatal("missing tenant must fail closed")
	}
}

func TestAccountMessageGate_UsesIndependentReplyThresholds(t *testing.T) {
	ctx := tenant.WithTenantID(context.Background(), 7)
	var account model.ChannelAccount
	if err := json.Unmarshal([]byte(`{"id":41,"tenant_id":7,"status":1,"auto_reply_agent_id":9,"group_reply_enabled":true,"group_reply_message_threshold":4,"private_reply_enabled":true,"private_reply_message_threshold":7}`), &account); err != nil {
		t.Fatal(err)
	}
	gate := &AccountMessageGate{resolve: func(context.Context, AccountMessageScope) (*model.ChannelAccount, error) {
		return &account, nil
	}}
	for _, testCase := range []struct {
		name      string
		isGroup   bool
		threshold int
	}{
		{name: "group", isGroup: true, threshold: 4},
		{name: "private", threshold: 7},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			decision, err := gate.Decide(ctx, AccountMessageScope{
				Namespace: AccountNamespaceChannel, Platform: "qq", AccountID: "41", IsGroup: testCase.isGroup,
			}, AccountMessageReply)
			if err != nil || !decision.Enabled || decision.Threshold != testCase.threshold {
				t.Fatalf("decision=%+v err=%v want enabled threshold=%d", decision, err, testCase.threshold)
			}
		})
	}
}

func TestAccountMessageGate_IndependentConversationPolicies(t *testing.T) {
	ctx := tenant.WithTenantID(context.Background(), 7)
	for mask := 0; mask < 16; mask++ {
		account := &model.ChannelAccount{
			ID: 41, TenantID: 7, ChannelID: 3, Status: 1,
			AutoReplyAgentID: uintPtr(9), LeadMiningAgentID: uintPtr(8),
			GroupReplyEnabled: mask&1 != 0, GroupLeadEnabled: mask&2 != 0,
			PrivateReplyEnabled: mask&4 != 0, PrivateLeadEnabled: mask&8 != 0,
			GroupReplyMessageThreshold: 1, PrivateReplyMessageThreshold: 1,
			GroupLeadMessageThreshold: 20, PrivateLeadMessageThreshold: 2,
		}
		gate := &AccountMessageGate{resolve: func(context.Context, AccountMessageScope) (*model.ChannelAccount, error) { return account, nil }}
		for _, group := range []bool{false, true} {
			for _, module := range []AccountMessageModule{AccountMessageReply, AccountMessageLead} {
				scope := AccountMessageScope{Namespace: AccountNamespaceChannel, Platform: "qq", AccountID: "41", IsGroup: group}
				got, err := gate.Decide(ctx, scope, module)
				if err != nil {
					t.Fatal(err)
				}
				want, threshold := account.PrivateReplyEnabled, 1
				if group {
					want = account.GroupReplyEnabled
				}
				if module == AccountMessageLead {
					want, threshold = account.PrivateLeadEnabled, 2
					if group {
						want, threshold = account.GroupLeadEnabled, 20
					}
				}
				if got.Enabled != want || got.Threshold != threshold {
					t.Fatalf("mask=%d group=%v module=%s: decision=%+v want=%v/%d", mask, group, module, got, want, threshold)
				}
			}
		}
	}
}

func TestAccountMessageGate_RequiresExplicitVerifiedIdentity(t *testing.T) {
	ctx := tenant.WithTenantID(context.Background(), 7)
	base := AccountMessageScope{Namespace: AccountNamespaceChannel, Platform: "qq", AccountID: "41"}
	account := &model.ChannelAccount{ID: 41, TenantID: 7, Status: 1, AutoReplyAgentID: uintPtr(9), PrivateReplyEnabled: true,
		GroupReplyMessageThreshold: 1, PrivateReplyMessageThreshold: 1}
	for _, tc := range []struct {
		name    string
		scope   AccountMessageScope
		account *model.ChannelAccount
		err     error
	}{
		{"missing_namespace", AccountMessageScope{Platform: "qq", AccountID: "41"}, account, nil},
		{"missing_platform", AccountMessageScope{Namespace: AccountNamespaceChannel, AccountID: "41"}, account, nil},
		{"foreign_tenant", base, &model.ChannelAccount{ID: 41, TenantID: 8, Status: 1, AutoReplyAgentID: uintPtr(9), PrivateReplyEnabled: true}, nil},
		{"canonical_conflict", AccountMessageScope{Namespace: AccountNamespaceChannel, Platform: "qq", AccountID: "41", CanonicalAccountID: 42}, account, nil},
		{"lookup_error", base, nil, errors.New("offline")},
		{"unmapped", base, nil, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			gate := &AccountMessageGate{resolve: func(context.Context, AccountMessageScope) (*model.ChannelAccount, error) { return tc.account, tc.err }}
			got, err := gate.Decide(ctx, tc.scope, AccountMessageReply)
			if err == nil || got.Enabled {
				t.Fatalf("unverified identity accepted: %+v %v", got, err)
			}
		})
	}
	for _, mutate := range []func(*model.ChannelAccount){
		func(a *model.ChannelAccount) { a.Status = 0 },
		func(a *model.ChannelAccount) { a.AutoReplyAgentID = nil },
		func(a *model.ChannelAccount) { a.AutoReplyAgentID = uintPtr(0) },
		func(a *model.ChannelAccount) { a.PrivateReplyEnabled = false },
	} {
		copy := *account
		mutate(&copy)
		gate := &AccountMessageGate{resolve: func(context.Context, AccountMessageScope) (*model.ChannelAccount, error) { return &copy, nil }}
		got, err := gate.Decide(ctx, base, AccountMessageReply)
		if err != nil || got.Enabled {
			t.Fatalf("disabled account accepted: %+v %v", got, err)
		}
	}
}

func TestAccountMessageGate_PreservesNamespaceAndPlatform(t *testing.T) {
	ctx := tenant.WithTenantID(context.Background(), 7)
	var seen []AccountMessageScope
	gate := &AccountMessageGate{resolve: func(_ context.Context, scope AccountMessageScope) (*model.ChannelAccount, error) {
		seen = append(seen, scope)
		id := uint(41)
		if scope.Namespace == AccountNamespacePlatform {
			id = 91
		}
		if scope.Platform == "feishu" {
			id = 92
		}
		return &model.ChannelAccount{ID: id, TenantID: 7, Status: 1, AutoReplyAgentID: uintPtr(9), PrivateReplyEnabled: id == 41,
			GroupReplyMessageThreshold: 1, PrivateReplyMessageThreshold: 1}, nil
	}}
	for _, scope := range []AccountMessageScope{
		{Namespace: AccountNamespaceChannel, Platform: "qq", AccountID: "41"},
		{Namespace: AccountNamespacePlatform, Platform: "qq", AccountID: "41"},
		{Namespace: AccountNamespacePlatform, Platform: "feishu", AccountID: "41"},
	} {
		got, err := gate.Decide(ctx, scope, AccountMessageReply)
		if err != nil {
			t.Fatal(err)
		}
		if got.Enabled != (scope.Namespace == AccountNamespaceChannel) {
			t.Fatalf("identity collision: %+v", got)
		}
	}
	if len(seen) != 3 || seen[1].Namespace != AccountNamespacePlatform || seen[2].Platform != "feishu" {
		t.Fatalf("identity lost: %+v", seen)
	}
}
