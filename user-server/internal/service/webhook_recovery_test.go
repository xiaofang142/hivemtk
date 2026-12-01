package service

import (
	"context"
	"strings"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/repository"
)

func newRecoveryFixture(t *testing.T) (*webhookRecoveryScanner, *repository.WebhookEventRepository) {
	t.Helper()
	db := testutil.NewTestDB(t, &model.WebhookEvent{})
	if db == nil {
		t.Skip("test db unavailable")
	}
	repo := repository.NewWebhookEventRepository()
	repository.SetWebhookEventRepoDB(repo, db)
	svc := &WebhookService{eventRepo: repo}
	sc := newWebhookRecoveryScanner(svc)
	if sc == nil {
		t.Fatal("scanner should not be nil with db")
	}
	return sc, repo
}

func backdateEvent(t *testing.T, repo *repository.WebhookEventRepository, evt *model.WebhookEvent, d time.Duration) {
	t.Helper()
	if err := repo.GetDB().Model(&model.WebhookEvent{}).Where("id = ?", evt.ID).
		Update("created_at", time.Now().Add(-d)).Error; err != nil {
		t.Fatalf("backdate: %v", err)
	}
}

func TestRecoveryListStaleUnprocessed(t *testing.T) {
	sc, repo := newRecoveryFixture(t)
	ctx := context.Background()

	stale := &model.WebhookEvent{Platform: "whatsapp", EventID: "evt_stale_1", AccountID: "1", RawData: "{}", Processed: false}
	fresh := &model.WebhookEvent{Platform: "whatsapp", EventID: "evt_fresh_1", AccountID: "1", RawData: "{}", Processed: false}
	done := &model.WebhookEvent{Platform: "whatsapp", EventID: "evt_done_1", AccountID: "1", RawData: "{}", Processed: true}
	for _, e := range []*model.WebhookEvent{stale, fresh, done} {
		if err := repo.Create(ctx, e); err != nil {
			t.Fatalf("create %s: %v", e.EventID, err)
		}
	}
	backdateEvent(t, repo, stale, sc.cooldown+time.Minute)
	backdateEvent(t, repo, done, sc.cooldown+time.Minute)

	events, err := repo.ListStaleUnprocessedAfter(ctx, time.Now().Add(-sc.cooldown), 0, 100)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	ids := map[string]bool{}
	for _, e := range events {
		ids[e.EventID] = true
	}
	if !ids["evt_stale_1"] {
		t.Fatalf("stale unprocessed event should be listed")
	}
	if ids["evt_fresh_1"] {
		t.Fatalf("fresh event within cooldown should not be listed")
	}
	if ids["evt_done_1"] {
		t.Fatalf("processed event should not be listed")
	}
}

func TestRecoveryListStaleUnprocessed_SkipsDeadLettered(t *testing.T) {
	sc, repo := newRecoveryFixture(t)
	ctx := context.Background()
	dead := time.Now()
	evt := &model.WebhookEvent{Platform: "whatsapp", EventID: "evt_dead_1", AccountID: "1", RawData: "{}", Processed: false, DeadLetteredAt: &dead, LastError: "raw payload missing"}
	if err := repo.Create(ctx, evt); err != nil {
		t.Fatalf("创建死信事件失败: %v", err)
	}
	backdateEvent(t, repo, evt, sc.cooldown+time.Minute)

	events, err := repo.ListStaleUnprocessedAfter(ctx, time.Now().Add(-sc.cooldown), 0, 100)
	if err != nil {
		t.Fatalf("查询待恢复事件失败: %v", err)
	}
	for _, e := range events {
		if e.EventID == evt.EventID {
			t.Fatalf("已进死信的事件不得再被恢复扫描捞出")
		}
	}
}

func reloadRecoveryEvent(t *testing.T, repo *repository.WebhookEventRepository, id uint) *model.WebhookEvent {
	t.Helper()
	fresh, err := repo.GetByID(context.Background(), id)
	if err != nil || fresh == nil {
		t.Fatalf("重新加载事件失败: %v", err)
	}
	return fresh
}

func assertRecoveryDeadLettered(t *testing.T, fresh *model.WebhookEvent) {
	t.Helper()
	if fresh.Processed {
		t.Fatalf("恢复失败的事件不得标记为 processed")
	}
	if fresh.DeadLetteredAt == nil {
		t.Fatalf("无法重放的事件必须进入死信状态")
	}
	if strings.TrimSpace(fresh.LastError) == "" {
		t.Fatalf("死信事件必须记录失败原因")
	}
}

func TestReplayLegacyRowWithoutAccount_DeadLetters(t *testing.T) {
	sc, repo := newRecoveryFixture(t)
	ctx := context.Background()
	evt := &model.WebhookEvent{Platform: "whatsapp", EventID: "evt_legacy_1", AccountID: "", RawData: "{}", Processed: false}
	if err := repo.Create(ctx, evt); err != nil {
		t.Fatalf("create: %v", err)
	}
	if got := sc.replay(ctx, evt); got {
		t.Fatalf("legacy row should not be replayable")
	}
	assertRecoveryDeadLettered(t, reloadRecoveryEvent(t, repo, evt.ID))
}

func TestReplayTruncatedPayload_DeadLetters(t *testing.T) {
	sc, repo := newRecoveryFixture(t)
	ctx := context.Background()
	evt := &model.WebhookEvent{Platform: "whatsapp", EventID: "evt_trunc_1", AccountID: "1", RawData: `{"a":1` + webhookRawTruncatedSuffix, Processed: false}
	if err := repo.Create(ctx, evt); err != nil {
		t.Fatalf("create: %v", err)
	}
	if got := sc.replay(ctx, evt); got {
		t.Fatalf("truncated payload should not be replayable")
	}
	assertRecoveryDeadLettered(t, reloadRecoveryEvent(t, repo, evt.ID))
}

func TestReplayExhaustedAttempts_DeadLettersWithoutHandling(t *testing.T) {
	sc, repo := newRecoveryFixture(t)
	ctx := context.Background()
	called := 0
	sc.handleFn = func(context.Context, *webhookJob) { called++ }
	evt := &model.WebhookEvent{Platform: "custom", EventID: "evt_poison_1", AccountID: "1", RawData: "not-json", Processed: false, RecoveryAttempts: webhookRecoveryMaxRetry}
	if err := repo.Create(ctx, evt); err != nil {
		t.Fatalf("create: %v", err)
	}
	if got := sc.replay(ctx, evt); got {
		t.Fatalf("poison event should give up")
	}
	if called != 0 {
		t.Fatalf("重试次数耗尽后不得再执行处理，实际执行 %d 次", called)
	}
	assertRecoveryDeadLettered(t, reloadRecoveryEvent(t, repo, evt.ID))
}

func TestReplayUnprocessedAfterHandle_RecordsDurableAttempt(t *testing.T) {
	sc, repo := newRecoveryFixture(t)
	ctx := context.Background()
	sc.handleFn = func(context.Context, *webhookJob) {}
	evt := &model.WebhookEvent{Platform: "custom", EventID: "evt_retry_1", AccountID: "1", RawData: "{}", Processed: false}
	if err := repo.Create(ctx, evt); err != nil {
		t.Fatalf("create: %v", err)
	}
	if got := sc.replay(ctx, evt); got {
		t.Fatalf("处理后仍未完成的事件不应计为重放成功")
	}
	fresh := reloadRecoveryEvent(t, repo, evt.ID)
	if fresh.Processed {
		t.Fatalf("处理失败的事件不得标记为 processed")
	}
	if fresh.RecoveryAttempts != 1 {
		t.Fatalf("恢复尝试次数应持久化为 1，实际 %d", fresh.RecoveryAttempts)
	}
	if fresh.DeadLetteredAt != nil {
		t.Fatalf("未达到重试上限前不得进入死信")
	}
	if strings.TrimSpace(fresh.LastError) == "" {
		t.Fatalf("处理失败必须记录失败原因")
	}
}

func TestReplayLastAttemptFailure_DeadLetters(t *testing.T) {
	sc, repo := newRecoveryFixture(t)
	ctx := context.Background()
	sc.handleFn = func(context.Context, *webhookJob) {}
	evt := &model.WebhookEvent{Platform: "custom", EventID: "evt_retry_last", AccountID: "1", RawData: "{}", Processed: false, RecoveryAttempts: webhookRecoveryMaxRetry - 1}
	if err := repo.Create(ctx, evt); err != nil {
		t.Fatalf("create: %v", err)
	}
	if got := sc.replay(ctx, evt); got {
		t.Fatalf("最后一次处理失败不应计为重放成功")
	}
	fresh := reloadRecoveryEvent(t, repo, evt.ID)
	if fresh.RecoveryAttempts != webhookRecoveryMaxRetry {
		t.Fatalf("恢复尝试次数应达到上限 %d，实际 %d", webhookRecoveryMaxRetry, fresh.RecoveryAttempts)
	}
	assertRecoveryDeadLettered(t, fresh)
}

func TestReplayHandlePanic_StaysUnprocessed(t *testing.T) {
	sc, repo := newRecoveryFixture(t)
	ctx := context.Background()
	sc.handleFn = func(context.Context, *webhookJob) { panic("dispatch exploded") }
	evt := &model.WebhookEvent{Platform: "custom", EventID: "evt_panic_1", AccountID: "1", RawData: "{}", Processed: false}
	if err := repo.Create(ctx, evt); err != nil {
		t.Fatalf("create: %v", err)
	}
	if got := sc.replay(ctx, evt); got {
		t.Fatalf("panic 的事件不应计为重放成功")
	}
	fresh := reloadRecoveryEvent(t, repo, evt.ID)
	if fresh.Processed {
		t.Fatalf("panic 的事件不得标记为 processed")
	}
	if fresh.RecoveryAttempts != 1 {
		t.Fatalf("panic 也必须记一次恢复尝试，实际 %d", fresh.RecoveryAttempts)
	}
	if !strings.Contains(fresh.LastError, "panic") {
		t.Fatalf("失败原因应包含 panic，实际 %q", fresh.LastError)
	}
}

func TestReplay_CarriesEventTenantIntoJob(t *testing.T) {
	sc, repo := newRecoveryFixture(t)
	ctx := context.Background()
	var gotJobTenant, gotCtxTenant uint
	sc.handleFn = func(ctx context.Context, job *webhookJob) {
		gotJobTenant = job.tenantID
		gotCtxTenant, _ = tenant.FromContext(job.tenantContext(ctx))
		job.event.Processed = true
		_ = repo.Update(ctx, job.event)
	}
	evt := &model.WebhookEvent{Platform: "custom", EventID: "evt_tenant_1", AccountID: "1", RawData: "{}", Processed: false}
	if err := repo.Create(ctx, evt); err != nil {
		t.Fatalf("create: %v", err)
	}
	if evt.TenantID == 0 {
		t.Fatalf("测试前置：事件行必须带租户")
	}
	if got := sc.replay(ctx, evt); !got {
		t.Fatalf("replay should succeed")
	}
	if gotJobTenant != evt.TenantID || gotCtxTenant != evt.TenantID {
		t.Fatalf("恢复任务必须携带事件租户 %d，实际 job=%d ctx=%d", evt.TenantID, gotJobTenant, gotCtxTenant)
	}
}

func TestRecoveryScannerDisabled(t *testing.T) {
	db := testutil.NewTestDB(t, &model.WebhookEvent{})
	if db == nil {
		t.Skip("test db unavailable")
	}
	// WEBHOOK_RECOVERY_ENABLED env 已退役（B8），改经参数中心 webhook.recovery_enabled 注入。
	svc := &ConfigParamService{
		cache:  map[string]paramEntry{"webhook." + WebhookRecoveryEnabledParam: {value: "false", expiresAt: time.Now().Add(time.Hour)}},
		loaded: map[string]bool{},
		nowFn:  time.Now,
	}
	SetGlobalForTest(svc)
	t.Cleanup(func() { SetGlobalForTest(nil) })
	repo := repository.NewWebhookEventRepository()
	repository.SetWebhookEventRepoDB(repo, db)
	ws := &WebhookService{eventRepo: repo}
	ws.startRecoveryScanner()
}

func TestReplayMarksProcessedOnUnknownPlatform(t *testing.T) {
	sc, repo := newRecoveryFixture(t)
	ctx := context.Background()
	called := 0
	sc.handleFn = func(ctx context.Context, job *webhookJob) {
		called++
		job.event.Processed = true
		_ = repo.Update(ctx, job.event)
	}
	raw := `{"event_id":"evt_replay_ok","event_type":"message","content":"hi","from":"u1"}`
	evt := &model.WebhookEvent{Platform: "custom", EventID: "evt_replay_ok", AccountID: "1", RawData: raw, Processed: false}
	if err := repo.Create(ctx, evt); err != nil {
		t.Fatalf("create: %v", err)
	}
	if got := sc.replay(ctx, evt); !got {
		t.Fatalf("replay should succeed")
	}
	if called != 1 {
		t.Fatalf("handleFn should be called once, got %d", called)
	}
	fresh, _ := repo.GetByID(ctx, evt.ID)
	if !fresh.Processed {
		t.Fatalf("event should be marked processed after replay")
	}
}

func TestScanOnceReplaysStaleBatch(t *testing.T) {
	sc, repo := newRecoveryFixture(t)
	ctx := context.Background()
	sc.handleFn = func(ctx context.Context, job *webhookJob) {
		job.event.Processed = true
		_ = repo.Update(ctx, job.event)
	}
	for i := 0; i < 3; i++ {
		evt := &model.WebhookEvent{Platform: "custom", EventID: "evt_batch_" + time.Now().Format("150405.000000000"), AccountID: "1", RawData: "{}", Processed: false}
		if err := repo.Create(ctx, evt); err != nil {
			t.Fatalf("create: %v", err)
		}
		backdateEvent(t, repo, evt, sc.cooldown+time.Minute)
		time.Sleep(2 * time.Millisecond)
	}
	n := sc.scanOnce(ctx)
	if n != 3 {
		t.Fatalf("expected 3 replayed, got %d", n)
	}
}
