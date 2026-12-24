package service

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"

	"gorm.io/gorm"
)

func customer360MessageFixture(t *testing.T) (*gorm.DB, *Customer360Service, *model.Customer, model.MessageHub) {
	t.Helper()
	database := testutil.NewTestDB(t, &model.MessageHub{}, &model.SessionMessage{})
	previous := tenant.CurrentMode()
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() { tenant.SetMode(previous) })
	fixture, customer, _ := customer360JourneyFixture()
	customer.UnifiedID = "qq:member-a"
	customer.SourceChannel = "qq"
	customer.SourceConversationID = "thread"
	customer.SourceMessageID = "origin"
	service := NewCustomer360Service(nil)
	service.customerRepo = fixture.customerRepo
	service.sessionRepo = fixture.sessionRepo
	service.permission = fixture.permission
	service.companyRepo, service.tagRepo, service.aiTagger = nil, nil, nil
	service.rfmRepo, service.insightRepo = nil, nil
	origin := model.MessageHub{
		TenantID: customer.TenantID, GroupCode: "qq", AccountID: customer.SourceAccountID,
		ConversationID: "thread", MsgID: "origin", MsgType: "text", Direction: "inbound",
		SenderID: "member-a", SenderName: "同名成员", Content: "客户提问", SentAt: time.Now().Truncate(time.Second),
	}
	return database.WithContext(tenant.WithTenantID(context.Background(), customer.TenantID)), service, customer, origin
}

func TestCustomer360GroupHistory_WithoutSessions(t *testing.T) {
	database, service, customer, origin := customer360MessageFixture(t)
	origin.IsGroup, origin.GroupID = true, "group"
	followUp := origin
	followUp.MsgID, followUp.Content = "follow-up", "客户补充"
	followUp.SentAt = origin.SentAt.Add(time.Minute)
	rows := []model.MessageHub{origin, followUp}
	for i := 0; i < 105; i++ {
		other := origin
		other.MsgID, other.SenderID = fmt.Sprintf("other-%d", i), "member-b"
		other.Content, other.SentAt = "他人发言", origin.SentAt.Add(2*time.Minute)
		rows = append(rows, other)
	}
	for _, change := range []func(*model.MessageHub){
		func(row *model.MessageHub) { row.AccountID = "62002" },
		func(row *model.MessageHub) { row.GroupCode = "telegram" },
		func(row *model.MessageHub) { row.ConversationID = "different" },
		func(row *model.MessageHub) { row.GroupID = "different" },
		func(row *model.MessageHub) { row.Direction = "outbound" },
		func(row *model.MessageHub) { row.DeletedAt = gorm.DeletedAt{Time: time.Now(), Valid: true} },
	} {
		other := origin
		other.MsgID = fmt.Sprintf("excluded-%d", len(rows))
		change(&other)
		rows = append(rows, other)
	}
	if err := database.Create(&rows).Error; err != nil {
		t.Fatal(err)
	}
	foreign := origin
	foreign.TenantID, foreign.MsgID = 19, "foreign"
	if err := database.WithContext(tenant.WithTenantID(context.Background(), 19)).Create(&foreign).Error; err != nil {
		t.Fatal(err)
	}
	ctx := database.Statement.Context
	scope := SessionScope{Role: "staff", UserID: 7}
	detail, err := service.GetCustomer360(ctx, customer.ID, scope)
	if err != nil {
		t.Fatal(err)
	}
	history := detail.MessageHistory
	if len(history) != 2 || history[0].Content != "客户补充" || history[1].Content != "客户提问" || history[0].SenderType != "customer" || history[0].GroupCode != normalizeServiceGroupCode("qq") {
		t.Fatalf("无客服会话时应按时间倒序显示该成员的两条发言，实际 %d 条", len(history))
	}
	verifiedScope, err := service.customerPermissions().Resolve(ctx, scope.UserID)
	if err != nil {
		t.Fatal(err)
	}
	verified, err := service.GetCustomer360ByCustomerIDScoped(ctx, verifiedScope, customer.ID)
	if err != nil || len(verified.MessageHistory) != 2 {
		t.Fatalf("已核验 CRM 权限的档案应展示客户的两条群发言，实际 %v，错误 %v", verified, err)
	}
	unscoped, err := service.GetCustomer360ByCustomerID(ctx, customer.ID)
	if err != nil || len(unscoped.MessageHistory) != 0 {
		t.Fatalf("未提供 CRM 权限范围的档案不能带出渠道发言，实际 %v，错误 %v", unscoped, err)
	}
	for _, sourceID := range []string{"", "missing", "foreign", "other-1"} {
		customer.SourceMessageID = sourceID
		detail, err = service.GetCustomer360(ctx, customer.ID, scope)
		if err != nil || len(detail.MessageHistory) != 0 {
			t.Fatalf("来源 %q 无法证明客户身份，不能展示群记录: %v", sourceID, err)
		}
	}
	customer.SourceMessageID = origin.MsgID
	if _, err = service.GetCustomer360(ctx, customer.ID, SessionScope{Role: "staff", UserID: 8}); !errors.Is(err, ErrCRMCustomerForbidden) {
		t.Fatalf("未授权访问应拒绝，实际 %v", err)
	}
}

func TestCustomer360PrivateHistory_MergesSessionReplies(t *testing.T) {
	database, service, customer, origin := customer360MessageFixture(t)
	reply := origin
	reply.Direction, reply.SenderID, reply.ReceiverID = "outbound", "staff", origin.SenderID
	reply.MsgID, reply.SentAt = "reply", origin.SentAt.Add(time.Minute)
	reply.Extra = model.JSONMap{"correlation_id": "echo"}
	directReply := reply
	directReply.MsgID, directReply.Content, directReply.Extra = "direct-reply", "渠道回复", nil
	directReply.SentAt = origin.SentAt.Add(3 * time.Minute)
	otherRecipient := directReply
	otherRecipient.MsgID, otherRecipient.ReceiverID, otherRecipient.Content = "other-reply", "member-b", "他人回复"
	other := origin
	other.MsgID, other.ConversationID = "other", "different"
	if err := database.Create(&[]model.MessageHub{origin, reply, directReply, otherRecipient, other}).Error; err != nil {
		t.Fatal(err)
	}
	service.sessionRepo = &customer360JourneySessions{oneIDSessions: map[string][]*model.CustomerSession{
		customer.UnifiedID: {{SessionID: "support", GroupCode: "qq"}},
	}}
	if err := database.Create(&[]model.SessionMessage{
		{SessionID: "support", SenderType: "agent", Content: reply.Content, CorrelationID: "echo", CreatedAt: reply.SentAt},
		{SessionID: "support", SenderType: "visitor", Content: "客服会话追问", CreatedAt: reply.SentAt.Add(time.Minute)},
	}).Error; err != nil {
		t.Fatal(err)
	}
	detail, err := service.GetCustomer360(database.Statement.Context, customer.ID, SessionScope{UserID: 7})
	if err != nil {
		t.Fatal(err)
	}
	history := detail.MessageHistory
	if len(history) != 4 || history[0].Content != "渠道回复" || history[0].SenderType != "agent" || history[0].GroupCode != normalizeServiceGroupCode("qq") ||
		history[1].Content != "客服会话追问" || history[2].SessionID != "support" || history[2].SenderType != "agent" || history[3].SenderType != "customer" {
		t.Fatalf("期望合并去重后仅含本客户的 4 条双向消息，实际 %d 条", len(history))
	}
	customer.SourceMessageID = "missing"
	detail, err = service.GetCustomer360(database.Statement.Context, customer.ID, SessionScope{UserID: 7})
	if err != nil || len(detail.MessageHistory) != 2 || detail.MessageHistory[0].SessionID != "support" || detail.MessageHistory[1].SessionID != "support" {
		t.Fatalf("来源失效时应保留客服会话的两条消息，实际 %v，错误 %v", detail, err)
	}
}
