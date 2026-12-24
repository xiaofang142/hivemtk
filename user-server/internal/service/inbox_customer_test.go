package service

import (
	"context"
	"strings"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/repository"
)

func TestEnsureCustomerFromHub_CreatesBridgeCustomer(t *testing.T) {
	database := testutil.NewTestDB(t, &model.Customer{})
	svc := &InboxService{customerRepo: repository.NewCustomerRepository()}
	ctx := tenant.OnlyTenant(context.Background(), 1)
	msg := &model.MessageHub{
		TenantID:       1,
		GroupCode:      "tiktok",
		AccountID:      "1",
		ConversationID: "conv-1",
		MsgID:          "msg-1",
		Direction:      "inbound",
		SenderID:       "tiktok-user-1",
		SenderName:     "桥接客户",
	}
	svc.ensureCustomerFromHub(ctx, msg)

	var got model.Customer
	if err := database.Where("tik_tok_open_id = ?", "tiktok-user-1").First(&got).Error; err != nil {
		t.Fatalf("未创建 TikTok 客户档案: %v", err)
	}
	if got.Name != "桥接客户" || got.SourceChannel != "tiktok" || got.SourceAccountID != "1" {
		t.Fatalf("客户档案字段不完整: %+v", got)
	}
	if got.FirstTouchAt == nil || got.LastTouchAt == nil {
		t.Fatalf("首触/末触时间未写: %+v", got)
	}
	if got.UnifiedID == "" {
		t.Fatal("UnifiedID 为空")
	}
}

func TestEnsureCustomerFromHub_SkipsNonInboundAndGroups(t *testing.T) {
	database := testutil.NewTestDB(t, &model.Customer{})
	svc := &InboxService{customerRepo: repository.NewCustomerRepository()}
	ctx := tenant.OnlyTenant(context.Background(), 1)

	// 出站与系统事件仍然不建档：它们不是客户发言。
	for _, msg := range []*model.MessageHub{
		{GroupCode: "tiktok", AccountID: "1", Direction: "outbound", SenderID: "u1"},
		{GroupCode: "tiktok", AccountID: "1", Direction: "inbound", SenderID: "u3", Extra: model.JSONMap{"sender_type": "system"}},
	} {
		svc.ensureCustomerFromHub(ctx, msg)
	}
	var n int64
	if err := database.Model(&model.Customer{}).Count(&n).Error; err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Fatalf("非入站/系统事件不应建档，实际 %d 条", n)
	}

	// 群聊发言人是独立客户：群本身不是自然人，发言成员才是。
	groupMsg := &model.MessageHub{TenantID: 1, GroupCode: "tiktok", AccountID: "1", Direction: "inbound",
		SenderID: "u2", SenderName: "群成员甲", IsGroup: true, GroupID: "g-1",
		Extra: model.JSONMap{"group_name": "成都钓鱼交流群"}}
	svc.ensureCustomerFromHub(ctx, groupMsg)
	var got model.Customer
	if err := database.Where("unified_id = ?", "tiktok:u2").First(&got).Error; err != nil {
		t.Fatalf("群聊发言人应建档: %v", err)
	}
	// 群名只作为画像判断的语境写入属性，不作为标签结论。
	if strings.Contains(got.Tags, "成都钓鱼交流群") {
		t.Errorf("群名不应直接写入标签，实际 tags=%s", got.Tags)
	}
	if !strings.Contains(got.CustomAttributes, "成都钓鱼交流群") {
		t.Errorf("群名应写入 custom_attributes 供画像判断，实际 %s", got.CustomAttributes)
	}
}

func TestEnsureCustomerFromHub_WebEmbedUsesVisitorKey(t *testing.T) {
	database := testutil.NewTestDB(t, &model.Customer{})
	svc := &InboxService{customerRepo: repository.NewCustomerRepository()}
	ctx := tenant.OnlyTenant(context.Background(), 1)
	svc.ensureCustomerFromHub(ctx, &model.MessageHub{
		TenantID: 1, GroupCode: "web_embed", AccountID: "channel-1", Direction: "inbound",
		SenderID: "visitor-1", SenderName: "访客", ConversationID: "sess-1",
	})
	var got model.Customer
	if err := database.Where("unified_id = ?", "visitor:channel-1:visitor-1").First(&got).Error; err != nil {
		t.Fatalf("网页访客键未落库: %v", err)
	}
}

func TestInboxRecordOutbound(t *testing.T) {
	database := testutil.NewTestDB(t, &model.InboxConversation{})
	repo := repository.NewInboxConversationRepositoryWithDB(database)
	conv := &model.InboxConversation{
		GroupCode: "web_embed", AccountID: "ch1", CustomerID: "u1", ConversationID: "s1",
		LastMessagePreview: "客户提问", LastMessageFrom: "customer", TotalCount: 1, UnreadCount: 1,
	}
	if err := repo.Create(context.Background(), conv); err != nil {
		t.Fatal(err)
	}
	if err := repo.RecordOutbound(context.Background(), conv.ID, "AI 回复", time.Now(), "ai"); err != nil {
		t.Fatal(err)
	}
	var got model.InboxConversation
	if err := database.First(&got, conv.ID).Error; err != nil {
		t.Fatal(err)
	}
	if got.LastMessagePreview != "AI 回复" || got.LastMessageFrom != "ai" {
		t.Fatalf("出站首行未刷新: %+v", got)
	}
	if got.TotalCount != 2 || got.UnreadCount != 1 {
		t.Fatalf("总数字段错误: total=%d unread=%d", got.TotalCount, got.UnreadCount)
	}
}

func TestHandoffApplyRuleIsIdempotent(t *testing.T) {
	database := testutil.NewTestDB(t, &model.HandoffDecisionRecord{}, &model.CustomerSession{})
	if err := database.Create(&model.CustomerSession{
		TenantID: 1, SessionID: "sess-1", UserID: "u1", OneID: "one-sess-1",
		Status: model.SessionStatusPending,
	}).Error; err != nil {
		t.Fatalf("种会话失败: %v", err)
	}
	svc := NewHandoffChainService()
	svc.repo = repository.NewHandoffChainRepositoryWithDB(database)
	ctx := tenant.OnlyTenant(context.Background(), 1)
	rule := HandoffRule{ID: "escalate_24h", Action: "escalate", Description: "24h 未解决"}
	if err := svc.applyRule(ctx, rule, "sess-1"); err != nil {
		t.Fatalf("首次应用应成功: %v", err)
	}
	if err := svc.applyRule(ctx, rule, "sess-1"); err != errHandoffRuleAlreadyApplied {
		t.Fatalf("第二次应用应返回已应用哨兵，实际 %v", err)
	}
}
