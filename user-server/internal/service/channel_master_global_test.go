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
	// wecom 与 feishu 属公开支持的国内渠道，不在开源版的隐藏集合内
	// （edition.domesticChannelCodes 注释即口径），因此两条预设都应返回。
	if len(rows) != 2 {
		t.Fatalf("应返回 tiktok 与 wecom 两条预设，got=%+v", rows)
	}
	codes := map[string]bool{rows[0].Code: true, rows[1].Code: true}
	if !codes["tiktok"] || !codes["wecom"] {
		t.Fatalf("预设应含 tiktok 与 wecom，got=%+v", rows)
	}
	if !rows[0].Enabled {
		t.Fatalf("默认应启用: %+v", rows[0])
	}
	if err := repository.NewChannelPresetStateRepositoryWithDB(database).Set(ctx, 1, "tiktok", "0"); err != nil {
		t.Fatalf("set preset state: %v", err)
	}
	rows, err = svc.List(ctx, 1, dto.ChannelListQuery{})
	if err != nil {
		t.Fatalf("List after disable: %v", err)
	}
	if len(rows) != 2 {
		t.Fatalf("停用后仍应列出两条预设，got=%+v", rows)
	}
	for _, row := range rows {
		if row.Code == "tiktok" {
			if row.Enabled {
				t.Fatalf("租户停用 tiktok 后该行 enabled 应为 false，got=%+v", row)
			}
		} else if !row.Enabled {
			t.Fatalf("未停用的 %s 应保持 enabled=true，got=%+v", row.Code, row)
		}
	}
	on := true
	rows, err = svc.List(ctx, 1, dto.ChannelListQuery{Enabled: &on})
	if err != nil {
		t.Fatalf("List enabled filter: %v", err)
	}
	// enabled=true 过滤后只剩未被停用的那条（wecom）。
	if len(rows) != 1 || rows[0].Code != "wecom" {
		t.Fatalf("租户停用 tiktok 后 enabled=true 过滤应只剩 wecom，got=%+v", rows)
	}
}
