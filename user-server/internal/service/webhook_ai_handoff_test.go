package service

import (
	"context"
	"fmt"
	"testing"
	"time"

	"hivemtk-user/internal/cache"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil/inboundfixture"
	"hivemtk-user/internal/repository"
)

func TestTriggerInboundAI_HandsLockToOrderedGenerationWithoutRequestCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(customEditionContext(tenant.WithTenantID(context.Background(), 18)))
	t.Cleanup(cancel)
	database := inboundfixture.NewTestDB(t, &model.AIAgent{}, &model.ChannelRouteRule{}, &model.ReplyMessageScope{}, &model.ReplyMessageReceipt{}, &model.ReplyMessageBatch{})
	channel := model.Channel{TenantID: 18, Code: "qq", Name: "顺序交接测试", Enabled: true}
	if err := database.WithContext(ctx).Create(&channel).Error; err != nil {
		t.Fatal(err)
	}
	agentID := uint(9)
	agent := model.AIAgent{ID: agentID, TenantID: 18, AgentCode: "ordered-handoff", Name: "交接测试", Persona: "处理咨询", Status: 1}
	if err := database.WithContext(ctx).Create(&agent).Error; err != nil {
		t.Fatal(err)
	}
	account := model.ChannelAccount{ID: 41, TenantID: 18, GroupCode: "qq", Name: "交接账号", IdentifyCode: "cid_ordered_handoff", DataScope: "{}", Status: 1,
		AutoReplyAgentID: &agentID, PrivateReplyEnabled: true, PrivateReplyMessageThreshold: 1}
	if err := database.WithContext(ctx).Create(&account).Error; err != nil {
		t.Fatal(err)
	}
	policy := model.AgentQualityPolicy{TenantID: 18, GroupCode: "qq", AccountID: account.ID, AgentID: agentID, Module: "reply", Mode: "enforce", Version: 1, IsCurrent: true}
	if err := database.WithContext(ctx).Create(&policy).Error; err != nil {
		t.Fatal(err)
	}
	memory := cache.NewMemoryCache()
	t.Cleanup(memory.Close)
	conversationID := t.Name()
	queueKey := fmt.Sprintf("18|%s|41|%s", normalizeServiceGroupCode("qq"), conversationID)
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
	policyChecks := 0
	gate := NewAccountMessageGate()
	ingress := NewInboxIngressService()
	ingress.cache = memory
	fixture := &replyIngressFixture{ctx: ctx, database: database, svc: ingress, scope: inboxScopeForChannelAccount("qq", "41")}
	source := fixture.inbound("ordered-source", conversationID, "hello", time.Now())
	source.Extra["account_namespace"] = AccountNamespaceChannel
	source.ClientSeq, source.ConversationKey, source.ReplyToEventID, source.ReplyToSeq = 2, conversationID, "previous", 1
	fixture.registerInbound(t, source)
	fixture.requirePendingReceipt(t, source)
	service := &WebhookService{
		ingressSvc: ingress, salesEngine: &SalesEngine{}, smartOrchestrator: &SmartCSOrchestrator{},
		replyAuthorization: NewReplyAuthorizationServiceDefault(), messageHubRepo: repository.NewMessageHubRepositoryWithDB(database),
		agentBindingSvc: &ChannelAgentBindingService{agentSvc: &AIAgentService{cache: map[agentCacheKey]*agentCacheEntry{
			{tenantID: 18, agentID: 9}: {ctx: &AgentContext{AgentID: 9}, expiresAt: time.Now().Add(time.Minute)},
		}}},
		messageGate: &AccountMessageGate{resolve: func(generationContext context.Context, scope AccountMessageScope) (*model.ChannelAccount, error) {
			policyChecks++
			if generationContext.Err() != nil || scope.Namespace != AccountNamespaceChannel {
				t.Errorf("期望生成保留 namespace 并脱离请求取消，实际 scope %+v，错误 %v", scope, generationContext.Err())
			}
			return gate.resolve(generationContext, scope)
		}},
	}
	lockKey := inboxConversationKey(ctx, InboxAIProcessingKey, conversationID, repository.MessageHubConversationScope{GroupCode: "qq", AccountID: "41"})
	if err := memory.Set(ctx, lockKey, "1", time.Minute); err != nil {
		t.Fatal(err)
	}
	service.TriggerInboundAI(ctx, "qq", "41", conversationID, source.SenderID, "hello", source.EventID, WithAccountNamespace(AccountNamespaceChannel), WithNaturalOrder(2, conversationID, "previous", 1))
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
	if err := database.WithContext(context.WithoutCancel(ctx)).Model(&model.ChannelAccount{}).Where("tenant_id = ? AND id = ?", 18, account.ID).Update("private_reply_enabled", false).Error; err != nil {
		t.Fatal(err)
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
			hub := &model.MessageHub{GroupCode: "qq", AccountID: "41", Extra: model.JSONMap{"account_namespace": AccountNamespaceChannel}}
			service.runAIGeneration(ctx, ChannelQQ, "41", payload, hub, nil, &AgentContext{AgentID: 9})
			if checks != changeAt || len(service.replySem) != 0 {
				t.Fatalf("期望第 %d 次重验拒绝变更且释放信号量，实际校验 %d 次，信号量 %d", changeAt, checks, len(service.replySem))
			}
		})
	}
}
