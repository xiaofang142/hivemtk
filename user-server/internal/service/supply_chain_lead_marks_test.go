package service_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/repository"
	"hivemtk-user/internal/service"

	"gorm.io/gorm"
)

type supplyChainLeadMarkRepositoryStub struct {
	candidates     []repository.SupplyChainLeadMarkCandidateRow
	candidatesErr  error
	hubs           map[int64]model.MessageHub
	hubsErr        error
	customers      map[string]*model.Customer
	resolveErr     error
	listCalls      int
	hubsCalls      int
	resolveCalls   map[string]int
	listTenantID   uint
	listMessageIDs []int64
}

func (stub *supplyChainLeadMarkRepositoryStub) ListSupplyChainLeadMarkCandidates(_ context.Context, tenantID uint, messageHubIDs []int64) ([]repository.SupplyChainLeadMarkCandidateRow, error) {
	stub.listCalls++
	stub.listTenantID = tenantID
	stub.listMessageIDs = append([]int64(nil), messageHubIDs...)
	if stub.candidatesErr != nil {
		return nil, stub.candidatesErr
	}
	return stub.candidates, nil
}

func (stub *supplyChainLeadMarkRepositoryStub) LoadSupplyChainLeadMarkMessageHubs(_ context.Context, _ uint, _ []int64) (map[int64]model.MessageHub, error) {
	stub.hubsCalls++
	if stub.hubsErr != nil {
		return nil, stub.hubsErr
	}
	return stub.hubs, nil
}

func (stub *supplyChainLeadMarkRepositoryStub) ResolveSupplyChainLeadMarkCustomer(_ context.Context, _ uint, itemID string, customerID string, sourceAccountID string) (*model.Customer, error) {
	key := supplyChainLeadMarkCustomerFixtureKey(itemID, customerID, sourceAccountID)
	if stub.resolveCalls == nil {
		stub.resolveCalls = make(map[string]int)
	}
	stub.resolveCalls[key]++
	if stub.resolveErr != nil {
		return nil, stub.resolveErr
	}
	if customer := stub.customers[key]; customer != nil {
		return customer, nil
	}
	return nil, repository.ErrSupplyChainNotificationDetailForbidden
}

type supplyChainLeadMarkServiceFixture struct {
	database         *gorm.DB
	tenantID         uint
	otherTenantID    uint
	viewerUserID     uint
	adminUserID      uint
	hubA             model.MessageHub
	hubC             model.MessageHub
	hubDeniedSource  model.MessageHub
	hubRecalled      model.MessageHub
	hubOutbound      model.MessageHub
	hubUnauthorized  model.MessageHub
	hubMissingSender model.MessageHub
	customerA        model.Customer
	customerB        model.Customer
	customerC        model.Customer
}

func newSupplyChainLeadMarkServiceFixture(t *testing.T) *supplyChainLeadMarkServiceFixture {
	t.Helper()
	previous := tenant.CurrentMode()
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() {
		tenant.ResetRegistryForTest()
		tenant.SetMode(previous)
	})
	database := testutil.NewTestDB(t,
		&model.SystemUser{},
		&model.Channel{},
		&model.ChannelAccount{},
		&model.BusinessAccountAuthorization{},
		&model.ChannelAccountAuthorization{},
		&model.Customer{},
		&model.MessageHub{},
	)
	if database == nil {
		t.Fatal("test database unavailable")
	}
	const tid = uint(81)
	const other = uint(82)
	const viewerID = uint(8101)
	const adminID = uint(8102)
	ctx := tenant.WithTenantID(context.Background(), tid)
	mustCreate := func(value any) {
		t.Helper()
		if err := database.WithContext(ctx).Create(value).Error; err != nil {
			t.Fatalf("seed fixture failed: %v", err)
		}
	}
	mustCreate(&model.SystemUser{
		TenantID: tid, ID: viewerID, Username: "lead-viewer-81", Password: "x",
		Role: model.SystemUserRoleUser, DataScope: model.DataScopeSelf, Enabled: true, Status: 1,
	})
	mustCreate(&model.SystemUser{
		TenantID: tid, ID: adminID, Username: "lead-admin-81", Password: "x",
		Role: model.SystemUserRoleAdmin, DataScope: model.DataScopeAll, Enabled: true, Status: 1,
	})
	mustCreate(&model.Channel{TenantID: tid, ID: 1, Name: "企业微信", Code: "wecom", Type: "dm", Enabled: true})
	mustCreate(&model.ChannelAccount{TenantID: tid, ID: 101, GroupCode: "wecom", Name: "账号101", IdentifyCode: "lead-code-101", DataScope: "{}", Status: 1})
	mustCreate(&model.ChannelAccount{TenantID: tid, ID: 102, GroupCode: "wecom", Name: "账号102", IdentifyCode: "lead-code-102", DataScope: "{}", Status: 1})
	mustCreate(&model.BusinessAccountAuthorization{
		TenantID: tid, UserID: viewerID, GroupCode: "wecom", AccountID: "101", Scope: "read",
	})
	occurred := time.Date(2026, 12, 18, 9, 0, 0, 0, time.UTC)
	customerA := model.Customer{
		TenantID: tid, ID: "lead-customer-a", UnifiedID: "qq:lead-member-a", Name: "客户甲",
		SourceChannel: "qq", SourceAccountID: "101", SourceConversationID: "conv-a", SourceMessageID: "msg-a",
		Industry: "广告", QQOpenID: "lead-member-a", CRMOrigins: "[]",
	}
	customerB := model.Customer{
		TenantID: tid, ID: "lead-customer-b", UnifiedID: "qq:lead-member-b", Name: "客户乙",
		SourceChannel: "qq", SourceAccountID: "102", SourceConversationID: "conv-b", SourceMessageID: "msg-b",
		Industry: "广告", QQOpenID: "lead-member-b", CRMOrigins: "[]",
	}
	customerC := model.Customer{
		TenantID: tid, ID: "lead-customer-c", UnifiedID: "qq:lead-member-c", Name: "客户丙",
		SourceChannel: "qq", SourceAccountID: "101", SourceConversationID: "conv-c", SourceMessageID: "msg-c",
		Industry: "广告", QQOpenID: "lead-member-c", CRMOrigins: "[]",
	}
	mustCreate(&customerA)
	mustCreate(&customerB)
	mustCreate(&customerC)
	hubA := model.MessageHub{
		TenantID: tid, GroupCode: "qq", AccountID: "101", ConversationID: "conv-a",
		MsgID: "msg-a", Direction: "inbound", MsgType: "text", SenderID: "lead-member-a",
		Content: "需要上海投流", SentAt: occurred,
	}
	hubC := model.MessageHub{
		TenantID: tid, GroupCode: "qq", AccountID: "101", ConversationID: "conv-c",
		MsgID: "msg-c", Direction: "inbound", MsgType: "text", SenderID: "lead-member-c",
		Content: "需要剪辑", SentAt: occurred,
	}
	hubDeniedSource := model.MessageHub{
		TenantID: tid, GroupCode: "qq", AccountID: "101", ConversationID: "conv-denied",
		MsgID: "msg-denied", Direction: "inbound", MsgType: "text", SenderID: "lead-member-denied",
		Content: "无来源客户", SentAt: occurred,
	}
	hubRecalled := model.MessageHub{
		TenantID: tid, GroupCode: "qq", AccountID: "101", ConversationID: "conv-a",
		MsgID: "msg-recalled", Direction: "inbound", MsgType: "text", SenderID: "lead-member-a",
		Content: "已撤回", SentAt: occurred, RecalledAt: &occurred,
	}
	hubOutbound := model.MessageHub{
		TenantID: tid, GroupCode: "qq", AccountID: "101", ConversationID: "conv-a",
		MsgID: "msg-outbound", Direction: "outbound", MsgType: "text", SenderID: "lead-member-a",
		Content: "出站", SentAt: occurred,
	}
	hubUnauthorized := model.MessageHub{
		TenantID: tid, GroupCode: "qq", AccountID: "102", ConversationID: "conv-b",
		MsgID: "msg-b", Direction: "inbound", MsgType: "text", SenderID: "lead-member-b",
		Content: "无权限账号", SentAt: occurred,
	}
	hubMissingSender := model.MessageHub{
		TenantID: tid, GroupCode: "qq", AccountID: "101", ConversationID: "conv-a",
		MsgID: "msg-missing-sender", Direction: "inbound", MsgType: "text", SenderID: "",
		Content: "缺少发送者", SentAt: occurred,
	}
	for _, hub := range []*model.MessageHub{&hubA, &hubC, &hubDeniedSource, &hubRecalled, &hubOutbound, &hubUnauthorized, &hubMissingSender} {
		mustCreate(hub)
	}
	return &supplyChainLeadMarkServiceFixture{
		database: database, tenantID: tid, otherTenantID: other,
		viewerUserID: viewerID, adminUserID: adminID,
		hubA: hubA, hubC: hubC, hubDeniedSource: hubDeniedSource, hubRecalled: hubRecalled,
		hubOutbound: hubOutbound, hubUnauthorized: hubUnauthorized, hubMissingSender: hubMissingSender,
		customerA: customerA, customerB: customerB, customerC: customerC,
	}
}

func supplyChainLeadMarkCustomerFixtureKey(itemID, customerID, sourceAccountID string) string {
	return itemID + "|" + customerID + "|" + sourceAccountID
}

func newSupplyChainLeadMarkServiceUnderTest(fixture *supplyChainLeadMarkServiceFixture) (service.SupplyChainLeadMarkService, *supplyChainLeadMarkRepositoryStub) {
	permission := service.NewCustomerPermissionService()
	sourceResolver := service.NewSupplyChainQuerySourcePermissionResolver(
		permission,
		repository.NewSupplyChainQuerySourceStoreWithDB(fixture.database),
	)
	stub := &supplyChainLeadMarkRepositoryStub{resolveCalls: make(map[string]int)}
	return service.NewSupplyChainLeadMarkService(stub, permission, sourceResolver), stub
}

func TestSupplyChainLeadMarkServiceFiltersAuthorizesAndAggregates(t *testing.T) {
	fixture := newSupplyChainLeadMarkServiceFixture(t)
	leadMarkService, stub := newSupplyChainLeadMarkServiceUnderTest(fixture)
	ctx := tenant.WithTenantID(context.Background(), fixture.tenantID)
	customerSeller := &model.Customer{
		TenantID: fixture.tenantID, ID: "lead-customer-seller", Name: "卖方丙",
		SourceAccountID: "101", Industry: "广告",
	}
	stub.hubs = map[int64]model.MessageHub{
		int64(fixture.hubA.ID):             fixture.hubA,
		int64(fixture.hubC.ID):             fixture.hubC,
		int64(fixture.hubDeniedSource.ID):  fixture.hubDeniedSource,
		int64(fixture.hubRecalled.ID):      fixture.hubRecalled,
		int64(fixture.hubOutbound.ID):      fixture.hubOutbound,
		int64(fixture.hubUnauthorized.ID):  fixture.hubUnauthorized,
		int64(fixture.hubMissingSender.ID): fixture.hubMissingSender,
	}
	stub.customers = map[string]*model.Customer{
		supplyChainLeadMarkCustomerFixtureKey("item-buyer", fixture.customerA.ID, "101"): &fixture.customerA,
		supplyChainLeadMarkCustomerFixtureKey("item-seller", customerSeller.ID, "101"):   customerSeller,
		supplyChainLeadMarkCustomerFixtureKey("item-c", fixture.customerC.ID, "101"):     &fixture.customerC,
	}
	stub.candidates = []repository.SupplyChainLeadMarkCandidateRow{
		{MessageHubID: int64(fixture.hubA.ID), TaskChannelAccountID: "101", ItemID: "item-buyer", ItemRole: model.SupplyChainRoleBuyer, ItemCustomerID: fixture.customerA.ID, ItemSourceAccountID: "101"},
		{MessageHubID: int64(fixture.hubA.ID), TaskChannelAccountID: "101", ItemID: "item-buyer", ItemRole: model.SupplyChainRoleBuyer, ItemCustomerID: fixture.customerA.ID, ItemSourceAccountID: "101"},
		{MessageHubID: int64(fixture.hubA.ID), TaskChannelAccountID: "101", ItemID: "item-seller", ItemRole: model.SupplyChainRoleSeller, ItemCustomerID: customerSeller.ID, ItemSourceAccountID: "101"},
		{MessageHubID: int64(fixture.hubA.ID), TaskChannelAccountID: "101", ItemID: "item-mismatch", ItemRole: model.SupplyChainRoleBuyer, ItemCustomerID: fixture.customerA.ID, ItemSourceAccountID: "102"},
		{MessageHubID: int64(fixture.hubA.ID), TaskChannelAccountID: "101", ItemID: "item-bad-role", ItemRole: "other", ItemCustomerID: fixture.customerA.ID, ItemSourceAccountID: "101"},
		{MessageHubID: int64(fixture.hubA.ID), TaskChannelAccountID: "101", ItemID: "", ItemRole: model.SupplyChainRoleBuyer, ItemCustomerID: fixture.customerA.ID, ItemSourceAccountID: "101"},
		{MessageHubID: int64(fixture.hubA.ID), TaskChannelAccountID: "101", ItemID: "item-missing-customer", ItemRole: model.SupplyChainRoleBuyer, ItemCustomerID: "missing-customer", ItemSourceAccountID: "101"},
		{MessageHubID: int64(fixture.hubA.ID), TaskChannelAccountID: "101", ItemID: "item-missing-customer", ItemRole: model.SupplyChainRoleBuyer, ItemCustomerID: "missing-customer", ItemSourceAccountID: "101"},
		{MessageHubID: int64(fixture.hubC.ID), TaskChannelAccountID: "101", ItemID: "item-c", ItemRole: model.SupplyChainRoleBuyer, ItemCustomerID: fixture.customerC.ID, ItemSourceAccountID: "101"},
		{MessageHubID: int64(fixture.hubDeniedSource.ID), TaskChannelAccountID: "101", ItemID: "item-denied-source", ItemRole: model.SupplyChainRoleBuyer, ItemCustomerID: fixture.customerA.ID, ItemSourceAccountID: "101"},
		{MessageHubID: int64(fixture.hubRecalled.ID), TaskChannelAccountID: "101", ItemID: "item-recalled", ItemRole: model.SupplyChainRoleBuyer, ItemCustomerID: fixture.customerA.ID, ItemSourceAccountID: "101"},
		{MessageHubID: int64(fixture.hubOutbound.ID), TaskChannelAccountID: "101", ItemID: "item-outbound", ItemRole: model.SupplyChainRoleBuyer, ItemCustomerID: fixture.customerA.ID, ItemSourceAccountID: "101"},
		{MessageHubID: int64(fixture.hubMissingSender.ID), TaskChannelAccountID: "101", ItemID: "item-missing-sender", ItemRole: model.SupplyChainRoleBuyer, ItemCustomerID: fixture.customerA.ID, ItemSourceAccountID: "101"},
		{MessageHubID: int64(fixture.hubUnauthorized.ID), TaskChannelAccountID: "102", ItemID: "item-unauthorized", ItemRole: model.SupplyChainRoleBuyer, ItemCustomerID: fixture.customerB.ID, ItemSourceAccountID: "102"},
		{MessageHubID: 999999, TaskChannelAccountID: "101", ItemID: "item-missing-hub", ItemRole: model.SupplyChainRoleBuyer, ItemCustomerID: fixture.customerA.ID, ItemSourceAccountID: "101"},
	}
	marks, err := leadMarkService.ListSupplyChainLeadMarks(ctx, service.SupplyChainLeadMarkRequest{
		TenantID: fixture.tenantID, ViewerUserID: fixture.viewerUserID,
		MessageHubIDs: []int64{
			int64(fixture.hubC.ID), int64(fixture.hubA.ID), int64(fixture.hubC.ID),
			int64(fixture.hubDeniedSource.ID), int64(fixture.hubRecalled.ID),
		},
	})
	if err != nil {
		t.Fatalf("list lead marks failed: %v", err)
	}
	if len(marks) != 2 {
		t.Fatalf("expected two authorized lead marks, got %+v", marks)
	}
	if marks[0].MessageHubID != int64(fixture.hubC.ID) || !marks[0].IsLead ||
		marks[0].ItemCount != 1 || len(marks[0].Roles) != 1 || marks[0].Roles[0] != model.SupplyChainRoleBuyer {
		t.Fatalf("first lead mark mismatch: %+v", marks[0])
	}
	if marks[1].MessageHubID != int64(fixture.hubA.ID) || !marks[1].IsLead ||
		marks[1].ItemCount != 2 || len(marks[1].Roles) != 2 ||
		marks[1].Roles[0] != model.SupplyChainRoleBuyer || marks[1].Roles[1] != model.SupplyChainRoleSeller {
		t.Fatalf("second lead mark mismatch: %+v", marks[1])
	}
	if stub.listCalls != 1 || stub.listTenantID != fixture.tenantID ||
		len(stub.listMessageIDs) != 4 ||
		stub.listMessageIDs[0] != int64(fixture.hubC.ID) ||
		stub.listMessageIDs[1] != int64(fixture.hubA.ID) ||
		stub.listMessageIDs[2] != int64(fixture.hubDeniedSource.ID) ||
		stub.listMessageIDs[3] != int64(fixture.hubRecalled.ID) {
		t.Fatalf("message IDs must be deduped in request order before repository load: %+v", stub.listMessageIDs)
	}
	buyerKey := supplyChainLeadMarkCustomerFixtureKey("item-buyer", fixture.customerA.ID, "101")
	if stub.resolveCalls[buyerKey] != 1 {
		t.Fatalf("duplicate customer resolution must be cached, calls=%d", stub.resolveCalls[buyerKey])
	}
	missingKey := supplyChainLeadMarkCustomerFixtureKey("item-missing-customer", "missing-customer", "101")
	if stub.resolveCalls[missingKey] != 1 {
		t.Fatalf("denied customer resolution must be cached, calls=%d", stub.resolveCalls[missingKey])
	}
	if stub.resolveCalls[supplyChainLeadMarkCustomerFixtureKey("item-denied-source", fixture.customerA.ID, "101")] != 0 {
		t.Fatalf("source denied candidate must stop before customer resolution: %+v", stub.resolveCalls)
	}
}

func TestSupplyChainLeadMarkServiceEnforcesExplicitGrantsAndCustomerChecks(t *testing.T) {
	fixture := newSupplyChainLeadMarkServiceFixture(t)
	ctx := tenant.WithTenantID(context.Background(), fixture.tenantID)
	leadMarkService, stub := newSupplyChainLeadMarkServiceUnderTest(fixture)
	stub.hubs = map[int64]model.MessageHub{
		int64(fixture.hubA.ID):            fixture.hubA,
		int64(fixture.hubDeniedSource.ID): fixture.hubDeniedSource,
	}
	adminMarks, err := leadMarkService.ListSupplyChainLeadMarks(ctx, service.SupplyChainLeadMarkRequest{
		TenantID: fixture.tenantID, ViewerUserID: fixture.adminUserID,
		MessageHubIDs: []int64{int64(fixture.hubA.ID)},
	})
	if err != nil {
		t.Fatalf("admin query failed: %v", err)
	}
	if len(adminMarks) != 0 || stub.listCalls != 0 {
		t.Fatalf("admin without explicit grants must receive empty result without repository access: marks=%+v calls=%d", adminMarks, stub.listCalls)
	}
	merged := model.Customer{
		TenantID: fixture.tenantID, ID: "lead-customer-merged", Name: "合并副档",
		MergedIntoID: fixture.customerA.ID, SourceAccountID: "101",
	}
	deletedAt := gorm.DeletedAt{Time: time.Now().UTC(), Valid: true}
	deleted := model.Customer{
		TenantID: fixture.tenantID, ID: "lead-customer-deleted", Name: "已删除客户",
		SourceAccountID: "101", DeletedAt: deletedAt,
	}
	emptyName := model.Customer{
		TenantID: fixture.tenantID, ID: "lead-customer-empty-name", Name: " ",
		SourceAccountID: "101",
	}
	otherTenant := model.Customer{
		TenantID: fixture.otherTenantID, ID: "lead-customer-other-tenant", Name: "跨租户客户",
		SourceAccountID: "101",
	}
	stub.customers = map[string]*model.Customer{
		supplyChainLeadMarkCustomerFixtureKey("item-valid", fixture.customerA.ID, "101"):     &fixture.customerA,
		supplyChainLeadMarkCustomerFixtureKey("item-no-access", fixture.customerB.ID, "101"): &fixture.customerB,
		supplyChainLeadMarkCustomerFixtureKey("item-merged", merged.ID, "101"):               &merged,
		supplyChainLeadMarkCustomerFixtureKey("item-deleted", deleted.ID, "101"):             &deleted,
		supplyChainLeadMarkCustomerFixtureKey("item-empty-name", emptyName.ID, "101"):        &emptyName,
		supplyChainLeadMarkCustomerFixtureKey("item-other-tenant", otherTenant.ID, "101"):    &otherTenant,
	}
	stub.candidates = []repository.SupplyChainLeadMarkCandidateRow{
		{MessageHubID: int64(fixture.hubA.ID), TaskChannelAccountID: "101", ItemID: "item-valid", ItemRole: model.SupplyChainRoleBuyer, ItemCustomerID: fixture.customerA.ID, ItemSourceAccountID: "101"},
		{MessageHubID: int64(fixture.hubA.ID), TaskChannelAccountID: "101", ItemID: "item-no-access", ItemRole: model.SupplyChainRoleBuyer, ItemCustomerID: fixture.customerB.ID, ItemSourceAccountID: "101"},
		{MessageHubID: int64(fixture.hubA.ID), TaskChannelAccountID: "101", ItemID: "item-merged", ItemRole: model.SupplyChainRoleBuyer, ItemCustomerID: merged.ID, ItemSourceAccountID: "101"},
		{MessageHubID: int64(fixture.hubA.ID), TaskChannelAccountID: "101", ItemID: "item-deleted", ItemRole: model.SupplyChainRoleBuyer, ItemCustomerID: deleted.ID, ItemSourceAccountID: "101"},
		{MessageHubID: int64(fixture.hubA.ID), TaskChannelAccountID: "101", ItemID: "item-empty-name", ItemRole: model.SupplyChainRoleBuyer, ItemCustomerID: emptyName.ID, ItemSourceAccountID: "101"},
		{MessageHubID: int64(fixture.hubA.ID), TaskChannelAccountID: "101", ItemID: "item-other-tenant", ItemRole: model.SupplyChainRoleBuyer, ItemCustomerID: otherTenant.ID, ItemSourceAccountID: "101"},
		{MessageHubID: int64(fixture.hubDeniedSource.ID), TaskChannelAccountID: "101", ItemID: "item-denied-source", ItemRole: model.SupplyChainRoleBuyer, ItemCustomerID: fixture.customerA.ID, ItemSourceAccountID: "101"},
	}
	marks, err := leadMarkService.ListSupplyChainLeadMarks(ctx, service.SupplyChainLeadMarkRequest{
		TenantID: fixture.tenantID, ViewerUserID: fixture.viewerUserID,
		MessageHubIDs: []int64{int64(fixture.hubDeniedSource.ID), int64(fixture.hubA.ID)},
	})
	if err != nil {
		t.Fatalf("list lead marks failed: %v", err)
	}
	if len(marks) != 1 || marks[0].MessageHubID != int64(fixture.hubA.ID) ||
		marks[0].ItemCount != 1 || len(marks[0].Roles) != 1 || marks[0].Roles[0] != model.SupplyChainRoleBuyer {
		t.Fatalf("only authorized customer item should remain: %+v", marks)
	}
}

func TestSupplyChainLeadMarkServiceRejectsInvalidRequestsAndPropagatesErrors(t *testing.T) {
	fixture := newSupplyChainLeadMarkServiceFixture(t)
	leadMarkService, stub := newSupplyChainLeadMarkServiceUnderTest(fixture)
	validRequest := service.SupplyChainLeadMarkRequest{
		TenantID: fixture.tenantID, ViewerUserID: fixture.viewerUserID,
		MessageHubIDs: []int64{int64(fixture.hubA.ID)},
	}
	validCtx := tenant.WithTenantID(context.Background(), fixture.tenantID)
	overLimit := make([]int64, service.SupplyChainLeadMarkMessageIDLimit+1)
	for index := range overLimit {
		overLimit[index] = int64(index + 1)
	}
	scopeCases := []struct {
		name    string
		ctx     context.Context
		request service.SupplyChainLeadMarkRequest
	}{
		{"nil context", nil, validRequest},
		{"missing tenant", context.Background(), validRequest},
		{"tenant mismatch", tenant.WithTenantID(context.Background(), fixture.otherTenantID), validRequest},
		{"system scope", tenant.WithSystemScope(validCtx), validRequest},
		{"zero tenant", validCtx, service.SupplyChainLeadMarkRequest{ViewerUserID: fixture.viewerUserID, MessageHubIDs: validRequest.MessageHubIDs}},
		{"zero viewer", validCtx, service.SupplyChainLeadMarkRequest{TenantID: fixture.tenantID, MessageHubIDs: validRequest.MessageHubIDs}},
	}
	for _, testCase := range scopeCases {
		t.Run(testCase.name, func(t *testing.T) {
			if _, err := leadMarkService.ListSupplyChainLeadMarks(testCase.ctx, testCase.request); !errors.Is(err, service.ErrSupplyChainLeadMarkScopeInvalid) {
				t.Fatalf("invalid request scope must fail closed, got %v", err)
			}
		})
	}
	for _, invalidIDs := range [][]int64{nil, {0}, {-1}, overLimit} {
		if _, err := leadMarkService.ListSupplyChainLeadMarks(validCtx, service.SupplyChainLeadMarkRequest{
			TenantID: fixture.tenantID, ViewerUserID: fixture.viewerUserID, MessageHubIDs: invalidIDs,
		}); !errors.Is(err, service.ErrSupplyChainLeadMarkInputInvalid) {
			t.Fatalf("invalid message IDs %v must be rejected, got %v", invalidIDs, err)
		}
	}
	if stub.listCalls != 0 {
		t.Fatalf("invalid requests must not call repository, calls=%d", stub.listCalls)
	}
	if _, err := service.NewSupplyChainLeadMarkService(nil, nil, nil).ListSupplyChainLeadMarks(validCtx, validRequest); !errors.Is(err, service.ErrSupplyChainLeadMarkScopeInvalid) {
		t.Fatalf("nil service dependencies must fail closed, got %v", err)
	}
	stub.candidatesErr = repository.ErrSupplyChainLeadMarkInputInvalid
	if _, err := leadMarkService.ListSupplyChainLeadMarks(validCtx, validRequest); !errors.Is(err, service.ErrSupplyChainLeadMarkInputInvalid) {
		t.Fatalf("repository input error must map to service input error, got %v", err)
	}
	stub.candidatesErr = repository.ErrSupplyChainLeadMarkScopeInvalid
	if _, err := leadMarkService.ListSupplyChainLeadMarks(validCtx, validRequest); !errors.Is(err, service.ErrSupplyChainLeadMarkScopeInvalid) {
		t.Fatalf("repository scope error must map to service scope error, got %v", err)
	}
	stub.candidatesErr = nil
	stub.candidates = []repository.SupplyChainLeadMarkCandidateRow{
		{MessageHubID: int64(fixture.hubA.ID), TaskChannelAccountID: "101", ItemID: "item-a", ItemRole: model.SupplyChainRoleBuyer, ItemCustomerID: fixture.customerA.ID, ItemSourceAccountID: "101"},
	}
	stub.hubs = map[int64]model.MessageHub{int64(fixture.hubA.ID): fixture.hubA}
	stub.hubsErr = errors.New("synthetic lead mark hub backend failure")
	if _, err := leadMarkService.ListSupplyChainLeadMarks(validCtx, validRequest); err == nil || errors.Is(err, service.ErrSupplyChainLeadMarkScopeInvalid) {
		t.Fatalf("hub load backend error must be propagated as internal error, got %v", err)
	}
	stub.hubsErr = nil
	stub.resolveErr = errors.Join(repository.ErrSupplyChainNotificationDetailUnavailable, errors.New("synthetic customer backend failure"))
	if _, err := leadMarkService.ListSupplyChainLeadMarks(validCtx, validRequest); err == nil {
		t.Fatalf("customer resolution backend error must be propagated")
	}
}

func TestSupplyChainLeadMarkServiceMergesCanonicalCustomerAndExcludesDeleted(t *testing.T) {
	fixture := newSupplyChainLeadMarkServiceFixture(t)
	ctx := tenant.WithTenantID(context.Background(), fixture.tenantID)
	leadMarkService, stub := newSupplyChainLeadMarkServiceUnderTest(fixture)
	stub.hubs = map[int64]model.MessageHub{int64(fixture.hubA.ID): fixture.hubA}
	stub.customers = map[string]*model.Customer{
		supplyChainLeadMarkCustomerFixtureKey("item-valid", fixture.customerA.ID, "101"):      &fixture.customerA,
		supplyChainLeadMarkCustomerFixtureKey("item-merged", "lead-customer-merged", "101"):   &fixture.customerA,
		supplyChainLeadMarkCustomerFixtureKey("item-deleted", "lead-customer-deleted", "101"): nil,
	}
	stub.candidates = []repository.SupplyChainLeadMarkCandidateRow{
		{MessageHubID: int64(fixture.hubA.ID), TaskChannelAccountID: "101", ItemID: "item-valid", ItemRole: model.SupplyChainRoleBuyer, ItemCustomerID: fixture.customerA.ID, ItemSourceAccountID: "101"},
		{MessageHubID: int64(fixture.hubA.ID), TaskChannelAccountID: "101", ItemID: "item-merged", ItemRole: model.SupplyChainRoleSeller, ItemCustomerID: "lead-customer-merged", ItemSourceAccountID: "101"},
		{MessageHubID: int64(fixture.hubA.ID), TaskChannelAccountID: "101", ItemID: "item-deleted", ItemRole: model.SupplyChainRoleBuyer, ItemCustomerID: "lead-customer-deleted", ItemSourceAccountID: "101"},
	}
	marks, err := leadMarkService.ListSupplyChainLeadMarks(ctx, service.SupplyChainLeadMarkRequest{
		TenantID: fixture.tenantID, ViewerUserID: fixture.viewerUserID,
		MessageHubIDs: []int64{int64(fixture.hubA.ID)},
	})
	if err != nil {
		t.Fatalf("list lead marks failed: %v", err)
	}
	if len(marks) != 1 || marks[0].MessageHubID != int64(fixture.hubA.ID) ||
		marks[0].ItemCount != 2 || len(marks[0].Roles) != 2 {
		t.Fatalf("merged canonical items must aggregate and deleted item must be excluded: %+v", marks)
	}
}
