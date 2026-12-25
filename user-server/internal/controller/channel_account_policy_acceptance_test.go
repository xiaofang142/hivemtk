//go:build integration

package controller

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"

	"hivemtk-user/internal/middleware"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/edition"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/pkg/utils"
	"hivemtk-user/internal/service"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

type accountPolicyAcceptance struct {
	database  *gorm.DB
	server    *httptest.Server
	groupCode string
	tokens    map[string]string
}

type accountPolicyAcceptanceResponse struct {
	Code json.RawMessage `json:"code"`
	Data struct {
		ID                           uint `json:"id"`
		GroupReplyEnabled            bool `json:"group_reply_enabled"`
		GroupReplyMessageThreshold   int  `json:"group_reply_message_threshold"`
		GroupLeadEnabled             bool `json:"group_lead_enabled"`
		GroupLeadMessageThreshold    int  `json:"group_lead_message_threshold"`
		PrivateReplyEnabled          bool `json:"private_reply_enabled"`
		PrivateReplyMessageThreshold int  `json:"private_reply_message_threshold"`
		PrivateLeadEnabled           bool `json:"private_lead_enabled"`
		PrivateLeadMessageThreshold  int  `json:"private_lead_message_threshold"`
	} `json:"data"`
}

func newAccountPolicyAcceptance(t *testing.T) *accountPolicyAcceptance {
	t.Helper()
	previousMode := tenant.CurrentMode()
	previousEdition := edition.Current()
	previousTestMode := middleware.IsTestMode
	tenant.SetMode(tenant.ModeOff)
	edition.ResetForTest(edition.TypeCustom)
	middleware.IsTestMode = false
	t.Cleanup(func() {
		tenant.SetMode(previousMode)
		edition.ResetForTest(previousEdition)
		middleware.IsTestMode = previousTestMode
	})
	database := testutil.NewTestDB(t, &model.ChannelGroup{}, &model.ChannelAccount{}, &model.AIAgent{}, &model.SystemUser{}, &model.RoleMenuPermission{})
	tenant.SetMode(tenant.ModeOn)
	systemDB := database.WithContext(tenant.WithSystemScope(context.Background()))
	channel := model.ChannelGroup{TenantID: 0, Name: "029策略验收", Code: "sagex", Enabled: true}
	if err := systemDB.Create(&channel).Error; err != nil {
		t.Fatalf("创建隔离渠道分组失败：%v", err)
	}
	agents := []model.AIAgent{
		{ID: 290101, TenantID: 1, AgentCode: "029-policy-reply", Name: "029策略回复智能体", AgentType: string(model.AgentTypeSales), Status: 1},
		{ID: 290102, TenantID: 1, AgentCode: "029-policy-lead", Name: "029策略线索智能体", AgentType: string(model.AgentTypeLeadMining), Status: 1},
	}
	if err := systemDB.Session(&gorm.Session{SkipHooks: true}).Create(&agents).Error; err != nil {
		t.Fatalf("创建隔离策略智能体失败：%v", err)
	}
	users := []model.SystemUser{
		{ID: 290001, TenantID: 1, Username: "029-policy-admin", Password: "unused", Role: "admin", DataScope: "all", Status: 1, Enabled: true},
		{ID: 290002, TenantID: 2, Username: "029-policy-other-tenant", Password: "unused", Role: "admin", DataScope: "all", Status: 1, Enabled: true},
		{ID: 290003, TenantID: 1, Username: "029-policy-staff", Password: "unused", Role: "staff", DataScope: "self", Status: 1, Enabled: true},
	}
	if err := systemDB.Session(&gorm.Session{SkipHooks: true}).Create(&users).Error; err != nil {
		t.Fatalf("创建隔离权限用户失败：%v", err)
	}
	grant := model.RoleMenuPermission{TenantID: 1, RoleCode: "staff", MenuKey: "channelAccount"}
	if err := systemDB.Create(&grant).Error; err != nil {
		t.Fatalf("创建角色上限负例失败：%v", err)
	}
	middleware.SetMenuGrantProvider(service.NewMenuService().GrantProvider)
	middleware.SetOwnerLookup(service.NewDataScopeService().LookupOwner)
	t.Cleanup(func() {
		middleware.SetMenuGrantProvider(nil)
		middleware.SetOwnerLookup(nil)
	})
	controller := NewChannelAccountController(service.NewChannelAccountService())
	router := gin.New()
	auth := router.Group("/api", middleware.JWTAuthMiddleware(), middleware.TenantMiddleware(), middleware.RoutePolicyGuard(), middleware.DataScopeGuard())
	auth.POST("/channel-accounts", controller.Create)
	auth.GET("/channel-accounts/:id", controller.Get)
	auth.PUT("/channel-accounts/:id", controller.Update)
	server := httptest.NewServer(router)
	t.Cleanup(server.Close)
	fixture := &accountPolicyAcceptance{database: database, server: server, groupCode: channel.Code, tokens: make(map[string]string)}
	jwtUtils := utils.NewJWTUtils(utils.DefaultJWTConfig)
	for _, user := range users {
		token, err := jwtUtils.GenerateTokenForTenant(user.ID, user.Username, user.Role, user.DataScope, 0, 0, user.TenantID)
		if err != nil {
			t.Fatalf("签发真实验收令牌失败：%v", err)
		}
		fixture.tokens[user.Role+strconv.FormatUint(uint64(user.TenantID), 10)] = token
	}
	missingTenant, err := jwtUtils.GenerateTokenForTenant(users[0].ID, users[0].Username, users[0].Role, "all", 0, 0, 0)
	if err != nil {
		t.Fatalf("签发缺租户令牌失败：%v", err)
	}
	fixture.tokens["missing-tenant"] = missingTenant
	wrongConfig := utils.DefaultJWTConfig
	wrongConfig.SecretKey = rand.Text() + rand.Text()
	wrongSignature, err := utils.NewJWTUtils(wrongConfig).GenerateTokenForTenant(users[0].ID, users[0].Username, "admin", "all", 0, 0, 1)
	if err != nil {
		t.Fatalf("签发错误签名负例失败：%v", err)
	}
	fixture.tokens["wrong-signature"] = wrongSignature
	return fixture
}

func (f *accountPolicyAcceptance) request(t *testing.T, method, path, tokenKey string, payload map[string]any, expectedStatus int) accountPolicyAcceptanceResponse {
	t.Helper()
	var body io.Reader
	if payload != nil {
		data, err := json.Marshal(payload)
		if err != nil {
			t.Fatalf("编码策略请求失败：%v", err)
		}
		body = bytes.NewReader(data)
	}
	request, err := http.NewRequest(method, f.server.URL+path, body)
	if err != nil {
		t.Fatalf("创建真实HTTP请求失败：%v", err)
	}
	request.Header.Set("Content-Type", "application/json")
	if tokenKey != "" {
		request.Header.Set("Authorization", "Bearer "+f.tokens[tokenKey])
	}
	response, err := f.server.Client().Do(request)
	if err != nil {
		t.Fatalf("账号策略真实HTTP请求失败：%v", err)
	}
	defer response.Body.Close()
	data, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatalf("读取完整HTTP响应失败：%v", err)
	}
	if response.StatusCode != expectedStatus {
		t.Fatalf("账号策略响应状态不符：method=%s path=%s got=%d want=%d body=%s", method, path, response.StatusCode, expectedStatus, data)
	}
	var result accountPolicyAcceptanceResponse
	if err := json.Unmarshal(data, &result); err != nil {
		t.Fatalf("解析策略响应失败：%v body=%s", err, data)
	}
	if expectedStatus == http.StatusOK && string(result.Code) != "0" {
		t.Fatalf("成功HTTP响应包含业务错误：%s", data)
	}
	expectedErrorCodes := map[int]string{
		http.StatusBadRequest:   `"INVALID_PARAM_1001"`,
		http.StatusUnauthorized: `"UNAUTHORIZED_2001"`,
		http.StatusForbidden:    "403",
		http.StatusNotFound:     `"NOT_FOUND_1002"`,
	}
	if code, ok := expectedErrorCodes[expectedStatus]; ok && string(result.Code) != code {
		t.Fatalf("错误HTTP响应的业务错误码不符：got=%s want=%s body=%s", result.Code, code, data)
	}
	t.Logf("真实HTTP验收：%s %s → %d", method, path, response.StatusCode)
	return result
}

func (f *accountPolicyAcceptance) payload() map[string]any {
	return map[string]any{"group_code": f.groupCode, "name": "029账号策略🙂", "type": "dm", "data_scope": "{}", "status": 1, "auto_reply_agent_id": 290101, "lead_mining_agent_id": 290102}
}

func (f *accountPolicyAcceptance) assertPolicy(t *testing.T, id uint, groupReply, groupLead, privateReply, privateLead bool, groupReplyThreshold, groupLeadThreshold, privateReplyThreshold, privateLeadThreshold int) {
	t.Helper()
	path := fmt.Sprintf("/api/channel-accounts/%d", id)
	response := f.request(t, http.MethodGet, path, "admin1", nil, http.StatusOK)
	policy := response.Data
	if policy.ID != id || policy.GroupReplyEnabled != groupReply || policy.GroupLeadEnabled != groupLead || policy.PrivateReplyEnabled != privateReply || policy.PrivateLeadEnabled != privateLead || policy.GroupReplyMessageThreshold != groupReplyThreshold || policy.GroupLeadMessageThreshold != groupLeadThreshold || policy.PrivateReplyMessageThreshold != privateReplyThreshold || policy.PrivateLeadMessageThreshold != privateLeadThreshold {
		t.Fatalf("HTTP重新读取的账号策略不符：%+v", policy)
	}
	var row model.ChannelAccount
	if err := f.database.WithContext(tenant.WithSystemScope(context.Background())).First(&row, id).Error; err != nil {
		t.Fatalf("从真实PostgreSQL重新读取策略失败：%v", err)
	}
	if row.TenantID != 1 || row.GroupReplyEnabled != groupReply || row.GroupLeadEnabled != groupLead || row.PrivateReplyEnabled != privateReply || row.PrivateLeadEnabled != privateLead || row.GroupReplyMessageThreshold != groupReplyThreshold || row.GroupLeadMessageThreshold != groupLeadThreshold || row.PrivateReplyMessageThreshold != privateReplyThreshold || row.PrivateLeadMessageThreshold != privateLeadThreshold {
		t.Fatalf("持久化账号策略不符：%+v", row)
	}
}

func TestChannelAccountPolicyAcceptance_PersistenceAndIndependentSwitches(t *testing.T) {
	f := newAccountPolicyAcceptance(t)
	created := f.request(t, http.MethodPost, "/api/channel-accounts", "admin1", f.payload(), http.StatusOK)
	id := created.Data.ID
	if id == 0 {
		t.Fatal("创建账号未返回持久化ID")
	}
	f.assertPolicy(t, id, false, false, false, false, 20, 20, 2, 2)
	path := fmt.Sprintf("/api/channel-accounts/%d", id)
	payload := f.payload()
	payload["group_reply_enabled"], payload["private_reply_enabled"] = true, true
	payload["group_reply_message_threshold"], payload["private_reply_message_threshold"] = 4, 7
	f.request(t, http.MethodPut, path, "admin1", payload, http.StatusOK)
	f.assertPolicy(t, id, true, false, true, false, 4, 20, 7, 2)
	payload["group_lead_enabled"], payload["private_lead_enabled"] = true, true
	payload["group_lead_message_threshold"], payload["private_lead_message_threshold"] = 37, 7
	f.request(t, http.MethodPut, path, "admin1", payload, http.StatusOK)
	f.assertPolicy(t, id, true, true, true, true, 4, 37, 7, 7)
	payload = f.payload()
	payload["group_reply_enabled"], payload["private_reply_enabled"] = false, false
	f.request(t, http.MethodPut, path, "admin1", payload, http.StatusOK)
	f.assertPolicy(t, id, false, true, false, true, 4, 37, 7, 7)
	payload["group_lead_enabled"], payload["private_lead_enabled"] = false, false
	f.request(t, http.MethodPut, path, "admin1", payload, http.StatusOK)
	f.assertPolicy(t, id, false, false, false, false, 4, 37, 7, 7)
	f.request(t, http.MethodPut, path, "admin1", f.payload(), http.StatusOK)
	f.assertPolicy(t, id, false, false, false, false, 4, 37, 7, 7)
}

func TestChannelAccountPolicyAcceptance_ThresholdValidation(t *testing.T) {
	f := newAccountPolicyAcceptance(t)
	created := f.request(t, http.MethodPost, "/api/channel-accounts", "admin1", f.payload(), http.StatusOK)
	path := fmt.Sprintf("/api/channel-accounts/%d", created.Data.ID)
	for _, value := range []int{1, 10000} {
		payload := f.payload()
		payload["group_reply_message_threshold"], payload["private_reply_message_threshold"] = value, value
		f.request(t, http.MethodPut, path, "admin1", payload, http.StatusOK)
		f.assertPolicy(t, created.Data.ID, false, false, false, false, value, 20, value, 2)
	}
	for _, field := range []string{"group_reply_message_threshold", "private_reply_message_threshold", "group_lead_message_threshold", "private_lead_message_threshold"} {
		for _, value := range []any{0, 10001, -1, 1.5, "20"} {
			t.Run(fmt.Sprintf("%s_%v", field, value), func(t *testing.T) {
				payload := f.payload()
				payload[field] = value
				f.request(t, http.MethodPut, path, "admin1", payload, http.StatusBadRequest)
				f.assertPolicy(t, created.Data.ID, false, false, false, false, 10000, 20, 10000, 2)
			})
		}
	}
}

func TestChannelAccountPolicyAcceptance_AuthenticationAndTenantIsolation(t *testing.T) {
	f := newAccountPolicyAcceptance(t)
	created := f.request(t, http.MethodPost, "/api/channel-accounts", "admin1", f.payload(), http.StatusOK)
	path := fmt.Sprintf("/api/channel-accounts/%d", created.Data.ID)
	for _, sample := range []struct {
		name, token string
		status      int
	}{
		{"missing_token", "", http.StatusUnauthorized},
		{"invalid_signature", "wrong-signature", http.StatusUnauthorized},
		{"missing_tenant_claim", "missing-tenant", http.StatusUnauthorized},
		{"staff_with_ineligible_menu_grant", "staff1", http.StatusForbidden},
		{"other_tenant_admin", "admin2", http.StatusNotFound},
	} {
		t.Run(sample.name, func(t *testing.T) {
			f.request(t, http.MethodGet, path, sample.token, nil, sample.status)
			payload := f.payload()
			payload["group_reply_enabled"], payload["private_lead_enabled"] = true, true
			payload["tenant_id"] = 1
			f.request(t, http.MethodPut, path, sample.token, payload, sample.status)
			f.assertPolicy(t, created.Data.ID, false, false, false, false, 20, 20, 2, 2)
		})
	}
}
