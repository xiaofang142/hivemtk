package service

import (
	"context"
	"testing"

	"hivemtk-user/internal/dto"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/edition"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/repository"
)

// D-07/D-14 回归：管理面渠道目录必须返回全局预设模板，并展示本租户启停状态；
// 开源版仍过滤国内渠道。
func TestChannelMasterList_IncludesGlobalPresetsWithTenantState(t *testing.T) {
	database := testutil.NewTestDB(t, &model.Channel{}, &model.SystemConfigKV{})
	if err := database.Exec(`INSERT INTO channels (tenant_id, name, code, type, enabled) VALUES
		(0, 'TikTok', 'tiktok', 'dm', true),
		(0, '企业微信', 'wecom', 'group', true)`).Error; err != nil {
		t.Fatalf("seed channels: %v", err)
	}
	svc := &channelMasterService{
		repo:       repository.NewChannelRepositoryWithDB(database),
		presetRepo: repository.NewChannelPresetStateRepositoryWithDB(database),
	}
	ctx := edition.WithContext(context.Background(), edition.TypeOpensource)
	rows, err := svc.List(ctx, 1, dto.ChannelListQuery{})
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(rows) != 1 || rows[0].Code != "tiktok" {
		t.Fatalf("应返回非国内预设 tiktok（wecom 被版本门过滤），got=%+v", rows)
	}
	if !rows[0].Enabled {
		t.Fatalf("默认应启用: %+v", rows[0])
	}
	// 租户 KV 关闭后列表仍需出现该渠道，但 enabled=false（否则停用后无法恢复）。
	if err := repository.NewChannelPresetStateRepositoryWithDB(database).Set(ctx, 1, "tiktok", "0"); err != nil {
		t.Fatalf("set preset state: %v", err)
	}
	rows, err = svc.List(ctx, 1, dto.ChannelListQuery{})
	if err != nil {
		t.Fatalf("List after disable: %v", err)
	}
	if len(rows) != 1 || rows[0].Code != "tiktok" || rows[0].Enabled {
		t.Fatalf("停用后仍应列出且 enabled=false，got=%+v", rows)
	}
	// enabled=true 过滤必须与租户状态一致。
	on := true
	rows, err = svc.List(ctx, 1, dto.ChannelListQuery{Enabled: &on})
	if err != nil {
		t.Fatalf("List enabled filter: %v", err)
	}
	if len(rows) != 0 {
		t.Fatalf("租户停用后 enabled=true 过滤应为空，got=%+v", rows)
	}
}
