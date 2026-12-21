package router

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/service"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

type supplyChainCustomerTagsRoutesFixture struct {
	database        *gorm.DB
	tenantID        uint
	otherTenantID   uint
	viewerUserID    uint
	outsiderUserID  uint
	buyerCustomerID string
	emptyCustomerID string
	mergedPrimary   string
	mergedSecondary string
	deletedCustomer string
	hiddenCustomer  string
	buyerHub        model.MessageHub
}

func newSupplyChainCustomerTagsRoutesFixture(t *testing.T) *supplyChainCustomerTagsRoutesFixture {
	t.Helper()
	previous := tenant.CurrentMode()
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() {
		tenant.ResetRegistryForTest()
		tenant.SetMode(previous)
	})
	const tid = uint(741)
	const other = uint(742)
	const viewerID = uint(7401)
	const outsiderID = uint(7402)
	database := testutil.NewTestDB(t,
		&model.SystemUser{}, &model.Channel{}, &model.ChannelAccount{},
		&model.BusinessAccountAuthorization{}, &model.ChannelAccountAuthorization{},
		&model.Customer{}, &model.MessageHub{},
		&model.SupplyChainAgent{}, &model.SupplyChainAccountBinding{},
		&model.SupplyChainMatchScopeAuthorization{}, &model.SupplyChainMatchScopeAuditEvent{},
		&model.SupplyChainItem{}, &model.SupplyChainItemRevision{}, &model.SupplyChainItemEvidence{},
		&model.SupplyChainMatchPair{}, &model.SupplyChainTask{}, &model.CustomerTagAssignment{},
	)
	if database == nil {
		t.Fatal("test database unavailable")
	}
	ctx := tenant.WithTenantID(context.Background(), tid)
	create := func(value any) {
		t.Helper()
		if err := database.WithContext(ctx).Create(value).Error; err != nil {
			t.Fatalf("seed fixture %T: %v", value, err)
		}
	}
	create(&model.SystemUser{TenantID: tid, ID: viewerID, Username: "tags-viewer-741", Password: "x", Role: "staff", DataScope: model.DataScopeSelf, Enabled: true, Status: 1})
	create(&model.SystemUser{TenantID: tid, ID: outsiderID, Username: "tags-outsider-741", Password: "x", Role: "staff", DataScope: model.DataScopeSelf, Enabled: true, Status: 1})
	create(&model.Channel{TenantID: tid, ID: 1, Name: "企业微信", Code: "wecom", Type: "dm", Enabled: true})
	create(&model.ChannelAccount{TenantID: tid, ID: 201, ChannelID: 1, Name: "账号甲", IdentifyCode: "tags-code-201", DataScope: "{}", Status: 1})
	create(&model.ChannelAccount{TenantID: tid, ID: 202, ChannelID: 1, Name: "账号乙", IdentifyCode: "tags-code-202", DataScope: "{}", Status: 1})
	create(&model.BusinessAccountAuthorization{TenantID: tid, UserID: viewerID, Channel: "wecom", AccountID: "201", Scope: "read"})
	occurred := time.Date(2026, 12, 18, 9, 0, 0, 0, time.UTC)
	buyerCustomer := model.Customer{
		TenantID: tid, ID: "tags-customer-buyer", UnifiedID: "qq:author-buyer", Name: "标签买方",
		SourceChannel: "qq", SourceAccountID: "201", SourceConversationID: "conv-buyer", SourceMessageID: "msg-buyer",
		Industry: "广告", QQOpenID: "author-buyer", CRMOrigins: "[]",
	}
	hiddenCustomer := model.Customer{
		TenantID: tid, ID: "tags-customer-hidden", UnifiedID: "qq:author-seller", Name: "标签隐藏客户",
		SourceChannel: "qq", SourceAccountID: "202", SourceConversationID: "conv-seller", SourceMessageID: "msg-seller",
		Industry: "广告", QQOpenID: "author-seller", CRMOrigins: "[]",
	}
	emptyCustomer := model.Customer{
		TenantID: tid, ID: "tags-customer-empty", UnifiedID: "qq:empty-member", Name: "标签空客户",
		SourceChannel: "qq", SourceAccountID: "201", Industry: "广告", CRMOrigins: "[]",
	}
	mergedPrimary := model.Customer{
		TenantID: tid, ID: "tags-merged-primary", UnifiedID: "qq:merged-member", Name: "合并主客户",
		SourceChannel: "qq", SourceAccountID: "201", Industry: "广告", CRMOrigins: "[]",
	}
	mergedSecondary := model.Customer{
		TenantID: tid, ID: "tags-merged-secondary", UnifiedID: "qq:merged-secondary", Name: "合并副客户",
		SourceChannel: "qq", SourceAccountID: "201", Industry: "广告", CRMOrigins: "[]", MergedIntoID: mergedPrimary.ID,
	}
	deletedCustomer := model.Customer{
		TenantID: tid, ID: "tags-customer-deleted", UnifiedID: "qq:deleted-member", Name: "已删除标签客户",
		SourceChannel: "qq", SourceAccountID: "201", Industry: "广告", CRMOrigins: "[]",
	}
	for _, customer := range []*model.Customer{&buyerCustomer, &hiddenCustomer, &emptyCustomer, &mergedPrimary, &mergedSecondary, &deletedCustomer} {
		create(customer)
	}
	if err := database.WithContext(ctx).Where("tenant_id = ? AND id = ?", tid, deletedCustomer.ID).Delete(&model.Customer{}).Error; err != nil {
		t.Fatal(err)
	}
	buyerHub := model.MessageHub{
		TenantID: tid, Platform: "qq", AccountID: "201", ConversationID: "conv-buyer", MsgID: "msg-buyer",
		Direction: "inbound", MsgType: "text", SenderID: "author-buyer", SenderName: "买方成员",
		Content: "需要上海抖音投流，预算8000元每项目", SentAt: occurred,
	}
	sellerHub := model.MessageHub{
		TenantID: tid, Platform: "qq", AccountID: "202", ConversationID: "conv-seller", MsgID: "msg-seller",
		Direction: "inbound", MsgType: "text", SenderID: "author-seller", SenderName: "隐藏成员",
		Content: "未授权来源原话", SentAt: occurred,
	}
	create(&buyerHub)
	create(&sellerHub)
	create(&model.SupplyChainItem{
		ID: "tags-item-buyer", TenantID: tid, CustomerID: buyerCustomer.ID, Role: model.SupplyChainRoleBuyer,
		SourceAccountID: "tags-code-201", Status: "review_required", CurrentRevision: 2, SubstantiveRevision: 1,
	})
	create(&model.SupplyChainItemRevision{
		TenantID: tid, ItemID: "tags-item-buyer", Revision: 1,
		Title: "抖音投流需求", ProductServiceType: "投流", Description: "上海美业抖音投流",
		SpecificationsJSON: `{"raw":"上海美业"}`, PriceJSON: `{"raw":"预算8000元/项目","min_amount":6000,"max_amount":8000,"currency":"CNY","unit":"项目"}`,
		LocationRemoteJSON: `{"location":"上海"}`, TimeWindowJSON: `{}`, ConstraintsJSON: `{}`,
	})
	create(&model.SupplyChainItemRevision{
		TenantID: tid, ItemID: "tags-item-buyer", Revision: 2,
		Title: "不可见当前修订", ProductServiceType: "不可见类型", Description: "不可见当前修订",
		SpecificationsJSON: `{}`, PriceJSON: `{"raw":"不可见价格"}`, TimeWindowJSON: `{}`, ConstraintsJSON: `{}`,
	})
	create(&model.SupplyChainItemEvidence{
		ID: "tags-ev-buyer", TenantID: tid, ItemID: "tags-item-buyer", ItemRevision: 1,
		SourceType: "system_message", ChannelAccountID: "201", ConversationID: "conv-buyer",
		SystemMessageID: uint64(buyerHub.ID), ExternalEventID: fmt.Sprintf("hub:%d", buyerHub.ID),
		AuthorID: "author-buyer", SupportedField: "title", QuoteReference: "需要上海抖音投流，预算8000元每项目", OccurredAt: occurred,
	})
	create(&model.SupplyChainItemEvidence{
		ID: "tags-ev-hidden-source", TenantID: tid, ItemID: "tags-item-buyer", ItemRevision: 1,
		SourceType: "system_message", ChannelAccountID: "202", ConversationID: "conv-seller",
		SystemMessageID: uint64(sellerHub.ID), ExternalEventID: fmt.Sprintf("hub:%d", sellerHub.ID),
		AuthorID: "author-seller", SupportedField: "price", QuoteReference: "未授权来源原话", OccurredAt: occurred.Add(time.Minute),
	})
	create(&model.SupplyChainItem{
		ID: "tags-item-hidden-source", TenantID: tid, CustomerID: buyerCustomer.ID, Role: model.SupplyChainRoleBuyer,
		SourceAccountID: "201", Status: model.SupplyChainStatusActive, CurrentRevision: 1,
	})
	create(&model.SupplyChainItemRevision{
		TenantID: tid, ItemID: "tags-item-hidden-source", Revision: 1,
		Title: "未授权证据条目", ProductServiceType: "隐藏来源类型", Description: "未授权证据条目",
		SpecificationsJSON: `{}`, PriceJSON: `{"raw":"隐藏来源价格"}`, LocationRemoteJSON: `{}`, TimeWindowJSON: `{}`, ConstraintsJSON: `{}`,
	})
	create(&model.SupplyChainItemEvidence{
		ID: "tags-ev-restricted-only", TenantID: tid, ItemID: "tags-item-hidden-source", ItemRevision: 1,
		SourceType: "system_message", ChannelAccountID: "202", ConversationID: "conv-seller",
		SystemMessageID: uint64(sellerHub.ID), ExternalEventID: fmt.Sprintf("hub:%d", sellerHub.ID),
		AuthorID: "author-seller", SupportedField: "title", QuoteReference: "未授权来源原话", OccurredAt: occurred.Add(time.Minute),
	})
	create(&model.SupplyChainItem{
		ID: "tags-item-historical", TenantID: tid, CustomerID: buyerCustomer.ID, Role: model.SupplyChainRoleSeller,
		SourceAccountID: "201", Status: "fulfilled", CurrentRevision: 1,
	})
	create(&model.SupplyChainItemRevision{
		TenantID: tid, ItemID: "tags-item-historical", Revision: 1,
		Title: "历史服务报价", ProductServiceType: "历史服务", Description: "历史报价",
		SpecificationsJSON: `{}`, PriceJSON: `{"raw":"历史价格"}`, LocationRemoteJSON: `{}`, TimeWindowJSON: `{}`, ConstraintsJSON: `{}`,
	})
	create(&model.SupplyChainItemEvidence{
		ID: "tags-ev-historical", TenantID: tid, ItemID: "tags-item-historical", ItemRevision: 1,
		SourceType: "system_message", ChannelAccountID: "201", ConversationID: "conv-buyer",
		SystemMessageID: uint64(buyerHub.ID), ExternalEventID: fmt.Sprintf("hub:%d", buyerHub.ID),
		AuthorID: "author-buyer", SupportedField: "title", QuoteReference: "历史服务原话", OccurredAt: occurred.Add(2 * time.Minute),
	})
	create(&model.SupplyChainItem{
		ID: "tags-item-merged", TenantID: tid, CustomerID: mergedSecondary.ID, Role: model.SupplyChainRoleBuyer,
		SourceAccountID: "201", Status: model.SupplyChainStatusActive, CurrentRevision: 1,
	})
	create(&model.SupplyChainItemRevision{
		TenantID: tid, ItemID: "tags-item-merged", Revision: 1,
		Title: "合并客户需求", ProductServiceType: "合并服务", Description: "合并客户需求",
		SpecificationsJSON: `{}`, PriceJSON: `{"raw":"合并预算"}`, LocationRemoteJSON: `{}`, TimeWindowJSON: `{}`, ConstraintsJSON: `{}`,
	})
	create(&model.SupplyChainItemEvidence{
		ID: "tags-ev-merged", TenantID: tid, ItemID: "tags-item-merged", ItemRevision: 1,
		SourceType: "system_message", ChannelAccountID: "201", ConversationID: "conv-buyer",
		SystemMessageID: uint64(buyerHub.ID), ExternalEventID: fmt.Sprintf("hub:%d", buyerHub.ID),
		AuthorID: "author-buyer", SupportedField: "title", QuoteReference: "合并客户原话", OccurredAt: occurred.Add(3 * time.Minute),
	})
	return &supplyChainCustomerTagsRoutesFixture{
		database: database, tenantID: tid, otherTenantID: other,
		viewerUserID: viewerID, outsiderUserID: outsiderID,
		buyerCustomerID: buyerCustomer.ID, emptyCustomerID: emptyCustomer.ID,
		mergedPrimary: mergedPrimary.ID, mergedSecondary: mergedSecondary.ID,
		deletedCustomer: deletedCustomer.ID, hiddenCustomer: hiddenCustomer.ID, buyerHub: buyerHub,
	}
}

func (fixture *supplyChainCustomerTagsRoutesFixture) request(tenantID, userID uint, query string, systemScope bool) *httptest.ResponseRecorder {
	gin.SetMode(gin.TestMode)
	engine := gin.New()
	group := engine.Group("")
	group.Use(func(ctx *gin.Context) {
		requestContext := tenant.WithTenantID(ctx.Request.Context(), tenantID)
		if systemScope {
			requestContext = tenant.WithSystemScope(requestContext)
		}
		ctx.Request = ctx.Request.WithContext(requestContext)
		if userID > 0 {
			ctx.Set("user_id", userID)
		}
		ctx.Next()
	})
	RegisterSupplyChainQueryRoutes(group, fixture.database)
	recorder := httptest.NewRecorder()
	target := "/supply-chain/customer-tags"
	if query != "" {
		target += "?" + query
	}
	engine.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, target, nil))
	return recorder
}

type supplyChainCustomerTagsRoutesEnvelope struct {
	Code int `json:"code"`
	Data struct {
		CustomerID string `json:"customer_id"`
		Total      int    `json:"total"`
		Items      []struct {
			Tag          string `json:"tag"`
			Category     string `json:"category"`
			ItemID       string `json:"item_id"`
			ItemRevision uint   `json:"item_revision"`
			Role         string `json:"role"`
			EvidenceID   string `json:"evidence_id"`
			SourceType   string `json:"source_type"`
			Excerpt      string `json:"excerpt"`
		} `json:"items"`
	} `json:"data"`
}

func TestSupplyChainCustomerTagsRoutesReturnReadonlyTraceableTags(t *testing.T) {
	fixture := newSupplyChainCustomerTagsRoutesFixture(t)
	recorder := fixture.request(fixture.tenantID, fixture.viewerUserID, "customer_id="+fixture.buyerCustomerID, false)
	if recorder.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d body=%s", recorder.Code, recorder.Body.String())
	}
	var envelope supplyChainCustomerTagsRoutesEnvelope
	if err := json.Unmarshal(recorder.Body.Bytes(), &envelope); err != nil {
		t.Fatalf("decode response: %v body=%s", err, recorder.Body.String())
	}
	if envelope.Code != 0 || envelope.Data.CustomerID != fixture.buyerCustomerID || envelope.Data.Total == 0 ||
		envelope.Data.Total != len(envelope.Data.Items) {
		t.Fatalf("customer tags envelope wrong: %s", recorder.Body.String())
	}
	foundRole := false
	for _, item := range envelope.Data.Items {
		if item.ItemID == "tags-item-historical" || strings.Contains(item.Tag, "历史") || strings.Contains(item.Excerpt, "历史") {
			t.Fatalf("historical item must be hidden by default: %+v", item)
		}
		if item.ItemID != "tags-item-buyer" || item.ItemRevision != 1 || item.EvidenceID != "tags-ev-buyer" ||
			item.SourceType != "system_message" || item.Excerpt != "需要上海抖音投流，预算8000元每项目" {
			t.Fatalf("tag must bind visible revision and authorized evidence: %+v", item)
		}
		if item.Tag == "需求方" && item.Category == "role" && item.Role == service.SupplyChainQueryRoleBuyer {
			foundRole = true
		}
	}
	if !foundRole {
		t.Fatalf("role tag missing: %s", recorder.Body.String())
	}
	body := recorder.Body.String()
	for _, hidden := range []string{"不可见当前修订", "不可见类型", "不可见价格", "未授权证据条目", "隐藏来源类型", "隐藏来源价格", "未授权来源原话", "历史服务报价", "conv-seller", "tags-code-202"} {
		if strings.Contains(body, hidden) {
			t.Fatalf("tags response leaked hidden content %q: %s", hidden, body)
		}
	}
	historical := fixture.request(fixture.tenantID, fixture.viewerUserID, "customer_id="+fixture.buyerCustomerID+"&include_historical=true", false)
	if historical.Code != http.StatusOK || !strings.Contains(historical.Body.String(), "历史服务报价") {
		t.Fatalf("historical permission must include historical tags: code=%d body=%s", historical.Code, historical.Body.String())
	}
	var assignmentCount int64
	if err := fixture.database.WithContext(tenant.WithTenantID(context.Background(), fixture.tenantID)).
		Model(&model.CustomerTagAssignment{}).Where("tenant_id = ?", fixture.tenantID).Count(&assignmentCount).Error; err != nil {
		t.Fatal(err)
	}
	if assignmentCount != 0 {
		t.Fatalf("readonly tags must not write customer_tag_assignments: %d", assignmentCount)
	}
}

func TestSupplyChainCustomerTagsRoutesEnforceScopeCustomerAndSourceProofs(t *testing.T) {
	fixture := newSupplyChainCustomerTagsRoutesFixture(t)
	outsider := fixture.request(fixture.tenantID, fixture.outsiderUserID, "customer_id="+fixture.buyerCustomerID, false)
	if outsider.Code != http.StatusForbidden {
		t.Fatalf("viewer without explicit account scope must be forbidden: %d body=%s", outsider.Code, outsider.Body.String())
	}
	hidden := fixture.request(fixture.tenantID, fixture.viewerUserID, "customer_id="+fixture.hiddenCustomer, false)
	if hidden.Code != http.StatusForbidden || strings.Contains(hidden.Body.String(), "标签隐藏客户") ||
		strings.Contains(hidden.Body.String(), "未授权来源原话") {
		t.Fatalf("hidden customer tags must be forbidden without leak: %d body=%s", hidden.Code, hidden.Body.String())
	}
	empty := fixture.request(fixture.tenantID, fixture.viewerUserID, "customer_id="+fixture.emptyCustomerID, false)
	if empty.Code != http.StatusOK {
		t.Fatalf("visible customer without items must return 200: %d body=%s", empty.Code, empty.Body.String())
	}
	var emptyEnvelope supplyChainCustomerTagsRoutesEnvelope
	if err := json.Unmarshal(empty.Body.Bytes(), &emptyEnvelope); err != nil {
		t.Fatalf("decode empty response: %v", err)
	}
	if emptyEnvelope.Code != 0 || emptyEnvelope.Data.CustomerID != fixture.emptyCustomerID ||
		emptyEnvelope.Data.Items == nil || len(emptyEnvelope.Data.Items) != 0 || emptyEnvelope.Data.Total != 0 {
		t.Fatalf("visible customer without items must return empty array: %s", empty.Body.String())
	}
	merged := fixture.request(fixture.tenantID, fixture.viewerUserID, "customer_id="+fixture.mergedSecondary, false)
	if merged.Code != http.StatusOK {
		t.Fatalf("merged customer must resolve canonical: %d body=%s", merged.Code, merged.Body.String())
	}
	var mergedEnvelope supplyChainCustomerTagsRoutesEnvelope
	if err := json.Unmarshal(merged.Body.Bytes(), &mergedEnvelope); err != nil {
		t.Fatalf("decode merged response: %v", err)
	}
	if mergedEnvelope.Code != 0 || mergedEnvelope.Data.CustomerID != fixture.mergedPrimary || mergedEnvelope.Data.Total == 0 {
		t.Fatalf("merged customer must return canonical tags: %s", merged.Body.String())
	}
	foundMerged := false
	for _, item := range mergedEnvelope.Data.Items {
		if item.ItemID == "tags-item-merged" && item.EvidenceID == "tags-ev-merged" && item.Tag == "合并服务" {
			foundMerged = true
		}
	}
	if !foundMerged {
		t.Fatalf("merged canonical item tags missing: %s", merged.Body.String())
	}
	deleted := fixture.request(fixture.tenantID, fixture.viewerUserID, "customer_id="+fixture.deletedCustomer, false)
	if deleted.Code != http.StatusForbidden || strings.Contains(deleted.Body.String(), "已删除标签客户") {
		t.Fatalf("soft deleted customer must be forbidden without leak: %d body=%s", deleted.Code, deleted.Body.String())
	}
}

func TestSupplyChainCustomerTagsRoutesRejectInvalidRequests(t *testing.T) {
	fixture := newSupplyChainCustomerTagsRoutesFixture(t)
	cases := []struct {
		name     string
		tenantID uint
		userID   uint
		query    string
		system   bool
		wantCode int
	}{
		{"missing customer", fixture.tenantID, fixture.viewerUserID, "", false, http.StatusBadRequest},
		{"invalid include historical", fixture.tenantID, fixture.viewerUserID, "customer_id=" + fixture.buyerCustomerID + "&include_historical=maybe", false, http.StatusBadRequest},
		{"missing user", fixture.tenantID, 0, "customer_id=" + fixture.buyerCustomerID, false, http.StatusUnauthorized},
		{"missing tenant", 0, fixture.viewerUserID, "customer_id=" + fixture.buyerCustomerID, false, http.StatusForbidden},
		{"system scope", fixture.tenantID, fixture.viewerUserID, "customer_id=" + fixture.buyerCustomerID, true, http.StatusForbidden},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			recorder := fixture.request(testCase.tenantID, testCase.userID, testCase.query, testCase.system)
			if recorder.Code != testCase.wantCode {
				t.Fatalf("expected %d, got %d body=%s", testCase.wantCode, recorder.Code, recorder.Body.String())
			}
		})
	}
}

func TestSupplyChainQueryRoutesCustomer360CustomerTargetWithoutVisibleItemsReturnsHint(t *testing.T) {
	fixture := newSupplyChainCustomerTagsRoutesFixture(t)
	gin.SetMode(gin.TestMode)
	engine := gin.New()
	group := engine.Group("")
	group.Use(func(ctx *gin.Context) {
		ctx.Request = ctx.Request.WithContext(tenant.WithTenantID(ctx.Request.Context(), fixture.tenantID))
		ctx.Set("user_id", fixture.viewerUserID)
		ctx.Next()
	})
	RegisterSupplyChainQueryRoutes(group, fixture.database)
	recorder := httptest.NewRecorder()
	engine.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet,
		"/supply-chain/customer360?customer_id="+fixture.emptyCustomerID, nil))
	if recorder.Code != http.StatusOK {
		t.Fatalf("empty customer360 target should return 200: %d body=%s", recorder.Code, recorder.Body.String())
	}
	var envelope struct {
		Code int `json:"code"`
		Data struct {
			Status string `json:"status"`
			Hint   string `json:"hint"`
		} `json:"data"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &envelope); err != nil {
		t.Fatalf("decode customer360 response: %v body=%s", err, recorder.Body.String())
	}
	if envelope.Code != 0 || envelope.Data.Status != service.SupplyChainQueryStatusNoVisibleMatch ||
		envelope.Data.Hint != service.SupplyChainQueryHintNoVisibleItems {
		t.Fatalf("customer target without visible items must return safe hint: %s", recorder.Body.String())
	}
}

func TestSupplyChainQueryRouteExecutorResolveViewerAccountsIncludesAccountRuleSourceReferences(t *testing.T) {
	executor := &supplyChainQueryRouteExecutor{}
	scope := service.CustomerDataScope{
		UserID: 9, RestrictedAccounts: true, AccountIDs: []string{"201", "202"},
		AccountRules: []service.CustomerAccountRule{
			{AccountID: "201", SourceAccountIDs: []string{"201", "alias-201"}},
			{AccountID: "202", SourceAccountIDs: []string{"202", "alias-202"}},
			{AccountID: "303", SourceAccountIDs: []string{"303", "alias-303"}},
		},
	}
	accounts, err := executor.resolveViewerAccounts(context.Background(), 71, scope)
	if err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(accounts, ",")
	for _, want := range []string{"201", "alias-201", "202", "alias-202"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("viewer accounts missing rule reference %q: %v", want, accounts)
		}
	}
	if strings.Contains(joined, "303") || strings.Contains(joined, "alias-303") {
		t.Fatalf("unrestricted rule outside restricted AccountIDs must be ignored: %v", accounts)
	}
}
