package app

import (
	"context"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/repository"
	"hivemtk-user/internal/service"

	"gorm.io/gorm"
)

func TestJourneyFollowUpForHTTP_DraftOffWithDB(t *testing.T) {
	StopOrderDraftRuntime()
	t.Cleanup(StopOrderDraftRuntime)
	t.Setenv(OrderDraftFlagEnv, "off")
	t.Setenv(SalesTriggerFlagEnv, "off")
	if runtime := InitOrderDraftRuntime(&gorm.DB{}); runtime != nil {
		t.Fatal("草稿关闭时不得装配草稿运行时")
	}
	journey, followup := JourneyFollowUpForHTTP()
	if journey != nil || followup == nil {
		t.Fatalf("有数据库时必须独立装配跟进 HTTP 服务，旅程仍关闭，实际 journey=%p followup=%p", journey, followup)
	}
	_, second := JourneyFollowUpForHTTP()
	if second != followup {
		t.Fatal("HTTP 读取必须复用已装配的持久服务")
	}
	snapshot := GetOrderDraftSnapshot(context.Background())
	if snapshot.Assembled || snapshot.ProducerAttached || snapshot.TriggerAttached || snapshot.TriggerEnabled {
		t.Fatalf("读取跟进不得启用草稿或生产者，实际 %+v", snapshot)
	}
	StopOrderDraftRuntime()
	if _, followup := JourneyFollowUpForHTTP(); followup != nil {
		t.Fatal("停止运行时必须释放跟进 HTTP 服务引用")
	}
}

func TestJourneyFollowUpForHTTP_WithoutDBIsUnavailable(t *testing.T) {
	StopOrderDraftRuntime()
	t.Cleanup(StopOrderDraftRuntime)
	t.Setenv(OrderDraftFlagEnv, "off")
	InitOrderDraftRuntime(nil)
	if _, followup := JourneyFollowUpForHTTP(); followup != nil {
		t.Fatal("没有数据库不得提供临时内存跟进 HTTP 服务")
	}
}

func TestJourneyFollowUpForHTTP_DatabaseRemovalClearsService(t *testing.T) {
	StopOrderDraftRuntime()
	t.Cleanup(StopOrderDraftRuntime)
	t.Setenv(OrderDraftFlagEnv, "off")
	InitOrderDraftRuntime(&gorm.DB{})
	if _, followup := JourneyFollowUpForHTTP(); followup == nil {
		t.Fatal("有数据库时应装配跟进 HTTP 服务")
	}
	InitOrderDraftRuntime(nil)
	if _, followup := JourneyFollowUpForHTTP(); followup != nil {
		t.Fatal("重新装配失去数据库后不得保留过期服务")
	}
}

func TestJourneyFollowUpForHTTP_DraftOffReadsPersistentReminders(t *testing.T) {
	StopOrderDraftRuntime()
	t.Cleanup(StopOrderDraftRuntime)
	t.Setenv(OrderDraftFlagEnv, "off")
	database := testutil.NewTestDB(t, &model.FollowUpReminder{})
	ctx := tenant.WithTenantID(context.Background(), 7)
	producer := service.NewFollowUpServiceWithStore(nil, repository.NewFollowUpReminderRepositoryWithDB(database))
	reminder, err := producer.Schedule(ctx, "customer", "u1", service.ReminderCustom, -time.Minute, nil)
	if err != nil {
		t.Fatal(err)
	}
	InitOrderDraftRuntime(database)
	_, reader := JourneyFollowUpForHTTP()
	if reader == nil {
		t.Fatal("草稿关闭时持久跟进 HTTP 读侧仍必须装配")
	}
	if rows := reader.ListPending(ctx, "u1", 10); len(rows) != 1 || rows[0].ID != reminder.ID {
		t.Fatalf("独立生产链的持久提醒必须可读，实际 %v", rows)
	}
	if rows := reader.ListPending(tenant.WithTenantID(context.Background(), 8), "u1", 10); len(rows) != 0 {
		t.Fatalf("其他租户不得读到提醒，实际 %v", rows)
	}
	if rows := reader.ListPending(ctx, "u2", 10); len(rows) != 0 {
		t.Fatalf("其他负责人不得读到提醒，实际 %v", rows)
	}
	StopOrderDraftRuntime()
	InitOrderDraftRuntime(database)
	_, restarted := JourneyFollowUpForHTTP()
	if rows := restarted.ListOverdue(ctx, "u1"); len(rows) != 1 || rows[0].ID != reminder.ID {
		t.Fatalf("重建 HTTP 读侧后持久提醒仍必须可读，实际 %v", rows)
	}
}
