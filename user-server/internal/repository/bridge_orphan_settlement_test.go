// bridge_orphan_settlement_test.go 孤儿出站结算的写时判定（F-S014-03）。
//
// 取号（SELECT）与落终态（UPDATE）之间没有行锁：外连接可空侧不接受 FOR UPDATE，
// 桥端完全可能在这个窗口里认领并投递成功。若 UPDATE 不重判 status，就会把一条
// 已经 delivered 的消息改成 failed（sent_at 还留着），回执台账报「没送到」而
// 客户实际已收到。这里用 GORM 更新回调把「桥端投递」精确插进 SELECT 与 UPDATE
// 之间，钉住写时谓词。
package repository

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/testutil"

	"gorm.io/gorm"
)

func seedOrphanHubRow(t *testing.T, database *gorm.DB, msgID, account, status string, age time.Duration) uint {
	t.Helper()
	row := &model.MessageHub{
		GroupCode:      "telegram",
		MsgID:          msgID,
		Direction:      "outbound",
		AccountID:      account,
		Status:         status,
		MsgType:        "text",
		ConversationID: "conv-" + msgID,
		CreatedAt:      time.Now().Add(-age),
	}
	if err := database.WithContext(context.Background()).Create(row).Error; err != nil {
		t.Fatalf("造 message_hub 行失败 msg=%s: %v", msgID, err)
	}
	return row.ID
}

func readHubOutbound(t *testing.T, database *gorm.DB, id uint) (status, pushError string, claimedAt *time.Time, sentAt time.Time) {
	t.Helper()
	var got struct {
		Status    string
		PushError string
		ClaimedAt *time.Time
		SentAt    time.Time
	}
	if err := database.WithContext(context.Background()).Model(&model.MessageHub{}).
		Where("id = ?", id).Select("status, push_error, claimed_at, sent_at").Scan(&got).Error; err != nil {
		t.Fatalf("回读 message_hub 行 %d 失败: %v", id, err)
	}
	return got.Status, got.PushError, got.ClaimedAt, got.SentAt
}

// TestSettleOrphanOutboundDoesNotFlipDeliveredRow 结算必须在写的这一刻重判
// status/deleted_at：已经被桥端投递成功的行保持 delivered，且不计入 affected。
func TestSettleOrphanOutboundDoesNotFlipDeliveredRow(t *testing.T) {
	database := testutil.NewTestDB(t, &model.MessageHub{}, &model.BridgeAccount{})
	repo := NewBridgeOfflineReplayRepositoryWithDB(database)
	ctx := context.Background()

	const account = "acc-race"
	const reason = "桥接账号离线超时"
	deliveredID := seedOrphanHubRow(t, database, "msg-delivered", account, "pending", 2*time.Hour)
	pendingID := seedOrphanHubRow(t, database, "msg-pending", account, "pending", 2*time.Hour)
	// 认领后未回写的遗弃行：结算必须清 claimed_at。
	if err := database.WithContext(ctx).
		Exec("UPDATE message_hub SET claimed_at = now() WHERE id = ?", pendingID).Error; err != nil {
		t.Fatalf("造 claimed_at 失败: %v", err)
	}

	groups, err := repo.ListOrphanOutboundGroups(ctx, []string{"telegram"}, 30*time.Second)
	if err != nil {
		t.Fatalf("ListOrphanOutboundGroups: %v", err)
	}
	if len(groups) != 1 || groups[0].GroupCode != "telegram" || groups[0].AccountID != account || groups[0].Rows != 2 {
		t.Fatalf("孤儿分组=%+v，want telegram/%s 共 2 行", groups, account)
	}

	// 精确插入竞态窗口：结算的 SELECT 已经取到 id，UPDATE 尚未发出时，
	// 桥端把其中一条认领并投递成功。
	var flipped int32
	callback := "test:settle-orphan-delivery-race"
	if err := database.Callback().Update().Before("gorm:update").Register(callback, func(tx *gorm.DB) {
		if tx.Statement.Table != "message_hub" || atomic.SwapInt32(&flipped, 1) == 1 {
			return
		}
		if err := database.WithContext(context.Background()).
			Exec("UPDATE message_hub SET status = 'delivered', sent_at = now() WHERE id = ?", deliveredID).Error; err != nil {
			t.Errorf("模拟桥端投递失败: %v", err)
		}
	}); err != nil {
		t.Fatalf("注册竞态回调失败: %v", err)
	}
	t.Cleanup(func() { _ = database.Callback().Update().Remove(callback) })

	affected, err := repo.SettleOrphanOutbound(ctx, groups, 30*time.Second, reason, 100)
	if err != nil {
		t.Fatalf("SettleOrphanOutbound: %v", err)
	}
	if affected != 1 {
		t.Errorf("affected=%d，want 1：已 delivered 的行不得再被结算（写侧缺 status 谓词）", affected)
	}

	status, pushErr, _, sentAt := readHubOutbound(t, database, deliveredID)
	if status != "delivered" {
		t.Errorf("已投递行被改成 status=%q（want delivered）：结算覆盖了终态", status)
	}
	if pushErr != "" {
		t.Errorf("已投递行被写入 push_error=%q：失败原因污染了成功回执", pushErr)
	}
	if sentAt.IsZero() {
		t.Error("模拟投递应留下 sent_at：竞态用例没有真正模拟出「已投递」")
	}

	var claimedAt *time.Time
	status, pushErr, claimedAt, sentAt = readHubOutbound(t, database, pendingID)
	if status != "failed" || pushErr != reason {
		t.Errorf("真孤儿行 status=%q push_error=%q，want failed/%q", status, pushErr, reason)
	}
	if claimedAt != nil {
		t.Errorf("结算应清空 claimed_at，实际仍为 %v", claimedAt)
	}
	if !sentAt.IsZero() {
		t.Error("结算不得写 sent_at（与 exhaustOutbound 同规格）")
	}

	// 第二轮：已无候选，affected 必须归零（结算幂等，不重复记账）。
	affected, err = repo.SettleOrphanOutbound(ctx, groups, 30*time.Second, reason, 100)
	if err != nil {
		t.Fatalf("第二轮 SettleOrphanOutbound: %v", err)
	}
	if affected != 0 {
		t.Errorf("第二轮 affected=%d，want 0", affected)
	}
}
