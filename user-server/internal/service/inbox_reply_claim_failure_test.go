package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/repository"
)

type failingReplyBatchClaim struct {
	repository.ReplyMessageBatchRepository
	claims    int
	identity  repository.ReplyMessageBatchIdentity
	threshold int
}

func (b *failingReplyBatchClaim) Claim(_ context.Context, identity repository.ReplyMessageBatchIdentity, threshold int, _ time.Duration) (*model.ReplyMessageBatch, error) {
	b.claims++
	b.identity = identity
	b.threshold = threshold
	return nil, errors.New("合成批次认领故障")
}

func TestInboxIngress_ReplyClaimFailureSchedulesRecoveryWithoutGeneration(t *testing.T) {
	ctx := tenant.WithTenantID(context.Background(), 7)
	account := &model.ChannelAccount{
		ID: 91, TenantID: 7, Status: 1, AutoReplyAgentID: uintPtr(8),
		PrivateReplyEnabled: true, PrivateReplyMessageThreshold: 2,
		GroupReplyEnabled: true, GroupReplyMessageThreshold: 20,
	}
	gate := &AccountMessageGate{resolve: func(context.Context, AccountMessageScope) (*model.ChannelAccount, error) {
		return account, nil
	}}
	for _, scenario := range []struct {
		name      string
		groupID   string
		threshold int
	}{
		{name: "单聊", threshold: 2},
		{name: "群聊", groupID: "claim-group", threshold: 20},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			batches := &failingReplyBatchClaim{}
			trigger := &replyMessageBatchCapturingTrigger{}
			recovery := &fakeAIReplyRecoveryRecorder{}
			ingress := &InboxIngressService{
				autoReplySvc: &AutoReplyService{gate: gate}, replyMessageBatches: batches,
				aiTrigger: trigger, replyRecovery: recovery,
			}
			event := c01DouyinSampleEvent("claim-event", "claim-conversation", "claim-sender", "41", "请问配送需要多久？")
			event.IsGroup, event.GroupID = scenario.groupID != "", scenario.groupID
			started := time.Now()
			outcome := ingress.triggerAIForEvent(ctx, event)
			if batches.claims != 1 || batches.identity.IsGroup != event.IsGroup || batches.threshold != scenario.threshold {
				t.Fatalf("应按会话策略认领一次，实际认领 %d 次，群聊 %v，阈值 %d", batches.claims, batches.identity.IsGroup, batches.threshold)
			}
			if trigger.called != 0 || outcome != aiTriggerNotStarted {
				t.Errorf("认领失败应停止生成，实际触发 %d 次，结果 %v", trigger.called, outcome)
			}
			tasks := recovery.snapshot()
			if len(tasks) != 1 {
				t.Fatalf("认领失败应登记一次补偿，实际 %d 次", len(tasks))
			}
			task := tasks[0]
			if task.GroupCode != event.GroupCode || task.AccountID != "41" || task.ConversationID != event.ConversationID ||
				task.OriginKey != event.EventID || task.Reason != "reply_message_batch_claim_failed" {
				t.Fatalf("补偿应保留原渠道、账号、会话、事件及认领失败原因，实际 %+v", task)
			}
			if !task.NextAttemptAt.After(started) || !task.NextAttemptAt.Before(started.Add(InboxReplyWindow)) {
				t.Fatalf("应在回复窗口内延后补偿，实际计划时间 %v", task.NextAttemptAt)
			}
		})
	}
}

func TestInboxIngress_BatchReportsOnlyStartedReplies(t *testing.T) {
	database := testutil.NewTestDB(t, &model.MessageHub{}, &model.ReplyMessageScope{}, &model.ReplyMessageReceipt{}, &model.ReplyMessageBatch{}, &model.AIReplyRecovery{})
	ctx := tenant.WithTenantID(context.Background(), 7)
	gate := &AccountMessageGate{resolve: func(context.Context, AccountMessageScope) (*model.ChannelAccount, error) {
		return &model.ChannelAccount{ID: 91, TenantID: 7, Status: 1, AutoReplyAgentID: uintPtr(8), PrivateReplyEnabled: true, PrivateReplyMessageThreshold: 2}, nil
	}}
	trigger := &replyMessageBatchCapturingTrigger{}
	recovery := repository.NewAIReplyRecoveryRepository(database)
	batches := repository.NewReplyMessageBatchRepositoryWithDB(database)
	ingress := &InboxIngressService{
		hubRepo: repository.NewMessageHubRepositoryWithDB(database), replyMessageBatches: batches,
		autoReplySvc: &AutoReplyService{gate: gate}, aiTrigger: trigger, replyRecovery: recovery,
	}
	first := c01DouyinSampleEvent("batch-first", "batch-conversation", "batch-sender", "41", "请问有现货吗？")
	result, err := ingress.HandleIngressBatch(ctx, []*model.MessageEvent{first})
	if err != nil || result == nil || len(result.PerEvent) != 1 || result.PerEvent[0] == nil || !result.PerEvent[0].Accepted {
		t.Fatalf("首条消息应正常入站，实际结果 %+v，错误 %v", result, err)
	}
	var tasks []model.AIReplyRecovery
	if err := database.WithContext(ctx).Find(&tasks).Error; err != nil {
		t.Fatalf("读取首条入站的补偿任务失败，错误 %v", err)
	}
	if result.TriggeredAI || trigger.called != 0 || len(tasks) != 0 {
		t.Errorf("未达阈值应等待且无需补偿，实际报告触发 %v，调用 %d 次，补偿 %d 次", result.TriggeredAI, trigger.called, len(tasks))
	}
	fault := &failingReplyBatchClaim{ReplyMessageBatchRepository: batches}
	ingress.replyMessageBatches = fault
	second := c01DouyinSampleEvent("batch-second", first.ConversationID, first.SenderID, "41", "预计什么时候能发货？")
	result, err = ingress.HandleIngressBatch(ctx, []*model.MessageEvent{second})
	if err != nil || result == nil || fault.claims != 1 {
		t.Fatalf("第二条应进入一次认领，实际 %d 次，错误 %v", fault.claims, err)
	}
	if err := database.WithContext(ctx).Find(&tasks).Error; err != nil {
		t.Fatalf("读取认领失败的补偿任务失败，错误 %v", err)
	}
	if result.TriggeredAI || trigger.called != 0 || len(tasks) != 1 {
		t.Errorf("认领失败不能报告触发，应登记一次补偿，实际报告触发 %v，调用 %d 次，补偿 %d 次", result.TriggeredAI, trigger.called, len(tasks))
	} else if tasks[0].TenantID != 7 || tasks[0].Status != model.AIReplyRecoveryPending || tasks[0].OriginKey != second.EventID {
		t.Errorf("补偿任务应在原租户下等待处理并关联第二条入站，实际 %+v", tasks[0])
	}
	ingress.replyMessageBatches = batches
	callsBeforeRetry := trigger.called
	if outcome := ingress.triggerAIForEvent(ctx, second); outcome != aiTriggerStarted || trigger.called != callsBeforeRetry+1 {
		t.Fatalf("恢复后两条已登记入站只应触发一次，实际结果 %v，新增调用 %d 次", outcome, trigger.called-callsBeforeRetry)
	}
	claim := replyMessageBatchClaimFromContext(trigger.ctx)
	if claim == nil || claim.batch == nil || len(claim.batch.MessageIDs) != 2 || claim.batch.MessageIDs[0] == claim.batch.MessageIDs[1] {
		t.Fatal("恢复后的生成应使用原先登记的两条不同消息")
	}
	callsBeforeBatch := trigger.called
	result, err = ingress.HandleIngressBatch(ctx, []*model.MessageEvent{
		c01DouyinSampleEvent("healthy-first", "healthy-conversation", "healthy-sender", "41", "请问支持自提吗？"),
		c01DouyinSampleEvent("healthy-second", "healthy-conversation", "healthy-sender", "41", "自提地址在哪里？"),
	})
	if err != nil || result == nil || !result.TriggeredAI || trigger.called != callsBeforeBatch+1 {
		t.Fatalf("新会话的两条消息达到阈值，批入口应报告一次真实触发，结果 %+v，新增调用 %d 次，错误 %v", result, trigger.called-callsBeforeBatch, err)
	}
}

func TestAIReplyRecovery_ReplyClaimFailureRetriesOriginalTask(t *testing.T) {
	fixture := newAIReplyRecoveryFixture(t)
	const conversation = "claim-recovery-conversation"
	fixture.seedInbound(t, conversation, time.Now(), nil)
	fixture.seedTask(t, conversation)
	original := fixture.loadRow(t, conversation)
	fixture.svc.SetAutoReplyGate(&AutoReplyService{gate: &AccountMessageGate{
		resolve: func(context.Context, AccountMessageScope) (*model.ChannelAccount, error) {
			return &model.ChannelAccount{
				ID: 91, TenantID: original.TenantID, Status: 1, AutoReplyAgentID: uintPtr(8),
				PrivateReplyEnabled: true, PrivateReplyMessageThreshold: 1,
			}, nil
		},
	}})
	fault := &failingReplyBatchClaim{}
	fixture.svc.replyMessageBatches = fault
	fixture.svc.SetAIReplyRecoveryRecorder(fixture.store)
	started := time.Now()
	handled, err := fixture.worker.RunTenant(fixture.ctx)
	if err != nil || handled != 1 || fault.claims != 1 || fixture.trigger.called != 0 {
		t.Errorf("补偿重试应处理一条任务，认领失败后停止生成，实际处理 %d 条，认领 %d 次，调用 %d 次，错误 %v", handled, fault.claims, fixture.trigger.called, err)
	}
	retry := fixture.loadRow(t, conversation)
	if retry.ID != original.ID || retry.Revision != original.Revision || retry.OriginKey != original.OriginKey ||
		retry.Status != model.AIReplyRecoveryRetry || retry.Attempts != original.Attempts+1 ||
		retry.ClaimToken != "" || retry.LeaseUntil != nil || !retry.NextAttemptAt.After(started) {
		t.Fatalf("应在原任务上释放租约并延后重试，实际状态 %s，版本 %d，次数 %d，计划时间 %v", retry.Status, retry.Revision, retry.Attempts, retry.NextAttemptAt)
	}
}

func TestInboxIngress_RecheckPreservesReplyBatchNamespace(t *testing.T) {
	database := testutil.NewTestDB(t, &model.MessageHub{}, &model.ReplyMessageScope{}, &model.ReplyMessageReceipt{}, &model.ReplyMessageBatch{}, &model.TenantConfigParam{})
	ctx := tenant.WithTenantID(context.Background(), 7)
	gate := &AccountMessageGate{resolve: func(context.Context, AccountMessageScope) (*model.ChannelAccount, error) {
		return &model.ChannelAccount{ID: 91, TenantID: 7, Status: 1, AutoReplyAgentID: uintPtr(8), PrivateReplyEnabled: true, PrivateReplyMessageThreshold: 1}, nil
	}}
	for _, namespace := range []string{AccountNamespaceChannel, AccountNamespacePlatform} {
		t.Run(namespace, func(t *testing.T) {
			trigger := &replyMessageBatchCapturingTrigger{}
			ingress := &InboxIngressService{
				hubRepo: repository.NewMessageHubRepositoryWithDB(database), replyMessageBatches: repository.NewReplyMessageBatchRepositoryWithDB(database),
				autoReplySvc: &AutoReplyService{gate: gate}, aiTrigger: trigger,
			}
			event := c01DouyinSampleEvent("recheck-"+namespace, "conversation-"+namespace, "sender-"+namespace, "41", "能否提供电子发票？")
			event.GroupCode = "qq"
			event.Extra["account_namespace"] = namespace
			if err := ingress.NormalizeEvent(ctx, event); err != nil {
				t.Fatal(err)
			}
			accepted, err := ingress.handleIngressSingleForBatch(ctx, event)
			if err != nil || accepted == nil || !accepted.Accepted || !accepted.QueuedForAI {
				t.Fatalf("应先接收有效客户消息，结果 %+v，错误 %v", accepted, err)
			}
			var scope model.ReplyMessageScope
			if err := database.WithContext(ctx).Where("tenant_id = ? AND namespace = ? AND conversation_id = ?", 7, namespace, event.ConversationID).Take(&scope).Error; err != nil {
				t.Fatalf("应先在原账号命名空间登记批次范围，错误 %v", err)
			}
			ingress.RecheckUnrepliedAndTrigger(ctx, event.ConversationID, "", inboxScopeForEvent(event))
			if trigger.called != 1 {
				t.Fatalf("补触发应按已落库的 %s 命名空间通过账号门控，实际调用 %d 次", namespace, trigger.called)
			}
			claim := replyMessageBatchClaimFromContext(trigger.ctx)
			if claim == nil || claim.batch == nil || claim.identity.Namespace != namespace || claim.batch.ScopeID != scope.ScopeID {
				t.Fatal("补触发应携带原命名空间下已登记的批次")
			}
		})
	}
}
