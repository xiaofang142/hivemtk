//go:build integration

package service_test

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/service"

	"gorm.io/gorm"
)

func TestSystemUserService_GetUsersAdmin(t *testing.T) {
	database := testutil.NewTestDB(t, &model.SystemUser{})
	ctx := tenant.WithTenantID(t.Context(), 42)
	created := time.Unix(1700000000, 0).UTC()
	users := []model.SystemUser{
		{ID: 1, TenantID: 42, Role: "staff", Username: "first", RealName: `张MiXeD%_\É`, CreatedAt: created},
		{ID: 2, TenantID: 42, Role: "staff", Username: "second", Email: "preMIXED@example.test", CreatedAt: created},
		{ID: 3, TenantID: 42, Role: "staff", Username: "preMixedPost", CreatedAt: created.Add(time.Second)},
		{ID: 4, TenantID: 42, Role: "admin", Username: "mixedAdmin", CreatedAt: created.Add(2 * time.Second)},
		{ID: 5, TenantID: 42, Role: "staff", Username: "other", CreatedAt: created.Add(3 * time.Second)},
		{ID: 6, TenantID: 77, Role: "staff", Username: "outside", Email: "mixed@example.test", RealName: "Mixed", CreatedAt: created.Add(4 * time.Second)},
	}
	if err := database.WithContext(tenant.WithSystemScope(t.Context())).Session(&gorm.Session{SkipHooks: true}).Create(&users).Error; err != nil {
		t.Fatalf("创建跨租户测试用户失败：%v", err)
	}
	usersService := service.NewSystemUserService()
	tests := []struct {
		name      string
		request   service.GetUsersRequest
		wantTotal int64
		wantIDs   []uint
	}{
		{"组合条件填满首页", service.GetUsersRequest{Role: "staff", Keyword: "mIXed", Size: 2}, 3, []uint{3, 2}},
		{"同一创建时间按ID倒序跨页", service.GetUsersRequest{Role: "staff", Keyword: "mIXed", Page: 2, Size: 2}, 3, []uint{1}},
		{"超出末页仍返回筛选总数", service.GetUsersRequest{Role: "staff", Keyword: "mixed", Page: 3, Size: 2}, 3, []uint{}},
		{"仅角色", service.GetUsersRequest{Role: "admin", Size: 1}, 1, []uint{4}},
		{"角色区分大小写", service.GetUsersRequest{Role: "STAFF"}, 0, []uint{}},
		{"仅关键词匹配三个字段", service.GetUsersRequest{Keyword: "MiXeD"}, 4, []uint{4, 3, 2, 1}},
		{"百分号字面匹配", service.GetUsersRequest{Keyword: "%"}, 1, []uint{1}},
		{"下划线字面匹配", service.GetUsersRequest{Keyword: "_"}, 1, []uint{1}},
		{"反斜杠字面匹配", service.GetUsersRequest{Keyword: `\`}, 1, []uint{1}},
		{"非ASCII保持原样", service.GetUsersRequest{Keyword: "é"}, 0, []uint{}},
		{"无筛选保留租户与分页", service.GetUsersRequest{Page: 2, Size: 2}, 5, []uint{3, 2}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			result, err := usersService.GetUsersAdmin(ctx, &test.request)
			if err != nil {
				t.Fatalf("查询人员列表失败：%v", err)
			}
			ids := make([]uint, len(result.List))
			for index, user := range result.List {
				ids[index] = user.ID
			}
			if result.Total != test.wantTotal || result.List == nil || !slices.Equal(ids, test.wantIDs) {
				t.Fatalf("期望总数 %d、用户 %v，实际总数 %d、用户 %v，列表为 nil=%t", test.wantTotal, test.wantIDs, result.Total, ids, result.List == nil)
			}
		})
	}
}

func TestSystemUserService_GetUsersAdminPageBounds(t *testing.T) {
	database := testutil.NewTestDB(t, &model.SystemUser{})
	ctx := tenant.WithTenantID(t.Context(), 42)
	users := make([]model.SystemUser, 101)
	for index := range users {
		users[index] = model.SystemUser{TenantID: 42, Username: fmt.Sprintf("member%d", index), Role: "staff"}
	}
	if err := database.WithContext(ctx).Session(&gorm.Session{SkipHooks: true}).Create(&users).Error; err != nil {
		t.Fatalf("创建分页测试用户失败：%v", err)
	}
	usersService := service.NewSystemUserService()
	for _, test := range []struct {
		name    string
		request service.GetUsersRequest
		wantLen int
	}{
		{"非正页码与大小使用默认值", service.GetUsersRequest{Page: -1, Size: -1}, 20},
		{"角色筛选每页最多一百人", service.GetUsersRequest{Role: "staff", Size: 101}, 100},
		{"按限制后的大小计算偏移", service.GetUsersRequest{Keyword: "MEMBER", Page: 2, Size: 101}, 1},
	} {
		t.Run(test.name, func(t *testing.T) {
			result, err := usersService.GetUsersAdmin(ctx, &test.request)
			if err != nil {
				t.Fatalf("查询人员列表失败：%v", err)
			}
			if result.Total != 101 || len(result.List) != test.wantLen {
				t.Fatalf("期望总数 101、本页 %d 人，实际总数 %d、本页 %d 人", test.wantLen, result.Total, len(result.List))
			}
		})
	}
}
