package router

import (
	"context"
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
