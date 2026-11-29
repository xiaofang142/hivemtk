package service

import (
	"context"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/repository"
)

// D-06 回归：桥接渠道入站必须落 CDP 客户档案（此前只有三条国内渠道建档）。
func TestEnsureCustomerFromHub_CreatesBridgeCustomer(t *testing.T) {
	database := testutil.NewTestDB(t, &model.Customer{})
	svc := &InboxService{customerRepo: repository.NewCustomerRepository()}
	ctx := tenant.OnlyTenant(context.Background(), 1)
	msg := &model.MessageHub{
		TenantID:       1,
		Platform:       "tiktok",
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

// 出站/群聊/系统事件不得凭空造客户。
func TestEnsureCustomerFromHub_SkipsNonInboundAndGroups(t *testing.T) {
	database := testutil.NewTestDB(t, &model.Customer{})
	svc := &InboxService{customerRepo: repository.NewCustomerRepository()}
	ctx := tenant.OnlyTenant(context.Background(), 1)
	cases := []*model.MessageHub{
		{Platform: "tiktok", AccountID: "1", Direction: "outbound", SenderID: "u1"},
		{Platform: "tiktok", AccountID: "1", Direction: "inbound", SenderID: "u2", IsGroup: true},
		{Platform: "tiktok", AccountID: "1", Direction: "inbound", SenderID: "u3", Extra: model.JSONMap{"sender_type": "system"}},
	}
	for _, msg := range cases {
		svc.ensureCustomerFromHub(ctx, msg)
	}
	var n int64
	if err := database.Model(&model.Customer{}).Count(&n).Error; err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Fatalf("非入站/群聊/系统事件不应建档，实际 %d 条", n)
	}
}

// Widget 访客与收件箱使用同一个 visitor: 键，避免 CDP 出现两条。
func TestEnsureCustomerFromHub_WebEmbedUsesVisitorKey(t *testing.T) {
	database := testutil.NewTestDB(t, &model.Customer{})
	svc := &InboxService{customerRepo: repository.NewCustomerRepository()}
	ctx := tenant.OnlyTenant(context.Background(), 1)
	svc.ensureCustomerFromHub(ctx, &model.MessageHub{
		TenantID: 1, Platform: "web_embed", AccountID: "channel-1", Direction: "inbound",
		SenderID: "visitor-1", SenderName: "访客", ConversationID: "sess-1",
	})
	var got model.Customer
	if err := database.Where("unified_id = ?", "visitor:channel-1:visitor-1").First(&got).Error; err != nil {
		t.Fatalf("网页访客键未落库: %v", err)
	}
}

// D-04 回归：出站写回收件箱首行，总数 +1、未读不变、来源标记为 ai。
func TestInboxRecordOutbound(t *testing.T) {
	database := testutil.NewTestDB(t, &model.InboxConversation{})
	repo := repository.NewInboxConversationRepositoryWithDB(database)
	conv := &model.InboxConversation{
		Platform: "web_embed", AccountID: "ch1", CustomerID: "u1", ConversationID: "s1",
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

// D-09 回归：同一会话同一规则重复应用必须幂等，不再刷 duplicate key。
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
	if err := database.WithContext(ctx).Create(&model.CustomerSession{
		SessionID: "sess-1", TenantID: 1, Platform: "web", Status: model.SessionStatusPending,
	}).Error; err != nil {
		t.Fatalf("seed session: %v", err)
	}
	rule := HandoffRule{ID: "escalate_24h", Action: "escalate", Description: "24h 未解决"}
	if err := svc.applyRule(ctx, rule, "sess-1"); err != nil {
		t.Fatalf("首次应用应成功: %v", err)
	}
	if err := svc.applyRule(ctx, rule, "sess-1"); err != errHandoffRuleAlreadyApplied {
		t.Fatalf("第二次应用应返回已应用哨兵，实际 %v", err)
	}
}
