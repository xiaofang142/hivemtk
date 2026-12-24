package controller

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
)

func TestCustomer360Controller_GroupMessagesWithoutSessions(t *testing.T) {
	database := testutil.NewTestDB(t,
		&model.Customer{}, &model.CustomerSession{}, &model.MessageHub{}, &model.SystemUser{},
		&model.CustomerCompanyRelation{}, &model.CustomerTagAssignment{}, &model.CustomerRFM{},
	).WithContext(tenant.WithTenantID(t.Context(), 1))
	if err := database.Create(&model.SystemUser{
		ID: 1, TenantID: 1, Username: "customer360-admin", Password: "test-password",
		Role: model.SystemUserRoleAdmin, DataScope: model.DataScopeAll, Status: 1,
	}).Error; err != nil {
		t.Fatal(err)
	}
	origin := model.MessageHub{
		TenantID: 1, GroupCode: "qq", AccountID: "62001", ConversationID: "thread", IsGroup: true, GroupID: "group",
		SenderID: "member-a", SenderName: "同名成员", Direction: "inbound", MsgID: "origin", MsgType: "text",
		Content: "客户在群里的提问", SentAt: time.Now().Truncate(time.Second),
	}
	other := origin
	other.MsgID, other.SenderID, other.Content = "other", "member-b", "同名群友的发言"
	other.SentAt = origin.SentAt.Add(time.Minute)
	if err := database.Create(&[]model.MessageHub{origin, other}).Error; err != nil {
		t.Fatal(err)
	}
	customer := model.Customer{
		TenantID: 1, ID: "qq-customer", QQOpenID: origin.SenderID, Name: origin.SenderName,
		SourceChannel: origin.GroupCode, SourceAccountID: origin.AccountID,
		SourceConversationID: origin.ConversationID, SourceMessageID: origin.MsgID,
	}
	if err := database.Create(&customer).Error; err != nil {
		t.Fatal(err)
	}
	router := setupCustomer360Router(t, database)
	request := httptest.NewRequest(http.MethodGet, "/api/customer/messages?user_id=qq-customer&limit=50", nil)
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, request)
	var response struct {
		Code int `json:"code"`
		Data struct {
			Total   int `json:"total"`
			History []struct {
				Content    string `json:"content"`
				Platform   string `json:"group_code"`
				SenderType string `json:"sender_type"`
			} `json:"message_history"`
		} `json:"data"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	if recorder.Code != http.StatusOK || response.Code != 0 || response.Data.Total != 1 || len(response.Data.History) != 1 {
		t.Fatalf("无客服会话时应只返回本客户的发言，HTTP %d，响应 %s", recorder.Code, recorder.Body.String())
	}
	message := response.Data.History[0]
	if message.Content != origin.Content || message.Platform != "sagex" || message.SenderType != "customer" {
		t.Fatalf("QQ 客户原始发言的内容、渠道或角色不符，实际 %+v", message)
	}
}
