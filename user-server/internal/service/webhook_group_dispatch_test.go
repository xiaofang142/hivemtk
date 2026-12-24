package service

import (
	"context"
	"errors"
	"strconv"
	"testing"

	"hivemtk-user/internal/model"
	_db "hivemtk-user/internal/pkg/db"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/repository"
)

func TestResolvedAccountMatchesWebhookChannel(t *testing.T) {
	cases := []struct {
		name     string
		resolved *ResolvedChannelAccount
		channel  WebhookChannel
		want     bool
	}{
		{"group matches legacy brand", &ResolvedChannelAccount{GroupCode: "sagex"}, ChannelDouyin, true},
		{"group matches group code", &ResolvedChannelAccount{GroupCode: "sagex"}, WebhookChannel("sagex"), true},
		{"group rejects other group", &ResolvedChannelAccount{GroupCode: "sagex"}, ChannelTelegram, false},
		{"legacy channel matches", &ResolvedChannelAccount{ChannelCode: "telegram", GroupCode: "telegram"}, ChannelTelegram, true},
		{"legacy channel code wins", &ResolvedChannelAccount{ChannelCode: "qq", GroupCode: "sagex"}, ChannelQQ, true},
		{"legacy channel rejects mismatch", &ResolvedChannelAccount{ChannelCode: "telegram", GroupCode: "telegram"}, ChannelSlack, false},
		{"legacy channel rejects same-group mismatch", &ResolvedChannelAccount{ChannelCode: "tiktok", GroupCode: "sagex"}, ChannelDouyin, false},
		{"nil resolved rejected", nil, ChannelTelegram, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := ResolvedAccountMatchesWebhookChannel(tc.resolved, tc.channel); got != tc.want {
				t.Fatalf("ResolvedAccountMatchesWebhookChannel()=%t want %t", got, tc.want)
			}
		})
	}
}

func TestGroupCodeByAccountIDSupportsGroupOnlyAndLegacyAccounts(t *testing.T) {
	database := testutil.NewTestDB(t, &model.ChannelGroup{}, &model.Channel{}, &model.ChannelAccount{})
	_db.SetTestDB(database)
	t.Cleanup(func() { _db.SetTestDB(nil) })
	ctx := context.Background()
	channel := model.Channel{TenantID: 1, Name: "telegram", Code: "telegram", Type: "dm", Enabled: true}
	if err := database.WithContext(ctx).Create(&channel).Error; err != nil {
		t.Fatalf("seed channel: %v", err)
	}
	groupAccount := model.ChannelAccount{
		TenantID: 1, Name: "group account", GroupCode: "test_group_dispatch_914",
		IdentifyCode: "cid_group_dispatch_914", Status: 1, DataScope: "{}", OwnerUserIDs: model.JSONStrings{},
	}
	legacyAccount := model.ChannelAccount{
		TenantID: 1, ChannelID: channel.ID, Name: "legacy account",
		IdentifyCode: "cid_legacy_dispatch_914", Status: 1, DataScope: "{}", OwnerUserIDs: model.JSONStrings{},
	}
	for _, account := range []*model.ChannelAccount{&groupAccount, &legacyAccount} {
		if err := database.WithContext(ctx).Create(account).Error; err != nil {
			t.Fatalf("seed account: %v", err)
		}
	}
	resolver := NewChannelResolverWithRepos(
		repository.NewChannelAccountRepository(),
		repository.NewChannelRepository(),
	)
	got, err := resolver.GroupCodeByAccountID(ctx, groupAccount.ID)
	if err != nil || got != "test_group_dispatch_914" {
		t.Fatalf("group-only GroupCodeByAccountID=%q err=%v", got, err)
	}
	got, err = resolver.GroupCodeByAccountID(ctx, legacyAccount.ID)
	if err != nil || got != "telegram" {
		t.Fatalf("legacy GroupCodeByAccountID=%q err=%v", got, err)
	}
	if _, err := resolver.GroupCodeByAccountID(ctx, 999999); !errors.Is(err, ErrChannelIdentityUnresolved) {
		t.Fatalf("unknown account error=%v", err)
	}
}

func TestDispatchToChannelPrefersGroupAdapter(t *testing.T) {
	database := testutil.NewTestDB(t, &model.ChannelGroup{}, &model.Channel{}, &model.ChannelAccount{})
	_db.SetTestDB(database)
	t.Cleanup(func() { _db.SetTestDB(nil) })
	ctx := context.Background()
	account := model.ChannelAccount{
		TenantID: 1, Name: "group dispatch account", GroupCode: "test_group_priority_914",
		IdentifyCode: "cid_group_priority_914", Status: 1, DataScope: "{}", OwnerUserIDs: model.JSONStrings{},
	}
	if err := database.WithContext(ctx).Create(&account).Error; err != nil {
		t.Fatalf("seed account: %v", err)
	}
	groupCode := "test_group_priority_914"
	previous, existed := webhookInboundGroupAdapters[groupCode]
	webhookInboundGroupAdapters[groupCode] = func(*WebhookService, context.Context, WebhookChannel, string, *ParsedPayload, []byte, map[string]string) (*model.MessageHub, *tgDispatchExtra, error) {
		return &model.MessageHub{MsgID: "group-adapter-hit"}, nil, nil
	}
	t.Cleanup(func() {
		if existed {
			webhookInboundGroupAdapters[groupCode] = previous
			return
		}
		delete(webhookInboundGroupAdapters, groupCode)
	})
	service := &WebhookService{platformMappings: repository.NewPlatformChannelAccountRepository()}
	hub, extra, err := service.dispatchToChannel(ctx, ChannelTelegram, strconv.FormatUint(uint64(account.ID), 10), &ParsedPayload{}, nil, nil)
	if err != nil || hub == nil || hub.MsgID != "group-adapter-hit" || extra != nil {
		t.Fatalf("group adapter dispatch hub=%+v extra=%+v err=%v", hub, extra, err)
	}
}
