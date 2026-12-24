package service

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/repository"
)

type fakeAIReplyRecoveryRecorder struct {
	mu    sync.Mutex
	tasks []*model.AIReplyRecovery
}

func (f *fakeAIReplyRecoveryRecorder) Enqueue(_ context.Context, task *model.AIReplyRecovery) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	copied := *task
	f.tasks = append(f.tasks, &copied)
	return nil
}

func (f *fakeAIReplyRecoveryRecorder) snapshot() []*model.AIReplyRecovery {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]*model.AIReplyRecovery, len(f.tasks))
	copy(out, f.tasks)
	return out
}

func TestAcquireReplySemaphorePersistsRecoveryOnTimeout(t *testing.T) {
	recorder := &fakeAIReplyRecoveryRecorder{}
	ingress := NewInboxIngressService()
	ingress.SetAIReplyRecoveryRecorder(recorder)
	sem := make(chan struct{}, 1)
	sem <- struct{}{}
	ws := &WebhookService{replySem: sem, ingressSvc: ingress}
	hubMsg := &model.MessageHub{MsgID: "evt-sem", ConversationID: "conv-sem"}

	if ws.acquireReplySemaphore(context.Background(), 5*time.Millisecond, "normal", ChannelWechat, "acc-1", &ParsedPayload{EventID: "evt-sem"}, hubMsg) {
		t.Fatal("信号量已满时不得取得槽位")
	}
	tasks := recorder.snapshot()
	if len(tasks) != 1 {
		t.Fatalf("信号量超时必须落一条持久补偿，实际 %d", len(tasks))
	}
	task := tasks[0]
	if task.ConversationID != "conv-sem" || task.GroupCode != string(ChannelWechat) || task.AccountID != "acc-1" {
		t.Fatalf("补偿任务必须带会话与账号范围：%+v", task)
	}
	if task.Reason != aiReplyRecoveryReasonSemaphore {
		t.Fatalf("补偿原因应为信号量超时，实际 %q", task.Reason)
	}
	if task.OriginKey != "evt-sem" {
		t.Fatalf("补偿任务应记录来源事件，实际 %q", task.OriginKey)
	}
	if !task.NextAttemptAt.After(time.Now()) {
		t.Fatalf("补偿任务必须延后执行，实际 %s", task.NextAttemptAt)
	}
}

func TestAcquireReplySemaphorePersistsRecoveryOnContextCancel(t *testing.T) {
	recorder := &fakeAIReplyRecoveryRecorder{}
	ingress := NewInboxIngressService()
	ingress.SetAIReplyRecoveryRecorder(recorder)
	sem := make(chan struct{}, 1)
	sem <- struct{}{}
	ws := &WebhookService{replySem: sem, ingressSvc: ingress}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	if ws.acquireReplySemaphore(ctx, time.Hour, "normal", ChannelWechat, "acc-1", &ParsedPayload{EventID: "evt-cancel"}, &model.MessageHub{MsgID: "evt-cancel", ConversationID: "conv-cancel"}) {
		t.Fatal("ctx 已取消时不得取得槽位")
	}
	tasks := recorder.snapshot()
	if len(tasks) != 1 || tasks[0].Reason != aiReplyRecoveryReasonContextCancel {
		t.Fatalf("ctx 取消必须落持久补偿：%+v", tasks)
	}
}

func TestAcquireReplySemaphoreWithoutContentionDoesNotPersist(t *testing.T) {
	recorder := &fakeAIReplyRecoveryRecorder{}
	ingress := NewInboxIngressService()
	ingress.SetAIReplyRecoveryRecorder(recorder)
	ws := &WebhookService{replySem: make(chan struct{}, 1), ingressSvc: ingress}

	if !ws.acquireReplySemaphore(context.Background(), time.Second, "normal", ChannelWechat, "acc-1", &ParsedPayload{EventID: "evt-ok"}, &model.MessageHub{MsgID: "evt-ok", ConversationID: "conv-ok"}) {
		t.Fatal("空闲信号量必须取得槽位")
	}
	<-ws.replySem
	if tasks := recorder.snapshot(); len(tasks) != 0 {
		t.Fatalf("正常取得槽位不得落补偿：%+v", tasks)
	}
}

func TestAIDebounceWindowSchedulesRecovery(t *testing.T) {
	svc, _, session := newDebounceFixture(t, 1)
	recorder := &fakeAIReplyRecoveryRecorder{}
	svc.SetAIReplyRecoveryRecorder(recorder)
	started := time.Now()

	svc.triggerAIWithDebounce(context.Background(), debounceEvent(session, "在吗", 1))

	tasks := recorder.snapshot()
	if len(tasks) != 1 {
		t.Fatalf("防抖窗口开启必须落一条可恢复任务，实际 %d", len(tasks))
	}
	task := tasks[0]
	if task.Reason != aiReplyRecoveryReasonDebounceWindow || task.ConversationID != session+"-conv" {
		t.Fatalf("防抖恢复任务字段不对：%+v", task)
	}
	if task.OriginKey == "" {
		t.Fatal("防抖恢复任务必须记录窗口键")
	}
	if task.NextAttemptAt.Before(started.Add(2*time.Second)) || task.NextAttemptAt.After(started.Add(5*time.Second)) {
		t.Fatalf("恢复任务应在窗口关闭后到期，实际 %s", task.NextAttemptAt)
	}
}

type aiReplyRecoveryFixture struct {
	*replyIngressFixture
	worker *AIReplyRecoveryWorker
	store  *repository.AIReplyRecoveryRepository
}

func newAIReplyRecoveryFixture(t *testing.T) *aiReplyRecoveryFixture {
	t.Helper()
	ingress := newReplyIngressFixture(t, "douyin", "acc-1", &model.AIReplyRecovery{}, &model.CustomerSession{}, &model.ConversationMessageDisposition{}, &model.MessageTrace{}, &model.TenantConfigParam{})
	store := repository.NewAIReplyRecoveryRepository(ingress.database)
	return &aiReplyRecoveryFixture{
		replyIngressFixture: ingress,
		worker:              NewAIReplyRecoveryWorker(store, ingress.svc),
		store:               store,
	}
}

func (f *aiReplyRecoveryFixture) seedInbound(t *testing.T, conv string, sentAt time.Time, extra model.JSONMap) {
	t.Helper()
	event := f.inbound("in-"+conv, conv, "还在吗", sentAt)
	event.SenderID = "cust-1"
	for key, value := range extra {
		event.Extra[key] = value
	}
	if event.Extra["bridge"] == true && event.Extra["ingress_entry"] == nil {
		f.persistHistory(t, event)
		return
	}
	f.registerInbound(t, event)
}

func (f *aiReplyRecoveryFixture) seedHumanLockedSession(t *testing.T, userID, sessionID string) {
	t.Helper()
	f.svc.inboxSvc = &InboxService{sessionRepo: repository.NewCustomerSessionRepositoryWithDB(f.database)}
	now := time.Now()
	if err := f.database.WithContext(f.ctx).Create(&model.CustomerSession{
		TenantID: tenant.DefaultTenantID, SessionID: sessionID, GroupCode: "douyin", AccountID: "acc-1",
		UserID: userID, OneID: "douyin:" + userID, Status: model.SessionStatusHumanHandling,
		HandlerType: model.HandlerTypeHuman, LastMessageAt: &now,
	}).Error; err != nil {
		t.Fatal(err)
	}
	if err := f.svc.LockSessionForHuman(f.ctx, sessionID, "test"); err != nil {
		t.Fatal(err)
	}
}

func (f *aiReplyRecoveryFixture) seedTask(t *testing.T, conv string) {
	t.Helper()
	if err := f.store.Enqueue(f.ctx, &model.AIReplyRecovery{
		GroupCode: "douyin", AccountID: "acc-1", ConversationID: conv,
		OriginKey: "origin", Reason: aiReplyRecoveryReasonSemaphore, NextAttemptAt: time.Now(),
	}); err != nil {
		t.Fatal(err)
	}
}

func (f *aiReplyRecoveryFixture) loadRow(t *testing.T, conv string) model.AIReplyRecovery {
	t.Helper()
	var row model.AIReplyRecovery
	if err := f.database.WithContext(f.ctx).Where("conversation_id = ?", conv).First(&row).Error; err != nil {
		t.Fatal(err)
	}
	return row
}

func TestAIReplyRecovery_TriggersAIForUnrepliedInbound(t *testing.T) {
	f := newAIReplyRecoveryFixture(t)
	f.seedInbound(t, "conv-recover-trigger", time.Now(), nil)
	f.seedTask(t, "conv-recover-trigger")

	if _, err := f.worker.RunTenant(f.ctx); err != nil {
		t.Fatalf("补偿轮次失败：%v", err)
	}
	if f.trigger.called != 1 {
		t.Fatalf("未回复入站必须补触发 AI 一次，实际 %d", f.trigger.called)
	}
	if f.trigger.lastConv != "conv-recover-trigger" || f.trigger.lastContent != "还在吗" {
		t.Fatalf("补触发必须带原会话与内容：%+v", f.trigger)
	}
	f.requireClaim(t, "in-conv-recover-trigger")
	row := f.loadRow(t, "conv-recover-trigger")
	if row.Status != model.AIReplyRecoveryRetry {
		t.Fatalf("触发后必须保留验证重试，实际 %s", row.Status)
	}
	if !strings.Contains(row.LastError, "generation started") {
		t.Fatalf("验证重试必须记录原因，实际 %q", row.LastError)
	}
}

func TestAIReplyRecovery_SkipsOutsideReplyWindow(t *testing.T) {
	f := newAIReplyRecoveryFixture(t)
	f.seedInbound(t, "conv-recover-old", time.Now().Add(-10*time.Minute), nil)
	f.seedTask(t, "conv-recover-old")

	if _, err := f.worker.RunTenant(f.ctx); err != nil {
		t.Fatalf("补偿轮次失败：%v", err)
	}
	if f.trigger.called != 0 {
		t.Fatalf("超过回复窗口的历史消息不得补触发 AI，实际 %d", f.trigger.called)
	}
	if row := f.loadRow(t, "conv-recover-old"); row.Status != model.AIReplyRecoveryDelivered {
		t.Fatalf("窗口外任务必须收口，实际 %s", row.Status)
	}
}

func TestAIReplyRecovery_SkipsHumanLockedSession(t *testing.T) {
	f := newAIReplyRecoveryFixture(t)
	f.seedInbound(t, "conv-recover-human", time.Now(), nil)
	f.seedHumanLockedSession(t, "cust-1", "sess-douyin-acc-1-cust-1")
	f.seedTask(t, "conv-recover-human")

	if _, err := f.worker.RunTenant(f.ctx); err != nil {
		t.Fatalf("补偿轮次失败：%v", err)
	}
	if f.trigger.called != 0 {
		t.Fatalf("人工接管会话不得补触发 AI，实际 %d", f.trigger.called)
	}
	if row := f.loadRow(t, "conv-recover-human"); row.Status != model.AIReplyRecoveryDelivered {
		t.Fatalf("人工接管任务必须收口，实际 %s", row.Status)
	}
}

func TestAIReplyRecovery_DeliversWhenAlreadyReplied(t *testing.T) {
	f := newAIReplyRecoveryFixture(t)
	now := time.Now()
	f.seedInbound(t, "conv-recover-replied", now.Add(-time.Minute), nil)
	if err := f.database.WithContext(f.ctx).Create(&model.MessageHub{
		MsgID: "out-conv-recover-replied", GroupCode: "douyin", AccountID: "acc-1",
		Direction: "outbound", MsgType: "text", SenderID: "acc-1", ReceiverID: "cust-1",
		Content: "已回复", ConversationID: "conv-recover-replied", IsAIReply: true, SentAt: now,
	}).Error; err != nil {
		t.Fatal(err)
	}
	f.seedTask(t, "conv-recover-replied")

	if _, err := f.worker.RunTenant(f.ctx); err != nil {
		t.Fatalf("补偿轮次失败：%v", err)
	}
	if f.trigger.called != 0 {
		t.Fatalf("已有回复不得再触发 AI，实际 %d", f.trigger.called)
	}
	if row := f.loadRow(t, "conv-recover-replied"); row.Status != model.AIReplyRecoveryDelivered {
		t.Fatalf("已有回复必须收口为 delivered，实际 %s", row.Status)
	}
}

func TestAIReplyRecovery_DefersWhileGenerationInFlight(t *testing.T) {
	f := newAIReplyRecoveryFixture(t)
	f.seedInbound(t, "conv-recover-inflight", time.Now(), nil)
	f.seedTask(t, "conv-recover-inflight")
	key := inboxConversationKey(f.ctx, InboxAIProcessingKey, "conv-recover-inflight",
		repository.MessageHubConversationScope{GroupCode: "douyin", AccountID: "acc-1"})
	if ok, err := f.svc.cache.SetNX(f.ctx, key, "1", time.Minute); err != nil || !ok {
		t.Fatalf("预置处理标记失败：%v %v", ok, err)
	}

	if _, err := f.worker.RunTenant(f.ctx); err != nil {
		t.Fatalf("补偿轮次失败：%v", err)
	}
	if f.trigger.called != 0 {
		t.Fatalf("生成进行中不得重复触发，实际 %d", f.trigger.called)
	}
	row := f.loadRow(t, "conv-recover-inflight")
	if row.Status != model.AIReplyRecoveryRetry {
		t.Fatalf("生成进行中必须延后重试，实际 %s", row.Status)
	}
}

func TestAIReplyRecovery_DeliversForBridgeHistoryInbound(t *testing.T) {
	f := newAIReplyRecoveryFixture(t)
	f.seedInbound(t, "conv-recover-history", time.Now(), model.JSONMap{"bridge": true, "sender_type": "customer"})
	f.seedTask(t, "conv-recover-history")

	if _, err := f.worker.RunTenant(f.ctx); err != nil {
		t.Fatalf("补偿轮次失败：%v", err)
	}
	if f.trigger.called != 0 {
		t.Fatalf("扩展历史行不得补触发 AI，实际 %d", f.trigger.called)
	}
	if row := f.loadRow(t, "conv-recover-history"); row.Status != model.AIReplyRecoveryDelivered {
		t.Fatalf("扩展历史行必须收口，实际 %s", row.Status)
	}
}

func TestAIReplyRecovery_SkipsTerminalInboundDisposition(t *testing.T) {
	f := newAIReplyRecoveryFixture(t)
	now := time.Now()
	event := f.inbound("in-conv-recover-no-reply", "conv-recover-no-reply", "一点开始的", now)
	f.registerInbound(t, event)
	hub, err := f.svc.hubRepo.GetByEventIDInScope(f.ctx, event.GroupCode, resolveAccountID(event), event.ConversationID, event.EventID)
	if err != nil || hub == nil {
		t.Fatalf("查询入站消息失败：%v %v", hub, err)
	}
	if err := f.database.WithContext(f.ctx).Create(&model.ConversationMessageDisposition{
		TenantID: tenant.DefaultTenantID, GroupCode: "douyin", ChannelAccountID: 1,
		ConversationID: event.ConversationID, MessageID: event.EventID, MessageCursor: event.EventID,
		BusLLMSessionIDBlind: strings.Repeat("a", 64), Status: model.ConversationDispositionSkipped,
		Reason: "no_reply",
	}).Error; err != nil {
		t.Fatalf("写入终态处置失败：%v", err)
	}
	f.seedTask(t, "conv-recover-no-reply")

	if _, err := f.worker.RunTenant(f.ctx); err != nil {
		t.Fatalf("补偿轮次失败：%v", err)
	}
	if f.trigger.called != 0 {
		t.Fatalf("已记录 NO_REPLY 终态处置不得再次触发 AI，实际 %d", f.trigger.called)
	}
	if row := f.loadRow(t, "conv-recover-no-reply"); row.Status != model.AIReplyRecoveryDelivered {
		t.Fatalf("终态处置任务必须收口，实际 %s", row.Status)
	}
	var receipt model.ReplyMessageReceipt
	if err := f.database.WithContext(f.ctx).Where("tenant_id = ? AND hub_id = ?", tenant.DefaultTenantID, hub.ID).Take(&receipt).Error; err != nil {
		t.Fatalf("查询回复收据失败：%v", err)
	}
	if receipt.State != "skipped" {
		t.Fatalf("终态处置对应收据必须关闭，实际 %s", receipt.State)
	}
}

func TestAIReplyRecovery_WorkerLifecycleRequiresDependencies(t *testing.T) {
	worker := NewAIReplyRecoveryWorker(nil, nil)
	if err := worker.Start(context.Background()); err == nil {
		t.Fatal("缺依赖不得启动")
	}
	if _, err := worker.RunTenant(context.Background()); err == nil {
		t.Fatal("缺依赖不得运行")
	}
	if err := worker.Stop(nil); err == nil {
		t.Fatal("缺 context 不得停止")
	}
}
