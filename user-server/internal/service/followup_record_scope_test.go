package service

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/repository"

	"gorm.io/gorm"
)

const followupScopeTenant = uint(6601)

func setupFollowupScopeFixture(t *testing.T) (*FollowupRecordService, context.Context) {
	t.Helper()
	svc, ctx, _ := setupFollowupScopeFixtureWithDB(t)
	return svc, ctx
}

func setupFollowupScopeFixtureWithDB(t *testing.T) (*FollowupRecordService, context.Context, *gorm.DB) {
	t.Helper()
	previousMode := tenant.CurrentMode()
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() { tenant.SetMode(previousMode) })

	db := testutil.NewTestDB(t, &model.Customer{}, &model.FollowupRecord{})
	if db == nil {
		t.Fatal("真实 PostgreSQL 测试库不可达：跟进权限不能跳过")
	}
	ctx := tenant.WithTenantID(context.Background(), followupScopeTenant)
	sysCtx := tenant.WithSystemScope(context.Background())
	customers := []*model.Customer{
		{TenantID: followupScopeTenant, ID: "fu-a", UnifiedID: "fu-a", Name: "A", SourceAccountID: "acct-a", Industry: "A", OwnerUserID: ptrUintCRM(7)},
		{TenantID: followupScopeTenant, ID: "fu-b", UnifiedID: "fu-b", Name: "B", SourceAccountID: "acct-b", Industry: "B", OwnerUserID: ptrUintCRM(8)},
	}
	if err := db.WithContext(sysCtx).Create(&customers).Error; err != nil {
		t.Fatalf("准备客户失败: %v", err)
	}
	records := []*model.FollowupRecord{
		{TenantID: followupScopeTenant, RecordID: "fr-a", CustomerID: "fu-a", OwnerID: 7, Content: "A"},
		{TenantID: followupScopeTenant, RecordID: "fr-b", CustomerID: "fu-b", OwnerID: 8, Content: "B"},
	}
	if err := db.WithContext(sysCtx).Create(&records).Error; err != nil {
		t.Fatalf("准备跟进失败: %v", err)
	}
	return &FollowupRecordService{
		repo:       repository.NewFollowupRecordRepository(),
		permission: NewCustomerPermissionService(),
	}, ctx, db
}

func followupScopeA() CustomerDataScope {
	return CustomerDataScope{UserID: 7, RestrictedAccounts: true, AccountIDs: []string{"acct-a"}, Industries: []string{"A"}}
}

// 列表必须按客户数据范围过滤：员工 A 不能通过 owner=0 拿到员工 B 的记录，总数不含隐藏行。
func TestFollowupScope_ListRestricted(t *testing.T) {
	svc, ctx := setupFollowupScopeFixture(t)
	items, total, err := svc.ListScoped(ctx, followupScopeA(), "", "", 0, 1, 20)
	if err != nil {
		t.Fatalf("列表失败: %v", err)
	}
	if total != 1 || len(items) != 1 || items[0].RecordID != "fr-a" {
		t.Fatalf("应仅见 fr-a，实际 total=%d items=%+v", total, items)
	}
}

// 创建时关联未授权客户必须拒绝。
func TestFollowupScope_CreateForbiddenCustomer(t *testing.T) {
	svc, ctx := setupFollowupScopeFixture(t)
	err := svc.CreateScoped(ctx, followupScopeA(), &model.FollowupRecord{
		CustomerID: "fu-b", OwnerID: 7, Content: "x", EvidenceJSON: "[]",
	})
	if !errors.Is(err, ErrCRMCustomerForbidden) {
		t.Fatalf("关联未授权客户应拒绝，实际 err=%v", err)
	}
}

// 改挂到未授权客户必须拒绝，旧记录不变。
func TestFollowupScope_UpdateRebindForbidden(t *testing.T) {
	svc, ctx := setupFollowupScopeFixture(t)
	err := svc.UpdateScoped(ctx, followupScopeA(), &model.FollowupRecord{
		RecordID: "fr-a", CustomerID: "fu-b", OwnerID: 7, Content: "changed", EvidenceJSON: "[]",
	})
	if !errors.Is(err, ErrCRMCustomerForbidden) {
		t.Fatalf("改挂未授权客户应拒绝，实际 err=%v", err)
	}
	got, err := svc.repo.GetByRecordID(ctx, "fr-a")
	if err != nil || got.CustomerID != "fu-a" || got.Content != "A" {
		t.Fatalf("拒绝后旧记录应不变，实际 got=%+v err=%v", got, err)
	}
}

// 合法客户写入应成功。
func TestFollowupScope_CreateAllowed(t *testing.T) {
	svc, ctx := setupFollowupScopeFixture(t)
	err := svc.CreateScoped(ctx, followupScopeA(), &model.FollowupRecord{
		CustomerID: "fu-a", OwnerID: 7, Content: "ok", EvidenceJSON: "[]",
	})
	if err != nil {
		t.Fatalf("合法创建应成功，实际 err=%v", err)
	}
}

// 指定负责人范围时，关联客户的跟进记录不能换成其他负责人（包括空负责人）。
func TestFollowupScope_CreateOwnerScope(t *testing.T) {
	for _, owner := range []uint{0, 7, 8} {
		t.Run(fmt.Sprintf("owner-%d", owner), func(t *testing.T) {
			svc, ctx := setupFollowupScopeFixture(t)
			scope := followupScopeA()
			scope.OwnerUserID = 7
			rec := &model.FollowupRecord{CustomerID: "fu-a", OwnerID: owner, Content: "owner scope", EvidenceJSON: "[]"}
			err := svc.CreateScoped(ctx, scope, rec)
			if owner == 7 {
				if err != nil {
					t.Fatalf("范围内负责人应允许创建: %v", err)
				}
			} else if !errors.Is(err, ErrFollowupForbidden) {
				t.Fatalf("不一致负责人应拒绝，实际 err=%v", err)
			}
		})
	}
}

// 超过仓库单页上限的记录不能被静默截断：page=1 返回 100 条，后续页仍可取到剩余记录，
// total 为数据范围内全量条数（回归 F-S084-07：旧实现固定只取 20 条）。
func TestFollowupScope_ListPaginatesBeyondSinglePage(t *testing.T) {
	svc, ctx, db := setupFollowupScopeFixtureWithDB(t)
	const extra = 250
	rows := make([]*model.FollowupRecord, 0, extra)
	for i := 0; i < extra; i++ {
		rows = append(rows, &model.FollowupRecord{
			TenantID:   followupScopeTenant,
			RecordID:   fmt.Sprintf("fr-page-%03d", i),
			CustomerID: "fu-a",
			OwnerID:    7,
			Content:    "paged",
		})
	}
	if err := db.WithContext(tenant.WithSystemScope(context.Background())).Create(&rows).Error; err != nil {
		t.Fatalf("准备分页数据失败: %v", err)
	}

	scope := CustomerDataScope{UserID: 7, AllAccounts: true}
	wantTotal := int64(extra + 2) // 夹具 fr-a/fr-b 各 1 条 + 新增 250 条（AllAccounts 全可见）

	page1, total1, err := svc.ListScoped(ctx, scope, "", "", 0, 1, 100)
	if err != nil {
		t.Fatalf("第 1 页失败: %v", err)
	}
	if total1 != wantTotal || len(page1) != 100 {
		t.Fatalf("第 1 页应返回 100/%d 条，实际 %d/%d", wantTotal, len(page1), total1)
	}

	page3, total3, err := svc.ListScoped(ctx, scope, "", "", 0, 3, 100)
	if err != nil {
		t.Fatalf("第 3 页失败: %v", err)
	}
	if total3 != wantTotal || len(page3) != int(wantTotal)-200 {
		t.Fatalf("第 3 页应返回 %d/%d 条，实际 %d/%d", int(wantTotal)-200, wantTotal, len(page3), total3)
	}
}
