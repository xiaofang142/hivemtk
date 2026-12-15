package service

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/repository"
)

func TestXCRM05CompanyPagesAndVisibleCustomerBeyondFirstPage(t *testing.T) {
	withTenantMode(t, tenant.ModeOn)
	ctx := tenant.WithTenantID(context.Background(), companyScopeTenant)
	database := testutil.NewTestDB(t, &model.Company{}, &model.CustomerCompanyRelation{}, &model.Customer{})
	companies := make([]model.Company, 121)
	customers := make([]model.Customer, 501)
	stamp := time.Now().Add(-time.Hour)
	for index := range companies {
		companies[index] = model.Company{TenantID: companyScopeTenant, ID: int64(index + 1), Name: fmt.Sprintf("门店%d", index), UpdatedAt: stamp}
	}
	for index := range customers {
		id := fmt.Sprintf("商户%03d", index)
		customers[index] = model.Customer{TenantID: companyScopeTenant, ID: id, UnifiedID: id, Name: id, Industry: "A", SourceAccountID: "acct-a", CreatedAt: stamp.Add(-time.Duration(index) * time.Minute)}
	}
	if err := database.WithContext(ctx).Create(&companies).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.WithContext(ctx).CreateInBatches(customers, 100).Error; err != nil {
		t.Fatal(err)
	}
	links := []model.CustomerCompanyRelation{
		{TenantID: companyScopeTenant, CompanyID: 121, CustomerID: customers[20].ID},
		{TenantID: companyScopeTenant, CompanyID: 2, CustomerID: customers[500].ID},
		{TenantID: companyScopeTenant, CompanyID: 2, CustomerID: customers[499].ID},
	}
	if err := database.WithContext(ctx).Create(&links).Error; err != nil {
		t.Fatal(err)
	}
	companiesService := NewCompanyServiceDefault()
	for _, scenario := range []struct {
		name  string
		scope CustomerDataScope
		page  int
		size  int
		total int64
		first int64
	}{
		{"管理员第21家", CustomerDataScope{AllAccounts: true}, 2, 20, 121, 101},
		{"管理员最后一页", CustomerDataScope{AllAccounts: true}, 7, 20, 121, 1},
		{"仅关联第21位客户", companyScopeA(), 1, 1, 2, 121},
		{"受限末页公司去重", companyScopeA(), 2, 1, 2, 2},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			rows, total, err := companiesService.ListScoped(ctx, scenario.scope, "门店", scenario.page, scenario.size)
			if err != nil || total != scenario.total || len(rows) == 0 || rows[0].ID != scenario.first {
				t.Fatalf("期望总数%d、首项%d，实际总数%d、本页%v、错误%v", scenario.total, scenario.first, total, rows, err)
			}
			company, err := companiesService.GetByIDScoped(ctx, scenario.scope, scenario.first)
			if err != nil || company.Name != rows[0].Name {
				t.Fatalf("详情与列表不符，实际公司%v、错误%v", company, err)
			}
		})
	}
}

func TestXCRM06DemotionClearsCustomerPrimaryCompany(t *testing.T) {
	fixture := setupCompanyScopeFixture(t)
	admin := CustomerDataScope{AllAccounts: true}
	link := model.CustomerCompanyRelation{CustomerID: "co-cust-a", CompanyID: 63002, IsPrimary: true}
	if err := fixture.svc.UpsertRelationScoped(fixture.ctx, admin, &link); err != nil {
		t.Fatal(err)
	}
	link.IsPrimary = false
	if err := fixture.svc.UpsertRelationScoped(fixture.ctx, admin, &link); err != nil {
		t.Fatal(err)
	}
	customer, err := fixture.perm.GetByIDScoped(fixture.ctx, admin, link.CustomerID)
	if err != nil || customer.CompanyID != nil {
		t.Fatalf("降为普通关系后客户主公司应为空，实际客户%+v、错误%v", customer, err)
	}
	links, err := fixture.svc.ListRelationsByCustomerScoped(fixture.ctx, admin, link.CustomerID)
	if err != nil || len(links) != 2 || links[0].IsPrimary || links[1].IsPrimary {
		t.Fatalf("降级后应保留两条普通关系，实际%v、错误%v", links, err)
	}
}

func TestXCRM06ReadOnlyCompanyLinksCannotBeChanged(t *testing.T) {
	fixture := setupCompanyScopeFixture(t)
	reader := companyScopeA()
	reader.AccountRules = []CustomerAccountRule{{AccountID: "acct-a", Role: "viewer"}}
	err := fixture.svc.UpsertRelationScoped(fixture.ctx, reader, &model.CustomerCompanyRelation{CustomerID: "co-cust-a", CompanyID: 63001})
	if !errors.Is(err, ErrCRMCustomerForbidden) {
		t.Fatalf("只读授权不能更改主公司，实际错误%v", err)
	}
	const companyID = 63001
	industry := "A"
	update := CompanyUpdate{Name: "手工修改", Industry: &industry}
	if _, err := fixture.svc.UpdateScoped(fixture.ctx, reader, companyID, update); !errors.Is(err, ErrCRMCustomerForbidden) {
		t.Fatalf("只读客户不能作为修改公司的依据，实际错误%v", err)
	}
	if _, err := fixture.svc.UpdateScoped(fixture.ctx, companyScopeA(), companyID, update); err != nil {
		t.Fatal(err)
	}
	if err := fixture.svc.DeleteScoped(fixture.ctx, reader, companyID); !errors.Is(err, ErrCRMCustomerForbidden) {
		t.Fatalf("只读授权不能删除公司，实际错误%v", err)
	}
}

func TestXCRM06CompanyTagsAndIndustry(t *testing.T) {
	fixture := setupCompanyScopeFixture(t)
	admin := CustomerDataScope{UserID: 7, AllAccounts: true}
	created := &model.Company{Name: "北岸", Industry: "电商", Tags: "VIP，海外仓, vip", Size: "50-100"}
	if err := fixture.svc.CreateScoped(fixture.ctx, admin, created); err != nil || created.Industry != "ecommerce" || created.Tags != `["VIP","海外仓"]` {
		t.Fatalf("行业别名与标签应归一，实际公司%+v、错误%v", created, err)
	}
	disabledIndustry := "零售(旧)"
	if _, err := fixture.svc.UpdateScoped(fixture.ctx, admin, created.ID, CompanyUpdate{Name: created.Name, Industry: &disabledIndustry}); !errors.Is(err, ErrCRMClassification) {
		t.Fatalf("停用行业不能新选，实际错误%v", err)
	}
	updated, err := fixture.svc.UpdateScoped(fixture.ctx, admin, created.ID, CompanyUpdate{Name: "北岸新店"})
	if err != nil || updated == nil || updated.Name != "北岸新店" || updated.Tags != created.Tags || updated.Industry != created.Industry || updated.Size != created.Size {
		t.Fatalf("仅改名应保留标签、行业和规模，实际公司%+v、错误%v", updated, err)
	}
	filter := CompanyListFilter{Industry: "电商", Tag: "vip"}
	rows, count, err := fixture.svc.ListFiltered(fixture.ctx, admin, filter)
	if err != nil || count != 1 || len(rows) != 1 || rows[0].ID != created.ID {
		t.Fatalf("按行业和标签应命中新公司，实际总数%d、错误%v", count, err)
	}
	filter.Tag = "海外"
	if _, count, err := fixture.svc.ListFiltered(fixture.ctx, admin, filter); err != nil || count != 0 {
		t.Fatalf("部分标签不应命中，实际总数%d、错误%v", count, err)
	}
	emptyTags, empty := "[]", ""
	updated, err = fixture.svc.UpdateScoped(fixture.ctx, admin, rows[0].ID, CompanyUpdate{Name: rows[0].Name, Tags: &emptyTags, Industry: &empty, Size: &empty})
	if err != nil || updated == nil || updated.Tags != "[]" || updated.Industry != "" || updated.Size != "" {
		t.Fatalf("显式清空应移除标签、行业和规模，实际公司%+v、错误%v", updated, err)
	}
	filter.Tag = "VIP"
	filter.Industry = ""
	if _, count, err := fixture.svc.ListFiltered(fixture.ctx, admin, filter); err != nil || count != 0 {
		t.Fatalf("清除最后一个标签不应再命中，实际总数%d、错误%v", count, err)
	}
}

func TestXCRM06UnlinkAndImportRestoreBothDirections(t *testing.T) {
	fixture := setupCompanyScopeFixture(t)
	admin := CustomerDataScope{AllAccounts: true}
	link := model.CustomerCompanyRelation{CustomerID: "co-cust-a", CompanyID: 63002, IsPrimary: true}
	if err := fixture.svc.UpsertRelationScoped(fixture.ctx, admin, &link); err != nil {
		t.Fatal(err)
	}
	check := func(expected int, primary bool) {
		t.Helper()
		companies, err := fixture.svc.ListRelationsByCustomerScoped(fixture.ctx, admin, link.CustomerID)
		if err != nil || len(companies) != expected || companies[0].IsPrimary != primary || (primary && (companies[0].CompanyID != link.CompanyID || companies[1].IsPrimary)) {
			t.Fatalf("客户应有%d条关系，主关系状态为%v，实际%v、错误%v", expected, primary, companies, err)
		}
		customers, err := fixture.svc.ListRelationsByCompanyScoped(fixture.ctx, admin, link.CompanyID)
		if err != nil || len(customers) != expected {
			t.Fatalf("公司应有%d名客户，实际%v、错误%v", expected, customers, err)
		}
		customer, err := fixture.perm.GetByIDScoped(fixture.ctx, admin, link.CustomerID)
		if err != nil || (customer.CompanyID != nil) != primary || (primary && *customer.CompanyID != link.CompanyID) {
			t.Fatalf("客户主公司不一致，实际客户%+v、错误%v", customer, err)
		}
		_, count, err := fixture.perm.ListScoped(fixture.ctx, admin, repository.CustomerScopeFilter{CompanyID: link.CompanyID, ExcludeMerged: true})
		if err != nil || count != int64(expected) {
			t.Fatalf("按公司筛选应命中%d名客户，实际%d、错误%v", expected, count, err)
		}
	}
	check(2, true)
	if err := fixture.svc.DeleteRelationScoped(fixture.ctx, admin, "co-cust-b", link.ID); err == nil {
		t.Fatal("不能使用另一位客户的编号解除关系")
	}
	if err := fixture.svc.DeleteRelationScoped(fixture.ctx, admin, link.CustomerID, link.ID); err != nil {
		t.Fatal(err)
	}
	check(1, false)
	if _, err := fixture.svc.GetByIDScoped(fixture.ctx, companyScopeA(), link.CompanyID); !errors.Is(err, ErrCRMCustomerForbidden) {
		t.Fatalf("解绑后旧公司链接应失效，实际错误%v", err)
	}
	for range 2 {
		imported := model.CustomerCompanyRelation{CustomerID: link.CustomerID, CompanyID: link.CompanyID, IsPrimary: true, Source: "import"}
		if err := fixture.relRepo.UpsertRelation(fixture.ctx, &imported); err != nil || imported.SourceAccountID != "acct-a" {
			t.Fatalf("导入应从主档补来源，实际关系%+v、错误%v", imported, err)
		}
	}
	check(2, true)
}

func TestXCRM06MergedCompanyLinksRespectOriginAndRevoke(t *testing.T) {
	withTenantMode(t, tenant.ModeOn)
	ctx := tenant.WithTenantID(context.Background(), companyScopeTenant)
	database := testutil.NewTestDB(t, &model.Company{}, &model.CustomerCompanyRelation{}, &model.Customer{}).WithContext(ctx)
	companies := []model.Company{{TenantID: companyScopeTenant, ID: 21, Name: "A 公司"}, {TenantID: companyScopeTenant, ID: 22, Name: "B 公司"}}
	if err := database.Create(&companies).Error; err != nil {
		t.Fatal(err)
	}
	master := &model.Customer{ID: "master", Name: "联系人B", TenantID: companyScopeTenant, SourceAccountID: "acct-b", Industry: "B", CompanyID: &companies[1].ID}
	secondary := &model.Customer{ID: "secondary", Name: "联系人A", TenantID: companyScopeTenant, SourceAccountID: "acct-a", Industry: "A", CompanyID: &companies[0].ID}
	if err := repository.SaveCRMOrigins(ctx, master, secondary); err != nil {
		t.Fatal(err)
	}
	if err := database.Create(master).Error; err != nil {
		t.Fatal(err)
	}
	links := []model.CustomerCompanyRelation{
		{TenantID: companyScopeTenant, CustomerID: master.ID, CompanyID: 21, SourceAccountID: "acct-a"},
		{TenantID: companyScopeTenant, CustomerID: master.ID, CompanyID: 22, SourceAccountID: "acct-b", IsPrimary: true},
	}
	if err := database.Create(&links).Error; err != nil {
		t.Fatal(err)
	}
	svc := NewCompanyServiceDefault()
	rows, count, err := svc.ListScoped(ctx, companyScopeA(), "", 1, 20)
	if err != nil || count != 1 || len(rows) != 1 || rows[0].ID != 21 {
		t.Fatalf("A 员工只应看见原账号公司，实际总数%d、错误%v", count, err)
	}
	contacts, err := svc.ListRelationsByCompanyScoped(ctx, companyScopeA(), 21)
	if err != nil || len(contacts) != 1 || contacts[0].CustomerName != secondary.Name || contacts[0].CompanyName != companies[0].Name {
		t.Fatalf("应展示 A 的联系人与公司名，实际%v、错误%v", contacts, err)
	}
	if err := svc.UpsertRelationScoped(ctx, companyScopeA(), &model.CustomerCompanyRelation{CustomerID: master.ID, CompanyID: 21, IsPrimary: true}); !errors.Is(err, ErrCRMCustomerForbidden) {
		t.Fatalf("不能降级其他账号的主关系，实际错误%v", err)
	}
	if err := svc.DeleteRelationScoped(ctx, companyScopeA(), master.ID, links[1].ID); !errors.Is(err, ErrCRMCustomerForbidden) {
		t.Fatalf("不能解除其他账号的关系，实际错误%v", err)
	}
	if err := svc.DeleteRelationScoped(ctx, companyScopeA(), master.ID, links[0].ID); err != nil {
		t.Fatal(err)
	}
	if _, count, err := svc.permission.ListScoped(ctx, companyScopeA(), repository.CustomerScopeFilter{CompanyID: 21}); err != nil || count != 0 {
		t.Fatalf("解除后来源快照中的旧主公司不能再命中，实际总数%d、错误%v", count, err)
	}
	if customer, err := svc.permission.GetByIDScoped(ctx, companyScopeB(), master.ID); err != nil || customer.CompanyID == nil || *customer.CompanyID != 22 {
		t.Fatalf("A 解绑不得清除 B 主公司，实际客户%+v、错误%v", customer, err)
	}
	company := &model.Company{Name: "新公司"}
	if err := svc.CreateLinked(ctx, companyScopeA(), company, master.ID, ""); err != nil {
		t.Fatalf("关联新公司应采用 A 的可见来源，实际错误%v", err)
	}
	admin := CustomerDataScope{AllAccounts: true}
	if err := svc.UpsertRelationScoped(ctx, admin, &model.CustomerCompanyRelation{CustomerID: master.ID, CompanyID: company.ID, SourceAccountID: "acct-a", IsPrimary: true}); err != nil {
		t.Fatal(err)
	}
	if customer, err := svc.permission.GetByIDScoped(ctx, companyScopeA(), master.ID); err != nil || customer.CompanyID == nil || *customer.CompanyID != company.ID {
		t.Fatalf("切换后 A 的主公司未生效，实际客户%+v、错误%v", customer, err)
	}
	if customer, err := svc.permission.GetByIDScoped(ctx, companyScopeB(), master.ID); err != nil || customer.CompanyID != nil {
		t.Fatalf("切换后 B 不应继续展示原主公司，实际客户%+v、错误%v", customer, err)
	}
	if err := svc.DeleteScoped(ctx, admin, company.ID); err != nil {
		t.Fatal(err)
	}
	if _, count, err := svc.permission.ListScoped(ctx, companyScopeA(), repository.CustomerScopeFilter{CompanyID: company.ID}); err != nil || count != 0 {
		t.Fatalf("删除公司后不能再命中 A 的来源，实际总数%d、错误%v", count, err)
	}
	remaining, err := svc.ListRelationsByCustomerScoped(ctx, admin, master.ID)
	if err != nil || len(remaining) != 1 || remaining[0].CompanyID != 22 || remaining[0].IsPrimary {
		t.Fatalf("删除主公司后应保留 B 的普通关系，实际%+v、错误%v", remaining, err)
	}
}

func TestXCRM06CompanyTenantAndSourceFilters(t *testing.T) {
	fixture := setupCompanyScopeFixture(t)
	otherTenant := tenant.WithTenantID(context.Background(), companyScopeTenant+1)
	other := &model.Company{Name: "其他租户"}
	if err := fixture.svc.Create(otherTenant, other); err != nil {
		t.Fatal(err)
	}
	if err := fixture.svc.UpsertRelation(fixture.ctx, &model.CustomerCompanyRelation{CompanyID: other.ID, CustomerID: "co-cust-a", IsPrimary: true}); err == nil {
		t.Fatal("不能绑定其他租户的公司")
	}
	if err := fixture.svc.Delete(otherTenant, 63001); err == nil {
		t.Fatal("不能删除其他租户的公司")
	}
	if _, _, err := fixture.svc.List(context.Background(), "", 1, 20); err == nil {
		t.Fatal("缺租户时不能读取公司")
	}
	filter := CompanyListFilter{CustomerID: "co-cust-a", SourceAccountID: "acct-b"}
	if _, count, err := fixture.svc.ListFiltered(fixture.ctx, companyScopeA(), filter); err != nil || count != 0 {
		t.Fatalf("筛选条件不能跨账号，实际总数%d、错误%v", count, err)
	}
	filter.SourceAccountID = "acct-a"
	rows, count, err := fixture.svc.ListFiltered(fixture.ctx, companyScopeA(), filter)
	if err != nil || count != 1 || len(rows) != 1 || rows[0].ID != 63001 {
		t.Fatalf("来源和客户同时匹配应只返回本租户公司，实际总数%d、错误%v", count, err)
	}
}

func TestXCRM06CreateWithVisibleCustomerIsAtomic(t *testing.T) {
	fixture := setupCompanyScopeFixture(t)
	company := &model.Company{Name: "关联创建", Industry: "A"}
	if err := fixture.svc.CreateLinked(fixture.ctx, companyScopeA(), company, "co-cust-a", "acct-b"); !errors.Is(err, ErrCRMCustomerForbidden) {
		t.Fatalf("伪造来源必须拒绝，实际错误%v", err)
	}
	if _, count, err := fixture.svc.List(fixture.ctx, company.Name, 1, 20); err != nil || count != 0 {
		t.Fatalf("关联被拒不能留下公司，实际总数%d、错误%v", count, err)
	}
	if err := fixture.svc.CreateLinked(fixture.ctx, companyScopeA(), company, "co-cust-a", ""); err != nil {
		t.Fatal(err)
	}
	links, err := fixture.svc.ListRelationsByCompanyScoped(fixture.ctx, companyScopeA(), company.ID)
	if err != nil || len(links) != 1 || links[0].SourceAccountID != "acct-a" || links[0].IsPrimary {
		t.Fatalf("创建后应可见普通关系并继承来源，实际%v、错误%v", links, err)
	}
	if err := fixture.svc.DeleteScoped(fixture.ctx, companyScopeA(), company.ID); err != nil {
		t.Fatalf("全部关系可写时应能删除公司，实际错误%v", err)
	}
	if err := fixture.svc.UpsertRelation(fixture.ctx, &model.CustomerCompanyRelation{CompanyID: 63001, CustomerID: "co-cust-b"}); err != nil {
		t.Fatal(err)
	}
	if err := fixture.svc.DeleteScoped(fixture.ctx, companyScopeA(), 63001); !errors.Is(err, ErrCRMCustomerForbidden) {
		t.Fatalf("删除会影响其他账号的联系人时应拒绝，实际错误%v", err)
	}
	if links, err := fixture.svc.ListRelationsByCompany(fixture.ctx, 63001); err != nil || len(links) != 2 {
		t.Fatalf("拒绝删除时应保留全部关系，实际%v、错误%v", links, err)
	}
}
