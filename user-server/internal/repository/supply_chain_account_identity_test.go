package repository_test

import (
	"context"
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/repository"
)

func TestMessageHubRepository_SupplyChainCanonicalAccountIDResolvesPlatformNamespaceOnlyOnce(t *testing.T) {
	database := testutil.NewTestDB(t, &model.PlatformChannelAccount{}, &model.ChannelAccount{})
	ctx := tenant.OnlyTenant(context.Background(), 71)
	if err := database.Create(&model.PlatformChannelAccount{TenantID: 71, GroupCode: "feishu", PlatformAccountID: 8, ChannelAccountID: 23}).Error; err != nil {
		t.Fatal(err)
	}
	repository := repository.NewMessageHubRepositoryWithDB(database)
	canonical, valid, err := repository.SupplyChainCanonicalAccountID(ctx, 71, "feishu", "platform", "8")
	if err != nil || !valid || canonical != "23" {
		t.Fatalf("platform account 8 must map to channel account 23, got canonical=%q valid=%v err=%v", canonical, valid, err)
	}
	channelNative, valid, err := repository.SupplyChainCanonicalAccountID(ctx, 71, "feishu", "channel", "8")
	if err != nil || !valid || channelNative != "8" {
		t.Fatalf("channel namespace must stay explicit without guessing a mapping, got %q valid=%v err=%v", channelNative, valid, err)
	}
	if _, valid, err := repository.SupplyChainCanonicalAccountID(ctx, 71, "feishu", "platform", "9"); err != nil || valid {
		t.Fatalf("unmapped platform account must fail closed without error: valid=%v err=%v", valid, err)
	}
	if _, valid, err := repository.SupplyChainCanonicalAccountID(ctx, 71, "feishu", "platform", "default"); err != nil || valid {
		t.Fatalf("default account must be rejected: valid=%v err=%v", valid, err)
	}
}
