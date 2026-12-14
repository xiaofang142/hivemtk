package service

import (
	"context"
	"fmt"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
)

func TestNewWebhookService_ExpiresStaleDelayedOnBoot(t *testing.T) {
	database := delayedReplayTestDB(t)
	ctx := tenant.OnlyTenant(context.Background(), tenant.DefaultTenantID)
	suffix := fmt.Sprintf("%d", time.Now().UnixNano())
	original, fresh := seedPendingAIReplay(t, database, ctx, "conv-ttl-fresh-"+suffix, "正常到期的合成回复", model.DelayedKindQuietHours, time.Now().Add(-time.Minute))
	seedReplayAISession(t, database, ctx, fresh)
	installDelayedBridgeAuthorization(t, fresh)
	stale := &DelayedOutboundReply{
		TenantID:       fresh.TenantID,
		Platform:       string(ChannelDouyin),
		AccountID:      fresh.AccountID,
		ConversationID: "conv-ttl-stale-" + suffix,
		SenderID:       "sender-ttl-" + suffix,
		Content:        "超期 25h 的旧回复，不应补投 " + suffix,
		SendAt:         time.Now().Add(-25 * time.Hour),
		Status:         "pending",
	}
	if err := database.WithContext(ctx).Create(stale).Error; err != nil {
		t.Fatalf("预置过期记录失败: %v", err)
	}

	svc := NewWebhookService()
	defer svc.Stop(ctx)

	got := readDelayed(t, database, stale.ID)
	if got.Status != "expired" || got.SentAt != nil || got.ClaimToken != "" || got.Attempts != 0 {
		t.Errorf("超 TTL 记录 status = %q, want expired ⇒ dispatch 未先判期", got.Status)
	}
	if cnt := len(hubOutbound(t, database, stale.ConversationID)); cnt != 0 {
		t.Errorf("stale 记录产生了 %d 条出站 ⇒ 判期未先于重放", cnt)
	}

	freshAfter := readDelayed(t, database, fresh.ID)
	if freshAfter.Status != model.DelayedStatusSent || freshAfter.SentAt == nil || freshAfter.LeaseUntil != nil {
		t.Fatalf("未超期到期记录应正常交接，状态 %q，原因 %q", freshAfter.Status, freshAfter.LastError)
	}
	assertDelayedBridgeClaim(t, database, ctx, original, true)
}
