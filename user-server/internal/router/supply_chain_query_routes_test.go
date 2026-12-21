package router

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"testing"
	"time"

	"hivemtk-user/internal/controller"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/repository"
	"hivemtk-user/internal/service"

	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

type supplyChainQuerySQLCapture struct {
	queries []string
}

func (capture *supplyChainQuerySQLCapture) LogMode(logger.LogLevel) logger.Interface {
	return capture
}

func (capture *supplyChainQuerySQLCapture) Info(context.Context, string, ...interface{})  {}
func (capture *supplyChainQuerySQLCapture) Warn(context.Context, string, ...interface{})  {}
func (capture *supplyChainQuerySQLCapture) Error(context.Context, string, ...interface{}) {}
func (capture *supplyChainQuerySQLCapture) Trace(_ context.Context, _ time.Time, fc func() (string, int64), _ error) {
	sql, _ := fc()
	capture.queries = append(capture.queries, sql)
}

type supplyChainQueryProofFixture struct {
	database       *gorm.DB
	permission     *service.CustomerPermissionService
	tenantID       uint
	otherTenantID  uint
	adminUserID    uint
	staffUserID    uint
	otherStaffID   uint
	hubActive      model.MessageHub
	hubOther       model.MessageHub
	hubRecalled    model.MessageHub
	hubOutbound    model.MessageHub
	hubOrphan      model.MessageHub
	hubGroupName   model.MessageHub
	hubChannelDiff model.MessageHub
	hubOtherTenant model.MessageHub
	customerA      model.Customer
	customerB      model.Customer
}

func newSupplyChainQueryProofFixture(t *testing.T) *supplyChainQueryProofFixture {
	t.Helper()
	previous := tenant.CurrentMode()
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() {
		tenant.ResetRegistryForTest()
		tenant.SetMode(previous)
	})
	database := testutil.NewTestDB(t,
		&model.SystemUser{}, &model.Channel{}, &model.ChannelAccount{},
		&model.BusinessAccountAuthorization{}, &model.ChannelAccountAuthorization{},
		&model.Customer{}, &model.MessageHub{},
	)
	if database == nil {
		t.Fatal("test database unavailable")
	}
	const tid = uint(71)
	const other = uint(72)
	const adminID = uint(7)
	const staffID = uint(8)
	const otherStaffID = uint(9)
	ctx71 := tenant.WithTenantID(context.Background(), tid)
	ctx72 := tenant.WithTenantID(context.Background(), other)
	create := func(ctx context.Context, row any) {
		t.Helper()
		if err := database.WithContext(ctx).Create(row).Error; err != nil {
			t.Fatalf("seed fixture failed: %v", err)
		}
	}
	create(ctx71, &model.SystemUser{TenantID: tid, ID: adminID, Username: "supply-admin", Password: "x", Role: model.SystemUserRoleAdmin, DataScope: model.DataScopeAll, Enabled: true, Status: 1})
	create(ctx71, &model.SystemUser{TenantID: tid, ID: staffID, Username: "supply-staff", Password: "x", Role: "staff", DataScope: model.DataScopeSelf, Enabled: true, Status: 1})
	create(ctx71, &model.SystemUser{TenantID: tid, ID: otherStaffID, Username: "supply-other-staff", Password: "x", Role: "staff", DataScope: model.DataScopeSelf, Enabled: true, Status: 1})
	create(ctx71, &model.Channel{TenantID: tid, ID: 1, Name: "企业微信", Code: "wecom", Type: "dm", Enabled: true})
	create(ctx71, &model.ChannelAccount{TenantID: tid, ID: 101, ChannelID: 1, Name: "账号甲", IdentifyCode: "code-a", DataScope: "{}", Status: 1})
	create(ctx71, &model.ChannelAccount{TenantID: tid, ID: 102, ChannelID: 1, Name: "账号乙", IdentifyCode: "code-b", DataScope: "{}", Status: 1})
	create(ctx71, &model.BusinessAccountAuthorization{TenantID: tid, UserID: staffID, Channel: "wecom", AccountID: "101", Scope: "read"})
	create(ctx71, &model.BusinessAccountAuthorization{TenantID: tid, UserID: otherStaffID, Channel: "wecom", AccountID: "102", Scope: "read"})
	create(ctx71, &model.BusinessAccountAuthorization{TenantID: tid, UserID: adminID, Channel: "wecom", AccountID: "101", Scope: "read"})
	create(ctx71, &model.BusinessAccountAuthorization{TenantID: tid, UserID: adminID, Channel: "wecom", AccountID: "102", Scope: "read"})
	occurred := time.Date(2026, 12, 18, 9, 0, 0, 0, time.UTC)
	customerA := model.Customer{
		TenantID: tid, ID: "customer-a", UnifiedID: "qq:member-a", Name: "客户甲",
		SourceChannel: "qq", SourceAccountID: "101", SourceConversationID: "conv-a", SourceMessageID: "msg-a",
		Industry: "广告", QQOpenID: "member-a", CRMOrigins: "[]",
	}
	customerB := model.Customer{
		TenantID: tid, ID: "customer-b", UnifiedID: "qq:member-b", Name: "客户乙",
		SourceChannel: "qq", SourceAccountID: "102", SourceConversationID: "conv-b", SourceMessageID: "msg-b",
		Industry: "广告", QQOpenID: "member-b", CRMOrigins: "[]",
	}
	create(ctx71, &customerA)
	create(ctx71, &customerB)
	hubActive := model.MessageHub{
		TenantID: tid, Platform: "qq", AccountID: "101", ConversationID: "conv-a", MsgID: "msg-a",
		Direction: "inbound", MsgType: "text", SenderID: "member-a", SenderName: "成员甲",
		Content: "需要上海投流", SentAt: occurred,
	}
	hubOther := model.MessageHub{
		TenantID: tid, Platform: "qq", AccountID: "102", ConversationID: "conv-b", MsgID: "msg-b",
		Direction: "inbound", MsgType: "text", SenderID: "member-b", SenderName: "成员乙",
		Content: "承接上海投流", SentAt: occurred,
	}
	create(ctx71, &hubActive)
	create(ctx71, &hubOther)
	create(ctx71, &model.Customer{
		TenantID: tid, ID: "customer-recalled", UnifiedID: "qq:member-recalled", Name: "撤回客户",
		SourceChannel: "qq", SourceAccountID: "101", SourceConversationID: "conv-recalled", SourceMessageID: "msg-recalled",
		Industry: "广告", QQOpenID: "member-recalled", CRMOrigins: "[]",
	})
	hubRecalled := model.MessageHub{
		TenantID: tid, Platform: "qq", AccountID: "101", ConversationID: "conv-recalled", MsgID: "msg-recalled",
		Direction: "inbound", MsgType: "text", SenderID: "member-recalled", SenderName: "撤回成员",
		Content: "已撤回原话", SentAt: occurred, RecalledAt: &occurred,
	}
	create(ctx71, &hubRecalled)
	create(ctx71, &model.Customer{
		TenantID: tid, ID: "customer-outbound", UnifiedID: "qq:member-outbound", Name: "出站客户",
		SourceChannel: "qq", SourceAccountID: "101", SourceConversationID: "conv-outbound", SourceMessageID: "msg-outbound",
		Industry: "广告", QQOpenID: "member-outbound", CRMOrigins: "[]",
	})
	hubOutbound := model.MessageHub{
		TenantID: tid, Platform: "qq", AccountID: "101", ConversationID: "conv-outbound", MsgID: "msg-outbound",
		Direction: "outbound", MsgType: "text", SenderID: "member-outbound", SenderName: "出站成员",
		Content: "出站原话", SentAt: occurred,
	}
	create(ctx71, &hubOutbound)
	hubOrphan := model.MessageHub{
		TenantID: tid, Platform: "qq", AccountID: "101", ConversationID: "conv-orphan", MsgID: "msg-orphan",
		Direction: "inbound", MsgType: "text", SenderID: "member-orphan", SenderName: "孤儿成员",
		Content: "无客户来源原话", SentAt: occurred,
	}
	create(ctx71, &hubOrphan)
	create(ctx71, &model.Customer{
		TenantID: tid, ID: "customer-group-name", UnifiedID: "qq:成员同名", Name: "群昵称客户",
		SourceChannel: "qq", SourceAccountID: "101", SourceConversationID: "conv-group", SourceMessageID: "msg-group",
		Industry: "广告", QQOpenID: "成员同名", CRMOrigins: "[]",
	})
	hubGroupName := model.MessageHub{
		TenantID: tid, Platform: "qq", AccountID: "101", ConversationID: "conv-group", MsgID: "msg-group",
		Direction: "inbound", MsgType: "text", SenderID: "成员同名", SenderName: "成员同名",
		IsGroup: true, GroupID: "group-1", Content: "群昵称原话", SentAt: occurred,
	}
	create(ctx71, &hubGroupName)
	create(ctx71, &model.Customer{
		TenantID: tid, ID: "customer-channel-diff", UnifiedID: "qq:member-channel-diff", Name: "渠道不符客户",
		SourceChannel: "wechat", SourceAccountID: "101", SourceConversationID: "conv-channel-diff", SourceMessageID: "msg-channel-diff",
		Industry: "广告", QQOpenID: "member-channel-diff", CRMOrigins: "[]",
	})
	hubChannelDiff := model.MessageHub{
		TenantID: tid, Platform: "qq", AccountID: "101", ConversationID: "conv-channel-diff", MsgID: "msg-channel-diff",
		Direction: "inbound", MsgType: "text", SenderID: "member-channel-diff", SenderName: "渠道不符成员",
		Content: "渠道不符原话", SentAt: occurred,
	}
	create(ctx71, &hubChannelDiff)
	create(ctx72, &model.Customer{
		TenantID: other, ID: "customer-other-tenant", UnifiedID: "qq:member-other-tenant", Name: "跨租户客户",
		SourceChannel: "qq", SourceAccountID: "101", SourceConversationID: "conv-other-tenant", SourceMessageID: "msg-other-tenant",
		Industry: "广告", QQOpenID: "member-other-tenant", CRMOrigins: "[]",
	})
	hubOtherTenant := model.MessageHub{
		TenantID: other, Platform: "qq", AccountID: "101", ConversationID: "conv-other-tenant", MsgID: "msg-other-tenant",
		Direction: "inbound", MsgType: "text", SenderID: "member-other-tenant", SenderName: "跨租户成员",
		Content: "跨租户原话", SentAt: occurred,
	}
	create(ctx72, &hubOtherTenant)
	return &supplyChainQueryProofFixture{
		database: database, permission: service.NewCustomerPermissionService(),
		tenantID: tid, otherTenantID: other, adminUserID: adminID, staffUserID: staffID, otherStaffID: otherStaffID,
		hubActive: hubActive, hubOther: hubOther, hubRecalled: hubRecalled, hubOutbound: hubOutbound,
		hubOrphan: hubOrphan, hubGroupName: hubGroupName, hubChannelDiff: hubChannelDiff,
		hubOtherTenant: hubOtherTenant, customerA: customerA, customerB: customerB,
	}
}

func (fixture *supplyChainQueryProofFixture) proofProvider() *supplyChainCustomerPermissionProofProvider {
	return &supplyChainCustomerPermissionProofProvider{
		permission: fixture.permission,
		sourcePermissions: service.NewSupplyChainQuerySourcePermissionResolver(
			fixture.permission,
			repository.NewSupplyChainQuerySourceStoreWithDB(fixture.database),
		),
	}
}

func (fixture *supplyChainQueryProofFixture) sourceFromHub(hub model.MessageHub) repository.SupplyChainQuerySourceReference {
	return repository.SupplyChainQuerySourceReference{
		AccountID: hub.AccountID, SessionID: hub.ConversationID,
		MessageID: strconv.FormatUint(uint64(hub.ID), 10), AuthorID: hub.SenderID,
	}
}

func (fixture *supplyChainQueryProofFixture) loadProofs(t *testing.T, tenantID, viewerUserID uint, accountIDs, customerIDs []string, sources []repository.SupplyChainQuerySourceReference) (repository.SupplyChainQueryProofSet, error) {
	t.Helper()
	ctx := tenant.WithTenantID(context.Background(), tenantID)
	return fixture.proofProvider().LoadSupplyChainQueryProofs(ctx, repository.SupplyChainQueryProofRequest{
		TenantID: tenantID, ViewerUserID: viewerUserID,
		AccountIDs: accountIDs, CustomerIDs: customerIDs, Sources: sources,
	})
}

func TestSupplyChainQueryRouteExecutorPushesCanonicalCustomerIDIntoRepository(t *testing.T) {
	previous := tenant.CurrentMode()
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() {
		tenant.ResetRegistryForTest()
		tenant.SetMode(previous)
	})
	database := testutil.NewTestDB(t,
		&model.SystemUser{}, &model.Channel{}, &model.ChannelAccount{},
		&model.BusinessAccountAuthorization{}, &model.ChannelAccountAuthorization{},
		&model.Customer{}, &model.MessageHub{},
		&model.SupplyChainItem{}, &model.SupplyChainItemRevision{}, &model.SupplyChainItemEvidence{},
		&model.SupplyChainMatchPair{}, &model.SupplyChainMatchScopeAuthorization{},
		&model.SupplyChainAgent{}, &model.SupplyChainAccountBinding{}, &model.SupplyChainTask{},
	)
	if database == nil {
		t.Fatal("test database unavailable")
	}
	const tid = uint(71)
	const adminID = uint(7)
	ctx := tenant.WithTenantID(context.Background(), tid)
	create := func(value any) {
		t.Helper()
		if err := database.WithContext(ctx).Create(value).Error; err != nil {
			t.Fatalf("seed fixture failed: %v", err)
		}
	}
	create(&model.SystemUser{TenantID: tid, ID: adminID, Username: "query-route-admin", Password: "x", Role: model.SystemUserRoleAdmin, DataScope: model.DataScopeAll, Enabled: true, Status: 1})
	create(&model.Channel{TenantID: tid, ID: 1, Name: "企业微信", Code: "wecom", Type: "dm", Enabled: true})
	create(&model.ChannelAccount{TenantID: tid, ID: 101, ChannelID: 1, Name: "账号甲", IdentifyCode: "route-code-a", DataScope: "{}", Status: 1})
	create(&model.BusinessAccountAuthorization{TenantID: tid, UserID: adminID, Channel: "wecom", AccountID: "101", Scope: "read"})
	primary := model.Customer{TenantID: tid, ID: "route-customer-a", UnifiedID: "qq:route-a", Name: "路由客户甲", SourceAccountID: "101", Industry: "广告", CRMOrigins: "[]"}
	secondary := model.Customer{TenantID: tid, ID: "route-customer-b", UnifiedID: "qq:route-b", Name: "路由客户乙", SourceAccountID: "101", Industry: "广告", CRMOrigins: "[]"}
	create(&primary)
	create(&secondary)
	items := []model.SupplyChainItem{
		{ID: "route-item-a", TenantID: tid, CustomerID: primary.ID, Role: model.SupplyChainRoleBuyer, SourceAccountID: "101", Status: model.SupplyChainStatusActive, CurrentRevision: 1},
		{ID: "route-item-b", TenantID: tid, CustomerID: secondary.ID, Role: model.SupplyChainRoleBuyer, SourceAccountID: "101", Status: model.SupplyChainStatusActive, CurrentRevision: 1},
	}
	for index := range items {
		create(&items[index])
		create(&model.SupplyChainItemRevision{
			TenantID: tid, ItemID: items[index].ID, Revision: 1,
			Title: "路由条目" + items[index].ID, ProductServiceType: "投流", Description: "路由条目",
			SpecificationsJSON: `{}`, PriceJSON: `{"raw":"预算1000"}`, TimeWindowJSON: `{}`, ContentHash: strings.Repeat("7", 64),
		})
	}
	capture := &supplyChainQuerySQLCapture{}
	database.Logger = capture
	permission := service.NewCustomerPermissionService()
	sourcePermissions := service.NewSupplyChainQuerySourcePermissionResolver(
		permission, repository.NewSupplyChainQuerySourceStoreWithDB(database),
	)
	executor := &supplyChainQueryRouteExecutor{
		permission:      permission,
		channelAccounts: repository.NewChannelAccountRepositoryWithDB(database),
		dataProvider: repository.NewSupplyChainQueryDataProviderWithDB(database, &supplyChainCustomerPermissionProofProvider{
			permission: permission, sourcePermissions: sourcePermissions,
		}),
	}
	projection, err := executor.QuerySupplyChainView(ctx, tid, adminID, controller.SupplyChainQueryViewRequest{
		Surface: service.SupplyChainQuerySurfaceCustomer360, SearchMode: service.SupplyChainQuerySearchModeKeywordStructured,
		CustomerID: primary.ID,
		Pagination: service.SupplyChainQueryPagination{BuyerPage: 1, BuyerPageSize: 10, SellerPage: 1, SellerPageSize: 10},
	})
	if err != nil {
		t.Fatalf("query view failed: %v", err)
	}
	if projection.Status != service.SupplyChainQueryStatusMatched || projection.Buyer.TotalItems != 1 ||
		len(projection.Buyer.Items) != 1 || projection.Buyer.Items[0].ItemID != "route-item-a" {
		t.Fatalf("customer pushdown projection wrong: %+v", projection)
	}
	if projection.Coverage != service.SupplyChainQueryCoverageKeywordStructuredOnly {
		t.Fatalf("search mode must reach service coverage semantics: %q", projection.Coverage)
	}
	pushed := false
	for _, query := range capture.queries {
		if strings.Contains(query, "supply_chain_items") && strings.Contains(query, "customer_id IN") {
			if !strings.Contains(query, primary.ID) {
				t.Fatalf("customer pushdown query missing canonical id: %s", query)
			}
			pushed = true
			break
		}
	}
	if !pushed {
		t.Fatalf("router must push canonical customer_id into repository query, queries=%v", capture.queries)
	}
}

func TestSupplyChainQueryProofProviderResolvesSourcesForViewerScope(t *testing.T) {
	fixture := newSupplyChainQueryProofFixture(t)
	adminProofs, err := fixture.loadProofs(t, fixture.tenantID, fixture.adminUserID,
		[]string{"101", "102"}, []string{"customer-a", "customer-b"},
		[]repository.SupplyChainQuerySourceReference{
			fixture.sourceFromHub(fixture.hubActive),
			fixture.sourceFromHub(fixture.hubOther),
		})
	if err != nil {
		t.Fatalf("admin source proofs failed: %v", err)
	}
	if len(adminProofs.Sources) != 2 {
		t.Fatalf("expected source proofs for every requested source, got %+v", adminProofs.Sources)
	}
	for index, expected := range []repository.SupplyChainQuerySourceReference{
		fixture.sourceFromHub(fixture.hubActive),
		fixture.sourceFromHub(fixture.hubOther),
	} {
		proof := adminProofs.Sources[index]
		if proof.TenantID != fixture.tenantID || proof.ViewerUserID != fixture.adminUserID ||
			proof.AccountID != expected.AccountID || proof.SessionID != expected.SessionID ||
			proof.MessageID != expected.MessageID || proof.AuthorID != expected.AuthorID ||
			!proof.Current || !proof.Allowed {
			t.Fatalf("admin source proof %d mismatch: %+v", index, proof)
		}
	}
	staffProofs, err := fixture.loadProofs(t, fixture.tenantID, fixture.staffUserID,
		[]string{"101", "102"}, []string{"customer-a", "customer-b"},
		[]repository.SupplyChainQuerySourceReference{
			fixture.sourceFromHub(fixture.hubActive),
			fixture.sourceFromHub(fixture.hubOther),
		})
	if err != nil {
		t.Fatalf("staff source proofs failed: %v", err)
	}
	if len(staffProofs.Sources) != 2 {
		t.Fatalf("expected per-source proofs for staff, got %+v", staffProofs.Sources)
	}
	if !staffProofs.Sources[0].Current || !staffProofs.Sources[0].Allowed {
		t.Fatalf("staff should read authorized account source: %+v", staffProofs.Sources[0])
	}
	if staffProofs.Sources[1].Allowed {
		t.Fatalf("staff must not read source from unauthorized account: %+v", staffProofs.Sources[1])
	}
	if len(staffProofs.Accounts) != 2 || !staffProofs.Accounts[0].Allowed || staffProofs.Accounts[1].Allowed {
		t.Fatalf("account proofs must follow viewer scope: %+v", staffProofs.Accounts)
	}
	if len(staffProofs.Customers) != 2 || !staffProofs.Customers[0].Allowed || staffProofs.Customers[1].Allowed {
		t.Fatalf("customer proofs must follow viewer scope: %+v", staffProofs.Customers)
	}
	mergedCustomer := model.Customer{
		TenantID: fixture.tenantID, ID: "customer-merged", UnifiedID: "qq:merged-primary", Name: "合并主客户",
		SourceChannel: "qq", SourceAccountID: "101", SourceConversationID: "conv-a", SourceMessageID: "msg-a",
		Industry: "广告", QQOpenID: "member-a", CRMOrigins: "[]",
	}
	secondary := model.Customer{
		TenantID: fixture.tenantID, ID: "customer-merged-secondary", UnifiedID: "qq:member-b", Name: "合并副来源",
		SourceChannel: "qq", SourceAccountID: "102", SourceConversationID: "conv-b", SourceMessageID: "msg-b",
		Industry: "广告", QQOpenID: "member-b", CRMOrigins: "[]",
	}
	encoded, err := json.Marshal([]model.Customer{mergedCustomer, secondary})
	if err != nil {
		t.Fatalf("encode merged origins failed: %v", err)
	}
	mergedCustomer.CRMOrigins = string(encoded)
	if err := fixture.database.WithContext(tenant.WithTenantID(context.Background(), fixture.tenantID)).Create(&mergedCustomer).Error; err != nil {
		t.Fatalf("seed merged customer failed: %v", err)
	}
	mergedProofs, err := fixture.loadProofs(t, fixture.tenantID, fixture.staffUserID,
		nil, nil, []repository.SupplyChainQuerySourceReference{fixture.sourceFromHub(fixture.hubOther)})
	if err != nil {
		t.Fatalf("merged origin proof failed: %v", err)
	}
	if len(mergedProofs.Sources) != 1 || mergedProofs.Sources[0].Allowed {
		t.Fatalf("staff must not read merged origin on unauthorized account: %+v", mergedProofs.Sources)
	}
	otherStaffProofs, err := fixture.loadProofs(t, fixture.tenantID, fixture.otherStaffID,
		nil, nil, []repository.SupplyChainQuerySourceReference{fixture.sourceFromHub(fixture.hubOther)})
	if err != nil {
		t.Fatalf("merged origin proof for secondary viewer failed: %v", err)
	}
	if len(otherStaffProofs.Sources) != 1 || !otherStaffProofs.Sources[0].Allowed {
		t.Fatalf("viewer of merged secondary account should read origin: %+v", otherStaffProofs.Sources)
	}
}

func TestSupplyChainQueryProofProviderDoesNotGrantAdminRoleAllAccounts(t *testing.T) {
	fixture := newSupplyChainQueryProofFixture(t)
	ctx := tenant.WithTenantID(context.Background(), fixture.tenantID)
	adminWithoutGrants := model.SystemUser{
		TenantID: fixture.tenantID, Username: "supply-admin-no-grants", Password: "x",
		Role: model.SystemUserRoleAdmin, DataScope: model.DataScopeAll, Enabled: true, Status: 1,
	}
	if err := fixture.database.WithContext(ctx).Create(&adminWithoutGrants).Error; err != nil {
		t.Fatal(err)
	}
	proofs, err := fixture.loadProofs(t, fixture.tenantID, adminWithoutGrants.ID,
		[]string{"101", "102"}, []string{"customer-a", "customer-b"},
		[]repository.SupplyChainQuerySourceReference{
			fixture.sourceFromHub(fixture.hubActive),
			fixture.sourceFromHub(fixture.hubOther),
		})
	if err != nil {
		t.Fatalf("admin without personal grants should produce denied proofs: %v", err)
	}
	if len(proofs.Accounts) != 2 || proofs.Accounts[0].Allowed || proofs.Accounts[1].Allowed {
		t.Fatalf("admin role must not grant account read scope: %+v", proofs.Accounts)
	}
	if len(proofs.Customers) != 2 || proofs.Customers[0].Allowed || proofs.Customers[1].Allowed {
		t.Fatalf("admin role must not grant customer read scope: %+v", proofs.Customers)
	}
	if len(proofs.Sources) != 2 || proofs.Sources[0].Allowed || proofs.Sources[1].Allowed {
		t.Fatalf("admin role must not grant source read scope: %+v", proofs.Sources)
	}
}

func TestSupplyChainQueryProofProviderDefaultsSourceStoreToContextDatabase(t *testing.T) {
	fixture := newSupplyChainQueryProofFixture(t)
	ctx := tenant.WithTenantID(context.Background(), fixture.tenantID)
	proofs, err := (&supplyChainCustomerPermissionProofProvider{permission: fixture.permission}).
		LoadSupplyChainQueryProofs(ctx, repository.SupplyChainQueryProofRequest{
			TenantID: fixture.tenantID, ViewerUserID: fixture.adminUserID,
			Sources: []repository.SupplyChainQuerySourceReference{fixture.sourceFromHub(fixture.hubActive)},
		})
	if err != nil {
		t.Fatalf("default source store proof failed: %v", err)
	}
	if len(proofs.Sources) != 1 || !proofs.Sources[0].Current || !proofs.Sources[0].Allowed {
		t.Fatalf("default source store should resolve authorized source: %+v", proofs.Sources)
	}
}

func TestSupplyChainQueryProofProviderFailsClosedForUnverifiedSources(t *testing.T) {
	fixture := newSupplyChainQueryProofFixture(t)
	valid := fixture.sourceFromHub(fixture.hubActive)
	wrongAuthor := valid
	wrongAuthor.AuthorID = "member-other"
	wrongAccount := valid
	wrongAccount.AccountID = "102"
	wrongSession := valid
	wrongSession.SessionID = "conv-other"
	missingMessage := valid
	missingMessage.MessageID = "999999"
	cases := []struct {
		name   string
		source repository.SupplyChainQuerySourceReference
	}{
		{"wrong author", wrongAuthor},
		{"wrong account", wrongAccount},
		{"wrong session", wrongSession},
		{"missing message", missingMessage},
		{"recalled message", fixture.sourceFromHub(fixture.hubRecalled)},
		{"outbound message", fixture.sourceFromHub(fixture.hubOutbound)},
		{"orphan message", fixture.sourceFromHub(fixture.hubOrphan)},
		{"group sender name", fixture.sourceFromHub(fixture.hubGroupName)},
		{"channel mismatch", fixture.sourceFromHub(fixture.hubChannelDiff)},
		{"other tenant message", fixture.sourceFromHub(fixture.hubOtherTenant)},
		{"empty source field", repository.SupplyChainQuerySourceReference{AccountID: "101", SessionID: "conv-a", MessageID: strconv.FormatUint(uint64(fixture.hubActive.ID), 10)}},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			proofs, err := fixture.loadProofs(t, fixture.tenantID, fixture.adminUserID, nil, nil, []repository.SupplyChainQuerySourceReference{testCase.source})
			if err != nil {
				t.Fatalf("denied source should produce proof rather than fail query: %v", err)
			}
			if len(proofs.Sources) != 1 {
				t.Fatalf("expected one proof for requested source, got %+v", proofs.Sources)
			}
			proof := proofs.Sources[0]
			if proof.TenantID != fixture.tenantID || proof.ViewerUserID != fixture.adminUserID || !proof.Current || proof.Allowed {
				t.Fatalf("admin AllAccounts must not bypass source proof: %+v", proof)
			}
		})
	}
}

func TestSupplyChainQueryProofProviderRejectsTenantViewerAndSystemScopeMismatch(t *testing.T) {
	fixture := newSupplyChainQueryProofFixture(t)
	source := fixture.sourceFromHub(fixture.hubActive)
	request := repository.SupplyChainQueryProofRequest{
		TenantID: fixture.tenantID, ViewerUserID: fixture.adminUserID,
		Sources: []repository.SupplyChainQuerySourceReference{source},
	}
	provider := fixture.proofProvider()
	cases := []struct {
		name string
		ctx  context.Context
		req  repository.SupplyChainQueryProofRequest
	}{
		{"tenant mismatch", tenant.WithTenantID(context.Background(), fixture.otherTenantID), request},
		{"system scope", tenant.WithSystemScope(tenant.WithTenantID(context.Background(), fixture.tenantID)), request},
		{"missing tenant", context.Background(), request},
		{"zero viewer", tenant.WithTenantID(context.Background(), fixture.tenantID), repository.SupplyChainQueryProofRequest{TenantID: fixture.tenantID, Sources: []repository.SupplyChainQuerySourceReference{source}}},
		{"zero tenant", tenant.WithTenantID(context.Background(), fixture.tenantID), repository.SupplyChainQueryProofRequest{ViewerUserID: fixture.adminUserID, Sources: []repository.SupplyChainQuerySourceReference{source}}},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			proofs, err := provider.LoadSupplyChainQueryProofs(testCase.ctx, testCase.req)
			if err == nil {
				t.Fatalf("invalid tenant/viewer must fail closed, got proofs %+v", proofs)
			}
			if !errors.Is(err, repository.ErrSupplyChainQueryProofUnavailable) && !errors.Is(err, repository.ErrSupplyChainQueryScopeInvalid) {
				t.Fatalf("unexpected fail-closed error: %v", err)
			}
		})
	}
}

func TestSupplyChainQueryProofProviderCanonicalizesMergedAndRejectsDeletedCustomers(t *testing.T) {
	fixture := newSupplyChainQueryProofFixture(t)
	ctx := tenant.WithTenantID(context.Background(), fixture.tenantID)
	primary := model.Customer{
		TenantID: fixture.tenantID, ID: "query-merged-primary-71", UnifiedID: "qq:query-merged-primary",
		Name: "合并主客户", SourceAccountID: "101", Industry: "广告", CRMOrigins: "[]",
	}
	if err := fixture.database.WithContext(ctx).Create(&primary).Error; err != nil {
		t.Fatal(err)
	}
	if err := fixture.database.WithContext(ctx).Model(&model.Customer{}).
		Where("tenant_id = ? AND id = ?", fixture.tenantID, fixture.customerA.ID).
		UpdateColumn("merged_into_id", primary.ID).Error; err != nil {
		t.Fatal(err)
	}
	if err := fixture.database.WithContext(ctx).
		Where("tenant_id = ? AND id = ?", fixture.tenantID, fixture.customerA.ID).
		Delete(&model.Customer{}).Error; err != nil {
		t.Fatal(err)
	}
	provider := repository.NewSupplyChainQueryDataProviderWithDB(fixture.database, nil)
	resolved, err := provider.ResolveQueryCustomerID(ctx, fixture.tenantID, fixture.customerA.ID)
	if err != nil || resolved != primary.ID {
		t.Fatalf("merged target customer must resolve canonical, got %q err=%v", resolved, err)
	}
	permission := service.NewCustomerPermissionService()
	sourceResolver := service.NewSupplyChainQuerySourcePermissionResolver(permission, repository.NewSupplyChainQuerySourceStoreWithDB(fixture.database))
	proofProvider := &supplyChainCustomerPermissionProofProvider{permission: permission, sourcePermissions: sourceResolver}
	proofs, err := proofProvider.LoadSupplyChainQueryProofs(ctx, repository.SupplyChainQueryProofRequest{
		TenantID: fixture.tenantID, ViewerUserID: fixture.adminUserID,
		CustomerIDs: []string{primary.ID, fixture.customerA.ID},
	})
	if err != nil {
		t.Fatalf("load query proofs failed: %v", err)
	}
	if len(proofs.Customers) != 2 {
		t.Fatalf("unexpected customer proofs: %+v", proofs.Customers)
	}
	if proofs.Customers[0].CustomerID != primary.ID || !proofs.Customers[0].Allowed {
		t.Fatalf("canonical primary customer proof must be allowed: %+v", proofs.Customers[0])
	}
	if proofs.Customers[1].CustomerID != fixture.customerA.ID || proofs.Customers[1].Allowed {
		t.Fatalf("merged secondary customer proof must be denied: %+v", proofs.Customers[1])
	}
	if err := fixture.database.WithContext(ctx).
		Where("tenant_id = ? AND id = ?", fixture.tenantID, fixture.customerB.ID).
		Delete(&model.Customer{}).Error; err != nil {
		t.Fatal(err)
	}
	deletedProofs, err := proofProvider.LoadSupplyChainQueryProofs(ctx, repository.SupplyChainQueryProofRequest{
		TenantID: fixture.tenantID, ViewerUserID: fixture.adminUserID,
		CustomerIDs: []string{fixture.customerB.ID},
	})
	if err != nil {
		t.Fatalf("load deleted customer proof failed: %v", err)
	}
	if len(deletedProofs.Customers) != 1 || deletedProofs.Customers[0].Allowed {
		t.Fatalf("deleted customer proof must be denied: %+v", deletedProofs.Customers)
	}
}
