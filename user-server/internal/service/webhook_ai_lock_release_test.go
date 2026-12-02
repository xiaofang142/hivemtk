package service

import (
	"context"
	"fmt"
	"testing"
	"time"

	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/repository"
)

// 2026-11-29 二轮复核回归：triggerAIForEvent 在调用 TriggerInboundAI 前已设置
// hivemtk:ai_processing:<conv>（2 分钟 TTL）。TriggerInboundAI 的提前 return
// （系统公告/重复/渠道 AI 关闭/绑定门/限流/门控/编排器缺失）不会进入
// runAIGeneration，必须主动释放，否则会话被锁满 TTL，后续消息全部
// ai_processing_locked（生产 QQ 5,556 条 lock skip 的连锁来源）。
func TestTriggerInboundAI_ReleasesProcessingLockOnEarlyReturn(t *testing.T) {
	ing := NewInboxIngressService()
	if ing.cache == nil {
		t.Skip("全局缓存未初始化，跳过锁释放用例")
	}
	svc := NewWebhookService()
	t.Cleanup(func() { svc.Stop(context.Background()) })
	svc.SetIngressSvc(ing)

	ctx := tenant.WithTenantID(context.Background(), 18)
	conv := fmt.Sprintf("lock-early-%d", time.Now().UnixNano())
	key := inboxConversationKey(ctx, InboxAIProcessingKey, conv, repository.MessageHubConversationScope{Platform: "personal_wx", AccountID: "10"})
	if err := ing.cache.Set(ctx, key, "1", time.Minute); err != nil {
		t.Fatalf("seed lock: %v", err)
	}

	// 平台系统公告 → TriggerInboundAI 在系统公告守卫处提前 return。
	svc.TriggerInboundAI(ctx, "personal_wx", "10", conv, "cust", "对方关注或回复你之前，最多只能发1条", "evt-lock-early")

	exists, err := ing.cache.Exists(ctx, key)
	if err != nil {
		t.Fatalf("read lock: %v", err)
	}
	if exists {
		t.Fatal("提前 return 未释放 AI 处理锁：会话将被锁 2 分钟，后续消息全部 ai_processing_locked")
	}
}
