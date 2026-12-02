package service

import (
	"context"
	"testing"
	"time"

	"hivemtk-user/internal/dto"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/repository"
)

func outboundAckClaim(t *testing.T, row *model.MessageHub) dto.BridgeOutboundClaim {
	t.Helper()
	if row == nil || row.ClaimedAt == nil {
		t.Fatal("已认领行必须带完整租约")
	}
	return dto.BridgeOutboundClaim{TenantID: row.TenantID, Platform: row.Platform, AccountID: row.AccountID, MsgID: row.MsgID, ConversationID: row.ConversationID, ClaimedAt: *row.ClaimedAt, PushAttempts: row.PushAttempts}
}

func commitOutboundAckItems(t *testing.T, svc *InboxIngressService, ctx context.Context, rows ...*model.MessageHub) []dto.BridgeOutboundAckItem {
	t.Helper()
	items := make([]dto.BridgeOutboundAckItem, 0, len(rows))
	for _, row := range rows {
		claim := outboundAckClaim(t, row)
		if err := svc.CommitOutboundClaim(ctx, row.Platform, row.AccountID, claim); err != nil {
			t.Fatalf("当前租约应获得唯一提交许可：%v", err)
		}
		items = append(items, dto.BridgeOutboundAckItem{BridgeOutboundClaim: claim, Status: model.BridgeAckStatusDelivered})
	}
	return items
}

func TestInboxOutboundCommit_GrantRechecksAuthorization(t *testing.T) {
	database := testutil.NewTestDB(t, &model.MessageHub{})
	ctx := tenant.WithTenantID(context.Background(), 1)
	claimed := time.Now().UTC().Truncate(time.Microsecond)
	row := model.MessageHub{TenantID: 1, Platform: "douyin", AccountID: "42", MsgID: "grant", ConversationID: "conversation", Direction: "outbound", MsgType: "text", Status: "inflight", ClaimedAt: &claimed, PushAttempts: 1}
	if err := database.Create(&row).Error; err != nil {
		t.Fatal(err)
	}
	allowed := false
	authorize := func(context.Context, string, string, string, time.Time) error {
		if !allowed {
			return ErrOutboundClaimRejected
		}
		return nil
	}
	svc := NewInboxIngressService(authorize)
	svc.hubRepo = repository.NewMessageHubRepositoryWithDB(database)
	claim := dto.BridgeOutboundClaim{TenantID: 1, Platform: row.Platform, AccountID: row.AccountID, MsgID: row.MsgID, ConversationID: row.ConversationID, ClaimedAt: claimed, PushAttempts: 1}
	if err := svc.CommitOutboundClaim(ctx, "douyin", "42", claim); err == nil {
		t.Fatal("授权撤销后不得获得提交许可")
	}
	allowed = true
	if err := svc.CommitOutboundClaim(ctx, "douyin", "42", claim); err != nil {
		t.Fatalf("有效当前租约应获得提交许可：%v", err)
	}
	if err := svc.CommitOutboundClaim(ctx, "douyin", "42", claim); err == nil {
		t.Fatal("许可响应丢失重试不得再次授予不可逆提交许可")
	}
}

func TestInboxOutboundAck_ValidatesEntireEnvelopeBeforeWriting(t *testing.T) {
	database := testutil.NewTestDB(t, &model.MessageHub{})
	ctx := tenant.WithTenantID(context.Background(), 1)
	claimed := time.Now().UTC().Truncate(time.Microsecond)
	row := model.MessageHub{TenantID: 1, Platform: "douyin", AccountID: "42", MsgID: "ack-whole-envelope", ConversationID: "conversation", Direction: "outbound", MsgType: "text", Status: "committing", ClaimedAt: &claimed, PushAttempts: 1}
	if err := database.Create(&row).Error; err != nil {
		t.Fatal(err)
	}
	svc := NewInboxIngressService()
	svc.hubRepo = repository.NewMessageHubRepositoryWithDB(database)
	claim := dto.BridgeOutboundClaim{TenantID: 1, Platform: row.Platform, AccountID: row.AccountID, MsgID: row.MsgID, ConversationID: row.ConversationID, ClaimedAt: claimed, PushAttempts: 1}
	valid := dto.BridgeOutboundAckItem{BridgeOutboundClaim: claim, Status: "delivered"}
	invalid := valid
	invalid.MsgID = "missing-fence"
	invalid.PushAttempts = 0
	if _, err := svc.AckOutboundClaims(ctx, "douyin", "42", []dto.BridgeOutboundAckItem{valid, invalid}); err == nil {
		t.Fatal("部分缺失栅栏必须整批拒绝")
	}
	if err := database.First(&row, row.ID).Error; err != nil || row.Status != "committing" {
		t.Fatalf("非法批次不得改写合法项：status=%s err=%v", row.Status, err)
	}
	conflict := valid
	conflict.Status = "failed"
	if _, err := svc.AckOutboundClaims(ctx, "douyin", "42", []dto.BridgeOutboundAckItem{valid, conflict}); err == nil {
		t.Fatal("相同身份冲突终态必须整批拒绝")
	}
	res, err := svc.AckOutboundClaims(ctx, "douyin", "42", []dto.BridgeOutboundAckItem{valid})
	if err != nil || res.AffectedCount != 1 || res.AckedItemsCount != 1 {
		t.Fatalf("有效ACK应精确确认一次：res=%+v err=%v", res, err)
	}
	res, err = svc.AckOutboundClaims(ctx, "douyin", "42", []dto.BridgeOutboundAckItem{valid})
	if err != nil || res.AffectedCount != 0 || res.DuplicateCount != 1 {
		t.Fatalf("相同租约重复ACK只补回执：res=%+v err=%v", res, err)
	}
}

func TestInboxOutboundRecovery_LostPermissionResponseCannotRedispatch(t *testing.T) {
	database := testutil.NewTestDB(t, &model.MessageHub{})
	ctx := tenant.WithTenantID(context.Background(), 1)
	row := model.MessageHub{TenantID: 1, Platform: "douyin", AccountID: "42", MsgID: "lost-permission", ConversationID: "conversation", Direction: "outbound", MsgType: "text", Status: "pending"}
	if err := database.Create(&row).Error; err != nil {
		t.Fatal(err)
	}
	allowed := true
	authorize := func(context.Context, string, string, string, time.Time) error {
		if !allowed {
			return ErrOutboundClaimRejected
		}
		return nil
	}
	newService := func() *InboxIngressService {
		svc := NewInboxIngressService(authorize)
		svc.hubRepo = repository.NewMessageHubRepositoryWithDB(database)
		return svc
	}
	svc := newService()
	rows, err := svc.ClaimPendingOutbound(ctx, "douyin", "42", 1)
	if err != nil || len(rows) != 1 {
		t.Fatalf("恢复夹具应领取一条：rows=%v err=%v", rows, err)
	}
	claim := dto.BridgeOutboundClaim{TenantID: 1, Platform: row.Platform, AccountID: row.AccountID, MsgID: row.MsgID, ConversationID: row.ConversationID, ClaimedAt: *rows[0].ClaimedAt, PushAttempts: rows[0].PushAttempts}
	if err := svc.CommitOutboundClaim(ctx, "douyin", "42", claim); err != nil {
		t.Fatal(err)
	}
	svc = newService()
	if err := svc.CommitOutboundClaim(ctx, "douyin", "42", claim); err == nil {
		t.Fatal("重启后不得重复授予丢失响应的许可")
	}
	allowed = false
	if err := database.Model(&row).UpdateColumn("updated_at", time.Now().Add(-2*InboxOutboundClaimTimeout)).Error; err != nil {
		t.Fatal(err)
	}
	_, _, _, err = NewOutboundDeliveryService(svc.hubRepo, authorize).ReclaimOutbound(ctx, InboxOutboundClaimTimeout, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if err := database.First(&row, row.ID).Error; err != nil || row.Status != "unknown" {
		t.Fatalf("许可失联后即使授权已撤销也须安全收敛unknown：status=%s err=%v", row.Status, err)
	}
	allowed = true
	rows, err = svc.ClaimPendingOutbound(ctx, "douyin", "42", 1)
	if err != nil || len(rows) != 0 {
		t.Fatalf("恢复授权后unknown不得轮询重发：rows=%d err=%v", len(rows), err)
	}
	push, err := NewOutboundDeliveryService(svc.hubRepo, authorize).ClaimOutboundForPush(ctx, uint64(row.ID), "douyin", "42", "text", InboxOutboundClaimTimeout)
	if err != nil || push {
		t.Fatalf("恢复授权后unknown不得推送重发：push=%v err=%v", push, err)
	}
	result, err := svc.AckOutboundClaims(ctx, "douyin", "42", []dto.BridgeOutboundAckItem{{BridgeOutboundClaim: claim, Status: "delivered"}})
	if err != nil || result.AffectedCount != 0 || result.Items[0].Status != "stale_claim" || result.Items[0].TerminalStatus != "unknown" {
		t.Fatalf("迟到成功不得覆写unknown：result=%+v err=%v", result, err)
	}
}

func TestInboxOutboundAck_ExpiredLeaseRejectedBeforeSweep(t *testing.T) {
	database := testutil.NewTestDB(t, &model.MessageHub{})
	ctx := tenant.WithTenantID(context.Background(), 1)
	expired := time.Now().UTC().Add(-2 * InboxOutboundClaimTimeout).Truncate(time.Microsecond)
	svc := NewInboxIngressService()
	svc.hubRepo = repository.NewMessageHubRepositoryWithDB(database)
	for _, status := range []string{"inflight", "committing"} {
		row := model.MessageHub{TenantID: 1, Platform: "douyin", AccountID: "42", MsgID: "expired-" + status, ConversationID: "conversation", Direction: "outbound", MsgType: "text", Status: status, ClaimedAt: &expired, PushAttempts: 1, UpdatedAt: expired}
		if err := database.Create(&row).Error; err != nil {
			t.Fatal(err)
		}
		claim := dto.BridgeOutboundClaim{TenantID: 1, Platform: row.Platform, AccountID: row.AccountID, MsgID: row.MsgID, ConversationID: row.ConversationID, ClaimedAt: expired, PushAttempts: 1}
		result, err := svc.AckOutboundClaims(ctx, "douyin", "42", []dto.BridgeOutboundAckItem{{BridgeOutboundClaim: claim, Status: "unknown"}})
		if err != nil || result.AffectedCount != 0 || result.Items[0].Status != "stale_claim" {
			t.Fatalf("巡检前过期%s租约同样不得接受ACK：result=%+v err=%v", status, result, err)
		}
	}
}
