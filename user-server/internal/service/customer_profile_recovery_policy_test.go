//go:build integration

package service

import (
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/repository"
)

func newProfileRecoveryFixture(t *testing.T, group bool) (*profileProcessingFixture, *stubCustomerProfileJudge) {
	t.Helper()
	result := &customerProfileJudgement{Tags: []customerProfileTag{{Tag: "关注价格"}}}
	judge := &stubCustomerProfileJudge{results: []*customerProfileJudgement{result, result}}
	return newProfileTaskFixture(t, group, judge), judge
}

func (fixture *profileProcessingFixture) storeProfileMessage(t *testing.T, sender, conversation string, group bool) *model.MessageHub {
	t.Helper()
	now := time.Now()
	hub := &model.MessageHub{
		TenantID: fixture.account.TenantID, AccountID: fmt.Sprint(fixture.account.ID), Platform: "qq",
		MsgID: "profile-recovery-" + sender, SenderID: sender, SenderName: sender,
		ConversationID: conversation, Direction: "inbound", Status: "received", IsGroup: group,
		MsgType: model.MsgTypeText, Content: "请问价格是多少？", SentAt: now, OccurredAt: &now,
		Visibility: model.VisibilityPrivate, Extra: model.JSONMap{"account_namespace": AccountNamespaceChannel},
	}
	if group {
		hub.GroupID = conversation
		hub.ConversationID = "thread-" + sender
		hub.Visibility = model.VisibilityPublic
	}
	if err := fixture.service.hubRepo.Create(fixture.ctx, hub); err != nil || hub.ID == 0 {
		t.Fatalf("应持久化测试消息 %s，实际 ID %d，错误 %v", hub.MsgID, hub.ID, err)
	}
	return hub
}

func (fixture *profileProcessingFixture) restartProfileService(judge customerProfileJudge) {
	hubs := repository.NewMessageHubRepository()
	fixture.service = &CustomerProfileService{
		queue:          make(chan *model.MessageHub, 8),
		gate:           fixture.service.gate,
		taskRepo:       repository.NewCustomerProfileTaskRepository(),
		judge:          judge,
		hubRepo:        hubs,
		runRepo:        repository.NewCustomerProfileRunRepository(),
		custRepo:       repository.NewCustomerRepository(),
		agentRepo:      repository.NewAIAgentRepository(),
		ruleRepo:       repository.NewCustomerProfileRuleRepository(),
		assignmentRepo: repository.NewCustomerTagAssignmentRepository(),
		history:        NewMessageHistoryReader(hubs, repository.NewSessionMessageRepository()),
	}
}

func (fixture *profileProcessingFixture) recoverDueProfiles(t *testing.T, now time.Time, dueHubID uint) {
	t.Helper()
	service := fixture.service
	if err := service.recoverProfileMessages(fixture.ctx, now, cap(service.queue)); err != nil {
		t.Fatalf("恢复到期画像任务失败 %v", err)
	}
	if dueHubID == 0 {
		return
	}
	run, err := service.runRepo.GetByConversation(fixture.ctx, fixture.account.ID, fixture.conversation)
	if err != nil || run == nil || run.Status != "completed" || run.LastMessageID != dueHubID {
		t.Fatalf("恢复应完成到期消息 %d，实际记录 %+v，错误 %v", dueHubID, run, err)
	}
}

func (fixture *profileProcessingFixture) requireCompletedProfile(t *testing.T, hub *model.MessageHub, judge *stubCustomerProfileJudge, wantCalls int) *model.CustomerProfileRun {
	t.Helper()
	if judge.calls != wantCalls {
		t.Fatalf("处理到消息 %d 应累计判定 %d 次，实际 %d 次", hub.ID, wantCalls, judge.calls)
	}
	run := fixture.latestRun(t)
	if run.Status != "completed" || run.LastMessageID != hub.ID || run.Error != "" || run.LastRunAt == nil ||
		run.TenantID != hub.TenantID || run.AgentID != *fixture.account.CustomerProfileAgentID {
		t.Fatalf("消息 %d 应有成功记录并推进游标，实际 %+v", hub.ID, run)
	}
	customer, err := fixture.service.custRepo.GetByID(fixture.ctx, run.CustomerID)
	if err != nil || customer == nil || customer.QQOpenID != hub.SenderID {
		t.Fatalf("消息 %d 应归属发言人 %s，实际客户 %+v，错误 %v", hub.ID, hub.SenderID, customer, err)
	}
	tags, err := fixture.service.assignmentRepo.ListByCustomerID(fixture.ctx, customer.ID)
	if err != nil || len(tags) != 1 || tags[0].Tag != "关注价格" || tags[0].Source != customerProfileSource {
		t.Fatalf("发言人 %s 应只有一条关注价格画像标签，实际 %v，错误 %v", hub.SenderID, tags, err)
	}
	if names := model.GetCustomerTags(customer); !slices.Equal(names, []string{"关注价格"}) {
		t.Fatalf("发言人 %s 的客户主表应仅有关注价格标签，实际 %v", hub.SenderID, names)
	}
	return run
}

func (fixture *profileProcessingFixture) requireRecoveryOnce(t *testing.T, due time.Time, hub *model.MessageHub, judge *stubCustomerProfileJudge, wantCalls int) {
	t.Helper()
	fixture.recoverDueProfiles(t, due, hub.ID)
	completed := fixture.requireCompletedProfile(t, hub, judge, wantCalls)
	fixture.recoverDueProfiles(t, due.Add(customerProfileRetryBackoff), 0)
	current := fixture.requireCompletedProfile(t, hub, judge, wantCalls)
	if current.ID != completed.ID || !current.LastRunAt.Equal(*completed.LastRunAt) {
		t.Fatalf("再次扫描不应改写消息 %d 的成功记录，首次 %+v，再次 %+v", hub.ID, completed, current)
	}
}

func TestCustomerProfileRecovery_QueueFullRecoversBothGroupSpeakersOnce(t *testing.T) {
	fixture, judge := newProfileRecoveryFixture(t, true)
	first := fixture.storeProfileMessage(t, "first-buyer", fixture.conversation, true)
	second := fixture.storeProfileMessage(t, "second-buyer", fixture.conversation, true)
	service := fixture.service
	service.Enqueue(first)
	if len(service.queue) != cap(service.queue) {
		t.Fatal("首条消息应占满画像队列")
	}
	service.Enqueue(second)
	service.Enqueue(second)
	fixture.processQueuedProfile(t, first.ID)
	fixture.requireCompletedProfile(t, first, judge, 1)

	fixture.restartProfileService(judge)
	due := time.Now().Add(customerProfileRetryBackoff + time.Minute)
	fixture.requireRecoveryOnce(t, due, second, judge, 2)
}

func TestCustomerProfileRecovery_BusyConversationRecoversOnlyAcceptedMessage(t *testing.T) {
	fixture, judge := newProfileRecoveryFixture(t, false)
	history := fixture.storeProfileMessage(t, "unregistered-buyer", "previous-chat", false)
	hub := fixture.storeProfileMessage(t, "busy-buyer", fixture.conversation, false)
	service := fixture.service
	unlock, ok := service.conversationLock(fmt.Sprintf("%d:%s", fixture.account.ID, fixture.conversation))
	if !ok {
		t.Fatal("应能预先持有真实画像会话锁")
	}
	service.Enqueue(hub)
	fixture.processQueuedProfile(t, hub.ID)
	unlock()
	run, err := service.runRepo.GetByConversation(fixture.ctx, fixture.account.ID, fixture.conversation)
	if err != nil || judge.calls != 0 || (run != nil && (run.LastMessageID != 0 || run.Status == "completed")) {
		t.Fatalf("锁忙时不应判定或推进游标，实际调用 %d 次，记录 %+v，错误 %v", judge.calls, run, err)
	}

	fixture.restartProfileService(judge)
	due := time.Now().Add(customerProfileRetryBackoff + time.Minute)
	fixture.requireRecoveryOnce(t, due, hub, judge, 1)
	run, err = fixture.service.runRepo.GetByConversation(fixture.ctx, fixture.account.ID, history.ConversationID)
	if err != nil || run != nil {
		t.Fatalf("未受理的历史消息 %d 不应被恢复扫描重放，实际记录 %+v，错误 %v", history.ID, run, err)
	}
}

func TestCustomerProfileRecovery_RetryFailureRecoversAfterBackoffWithoutNewInput(t *testing.T) {
	fixture, judge := newProfileRecoveryFixture(t, false)
	previous := fixture.inbound(t, 1)[0]
	service := fixture.service
	if err := service.runRepo.Upsert(fixture.ctx, &model.CustomerProfileRun{
		ChannelAccountID: fixture.account.ID, ConversationID: fixture.conversation,
		Status: "completed", LastMessageID: previous.ID,
	}); err != nil {
		t.Fatalf("写入上次成功游标失败 %v", err)
	}
	failure := &profileRetryJudge{retryError: errors.New("画像重试超时")}
	service.judge = failure
	hub := fixture.storeProfileMessage(t, previous.SenderID, fixture.conversation, false)
	service.Enqueue(hub)
	fixture.processQueuedProfile(t, hub.ID)
	failed := fixture.latestRun(t)
	if !slices.Equal(failure.attempts, []bool{false, true}) || failed.Status != "failed" || failed.LastRunAt == nil ||
		failed.Error != failure.retryError.Error() || failed.LastMessageID != previous.ID {
		t.Fatalf("首判后重试失败应保留游标 %d，实际判定 %v，记录 %+v", previous.ID, failure.attempts, failed)
	}

	fixture.restartProfileService(judge)
	fixture.recoverDueProfiles(t, *failed.LastRunAt, 0)
	if run := fixture.latestRun(t); judge.calls != 0 || run.Status != "failed" || run.LastMessageID != previous.ID {
		t.Fatalf("退避期间应保留原失败记录，实际调用 %d 次，记录 %+v", judge.calls, run)
	}
	due := failed.LastRunAt.Add(customerProfileRetryBackoff + time.Minute)
	beforeBackoff := time.Now().Add(-customerProfileRetryBackoff - time.Minute)
	failed.ID, failed.LastRunAt = 0, &beforeBackoff
	if err := fixture.service.runRepo.Upsert(fixture.ctx, failed); err != nil {
		t.Fatalf("设置退避已到期的运行记录失败 %v", err)
	}
	fixture.requireRecoveryOnce(t, due, hub, judge, 1)
}

func TestCustomerProfileRecovery_DuplicateWakeupsDoNotRepeatJudgement(t *testing.T) {
	fixture, judge := newProfileRecoveryFixture(t, false)
	hub := fixture.storeProfileMessage(t, "repeat-buyer", fixture.conversation, false)
	service := fixture.service
	service.queue = make(chan *model.MessageHub, 2)
	service.Enqueue(hub)
	service.Enqueue(hub)
	fixture.processQueuedProfile(t, hub.ID)
	completed := fixture.requireCompletedProfile(t, hub, judge, 1)
	if len(service.queue) != 0 {
		fixture.processQueuedProfile(t, hub.ID)
	}
	current := fixture.requireCompletedProfile(t, hub, judge, 1)
	if current.ID != completed.ID || !current.LastRunAt.Equal(*completed.LastRunAt) {
		t.Fatalf("重复唤醒不应改写消息 %d 的成功记录，首次 %+v，再次 %+v", hub.ID, completed, current)
	}
}

func TestCustomerProfileRecovery_RestartAfterRunKeepsModelSelection(t *testing.T) {
	fixture, judge := newProfileRecoveryFixture(t, false)
	judge.results[0].RequestedModel = "preferred-profile-model"
	judge.results[0].Model = "selected-profile-model"
	judge.results[0].ModelFallbackReason = "global_override"
	hub := fixture.storeProfileMessage(t, "interrupted-buyer", fixture.conversation, false)
	service := fixture.service
	service.Enqueue(hub)
	task, err := service.taskRepo.ClaimHub(fixture.ctx, hub.ID, time.Now(), customerProfileTaskClaimLease)
	if err != nil || task == nil {
		t.Fatalf("应能领取已受理任务，任务 %+v，错误 %v", task, err)
	}
	completed, _, err := service.processWithDisposition(fixture.ctx, hub, task)
	if err != nil || !completed || task.LeaseUntil == nil {
		t.Fatalf("中断前应已保存画像，任务 %+v，错误 %v", task, err)
	}
	fixture.restartProfileService(judge)
	fixture.requireRecoveryOnce(t, task.LeaseUntil.Add(time.Second), hub, judge, 1)
	recovered, err := fixture.service.taskRepo.GetByHub(fixture.ctx, hub.ID)
	if err != nil || recovered == nil || recovered.Status != model.CustomerProfileTaskCompleted || recovered.Attempts != 2 ||
		recovered.RequestedModel != "preferred-profile-model" || recovered.Model != "selected-profile-model" || recovered.ModelFallbackReason != "global_override" {
		t.Fatalf("中断后重新领取应保留原判定的模型选择，实际任务 %+v，错误 %v", recovered, err)
	}
}

func TestCustomerProfileRecovery_ClaimIsTenantScoped(t *testing.T) {
	fixture, _ := newProfileRecoveryFixture(t, false)
	taskStore := fixture.service.taskRepo
	now := time.Now()
	if err := taskStore.Accept(fixture.ctx, 9001, "tenant-seven-session", now); err != nil {
		t.Fatalf("受理租户 7 画像任务失败 %v", err)
	}
	tenantEightContext := tenant.OnlyTenant(fixture.ctx, 8)
	if err := taskStore.Accept(tenantEightContext, 9001, "tenant-eight-session", now); err != nil {
		t.Fatalf("受理租户 8 同 hub ID 画像任务失败 %v", err)
	}

	tenantSevenTasks, err := taskStore.ClaimDue(fixture.ctx, now, 10*time.Minute, 10)
	if err != nil || len(tenantSevenTasks) != 1 || tenantSevenTasks[0].TenantID != 7 || tenantSevenTasks[0].HubID != 9001 {
		t.Fatalf("租户 7 只能领取本租户任务，实际 %+v，错误 %v", tenantSevenTasks, err)
	}
	if err := taskStore.Complete(tenantEightContext, &tenantSevenTasks[0], now); err == nil {
		t.Fatal("租户 8 不得完成租户 7 已领取的任务")
	}
	if _, err := taskStore.ClaimDue(tenant.WithSystemScope(fixture.ctx), now, time.Minute, 10); !errors.Is(err, repository.ErrCustomerProfileTenantRequired) {
		t.Fatalf("系统作用域不能领取画像任务，实际错误 %v", err)
	}
	tenantEightTasks, err := taskStore.ClaimDue(tenantEightContext, now, 10*time.Minute, 10)
	if err != nil || len(tenantEightTasks) != 1 || tenantEightTasks[0].TenantID != 8 || tenantEightTasks[0].HubID != 9001 {
		t.Fatalf("租户 8 只能领取本租户任务，实际 %+v，错误 %v", tenantEightTasks, err)
	}
}

func TestCustomerProfileRecovery_MissingHubReleasesLaterMessages(t *testing.T) {
	fixture, judge := newProfileRecoveryFixture(t, false)
	taskStore := fixture.service.taskRepo
	now := time.Now()
	if err := taskStore.Accept(fixture.ctx, 9301, "same-session", now); err != nil {
		t.Fatalf("受理已失去源消息的任务失败 %v", err)
	}
	if err := taskStore.Accept(fixture.ctx, 9302, "same-session", now); err != nil {
		t.Fatalf("受理同一会话后续任务失败 %v", err)
	}
	fixture.recoverDueProfiles(t, now, 0)
	next, err := taskStore.ClaimHub(fixture.ctx, 9302, time.Now(), time.Minute)
	if err != nil || next == nil || judge.calls != 0 {
		t.Fatalf("源消息已不存在时应跳过判定并允许领取后续任务，实际 %+v，调用 %d 次，错误 %v", next, judge.calls, err)
	}
}

func TestCustomerProfileRecovery_ClaimsConversationTasksInMessageOrder(t *testing.T) {
	fixture, _ := newProfileRecoveryFixture(t, true)
	taskStore := fixture.service.taskRepo
	now := time.Now()
	if err := taskStore.Accept(fixture.ctx, 9101, "group-session", now); err != nil {
		t.Fatalf("受理群聊首条画像任务失败 %v", err)
	}
	if err := taskStore.Accept(fixture.ctx, 9102, "group-session", now); err != nil {
		t.Fatalf("受理群聊次条画像任务失败 %v", err)
	}
	second, err := taskStore.ClaimHub(fixture.ctx, 9102, now, 10*time.Minute)
	if err != nil || second != nil {
		t.Fatalf("后续群聊任务必须等待前序任务，实际 %+v，错误 %v", second, err)
	}
	first, err := taskStore.ClaimHub(fixture.ctx, 9101, now, 10*time.Minute)
	if err != nil || first == nil {
		t.Fatalf("首条群聊任务应可领取，实际 %+v，错误 %v", first, err)
	}
	if err := taskStore.Complete(fixture.ctx, first, now); err != nil {
		t.Fatalf("完成群聊首条画像任务失败 %v", err)
	}
	second, err = taskStore.ClaimHub(fixture.ctx, 9102, now, 10*time.Minute)
	if err != nil || second == nil || second.HubID != 9102 {
		t.Fatalf("前序任务完成后应可领取后续任务，实际 %+v，错误 %v", second, err)
	}
}

func TestCustomerProfileRecovery_ExpiredLeaseCanBeReclaimedWithFence(t *testing.T) {
	fixture, _ := newProfileRecoveryFixture(t, false)
	taskStore := fixture.service.taskRepo
	now := time.Now()
	if err := taskStore.Accept(fixture.ctx, 9201, "leased-session", now); err != nil {
		t.Fatalf("受理租约测试任务失败 %v", err)
	}
	original, err := taskStore.ClaimHub(fixture.ctx, 9201, now, time.Minute)
	if err != nil || original == nil {
		t.Fatalf("首个 worker 应领取任务，实际 %+v，错误 %v", original, err)
	}
	active, err := taskStore.ClaimHub(fixture.ctx, 9201, now.Add(30*time.Second), time.Minute)
	if err != nil || active != nil {
		t.Fatalf("有效租约期间不得重复领取，实际 %+v，错误 %v", active, err)
	}
	reclaimedRows, err := taskStore.ClaimDue(fixture.ctx, now.Add(2*time.Minute), time.Minute, 10)
	if err != nil || len(reclaimedRows) != 1 || reclaimedRows[0].HubID != 9201 || reclaimedRows[0].ClaimToken == original.ClaimToken {
		t.Fatalf("租约过期后应以新令牌重新领取，实际 %+v，错误 %v", reclaimedRows, err)
	}
	if err := taskStore.Complete(fixture.ctx, original, now.Add(2*time.Minute)); err == nil {
		t.Fatal("过期令牌不得完成已被重新领取的任务")
	}
	original.Model = "stale-model"
	if err := taskStore.RecordModelSelectionAndRenewClaim(fixture.ctx, original, now, time.Minute); !errors.Is(err, repository.ErrCustomerProfileTaskClaimLost) {
		t.Fatalf("旧令牌不得改写新租约的模型选择，实际错误 %v", err)
	}
	if err := taskStore.Complete(fixture.ctx, &reclaimedRows[0], now.Add(2*time.Minute)); err != nil {
		t.Fatalf("新令牌应能完成重新领取的任务 %v", err)
	}
}
