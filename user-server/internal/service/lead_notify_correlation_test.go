package service

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/repository"
)

type leadNotifyCorrelationNotifier struct {
	calls []model.Notification
	err   error
}

func (n *leadNotifyCorrelationNotifier) Create(_ context.Context, notice *model.Notification) error {
	n.calls = append(n.calls, *notice)
	return n.err
}

func installLeadNotifyCorrelationNotifier(t *testing.T, notifier BusinessNotifier, hook func(context.Context, *model.Notification)) {
	t.Helper()
	previousNotifier := GlobalNotifier()
	previousHook, _ := leadMiningExternalDispatchHook.Load().(func(context.Context, *model.Notification))
	SetGlobalNotifier(notifier)
	RegisterLeadMiningExternalDispatchHook(hook)
	t.Cleanup(func() {
		SetGlobalNotifier(previousNotifier)
		RegisterLeadMiningExternalDispatchHook(previousHook)
	})
}

func newLeadNotifyCorrelationIntent() *model.LeadNotifyOutbox {
	return &model.LeadNotifyOutbox{
		TenantID: 11, ID: 9007199254740993, IdempotencyKey: "correlation-idempotency",
		ClueID: "clue-correlation", EventID: "event-correlation", CustomerID: "customer-correlation",
		GroupCode: model.LeadNotifyChannelInApp, Recipient: " 42 ",
		RouteID: "route-correlation", RouteScope: "tenant", AccountID: 73,
		Title: "发现新线索（已归档）", Content: "客户=customer-correlation 线索=clue-correlation 渠道=test 摘要=采购需求",
		Link: "/lead-mining", MaskPolicy: "correlation-mask-policy",
		Status: model.LeadNotifyStatusSending, Attempts: 2, MaxAttempts: 6,
		ClaimToken: "correlation-claim", NextAttemptAt: time.Now().UTC(),
	}
}

func assertLeadNotifyCorrelationMetadata(t *testing.T, raw string, item *model.LeadNotifyOutbox) {
	t.Helper()
	var fields map[string]json.RawMessage
	if err := json.Unmarshal([]byte(raw), &fields); err != nil {
		t.Fatalf("通知关联信息不是有效 JSON: %v; metadata=%q", err, raw)
	}
	if len(fields) != 4 {
		t.Fatalf("通知关联信息必须恰好包含四个字段: %s", raw)
	}
	for _, key := range []string{"schema_version", "outbox_id", "clue_id", "event_id"} {
		if _, ok := fields[key]; !ok {
			t.Fatalf("通知关联信息缺少字段 %q: %s", key, raw)
		}
		if string(fields[key]) == "null" {
			t.Fatalf("通知关联字段 %q 不得为 null: %s", key, raw)
		}
	}
	var metadata struct {
		SchemaVersion string `json:"schema_version"`
		OutboxID      uint64 `json:"outbox_id"`
		ClueID        string `json:"clue_id"`
		EventID       string `json:"event_id"`
	}
	if err := json.Unmarshal([]byte(raw), &metadata); err != nil {
		t.Fatalf("通知关联字段类型不正确: %v; metadata=%s", err, raw)
	}
	if metadata.SchemaVersion != "hivemtk.lead_notify.v1" || metadata.OutboxID != item.ID || metadata.ClueID != item.ClueID || metadata.EventID != item.EventID {
		t.Fatalf("通知关联标识发生变化: metadata=%+v; 预期 outbox=%d clue=%q event=%q", metadata, item.ID, item.ClueID, item.EventID)
	}
}

func TestDefaultLeadNotifySenderCorrelationMetadata(t *testing.T) {
	cases := []struct {
		name    string
		outbox  uint64
		clueID  string
		eventID string
	}{
		{name: "distinct_event_and_clue", outbox: 9007199254740993, clueID: "clue-correlation", eventID: "event-correlation"},
		{name: "upstream_event_fallback", outbox: 42, clueID: "clue-fallback", eventID: "clue-fallback"},
		{name: "escaped_identifiers", outbox: 43, clueID: "线索\"\\\n", eventID: "事件\"\\\n"},
		{name: "full_uint64", outbox: ^uint64(0), clueID: "clue-large-id", eventID: "event-large-id"},
		{name: "legacy_empty_identifiers", outbox: 0, clueID: "", eventID: ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			notifier := &leadNotifyCorrelationNotifier{}
			var dispatched []model.Notification
			installLeadNotifyCorrelationNotifier(t, notifier, func(_ context.Context, notice *model.Notification) {
				dispatched = append(dispatched, *notice)
			})
			item := newLeadNotifyCorrelationIntent()
			item.ID, item.ClueID, item.EventID = tc.outbox, tc.clueID, tc.eventID
			before := *item
			if err := (defaultLeadNotifySender{}).Send(context.Background(), item); err != nil {
				t.Fatalf("站内通知发送失败: %v", err)
			}
			if len(notifier.calls) != 1 || len(dispatched) != 1 {
				t.Fatalf("发送成功必须恰好写入并触发分发各一次: creates=%d dispatches=%d", len(notifier.calls), len(dispatched))
			}
			notice := notifier.calls[0]
			want := model.Notification{
				UserID: 42, Type: model.NotificationTypeLeadDiscovered,
				Title: item.Title, Content: item.Content, Link: item.Link,
				Source: model.NotificationSourceLocal, Level: model.NotificationLevelInfo,
				Metadata: notice.Metadata,
			}
			if notice != want {
				t.Errorf("通知既有字段发生变化: 实际=%+v 预期=%+v", notice, want)
			}
			if dispatched[0] != notice {
				t.Errorf("外部分发钩子未收到已写入的通知: %+v", dispatched[0])
			}
			if *item != before {
				t.Errorf("发送器修改了持久化意图: 实际=%+v 预期=%+v", *item, before)
			}
			assertLeadNotifyCorrelationMetadata(t, notice.Metadata, item)
		})
	}
}

func TestDefaultLeadNotifySenderCorrelationMetadataPersists(t *testing.T) {
	previousMode := tenant.CurrentMode()
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() { tenant.SetMode(previousMode) })
	ctx := tenant.WithTenantID(context.Background(), 11)
	db := testutil.NewTestDB(t, &model.Notification{}, &model.LeadNotifyOutbox{})
	item := newLeadNotifyCorrelationIntent()
	item.ID = 0
	if err := db.WithContext(ctx).Create(item).Error; err != nil {
		t.Fatalf("通知意图持久化失败: %v", err)
	}
	var savedIntent model.LeadNotifyOutbox
	if err := db.WithContext(ctx).First(&savedIntent, item.ID).Error; err != nil {
		t.Fatalf("重新读取通知意图失败: %v", err)
	}
	if savedIntent.ID == 0 {
		t.Fatal("持久化意图必须具有数据库标识")
	}
	notifications := repository.NewNotificationRepositoryWithDB(db)
	notifier := &NotificationService{repo: notifications}
	var dispatched []model.Notification
	installLeadNotifyCorrelationNotifier(t, notifier, func(_ context.Context, notice *model.Notification) {
		dispatched = append(dispatched, *notice)
	})
	if err := (defaultLeadNotifySender{}).Send(ctx, &savedIntent); err != nil {
		t.Fatalf("发送持久化通知意图失败: %v", err)
	}
	listed, err := notifications.List(ctx, repository.NotificationListQuery{UserID: 42, Page: 1, Size: 10})
	if err != nil {
		t.Fatalf("读取已保存通知失败: %v", err)
	}
	if listed.Total != 1 || len(listed.List) != 1 {
		t.Fatalf("预期恰好保存一条通知: total=%d rows=%d", listed.Total, len(listed.List))
	}
	notice := listed.List[0]
	if notice.ID == 0 || notice.CreatedAt.IsZero() || notice.UpdatedAt.IsZero() {
		t.Fatalf("已保存通知缺少数据库标识或时间戳: %+v", notice)
	}
	want := model.Notification{
		TenantID: 11, ID: notice.ID, UserID: 42, Type: model.NotificationTypeLeadDiscovered,
		Title: savedIntent.Title, Content: savedIntent.Content, Link: savedIntent.Link,
		Source: model.NotificationSourceLocal, Level: model.NotificationLevelInfo,
		Metadata: notice.Metadata, CreatedAt: notice.CreatedAt, UpdatedAt: notice.UpdatedAt,
	}
	if notice != want {
		t.Errorf("已保存通知的既有字段发生变化: 实际=%+v 预期=%+v", notice, want)
	}
	if len(dispatched) != 1 || dispatched[0].ID != notice.ID || dispatched[0].Metadata != notice.Metadata {
		t.Errorf("持久化成功后未分发已保存的通知: %+v", dispatched)
	}
	assertLeadNotifyCorrelationMetadata(t, notice.Metadata, &savedIntent)
}

func TestDefaultLeadNotifySenderCorrelationWriteFailure(t *testing.T) {
	notifier := &leadNotifyCorrelationNotifier{err: errors.New("模拟通知写入失败")}
	dispatches := 0
	installLeadNotifyCorrelationNotifier(t, notifier, func(context.Context, *model.Notification) { dispatches++ })
	err := (defaultLeadNotifySender{}).Send(context.Background(), newLeadNotifyCorrelationIntent())
	if err == nil || err.Error() != "站内通知写入失败" {
		t.Fatalf("写入失败的错误语义发生变化: %v", err)
	}
	if len(notifier.calls) != 1 || dispatches != 0 {
		t.Fatalf("写入失败必须仅尝试一次且不触发分发: creates=%d dispatches=%d", len(notifier.calls), dispatches)
	}
}

func TestDefaultLeadNotifySenderCorrelationUnavailableNotifier(t *testing.T) {
	dispatches := 0
	installLeadNotifyCorrelationNotifier(t, nil, func(context.Context, *model.Notification) { dispatches++ })
	err := (defaultLeadNotifySender{}).Send(context.Background(), newLeadNotifyCorrelationIntent())
	if err == nil || err.Error() != "站内通知写入失败" {
		t.Fatalf("通知器不可用的错误语义发生变化: %v", err)
	}
	if dispatches != 0 {
		t.Fatalf("通知器不可用时仍触发了 %d 次分发", dispatches)
	}
}

func TestDefaultLeadNotifySenderCorrelationInvalidRecipient(t *testing.T) {
	for _, recipient := range []string{"", " \t", "0", "-1", "agent_54", "18446744073709551616"} {
		t.Run(recipient, func(t *testing.T) {
			notifier := &leadNotifyCorrelationNotifier{}
			dispatches := 0
			installLeadNotifyCorrelationNotifier(t, notifier, func(context.Context, *model.Notification) { dispatches++ })
			item := newLeadNotifyCorrelationIntent()
			item.Recipient = recipient
			err := (defaultLeadNotifySender{}).Send(context.Background(), item)
			if err == nil || err.Error() != "站内通知收件人非法" {
				t.Fatalf("非法收件人 %q 的错误语义发生变化: %v", recipient, err)
			}
			if len(notifier.calls) != 0 || dispatches != 0 {
				t.Fatalf("非法收件人进入了通知写入或分发: creates=%d dispatches=%d", len(notifier.calls), dispatches)
			}
		})
	}
}

func TestDefaultLeadNotifySenderCorrelationNilIntent(t *testing.T) {
	notifier := &leadNotifyCorrelationNotifier{}
	dispatches := 0
	installLeadNotifyCorrelationNotifier(t, notifier, func(context.Context, *model.Notification) { dispatches++ })
	err := (defaultLeadNotifySender{}).Send(context.Background(), nil)
	if err == nil || err.Error() != "nil notification intent" {
		t.Fatalf("空意图的错误语义发生变化: %v", err)
	}
	if len(notifier.calls) != 0 || dispatches != 0 {
		t.Fatalf("空意图进入了通知写入或分发: creates=%d dispatches=%d", len(notifier.calls), dispatches)
	}
}
