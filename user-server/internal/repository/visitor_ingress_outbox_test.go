package repository

import (
	"context"
	"errors"
	"testing"
	"time"

	"gorm.io/gorm"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
)

func visitorIngressOutboxTestEvent(eventID string) *model.MessageEvent {
	return &model.MessageEvent{
		EventID:        eventID,
		SessionID:      "sess-outbox-1",
		GroupCode:      string(model.PlatformWebEmbed),
		SenderID:       "visitor-1",
		SenderName:     "访客",
		SenderType:     "user",
		ReceiverID:     "channel-1",
		MsgType:        model.MsgTypeText,
		Content:        "你好",
		ConversationID: "sess-outbox-1",
		Timestamp:      time.Now(),
		Extra:          map[string]any{"account_id": "channel-1", "account_namespace": "channel"},
	}
}

func TestVisitorIngressOutbox_EnqueueIsIdempotentAndClaimIsLeased(t *testing.T) {
	database := testutil.NewTestDB(t, &model.VisitorIngressOutbox{})
	ctx := tenant.OnlyTenant(context.Background(), tenant.DefaultTenantID)
	repo := NewVisitorIngressOutboxRepository(database)
	event := visitorIngressOutboxTestEvent("visitor:sess-outbox-1:42")
	now := time.Now().Truncate(time.Microsecond)

	if err := repo.Enqueue(ctx, event, 3, now); err != nil {
		t.Fatalf("首次入队失败：%v", err)
	}
	if err := repo.Enqueue(ctx, event, 3, now); err != nil {
		t.Fatalf("重复入队必须幂等：%v", err)
	}
	var count int64
	if err := database.WithContext(ctx).Model(&model.VisitorIngressOutbox{}).Count(&count).Error; err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("同一事件只能有一行，实际 %d", count)
	}

	first, err := repo.ClaimDue(ctx, now, time.Minute, 10)
	if err != nil || len(first) != 1 {
		t.Fatalf("首次认领失败：%v %v", first, err)
	}
	if first[0].Attempts != 1 || first[0].Status != model.VisitorIngressOutboxSending || first[0].ClaimToken == "" {
		t.Fatalf("认领必须签发租约并计数：%+v", first[0])
	}
	if again, err := repo.ClaimDue(ctx, now, time.Minute, 10); err != nil || len(again) != 0 {
		t.Fatalf("活租约不得重复认领：%v %v", again, err)
	}

	if n, err := repo.ReclaimExpired(ctx, now.Add(2*time.Minute)); err != nil || n != 1 {
		t.Fatalf("过期租约必须回收：%d %v", n, err)
	}
	second, err := repo.ClaimDue(ctx, now.Add(2*time.Minute), time.Minute, 10)
	if err != nil || len(second) != 1 || second[0].Attempts != 2 {
		t.Fatalf("回收后必须可再次认领：%v %v", second, err)
	}

	retryAt := now.Add(3 * time.Minute)
	if err := repo.ScheduleRetry(ctx, &second[0], retryAt, "总线暂不可用"); err != nil {
		t.Fatalf("记录重试失败：%v", err)
	}
	var retried model.VisitorIngressOutbox
	if err := database.WithContext(ctx).Where("id = ?", second[0].ID).First(&retried).Error; err != nil {
		t.Fatal(err)
	}
	if retried.Status != model.VisitorIngressOutboxRetry || retried.LastError != "总线暂不可用" || !retried.NextAttemptAt.Equal(retryAt) {
		t.Fatalf("重试行状态不对：%+v", retried)
	}

	third, err := repo.ClaimDue(ctx, retryAt, time.Minute, 10)
	if err != nil || len(third) != 1 || third[0].Attempts != 3 {
		t.Fatalf("到期后必须再次认领：%v %v", third, err)
	}
	if err := repo.ScheduleRetry(ctx, &third[0], retryAt.Add(time.Minute), "仍然失败"); err != nil {
		t.Fatalf("记录最后一次重试失败：%v", err)
	}
	var exhausted model.VisitorIngressOutbox
	if err := database.WithContext(ctx).Where("id = ?", third[0].ID).First(&exhausted).Error; err != nil {
		t.Fatal(err)
	}
	if exhausted.Status != model.VisitorIngressOutboxExhausted {
		t.Fatalf("达到最大次数必须转死信，实际 %s", exhausted.Status)
	}
	if exhausted.EventJSON != "{}" {
		t.Fatalf("终态必须清空消息正文，实际 %s", exhausted.EventJSON)
	}
	if rows, err := repo.ClaimDue(ctx, retryAt.Add(time.Hour), time.Minute, 10); err != nil || len(rows) != 0 {
		t.Fatalf("死信不得再被认领：%v %v", rows, err)
	}
}

func TestVisitorIngressOutbox_DeliveryIsFenced(t *testing.T) {
	database := testutil.NewTestDB(t, &model.VisitorIngressOutbox{})
	ctx := tenant.OnlyTenant(context.Background(), tenant.DefaultTenantID)
	repo := NewVisitorIngressOutboxRepository(database)
	now := time.Now()
	event := visitorIngressOutboxTestEvent("visitor:sess-outbox-2:7")
	if err := repo.Enqueue(ctx, event, 3, now); err != nil {
		t.Fatal(err)
	}
	rows, err := repo.ClaimDue(ctx, now, time.Minute, 10)
	if err != nil || len(rows) != 1 {
		t.Fatalf("认领失败：%v %v", rows, err)
	}
	if err := repo.MarkDelivered(ctx, &rows[0], now); err != nil {
		t.Fatalf("结算失败：%v", err)
	}
	var delivered model.VisitorIngressOutbox
	if err := database.WithContext(ctx).Where("id = ?", rows[0].ID).First(&delivered).Error; err != nil {
		t.Fatal(err)
	}
	if delivered.EventJSON != "{}" {
		t.Fatalf("投递成功必须清空消息正文，实际 %s", delivered.EventJSON)
	}
	if err := repo.MarkDelivered(ctx, &rows[0], now); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("重复结算必须被租约栅栏拒绝，实际 %v", err)
	}
	stale := rows[0]
	stale.ClaimToken = "stale-token"
	if err := repo.ScheduleRetry(ctx, &stale, now, "stale"); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("旧令牌不得改写已结算行，实际 %v", err)
	}
	if err := repo.MarkDeliveredByEventID(ctx, event.EventID, now); err != nil {
		t.Fatalf("按事件结算必须幂等：%v", err)
	}
}

func TestVisitorIngressOutbox_TenantScopeIsolation(t *testing.T) {
	database := testutil.NewTestDB(t, &model.VisitorIngressOutbox{})
	ctx := tenant.OnlyTenant(context.Background(), tenant.DefaultTenantID)
	repo := NewVisitorIngressOutboxRepository(database)
	now := time.Now()
	if err := database.Create(&model.VisitorIngressOutbox{
		TenantID: 19, EventID: "visitor:other:1", SessionID: "other-session",
		Status: model.VisitorIngressOutboxPending, MaxAttempts: 3,
		EventJSON: "{}", NextAttemptAt: now,
	}).Error; err != nil {
		t.Fatal(err)
	}
	if rows, err := repo.ClaimDue(ctx, now, time.Minute, 10); err != nil || len(rows) != 0 {
		t.Fatalf("不得认领其他租户的行：%v %v", rows, err)
	}
	if err := repo.Enqueue(ctx, visitorIngressOutboxTestEvent("visitor:sess-outbox-3:1"), 3, now); err != nil {
		t.Fatal(err)
	}
	if rows, err := repo.ClaimDue(ctx, now, time.Minute, 10); err != nil || len(rows) != 1 {
		t.Fatalf("本租户行必须可认领：%v %v", rows, err)
	}
}
