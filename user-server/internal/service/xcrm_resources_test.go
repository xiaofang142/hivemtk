package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/repository"

	"github.com/stretchr/testify/require"
)

func TestXCRM02CustomerDictionaryAliasesAndDisabledValues(t *testing.T) {
	fixture := setupCRMWriteFixture(t)
	admin := CustomerDataScope{UserID: 9, AllAccounts: true}
	if _, err := fixture.customers.Create(fixture.ctx, admin, CRMCustomerSave{Name: "停用", Industry: "零售(旧)"}); err == nil {
		t.Fatal("停用行业名称不能绕过字典校验")
	}
	created, err := fixture.customers.Create(fixture.ctx, admin, CRMCustomerSave{Name: "归一", Industry: "电商"})
	if err != nil || created.Industry != "ecommerce" {
		t.Fatalf("应按字典名称保存行业码，实际 %+v，错误 %v", created, err)
	}
	rows, total, err := fixture.customers.List(fixture.ctx, admin, "归一", "电商", 0, 1, 20)
	if err != nil || total != 1 || rows[0].ID != created.ID {
		t.Fatalf("应能按别名检索客户，实际 %d，错误 %v", total, err)
	}
}

func TestXCRM02HistoryRetainedAndIndustryPermissionRequiresExactClassification(t *testing.T) {
	fixture := setupCRMWriteFixture(t)
	admin := CustomerDataScope{UserID: 9, AllAccounts: true}
	legacy, err := fixture.repo.GetByID(fixture.ctx, "crm-write-a1")
	require.NoError(t, err)
	legacy.Industry, legacy.BusinessType = "零售(旧)", "原业务文本"
	require.NoError(t, fixture.repo.Update(fixture.ctx, legacy))
	_, err = fixture.customers.Update(fixture.ctx, admin, legacy.ID, CRMCustomerSave{Name: "旧档改名", Industry: legacy.Industry, BusinessType: legacy.BusinessType})
	require.NoError(t, err)
	rows, count, err := fixture.customers.List(fixture.ctx, admin, "旧档改名", "legacy_retail", 0, 1, 20)
	require.NoError(t, err)
	require.EqualValues(t, 1, count)
	require.Equal(t, "零售(旧)", rows[0].Industry)
	require.Equal(t, "原业务文本", rows[0].BusinessType)
	scope := crmWriteAllowedScope()
	scope.Industries = []string{"ecommerce"}
	for _, industry := range []string{"", "ecomerce", "零售(旧)"} {
		_, err := fixture.customers.Create(fixture.ctx, scope, CRMCustomerSave{Name: "越权客户", SourceAccountID: "acct-1", Industry: industry, Tags: `["电商","ecommerce"]`})
		require.Error(t, err)
	}
	fixture.customers.dicts = &crmDictReaderStub{items: map[string][]model.Dictionary{
		CRMDictIndustry: {{Code: "a", Name: "重名", Enabled: true}, {Code: "b", Name: "重名", Enabled: true}},
	}}
	_, err = fixture.customers.Update(fixture.ctx, admin, legacy.ID, CRMCustomerSave{Industry: "重名"})
	require.ErrorIs(t, err, ErrCRMClassification)
	fixture.customers.dicts = &crmDictReaderStub{err: errors.New("字典不可用")}
	_, err = fixture.customers.Update(fixture.ctx, admin, legacy.ID, CRMCustomerSave{Industry: "电商"})
	require.Error(t, err)
	stored, err := fixture.repo.GetByID(fixture.ctx, legacy.ID)
	require.NoError(t, err)
	require.Equal(t, legacy.Industry, stored.Industry)
}

func TestXCRM11ClassificationAndManualTagsAreAtomic(t *testing.T) {
	withTenantMode(t, tenant.ModeOn)
	testutil.NewTestDB(t, &model.Customer{}, &model.CustomerTagAssignment{}, &model.UserTag{}, &model.OperationLog{})
	ctx := tenant.OnlyTenant(t.Context(), 18)
	admin := CustomerDataScope{UserID: 7, AllAccounts: true}
	crm := &CRMCustomerService{customers: repository.NewCustomerRepository(), permission: &CustomerPermissionService{customers: repository.NewCRMCustomerRepository()}}
	created, err := crm.Create(ctx, admin, CRMCustomerSave{Name: "海运", Industry: "物流", BusinessType: "直销", RequirementCategory: "索样", Tags: `["意向","意向"]`})
	require.NoError(t, err)
	stored, err := crm.customers.GetByID(ctx, created.ID)
	require.NoError(t, err)
	require.Equal(t, "logistics", stored.Industry)
	require.Equal(t, "direct_sales", stored.BusinessType)
	require.Equal(t, "sample", stored.RequirementCategory)
	require.JSONEq(t, `["意向"]`, stored.Tags)
	_, err = crm.Update(ctx, admin, created.ID, CRMCustomerSave{Name: "不应保存", BusinessTypeSet: true, Tags: `["inbound"]`})
	require.ErrorIs(t, err, ErrUserTagInvalid)
	stored, err = crm.customers.GetByID(ctx, created.ID)
	require.NoError(t, err)
	require.Equal(t, "海运", stored.Name)
	require.Equal(t, "direct_sales", stored.BusinessType)
	_, err = crm.Update(ctx, admin, created.ID, CRMCustomerSave{IndustrySet: true, BusinessTypeSet: true, RequirementCategorySet: true, Tags: "[]"})
	require.NoError(t, err)
	stored, err = crm.customers.GetByID(ctx, created.ID)
	require.NoError(t, err)
	require.Empty(t, stored.Industry)
	require.Empty(t, stored.BusinessType)
	require.Empty(t, stored.RequirementCategory)
	require.JSONEq(t, "[]", stored.Tags)
	require.NoError(t, crm.Delete(ctx, admin, created.ID))
	stored, err = crm.customers.GetByID(ctx, created.ID)
	require.NoError(t, err)
	require.Nil(t, stored)
}

func TestXCRM07ResourceContentTagsAndOriginalAccounts(t *testing.T) {
	fixture := setupCRMWriteFixture(t)
	ctx, crm := fixture.ctx, fixture.customers
	admin := CustomerDataScope{UserID: 9, AllAccounts: true}
	staff := CustomerDataScope{UserID: 7, RestrictedAccounts: true, AccountIDs: []string{"62001"}}
	companyID := int64(80)
	customer := &model.Customer{TenantID: crmWriteTenantA, Name: "北岸", Industry: "home", SourceAccountID: "62001", CompanyID: &companyID, Tags: `["客户"]`}
	require.NoError(t, fixture.repo.Create(ctx, customer))
	contact, err := crm.CreateContact(ctx, staff, CRMEntitySave{Name: "张经理", CustomerID: customer.ID, Role: "采购", Tags: `["采购"]`})
	require.NoError(t, err)
	require.Equal(t, ptrUintCRM(62001), contact.ChannelAccountID)
	supplier, err := crm.CreateSupplier(ctx, staff, CRMEntitySave{Name: "北岸", CustomerID: customer.ID, ChannelAccountID: ptrUintCRM(62001), Role: "供货", Remark: "家居灯具", Tags: `["VIP","vip"]`})
	require.NoError(t, err)
	provider, err := crm.CreateServiceProvider(ctx, admin, CRMEntitySave{Name: "北岸", CustomerID: customer.ID, ChannelAccountID: ptrUintCRM(62002), Role: "物流", Remark: "海外仓", Tags: `["仓储"]`})
	require.NoError(t, err)
	rows, count, err := crm.ListEntitiesFiltered(ctx, staff, CRMEntitySupplier, customer.ID, 1, 1, "灯具", "vip", "62001")
	require.NoError(t, err)
	require.EqualValues(t, 1, count)
	visibleSupplier := rows.([]*model.Supplier)[0]
	require.Equal(t, supplier.ID, visibleSupplier.ID)
	require.JSONEq(t, `["VIP"]`, visibleSupplier.Tags)
	require.Equal(t, contact.CustomerID, visibleSupplier.CustomerID)
	require.Equal(t, contact.ChannelAccountID, visibleSupplier.ChannelAccountID)
	rows, count, err = crm.ListEntitiesFiltered(ctx, admin, CRMEntityServiceProvider, customer.ID, 1, 1, "海外仓", "仓储", "62002")
	require.NoError(t, err)
	require.EqualValues(t, 1, count)
	require.Equal(t, provider.ID, rows.([]*model.ServiceProvider)[0].ID)
	for _, account := range []string{"", "62002"} {
		_, count, err = crm.ListEntitiesFiltered(ctx, staff, CRMEntityServiceProvider, customer.ID, 1, 20, "", "", account)
		require.NoError(t, err)
		require.Zero(t, count)
	}
	_, err = crm.UpdateEntity(ctx, staff, CRMEntityServiceProvider, provider.ID, CRMEntitySave{Name: "转挂", ChannelAccountID: ptrUintCRM(62001)})
	require.ErrorIs(t, err, ErrCRMCustomerForbidden)
	require.ErrorIs(t, crm.DeleteEntity(ctx, staff, CRMEntityServiceProvider, provider.ID), ErrCRMCustomerForbidden)
	_, err = crm.UpdateEntity(ctx, staff, CRMEntitySupplier, supplier.ID, CRMEntitySave{Name: "北岸", Tags: "[]"})
	require.NoError(t, err)
	stored, err := crm.suppliers.GetByID(ctx, supplier.ID)
	require.NoError(t, err)
	require.Empty(t, stored.Role)
	require.Empty(t, stored.Remark)
	require.JSONEq(t, "[]", stored.Tags)
	storedCustomer, err := fixture.permission.GetByIDScoped(ctx, staff, customer.ID)
	require.NoError(t, err)
	require.Equal(t, customer.CompanyID, storedCustomer.CompanyID)
	require.Equal(t, "home", storedCustomer.Industry)
	require.JSONEq(t, `["客户"]`, storedCustomer.Tags)
	for kind, id := range map[int]int64{CRMEntitySupplier: supplier.ID, CRMEntityServiceProvider: provider.ID, CRMEntityContact: contact.ID} {
		require.NoError(t, crm.DeleteEntity(ctx, admin, kind, id))
		_, err = crm.UpdateEntity(ctx, admin, kind, id, CRMEntitySave{Name: "复活"})
		require.Error(t, err)
		_, count, err = crm.ListEntities(ctx, admin, kind, customer.ID, 1, 20)
		require.NoError(t, err)
		require.Zero(t, count)
	}
}

func TestXCRM07ReadOnlyCustomerCannotReassignOrCreateResource(t *testing.T) {
	fixture := setupCRMWriteFixture(t)
	scope := crmWriteAllowedScope()
	scope.AccountIDs = append(scope.AccountIDs, "62001")
	scope.AccountRules = []CustomerAccountRule{{AccountID: "acct-1", Role: "viewer"}, {AccountID: "62001", Role: "writer"}}
	_, err := fixture.customers.CreateSupplier(fixture.ctx, scope, CRMEntitySave{
		Name: "供货商", CustomerID: "crm-write-a1", ChannelAccountID: ptrUintCRM(62001),
	})
	if !errors.Is(err, ErrCRMCustomerForbidden) {
		t.Fatalf("只读客户不能通过可写账号新增供应商，实际 %v", err)
	}
	_, err = fixture.customers.Update(fixture.ctx, scope, "crm-write-a1", CRMCustomerSave{SourceAccountID: "62001"})
	if !errors.Is(err, ErrCRMCustomerForbidden) {
		t.Fatalf("只读客户不能转到可写账号，实际 %v", err)
	}
	if err := fixture.customers.Delete(fixture.ctx, scope, "crm-write-a1"); !errors.Is(err, ErrCRMCustomerForbidden) {
		t.Fatalf("只读客户不能删除，实际 %v", err)
	}
}

func TestXCRM11ScopedCustomerListRejectsMalformedIdentifiers(t *testing.T) {
	fixture := setupCRMWriteFixture(t)
	scope := crmWriteAllowedScope()
	view := &Customer360Service{
		sessionRepo: &customer360JourneySessions{},
		permission:  &customer360JourneyPermissions{CustomerPermissionService: fixture.permission, scope: scope},
	}
	for _, key := range []string{"owner_user_id", "company_id"} {
		rows, total, err := view.GetCustomerListScoped(fixture.ctx, 1, 20, map[string]string{key: "bad"}, scope.UserID)
		if err == nil || total != 0 || len(rows) > 0 {
			t.Fatalf("非法 %s 必须报错，实际 %d，错误 %v", key, total, err)
		}
	}
}

func TestXCRM11AdminNumericAccountFilterIncludesVerifiedSourceCode(t *testing.T) {
	fixture := setupCRMWriteFixture(t)
	admin := CustomerDataScope{UserID: 9, AllAccounts: true}
	fixture.permission.accountRepo = fixture.customers.accounts
	customer, err := fixture.customers.Create(fixture.ctx, admin, CRMCustomerSave{Name: "识别码来源", SourceAccountID: "crm-write-62001"})
	require.NoError(t, err)
	view := &Customer360Service{sessionRepo: &customer360JourneySessions{}, permission: &customer360JourneyPermissions{CustomerPermissionService: fixture.permission, scope: admin}}
	filters := map[string]string{"source_account_id": "62001"}
	rows, total, err := fixture.customers.ListFiltered(fixture.ctx, admin, filters, 1, 20)
	require.NoError(t, err)
	require.EqualValues(t, 1, total)
	require.Equal(t, customer.ID, rows[0].ID)
	profiles, total, err := view.GetCustomerListScoped(fixture.ctx, 1, 20, filters, admin.UserID)
	require.NoError(t, err)
	require.EqualValues(t, 1, total)
	require.NotNil(t, profiles[customer.ID])
}

func TestXCRM07ProjectedMasterCannotBeUpdatedOrDeleted(t *testing.T) {
	fixture := setupCRMWriteFixture(t)
	master, err := fixture.repo.GetByID(fixture.ctx, "crm-write-a1")
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := json.Marshal([]model.Customer{*master, {TenantID: crmWriteTenantA, ID: "secondary", SourceAccountID: "acct-2"}})
	if err != nil {
		t.Fatal(err)
	}
	master.CRMOrigins = string(encoded)
	if err := fixture.repo.Update(fixture.ctx, master); err != nil {
		t.Fatal(err)
	}
	scope := crmWriteAllowedScope()
	if _, err := fixture.customers.Update(fixture.ctx, scope, master.ID, CRMCustomerSave{Name: "覆盖"}); !errors.Is(err, ErrCRMCustomerForbidden) {
		t.Fatalf("局部投影不能覆盖主档，实际 %v", err)
	}
	if err := fixture.customers.Delete(fixture.ctx, scope, master.ID); !errors.Is(err, ErrCRMCustomerForbidden) {
		t.Fatalf("局部投影不能删除主档，实际 %v", err)
	}
	stored, err := fixture.repo.GetByID(fixture.ctx, master.ID)
	if err != nil || stored == nil || stored.Name != master.Name {
		t.Fatalf("主档应保留，实际 %+v，错误 %v", stored, err)
	}
}

func TestXCRM11BothListsMatchAllPagesAndSecondBatch(t *testing.T) {
	withTenantMode(t, tenant.ModeOn)
	database := testutil.NewTestDB(t, &model.Customer{}, &model.Company{}, &model.CustomerCompanyRelation{}, &model.CustomerTagAssignment{})
	ctx := tenant.WithTenantID(context.Background(), 7)
	customers := make([]model.Customer, 106)
	for i := range customers {
		id := fmt.Sprintf("customer-%03d", i)
		customers[i] = model.Customer{TenantID: 7, ID: id, UnifiedID: id, Name: id, SourceAccountID: "17", OwnerUserID: ptrUintCRM(3), Industry: "ecommerce", BusinessType: "direct_sales", RequirementCategory: "sample", Tags: `["精选"]`}
	}
	customers[0].SourceChannel = "web"
	customers[1].MergedIntoID = customers[0].ID
	customers[2].SourceAccountID = "18"
	customers[3].OwnerUserID = ptrUintCRM(2)
	customers[4].RequirementCategory = "quote"
	customers[5].BusinessType = "channel_sales"
	customers[6].Tags = `["精选其他"]`
	if err := database.WithContext(ctx).Create(&customers).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.WithContext(ctx).Create(&model.Company{TenantID: 7, ID: 80, Name: "北岸"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.WithContext(ctx).Create(&model.CustomerCompanyRelation{TenantID: 7, CompanyID: 80, CustomerID: customers[0].ID, RelationType: "partner"}).Error; err != nil {
		t.Fatal(err)
	}
	scope := CustomerDataScope{UserID: 3, RestrictedAccounts: true, AccountIDs: []string{"17"}, AccountRules: []CustomerAccountRule{{AccountID: "17", SourceAccountIDs: []string{"17", "original-17"}}}}
	permission := &CustomerPermissionService{customers: repository.NewCRMCustomerRepository()}
	crm := &CRMCustomerService{permission: permission}
	view := &Customer360Service{sessionRepo: &customer360JourneySessions{}, permission: &customer360JourneyPermissions{CustomerPermissionService: permission, scope: scope}}
	filters := map[string]string{"source_account_id": "17", "owner_user_id": "3", "industry": "电商", "business_type": "直销", "requirement_category": "sample", "tag": "精选"}
	compare := func(want int64) {
		t.Helper()
		seen := map[string]bool{}
		for page := 1; page <= int(want)/20+1; page++ {
			rows, total, err := crm.ListFiltered(ctx, scope, filters, page, 20)
			if err != nil || total != want {
				t.Fatalf("CRM 第 %d 页应有总数 %d，实际 %d，错误 %v", page, want, total, err)
			}
			profiles, count, err := view.GetCustomerListScoped(ctx, page, 20, filters, scope.UserID)
			if err != nil || count != want || len(rows) != len(profiles) {
				t.Fatalf("360 第 %d 页与 CRM 不一致，实际 %d，错误 %v", page, count, err)
			}
			for _, row := range rows {
				if profiles[row.ID] == nil || seen[row.ID] || row.MergedIntoID != "" {
					t.Fatalf("客户 %s 应在两个列表各出现一次", row.ID)
				}
				seen[row.ID] = true
			}
		}
		if int64(len(seen)) != want {
			t.Fatalf("应读到 %d 个独立主档，实际 %d", want, len(seen))
		}
	}
	compare(100)
	filters["source_account_id"] = "original-17"
	compare(100)
	filters["company_id"] = "80"
	compare(1)
	filters = nil
	compare(104)
	profiles, total, err := view.GetCustomerListScoped(ctx, 1, 20, map[string]string{"source_channel": "web", "source_account_id": "17"}, scope.UserID)
	if err != nil || total != 1 || profiles[customers[0].ID] == nil {
		t.Fatalf("应命中第二批唯一 Web 客户，实际 %d，错误 %v", total, err)
	}
}
