package service

import (
	"context"
	"testing"

	"hivemtk-user/internal/dto"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/edition"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/repository"
)

func TestChannelGroupServiceList_AppliesTenantStateFilters(t *testing.T) {
	database := testutil.NewTestDB(t, &model.ChannelGroup{}, &model.SystemConfigKV{})
	groups := []model.ChannelGroup{
		{TenantID: 0, Code: "telegram", Name: "Telegram", Enabled: true, SortOrder: 1},
		{TenantID: 0, Code: "wecom", Name: "企业微信", Enabled: true, SortOrder: 2},
	}
	for i := range groups {
		if err := database.WithContext(tenant.WithSystemScope(context.Background())).Create(&groups[i]).Error; err != nil {
			t.Fatalf("seed group %d: %v", i, err)
		}
	}
	svc := NewChannelGroupServiceWithDeps(
		repository.NewChannelGroupRepositoryWithDB(database),
		repository.NewChannelGroupStateRepositoryWithDB(database),
	)
	tenantCtx := tenant.WithTenantID(context.Background(), 18)
	ctx := edition.WithContext(tenantCtx, edition.TypeOpensource)
	rows, err := svc.List(ctx, 18, "", nil)
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(rows) != 2 {
		t.Fatalf("应返回 telegram 与 wecom 两条分组，got=%+v", rows)
	}
	codes := map[string]bool{rows[0].GroupCode: true, rows[1].GroupCode: true}
	if !codes["telegram"] || !codes["wecom"] {
		t.Fatalf("分组应含 telegram 与 wecom，got=%+v", rows)
	}
	if !rows[0].Enabled {
		t.Fatalf("默认应启用: %+v", rows[0])
	}
	if err := repository.NewChannelGroupStateRepositoryWithDB(database).Set(ctx, 18, "telegram", "0"); err != nil {
		t.Fatalf("set group state: %v", err)
	}
	rows, err = svc.List(ctx, 18, "", nil)
	if err != nil {
		t.Fatalf("List after disable: %v", err)
	}
	if len(rows) != 2 {
		t.Fatalf("停用后仍应列出两条分组，got=%+v", rows)
	}
	for _, row := range rows {
		if row.GroupCode == "telegram" {
			if row.Enabled {
				t.Fatalf("租户停用 telegram 后该行 enabled 应为 false，got=%+v", row)
			}
		} else if !row.Enabled {
			t.Fatalf("未停用的 %s 应保持 enabled=true，got=%+v", row.GroupCode, row)
		}
	}
	on := true
	rows, err = svc.List(ctx, 18, "", &on)
	if err != nil {
		t.Fatalf("List enabled filter: %v", err)
	}
	if len(rows) != 1 || rows[0].GroupCode != "wecom" {
		t.Fatalf("租户停用 telegram 后 enabled=true 过滤应只剩 wecom，got=%+v", rows)
	}
	off := false
	rows, err = svc.List(ctx, 18, "TEL", &off)
	if err != nil || len(rows) != 1 || rows[0].GroupCode != "telegram" {
		t.Fatalf("停用筛选应匹配租户设置: %+v, %v", rows, err)
	}
	options, err := svc.ListOptions(ctx, 18, dto.ChannelListQuery{Enabled: &on})
	if err != nil || len(options) != 1 || options[0].Code != "wecom" {
		t.Fatalf("租户启停应进入下拉选项: %+v, %v", options, err)
	}
	ctx19 := edition.WithContext(tenant.WithTenantID(context.Background(), 19), edition.TypeOpensource)
	rows, err = svc.List(ctx19, 19, "", &on)
	if err != nil || len(rows) != 2 {
		t.Fatalf("另一租户不应受停用状态影响: %+v, %v", rows, err)
	}
	if enabled, err := svc.IsEnabledForTenant(ctx19, 19, "telegram"); err != nil || !enabled {
		t.Fatalf("另一租户 telegram 应保持启用: enabled=%v err=%v", enabled, err)
	}
	if rows, err := svc.List(context.Background(), 0, "", nil); err == nil || len(rows) != 0 {
		t.Fatalf("拒绝缺少租户的查询: %+v, %v", rows, err)
	}
}
