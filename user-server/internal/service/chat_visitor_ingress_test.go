package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"hivemtk-user/internal/model"
)

type fakeVisitorIngressOutbox struct {
	enqueuedEvents    []*model.MessageEvent
	deliveredEventIDs []string
	enqueueErr        error
	deliverErr        error
}

func (f *fakeVisitorIngressOutbox) Enqueue(_ context.Context, event *model.MessageEvent, _ int, _ time.Time) error {
	f.enqueuedEvents = append(f.enqueuedEvents, event)
	return f.enqueueErr
}

func (f *fakeVisitorIngressOutbox) MarkDeliveredByEventID(_ context.Context, eventID string, _ time.Time) error {
	f.deliveredEventIDs = append(f.deliveredEventIDs, eventID)
	return f.deliverErr
}

func (f *fakeVisitorIngressOutbox) ReclaimExpired(context.Context, time.Time) (int64, error) {
	return 0, nil
}

func (f *fakeVisitorIngressOutbox) ClaimDue(context.Context, time.Time, time.Duration, int) ([]model.VisitorIngressOutbox, error) {
	return nil, nil
}

func (f *fakeVisitorIngressOutbox) MarkDelivered(context.Context, *model.VisitorIngressOutbox, time.Time) error {
	return nil
}

func (f *fakeVisitorIngressOutbox) ScheduleRetry(context.Context, *model.VisitorIngressOutbox, time.Time, string) error {
	return nil
}

func TestVisitorReportToMessageBus(t *testing.T) {
	svc := &VisitorChatService{}
	var got *model.MessageEvent
	var gotCtx context.Context
	svc.SetIngressHandler(func(ctx context.Context, event *model.MessageEvent) error {
		gotCtx, got = ctx, event
		return nil
	})
	now := time.Now()
	svc.reportToMessageBus(context.Background(),
		&VisitorSendMessageRequest{VisitorID: "v-1", Content: "你好", ChannelID: "ch-1"},
		&model.CustomerSession{SessionID: "sess-1", AccountID: "ch-1", UserName: "访客"},
		&model.SessionMessage{ID: 42, CreatedAt: now},
		model.MessageTypeText,
	)
	if got == nil {
		t.Fatal("ingress handler 未被调用：web_embed 入站仍绕开消息总线")
	}
	if got.GroupCode != string(model.PlatformWebEmbed) {
		t.Errorf("channel=%q，期望 %q", got.GroupCode, model.PlatformWebEmbed)
	}
	if got.EventID != "visitor:sess-1:42" || got.SessionID != "sess-1" || got.ConversationID != "sess-1" {
		t.Errorf("身份字段不对: event=%q session=%q conv=%q", got.EventID, got.SessionID, got.ConversationID)
	}
	if got.SenderID != "v-1" || got.Content != "你好" || got.MsgType != "text" {
		t.Errorf("载荷字段不对: sender=%q content=%q type=%q", got.SenderID, got.Content, got.MsgType)
	}
	if !channelOwnsAITrigger(gotCtx) {
		t.Error("网页客服入站未带 channel-owned AI 标记：中台会二次回复访客")
	}

	empty := &VisitorChatService{}
	empty.reportToMessageBus(context.Background(), &VisitorSendMessageRequest{}, &model.CustomerSession{}, &model.SessionMessage{}, model.MessageTypeText)
}

func TestVisitorReportToMessageBus_PersistsBeforeIngressAndSettlesOnSuccess(t *testing.T) {
	store := &fakeVisitorIngressOutbox{}
	svc := &VisitorChatService{}
	svc.SetIngressOutbox(store)
	svc.SetIngressHandler(func(context.Context, *model.MessageEvent) error {
		if len(store.enqueuedEvents) != 1 {
			t.Error("持久重试必须在入站归一之前落行：否则归一途中退出的事件会丢失")
		}
		return nil
	})

	pending := svc.reportToMessageBus(context.Background(),
		&VisitorSendMessageRequest{VisitorID: "v-1", Content: "你好", ChannelID: "ch-1"},
		&model.CustomerSession{SessionID: "sess-1", AccountID: "ch-1", UserName: "访客"},
		&model.SessionMessage{ID: 42, CreatedAt: time.Now()},
		model.MessageTypeText,
	)
	if pending {
		t.Fatal("归一成功不得标记待投递")
	}
	if len(store.enqueuedEvents) != 1 || store.enqueuedEvents[0].EventID != "visitor:sess-1:42" {
		t.Fatalf("入队事件不对：%+v", store.enqueuedEvents)
	}
	if len(store.deliveredEventIDs) != 1 || store.deliveredEventIDs[0] != "visitor:sess-1:42" {
		t.Fatalf("归一成功后必须结算 outbox：%v", store.deliveredEventIDs)
	}
}

func TestVisitorReportToMessageBus_LeavesPendingWhenIngressFails(t *testing.T) {
	store := &fakeVisitorIngressOutbox{}
	svc := &VisitorChatService{}
	svc.SetIngressOutbox(store)
	svc.SetIngressHandler(func(context.Context, *model.MessageEvent) error {
		return errors.New("总线不可用")
	})

	pending := svc.reportToMessageBus(context.Background(),
		&VisitorSendMessageRequest{VisitorID: "v-1", Content: "你好", ChannelID: "ch-1"},
		&model.CustomerSession{SessionID: "sess-1", AccountID: "ch-1", UserName: "访客"},
		&model.SessionMessage{ID: 42, CreatedAt: time.Now()},
		model.MessageTypeText,
	)
	if !pending {
		t.Fatal("归一失败必须向访客暴露待投递状态，而不是静默成功")
	}
	if len(store.enqueuedEvents) != 1 {
		t.Fatalf("归一失败必须保留持久重试行：%+v", store.enqueuedEvents)
	}
	if len(store.deliveredEventIDs) != 0 {
		t.Fatalf("归一失败不得结算 outbox：%v", store.deliveredEventIDs)
	}
}

func TestVisitorReportToMessageBus_EnqueueAndIngressFailureIsNotPending(t *testing.T) {
	store := &fakeVisitorIngressOutbox{enqueueErr: errors.New("outbox 不可写")}
	svc := &VisitorChatService{}
	svc.SetIngressOutbox(store)
	svc.SetIngressHandler(func(context.Context, *model.MessageEvent) error {
		return errors.New("总线不可用")
	})

	pending := svc.reportToMessageBus(context.Background(),
		&VisitorSendMessageRequest{VisitorID: "v-1", Content: "你好", ChannelID: "ch-1"},
		&model.CustomerSession{SessionID: "sess-1", AccountID: "ch-1", UserName: "访客"},
		&model.SessionMessage{ID: 42, CreatedAt: time.Now()},
		model.MessageTypeText,
	)
	if pending {
		t.Fatal("outbox 入队失败且归一失败时不得承诺待投递：没有任何持久重试")
	}
	if len(store.enqueuedEvents) != 1 || len(store.deliveredEventIDs) != 0 {
		t.Fatalf("失败路径不得结算 outbox：enqueued=%d delivered=%v", len(store.enqueuedEvents), store.deliveredEventIDs)
	}
}

func TestVisitorReportToMessageBus_EnqueueFailureStillAttemptsIngress(t *testing.T) {
	store := &fakeVisitorIngressOutbox{enqueueErr: errors.New("outbox 不可写")}
	svc := &VisitorChatService{}
	svc.SetIngressOutbox(store)
	ingressCalled := false
	svc.SetIngressHandler(func(context.Context, *model.MessageEvent) error {
		ingressCalled = true
		return nil
	})

	pending := svc.reportToMessageBus(context.Background(),
		&VisitorSendMessageRequest{VisitorID: "v-1", Content: "你好", ChannelID: "ch-1"},
		&model.CustomerSession{SessionID: "sess-1", AccountID: "ch-1", UserName: "访客"},
		&model.SessionMessage{ID: 42, CreatedAt: time.Now()},
		model.MessageTypeText,
	)
	if pending {
		t.Fatal("归一成功时即使 outbox 写失败也不得标记待投递")
	}
	if !ingressCalled {
		t.Fatal("outbox 写失败不能阻断正常入站归一")
	}
}
