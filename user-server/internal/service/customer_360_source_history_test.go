package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/repository"
)

func TestXCRM17MessageHistoryOldOriginAndQuotedMember(t *testing.T) {
	database, service, customer, origin := customer360MessageFixture(t)
	origin.IsGroup, origin.GroupID, origin.ReplyToEventID = true, "group-1", "quoted"
	quoted := origin
	quoted.MsgID, quoted.SenderID, quoted.Content, quoted.ReplyToEventID = "quoted", "member-b", "他人的消息", ""
	older := origin
	older.MsgID, older.Content, older.SentAt = "older", "此前的消息", origin.SentAt.Add(-time.Hour)
	rows := []model.MessageHub{origin, quoted, older}
	for index := 0; index < 115; index++ {
		message := origin
		message.MsgID, message.Content = fmt.Sprintf("later-%d", index), "同秒重复正文"
		message.SentAt, message.ReplyToEventID = origin.SentAt.Add(time.Hour), ""
		rows = append(rows, message)
	}
	if err := database.Create(&rows).Error; err != nil {
		t.Fatal(err)
	}
	ctx := database.Statement.Context
	scope := SessionScope{Role: "staff", UserID: 7}
	query := CustomerMessageQuery{Limit: 20}
	seen := map[string]bool{}
	for pageNumber := 0; pageNumber < 6; pageNumber++ {
		page, err := service.GetCustomerMessages(ctx, customer.ID, scope, query)
		if err != nil || page.Total != 117 || len(page.Sources) != 1 || !page.Sources[0].Verified {
			t.Fatalf("第 %d 页应只包含目标成员的 117 条消息，实际 %+v，错误 %v", pageNumber, page, err)
		}
		for _, item := range page.MessageHistory {
			if seen[item.MessageID] || item.SenderID != origin.SenderID || item.GroupID != origin.GroupID {
				t.Fatalf("跨页重复或混入其他成员 %+v", item)
			}
			seen[item.MessageID] = true
		}
		query.Cursor, query.SourceKey = page.NextCursor, page.SourceKey
	}
	if query.Cursor != "" || len(seen) != 117 || !seen["origin"] || !seen["older"] {
		t.Fatalf("应翻完所有消息，实际 %d 条，尾页游标 %q", len(seen), query.Cursor)
	}
	query.LocateOrigin, query.Limit = true, 1
	page, err := service.GetCustomerMessages(ctx, customer.ID, scope, query)
	if err != nil || len(page.MessageHistory) != 1 || page.NextCursor == "" {
		t.Fatalf("定位旧原文失败 %+v，错误 %v", page, err)
	}
	item := page.MessageHistory[0]
	if !item.IsOrigin || item.Content != origin.Content || item.QuoteAuthorID != quoted.SenderID || item.QuoteAuthorName != quoted.SenderName {
		t.Fatalf("应区分本人、同名引用作者和原文，实际 %+v", item)
	}
	query.Cursor, query.LocateOrigin = page.NextCursor, false
	page, err = service.GetCustomerMessages(ctx, customer.ID, scope, query)
	if err != nil || len(page.MessageHistory) != 1 || page.MessageHistory[0].MessageID != "older" || page.NextCursor != "" {
		t.Fatalf("原文后应能继续翻到更早消息 %+v，错误 %v", page, err)
	}
}

func TestXCRM01MessageOriginsRespectMergedAccountPermissions(t *testing.T) {
	database, service, customer, origin := customer360MessageFixture(t)
	other := *customer
	other.ID, other.SourceAccountID, other.UnifiedID = "other-record", "62002", "qq:member-b"
	otherMessage := origin
	otherMessage.AccountID, otherMessage.SenderID, otherMessage.Content = other.SourceAccountID, "member-b", "另一个账号的消息"
	other.FirstTouchAt, other.LastTouchAt = &otherMessage.SentAt, &otherMessage.SentAt
	if err := database.Create(&[]model.MessageHub{origin, otherMessage}).Error; err != nil {
		t.Fatal(err)
	}
	encoded, err := json.Marshal([]model.Customer{*customer, other})
	if err != nil {
		t.Fatal(err)
	}
	customer.CRMOrigins = string(encoded)
	ctx := database.Statement.Context
	scope := SessionScope{Role: "staff", UserID: 7}
	permissions := service.permission.(*customer360JourneyPermissions)
	permissions.scope = CustomerDataScope{UserID: 7, AllAccounts: true}
	page, err := service.GetCustomerMessages(ctx, customer.ID, scope, CustomerMessageQuery{SourceAccountID: other.SourceAccountID})
	if err != nil || len(page.Sources) != 2 || len(page.MessageHistory) != 1 || page.MessageHistory[0].Content != otherMessage.Content {
		t.Fatalf("换账号后应只展示该身份的会话 %+v，错误 %v", page, err)
	}
	hiddenKey := page.SourceKey
	permissions.scope = CustomerDataScope{UserID: 7, RestrictedAccounts: true, AccountIDs: []string{customer.SourceAccountID}}
	page, err = service.GetCustomerMessages(ctx, customer.ID, scope, CustomerMessageQuery{})
	if err != nil || len(page.Sources) != 1 || page.Sources[0].UnifiedID != customer.UnifiedID || len(page.MessageHistory) != 1 || page.MessageHistory[0].Content != origin.Content {
		t.Fatalf("撤权后不得出现隐藏来源和历史 %+v，错误 %v", page, err)
	}
	if _, err := service.GetCustomerMessages(ctx, customer.ID, scope, CustomerMessageQuery{SourceKey: hiddenKey}); !errors.Is(err, ErrCRMCustomerForbidden) {
		t.Fatalf("旧来源键不能越权，实际 %v", err)
	}
	permissions.scope.AccountIDs = []string{other.SourceAccountID}
	page, err = service.GetCustomerMessages(ctx, customer.ID, scope, CustomerMessageQuery{})
	if err != nil || len(page.Sources) != 1 || page.Sources[0].FirstTouchAt == "" || page.Sources[0].LastTouchAt == "" || page.SourceKey != hiddenKey {
		t.Fatalf("只有副档权限时应看到该来源的真实触达时间 %+v，错误 %v", page, err)
	}
}

func TestXCRM17MessageMergedSessionEchoAndActorIsolation(t *testing.T) {
	database, service, customer, origin := customer360MessageFixture(t)
	ctx := database.Statement.Context
	other := *customer
	other.ID, other.SourceAccountID, other.UnifiedID = "secondary", "62002", "qq:member-b"
	if err := repository.SaveCRMOrigins(ctx, customer, &other); err != nil {
		t.Fatal(err)
	}
	secondary := origin
	secondary.AccountID, secondary.SenderID = other.SourceAccountID, "member-b"
	secondary.Extra = model.JSONMap{"correlation_id": "inbound-copy"}
	reply := secondary
	reply.Direction, reply.MsgID, reply.SenderID, reply.ReceiverID = "outbound", "reply", "staff", secondary.SenderID
	reply.Extra = model.JSONMap{"llm_correlation_id": "outbound-copy"}
	reply.SentAt = secondary.SentAt.Add(time.Minute)
	if err := database.Create(&[]model.MessageHub{origin, secondary, reply}).Error; err != nil {
		t.Fatal(err)
	}
	service.sessionRepo = &customer360JourneySessions{oneIDSessions: map[string][]*model.CustomerSession{
		customer.UnifiedID: {
			{TenantID: customer.TenantID, SessionID: "moved", GroupCode: "qq", AccountID: other.SourceAccountID, UserID: secondary.SenderID, OneID: customer.UnifiedID},
			{TenantID: customer.TenantID, SessionID: "unrelated", GroupCode: "qq", AccountID: other.SourceAccountID, UserID: "member-c", OneID: customer.UnifiedID},
			{TenantID: customer.TenantID, SessionID: "unknown", GroupCode: "qq", AccountID: other.SourceAccountID, OneID: customer.UnifiedID},
			{TenantID: customer.TenantID, SessionID: "primary", GroupCode: "qq", AccountID: customer.SourceAccountID, UserID: secondary.SenderID, OneID: customer.UnifiedID},
		},
	}}
	if err := database.Create(&[]model.SessionMessage{
		{SessionID: "moved", SenderType: "agent", Content: reply.Content, CorrelationID: "outbound-copy", CreatedAt: reply.SentAt.Add(time.Second)},
		{SessionID: "moved", SenderType: "visitor", Content: secondary.Content, SenderID: secondary.SenderID, CorrelationID: "inbound-copy", CreatedAt: secondary.SentAt.Add(-time.Hour)},
		{SessionID: "moved", SenderType: "visitor", Content: "客服独有", CreatedAt: secondary.SentAt.Add(-time.Minute)},
		{SessionID: "moved", SenderType: "visitor", SenderID: "member-c", Content: "不同人"},
		{SessionID: "moved", SenderType: "agent", IsInternal: true, Content: "内部备注"},
		{SessionID: "primary", SenderType: "agent", Content: "不同账号"},
		{SessionID: "unrelated", SenderType: "agent", Content: "另一个客户"},
		{SessionID: "unknown", SenderType: "agent", Content: "身份不明"},
	}).Error; err != nil {
		t.Fatal(err)
	}
	scope := CustomerDataScope{UserID: 7, AllAccounts: true}
	query := CustomerMessageQuery{SourceAccountID: other.SourceAccountID, Limit: 1}
	page, err := service.GetCustomerCommunications(ctx, customer.ID, scope, query)
	if err != nil || page.Total != 3 || len(page.MessageHistory) != 1 || page.NextCursor == "" {
		t.Fatalf("合并后同账号同人的私聊去重共 3 条，实际 %+v，错误 %v", page, err)
	}
	if item := page.MessageHistory[0]; item.Direction != "outbound" || item.SessionID != "moved" || item.MessageID != reply.MsgID {
		t.Fatalf("首条应保留渠道与客服双端标识 %+v", item)
	}
	if _, err := service.GetCustomerCommunications(ctx, customer.ID, scope, CustomerMessageQuery{Cursor: page.NextCursor}); !errors.Is(err, ErrCustomerMessageQuery) {
		t.Fatalf("不能在主档使用副档游标，实际 %v", err)
	}
	query.Cursor = page.NextCursor
	page, err = service.GetCustomerCommunications(ctx, customer.ID, scope, query)
	if err != nil || len(page.MessageHistory) != 1 || !page.MessageHistory[0].IsOrigin || page.MessageHistory[0].SessionID != "moved" {
		t.Fatalf("跨页去重不能丢失原文 %+v，错误 %v", page, err)
	}
	query.Cursor = page.NextCursor
	page, err = service.GetCustomerCommunications(ctx, customer.ID, scope, query)
	if err != nil || len(page.MessageHistory) != 1 || page.MessageHistory[0].Content != "客服独有" || page.NextCursor != "" {
		t.Fatalf("定位前的客服消息应保留且不串人 %+v，错误 %v", page, err)
	}
}

func TestXCRM01MessageGroupNameAloneCannotProveIdentity(t *testing.T) {
	database, service, customer, origin := customer360MessageFixture(t)
	origin.IsGroup, origin.GroupID, origin.SenderID = true, "group-1", origin.SenderName
	customer.UnifiedID = leadMiningUnifiedIDFor(origin.GroupCode, origin.AccountID, origin.SenderID)
	if err := database.Create(&origin).Error; err != nil {
		t.Fatal(err)
	}
	scope := SessionScope{Role: "staff", UserID: 7}
	ctx := database.Statement.Context
	page, err := service.GetCustomerMessages(ctx, customer.ID, scope, CustomerMessageQuery{})
	if err != nil || len(page.Sources) != 1 || page.Sources[0].Verified || page.Total != 0 {
		t.Fatalf("仅有群昵称的来源应待复核 %+v，错误 %v", page, err)
	}
	if _, err = service.GetCustomerMessages(ctx, customer.ID, scope, CustomerMessageQuery{LocateOrigin: true}); !errors.Is(err, ErrCustomerMessageQuery) {
		t.Fatalf("不应允许弱身份定位，实际 %v", err)
	}
}

func TestXCRM17MessageQuoteOnlyUsesTheSameConversationAndInstallation(t *testing.T) {
	database, service, customer, origin := customer360MessageFixture(t)
	sequence := int64(51)
	origin.IsGroup, origin.GroupID, origin.InstallationID, origin.ReplyToSeq = true, "group", "device", &sequence
	quoted := origin
	quoted.MsgID, quoted.SenderID, quoted.ClientSeq, quoted.ReplyToSeq = "quoted", "member-b", &sequence, nil
	foreign := quoted
	foreign.MsgID, foreign.SenderID, foreign.InstallationID = "foreign", "member-c", "other-device"
	wrongAccount := quoted
	wrongAccount.AccountID, wrongAccount.SenderID, wrongAccount.MsgID = "62002", "member-d", "outside"
	missing := origin
	missing.MsgID, missing.ReplyToSeq, missing.ReplyToEventID = "missing", nil, wrongAccount.MsgID
	missing.Extra = model.JSONMap{"quote_author_id": "unverified", "quote_author_name": "不能推断"}
	if err := database.Create(&[]model.MessageHub{origin, quoted, foreign, wrongAccount, missing}).Error; err != nil {
		t.Fatal(err)
	}
	page, err := service.GetCustomerMessages(database.Statement.Context, customer.ID, SessionScope{UserID: 7}, CustomerMessageQuery{})
	if err != nil || page.Total != 2 || len(page.MessageHistory) != 2 {
		t.Fatalf("只展示该成员的两条发言 %+v，错误 %v", page, err)
	}
	if item := page.MessageHistory[0]; item.MessageID != missing.MsgID || item.QuoteAuthorID != "" || item.QuoteAuthorName != "" {
		t.Fatalf("无权核实引用时不能显示猜测的作者 %+v", item)
	}
	if item := page.MessageHistory[1]; item.QuoteAuthorID != quoted.SenderID || item.QuoteAuthorName != quoted.SenderName {
		t.Fatalf("序号仅在同一安装实例内匹配 %+v", item)
	}
}

type customerMessageLegacySessions struct {
	*customer360JourneySessions
	sessions []*model.CustomerSession
}

func (r *customerMessageLegacySessions) GetByUserID(context.Context, string) ([]*model.CustomerSession, error) {
	return r.sessions, nil
}

func TestXCRM17MessageLegacySupportCursorAndAssignment(t *testing.T) {
	database, service, _, _ := customer360MessageFixture(t)
	service.sessionRepo = &customerMessageLegacySessions{sessions: []*model.CustomerSession{
		{SessionID: "mine", AgentID: 7}, {SessionID: "not-mine", AgentID: 8},
	}}
	messages := []model.SessionMessage{{SessionID: "not-mine", SenderType: "agent", Content: "其他客服"}}
	for index := 0; index < 202; index++ {
		messages = append(messages, model.SessionMessage{SessionID: "mine", SenderType: "visitor", Content: fmt.Sprint(index)})
	}
	if err := database.Create(&messages).Error; err != nil {
		t.Fatal(err)
	}
	ctx := database.Statement.Context
	scope := SessionScope{Role: "staff", UserID: 7}
	page, err := service.GetCustomerMessages(ctx, "legacy", scope, CustomerMessageQuery{Limit: 500})
	if err != nil || page.Total != 202 || len(page.MessageHistory) != 200 || page.MessageHistory[0].Content != "201" || page.NextCursor == "" {
		t.Fatalf("旧入口应返回当前客服最新 200 条，实际 %+v，错误 %v", page, err)
	}
	page, err = service.GetCustomerMessages(ctx, "legacy", scope, CustomerMessageQuery{Cursor: page.NextCursor})
	if err != nil || len(page.MessageHistory) != 2 || page.MessageHistory[1].Content != "0" || page.NextCursor != "" {
		t.Fatalf("历史尾页不应截断或重复 %+v，错误 %v", page, err)
	}
}
