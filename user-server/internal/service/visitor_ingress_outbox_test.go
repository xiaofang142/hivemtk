package service

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"hivemtk-user/internal/cache"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/repository"
)

type fakeVisitorIngressOutboxQueue struct {
	rows         []model.VisitorIngressOutbox
	claimErr     error
	reclaimCount int64
	deliveredIDs []uint64
	retryReasons []string
	retryNextAt  []time.Time
}

func (f *fakeVisitorIngressOutboxQueue) Enqueue(context.Context, *model.MessageEvent, int, time.Time) error {
	return nil
}

func (f *fakeVisitorIngressOutboxQueue) MarkDeliveredByEventID(context.Context, string, time.Time) error {
	return nil
}

func (f *fakeVisitorIngressOutboxQueue) ReclaimExpired(context.Context, time.Time) (int64, error) {
	return f.reclaimCount, nil
}

func (f *fakeVisitorIngressOutboxQueue) ClaimDue(context.Context, time.Time, time.Duration, int) ([]model.VisitorIngressOutbox, error) {
	return f.rows, f.claimErr
}

func (f *fakeVisitorIngressOutboxQueue) MarkDelivered(_ context.Context, row *model.VisitorIngressOutbox, _ time.Time) error {
	f.deliveredIDs = append(f.deliveredIDs, row.ID)
	return nil
}

func (f *fakeVisitorIngressOutboxQueue) ScheduleRetry(_ context.Context, _ *model.VisitorIngressOutbox, nextAt time.Time, reason string) error {
	f.retryReasons = append(f.retryReasons, reason)
	f.retryNextAt = append(f.retryNextAt, nextAt)
	return nil
}

func visitorIngressOutboxWorkerRow(t *testing.T, event *model.MessageEvent, attempts int) model.VisitorIngressOutbox {
	t.Helper()
	payload, err := json.Marshal(event)
	if err != nil {
		t.Fatal(err)
	}
	return model.VisitorIngressOutbox{
		ID: 7, EventID: event.EventID, SessionID: event.SessionID,
		Status: model.VisitorIngressOutboxSending, ClaimToken: "claim-1",
		Attempts: attempts, MaxAttempts: 3, EventJSON: string(payload),
	}
}

func TestVisitorIngressOutboxWorker_ReplaysWithChannelOwnedMarker(t *testing.T) {
	event := &model.MessageEvent{EventID: "visitor:sess-1:42", SessionID: "sess-1", GroupCode: "web_embed", Content: "你好"}
	queue := &fakeVisitorIngressOutboxQueue{rows: []model.VisitorIngressOutbox{visitorIngressOutboxWorkerRow(t, event, 1)}}
	var replayed *model.MessageEvent
	markerPresent := false
	worker := NewVisitorIngressOutboxWorker(queue, func(ctx context.Context, got *model.MessageEvent) error {
		replayed, markerPresent = got, channelOwnsAITrigger(ctx)
		return nil
	})

	delivered, err := worker.RunTenant(tenant.ContextWithDefault(context.Background()))
	if err != nil || delivered != 1 {
		t.Fatalf("重放成功必须结算一行：%d %v", delivered, err)
	}
	if replayed == nil || replayed.EventID != event.EventID || replayed.Content != event.Content {
		t.Fatalf("重放事件与原事件不一致：%+v", replayed)
	}
	if !markerPresent {
		t.Fatal("重放必须带 channel-owned AI 标记：否则同一条访客消息会被中台二次回复")
	}
	if len(queue.deliveredIDs) != 1 || queue.deliveredIDs[0] != 7 || len(queue.retryReasons) != 0 {
		t.Fatalf("结算结果不对：delivered=%v retried=%v", queue.deliveredIDs, queue.retryReasons)
	}
}

func TestVisitorIngressOutboxWorker_SchedulesRetryOnFailureAndPanic(t *testing.T) {
	event := &model.MessageEvent{EventID: "visitor:sess-2:9", SessionID: "sess-2", GroupCode: "web_embed", Content: "你好"}
	cases := []struct {
		name   string
		replay VisitorIngressOutboxReplayer
		want   string
	}{
		{
			name: "归一失败",
			replay: func(context.Context, *model.MessageEvent) error {
				return errors.New("总线写入失败")
			},
			want: "总线写入失败",
		},
		{
			name: "归一 panic",
			replay: func(context.Context, *model.MessageEvent) error {
				panic("nil repo")
			},
			want: "panic",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			queue := &fakeVisitorIngressOutboxQueue{rows: []model.VisitorIngressOutbox{visitorIngressOutboxWorkerRow(t, event, 1)}}
			worker := NewVisitorIngressOutboxWorker(queue, tc.replay)
			delivered, err := worker.RunTenant(tenant.ContextWithDefault(context.Background()))
			if err != nil || delivered != 0 {
				t.Fatalf("失败重放不得计入已结算：%d %v", delivered, err)
			}
			if len(queue.retryReasons) != 1 || !strings.Contains(queue.retryReasons[0], tc.want) {
				t.Fatalf("必须记录重试原因：%v", queue.retryReasons)
			}
			if len(queue.deliveredIDs) != 0 {
				t.Fatalf("失败重放不得结算：%v", queue.deliveredIDs)
			}
			if !queue.retryNextAt[0].After(time.Now()) {
				t.Fatalf("重试时间必须顺延到未来：%v", queue.retryNextAt[0])
			}
		})
	}
}

func TestVisitorIngressOutboxWorker_RejectsMalformedPayload(t *testing.T) {
	queue := &fakeVisitorIngressOutboxQueue{rows: []model.VisitorIngressOutbox{{
		ID: 8, EventID: "visitor:sess-3:1", EventJSON: "{not-json", Attempts: 1, MaxAttempts: 3,
	}}}
	worker := NewVisitorIngressOutboxWorker(queue, func(context.Context, *model.MessageEvent) error {
		t.Fatal("坏载荷不得进入重放")
		return nil
	})
	if _, err := worker.RunTenant(tenant.ContextWithDefault(context.Background())); err != nil {
		t.Fatal(err)
	}
	if len(queue.retryReasons) != 1 || !strings.Contains(queue.retryReasons[0], "解析失败") {
		t.Fatalf("坏载荷必须转重试并记录原因：%v", queue.retryReasons)
	}
}

func TestVisitorIngressOutboxWorker_RequiresDependencies(t *testing.T) {
	worker := NewVisitorIngressOutboxWorker(nil, nil)
	if _, err := worker.RunTenant(tenant.ContextWithDefault(context.Background())); err == nil {
		t.Fatal("缺依赖不得运行")
	}
	if err := worker.Start(nil); err == nil {
		t.Fatal("缺上下文不得启动")
	}
	if err := worker.Stop(nil); err == nil {
		t.Fatal("缺停止上下文必须报错")
	}
}

func TestVisitorIngressOutboxWorker_RecoversFailedIngressExactlyOnce(t *testing.T) {
	database := testutil.NewTestDBOrSkip(t, &model.MessageHub{}, &model.VisitorIngressOutbox{})
	ctx := tenant.ContextWithDefault(context.Background())
	store := repository.NewVisitorIngressOutboxRepository(database)
	ingress := NewInboxIngressService()
	memoryCache := cache.NewMemoryCache()
	defer memoryCache.Close()
	ingress.cache = memoryCache

	event := &model.MessageEvent{
		EventID: "visitor:sess-e2e:42", SessionID: "sess-e2e", GroupCode: "web_embed",
		SenderID: "v-1", SenderName: "访客", SenderType: "user", ReceiverID: "ch-1",
		MsgType: "text", Content: "你好", ConversationID: "sess-e2e",
		Extra:     map[string]any{"account_id": "ch-1", "account_namespace": "channel"},
		Timestamp: time.Now(),
	}
	if err := store.Enqueue(ctx, event, 3, time.Now()); err != nil {
		t.Fatalf("入队失败：%v", err)
	}

	worker := NewVisitorIngressOutboxWorker(store, InboxIngressReplayer(ingress))
	delivered, err := worker.RunTenant(ctx)
	if err != nil || delivered != 1 {
		t.Fatalf("重放必须结算一行：%d %v", delivered, err)
	}

	var count int64
	if err := database.Model(&model.MessageHub{}).Where("msg_id = ?", event.EventID).Count(&count).Error; err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("失败入站必须最终进入 message_hub 且只一次，实际 %d", count)
	}
	var hub model.MessageHub
	if err := database.Where("msg_id = ?", event.EventID).First(&hub).Error; err != nil {
		t.Fatal(err)
	}
	if hub.GroupCode != normalizeServiceGroupCode(string(model.PlatformWebEmbed)) || hub.Direction != "inbound" || hub.Content != event.Content {
		t.Fatalf("重放落库内容不对：%+v", hub)
	}

	if delivered, err := worker.RunTenant(ctx); err != nil || delivered != 0 {
		t.Fatalf("已结算事件不得再次重放：%d %v", delivered, err)
	}
	if err := database.Model(&model.MessageHub{}).Where("msg_id = ?", event.EventID).Count(&count).Error; err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("重复重放不得复制消息，实际 %d", count)
	}
}

func TestVisitorIngressOutboxBackoff_GrowsAndCaps(t *testing.T) {
	if got := visitorIngressOutboxBackoff(1); got != visitorIngressOutboxRetryBase {
		t.Fatalf("首次退避 = %s，期望 %s", got, visitorIngressOutboxRetryBase)
	}
	if got := visitorIngressOutboxBackoff(2); got != 2*visitorIngressOutboxRetryBase {
		t.Fatalf("第二次退避 = %s，期望 %s", got, 2*visitorIngressOutboxRetryBase)
	}
	if got := visitorIngressOutboxBackoff(100); got != visitorIngressOutboxRetryCap {
		t.Fatalf("退避必须有上限：%s", got)
	}
}
