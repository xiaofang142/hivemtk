package repository

import (
	"context"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/testutil"
)

// TestFindDuplicateBridgeOutboundIncludesRecentSendFailed 守卫 2026-12-06 线上重复回复缺陷：
// 同一会话的失败回复在重试窗口内被反复重新生成落库（同一秒出现 6 条同内容行）。
// 原去重白名单只有 pending/delivered/sent，send_failed 不在其中，导致失败回复不参与去重。
func TestFindDuplicateBridgeOutboundIncludesRecentSendFailed(t *testing.T) {
	db := testutil.NewTestDB(t, &model.MessageHub{})
	repo := NewDelayedOutboundRepository(db)
	ctx := context.Background()
	now := time.Now()

	failed := &model.MessageHub{
		TenantID: 1, GroupCode: "douyin", AccountID: "12", ConversationID: "conv-dup",
		MsgID: "mh:dup1", Direction: "outbound", MsgType: "text",
		Content: "抱歉，AI 服务暂时不可用，请稍后再试或联系人工客服。",
		Status:  "send_failed", SentAt: now, CreatedAt: now,
	}
	if err := db.WithContext(ctx).Create(failed).Error; err != nil {
		t.Fatalf("create failed row: %v", err)
	}

	got, err := repo.FindDuplicateBridgeOutbound(ctx, 1, "douyin", "12", "conv-dup",
		failed.Content, 0)
	if err != nil {
		t.Fatalf("find duplicate: %v", err)
	}
	if got == nil {
		t.Fatal("窗口内的 send_failed 同内容行应被判为重复，否则失败回复会被反复重新生成")
	}

	stale := &model.MessageHub{
		TenantID: 1, GroupCode: "douyin", AccountID: "12", ConversationID: "conv-stale",
		MsgID: "mh:dup2", Direction: "outbound", MsgType: "text",
		Content: "同一句真实需求出现过，但窗口早已过去", Status: "send_failed",
		SentAt: now, CreatedAt: now.Add(-DuplicateBridgeOutboundFailureWindow - time.Minute),
	}
	if err := db.WithContext(ctx).Create(stale).Error; err != nil {
		t.Fatalf("create stale row: %v", err)
	}
	got, err = repo.FindDuplicateBridgeOutbound(ctx, 1, "douyin", "12", "conv-stale",
		stale.Content, 0)
	if err != nil {
		t.Fatalf("find stale duplicate: %v", err)
	}
	if got != nil {
		t.Fatal("窗口外的 send_failed 不应永久封死同内容，真实再次需求必须能重新发送")
	}
}
