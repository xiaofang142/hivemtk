package router

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

type supplyChainLeadMarkRoutesFixture struct {
	database      *gorm.DB
	tenantID      uint
	otherTenantID uint
	viewerUserID  uint
	adminUserID   uint
	hubA          model.MessageHub
	hubB          model.MessageHub
	hubOther      model.MessageHub
}

func newSupplyChainLeadMarkRoutesFixture(t *testing.T) *supplyChainLeadMarkRoutesFixture {
	t.Helper()
	previous := tenant.CurrentMode()
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() {
		tenant.ResetRegistryForTest()
		tenant.SetMode(previous)
	})
	const tid = uint(91)
	const other = uint(92)
	const viewerID = uint(9101)
	const adminID = uint(9102)
	database := testutil.NewTestDB(t,
		&model.SystemUser{},
		&model.Channel{},
		&model.ChannelAccount{},
		&model.BusinessAccountAuthorization{},
		&model.ChannelAccountAuthorization{},
		&model.Customer{},
		&model.MessageHub{},
		&model.SupplyChainTask{},
		&model.SupplyChainTaskItem{},
		&model.SupplyChainItem{},
	)
	if database == nil {
		t.Fatal("test database unavailable")
	}
	ctx := tenant.WithTenantID(context.Background(), tid)
	mustCreate := func(value any) {
		t.Helper()
		if err := database.WithContext(ctx).Create(value).Error; err != nil {
			t.Fatalf("seed fixture failed: %v", err)
		}
	}
	mustCreate(&model.SystemUser{
		TenantID: tid, ID: viewerID, Username: "lead-routes-viewer-91", Password: "x",
		Role: "staff", DataScope: model.DataScopeSelf, Enabled: true, Status: 1,
	})
	mustCreate(&model.SystemUser{
		TenantID: tid, ID: adminID, Username: "lead-routes-admin-91", Password: "x",
		Role: model.SystemUserRoleAdmin, DataScope: model.DataScopeAll, Enabled: true, Status: 1,
	})
	mustCreate(&model.Channel{TenantID: tid, ID: 1, Name: "企业微信", Code: "wecom", Type: "dm", Enabled: true})
	mustCreate(&model.ChannelAccount{TenantID: tid, ID: 101, ChannelID: 1, Name: "账号甲", IdentifyCode: "lead-routes-code-a", DataScope: "{}", Status: 1})
	mustCreate(&model.ChannelAccount{TenantID: tid, ID: 102, ChannelID: 1, Name: "账号乙", IdentifyCode: "lead-routes-code-b", DataScope: "{}", Status: 1})
	mustCreate(&model.BusinessAccountAuthorization{TenantID: tid, UserID: viewerID, Channel: "wecom", AccountID: "101", Scope: "read"})
	occurred := time.Date(2026, 12, 18, 9, 0, 0, 0, time.UTC)
	customerA := model.Customer{
		TenantID: tid, ID: "lead-routes-customer-a", UnifiedID: "qq:routes-member-a", Name: "客户甲",
		SourceChannel: "qq", SourceAccountID: "101", SourceConversationID: "conv-a", SourceMessageID: "msg-a",
		Industry: "广告", QQOpenID: "routes-member-a", CRMOrigins: "[]",
	}
	customerSeller := model.Customer{
		TenantID: tid, ID: "lead-routes-customer-seller", UnifiedID: "qq:routes-member-seller", Name: "卖方丙",
		SourceAccountID: "101", Industry: "广告", CRMOrigins: "[]",
	}
	customerB := model.Customer{
		TenantID: tid, ID: "lead-routes-customer-b", UnifiedID: "qq:routes-member-b", Name: "客户乙",
		SourceChannel: "qq", SourceAccountID: "102", SourceConversationID: "conv-b", SourceMessageID: "msg-b",
		Industry: "广告", QQOpenID: "routes-member-b", CRMOrigins: "[]",
	}
	mustCreate(&customerA)
	mustCreate(&customerSeller)
	mustCreate(&customerB)
	hubA := model.MessageHub{
		TenantID: tid, Platform: "qq", AccountID: "101", ConversationID: "conv-a",
		MsgID: "msg-a", Direction: "inbound", MsgType: "text", SenderID: "routes-member-a",
		Content: "需要上海投流", SentAt: occurred,
	}
	hubB := model.MessageHub{
		TenantID: tid, Platform: "qq", AccountID: "102", ConversationID: "conv-b",
		MsgID: "msg-b", Direction: "inbound", MsgType: "text", SenderID: "routes-member-b",
		Content: "需要剪辑", SentAt: occurred,
	}
	hubOther := model.MessageHub{
		TenantID: other, Platform: "qq", AccountID: "101", ConversationID: "conv-other",
		MsgID: "msg-other", Direction: "inbound", MsgType: "text", SenderID: "routes-member-other",
		Content: "跨租户原话", SentAt: occurred,
	}
	mustCreate(&hubA)
	mustCreate(&hubB)
	ctxOther := tenant.WithTenantID(context.Background(), other)
	if err := database.WithContext(ctxOther).Create(&hubOther).Error; err != nil {
		t.Fatalf("seed fixture failed: %v", err)
	}
	mustCreate(&model.SupplyChainTask{
		ID: "lead-routes-task-a", TenantID: tid, EventID: "lead-routes-event-a",
		SystemMessageID: uint64(hubA.ID), ChannelAccountID: "101", Status: model.SupplyChainStatusComplete,
	})
	mustCreate(&model.SupplyChainTask{
		ID: "lead-routes-task-b", TenantID: tid, EventID: "lead-routes-event-b",
		SystemMessageID: uint64(hubB.ID), ChannelAccountID: "102", Status: model.SupplyChainStatusComplete,
	})
	mustCreate(&model.SupplyChainItem{
		ID: "lead-routes-item-buyer", TenantID: tid, CustomerID: customerA.ID,
		Role: model.SupplyChainRoleBuyer, SourceAccountID: "101", Status: model.SupplyChainStatusActive, CurrentRevision: 1,
	})
	mustCreate(&model.SupplyChainItem{
		ID: "lead-routes-item-seller", TenantID: tid, CustomerID: customerSeller.ID,
		Role: model.SupplyChainRoleSeller, SourceAccountID: "101", Status: model.SupplyChainStatusActive, CurrentRevision: 1,
	})
	mustCreate(&model.SupplyChainItem{
		ID: "lead-routes-item-b", TenantID: tid, CustomerID: customerB.ID,
		Role: model.SupplyChainRoleBuyer, SourceAccountID: "102", Status: model.SupplyChainStatusActive, CurrentRevision: 1,
	})
	mustCreate(&model.SupplyChainTaskItem{TenantID: tid, TaskID: "lead-routes-task-a", Ordinal: 1, ItemID: "lead-routes-item-seller"})
	mustCreate(&model.SupplyChainTaskItem{TenantID: tid, TaskID: "lead-routes-task-a", Ordinal: 2, ItemID: "lead-routes-item-buyer"})
	mustCreate(&model.SupplyChainTaskItem{TenantID: tid, TaskID: "lead-routes-task-b", Ordinal: 1, ItemID: "lead-routes-item-b"})
	return &supplyChainLeadMarkRoutesFixture{
		database: database, tenantID: tid, otherTenantID: other,
		viewerUserID: viewerID, adminUserID: adminID,
		hubA: hubA, hubB: hubB, hubOther: hubOther,
	}
}

func (fixture *supplyChainLeadMarkRoutesFixture) request(tenantID, userID uint, query string, systemScope bool) *httptest.ResponseRecorder {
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
	target := "/supply-chain/lead-marks"
	if query != "" {
		target += "?" + query
	}
	engine.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, target, nil))
	return recorder
}

type supplyChainLeadMarkRoutesEnvelope struct {
	Code int `json:"code"`
	Data struct {
		Items []map[string]any `json:"items"`
	} `json:"data"`
}

func TestSupplyChainLeadMarkRoutesReturnAuthorizedMarksFromPersistedTables(t *testing.T) {
	fixture := newSupplyChainLeadMarkRoutesFixture(t)
	recorder := fixture.request(fixture.tenantID, fixture.viewerUserID,
		fmt.Sprintf("message_ids=%d,%d", fixture.hubB.ID, fixture.hubA.ID), false)
	if recorder.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d body=%s", recorder.Code, recorder.Body.String())
	}
	var envelope supplyChainLeadMarkRoutesEnvelope
	if err := json.Unmarshal(recorder.Body.Bytes(), &envelope); err != nil {
		t.Fatalf("invalid response json: %v body=%s", err, recorder.Body.String())
	}
	if envelope.Code != 0 || len(envelope.Data.Items) != 1 {
		t.Fatalf("expected one authorized mark, body=%s", recorder.Body.String())
	}
	mark := envelope.Data.Items[0]
	if mark["message_hub_id"] != float64(fixture.hubA.ID) || mark["is_supply_chain_lead"] != true ||
		mark["item_count"] != float64(2) {
		t.Fatalf("unexpected mark payload: %+v body=%s", mark, recorder.Body.String())
	}
	roles, ok := mark["roles"].([]any)
	if !ok || len(roles) != 2 || roles[0] != "buyer" || roles[1] != "seller" {
		t.Fatalf("unexpected mark roles: %+v body=%s", mark["roles"], recorder.Body.String())
	}
}

func TestSupplyChainLeadMarkRoutesReturnEmptyForUnauthorizedOrMissingMessages(t *testing.T) {
	fixture := newSupplyChainLeadMarkRoutesFixture(t)
	cases := []struct {
		name         string
		tenantID     uint
		userID       uint
		messageHubID uint
	}{
		{"unauthorized account", fixture.tenantID, fixture.viewerUserID, fixture.hubB.ID},
		{"admin without explicit grants", fixture.tenantID, fixture.adminUserID, fixture.hubA.ID},
		{"other tenant message", fixture.tenantID, fixture.viewerUserID, fixture.hubOther.ID},
		{"missing message", fixture.tenantID, fixture.viewerUserID, 999999},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			recorder := fixture.request(testCase.tenantID, testCase.userID,
				fmt.Sprintf("message_ids=%d", testCase.messageHubID), false)
			if recorder.Code != http.StatusOK {
				t.Fatalf("unauthorized or missing message must return 200 empty, got %d body=%s",
					recorder.Code, recorder.Body.String())
			}
			var rawEnvelope struct {
				Code int                        `json:"code"`
				Data map[string]json.RawMessage `json:"data"`
			}
			if err := json.Unmarshal(recorder.Body.Bytes(), &rawEnvelope); err != nil {
				t.Fatalf("invalid response json: %v body=%s", err, recorder.Body.String())
			}
			if rawEnvelope.Code != 0 || string(rawEnvelope.Data["items"]) != "[]" {
				t.Fatalf("expected empty array items, body=%s", recorder.Body.String())
			}
		})
	}
}
