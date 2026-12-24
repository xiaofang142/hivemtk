package service

import (
	"context"
	"errors"
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/edition"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/repository"
)

func TestXCRM03IndustryGrantReadWriteAndOwnershipAreIndependent(t *testing.T) {
	ctx := tenant.WithTenantID(context.Background(), 7)
	store := &authConfigStoreStub{}
	grants := NewAccountAuthorizationServiceWithDeps(crmPermissionAccountsForTest(),
		&authConfigUserStub{users: map[uint]*model.SystemUser{3: {ID: 3, TenantID: 7}}}, store)
	_, err := grants.Save(ctx, 7, 3, []AccountAuthorizationPair{
		{AccountID: 11, Industries: []string{"food"}, Role: "owner_viewer"},
		{AccountID: 12, Industries: []string{"medical"}, Role: "writer"},
	})
	if err != nil {
		t.Fatalf("应能分别设置本人只读与行业读写，实际 %v", err)
	}
	permission := &CustomerPermissionService{authRepo: store, accountRepo: crmPermissionAccountsForTest(), scopeSvc: NewBusinessScopeServiceWithReaders(nil, nil)}
	scope, err := permission.Resolve(ctx, 3)
	if err != nil {
		t.Fatal(err)
	}
	self, other := uint(3), uint(4)
	if !permission.CanAccess(scope, &model.Customer{SourceAccountID: "11", Industry: "food", OwnerUserID: &self}) ||
		permission.CanAccess(scope, &model.Customer{SourceAccountID: "11", Industry: "food", OwnerUserID: &other}) ||
		permission.AllowsWrite(scope, "11", "food", self) || !permission.AllowsWrite(scope, "12", "medical", other) ||
		permission.AllowsWrite(scope, "12", "food", other) {
		t.Fatalf("同一条授权的行业、本人范围及写权限应同时成立，实际 %+v", scope)
	}
}

func TestXCRM03IndustryGrantRejectsRetiredUnknownAndEmptyCodes(t *testing.T) {
	ctx := tenant.WithTenantID(context.Background(), 7)
	store := &authConfigStoreStub{}
	grants := NewAccountAuthorizationServiceWithDeps(crmPermissionAccountsForTest(),
		&authConfigUserStub{users: map[uint]*model.SystemUser{3: {ID: 3, TenantID: 7}}}, store)
	for _, code := range []string{"legacy_retail", "错拼", " "} {
		_, err := grants.Save(ctx, 7, 3, []AccountAuthorizationPair{{AccountID: 11, Industries: []string{"food", code}, Role: "viewer"}})
		if !errors.Is(err, ErrAccountAuthorizationInvalid) || store.replaceCall != 0 {
			t.Fatalf("无效行业 %q 必须拒绝整条授权且不覆盖旧规则，实际 %v，写入 %d 次", code, err, store.replaceCall)
		}
	}
}

func TestXCRM03ReopeningAndRevokingGrantsPreservesOnlyRemainingAccess(t *testing.T) {
	previousMode := tenant.CurrentMode()
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() { tenant.SetMode(previousMode) })
	database := testutil.NewTestDB(t, &model.SystemUser{}, &model.Channel{}, &model.ChannelAccount{}, &model.ChannelAccountAuthorization{}, &model.BusinessAccountAuthorization{}, &model.Dictionary{}, &model.DictionaryTransition{})
	ctx := edition.WithContext(tenant.WithTenantID(context.Background(), 7), edition.TypeCustom)
	for _, record := range []any{
		&model.SystemUser{ID: 3, TenantID: 7, Username: "xcrm03-staff", Role: "staff", DataScope: model.DataScopeSelf},
		&model.Channel{ID: 10, TenantID: 7, Code: "whatsapp", Name: "业务渠道"},
		&model.ChannelAccount{ID: 11, TenantID: 7, GroupCode: "whatsapp", IdentifyCode: "code-a", DataScope: "{}", Status: 1},
		&model.ChannelAccount{ID: 12, TenantID: 7, GroupCode: "whatsapp", IdentifyCode: "code-b", DataScope: "{}", Status: 1},
	} {
		if err := database.WithContext(ctx).Create(record).Error; err != nil {
			t.Fatal(err)
		}
	}
	channel := NewAccountAuthorizationService()
	business := NewBusinessAccountAuthService()
	permission := NewCustomerPermissionService()
	if _, err := channel.SaveOne(ctx, 7, 3, 0, AccountAuthorizationPair{AccountID: 11, Industries: []string{}, Role: "viewer"}); !errors.Is(err, ErrAccountAuthorizationInvalid) {
		t.Fatalf("未明确选择全行业时不得保存空行业，实际 %v", err)
	}
	if _, err := channel.SaveOne(ctx, 7, 3, 0, AccountAuthorizationPair{AccountID: 11, AllIndustries: true, Industries: []string{"home"}, Role: "viewer"}); !errors.Is(err, ErrAccountAuthorizationInvalid) {
		t.Fatalf("明确的行业限制与全行业不得同时生效，实际 %v", err)
	}
	first, err := channel.SaveOne(ctx, 7, 3, 0, AccountAuthorizationPair{AccountID: 11, Industries: []string{"物流"}, Role: "viewer"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := channel.SaveOne(ctx, 7, 3, 0, AccountAuthorizationPair{AccountID: 12, Industries: []string{"home"}, Role: "owner"}); err != nil {
		t.Fatal(err)
	}
	if _, err := channel.SaveOne(ctx, 7, 3, first.ID, AccountAuthorizationPair{AccountID: 12, Industries: []string{"home"}, Role: "writer"}); err == nil {
		t.Fatal("编辑授权不得换到另一账号")
	}
	if _, err := channel.SaveOne(ctx, 7, 3, 0, AccountAuthorizationPair{AccountID: 11, Role: "writer", AllIndustries: true}); err == nil {
		t.Fatal("重复新建不得覆盖账号 A 的行业规则")
	}
	revised, err := channel.SaveOne(ctx, 7, 3, first.ID, AccountAuthorizationPair{AccountID: 11, Industries: []string{"logistics"}, Role: "viewer"})
	if err != nil || revised.ID != first.ID || revised.CreatedAt.IsZero() {
		t.Fatalf("单条编辑应保留记录和创建时间，实际 %+v，错误 %v", revised, err)
	}
	check := func(count int, logistics, home bool) {
		t.Helper()
		matrix, err := NewBusinessAccountAuthService().ListGrants(ctx, 3)
		if err != nil || len(matrix.List) != count || matrix.AllAccounts {
			t.Fatalf("期望回读 %d 条原始规则，实际 %+v，错误 %v", count, matrix, err)
		}
		for _, rule := range matrix.List {
			if rule.AccountID == "11" && rule.Source == "channel" && (len(rule.Industries) != 1 || rule.Industries[0] != "logistics" || rule.Scope != "read" || rule.OnlyOwned) {
				t.Fatalf("账号 A 的限定行业规则回读不正确，实际 %+v", rule)
			}
			if rule.AccountID == "12" && (rule.Source != "channel" || !rule.OnlyOwned || rule.Scope != "write" || len(rule.Industries) != 1 || rule.Industries[0] != "home") {
				t.Fatalf("账号 B 的规则被覆盖，实际 %+v", rule)
			}
		}
		scope, err := permission.Resolve(ctx, 3)
		if err != nil || permission.CanAccess(scope, &model.Customer{SourceAccountID: "11", Industry: "logistics"}) != logistics ||
			permission.CanAccess(scope, &model.Customer{SourceAccountID: "11", Industry: "home"}) != home ||
			permission.AllowsWrite(scope, "11", "logistics", 3) || !permission.AllowsWrite(scope, "12", "home", 3) {
			t.Fatalf("撤销后读写范围错误，实际 %+v，错误 %v", scope, err)
		}
	}
	check(2, true, false)
	grant := &model.BusinessAccountAuthorization{UserID: 3, GroupCode: "whatsapp", AccountID: "11", Scope: "read"}
	if err := business.Upsert(ctx, grant); err != nil {
		t.Fatal(err)
	}
	check(3, true, true)
	if err := business.Delete(ctx, grant.ID); err != nil {
		t.Fatal(err)
	}
	check(2, true, false)
	grant.ID = 0
	if err := business.Upsert(ctx, grant); err != nil {
		t.Fatal(err)
	}
	if err := channel.Revoke(ctx, 7, 3, 11); err != nil {
		t.Fatal(err)
	}
	check(2, true, true)
	if err := business.Delete(ctx, grant.ID); err != nil {
		t.Fatal(err)
	}
	check(1, false, false)
	if err := business.Upsert(ctx, &model.BusinessAccountAuthorization{UserID: 3, GroupCode: "whatsapp", AccountID: "11", Scope: "invalid"}); !errors.Is(err, ErrAccountAuthorizationInvalid) {
		t.Fatalf("非法业务范围不得被视为写权限，实际 %v", err)
	}
	if err := business.Upsert(ctx, &model.BusinessAccountAuthorization{UserID: 3, GroupCode: "whatsapp", AccountID: "99", Scope: "write"}); err == nil {
		t.Fatal("不能授权租户外账号")
	}
}

func TestXCRM04IndependentSearchMergedCustomerUsesOnlyTheAuthorizedOrigin(t *testing.T) {
	previousMode := tenant.CurrentMode()
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() { tenant.SetMode(previousMode) })
	database := testutil.NewTestDB(t, &model.Customer{}, &model.Dictionary{}, &model.DictionaryTransition{})
	ctx := edition.WithContext(tenant.WithTenantID(context.Background(), 7), edition.TypeCustom)
	companyA, companyB := int64(101), int64(102)
	primary := &model.Customer{ID: "merged-master", TenantID: 7, UnifiedID: "master", Name: "隐藏主档", SourceChannel: "telegram", SourceAccountID: "12", Industry: "home", Phone: "13900139000", CompanyID: &companyB}
	secondary := &model.Customer{ID: "origin-a", TenantID: 7, UnifiedID: "source-a", Name: "可见来源", SourceChannel: "whatsapp", SourceAccountID: "11", Industry: "logistics", Phone: "13800138000", CompanyID: &companyA}
	if err := repository.SaveCRMOrigins(ctx, primary, secondary); err != nil {
		t.Fatal(err)
	}
	if err := database.WithContext(ctx).Create(primary).Error; err != nil {
		t.Fatal(err)
	}
	store := &authConfigStoreStub{rows: []model.ChannelAccountAuthorization{{TenantID: 7, UserID: 3, ChannelAccountID: 11, Role: "viewer", VisibleIndustryScope: `["logistics"]`}}}
	permission := &CustomerPermissionService{scopeSvc: NewBusinessScopeServiceWithReaders(nil, nil), authRepo: store, accountRepo: crmPermissionAccountsForTest()}
	search := NewCrossAccountSearchServiceWithDeps(repository.NewCrossAccountSearchRepositoryWithDB(database), nil, permission)
	rows, total, _, err := search.SearchCustomers(ctx, 7, 3, "可见", "物流", 1, 20)
	if err != nil || total != 1 || len(rows) != 1 || rows[0].ID != primary.ID || rows[0].SourceAccountID != "11" || rows[0].Name != secondary.Name || rows[0].SourceChannel != secondary.SourceChannel || rows[0].Phone != "138****8000" || rows[0].CompanyID == nil || *rows[0].CompanyID != companyA {
		t.Fatalf("合并后仅返回可见来源，并使用统一详情 ID，实际 %+v，计数 %d，错误 %v", rows, total, err)
	}
	rows, total, _, err = search.SearchCustomers(ctx, 7, 3, "隐藏", "", 1, 20)
	if err != nil || total != 0 || len(rows) != 0 {
		t.Fatalf("不可见来源不应命中检索或计数，实际 %+v，计数 %d，错误 %v", rows, total, err)
	}
	if err := store.Revoke(ctx, 7, 3, 11); err != nil {
		t.Fatal(err)
	}
	rows, total, _, err = search.SearchCustomers(ctx, 7, 3, "可见", "物流", 1, 20)
	if err != nil || total != 0 || len(rows) != 0 {
		t.Fatalf("撤销最后一条授权后不应再命中合并客户，实际 %+v，计数 %d，错误 %v", rows, total, err)
	}
}

func TestXCRM04IndependentSearchKeepsAccountIndustryOwnerAndTenantPaired(t *testing.T) {
	previousMode := tenant.CurrentMode()
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() { tenant.SetMode(previousMode) })
	database := testutil.NewTestDB(t, &model.Customer{}, &model.Dictionary{}, &model.DictionaryTransition{})
	ctx := edition.WithContext(tenant.WithTenantID(context.Background(), 7), edition.TypeCustom)
	self, other := uint(3), uint(4)
	for _, customer := range []model.Customer{
		{ID: "a", SourceAccountID: "code-a", Industry: "logistics", OwnerUserID: &self},
		{ID: "b", SourceAccountID: "12", Industry: "home", OwnerUserID: &other},
		{ID: "a-home", SourceAccountID: "11", Industry: "home", OwnerUserID: &self},
		{ID: "b-logistics", SourceAccountID: "12", Industry: "logistics", OwnerUserID: &self},
		{ID: "other-owner", SourceAccountID: "11", Industry: "logistics", OwnerUserID: &other},
		{ID: "unknown", SourceAccountID: "11", OwnerUserID: &self},
		{ID: "merged", SourceAccountID: "12", Industry: "home", MergedIntoID: "b"},
		{ID: "other-tenant", TenantID: 8, SourceAccountID: "12", Industry: "home"},
	} {
		if customer.TenantID == 0 {
			customer.TenantID = 7
		}
		customer.UnifiedID, customer.Name, customer.Phone = customer.ID, "检索样本", "13800138000"
		if err := database.WithContext(tenant.WithTenantID(ctx, customer.TenantID)).Create(&customer).Error; err != nil {
			t.Fatal(err)
		}
	}
	store := &authConfigStoreStub{rows: []model.ChannelAccountAuthorization{
		{TenantID: 7, UserID: 3, ChannelAccountID: 11, Role: "owner", VisibleIndustryScope: `["logistics"]`},
		{TenantID: 7, UserID: 3, ChannelAccountID: 12, Role: "viewer", VisibleIndustryScope: `["home"]`},
	}}
	business := NewBusinessScopeServiceWithReaders(nil, nil)
	permission := &CustomerPermissionService{scopeSvc: business, authRepo: store, accountRepo: crmPermissionAccountsForTest(), customers: repository.NewCRMCustomerRepository()}
	search := NewCrossAccountSearchServiceWithDeps(repository.NewCrossAccountSearchRepositoryWithDB(database), business, permission)
	rows, total, scope, err := search.SearchCustomers(ctx, 7, 3, "样本", "", 1, 1)
	if err != nil || total != 2 || len(rows) != 1 || rows[0].Phone != "138****8000" || scope.AuthorizedAccountCount != 2 || !scope.Restricted {
		t.Fatalf("两条渠道授权应按配对过滤后分页并脱敏，实际 %+v，计数 %d，范围 %+v，错误 %v", rows, total, scope, err)
	}
	for industry, expected := range map[string]string{"logistics": "a", "home": "b"} {
		rows, total, _, err = search.SearchCustomers(ctx, 7, 3, "样本", industry, 1, 20)
		if err != nil || total != 1 || len(rows) != 1 || rows[0].ID != expected {
			t.Fatalf("筛选 %s 应仅可见 %s，实际 %+v，计数 %d，错误 %v", industry, expected, rows, total, err)
		}
	}
	if err := store.Revoke(ctx, 7, 3, 11); err != nil {
		t.Fatal(err)
	}
	rows, total, scope, err = search.SearchCustomers(ctx, 7, 3, "样本", "logistics", 1, 20)
	if err != nil || total != 0 || len(rows) != 0 || scope.AuthorizedAccountCount != 1 {
		t.Fatalf("撤权后旧查询必须立即失效，实际 %+v，计数 %d，范围 %+v，错误 %v", rows, total, scope, err)
	}
	if _, _, _, err := search.SearchCustomers(ctx, 8, 3, "样本", "", 1, 20); err == nil {
		t.Fatal("独立搜索应拒绝与上下文不匹配的租户")
	}
}
