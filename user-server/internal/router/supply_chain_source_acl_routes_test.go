package router

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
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

type supplyChainACLRoutesFixture struct {
	t                *testing.T
	database         *gorm.DB
	tenantID         uint
	otherTenantID    uint
	bothUserID       uint
	buyerOnlyUserID  uint
	sellerOnlyUserID uint
	outsiderUserID   uint
	ctx              context.Context
	buyerAccountID   string
	sellerAccountID  string
	buyerGroupID     string
	sellerGroupID    string
	buyerGroupVer    uint
	sellerGroupVer   uint
	buyerCustomerID  string
	sellerCustomerID string
	buyerItemID      string
	sellerItemID     string
	pairID           string
	scopeID          string
	notificationID   string
	bothRecipientID  uint64
	buyerRecipientID uint64
	buyerHub         model.MessageHub
	sellerHub        model.MessageHub
}

func newSupplyChainACLRoutesFixture(t *testing.T) *supplyChainACLRoutesFixture {
	t.Helper()
	previous := tenant.CurrentMode()
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() {
		tenant.ResetRegistryForTest()
		tenant.SetMode(previous)
	})
	const tid = uint(731)
	const other = uint(732)
	const bothID = uint(701)
	const buyerOnlyID = uint(702)
	const sellerOnlyID = uint(703)
	const outsiderID = uint(704)
	database := testutil.NewTestDB(t,
		&model.SystemUser{}, &model.ChannelGroup{}, &model.ChannelAccount{},
		&model.BusinessAccountAuthorization{}, &model.ChannelAccountAuthorization{},
		&model.Customer{}, &model.MessageHub{},
		&model.SupplyChainAgent{}, &model.SupplyChainAccountBinding{},
		&model.SupplyChainMatchScopeAuthorization{}, &model.SupplyChainMatchScopeAuditEvent{},
		&model.SupplyChainItem{}, &model.SupplyChainItemRevision{}, &model.SupplyChainItemEvidence{},
		&model.SupplyChainMatchPair{}, &model.SupplyChainKnowledgeFact{},
		&model.SupplyChainRecommendationContribution{}, &model.SupplyChainNotificationEvent{},
		&model.SupplyChainNotificationRecipient{}, &model.SupplyChainOutboxDelivery{},
		&model.SupplyChainEmployeeAction{}, &model.SupplyChainTraceEvent{},
		&model.SupplyChainAccountNotificationGroup{}, &model.SupplyChainAccountGroupAssignment{},
		&model.SupplyChainAccountGroupSnapshot{}, &model.SupplyChainAccountGroupAudit{},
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
	users := []*model.SystemUser{
		{TenantID: tid, ID: bothID, Username: "acl-both-731", Password: "x", Role: model.SystemUserRoleUser, DataScope: model.DataScopeSelf, Status: 1, Enabled: true, NotifyIdentities: model.JSONMap{"wecom": "wecom-both-731"}},
		{TenantID: tid, ID: buyerOnlyID, Username: "acl-buyer-731", Password: "x", Role: model.SystemUserRoleUser, DataScope: model.DataScopeSelf, Status: 1, Enabled: true, NotifyIdentities: model.JSONMap{"wecom": "wecom-buyer-731"}},
		{TenantID: tid, ID: sellerOnlyID, Username: "acl-seller-731", Password: "x", Role: model.SystemUserRoleUser, DataScope: model.DataScopeSelf, Status: 1, Enabled: true, NotifyIdentities: model.JSONMap{"wecom": "wecom-seller-731"}},
		{TenantID: tid, ID: outsiderID, Username: "acl-outsider-731", Password: "x", Role: model.SystemUserRoleUser, DataScope: model.DataScopeSelf, Status: 1, Enabled: true, NotifyIdentities: model.JSONMap{"wecom": "wecom-outsider-731"}},
	}
	for _, user := range users {
		create(user)
	}
	channel := model.ChannelGroup{TenantID: tid, ID: 1, Name: "企业微信", Code: "wecom", Enabled: true}
	create(&channel)
	buyerAccount := model.ChannelAccount{TenantID: tid, ID: 201, Name: "买方账号", IdentifyCode: "acl-acc-a-731", DataScope: "{}", Status: 1}
	sellerAccount := model.ChannelAccount{TenantID: tid, ID: 202, Name: "卖方账号", IdentifyCode: "acl-acc-b-731", DataScope: "{}", Status: 1}
	create(&buyerAccount)
	create(&sellerAccount)
	grants := []*model.BusinessAccountAuthorization{
		{TenantID: tid, UserID: bothID, GroupCode: "wecom", AccountID: "201", Scope: "read"},
		{TenantID: tid, UserID: bothID, GroupCode: "wecom", AccountID: "202", Scope: "read"},
		{TenantID: tid, UserID: buyerOnlyID, GroupCode: "wecom", AccountID: "201", Scope: "read"},
		{TenantID: tid, UserID: sellerOnlyID, GroupCode: "wecom", AccountID: "202", Scope: "read"},
	}
	for _, grant := range grants {
		create(grant)
	}
	occurred := time.Date(2026, 12, 18, 9, 0, 0, 0, time.UTC)
	buyerCustomer := model.Customer{
		TenantID: tid, ID: "acl-customer-buyer-731", UnifiedID: "qq:acl-member-buyer", Name: "买方甲",
		SourceChannel: "qq", SourceAccountID: "201", SourceConversationID: "conv-buyer", SourceMessageID: "msg-buyer-731",
		Industry: "广告", QQOpenID: "acl-member-buyer", CRMOrigins: "[]",
	}
	sellerCustomer := model.Customer{
		TenantID: tid, ID: "acl-customer-seller-731", UnifiedID: "qq:acl-member-seller", Name: "卖方乙",
		SourceChannel: "qq", SourceAccountID: "202", SourceConversationID: "conv-seller", SourceMessageID: "msg-seller-731",
		Industry: "广告", QQOpenID: "acl-member-seller", CRMOrigins: "[]",
	}
	create(&buyerCustomer)
	create(&sellerCustomer)
	buyerHub := model.MessageHub{
		TenantID: tid, GroupCode: "qq", AccountID: "201", ConversationID: "conv-buyer", MsgID: "msg-buyer-731",
		Direction: "inbound", MsgType: "text", SenderID: "acl-member-buyer", SenderName: "买方成员",
		Content: "需要上海投流", Visibility: "private", SentAt: occurred,
	}
	sellerHub := model.MessageHub{
		TenantID: tid, GroupCode: "qq", AccountID: "202", ConversationID: "conv-seller", MsgID: "msg-seller-731",
		Direction: "inbound", MsgType: "text", SenderID: "acl-member-seller", SenderName: "卖方成员",
		Content: "承接上海投流", Visibility: "private", SentAt: occurred,
	}
	create(&buyerHub)
	create(&sellerHub)
	agent := model.SupplyChainAgent{TenantID: tid, ID: 1, Name: "acl-agent-731", Status: model.SupplyChainStatusActive, Version: 1}
	create(&agent)
	const buyerGroupID = "acl-group-buyer-731"
	const sellerGroupID = "acl-group-seller-731"
	const buyerGroupVer = uint(3)
	const sellerGroupVer = uint(5)
	buyerGroup := model.SupplyChainAccountNotificationGroup{TenantID: tid, GroupID: buyerGroupID, Version: buyerGroupVer, CreatedBy: bothID}
	sellerGroup := model.SupplyChainAccountNotificationGroup{TenantID: tid, GroupID: sellerGroupID, Version: sellerGroupVer, CreatedBy: bothID}
	create(&buyerGroup)
	create(&sellerGroup)
	create(&model.SupplyChainAccountBinding{TenantID: tid, ChannelAccountID: "201", AgentID: agent.ID, AccountGroupID: buyerGroupID, AccountGroupVersion: buyerGroupVer, Enabled: true, Version: 2})
	create(&model.SupplyChainAccountBinding{TenantID: tid, ChannelAccountID: "202", AgentID: agent.ID, AccountGroupID: sellerGroupID, AccountGroupVersion: sellerGroupVer, Enabled: true, Version: 4})
	create(&model.SupplyChainAccountGroupAssignment{TenantID: tid, ChannelAccountID: "201", GroupID: buyerGroupID, GroupVersion: buyerGroupVer})
	create(&model.SupplyChainAccountGroupAssignment{TenantID: tid, ChannelAccountID: "202", GroupID: sellerGroupID, GroupVersion: sellerGroupVer})
	snapshots := []*model.SupplyChainAccountGroupSnapshot{
		{TenantID: tid, ChannelAccountID: "201", GroupID: buyerGroupID, GroupVersion: buyerGroupVer, EmployeeUserID: bothID, ChannelIdentity: "wecom-both-731", IdentitySource: "wecom"},
		{TenantID: tid, ChannelAccountID: "201", GroupID: buyerGroupID, GroupVersion: buyerGroupVer, EmployeeUserID: buyerOnlyID, ChannelIdentity: "wecom-buyer-731", IdentitySource: "wecom"},
		{TenantID: tid, ChannelAccountID: "202", GroupID: sellerGroupID, GroupVersion: sellerGroupVer, EmployeeUserID: bothID, ChannelIdentity: "wecom-both-731", IdentitySource: "wecom"},
		{TenantID: tid, ChannelAccountID: "202", GroupID: sellerGroupID, GroupVersion: sellerGroupVer, EmployeeUserID: sellerOnlyID, ChannelIdentity: "wecom-seller-731", IdentitySource: "wecom"},
	}
	for _, snapshot := range snapshots {
		create(snapshot)
	}
	const buyerItemID = "acl-item-buyer-731"
	const sellerItemID = "acl-item-seller-731"
	create(&model.SupplyChainItem{ID: buyerItemID, TenantID: tid, CustomerID: buyerCustomer.ID, Role: model.SupplyChainRoleBuyer, SourceAccountID: "201", PrincipalType: "self", Status: model.SupplyChainStatusActive, CurrentRevision: 1})
	create(&model.SupplyChainItem{ID: sellerItemID, TenantID: tid, CustomerID: sellerCustomer.ID, Role: model.SupplyChainRoleSeller, SourceAccountID: "202", PrincipalType: "self", Status: model.SupplyChainStatusActive, CurrentRevision: 1})
	create(&model.SupplyChainItemRevision{TenantID: tid, ItemID: buyerItemID, Revision: 1, Title: "抖音投流", ProductServiceType: "投流", Description: "上海美业投流", SpecificationsJSON: `{"raw":"上海美业"}`, PriceJSON: `{"raw":"预算8000元/项目"}`, TimeWindowJSON: `{"raw":"12月21日上海"}`, LocationRemoteJSON: `{"raw":"上海"}`, QuantityDeliveryJSON: `{}`, ConstraintsJSON: `{}`})
	create(&model.SupplyChainItemRevision{TenantID: tid, ItemID: sellerItemID, Revision: 1, Title: "投流报价", ProductServiceType: "投流", Description: "上海美业投放", SpecificationsJSON: `{"raw":"上海美业"}`, PriceJSON: `{"raw":"报价7000元/项目"}`, TimeWindowJSON: `{"raw":"12月20日上海"}`, LocationRemoteJSON: `{"raw":"上海"}`, QuantityDeliveryJSON: `{}`, ConstraintsJSON: `{}`})
	buyerEvidence := model.SupplyChainItemEvidence{
		ID: "acl-evidence-buyer-731", TenantID: tid, ItemID: buyerItemID, ItemRevision: 1,
		SourceType: "system_message", ChannelAccountID: "201", ConversationID: "conv-buyer",
		SystemMessageID: uint64(buyerHub.ID), ExternalEventID: fmt.Sprintf("hub:%d", buyerHub.ID),
		AuthorID: "acl-member-buyer", SupportedField: "need", QuoteReference: "买方原话需要上海投流", OccurredAt: occurred,
	}
	sellerEvidence := model.SupplyChainItemEvidence{
		ID: "acl-evidence-seller-731", TenantID: tid, ItemID: sellerItemID, ItemRevision: 1,
		SourceType: "system_message", ChannelAccountID: "202", ConversationID: "conv-seller",
		SystemMessageID: uint64(sellerHub.ID), ExternalEventID: fmt.Sprintf("hub:%d", sellerHub.ID),
		AuthorID: "acl-member-seller", SupportedField: "price", QuoteReference: "卖方原话承接上海投流", OccurredAt: occurred,
	}
	create(&buyerEvidence)
	create(&sellerEvidence)
	effective := time.Now().UTC().Add(-time.Hour)
	expires := time.Now().UTC().Add(time.Hour)
	const scopeID = "acl-scope-731"
	const scopeVersion = uint(1)
	create(&model.SupplyChainMatchScopeAuthorization{
		ID: scopeID, TenantID: tid, GrantedByUserID: bothID, GrantedToGroupID: buyerGroupID, GroupVersion: buyerGroupVer,
		AccountIDsJSON: `["201","202"]`, Version: scopeVersion, Status: model.SupplyChainStatusActive,
		EffectiveAt: &effective, ExpiresAt: &expires,
	})
	const pairID = "acl-pair-731"
	pairScopeID := scopeID
	pairScopeVersion := scopeVersion
	create(&model.SupplyChainMatchPair{
		ID: pairID, TenantID: tid, BuyerItemID: buyerItemID, BuyerRevision: 1,
		SellerItemID: sellerItemID, SellerRevision: 1,
		MatchScopeID: &pairScopeID, MatchScopeVersion: &pairScopeVersion,
		FitClass: "pending", QualificationJSON: "{}", Status: "notified",
	})
	const notificationID = "acl-notification-731"
	create(&model.SupplyChainNotificationEvent{
		ID: notificationID, TenantID: tid, PairID: pairID, ChannelAccountID: "201", GroupCode: "wecom",
		GroupVersion: buyerGroupVer, ViewLevel: "safe_task", TemplateVersion: 1, Status: "pending",
	})
	bothRecipient := model.SupplyChainNotificationRecipient{TenantID: tid, NotificationID: notificationID, EmployeeUserID: bothID, ChannelIdentity: "wecom-both-731", IdentityVersion: 1}
	buyerRecipient := model.SupplyChainNotificationRecipient{TenantID: tid, NotificationID: notificationID, EmployeeUserID: buyerOnlyID, ChannelIdentity: "wecom-buyer-731", IdentityVersion: 1}
	create(&bothRecipient)
	create(&buyerRecipient)
	return &supplyChainACLRoutesFixture{
		t: t, database: database, tenantID: tid, otherTenantID: other,
		bothUserID: bothID, buyerOnlyUserID: buyerOnlyID, sellerOnlyUserID: sellerOnlyID, outsiderUserID: outsiderID,
		ctx: ctx, buyerAccountID: "201", sellerAccountID: "202",
		buyerGroupID: buyerGroupID, sellerGroupID: sellerGroupID, buyerGroupVer: buyerGroupVer, sellerGroupVer: sellerGroupVer,
		buyerCustomerID: buyerCustomer.ID, sellerCustomerID: sellerCustomer.ID,
		buyerItemID: buyerItemID, sellerItemID: sellerItemID, pairID: pairID, scopeID: scopeID,
		notificationID: notificationID, bothRecipientID: bothRecipient.ID, buyerRecipientID: buyerRecipient.ID,
		buyerHub: buyerHub, sellerHub: sellerHub,
	}
}

func (fixture *supplyChainACLRoutesFixture) authEngine(register func(*gin.RouterGroup, *gorm.DB), tenantID, userID uint) *gin.Engine {
	gin.SetMode(gin.TestMode)
	engine := gin.New()
	group := engine.Group("")
	group.Use(func(c *gin.Context) {
		c.Request = c.Request.WithContext(tenant.WithTenantID(c.Request.Context(), tenantID))
		c.Set("user_id", userID)
		c.Next()
	})
	register(group, fixture.database)
	return engine
}

func (fixture *supplyChainACLRoutesFixture) detailRequest(tenantID, userID uint, notificationID string, recipientID uint64) *httptest.ResponseRecorder {
	engine := fixture.authEngine(RegisterSupplyChainNotificationDetailRoutes, tenantID, userID)
	recorder := httptest.NewRecorder()
	path := "/supply-chain/notifications/" + notificationID + "/recipients/" + strconv.FormatUint(recipientID, 10)
	request := httptest.NewRequest(http.MethodGet, path, nil)
	engine.ServeHTTP(recorder, request)
	return recorder
}

func (fixture *supplyChainACLRoutesFixture) actionRequest(tenantID, userID uint, notificationID, body string) *httptest.ResponseRecorder {
	engine := fixture.authEngine(RegisterSupplyChainEmployeeActionRoutes, tenantID, userID)
	recorder := httptest.NewRecorder()
	path := "/supply-chain/notifications/" + notificationID + "/actions"
	request := httptest.NewRequest(http.MethodPost, path, bytes.NewBufferString(body))
	request.Header.Set("Content-Type", "application/json")
	engine.ServeHTTP(recorder, request)
	return recorder
}

func (fixture *supplyChainACLRoutesFixture) assistantExecute(tenantID, userID uint, call service.CRMAssistantToolCall) ([]service.CRMAssistantEvidence, error) {
	ctx := tenant.WithTenantID(context.Background(), tenantID)
	permission := service.NewCustomerPermissionService()
	scope, err := permission.Resolve(ctx, userID)
	if err != nil {
		return nil, err
	}
	executor := newCRMAssistantReadOnlyExecutorForProduction(fixture.database)
	return executor.Execute(ctx, service.CRMAssistantScope{
		TenantID: tenantID, EmployeeID: userID, SessionID: "acl-session-731", CustomerDataScope: scope,
	}, call)
}

type supplyChainACLDetailEnvelope struct {
	Code int `json:"code"`
	Data struct {
		TenantID    uint   `json:"tenant_id"`
		EventID     string `json:"event_id"`
		RecipientID string `json:"recipient_id"`
		Kind        string `json:"kind"`
		Task        string `json:"task"`
		Buyer       *struct {
			CustomerID   string `json:"customer_id"`
			CustomerName string `json:"customer_name"`
			ItemID       string `json:"item_id"`
			Price        string `json:"price"`
			ItemStatus   string `json:"item_status"`
			Historical   bool   `json:"historical"`
			Sources      []struct {
				EvidenceID string `json:"evidence_id"`
				SourceType string `json:"source_type"`
				SessionID  string `json:"session_id"`
				MessageID  string `json:"message_id"`
				AuthorID   string `json:"author_id"`
				Excerpt    string `json:"excerpt"`
			} `json:"sources"`
		} `json:"buyer"`
		Seller *struct {
			CustomerID   string `json:"customer_id"`
			CustomerName string `json:"customer_name"`
			ItemID       string `json:"item_id"`
			Price        string `json:"price"`
			ItemStatus   string `json:"item_status"`
			Historical   bool   `json:"historical"`
			Sources      []struct {
				EvidenceID string `json:"evidence_id"`
				SourceType string `json:"source_type"`
				SessionID  string `json:"session_id"`
				MessageID  string `json:"message_id"`
				AuthorID   string `json:"author_id"`
				Excerpt    string `json:"excerpt"`
			} `json:"sources"`
		} `json:"seller"`
	} `json:"data"`
}

func decodeSupplyChainACLDetail(t *testing.T, recorder *httptest.ResponseRecorder) supplyChainACLDetailEnvelope {
	t.Helper()
	var envelope supplyChainACLDetailEnvelope
	if err := json.Unmarshal(recorder.Body.Bytes(), &envelope); err != nil {
		t.Fatalf("decode detail response: %v body=%s", err, recorder.Body.String())
	}
	return envelope
}

func assertSupplyChainACLSafeTaskResponse(t *testing.T, recorder *httptest.ResponseRecorder) {
	t.Helper()
	if recorder.Code != http.StatusOK {
		t.Fatalf("expected safe task 200, got %d body=%s", recorder.Code, recorder.Body.String())
	}
	envelope := decodeSupplyChainACLDetail(t, recorder)
	if envelope.Code != 0 || envelope.Data.Kind != service.SupplyChainNotificationSafeTaskView ||
		envelope.Data.Task != "有一条新的供需线索待处理" || envelope.Data.Buyer != nil || envelope.Data.Seller != nil {
		t.Fatalf("expected safe task view, got %+v body=%s", envelope, recorder.Body.String())
	}
	body := recorder.Body.String()
	for _, hidden := range []string{"买方甲", "卖方乙", "acl-customer-buyer-731", "acl-customer-seller-731", "acl-item-buyer-731", "acl-item-seller-731", "买方原话需要上海投流", "卖方原话承接上海投流", "预算8000元/项目", "报价7000元/项目", "conv-buyer", "conv-seller"} {
		if strings.Contains(body, hidden) {
			t.Fatalf("safe task leaked %q: %s", hidden, body)
		}
	}
}

func TestSupplyChainACLRoutesNotificationDetailAllowsFullAndFailsClosed(t *testing.T) {
	t.Run("bilateral current authorization returns full view", func(t *testing.T) {
		fixture := newSupplyChainACLRoutesFixture(t)
		recorder := fixture.detailRequest(fixture.tenantID, fixture.bothUserID, fixture.notificationID, fixture.bothRecipientID)
		if recorder.Code != http.StatusOK {
			t.Fatalf("expected 200, got %d body=%s", recorder.Code, recorder.Body.String())
		}
		envelope := decodeSupplyChainACLDetail(t, recorder)
		if envelope.Code != 0 || envelope.Data.Kind != service.SupplyChainNotificationFullView ||
			envelope.Data.TenantID != fixture.tenantID || envelope.Data.EventID != fixture.notificationID ||
			envelope.Data.RecipientID != strconv.FormatUint(fixture.bothRecipientID, 10) {
			t.Fatalf("unexpected full view: %+v body=%s", envelope, recorder.Body.String())
		}
		if envelope.Data.Buyer == nil || envelope.Data.Seller == nil ||
			envelope.Data.Buyer.CustomerID != fixture.buyerCustomerID || envelope.Data.Seller.CustomerID != fixture.sellerCustomerID ||
			envelope.Data.Buyer.ItemID != fixture.buyerItemID || envelope.Data.Seller.ItemID != fixture.sellerItemID ||
			len(envelope.Data.Buyer.Sources) != 1 || envelope.Data.Buyer.Sources[0].Excerpt != "买方原话需要上海投流" ||
			len(envelope.Data.Seller.Sources) != 1 || envelope.Data.Seller.Sources[0].Excerpt != "卖方原话承接上海投流" {
			t.Fatalf("full view missing authorized bilateral content: %s", recorder.Body.String())
		}
	})
	t.Run("historical revised item keeps authorized full view", func(t *testing.T) {
		fixture := newSupplyChainACLRoutesFixture(t)
		revision := model.SupplyChainItemRevision{
			TenantID: fixture.tenantID, ItemID: fixture.buyerItemID, Revision: 2,
			Title: "新一轮买方需求", ProductServiceType: "广告投流", Description: "更新后的需求",
			PriceJSON: `{"raw":"预算8000元/项目"}`, TimeWindowJSON: `{"raw":"下周"}`,
			SpecificationsJSON: `{}`, QuantityDeliveryJSON: `{}`, LocationRemoteJSON: `{}`, ConstraintsJSON: `{}`,
			ContentHash: "historical-revision-hash",
		}
		if err := fixture.database.WithContext(fixture.ctx).Create(&revision).Error; err != nil {
			t.Fatal(err)
		}
		if err := fixture.database.WithContext(fixture.ctx).Model(&model.SupplyChainItem{}).
			Where("tenant_id = ? AND id = ?", fixture.tenantID, fixture.buyerItemID).
			Updates(map[string]any{"status": "archived", "current_revision": 2}).Error; err != nil {
			t.Fatal(err)
		}
		recorder := fixture.detailRequest(fixture.tenantID, fixture.bothUserID, fixture.notificationID, fixture.bothRecipientID)
		if recorder.Code != http.StatusOK {
			t.Fatalf("expected historical full view 200, got %d body=%s", recorder.Code, recorder.Body.String())
		}
		envelope := decodeSupplyChainACLDetail(t, recorder)
		if envelope.Data.Kind != service.SupplyChainNotificationFullView || envelope.Data.Buyer == nil ||
			!envelope.Data.Buyer.Historical || envelope.Data.Buyer.ItemStatus != "archived" ||
			len(envelope.Data.Buyer.Sources) != 1 || envelope.Data.Buyer.Sources[0].Excerpt != "买方原话需要上海投流" {
			t.Fatalf("historical full view missing original authorized evidence: %s", recorder.Body.String())
		}
	})
	t.Run("manual source evidence is authorized without forged message identity", func(t *testing.T) {
		fixture := newSupplyChainACLRoutesFixture(t)
		manual := model.SupplyChainItemEvidence{
			ID: "acl-detail-manual-evidence-731", TenantID: fixture.tenantID, ItemID: fixture.buyerItemID, ItemRevision: 1,
			SourceType: "manual", AuthorID: strconv.FormatUint(uint64(fixture.bothUserID), 10),
			SupportedField: "description", QuoteReference: "人工补充买方预算",
			ContentHash: "manual-detail-content-hash", OccurredAt: time.Now().UTC().Add(time.Minute),
		}
		if err := fixture.database.WithContext(fixture.ctx).Create(&manual).Error; err != nil {
			t.Fatal(err)
		}
		recorder := fixture.detailRequest(fixture.tenantID, fixture.bothUserID, fixture.notificationID, fixture.bothRecipientID)
		if recorder.Code != http.StatusOK {
			t.Fatalf("expected manual-source full view 200, got %d body=%s", recorder.Code, recorder.Body.String())
		}
		envelope := decodeSupplyChainACLDetail(t, recorder)
		if envelope.Data.Kind != service.SupplyChainNotificationFullView || envelope.Data.Buyer == nil ||
			len(envelope.Data.Buyer.Sources) != 2 {
			t.Fatalf("manual source full view missing evidence: %s", recorder.Body.String())
		}
		manualSource := envelope.Data.Buyer.Sources[1]
		if manualSource.EvidenceID != manual.ID || manualSource.SourceType != "manual" ||
			manualSource.SessionID != "" || manualSource.MessageID != "" || manualSource.Excerpt != "人工补充买方预算" {
			t.Fatalf("manual source must expose real evidence id and no fake system message: %+v", manualSource)
		}
	})
	t.Run("single side group returns safe task", func(t *testing.T) {
		fixture := newSupplyChainACLRoutesFixture(t)
		recorder := fixture.detailRequest(fixture.tenantID, fixture.buyerOnlyUserID, fixture.notificationID, fixture.buyerRecipientID)
		assertSupplyChainACLSafeTaskResponse(t, recorder)
	})
	t.Run("other viewer recipient mismatch forbidden", func(t *testing.T) {
		fixture := newSupplyChainACLRoutesFixture(t)
		recorder := fixture.detailRequest(fixture.tenantID, fixture.outsiderUserID, fixture.notificationID, fixture.bothRecipientID)
		if recorder.Code != http.StatusNotFound {
			t.Fatalf("expected 404 for other viewer, got %d body=%s", recorder.Code, recorder.Body.String())
		}
		body := recorder.Body.String()
		for _, hidden := range []string{"买方甲", "卖方乙", "买方原话需要上海投流", "卖方原话承接上海投流"} {
			if strings.Contains(body, hidden) {
				t.Fatalf("forbidden response leaked %q: %s", hidden, body)
			}
		}
	})
	t.Run("cross tenant context fails closed", func(t *testing.T) {
		fixture := newSupplyChainACLRoutesFixture(t)
		recorder := fixture.detailRequest(fixture.otherTenantID, fixture.bothUserID, fixture.notificationID, fixture.bothRecipientID)
		if recorder.Code == http.StatusOK {
			envelope := decodeSupplyChainACLDetail(t, recorder)
			if envelope.Data.Kind != service.SupplyChainNotificationSafeTaskView || envelope.Data.Seller != nil || envelope.Data.Buyer != nil {
				t.Fatalf("cross tenant detail must not expose content: %s", recorder.Body.String())
			}
		}
		for _, hidden := range []string{"买方甲", "卖方乙", "买方原话需要上海投流", "卖方原话承接上海投流"} {
			if strings.Contains(recorder.Body.String(), hidden) {
				t.Fatalf("cross tenant response leaked %q: %s", hidden, recorder.Body.String())
			}
		}
	})
	t.Run("recalled source message returns safe task", func(t *testing.T) {
		fixture := newSupplyChainACLRoutesFixture(t)
		recalledAt := time.Now().UTC()
		if err := fixture.database.WithContext(fixture.ctx).Model(&model.MessageHub{}).
			Where("tenant_id = ? AND id = ?", fixture.tenantID, fixture.buyerHub.ID).
			Update("recalled_at", recalledAt).Error; err != nil {
			t.Fatal(err)
		}
		recorder := fixture.detailRequest(fixture.tenantID, fixture.bothUserID, fixture.notificationID, fixture.bothRecipientID)
		assertSupplyChainACLSafeTaskResponse(t, recorder)
	})
	t.Run("outbound source message returns safe task", func(t *testing.T) {
		fixture := newSupplyChainACLRoutesFixture(t)
		if err := fixture.database.WithContext(fixture.ctx).Model(&model.MessageHub{}).
			Where("tenant_id = ? AND id = ?", fixture.tenantID, fixture.buyerHub.ID).
			Update("direction", "outbound").Error; err != nil {
			t.Fatal(err)
		}
		recorder := fixture.detailRequest(fixture.tenantID, fixture.bothUserID, fixture.notificationID, fixture.bothRecipientID)
		assertSupplyChainACLSafeTaskResponse(t, recorder)
	})
	t.Run("wrong source author returns safe task", func(t *testing.T) {
		fixture := newSupplyChainACLRoutesFixture(t)
		if err := fixture.database.WithContext(fixture.ctx).Model(&model.SupplyChainItemEvidence{}).
			Where("tenant_id = ? AND id = ?", fixture.tenantID, "acl-evidence-buyer-731").
			Update("author_id", "acl-wrong-author").Error; err != nil {
			t.Fatal(err)
		}
		recorder := fixture.detailRequest(fixture.tenantID, fixture.bothUserID, fixture.notificationID, fixture.bothRecipientID)
		assertSupplyChainACLSafeTaskResponse(t, recorder)
	})
	t.Run("missing source message returns safe task", func(t *testing.T) {
		fixture := newSupplyChainACLRoutesFixture(t)
		if err := fixture.database.WithContext(fixture.ctx).Where("tenant_id = ? AND id = ?", fixture.tenantID, fixture.sellerHub.ID).
			Delete(&model.MessageHub{}).Error; err != nil {
			t.Fatal(err)
		}
		recorder := fixture.detailRequest(fixture.tenantID, fixture.bothUserID, fixture.notificationID, fixture.bothRecipientID)
		assertSupplyChainACLSafeTaskResponse(t, recorder)
	})
	t.Run("revoked seller account access returns safe task", func(t *testing.T) {
		fixture := newSupplyChainACLRoutesFixture(t)
		if err := fixture.database.WithContext(fixture.ctx).Model(&model.BusinessAccountAuthorization{}).
			Where("tenant_id = ? AND user_id = ? AND account_id = ?", fixture.tenantID, fixture.bothUserID, fixture.sellerAccountID).
			Update("deleted_at", time.Now().UTC()).Error; err != nil {
			t.Fatal(err)
		}
		recorder := fixture.detailRequest(fixture.tenantID, fixture.bothUserID, fixture.notificationID, fixture.bothRecipientID)
		assertSupplyChainACLSafeTaskResponse(t, recorder)
	})
	t.Run("current identity binding mismatch returns safe task", func(t *testing.T) {
		fixture := newSupplyChainACLRoutesFixture(t)
		if err := fixture.database.WithContext(fixture.ctx).Model(&model.SystemUser{}).
			Where("tenant_id = ? AND id = ?", fixture.tenantID, fixture.bothUserID).
			Update("notify_identities", model.JSONMap{"wecom": "wecom-changed-731"}).Error; err != nil {
			t.Fatal(err)
		}
		recorder := fixture.detailRequest(fixture.tenantID, fixture.bothUserID, fixture.notificationID, fixture.bothRecipientID)
		assertSupplyChainACLSafeTaskResponse(t, recorder)
	})
	t.Run("group version change fails closed", func(t *testing.T) {
		fixture := newSupplyChainACLRoutesFixture(t)
		if err := fixture.database.WithContext(fixture.ctx).Model(&model.SupplyChainAccountNotificationGroup{}).
			Where("tenant_id = ? AND group_id = ?", fixture.tenantID, fixture.sellerGroupID).
			Update("version", fixture.sellerGroupVer+1).Error; err != nil {
			t.Fatal(err)
		}
		recorder := fixture.detailRequest(fixture.tenantID, fixture.bothUserID, fixture.notificationID, fixture.bothRecipientID)
		if recorder.Code == http.StatusOK {
			assertSupplyChainACLSafeTaskResponse(t, recorder)
		} else if recorder.Code != http.StatusNotFound {
			t.Fatalf("unexpected status for stale group version: %d body=%s", recorder.Code, recorder.Body.String())
		}
		if strings.Contains(recorder.Body.String(), "卖方原话承接上海投流") || strings.Contains(recorder.Body.String(), "买方原话需要上海投流") {
			t.Fatalf("stale group version leaked content: %s", recorder.Body.String())
		}
	})
}

func TestSupplyChainACLRoutesVisibleRevisionAuthorization(t *testing.T) {
	setVisible := func(t *testing.T, fixture *supplyChainACLRoutesFixture, current, substantive uint) {
		t.Helper()
		for _, itemID := range []string{fixture.buyerItemID, fixture.sellerItemID} {
			if err := fixture.database.WithContext(fixture.ctx).Model(&model.SupplyChainItem{}).
				Where("tenant_id = ? AND id = ?", fixture.tenantID, itemID).
				Updates(map[string]any{"current_revision": current, "substantive_revision": substantive}).Error; err != nil {
				t.Fatal(err)
			}
			row := model.SupplyChainItemRevision{
				TenantID: fixture.tenantID, ItemID: itemID, Revision: current,
				Title: "修订", ProductServiceType: "投流", Description: "修订",
				SpecificationsJSON: `{}`, PriceJSON: `{}`, TimeWindowJSON: `{}`, LocationRemoteJSON: `{}`, QuantityDeliveryJSON: `{}`, ConstraintsJSON: `{}`,
			}
			if err := fixture.database.WithContext(fixture.ctx).Create(&row).Error; err != nil {
				t.Fatal(err)
			}
		}
	}
	t.Run("non-substantive revision allows detail action and customer resolution", func(t *testing.T) {
		fixture := newSupplyChainACLRoutesFixture(t)
		setVisible(t, fixture, 2, 1)
		detail := fixture.detailRequest(fixture.tenantID, fixture.bothUserID, fixture.notificationID, fixture.bothRecipientID)
		if detail.Code != http.StatusOK {
			t.Fatalf("detail after non-substantive revision must succeed, got %d body=%s", detail.Code, detail.Body.String())
		}
		envelope := decodeSupplyChainACLDetail(t, detail)
		if envelope.Data.Kind != service.SupplyChainNotificationFullView || envelope.Data.Buyer == nil || envelope.Data.Seller == nil ||
			envelope.Data.Buyer.Historical || envelope.Data.Seller.Historical ||
			len(envelope.Data.Buyer.Sources) != 1 || envelope.Data.Buyer.Sources[0].Excerpt != "买方原话需要上海投流" {
			t.Fatalf("detail must stay current on visible revision one: %s", detail.Body.String())
		}
		action := fixture.actionRequest(fixture.tenantID, fixture.bothUserID, fixture.notificationID, fixture.evidenceActionBody("acl-evidence-buyer-731"))
		if action.Code != http.StatusOK {
			t.Fatalf("evidence action after non-substantive revision must succeed, got %d body=%s", action.Code, action.Body.String())
		}
		resolved := fixture.actionRequest(fixture.tenantID, fixture.buyerOnlyUserID, fixture.notificationID, `{"action":"opened"}`)
		if resolved.Code != http.StatusOK {
			t.Fatalf("customer resolution after non-substantive revision must succeed, got %d body=%s", resolved.Code, resolved.Body.String())
		}
		var actionEnvelope supplyChainACLEmployeeActionEnvelope
		if err := json.Unmarshal(resolved.Body.Bytes(), &actionEnvelope); err != nil {
			t.Fatal(err)
		}
		if actionEnvelope.Data.CustomerID != fixture.buyerCustomerID {
			t.Fatalf("customer resolution must return buyer customer, got %+v", actionEnvelope.Data)
		}
		if fixture.countEmployeeActions() != 2 {
			t.Fatalf("expected two persisted actions, got %d", fixture.countEmployeeActions())
		}
	})
	t.Run("non-substantive revision allows auto owner evidence", func(t *testing.T) {
		fixture := newSupplyChainACLRoutesFixture(t)
		setVisible(t, fixture, 2, 1)
		if err := fixture.database.WithContext(fixture.ctx).Model(&model.ChannelAccount{}).
			Where("tenant_id = ? AND id = ?", fixture.tenantID, fixture.buyerAccountID).
			Update("owner_user_ids", model.JSONStrings{strconv.FormatUint(uint64(fixture.sellerOnlyUserID), 10)}).Error; err != nil {
			t.Fatal(err)
		}
		acl := newSupplyChainSourceACL(fixture.database)
		allowed, err := acl.AuthorizeSupplyChainEmployeeEvidence(fixture.ctx, fixture.tenantID, fixture.sellerOnlyUserID, "acl-evidence-buyer-731")
		if err != nil || !allowed {
			t.Fatalf("auto owner evidence must allow visible revision one, allowed=%t err=%v", allowed, err)
		}
	})
	t.Run("substantive revision rejects old pair action and auto owner evidence", func(t *testing.T) {
		fixture := newSupplyChainACLRoutesFixture(t)
		setVisible(t, fixture, 3, 3)
		body := fmt.Sprintf(`{"action":"claimed","customer_id":%q,"reason":"认领"}`, fixture.buyerCustomerID)
		recorder := fixture.actionRequest(fixture.tenantID, fixture.bothUserID, fixture.notificationID, body)
		if recorder.Code == http.StatusOK || fixture.countEmployeeActions() != 0 {
			t.Fatalf("substantive revision must reject old pair action: %d body=%s", recorder.Code, recorder.Body.String())
		}
		if err := fixture.database.WithContext(fixture.ctx).Model(&model.ChannelAccount{}).
			Where("tenant_id = ? AND id = ?", fixture.tenantID, fixture.buyerAccountID).
			Update("owner_user_ids", model.JSONStrings{strconv.FormatUint(uint64(fixture.sellerOnlyUserID), 10)}).Error; err != nil {
			t.Fatal(err)
		}
		acl := newSupplyChainSourceACL(fixture.database)
		allowed, err := acl.AuthorizeSupplyChainEmployeeEvidence(fixture.ctx, fixture.tenantID, fixture.sellerOnlyUserID, "acl-evidence-buyer-731")
		if err != nil || allowed {
			t.Fatalf("substantive revision must reject old auto owner evidence, allowed=%t err=%v", allowed, err)
		}
	})
}

type supplyChainACLEmployeeActionEnvelope struct {
	Code int `json:"code"`
	Data struct {
		ID          string `json:"id"`
		Action      string `json:"action"`
		EvidenceID  string `json:"evidence_id"`
		CustomerID  string `json:"customer_id"`
		TenantID    uint   `json:"tenant_id"`
		ActorUserID uint   `json:"actor_user_id"`
		BeforeState string `json:"before_state"`
		AfterState  string `json:"after_state"`
	} `json:"data"`
}

func (fixture *supplyChainACLRoutesFixture) countEmployeeActions() int64 {
	fixture.t.Helper()
	var count int64
	if err := fixture.database.WithContext(fixture.ctx).Model(&model.SupplyChainEmployeeAction{}).
		Where("tenant_id = ?", fixture.tenantID).Count(&count).Error; err != nil {
		fixture.t.Fatal(err)
	}
	return count
}

func (fixture *supplyChainACLRoutesFixture) assertNotificationPending() {
	fixture.t.Helper()
	var event model.SupplyChainNotificationEvent
	if err := fixture.database.WithContext(fixture.ctx).
		Where("tenant_id = ? AND id = ?", fixture.tenantID, fixture.notificationID).First(&event).Error; err != nil {
		fixture.t.Fatal(err)
	}
	if event.Status != "pending" {
		fixture.t.Fatalf("notification status mutated: %q", event.Status)
	}
}

func (fixture *supplyChainACLRoutesFixture) evidenceActionBody(evidenceID string) string {
	return fmt.Sprintf(`{"action":"evidence_accessed","customer_id":%q,"evidence_id":%q,"reason":"查看原话"}`, fixture.buyerCustomerID, evidenceID)
}

func TestSupplyChainACLRoutesEmployeeActionAllowsEvidenceAndManualAndFailsClosed(t *testing.T) {
	t.Run("system source evidence allowed", func(t *testing.T) {
		fixture := newSupplyChainACLRoutesFixture(t)
		recorder := fixture.actionRequest(fixture.tenantID, fixture.bothUserID, fixture.notificationID, fixture.evidenceActionBody("acl-evidence-buyer-731"))
		if recorder.Code != http.StatusOK {
			t.Fatalf("expected 200, got %d body=%s", recorder.Code, recorder.Body.String())
		}
		var envelope supplyChainACLEmployeeActionEnvelope
		if err := json.Unmarshal(recorder.Body.Bytes(), &envelope); err != nil {
			t.Fatalf("decode action response: %v body=%s", err, recorder.Body.String())
		}
		if envelope.Code != 0 || envelope.Data.Action != "evidence_accessed" || envelope.Data.EvidenceID != "acl-evidence-buyer-731" ||
			envelope.Data.CustomerID != fixture.buyerCustomerID || envelope.Data.TenantID != fixture.tenantID || envelope.Data.ActorUserID != fixture.bothUserID || envelope.Data.ID == "" {
			t.Fatalf("unexpected action response: %+v", envelope)
		}
		if fixture.countEmployeeActions() != 1 {
			t.Fatal("allowed evidence access must persist exactly one action")
		}
		fixture.assertNotificationPending()
	})
	t.Run("manual evidence allowed under current operator object and account permissions", func(t *testing.T) {
		fixture := newSupplyChainACLRoutesFixture(t)
		manual := model.SupplyChainItemEvidence{
			ID: "acl-evidence-manual-731", TenantID: fixture.tenantID, ItemID: fixture.buyerItemID, ItemRevision: 1,
			SourceType: "manual", AuthorID: strconv.FormatUint(uint64(fixture.bothUserID), 10),
			SupportedField: "title", QuoteReference: "人工录入投流需求", OccurredAt: time.Now().UTC(),
		}
		if err := fixture.database.WithContext(fixture.ctx).Create(&manual).Error; err != nil {
			t.Fatal(err)
		}
		recorder := fixture.actionRequest(fixture.tenantID, fixture.bothUserID, fixture.notificationID, fixture.evidenceActionBody(manual.ID))
		if recorder.Code != http.StatusOK {
			t.Fatalf("expected manual evidence allowed, got %d body=%s", recorder.Code, recorder.Body.String())
		}
		if fixture.countEmployeeActions() != 1 {
			t.Fatal("allowed manual evidence access must persist exactly one action")
		}
	})
	t.Run("manual evidence with forged system message id rejected", func(t *testing.T) {
		fixture := newSupplyChainACLRoutesFixture(t)
		forged := model.SupplyChainItemEvidence{
			ID: "acl-evidence-manual-forged-731", TenantID: fixture.tenantID, ItemID: fixture.buyerItemID, ItemRevision: 1,
			SourceType: "manual", AuthorID: strconv.FormatUint(uint64(fixture.bothUserID), 10),
			SupportedField: "title", QuoteReference: "伪造人工证据", SystemMessageID: uint64(fixture.buyerHub.ID),
			OccurredAt: time.Now().UTC(),
		}
		if err := fixture.database.WithContext(fixture.ctx).Create(&forged).Error; err != nil {
			t.Fatal(err)
		}
		recorder := fixture.actionRequest(fixture.tenantID, fixture.bothUserID, fixture.notificationID, fixture.evidenceActionBody(forged.ID))
		if recorder.Code == http.StatusOK {
			t.Fatalf("forged manual evidence must be rejected: %s", recorder.Body.String())
		}
		if fixture.countEmployeeActions() != 0 {
			t.Fatal("rejected manual evidence must not persist action")
		}
		fixture.assertNotificationPending()
	})
	t.Run("recalled source message rejected", func(t *testing.T) {
		fixture := newSupplyChainACLRoutesFixture(t)
		if err := fixture.database.WithContext(fixture.ctx).Model(&model.MessageHub{}).
			Where("tenant_id = ? AND id = ?", fixture.tenantID, fixture.buyerHub.ID).
			Update("recalled_at", time.Now().UTC()).Error; err != nil {
			t.Fatal(err)
		}
		recorder := fixture.actionRequest(fixture.tenantID, fixture.bothUserID, fixture.notificationID, fixture.evidenceActionBody("acl-evidence-buyer-731"))
		if recorder.Code == http.StatusOK {
			t.Fatalf("recalled source evidence must be rejected: %s", recorder.Body.String())
		}
		if fixture.countEmployeeActions() != 0 {
			t.Fatal("rejected recalled evidence must not persist action")
		}
		fixture.assertNotificationPending()
	})
	t.Run("wrong source author rejected", func(t *testing.T) {
		fixture := newSupplyChainACLRoutesFixture(t)
		if err := fixture.database.WithContext(fixture.ctx).Model(&model.SupplyChainItemEvidence{}).
			Where("tenant_id = ? AND id = ?", fixture.tenantID, "acl-evidence-buyer-731").
			Update("author_id", "acl-wrong-author").Error; err != nil {
			t.Fatal(err)
		}
		recorder := fixture.actionRequest(fixture.tenantID, fixture.bothUserID, fixture.notificationID, fixture.evidenceActionBody("acl-evidence-buyer-731"))
		if recorder.Code == http.StatusOK {
			t.Fatalf("wrong source author evidence must be rejected: %s", recorder.Body.String())
		}
		if fixture.countEmployeeActions() != 0 {
			t.Fatal("rejected evidence must not persist action")
		}
	})
	t.Run("missing source message rejected", func(t *testing.T) {
		fixture := newSupplyChainACLRoutesFixture(t)
		if err := fixture.database.WithContext(fixture.ctx).Where("tenant_id = ? AND id = ?", fixture.tenantID, fixture.buyerHub.ID).
			Delete(&model.MessageHub{}).Error; err != nil {
			t.Fatal(err)
		}
		recorder := fixture.actionRequest(fixture.tenantID, fixture.bothUserID, fixture.notificationID, fixture.evidenceActionBody("acl-evidence-buyer-731"))
		if recorder.Code == http.StatusOK {
			t.Fatalf("missing source message evidence must be rejected: %s", recorder.Body.String())
		}
		if fixture.countEmployeeActions() != 0 {
			t.Fatal("rejected evidence must not persist action")
		}
	})
	t.Run("revoked customer and account access rejected", func(t *testing.T) {
		fixture := newSupplyChainACLRoutesFixture(t)
		if err := fixture.database.WithContext(fixture.ctx).Model(&model.BusinessAccountAuthorization{}).
			Where("tenant_id = ? AND user_id = ? AND account_id = ?", fixture.tenantID, fixture.bothUserID, fixture.buyerAccountID).
			Update("deleted_at", time.Now().UTC()).Error; err != nil {
			t.Fatal(err)
		}
		recorder := fixture.actionRequest(fixture.tenantID, fixture.bothUserID, fixture.notificationID, fixture.evidenceActionBody("acl-evidence-buyer-731"))
		if recorder.Code == http.StatusOK {
			t.Fatalf("revoked account evidence must be rejected: %s", recorder.Body.String())
		}
		if fixture.countEmployeeActions() != 0 {
			t.Fatal("rejected evidence must not persist action")
		}
	})
	t.Run("cross tenant action fails closed", func(t *testing.T) {
		fixture := newSupplyChainACLRoutesFixture(t)
		recorder := fixture.actionRequest(fixture.otherTenantID, fixture.bothUserID, fixture.notificationID, fixture.evidenceActionBody("acl-evidence-buyer-731"))
		if recorder.Code == http.StatusOK {
			t.Fatalf("cross tenant action must be rejected: %s", recorder.Body.String())
		}
		if fixture.countEmployeeActions() != 0 {
			t.Fatal("cross tenant action must not persist")
		}
		fixture.assertNotificationPending()
	})
	t.Run("forged evidence id rejected", func(t *testing.T) {
		fixture := newSupplyChainACLRoutesFixture(t)
		recorder := fixture.actionRequest(fixture.tenantID, fixture.bothUserID, fixture.notificationID, fixture.evidenceActionBody("acl-evidence-missing-731"))
		if recorder.Code == http.StatusOK {
			t.Fatalf("missing evidence id must be rejected: %s", recorder.Body.String())
		}
		if fixture.countEmployeeActions() != 0 {
			t.Fatal("missing evidence must not persist action")
		}
	})
}

func TestSupplyChainACLRoutesEmployeeActionSingleSideObservationAllowed(t *testing.T) {
	t.Run("single-side recipient opened action succeeds with derived customer", func(t *testing.T) {
		fixture := newSupplyChainACLRoutesFixture(t)
		recorder := fixture.actionRequest(fixture.tenantID, fixture.buyerOnlyUserID, fixture.notificationID, fmt.Sprintf(`{"action":"opened"}`))
		if recorder.Code != http.StatusOK {
			t.Fatalf("single-side opened action must succeed, got %d body=%s", recorder.Code, recorder.Body.String())
		}
		var envelope supplyChainACLEmployeeActionEnvelope
		if err := json.Unmarshal(recorder.Body.Bytes(), &envelope); err != nil {
			t.Fatalf("decode action response: %v body=%s", err, recorder.Body.String())
		}
		if envelope.Code != 0 || envelope.Data.Action != "opened" || envelope.Data.CustomerID != fixture.buyerCustomerID ||
			envelope.Data.ActorUserID != fixture.buyerOnlyUserID {
			t.Fatalf("unexpected opened action response: %+v", envelope)
		}
		if fixture.countEmployeeActions() != 1 {
			t.Fatal("single-side opened action must persist exactly one action")
		}
	})
	t.Run("single-side recipient read action succeeds", func(t *testing.T) {
		fixture := newSupplyChainACLRoutesFixture(t)
		recorder := fixture.actionRequest(fixture.tenantID, fixture.buyerOnlyUserID, fixture.notificationID, fmt.Sprintf(`{"action":"read"}`))
		if recorder.Code != http.StatusOK {
			t.Fatalf("single-side read action must succeed, got %d body=%s", recorder.Code, recorder.Body.String())
		}
		if fixture.countEmployeeActions() != 1 {
			t.Fatal("single-side read action must persist exactly one action")
		}
	})
	t.Run("single-side recipient own-side evidence allowed", func(t *testing.T) {
		fixture := newSupplyChainACLRoutesFixture(t)
		recorder := fixture.actionRequest(fixture.tenantID, fixture.buyerOnlyUserID, fixture.notificationID, fixture.evidenceActionBody("acl-evidence-buyer-731"))
		if recorder.Code != http.StatusOK {
			t.Fatalf("single-side own-side evidence access must succeed, got %d body=%s", recorder.Code, recorder.Body.String())
		}
		var envelope supplyChainACLEmployeeActionEnvelope
		if err := json.Unmarshal(recorder.Body.Bytes(), &envelope); err != nil {
			t.Fatalf("decode action response: %v body=%s", err, recorder.Body.String())
		}
		if envelope.Data.CustomerID != fixture.buyerCustomerID {
			t.Fatalf("customer must derive from allowed side: %+v", envelope.Data)
		}
		if fixture.countEmployeeActions() != 1 {
			t.Fatal("own-side evidence access must persist exactly one action")
		}
	})
	t.Run("single-side recipient other-side evidence denied", func(t *testing.T) {
		fixture := newSupplyChainACLRoutesFixture(t)
		recorder := fixture.actionRequest(fixture.tenantID, fixture.buyerOnlyUserID, fixture.notificationID, fmt.Sprintf(`{"action":"evidence_accessed","evidence_id":%q}`, "acl-evidence-seller-731"))
		if recorder.Code == http.StatusOK {
			t.Fatalf("other-side evidence access must be rejected: %s", recorder.Body.String())
		}
		if fixture.countEmployeeActions() != 0 {
			t.Fatal("rejected other-side evidence access must not persist action")
		}
	})
	t.Run("single-side recipient business action still denied", func(t *testing.T) {
		fixture := newSupplyChainACLRoutesFixture(t)
		recorder := fixture.actionRequest(fixture.tenantID, fixture.buyerOnlyUserID, fixture.notificationID, fmt.Sprintf(`{"action":"claimed","customer_id":%q,"reason":"认领"}`, fixture.buyerCustomerID))
		if recorder.Code == http.StatusOK {
			t.Fatalf("single-side business action must be rejected: %s", recorder.Body.String())
		}
		if fixture.countEmployeeActions() != 0 {
			t.Fatal("rejected business action must not persist")
		}
	})
}

func TestSupplyChainACLRoutesEmployeeActionComputesStateAndRejectsSystemEvents(t *testing.T) {
	t.Run("business action ignores client before and after state", func(t *testing.T) {
		fixture := newSupplyChainACLRoutesFixture(t)
		body := fmt.Sprintf(`{"action":"claimed","customer_id":%q,"before_state":"resolved","after_state":"resolved","reason":"认领"}`, fixture.buyerCustomerID)
		recorder := fixture.actionRequest(fixture.tenantID, fixture.bothUserID, fixture.notificationID, body)
		if recorder.Code != http.StatusOK {
			t.Fatalf("claimed action should succeed: %d body=%s", recorder.Code, recorder.Body.String())
		}
		var envelope supplyChainACLEmployeeActionEnvelope
		if err := json.Unmarshal(recorder.Body.Bytes(), &envelope); err != nil {
			t.Fatalf("decode action response: %v", err)
		}
		if envelope.Data.BeforeState != "unhandled" || envelope.Data.AfterState != "claimed" {
			t.Fatalf("state must be computed by server projection: %+v", envelope.Data)
		}
		contactBody := fmt.Sprintf(`{"action":"contacted","customer_id":%q,"before_state":"unhandled","after_state":"unhandled","reason":"已联系"}`, fixture.buyerCustomerID)
		contactRecorder := fixture.actionRequest(fixture.tenantID, fixture.bothUserID, fixture.notificationID, contactBody)
		if contactRecorder.Code != http.StatusOK {
			t.Fatalf("contacted transition should succeed: %d body=%s", contactRecorder.Code, contactRecorder.Body.String())
		}
		var contactEnvelope supplyChainACLEmployeeActionEnvelope
		if err := json.Unmarshal(contactRecorder.Body.Bytes(), &contactEnvelope); err != nil {
			t.Fatal(err)
		}
		if contactEnvelope.Data.BeforeState != "claimed" || contactEnvelope.Data.AfterState != "contacted" {
			t.Fatalf("transition chain projection wrong: %+v", contactEnvelope.Data)
		}
	})
	t.Run("delivered is system only", func(t *testing.T) {
		fixture := newSupplyChainACLRoutesFixture(t)
		body := fmt.Sprintf(`{"action":"delivered","customer_id":%q}`, fixture.buyerCustomerID)
		recorder := fixture.actionRequest(fixture.tenantID, fixture.bothUserID, fixture.notificationID, body)
		if recorder.Code == http.StatusOK || fixture.countEmployeeActions() != 0 {
			t.Fatalf("delivered must be rejected without persistence: %d body=%s actions=%d", recorder.Code, recorder.Body.String(), fixture.countEmployeeActions())
		}
		fixture.assertNotificationPending()
	})
	t.Run("read and opened record independent events", func(t *testing.T) {
		fixture := newSupplyChainACLRoutesFixture(t)
		for _, action := range []string{"opened", "read", "source_clicked"} {
			body := fmt.Sprintf(`{"action":%q,"customer_id":%q,"before_state":"claimed","after_state":"claimed"}`, action, fixture.buyerCustomerID)
			recorder := fixture.actionRequest(fixture.tenantID, fixture.bothUserID, fixture.notificationID, body)
			if recorder.Code != http.StatusOK {
				t.Fatalf("observation %s should record: %d body=%s", action, recorder.Code, recorder.Body.String())
			}
			var envelope supplyChainACLEmployeeActionEnvelope
			if err := json.Unmarshal(recorder.Body.Bytes(), &envelope); err != nil {
				t.Fatal(err)
			}
			if envelope.Data.Action != action || envelope.Data.BeforeState != "" || envelope.Data.AfterState != "" {
				t.Fatalf("observation %s must not alter business state: %+v", action, envelope.Data)
			}
		}
		if fixture.countEmployeeActions() != 3 {
			t.Fatalf("expected three independent observation events, got %d", fixture.countEmployeeActions())
		}
	})
	t.Run("revoked pair scope rejects action", func(t *testing.T) {
		fixture := newSupplyChainACLRoutesFixture(t)
		if err := fixture.database.WithContext(fixture.ctx).Model(&model.SupplyChainMatchScopeAuthorization{}).
			Where("tenant_id = ? AND id = ?", fixture.tenantID, fixture.scopeID).
			Updates(map[string]any{"status": model.SupplyChainStatusRevoked, "version": 2}).Error; err != nil {
			t.Fatal(err)
		}
		body := fmt.Sprintf(`{"action":"claimed","customer_id":%q,"reason":"认领"}`, fixture.buyerCustomerID)
		recorder := fixture.actionRequest(fixture.tenantID, fixture.bothUserID, fixture.notificationID, body)
		if recorder.Code == http.StatusOK || fixture.countEmployeeActions() != 0 {
			t.Fatalf("revoked scope must reject action: %d body=%s", recorder.Code, recorder.Body.String())
		}
	})
}

func TestSupplyChainACLRoutesAssistantProductionSourceAuthorizer(t *testing.T) {
	itemsCall := service.CRMAssistantToolCall{Name: service.CRMAssistantToolSupplyChainItems}
	t.Run("assistant citations available with real personal source ACL", func(t *testing.T) {
		fixture := newSupplyChainACLRoutesFixture(t)
		evidence, err := fixture.assistantExecute(fixture.tenantID, fixture.bothUserID, itemsCall)
		if err != nil {
			t.Fatalf("assistant execute failed: %v", err)
		}
		rendered := fmt.Sprintf("%+v", evidence)
		for _, expected := range []string{
			"ObjectType:supply_chain_item", fixture.buyerItemID, fixture.sellerItemID,
			"买方原话需要上海投流", "卖方原话承接上海投流",
		} {
			if !strings.Contains(rendered, expected) {
				t.Fatalf("assistant response missing authorized citation %q: %s", expected, rendered)
			}
		}
	})
	t.Run("restricted account user only sees its own side", func(t *testing.T) {
		fixture := newSupplyChainACLRoutesFixture(t)
		evidence, err := fixture.assistantExecute(fixture.tenantID, fixture.buyerOnlyUserID, itemsCall)
		if err != nil {
			t.Fatalf("assistant execute failed: %v", err)
		}
		rendered := fmt.Sprintf("%+v", evidence)
		if !strings.Contains(rendered, fixture.buyerItemID) || !strings.Contains(rendered, "买方原话需要上海投流") {
			t.Fatalf("assistant response missing buyer authorized citation: %s", rendered)
		}
		for _, hidden := range []string{fixture.sellerItemID, "卖方乙", "卖方原话承接上海投流", "报价7000元/项目"} {
			if strings.Contains(rendered, hidden) {
				t.Fatalf("assistant response leaked unauthorized seller content %q: %s", hidden, rendered)
			}
		}
	})
	t.Run("recalled source message hidden in assistant citations", func(t *testing.T) {
		fixture := newSupplyChainACLRoutesFixture(t)
		if err := fixture.database.WithContext(fixture.ctx).Model(&model.MessageHub{}).
			Where("tenant_id = ? AND id = ?", fixture.tenantID, fixture.sellerHub.ID).
			Update("recalled_at", time.Now().UTC()).Error; err != nil {
			t.Fatal(err)
		}
		evidence, err := fixture.assistantExecute(fixture.tenantID, fixture.bothUserID, itemsCall)
		if err != nil {
			t.Fatalf("assistant execute failed: %v", err)
		}
		rendered := fmt.Sprintf("%+v", evidence)
		if !strings.Contains(rendered, "买方原话需要上海投流") {
			t.Fatalf("assistant response missing unaffected buyer citation: %s", rendered)
		}
		if strings.Contains(rendered, "卖方原话承接上海投流") {
			t.Fatalf("assistant response leaked recalled source excerpt: %s", rendered)
		}
	})
	t.Run("cross tenant assistant fails closed without citations", func(t *testing.T) {
		fixture := newSupplyChainACLRoutesFixture(t)
		evidence, err := fixture.assistantExecute(fixture.otherTenantID, fixture.bothUserID, itemsCall)
		rendered := fmt.Sprintf("%+v %v", evidence, err)
		for _, hidden := range []string{fixture.buyerItemID, fixture.sellerItemID, "买方原话需要上海投流", "卖方原话承接上海投流"} {
			if strings.Contains(rendered, hidden) {
				t.Fatalf("cross tenant assistant leaked %q: %s", hidden, rendered)
			}
		}
	})
}

func TestSupplyChainACLRoutesCanonicalizesMergedCustomerAndRejectsDeleted(t *testing.T) {
	t.Run("merged customer uses canonical for detail and action", func(t *testing.T) {
		fixture := newSupplyChainACLRoutesFixture(t)
		var buyerOrigin model.Customer
		if err := fixture.database.WithContext(fixture.ctx).
			Where("tenant_id = ? AND id = ?", fixture.tenantID, fixture.buyerCustomerID).First(&buyerOrigin).Error; err != nil {
			t.Fatal(err)
		}
		originsJSON, err := json.Marshal([]model.Customer{buyerOrigin})
		if err != nil {
			t.Fatal(err)
		}
		primary := model.Customer{
			TenantID: fixture.tenantID, ID: "acl-merged-primary-731", UnifiedID: "qq:acl-merged-primary-731",
			Name: "合并主客户", SourceChannel: "qq", SourceAccountID: "201",
			SourceConversationID: "conv-buyer", SourceMessageID: "msg-buyer-731",
			Industry: "广告", QQOpenID: "acl-member-buyer", CRMOrigins: string(originsJSON),
		}
		if err := fixture.database.WithContext(fixture.ctx).Create(&primary).Error; err != nil {
			t.Fatal(err)
		}
		if err := fixture.database.WithContext(fixture.ctx).Model(&model.Customer{}).
			Where("tenant_id = ? AND id = ?", fixture.tenantID, fixture.buyerCustomerID).
			UpdateColumn("merged_into_id", primary.ID).Error; err != nil {
			t.Fatal(err)
		}
		if err := fixture.database.WithContext(fixture.ctx).
			Where("tenant_id = ? AND id = ?", fixture.tenantID, fixture.buyerCustomerID).
			Delete(&model.Customer{}).Error; err != nil {
			t.Fatal(err)
		}
		recorder := fixture.detailRequest(fixture.tenantID, fixture.bothUserID, fixture.notificationID, fixture.bothRecipientID)
		if recorder.Code != http.StatusOK {
			t.Fatalf("merged customer detail must succeed, got %d body=%s", recorder.Code, recorder.Body.String())
		}
		envelope := decodeSupplyChainACLDetail(t, recorder)
		if envelope.Data.Kind != service.SupplyChainNotificationFullView || envelope.Data.Buyer == nil ||
			envelope.Data.Buyer.CustomerID != primary.ID || envelope.Data.Buyer.CustomerName != primary.Name {
			t.Fatalf("merged customer detail must expose canonical customer: %s", recorder.Body.String())
		}
		if strings.Contains(recorder.Body.String(), "买方甲") {
			t.Fatalf("merged old customer name leaked: %s", recorder.Body.String())
		}
		actionRecorder := fixture.actionRequest(fixture.tenantID, fixture.bothUserID, fixture.notificationID, fixture.evidenceActionBody("acl-evidence-buyer-731"))
		if actionRecorder.Code != http.StatusOK {
			t.Fatalf("merged customer action must succeed, got %d body=%s", actionRecorder.Code, actionRecorder.Body.String())
		}
		if fixture.countEmployeeActions() != 1 {
			t.Fatalf("merged customer action must persist once, got %d", fixture.countEmployeeActions())
		}
		acl := newSupplyChainSourceACL(fixture.database)
		resolvedCustomer, err := acl.ResolveSupplyChainEmployeeActionCustomer(fixture.ctx, service.SupplyChainEmployeeActionAuthorizationRequest{
			TenantID: fixture.tenantID, ActorUserID: fixture.buyerOnlyUserID, NotificationID: fixture.notificationID,
			Action: "opened",
		})
		if err != nil || resolvedCustomer != primary.ID {
			t.Fatalf("action customer resolution must return canonical customer, got %q err=%v", resolvedCustomer, err)
		}
	})
	t.Run("deleted customer detail and action fail closed", func(t *testing.T) {
		fixture := newSupplyChainACLRoutesFixture(t)
		if err := fixture.database.WithContext(fixture.ctx).
			Where("tenant_id = ? AND id = ?", fixture.tenantID, fixture.buyerCustomerID).
			Delete(&model.Customer{}).Error; err != nil {
			t.Fatal(err)
		}
		detailRecorder := fixture.detailRequest(fixture.tenantID, fixture.bothUserID, fixture.notificationID, fixture.bothRecipientID)
		if detailRecorder.Code == http.StatusOK {
			envelope := decodeSupplyChainACLDetail(t, detailRecorder)
			if envelope.Data.Kind != service.SupplyChainNotificationSafeTaskView || envelope.Data.Buyer != nil || envelope.Data.Seller != nil {
				t.Fatalf("deleted customer detail must not expose content: %s", detailRecorder.Body.String())
			}
		}
		if strings.Contains(detailRecorder.Body.String(), "买方甲") || strings.Contains(detailRecorder.Body.String(), "买方原话需要上海投流") {
			t.Fatalf("deleted customer detail leaked content: %s", detailRecorder.Body.String())
		}
		actionRecorder := fixture.actionRequest(fixture.tenantID, fixture.bothUserID, fixture.notificationID, fixture.evidenceActionBody("acl-evidence-buyer-731"))
		if actionRecorder.Code == http.StatusOK || fixture.countEmployeeActions() != 0 {
			t.Fatalf("deleted customer action must be rejected: %d body=%s", actionRecorder.Code, actionRecorder.Body.String())
		}
		acl := newSupplyChainSourceACL(fixture.database)
		allowed, err := acl.AuthorizeSupplyChainEmployeeEvidence(fixture.ctx, fixture.tenantID, fixture.bothUserID, "acl-evidence-buyer-731")
		if err != nil || allowed {
			t.Fatalf("deleted customer evidence must be denied, allowed=%t err=%v", allowed, err)
		}
	})
}
