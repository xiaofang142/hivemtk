package controller

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
)

func TestCustomerMessageQueryParsesLocateAliases(t *testing.T) {
	cases := []struct {
		name    string
		target  string
		invalid bool
	}{
		{
			name:   "all locate fields",
			target: "/api/customer-360/messages?source_account_id=acc-1&session_id=conv-1&message_id=101&author_id=author-1&limit=20",
		},
		{
			name:   "account_id alias",
			target: "/api/customer-360/messages?account_id=alias-a&session_id=conv-a&message_id=hub:7&author_id=member-a",
		},
		{
			name:   "profile_account fallback",
			target: "/api/customer-360/messages?profile_account=profile-a&session_id=conv-p&message_id=8&author_id=member-p",
		},
		{
			name:   "source_account_id precedence",
			target: "/api/customer-360/messages?source_account_id=source-a&account_id=alias-a",
		},
		{
			name:    "invalid locate_origin",
			target:  "/api/customer-360/messages?locate_origin=maybe",
			invalid: true,
		},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			gin.SetMode(gin.TestMode)
			recorder := httptest.NewRecorder()
			ctx, _ := gin.CreateTestContext(recorder)
			ctx.Request = httptest.NewRequest(http.MethodGet, testCase.target, nil)
			query, ok := customerMessageQuery(ctx)
			if testCase.invalid {
				assert.False(t, ok)
				assert.Equal(t, http.StatusBadRequest, recorder.Code)
				return
			}
			assert.True(t, ok)
			switch testCase.name {
			case "all locate fields":
				assert.Equal(t, "acc-1", query.SourceAccountID)
				assert.Equal(t, "acc-1", query.AccountID)
				assert.Equal(t, "conv-1", query.SessionID)
				assert.Equal(t, "101", query.MessageID)
				assert.Equal(t, "author-1", query.AuthorID)
				assert.Equal(t, 20, query.Limit)
			case "account_id alias":
				assert.Equal(t, "alias-a", query.SourceAccountID)
				assert.Equal(t, "alias-a", query.AccountID)
				assert.Equal(t, "conv-a", query.SessionID)
				assert.Equal(t, "hub:7", query.MessageID)
				assert.Equal(t, "member-a", query.AuthorID)
			case "profile_account fallback":
				assert.Equal(t, "profile-a", query.SourceAccountID)
				assert.Equal(t, "profile-a", query.AccountID)
				assert.Equal(t, "8", query.MessageID)
			case "source_account_id precedence":
				assert.Equal(t, "source-a", query.SourceAccountID)
				assert.Equal(t, "source-a", query.AccountID)
			}
		})
	}
}

func TestCustomer360ControllerLocatesMessageByAliasParams(t *testing.T) {
	tenantCtx := tenant.WithTenantID(context.Background(), 1)
	database := testutil.NewTestDB(t,
		&model.Customer{}, &model.CustomerSession{}, &model.MessageHub{}, &model.SessionMessage{}, &model.SystemUser{},
	).WithContext(tenantCtx)
	if err := database.Create(&model.SystemUser{
		ID: 1, TenantID: 1, Username: "customer360-locate-admin", Password: "test-password",
		Role: model.SystemUserRoleAdmin, DataScope: model.DataScopeAll, Status: 1,
	}).Error; err != nil {
		t.Fatal(err)
	}
	base := time.Now().Add(-time.Hour).Truncate(time.Second)
	origin := model.MessageHub{
		TenantID: 1, GroupCode: "qq", AccountID: "62001", ConversationID: "thread", MsgID: "origin",
		Direction: "inbound", MsgType: "text", SenderID: "member-a", SenderName: "成员甲",
		Content: "原始消息", SentAt: base,
	}
	if err := database.Create(&origin).Error; err != nil {
		t.Fatal(err)
	}
	target := origin
	target.ID = 0
	target.MsgID, target.Content, target.SentAt = "target", "供应链证据消息", base.Add(time.Minute)
	if err := database.Create(&target).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.Create(&model.Customer{
		TenantID: 1, ID: "locate-customer", UnifiedID: "qq:member-a", Name: "定位客户",
		SourceChannel: "qq", SourceAccountID: origin.AccountID, SourceConversationID: origin.ConversationID,
		SourceMessageID: origin.MsgID, Industry: "广告",
	}).Error; err != nil {
		t.Fatal(err)
	}
	router := setupCustomer360Router(t, database)
	targetURL := fmt.Sprintf(
		"/api/customer/messages?user_id=locate-customer&account_id=%s&session_id=%s&message_id=%s&author_id=%s",
		origin.AccountID, origin.ConversationID, strconv.FormatUint(uint64(target.ID), 10), target.SenderID,
	)
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, targetURL, nil))
	assert.Equal(t, http.StatusOK, recorder.Code)
	var response struct {
		Code int `json:"code"`
		Data struct {
			LocatedMessageID string `json:"located_message_id"`
			MessageHistory   []struct {
				ID       string `json:"id"`
				Content  string `json:"content"`
				IsTarget bool   `json:"is_target"`
				IsOrigin bool   `json:"is_origin"`
			} `json:"message_history"`
		} `json:"data"`
	}
	assert.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &response))
	assert.Equal(t, 0, response.Code)
	assert.Equal(t, fmt.Sprintf("hub:%d", target.ID), response.Data.LocatedMessageID)
	if assert.Len(t, response.Data.MessageHistory, 2) {
		assert.Equal(t, fmt.Sprintf("hub:%d", target.ID), response.Data.MessageHistory[0].ID)
		assert.True(t, response.Data.MessageHistory[0].IsTarget)
		assert.Equal(t, target.Content, response.Data.MessageHistory[0].Content)
		assert.True(t, response.Data.MessageHistory[1].IsOrigin)
	}
	invalidRecorder := httptest.NewRecorder()
	router.ServeHTTP(invalidRecorder, httptest.NewRequest(http.MethodGet, "/api/customer/messages?user_id=locate-customer&locate_origin=maybe", nil))
	assert.Equal(t, http.StatusBadRequest, invalidRecorder.Code)
}
