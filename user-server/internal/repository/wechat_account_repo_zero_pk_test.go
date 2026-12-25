// wechat_account_repo_zero_pk_test.go 公众号凭证更新的主键守卫回归。
//
// on 模式下租户回调在 Before("gorm:update") 注入 WHERE tenant_id=?，令 GORM 的
// ErrMissingWhereClause 守卫误判为「已有 WHERE」而放行；ID=0 的 acc 因此会把
// 当前租户的全部账号批量覆盖成同一组凭证（RowsAffected>0，还不报 404）。
// 守卫前移到仓储边界后，这类请求必须在触碰 DB 之前就被拒绝。
package repository

import (
	"context"
	"errors"
	"os"
	"reflect"
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
)

// TestWechatAccountUpdateCredentialsRejectsZeroPK 纯内存用例：不连库也必须拒绝并
// 返回 ErrAdapterAccountNotFound（r.db 为 nil 更不能被触碰，否则会 panic）。
func TestWechatAccountUpdateCredentialsRejectsZeroPK(t *testing.T) {
	r := &AdapterAccountRepository{}

	cases := []struct {
		name string
		acc  *model.AdapterAccount
	}{
		{name: "nil account", acc: nil},
		{name: "zero PK", acc: &model.AdapterAccount{ID: 0, AppID: "x", AppSecret: "y"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := r.UpdateCredentials(context.Background(), tc.acc)
			if !errors.Is(err, ErrAdapterAccountNotFound) {
				t.Fatalf("UpdateCredentials(%s) err=%v，期望 ErrAdapterAccountNotFound", tc.name, err)
			}
		})
	}
}

// TestWechatAccountUpdateCredentialsZeroPKDoesNotMassUpdate DB 用例：on 模式下
// 用 ID=0 的 acc 更新，不能把租户内所有账号刷成同一组凭证。
func TestWechatAccountUpdateCredentialsZeroPKDoesNotMassUpdate(t *testing.T) {
	// 与 helper 的配置门同口径：口令/DSN 都没配说明本机没有快测库可用；
	// 此时 NewTestDB 会 Fatal（fail-closed），先按同一条件如实记录 SKIP。
	// 口令已配但实例不可达时，NewTestDB 内部自己 t.Skipf。
	if os.Getenv("POSTGRES_TEST_DSN") == "" &&
		os.Getenv("POSTGRES_TEST_PASSWORD") == "" && os.Getenv("POSTGRES_PASSWORD") == "" {
		t.Skipf("测试库口令未配置（POSTGRES_TEST_PASSWORD/POSTGRES_PASSWORD），DB 用例按设计跳过")
	}
	db := testutil.NewTestDB(t, &model.AdapterAccount{})
	if db == nil {
		return
	}

	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() {
		tenant.ResetRegistryForTest()
		tenant.SetMode(tenant.ModeOff)
	})

	ctx := tenant.WithTenantID(context.Background(), 41)
	seed := func(appID string) *model.AdapterAccount {
		t.Helper()
		row := &model.AdapterAccount{
			TenantID:        41,
			GroupCode:       "wechat_official",
			AppID:           appID,
			AppSecret:       "secret-" + appID,
			Token:           "tok-" + appID,
			Status:          1,
			LifecycleStatus: "active",
		}
		if err := db.WithContext(ctx).Create(row).Error; err != nil {
			t.Fatalf("预置账号 %s 失败: %v", appID, err)
		}
		return row
	}
	first := seed("wx_zero_pk_a")
	second := seed("wx_zero_pk_b")

	// 物理快照：用 SystemScope 绕开租户过滤，连 UpdatedAt 一起比对，确保一个字节都没动。
	snapshot := func(id uint) model.AdapterAccount {
		t.Helper()
		var row model.AdapterAccount
		if err := db.WithContext(tenant.WithSystemScope(context.Background())).Where("group_code = ? AND id = ?", "wechat_official", id).First(&row).Error; err != nil {
			t.Fatalf("读取 account(%d) 快照失败: %v", id, err)
		}
		return row
	}
	beforeFirst, beforeSecond := snapshot(first.ID), snapshot(second.ID)

	repo := NewAdapterAccountRepositoryWithDB("wechat_official", db)
	err := repo.UpdateCredentials(ctx, &model.AdapterAccount{
		ID: 0, AppID: "wx_overwritten", AppSecret: "overwritten", Token: "overwritten", Status: 0, LifecycleStatus: "inactive",
	})
	if !errors.Is(err, ErrAdapterAccountNotFound) {
		t.Fatalf("ID=0 更新返回 err=%v，期望 ErrAdapterAccountNotFound", err)
	}
	if got := snapshot(first.ID); !reflect.DeepEqual(got, beforeFirst) {
		t.Fatalf("账号 %d 被批量覆盖：before=%+v after=%+v", first.ID, beforeFirst, got)
	}
	if got := snapshot(second.ID); !reflect.DeepEqual(got, beforeSecond) {
		t.Fatalf("账号 %d 被批量覆盖：before=%+v after=%+v", second.ID, beforeSecond, got)
	}
}
