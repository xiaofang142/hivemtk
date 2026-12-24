package repository

import (
	"context"
	"errors"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"

	"gorm.io/gorm"
)

func TestAgentQualityReceiptFirstWriteWinsAndRollbackIsAtomic(t *testing.T) {
	ctx := tenant.OnlyTenant(context.Background(), 7)
	database := testutil.NewTestDB(t, &model.MessageHub{}, &model.AgentQualityReceipt{}).WithContext(ctx)
	firstReceived := time.Unix(1700000000, 0).UTC()
	hub := model.MessageHub{TenantID: 7, GroupCode: "wecom", AccountID: "42", MsgID: "quality-1", Direction: "inbound", CreatedAt: firstReceived}
	if err := database.Create(&hub).Error; err != nil {
		t.Fatal(err)
	}
	repository := NewAgentQualityReceiptRepository(database)
	receipt := model.AgentQualityReceipt{TenantID: 7, Module: "lead", AccountID: 42, GroupCode: "wecom", Eligibility: "eligible", Reason: "trusted", InitialPartition: "fresh", Partition: "fresh", ReceivedAt: firstReceived, EffectStatus: "none"}
	if err := database.Transaction(func(tx *gorm.DB) error {
		return repository.RecordTx(ctx, tx, &hub, []model.AgentQualityReceipt{receipt})
	}); err != nil {
		t.Fatal(err)
	}
	receipt.ReceivedAt = firstReceived.Add(time.Minute)
	if err := database.Transaction(func(tx *gorm.DB) error {
		return repository.RecordTx(ctx, tx, &hub, []model.AgentQualityReceipt{receipt})
	}); err != nil {
		t.Fatal(err)
	}
	var persisted model.AgentQualityReceipt
	if err := database.First(&persisted, "tenant_id = ? AND hub_id = ? AND module = ?", 7, hub.ID, "lead").Error; err != nil || !persisted.ReceivedAt.Equal(firstReceived) {
		t.Fatalf("重复登记改变首次时间: %+v %v", persisted, err)
	}
	failedHub := model.MessageHub{TenantID: 7, GroupCode: "wecom", AccountID: "42", MsgID: "quality-2", Direction: "inbound", CreatedAt: firstReceived.Add(time.Second)}
	invalid := receipt
	invalid.Eligibility = "invalid"
	err := database.Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(&failedHub).Error; err != nil {
			return err
		}
		return repository.RecordTx(ctx, tx, &failedHub, []model.AgentQualityReceipt{invalid})
	})
	if err == nil {
		t.Fatal("非法资格没有中止入站事务")
	}
	var count int64
	if err := database.Model(&model.MessageHub{}).Where("msg_id = ?", failedHub.MsgID).Count(&count).Error; err != nil || count != 0 {
		t.Fatalf("收据失败后消息仍被提交 count=%d err=%v", count, err)
	}
	if err := database.Model(&model.AgentQualityReceipt{}).Where("hub_id = ?", failedHub.ID).Count(&count).Error; err != nil || count != 0 {
		t.Fatalf("收据失败后仍有快照 count=%d err=%v", count, err)
	}
	if !errors.Is(err, ErrAgentQualityReceiptInvalid) {
		t.Fatalf("期望拒绝无效收据，得到 %v", err)
	}
}
