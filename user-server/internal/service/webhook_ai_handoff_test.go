package service

import (
	"context"
	"fmt"
	"testing"
	"time"

	"hivemtk-user/internal/cache"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/repository"
)

func TestTriggerInboundAI_HandsLockToOrderedGenerationWithoutRequestCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(tenant.WithTenantID(context.Background(), 18))
	t.Cleanup(cancel)
	memory := cache.NewMemoryCache()
	t.Cleanup(memory.Close)
	conversationID := t.Name()
	queueKey := fmt.Sprintf("18|qq|41|%s", conversationID)
	queue := make(chan aiOrderJob, 1)
	dispatcher := globalAIOrderDispatcher
	dispatcher.mu.Lock()
	dispatcher.queues[queueKey] = queue
	dispatcher.mu.Unlock()
	t.Cleanup(func() {
		dispatcher.mu.Lock()
		delete(dispatcher.queues, queueKey)
		dispatcher.mu.Unlock()
	})
	agentID := uint(9)
	policyChecks := 0
	service := &WebhookService{
		ingressSvc: &InboxIngressService{cache: memory}, salesEngine: &SalesEngine{}, smartOrchestrator: &SmartCSOrchestrator{},
		agentBindingSvc: &ChannelAgentBindingService{agentSvc: &AIAgentService{cache: map[agentCacheKey]*agentCacheEntry{
			{tenantID: 18, agentID: 9}: {ctx: &AgentContext{AgentID: 9}, expiresAt: time.Now().Add(time.Minute)},
		}}},
		messageGate: &AccountMessageGate{resolve: func(generationContext context.Context, scope AccountMessageScope) (*model.ChannelAccount, error) {
			policyChecks++
			if generationContext.Err() != nil || scope.Namespace != AccountNamespaceChannel {
				t.Errorf("期望生成保留 namespace 并脱离请求取消，实际 scope %+v，错误 %v", scope, generationContext.Err())
			}
			return &model.ChannelAccount{ID: 91, TenantID: 18, Status: 1, AutoReplyAgentID: &agentID, PrivateReplyEnabled: policyChecks <= 1}, nil
		}},
	}
	lockKey := inboxConversationKey(ctx, InboxAIProcessingKey, conversationID, repository.MessageHubConversationScope{Platform: "qq", AccountID: "41"})
	if err := memory.Set(ctx, lockKey, "1", time.Minute); err != nil {
		t.Fatal(err)
	}
	service.TriggerInboundAI(ctx, "qq", "41", conversationID, "customer", "hello", "", WithAccountNamespace(AccountNamespaceChannel), WithNaturalOrder(2, conversationID, "previous", 1))
	if policyChecks != 1 || len(queue) != 1 {
		t.Fatalf("期望入口校验一次后进入顺序队列，实际校验 %d 次、排队 %d 项", policyChecks, len(queue))
	}
	if exists, err := memory.Exists(ctx, lockKey); err != nil || !exists {
		t.Fatalf("期望交接后保留锁至生成完成，实际存在 %v，错误 %v", exists, err)
	}
	cancel()
	job := <-queue
	if job.seq != 2 {
		t.Fatalf("期望冻结序号 2 进入队列，实际 %d", job.seq)
	}
	job.run()
	if policyChecks != 2 {
		t.Fatalf("期望排队后重验并拒绝已关闭策略，实际校验 %d 次", policyChecks)
	}
	if exists, err := memory.Exists(context.Background(), lockKey); err != nil || exists {
		t.Fatalf("期望生成退出释放交接锁，实际存在 %v，错误 %v", exists, err)
	}
}

func TestRunAIGeneration_RejectsChangedCanonicalAgentBeforeInference(t *testing.T) {
	for _, changeAt := range []int{1, 2} {
		t.Run(fmt.Sprintf("policy_check_%d", changeAt), func(t *testing.T) {
			ctx := tenant.WithTenantID(context.Background(), 18)
			checks := 0
			service := &WebhookService{
				replySem: make(chan struct{}, 1),
				agentBindingSvc: &ChannelAgentBindingService{agentSvc: &AIAgentService{cache: map[agentCacheKey]*agentCacheEntry{
					{tenantID: 18, agentID: 9}:  {ctx: &AgentContext{AgentID: 9}, expiresAt: time.Now().Add(time.Minute)},
					{tenantID: 18, agentID: 10}: {ctx: &AgentContext{AgentID: 10}, expiresAt: time.Now().Add(time.Minute)},
				}}},
				messageGate: &AccountMessageGate{resolve: func(_ context.Context, scope AccountMessageScope) (*model.ChannelAccount, error) {
					checks++
					agentID := uint(9)
					if checks >= changeAt {
						agentID = 10
					}
					return &model.ChannelAccount{ID: 91, TenantID: 18, Status: 1, AutoReplyAgentID: &agentID, PrivateReplyEnabled: true}, nil
				}},
			}
			payload := &ParsedPayload{Content: "hello"}
			hub := &model.MessageHub{Platform: "qq", AccountID: "41", Extra: model.JSONMap{"account_namespace": AccountNamespaceChannel}}
			service.runAIGeneration(ctx, ChannelQQ, "41", payload, hub, nil, &AgentContext{AgentID: 9})
			if checks != changeAt || len(service.replySem) != 0 {
				t.Fatalf("期望第 %d 次重验拒绝变更且释放信号量，实际校验 %d 次，信号量 %d", changeAt, checks, len(service.replySem))
			}
		})
	}
}
