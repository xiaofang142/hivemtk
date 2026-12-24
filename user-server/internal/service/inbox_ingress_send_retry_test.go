package service

import (
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/testutil"
)

func TestRecheck_PendingSendRetrySuppressesRegeneration(t *testing.T) {
	f := newReplyIngressFixtureWithDB(t, testutil.NewTestDB, "telegram", "5")
	now := time.Now()
	inbound := f.inbound("in-retry", "conv-retry-lane", "帮我查下订单", now.Add(-2*time.Minute))
	f.registerInbound(t, inbound)
	rec := &model.DelayedOutboundReply{
		GroupCode: f.scope.GroupCode, AccountID: f.scope.AccountID, ConversationID: inbound.ConversationID,
		SenderID: inbound.SenderID, Content: "已生成但没投出去的回复",
		SendAt: now.Add(60 * time.Second), Status: model.DelayedStatusPending,
		Kind: model.DelayedKindSendRetry,
	}
	if err := f.database.WithContext(f.ctx).Create(rec).Error; err != nil {
		t.Fatalf("创建待重投回复失败，错误 %v", err)
	}

	tr := f.trigger
	f.svc.RecheckUnrepliedAndTrigger(f.ctx, inbound.ConversationID, "")
	if tr.called != 0 {
		t.Fatalf("重试队列里已有这条回复，recheck 不得再触发一次 AI，实际调用 %d 次", tr.called)
	}
	f.requirePendingReceipt(t, inbound)

	updated := f.database.WithContext(f.ctx).Model(rec).Update("status", model.DelayedStatusSuperseded)
	if updated.Error != nil || updated.RowsAffected != 1 {
		t.Fatalf("应终结一条重投记录，实际 %d 条，错误 %v", updated.RowsAffected, updated.Error)
	}
	f.svc.RecheckUnrepliedAndTrigger(f.ctx, inbound.ConversationID, "")
	if tr.called != 1 {
		t.Fatalf("重试队列已终结时应恢复补触发，实际调用 %d 次", tr.called)
	}
	f.requireClaim(t, inbound.EventID)
}
