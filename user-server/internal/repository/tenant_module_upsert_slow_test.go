package repository

import (
	"context"
	"reflect"
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
)

// TestTenantModuleWriteTenantID 钉住慢路径每行租户解析的五条语义（纯内存，不连库）。
//
// 核心底线：行上带租户时以行为准（即便 ctx 是 SystemScope 直通、或是 on 模式无绑定），
// 行上没带时才从 ctx 取；on 模式取不到必须报错 fail-closed，绝不回落默认租户。
func TestTenantModuleWriteTenantID(t *testing.T) {
	prev := tenant.CurrentMode()
	defer tenant.SetMode(prev)

	cases := []struct {
		name    string
		mode    tenant.Mode
		ctx     context.Context
		row     *model.TenantModule
		want    uint
		wantErr bool
	}{
		{
			name: "行上有租户：直接采用行值",
			mode: tenant.ModeOn,
			ctx:  context.Background(),
			row:  &model.TenantModule{TenantID: 7},
			want: 7,
		},
		{
			name: "on 模式行无租户但 ctx 有绑定：采用绑定值",
			mode: tenant.ModeOn,
			ctx:  tenant.WithTenantID(context.Background(), 5),
			row:  &model.TenantModule{},
			want: 5,
		},
		{
			name:    "on 模式行无租户且 ctx 无绑定：fail-closed 报错",
			mode:    tenant.ModeOn,
			ctx:     context.Background(),
			row:     &model.TenantModule{},
			wantErr: true,
		},
		{
			name: "off 模式行无租户且 ctx 无绑定：默认租户",
			mode: tenant.ModeOff,
			ctx:  context.Background(),
			row:  &model.TenantModule{},
			want: tenant.DefaultTenantID,
		},
		{
			name: "SystemScope ctx + 行上有租户：仍用行上的租户",
			mode: tenant.ModeOn,
			ctx:  tenant.WithSystemScope(context.Background()),
			row:  &model.TenantModule{TenantID: 1},
			want: 1,
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			tenant.SetMode(c.mode)
			got, err := tenantModuleWriteTenantID(c.ctx, c.row)
			if c.wantErr {
				if err == nil {
					t.Fatalf("期望 fail-closed 报错，实际成功并返回 tenant=%d", got)
				}
				if got != 0 {
					t.Fatalf("报错路径应返回 0，实际 %d", got)
				}
				return
			}
			if err != nil {
				t.Fatalf("不应报错，实际: %v", err)
			}
			if got != c.want {
				t.Fatalf("tenantModuleWriteTenantID = %d，期望 %d", got, c.want)
			}
		})
	}
}

// TestTenantModuleUpsertSlowDoesNotCrossTenants DB 用例：慢路径必须按租户定位镜像行。
//
// 事故形态（mutation 自检目标）：把查询改回只有 module_key 后，First 会按主键序
// 命中另一个租户的同名行 → SaveWholeRow 把 tenant 1 的快照盖到 tenant 2 上。
// 因此这里故意先插 tenant 2（主键更小），再插 tenant 1，确保退化查询稳定命中
// tenant 2，令 mutation 必红。DB 不可用时按 testutil helper 机制如实 SKIP。
func TestTenantModuleUpsertSlowDoesNotCrossTenants(t *testing.T) {
	database := testutil.NewTestDB(t, &model.TenantModule{})
	sysCtx := tenant.WithSystemScope(context.Background())
	const key = "tp10039_fs02102_cross_tenant"

	// 先插 tenant 2（低主键），再插 tenant 1（高主键）。
	other := &model.TenantModule{
		TenantID: 2, ModuleKey: key, Status: model.TenantModuleActive,
		Source: model.TenantModuleSourcePurchase, Category: "paid", PriceCents: 999,
	}
	if err := database.WithContext(sysCtx).Create(other).Error; err != nil {
		t.Fatalf("seed tenant 2: %v", err)
	}
	mine := &model.TenantModule{
		TenantID: 1, ModuleKey: key, Status: model.TenantModuleDisabled,
		Source: model.TenantModuleSourceManual, Category: "paid", PriceCents: 100,
	}
	if err := database.WithContext(sysCtx).Create(mine).Error; err != nil {
		t.Fatalf("seed tenant 1: %v", err)
	}
	t.Cleanup(func() {
		_ = database.WithContext(sysCtx).
			Where("tenant_id IN ? AND module_key = ?", []uint{1, 2}, key).
			Delete(&model.TenantModule{}).Error
	})

	read := func(tid uint) model.TenantModule {
		t.Helper()
		var row model.TenantModule
		if err := database.WithContext(sysCtx).
			Where("tenant_id = ? AND module_key = ?", tid, key).First(&row).Error; err != nil {
			t.Fatalf("读取 tenant %d 镜像行: %v", tid, err)
		}
		return row
	}

	beforeOther := read(2)
	beforeMine := read(1)
	if beforeOther.ID >= beforeMine.ID {
		t.Fatalf("前置：tenant 2 应有更小主键（退化查询才能稳定命中它），实际 other=%d mine=%d", beforeOther.ID, beforeMine.ID)
	}

	repo := &tenantModuleRepo{db: database}
	rows := []*model.TenantModule{{
		TenantID: 1, ModuleKey: key, Status: model.TenantModuleActive,
		Source: model.TenantModuleSourceGift, Category: "base", PriceCents: 0,
		MenuKeys: "[]",
	}}
	if err := repo.upsertSlow(sysCtx, rows); err != nil {
		t.Fatalf("upsertSlow: %v", err)
	}

	afterOther := read(2)
	if !reflect.DeepEqual(beforeOther, afterOther) {
		t.Fatalf("tenant 2 的行被跨租户改写：before=%+v after=%+v", beforeOther, afterOther)
	}
	afterMine := read(1)
	if afterMine.ID != beforeMine.ID || afterMine.TenantID != 1 {
		t.Fatalf("tenant 1 应原地更新（同 id、同租户），before=%+v after=%+v", beforeMine, afterMine)
	}
	if afterMine.Status != model.TenantModuleActive || afterMine.Source != model.TenantModuleSourceGift || afterMine.Category != "base" {
		t.Fatalf("tenant 1 行未被更新为新快照: %+v", afterMine)
	}
}
