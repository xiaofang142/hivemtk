package router

import (
	"context"
	"errors"
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/service"
)

func TestSupplyChainManualItemAuthorizerRequiresCurrentWriteScope(t *testing.T) {
	previous := tenant.CurrentMode()
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() {
		tenant.ResetRegistryForTest()
		tenant.SetMode(previous)
	})
	const tenantID = uint(741)
	database := testutil.NewTestDB(t,
		&model.SystemUser{},
		&model.Channel{},
		&model.ChannelAccount{},
		&model.BusinessAccountAuthorization{},
		&model.ChannelAccountAuthorization{},
		&model.Customer{},
	)
	if database == nil {
		t.Fatal("test database unavailable")
	}
	ctx := tenant.WithTenantID(context.Background(), tenantID)
	create := func(row any) {
		t.Helper()
		if err := database.WithContext(ctx).Create(row).Error; err != nil {
			t.Fatalf("seed fixture failed: %v", err)
		}
	}
	writer := &model.SystemUser{TenantID: tenantID, Username: "sc-writer-741", Password: "x", Role: model.SystemUserRoleUser, DataScope: model.DataScopeSelf, Enabled: true, Status: 1}
	reader := &model.SystemUser{TenantID: tenantID, Username: "sc-reader-741", Password: "x", Role: model.SystemUserRoleUser, DataScope: model.DataScopeSelf, Enabled: true, Status: 1}
	admin := &model.SystemUser{TenantID: tenantID, Username: "sc-admin-741", Password: "x", Role: model.SystemUserRoleAdmin, DataScope: model.DataScopeAll, Enabled: true, Status: 1}
	create(writer)
	create(reader)
	create(admin)
	create(&model.Channel{TenantID: tenantID, ID: 1, Name: "企业微信", Code: "wecom", Type: "dm", Enabled: true})
	create(&model.ChannelAccount{TenantID: tenantID, ID: 74101, ChannelID: 1, Name: "账号", IdentifyCode: "sc-code-741", DataScope: "{}", Status: 1})
	create(&model.Customer{TenantID: tenantID, ID: "sc-customer-741", UnifiedID: "sc:customer:741", Name: "客户", SourceAccountID: "74101", Industry: "广告"})
	create(&model.BusinessAccountAuthorization{TenantID: tenantID, UserID: writer.ID, Channel: "wecom", AccountID: "74101", Scope: "write"})
	create(&model.BusinessAccountAuthorization{TenantID: tenantID, UserID: reader.ID, Channel: "wecom", AccountID: "74101", Scope: "read"})
	authorizer := &supplyChainManualItemAuthorizer{
		permission: service.NewCustomerPermissionService(),
		database:   database,
	}
	request := service.SupplyChainManualItemAuthorization{
		TenantID: tenantID, CustomerID: "sc-customer-741", SourceAccountID: "74101",
	}
	for _, scenario := range []struct {
		name  string
		actor uint
		want  bool
	}{
		{"writer allowed", writer.ID, true},
		{"reader denied", reader.ID, false},
		{"admin without personal write grant denied", admin.ID, false},
		{"missing actor denied", 0, false},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			request.ActorUserID = scenario.actor
			allowed, err := authorizer.AuthorizeSupplyChainManualItem(ctx, request)
			if err != nil {
				t.Fatalf("authorize failed: %v", err)
			}
			if allowed != scenario.want {
				t.Fatalf("want allowed=%v, got %v", scenario.want, allowed)
			}
		})
	}
}

func TestSupplyChainManualItemAuthorizerRejectsMergedDeletedAndAcceptsCanonicalItem(t *testing.T) {
	previous := tenant.CurrentMode()
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() {
		tenant.ResetRegistryForTest()
		tenant.SetMode(previous)
	})
	const tenantID = uint(742)
	database := testutil.NewTestDB(t,
		&model.SystemUser{},
		&model.Channel{},
		&model.ChannelAccount{},
		&model.BusinessAccountAuthorization{},
		&model.ChannelAccountAuthorization{},
		&model.Customer{},
		&model.SupplyChainItem{},
	)
	if database == nil {
		t.Fatal("test database unavailable")
	}
	ctx := tenant.WithTenantID(context.Background(), tenantID)
	create := func(row any) {
		t.Helper()
		if err := database.WithContext(ctx).Create(row).Error; err != nil {
			t.Fatalf("seed fixture failed: %v", err)
		}
	}
	writer := &model.SystemUser{TenantID: tenantID, Username: "sc-writer-742", Password: "x", Role: model.SystemUserRoleUser, DataScope: model.DataScopeSelf, Enabled: true, Status: 1}
	create(writer)
	create(&model.Channel{TenantID: tenantID, ID: 1, Name: "企业微信", Code: "wecom", Type: "dm", Enabled: true})
	create(&model.ChannelAccount{TenantID: tenantID, ID: 74201, ChannelID: 1, Name: "账号", IdentifyCode: "sc-code-742", DataScope: "{}", Status: 1})
	create(&model.Customer{TenantID: tenantID, ID: "sc-primary-742", UnifiedID: "sc:primary:742", Name: "合并主客户", SourceAccountID: "74201", Industry: "广告"})
	create(&model.Customer{TenantID: tenantID, ID: "sc-secondary-742", UnifiedID: "sc:secondary:742", Name: "合并副客户", SourceAccountID: "74201", Industry: "广告", MergedIntoID: "sc-primary-742"})
	if err := database.WithContext(ctx).Where("tenant_id = ? AND id = ?", tenantID, "sc-secondary-742").Delete(&model.Customer{}).Error; err != nil {
		t.Fatal(err)
	}
	create(&model.Customer{TenantID: tenantID, ID: "sc-deleted-742", UnifiedID: "sc:deleted:742", Name: "已删除客户", SourceAccountID: "74201", Industry: "广告"})
	if err := database.WithContext(ctx).Where("tenant_id = ? AND id = ?", tenantID, "sc-deleted-742").Delete(&model.Customer{}).Error; err != nil {
		t.Fatal(err)
	}
	create(&model.SupplyChainItem{ID: "sc-item-merged-742", TenantID: tenantID, CustomerID: "sc-secondary-742", Role: model.SupplyChainRoleBuyer, SourceAccountID: "74201", Status: "active", CurrentRevision: 1})
	create(&model.BusinessAccountAuthorization{TenantID: tenantID, UserID: writer.ID, Channel: "wecom", AccountID: "74201", Scope: "write"})
	authorizer := &supplyChainManualItemAuthorizer{
		permission: service.NewCustomerPermissionService(),
		database:   database,
	}
	primaryAllowed, err := authorizer.AuthorizeSupplyChainManualItem(ctx, service.SupplyChainManualItemAuthorization{
		TenantID: tenantID, ActorUserID: writer.ID, CustomerID: "sc-primary-742", SourceAccountID: "74201",
	})
	if err != nil || !primaryAllowed {
		t.Fatalf("canonical primary customer must be allowed, allowed=%t err=%v", primaryAllowed, err)
	}
	itemAllowed, err := authorizer.AuthorizeSupplyChainManualItem(ctx, service.SupplyChainManualItemAuthorization{
		TenantID: tenantID, ActorUserID: writer.ID, ItemID: "sc-item-merged-742",
	})
	if err != nil || !itemAllowed {
		t.Fatalf("existing merged-customer item must resolve canonical and allow write, allowed=%t err=%v", itemAllowed, err)
	}
	for _, customerID := range []string{"sc-secondary-742", "sc-deleted-742"} {
		allowed, err := authorizer.AuthorizeSupplyChainManualItem(ctx, service.SupplyChainManualItemAuthorization{
			TenantID: tenantID, ActorUserID: writer.ID, CustomerID: customerID, SourceAccountID: "74201",
		})
		if allowed || !errors.Is(err, service.ErrSupplyChainItemAdminInvalid) {
			t.Fatalf("customer %q must be rejected as invalid, allowed=%t err=%v", customerID, allowed, err)
		}
	}
}
