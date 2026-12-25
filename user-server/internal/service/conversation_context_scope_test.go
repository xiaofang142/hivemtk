package service

import (
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
)

func TestResolveConversationContextID_GlobalChannelCatalog(t *testing.T) {
	db := testutil.NewTestDB(t, &model.ChannelGroup{}, &model.ChannelAccount{})
	if err := db.Create(&model.ChannelGroup{
		ID: 13, TenantID: 0, Code: "tiktok", Name: "TikTok", Enabled: true,
	}).Error; err != nil {
		t.Fatalf("种全局渠道分组失败: %v", err)
	}
	if err := db.Create(&model.ChannelAccount{
		ID: 1, TenantID: 1, GroupCode: "tiktok", Name: "tiktok-acc", Status: 1, DataScope: "{}",
	}).Error; err != nil {
		t.Fatalf("种渠道账号失败: %v", err)
	}

	ctx := tenant.WithTenantID(customEditionTestCtx(), 1)
	got, err := resolveConversationContextID(ctx, 1, "conv-1", []ConversationContextScope{{GroupCode: "tiktok"}})
	if err != nil {
		t.Fatalf("全局渠道目录应可解析，实际 err=%v", err)
	}
	want, _ := resolveConversationContextID(ctx, 1, "conv-1", []ConversationContextScope{{GroupCode: "tiktok"}})
	if got == "" || got != want {
		t.Fatalf("上下文键不稳定: got=%q want=%q", got, want)
	}
}
