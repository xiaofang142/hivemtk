package service

import (
	"context"
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/edition"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
)

// D-18 回归：管理面用全局预设渠道 ID 调 tenant-enabled 必须成功，
// 且关闭后 EnabledOptions 移除、重新打开后恢复。
func TestSetChannelEnabledForTenant_GlobalPreset(t *testing.T) {
	database := testutil.NewTestDB(t, &model.Channel{}, &model.SystemConfigKV{})
	var channelID uint
	if err := database.Raw(`INSERT INTO channels (tenant_id, name, code, type, enabled)
		VALUES (0, 'TikTok', 'tiktok', 'dm', true) RETURNING id`).Scan(&channelID).Error; err != nil {
		t.Fatal(err)
	}
	ctx := edition.WithContext(tenant.OnlyTenant(context.Background(), 1), edition.TypeOpensource)
	svc := NewChannelCatalogService()

	if err := svc.SetChannelEnabledForTenant(ctx, 1, channelID, false); err != nil {
		t.Fatalf("关闭全局预设渠道失败: %v", err)
	}
	opts, err := NewChannelService().EnabledOptions(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	for _, opt := range opts {
		if opt.Code == "tiktok" {
			t.Fatalf("关闭后不应出现在启用下拉: %+v", opts)
		}
	}
	if err := svc.SetChannelEnabledForTenant(ctx, 1, channelID, true); err != nil {
		t.Fatalf("重新打开全局预设渠道失败: %v", err)
	}
	opts, err = NewChannelService().EnabledOptions(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, opt := range opts {
		found = found || opt.Code == "tiktok"
	}
	if !found {
		t.Fatalf("重新打开后应恢复: %+v", opts)
	}
}
