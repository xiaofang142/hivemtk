package service

import (
	"context"
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
)

func TestResolveConversationContextID_GlobalChannelCatalog(t *testing.T) {
	db := testutil.NewTestDB(t, &model.Channel{}, &model.ChannelAccount{})
	if err := db.Create(&model.Channel{
		ID: 13, TenantID: 0, Code: "tiktok", Name: "TikTok", Type: "dm", Enabled: true,
	}).Error; err != nil {
		t.Fatalf("种全局渠道失败: %v", err)
	}
	if err := db.Model(&model.Channel{}).Where("id = ?", 13).Update("tenant_id", 0).Error; err != nil {
		t.Fatalf("置全局租户失败: %v", err)
	}
	if err := db.Create(&model.ChannelAccount{
		ID: 1, TenantID: 1, ChannelID: 13, Name: "tiktok-acc", Status: 1, DataScope: "{}",
	}).Error; err != nil {
		t.Fatalf("种渠道账号失败: %v", err)
	}

	ctx := tenant.WithTenantID(context.Background(), 1)
	got, err := resolveConversationContextID(ctx, 1, "conv-1", []ConversationContextScope{{Platform: "tiktok"}})
	if err != nil {
		t.Fatalf("全局渠道目录应可解析，实际 err=%v", err)
	}
	want, _ := resolveConversationContextID(ctx, 1, "conv-1", []ConversationContextScope{{Platform: "tiktok"}})
	if got == "" || got != want {
		t.Fatalf("上下文键不稳定: got=%q want=%q", got, want)
	}
}
