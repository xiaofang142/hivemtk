package service

import (
	"context"
	"fmt"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
)

func TestCompanyScope_PaginatesVisibleCompanies(t *testing.T) {
	previousMode := tenant.CurrentMode()
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() { tenant.SetMode(previousMode) })
	database := testutil.NewTestDB(t, &model.Company{}, &model.Customer{}, &model.CustomerCompanyRelation{})
	ctx := tenant.WithTenantID(context.Background(), companyScopeTenant)
	companies := make([]model.Company, 24)
	customers := make([]model.Customer, len(companies))
	relations := make([]model.CustomerCompanyRelation, len(companies))
	for index := range companies {
		companyID := int64(index + 1)
		customerID := fmt.Sprintf("account-company-%02d", companyID)
		created := time.Date(2026, 1, index+1, 0, 0, 0, 0, time.UTC)
		companies[index] = model.Company{TenantID: companyScopeTenant, ID: companyID, Name: fmt.Sprintf("Company %02d", companyID), UpdatedAt: created, OwnerUserID: ptrUintCRM(7)}
		customers[index] = model.Customer{TenantID: companyScopeTenant, ID: customerID, UnifiedID: customerID, Name: customerID, SourceAccountID: "acct-a", Industry: "A", OwnerUserID: ptrUintCRM(7), CreatedAt: created}
		relations[index] = model.CustomerCompanyRelation{TenantID: companyScopeTenant, CompanyID: companyID, CustomerID: customerID, RelationType: "primary"}
	}
	customers[23].SourceAccountID = "acct-b"
	companies[22].OwnerUserID = ptrUintCRM(8)
	relations[21].DeletedAt = &companies[21].UpdatedAt
	relations = append(relations, model.CustomerCompanyRelation{TenantID: companyScopeTenant, CustomerID: customers[19].ID, CompanyID: 21, RelationType: "secondary"})
	for _, rows := range []any{&companies, &customers, &relations} {
		if err := database.WithContext(ctx).Create(rows).Error; err != nil {
			t.Fatal(err)
		}
	}
	companyService := NewCompanyServiceDefault()
	owned := companyScopeA()
	owned.OnlyOwned = true
	for _, example := range []struct {
		name    string
		scope   CustomerDataScope
		keyword string
		page    int
		total   int64
		ids     []int64
	}{
		{"全部公司", CustomerDataScope{AllAccounts: true}, "", 2, 24, []int64{4, 3, 2, 1}},
		{"限制账号", companyScopeA(), "", 2, 22, []int64{2, 1}},
		{"叠加负责人", owned, "", 2, 21, []int64{1}},
		{"搜索排除已撤销关联及其他负责人", owned, "Company 2", 1, 2, []int64{21, 20}},
		{"末页后保留总数", owned, "", 3, 21, nil},
		{"空账号范围", CustomerDataScope{UserID: 7, RestrictedAccounts: true}, "", 1, 0, nil},
	} {
		t.Run(example.name, func(t *testing.T) {
			rows, total, err := companyService.ListScoped(ctx, example.scope, example.keyword, example.page, 20)
			if err != nil || total != example.total || len(rows) != len(example.ids) {
				t.Fatalf("总数 %d 期望 %d，页内 %d 期望 %d，错误 %v", total, example.total, len(rows), len(example.ids), err)
			}
			for index, id := range example.ids {
				if rows[index].ID != id {
					t.Errorf("第 %d 行返回 %d，期望 %d", index, rows[index].ID, id)
				}
			}
		})
	}
	if _, err := companyService.GetByIDScoped(ctx, owned, 1); err != nil {
		t.Errorf("可见尾页公司详情读取失败 %v", err)
	}
	links, err := companyService.ListRelationsByCustomerScoped(ctx, owned, customers[0].ID)
	if err != nil || len(links) != 1 || links[0].CompanyID != 1 {
		t.Errorf("尾页关联数量 %d，错误 %v", len(links), err)
	}
}
