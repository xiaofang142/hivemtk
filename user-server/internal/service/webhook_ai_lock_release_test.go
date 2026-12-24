package service

import (
	"context"
	"testing"
	"time"

	"hivemtk-user/internal/cache"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/repository"
)

func TestTriggerInboundAI_ReleasesClaimedProcessingLockOnEarlyReturn(t *testing.T) {
	for _, reason := range []string{"system_notice", "disabled_policy", "missing_orchestrator", "missing_agent"} {
		t.Run(reason, func(t *testing.T) {
			memory := cache.NewMemoryCache()
			t.Cleanup(memory.Close)
			ingress := &InboxIngressService{cache: memory}
			agentID := uint(9)
			service := &WebhookService{ingressSvc: ingress, salesEngine: &SalesEngine{}, messageGate: &AccountMessageGate{
				resolve: func(context.Context, AccountMessageScope) (*model.ChannelAccount, error) {
					return &model.ChannelAccount{ID: 91, TenantID: 18, Status: 1, AutoReplyAgentID: &agentID, PrivateReplyEnabled: reason != "disabled_policy"}, nil
				},
			}}
			if reason == "missing_agent" {
				service.smartOrchestrator = &SmartCSOrchestrator{}
			}
			ctx := tenant.WithTenantID(context.Background(), 18)
			conversationID := t.Name()
			scope := repository.MessageHubConversationScope{GroupCode: "personal_wx", AccountID: "10"}
			key := inboxConversationKey(ctx, InboxAIProcessingKey, conversationID, scope)
			otherKeys := []string{
				inboxConversationKey(tenant.WithTenantID(context.Background(), 19), InboxAIProcessingKey, conversationID, scope),
				inboxConversationKey(ctx, InboxAIProcessingKey, conversationID, repository.MessageHubConversationScope{GroupCode: "telegram", AccountID: "10"}),
				inboxConversationKey(ctx, InboxAIProcessingKey, conversationID, repository.MessageHubConversationScope{GroupCode: "personal_wx", AccountID: "11"}),
			}
			for _, seededKey := range append([]string{key}, otherKeys...) {
				if err := memory.Set(ctx, seededKey, "1", time.Minute); err != nil {
					t.Fatal(err)
				}
			}
			content := "hello"
			if reason == "system_notice" {
				content = "对方关注或回复你之前，最多只能发1条"
			}
			service.TriggerInboundAI(ctx, "personal_wx", "10", conversationID, "customer", content, "", WithAccountNamespace(AccountNamespaceChannel), withProcessingLockClaimed())
			if exists, err := memory.Exists(ctx, key); err != nil || exists {
				t.Fatalf("期望提前返回释放当前处理锁，实际存在 %v，错误 %v", exists, err)
			}
			for _, otherKey := range otherKeys {
				if exists, err := memory.Exists(ctx, otherKey); err != nil || !exists {
					t.Fatalf("期望保留其他租户、渠道、账号的锁，实际存在 %v，错误 %v", exists, err)
				}
			}
		})
	}
}

func TestTriggerInboundAI_ReleasesProcessingLockClaimedThroughIngress(t *testing.T) {
	memory := cache.NewMemoryCache()
	t.Cleanup(memory.Close)
	ing := &InboxIngressService{cache: memory}
	svc := &WebhookService{ingressSvc: ing}

	ctx := tenant.WithTenantID(context.Background(), 18)
	const conversationID = "lock-early"
	scope := repository.MessageHubConversationScope{GroupCode: "personal_wx", AccountID: "10"}
	key := inboxConversationKey(ctx, InboxAIProcessingKey, conversationID, scope)
	ing.SetAITrigger(svc)

	ing.triggerAIForEvent(ctx, &model.MessageEvent{
		EventID:        "evt-lock-early",
		GroupCode:      scope.GroupCode,
		ConversationID: conversationID,
		SenderID:       "cust",
		Content:        "对方关注或回复你之前，最多只能发1条",
		Extra:          map[string]any{"account_id": scope.AccountID},
	})

	exists, err := ing.cache.Exists(ctx, key)
	if err != nil {
		t.Fatalf("read lock: %v", err)
	}
	if exists {
		t.Fatal("提前 return 未释放 AI 处理锁：会话将被锁 2 分钟，后续消息全部 ai_processing_locked")
	}
}

func TestTriggerInboundAI_PreservesUnclaimedProcessingLockOnEarlyReturn(t *testing.T) {
	memory := cache.NewMemoryCache()
	t.Cleanup(memory.Close)
	ing := &InboxIngressService{cache: memory}
	svc := &WebhookService{ingressSvc: ing}
	ctx := tenant.WithTenantID(context.Background(), 18)
	const conversationID = "lock-unclaimed-early"
	scope := repository.MessageHubConversationScope{GroupCode: "personal_wx", AccountID: "10"}
	key := inboxConversationKey(ctx, InboxAIProcessingKey, conversationID, scope)
	if err := memory.Set(ctx, key, "1", time.Minute); err != nil {
		t.Fatalf("seed lock: %v", err)
	}

	svc.TriggerInboundAI(ctx, "personal_wx", "10", conversationID, "cust", "对方关注或回复你之前，最多只能发1条", "evt-lock-unclaimed")

	exists, err := memory.Exists(ctx, key)
	if err != nil {
		t.Fatalf("read lock: %v", err)
	}
	if !exists {
		t.Fatal("direct trigger without lock claim must preserve the existing processing lock")
	}
}

func TestSendOutbound_ReleasesAccountScopedProcessingLock(t *testing.T) {
	memory := cache.NewMemoryCache()
	t.Cleanup(memory.Close)
	ing := &InboxIngressService{cache: memory}
	webhook := &WebhookService{
		ingressSvc:             ing,
		outboundLifecycleStore: newLifecycleStoreStub(),
		senders: map[WebhookChannel]channelSender{
			ChannelCustom: &stubOutcomeSender{},
		},
	}
	ctx := tenant.WithTenantID(context.Background(), 501)
	const conversationID = "conversation-scoped-outbound"
	scope := repository.MessageHubConversationScope{GroupCode: string(ChannelCustom), AccountID: "account-scoped-test"}
	scopedKey := inboxConversationKey(ctx, InboxAIProcessingKey, conversationID, scope)
	legacyKey := inboxConversationKey(ctx, InboxAIProcessingKey, conversationID)
	for _, key := range []string{scopedKey, legacyKey} {
		if err := memory.Set(ctx, key, "1", time.Minute); err != nil {
			t.Fatalf("seed processing lock %q: %v", key, err)
		}
	}

	webhook.sendOutbound(DelayedReplayToContext(ctx), ChannelCustom, scope.AccountID,
		&ParsedPayload{EventID: "event-scoped-outbound", Sender: "customer", Content: "hello", ChatID: conversationID},
		"reply", nil, nil)

	scopedExists, err := memory.Exists(ctx, scopedKey)
	if err != nil {
		t.Fatalf("read scoped lock: %v", err)
	}
	legacyExists, err := memory.Exists(ctx, legacyKey)
	if err != nil {
		t.Fatalf("read legacy lock: %v", err)
	}
	if scopedExists || !legacyExists {
		t.Fatalf("outbound release must remove only the account-scoped lock: scoped=%v legacy=%v", scopedExists, legacyExists)
	}
}
