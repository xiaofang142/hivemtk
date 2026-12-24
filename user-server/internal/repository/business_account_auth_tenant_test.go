// business_account_auth_tenant_test.go 业务账号授权的租户契约（S014-01 P0）。
//
// 历史缺陷：Upsert 用裸 `Save`，调用方带一个别家租户的行 id 时，UPDATE 被租户
// 谓词挡成 0 行，GORM 随即回退成 `INSERT ... ON CONFLICT (id) DO UPDATE`——
// 按裸主键把整行（含 tenant_id = excluded.tenant_id）搬到调用方租户。
//
// 本文件在真库上锁四件事：
//  1. 跨租户 id 的 Upsert 必须报 ErrRecordNotFound，B 的行原样不动、A 下无新行；
//  2. 带不存在 id 的 Upsert 不得凭空插行（没有 Save 回退）；
//  3. 新建一律由服务端分配主键，调用方提供的 TenantID 被 ctx 覆盖；
//  4. 裸 Save 的 ON CONFLICT(UpdateAll) 回退会被 tenancyidx 守卫拒绝。
package repository

import (
	"context"
	"errors"
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"

	"gorm.io/gorm"
)

const (
	businessAuthTenantA = uint(311)
	businessAuthTenantB = uint(312)
)

func businessAuthSetupDB(t *testing.T) *gorm.DB {
	t.Helper()
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() {
		tenant.ResetRegistryForTest()
		tenant.SetMode(tenant.ModeOff)
	})
	db := testutil.NewTestDB(t, &model.BusinessAccountAuthorization{})
	if db == nil {
		t.Fatal("测试库不可达：business_account_authorizations 的租户契约判不了（不 Skip）")
	}
	return db
}

func countBusinessAuthRows(t *testing.T, db *gorm.DB, tenantID uint) int64 {
	t.Helper()
	var n int64
	if err := db.WithContext(tenant.WithSystemScope(context.Background())).
		Model(&model.BusinessAccountAuthorization{}).Where("tenant_id = ?", tenantID).Count(&n).Error; err != nil {
		t.Fatalf("统计 tenant_id=%d 行数失败: %v", tenantID, err)
	}
	return n
}

func TestBusinessAccountAuthUpsert_CrossTenantIDIsRejected(t *testing.T) {
	db := businessAuthSetupDB(t)
	repo := NewBusinessAccountAuthRepository()
	ctxA := tenant.WithTenantID(context.Background(), businessAuthTenantA)
	ctxB := tenant.WithTenantID(context.Background(), businessAuthTenantB)

	bRow := &model.BusinessAccountAuthorization{
		UserID: 7, GroupCode: "whatsapp", AccountID: "b-account", Scope: "manage",
	}
	if err := db.WithContext(ctxB).Create(bRow).Error; err != nil {
		t.Fatalf("租户 B 种子行写入失败: %v", err)
	}
	if bRow.ID == 0 || bRow.TenantID != businessAuthTenantB {
		t.Fatalf("种子行未按 B 落库: id=%d tenant=%d", bRow.ID, bRow.TenantID)
	}

	// 攻击形态：A 的 ctx + B 的行 id + 请求体自带的 B 租户。
	err := repo.Upsert(ctxA, &model.BusinessAccountAuthorization{
		ID: bRow.ID, TenantID: businessAuthTenantB, UserID: 7,
		GroupCode: "whatsapp", AccountID: "hijacked", Scope: "manage",
	})
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("跨租户 id 的 Upsert 应回 ErrRecordNotFound，实际 %v", err)
	}

	var got model.BusinessAccountAuthorization
	if err := db.WithContext(tenant.WithSystemScope(context.Background())).
		Where("id = ?", bRow.ID).First(&got).Error; err != nil {
		t.Fatalf("回读 B 的行失败: %v", err)
	}
	if got.TenantID != businessAuthTenantB || got.AccountID != "b-account" || got.Scope != "manage" {
		t.Fatalf("B 的行被改写: tenant=%d account=%q scope=%q", got.TenantID, got.AccountID, got.Scope)
	}
	if n := countBusinessAuthRows(t, db, businessAuthTenantA); n != 0 {
		t.Fatalf("租户 A 下不应出现任何行，实际 %d 行", n)
	}
}

func TestBusinessAccountAuthUpsert_MissingIDDoesNotResurrect(t *testing.T) {
	db := businessAuthSetupDB(t)
	repo := NewBusinessAccountAuthRepository()
	ctxA := tenant.WithTenantID(context.Background(), businessAuthTenantA)

	err := repo.Upsert(ctxA, &model.BusinessAccountAuthorization{
		ID: 987654321, UserID: 1, GroupCode: "wechat", AccountID: "ghost", Scope: "read",
	})
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("不存在的 id 应回 ErrRecordNotFound（而不是 Save 回退插行），实际 %v", err)
	}
	if n := countBusinessAuthRows(t, db, businessAuthTenantA); n != 0 {
		t.Fatalf("Save 回退仍插出了 %d 行", n)
	}
}

// 契约：ID!=0 只允许"本租户内整行更新"；不存在/跨租户 ⇒ ErrRecordNotFound。
// 新建必须由调用方省略 ID（ID=0），服务端分配主键。因此"伪造 ID 的新建"必须
// 被拒绝，而不是被猜成 create —— 否则无法与"更新一条不存在的行"区分，
// 又会回到 Save 回退的老路。
func TestBusinessAccountAuthUpsert_ForgedIDIsRejectedNotCreated(t *testing.T) {
	db := businessAuthSetupDB(t)
	repo := NewBusinessAccountAuthRepository()
	ctxA := tenant.WithTenantID(context.Background(), businessAuthTenantA)

	row := &model.BusinessAccountAuthorization{
		ID: 555, TenantID: businessAuthTenantB, UserID: 9,
		GroupCode: "wechat", AccountID: "a-own", Scope: "write",
	}
	if err := repo.Upsert(ctxA, row); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("伪造 ID 的 upsert 必须 ErrRecordNotFound，实际 %v", err)
	}
	if n := countBusinessAuthRows(t, db, businessAuthTenantA); n != 0 {
		t.Fatalf("租户 A 下不应插出伪造行，实际 %d 行", n)
	}
	if n := countBusinessAuthRows(t, db, businessAuthTenantB); n != 0 {
		t.Fatalf("租户 B 下不应出现伪造行，实际 %d 行", n)
	}
}

func TestBusinessAccountAuthUpsert_CreateUsesContextTenantAndServerPK(t *testing.T) {
	db := businessAuthSetupDB(t)
	repo := NewBusinessAccountAuthRepository()
	ctxA := tenant.WithTenantID(context.Background(), businessAuthTenantA)

	row := &model.BusinessAccountAuthorization{ // ID=0 ⇒ 新建；TenantID 伪造也必须被覆盖
		TenantID: businessAuthTenantB, UserID: 9,
		GroupCode: "wechat", AccountID: "a-own", Scope: "write",
	}
	if err := repo.Upsert(ctxA, row); err != nil {
		t.Fatalf("本租户新建失败: %v", err)
	}
	if row.TenantID != businessAuthTenantA {
		t.Fatalf("新建行的 tenant_id 应取 ctx=A，实际 %d", row.TenantID)
	}
	if row.ID == 0 {
		t.Fatal("新建行必须由服务端分配主键")
	}
	if n := countBusinessAuthRows(t, db, businessAuthTenantB); n != 0 {
		t.Fatalf("租户 B 下不应出现伪造行，实际 %d 行", n)
	}
}

func TestBusinessAccountAuthUpsert_RawSaveFallbackIsBlocked(t *testing.T) {
	db := businessAuthSetupDB(t)
	ctxA := tenant.WithTenantID(context.Background(), businessAuthTenantA)
	ctxB := tenant.WithTenantID(context.Background(), businessAuthTenantB)

	bRow := &model.BusinessAccountAuthorization{
		UserID: 8, GroupCode: "telegram", AccountID: "b-tg", Scope: "read",
	}
	if err := db.WithContext(ctxB).Create(bRow).Error; err != nil {
		t.Fatalf("租户 B 种子行写入失败: %v", err)
	}

	// 绕过仓储直接裸 Save（模拟任何遗留调用点/第三方代码）：UPDATE 0 行后的
	// INSERT ... ON CONFLICT (id) DO UPDATE(UpdateAll) 必须被 tenancyidx 拒绝。
	err := db.WithContext(ctxA).Save(&model.BusinessAccountAuthorization{
		ID: bRow.ID, TenantID: businessAuthTenantA, UserID: 8,
		GroupCode: "telegram", AccountID: "moved", Scope: "manage",
	}).Error
	if err == nil {
		t.Fatal("裸 Save 的 UpdateAll 回退未被租户守卫拒绝（跨租户搬运仍可用）")
	}

	var got model.BusinessAccountAuthorization
	if err := db.WithContext(tenant.WithSystemScope(context.Background())).
		Where("id = ?", bRow.ID).First(&got).Error; err != nil {
		t.Fatalf("回读 B 的行失败: %v", err)
	}
	if got.TenantID != businessAuthTenantB || got.AccountID != "b-tg" {
		t.Fatalf("裸 Save 仍改写了 B 的行: tenant=%d account=%q", got.TenantID, got.AccountID)
	}
}
