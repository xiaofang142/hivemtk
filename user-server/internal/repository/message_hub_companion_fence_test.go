package repository

import (
	"context"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
)

func TestCompanionBatchAck_RequiresEachMessageLease(t *testing.T) {
	lease := time.Now().UTC().Truncate(time.Microsecond)
	otherLease := lease.Add(-time.Second)
	for _, tc := range []struct {
		name   string
		fences map[string]time.Time
		want   map[string]bool
	}{
		{"交换租约", map[string]time.Time{"first": otherLease, "second": lease}, map[string]bool{}},
		{"共享租约缺少第二条栅栏", map[string]time.Time{"first": lease}, map[string]bool{"first": true}},
		{"批次外租约不能授权", map[string]time.Time{"outside": lease}, map[string]bool{}},
		{"逐条匹配", map[string]time.Time{"first": lease, "second": otherLease}, map[string]bool{"first": true, "second": true}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			database := testutil.NewTestDB(t, &model.MessageHub{})
			secondLease := otherLease
			if tc.name == "共享租约缺少第二条栅栏" {
				secondLease = lease
			}
			for _, row := range []model.MessageHub{
				{GroupCode: "wechat", AccountID: "account", ConversationID: "conversation", MsgID: "first", Direction: "outbound", Status: "inflight", ClaimedAt: &lease},
				{GroupCode: "wechat", AccountID: "account", ConversationID: "conversation", MsgID: "second", Direction: "outbound", Status: "inflight", ClaimedAt: &secondLease},
				{GroupCode: "wechat", AccountID: "another", ConversationID: "another-conversation", MsgID: "first", Direction: "outbound", Status: "inflight", ClaimedAt: &lease},
				{GroupCode: "douyin", AccountID: "account", ConversationID: "conversation", MsgID: "first", Direction: "outbound", Status: "inflight", ClaimedAt: &lease},
			} {
				if err := database.Create(&row).Error; err != nil {
					t.Fatal(err)
				}
			}
			repo := NewMessageHubRepositoryWithDB(database)
			ids, affected, err := repo.AckOutboundDeliveredBatchReturningWithStatusFenced(context.Background(), "wechat", "account", "", model.BridgeAckStatusDelivered, []string{"first", "second", "first"}, tc.fences)
			if err != nil || affected != int64(len(tc.want)) || len(ids) != len(tc.want) {
				t.Fatalf("应仅确认消息与租约均匹配的行：ids=%v affected=%d want=%v err=%v", ids, affected, tc.want, err)
			}
			var rows []model.MessageHub
			if err := database.Find(&rows).Error; err != nil {
				t.Fatal(err)
			}
			for _, row := range rows {
				want := "inflight"
				if row.GroupCode == "wechat_official" && row.AccountID == "account" && tc.want[row.MsgID] {
					want = model.BridgeAckStatusDelivered
				}
				if row.Status != want {
					t.Errorf("消息 %s/%s/%s 状态=%s，期望 %s", row.GroupCode, row.AccountID, row.MsgID, row.Status, want)
				}
			}
		})
	}
}

func TestCompanionReclaim_PreservesFreshLeaseOnOldMessage(t *testing.T) {
	database := testutil.NewTestDB(t, &model.MessageHub{})
	repo := NewMessageHubRepositoryWithDB(database)
	lease := time.Now().UTC().Truncate(time.Microsecond)
	row := model.MessageHub{GroupCode: "wechat", AccountID: "account", ConversationID: "conversation", MsgID: "old-fresh-lease", Direction: "outbound", Status: "inflight", ClaimedAt: &lease, PushAttempts: 1}
	row.CreatedAt = lease.Add(-8 * 24 * time.Hour)
	if err := database.Create(&row).Error; err != nil {
		t.Fatal(err)
	}
	reclaimed, exhausted, aged, err := repo.ReclaimOutboundSweep(tenant.WithTenantID(context.Background(), row.TenantID), 30*time.Second, 7*24*time.Hour)
	if err != nil || reclaimed != 0 || exhausted != 0 || aged != 0 {
		t.Fatalf("活跃租约不得被年龄过期：reclaimed=%d exhausted=%d aged=%d err=%v", reclaimed, exhausted, aged, err)
	}
	var got model.MessageHub
	if err := database.First(&got, row.ID).Error; err != nil {
		t.Fatal(err)
	}
	if got.Status != "inflight" || got.ClaimedAt == nil || !got.ClaimedAt.Equal(lease) {
		t.Fatalf("活跃租约状态遭修改：status=%s claimed_at=%v", got.Status, got.ClaimedAt)
	}
	ids, affected, err := repo.AckOutboundDeliveredBatchReturningWithStatusFenced(context.Background(), "wechat", "account", "conversation", model.BridgeAckStatusDelivered, []string{row.MsgID}, map[string]time.Time{row.MsgID: lease})
	if err != nil || affected != 1 || len(ids) != 1 {
		t.Fatalf("活跃租约持有者应可确认：ids=%v affected=%d err=%v", ids, affected, err)
	}
}
