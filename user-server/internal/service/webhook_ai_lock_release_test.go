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

func TestTriggerInboundAI_ReleasesProcessingLockOnEarlyReturn(t *testing.T) {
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
			scope := repository.MessageHubConversationScope{Platform: "personal_wx", AccountID: "10"}
			key := inboxConversationKey(ctx, InboxAIProcessingKey, conversationID, scope)
			otherKeys := []string{
				inboxConversationKey(tenant.WithTenantID(context.Background(), 19), InboxAIProcessingKey, conversationID, scope),
				inboxConversationKey(ctx, InboxAIProcessingKey, conversationID, repository.MessageHubConversationScope{Platform: "qq", AccountID: "10"}),
				inboxConversationKey(ctx, InboxAIProcessingKey, conversationID, repository.MessageHubConversationScope{Platform: "personal_wx", AccountID: "11"}),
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
			service.TriggerInboundAI(ctx, "personal_wx", "10", conversationID, "customer", content, "", WithAccountNamespace(AccountNamespaceChannel))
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
