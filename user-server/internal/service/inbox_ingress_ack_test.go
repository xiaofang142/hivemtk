package service

import (
	"context"
	"hivemtk-user/internal/capregistry"
	"hivemtk-user/internal/pkg/tenant"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/pkg/testutil/outboundfixture"
)

func TestInboxIngress_ClaimPendingOutbound_NoDuplicateForward(t *testing.T) {
	db := testutil.NewTestDB(t, &model.MessageHub{})
	outboundfixture.Migrate(t, db)
	if err := db.Exec("DELETE FROM message_hub").Error; err != nil {
		t.Fatalf("清理失败: %v", err)
	}
	svc := NewInboxIngressService(capregistry.AuthorizeBridgeSubmission)
	ctx := tenant.WithTenantID(context.Background(), uint(501))

	const (
		channel   = "douyin"
		accountID = "acc_claim_1"
	)
	ctx = localBridgeSubmitContext(t, ctx, channel, accountID, "text")
	for _, c := range []string{" outbound A", "outbound B"} {
		conv := "conv_claim_1"
		h := &model.MessageHub{
			TenantID:       501,
			MsgID:          ContentHashMsgID(channel, conv, c),
			GroupCode:      channel,
			AccountID:      accountID,
			Direction:      "outbound",
			Status:         "pending",
			MsgType:        "text",
			SenderID:       "agent_1",
			ReceiverID:     conv,
			Content:        c,
			ConversationID: conv,
			IsRead:         true,
		}
		outboundfixture.HumanReply(t, db.WithContext(ctx), h)
		if err := svc.DeliverOutbound(ctx, h); err != nil {
			t.Fatalf("DeliverOutbound 失败: %v", err)
		}
	}

	claimed1, err := svc.ClaimPendingOutbound(ctx, channel, accountID, 10)
	if err != nil {
		t.Fatalf("ClaimPendingOutbound(1) 失败: %v", err)
	}
	if len(claimed1) != 2 {
		t.Fatalf("首次认领应取回 2 条，实际 %d", len(claimed1))
	}
	for _, m := range claimed1 {
		if m.Status != "inflight" {
			t.Errorf("认领后状态应为 inflight，实际 %q", m.Status)
		}
		if m.ClaimedAt == nil {
			t.Errorf("认领后 claimed_at 应已写入")
		}
	}

	claimed2, err := svc.ClaimPendingOutbound(ctx, channel, accountID, 10)
	if err != nil {
		t.Fatalf("ClaimPendingOutbound(2) 失败: %v", err)
	}
	if len(claimed2) != 0 {
		t.Fatalf("二次认领应取回 0 条（不能重复转发），实际 %d", len(claimed2))
	}

	items := commitOutboundAckItems(t, svc, ctx, claimed1...)
	result, err := svc.AckOutboundClaims(ctx, channel, accountID, items)
	if err != nil {
		t.Fatalf("完整租约ACK失败: %v", err)
	}
	if result.AffectedCount != 2 {
		t.Fatalf("期望确认2条，实际 %+v", result)
	}

	claimed3, err := svc.ClaimPendingOutbound(ctx, channel, accountID, 10)
	if err != nil {
		t.Fatalf("ClaimPendingOutbound(3) 失败: %v", err)
	}
	if len(claimed3) != 0 {
		t.Fatalf("已 delivered 的消息不应再被认领，实际 %d", len(claimed3))
	}
}

func TestInboxIngress_ClaimPendingOutbound_StaleReset(t *testing.T) {
	db := testutil.NewTestDB(t, &model.MessageHub{})
	outboundfixture.Migrate(t, db)
	if err := db.Exec("DELETE FROM message_hub").Error; err != nil {
		t.Fatalf("清理失败: %v", err)
	}
	svc := NewInboxIngressService(capregistry.AuthorizeBridgeSubmission)
	ctx := tenant.WithTenantID(context.Background(), uint(501))

	const (
		channel   = "douyin"
		accountID = "acc_stale_1"
		conv      = "conv_stale_1"
		content   = "stale outbound"
	)
	ctx = localBridgeSubmitContext(t, ctx, channel, accountID, "text")
	h := &model.MessageHub{
		TenantID:       501,
		MsgID:          ContentHashMsgID(channel, conv, content),
		GroupCode:      channel,
		AccountID:      accountID,
		Direction:      "outbound",
		Status:         "pending",
		MsgType:        "text",
		SenderID:       "agent_1",
		ReceiverID:     conv,
		Content:        content,
		ConversationID: conv,
		IsRead:         true,
	}
	outboundfixture.HumanReply(t, db.WithContext(ctx), h)
	if err := svc.DeliverOutbound(ctx, h); err != nil {
		t.Fatalf("DeliverOutbound 失败: %v", err)
	}

	first, err := svc.ClaimPendingOutbound(ctx, channel, accountID, 10)
	if err != nil || len(first) != 1 {
		t.Fatalf("首次认领应取回 1 条, err=%v len=%d", err, len(first))
	}

	stale := time.Now().Add(-60 * time.Second)
	if err := db.Model(&model.MessageHub{}).Where("msg_id = ?", h.MsgID).
		Update("claimed_at", stale).Error; err != nil {
		t.Fatalf("拨动 claimed_at 失败: %v", err)
	}

	again, err := svc.ClaimPendingOutbound(ctx, channel, accountID, 10)
	if err != nil {
		t.Fatalf("回收后认领失败: %v", err)
	}
	if len(again) != 1 {
		t.Fatalf("超时 inflight 应被回收并重认领 1 条，实际 %d", len(again))
	}
	if again[0].Status != "inflight" {
		t.Errorf("回收后状态应为 inflight，实际 %q", again[0].Status)
	}
}

func TestInboxIngress_InterceptEcho_DistinguishesSelfAndCustomer(t *testing.T) {
	db := testutil.NewTestDB(t, &model.MessageHub{})
	if err := db.Exec("DELETE FROM message_hub").Error; err != nil {
		t.Fatalf("清理失败: %v", err)
	}
	svc := NewInboxIngressService()
	ctx := tenant.WithTenantID(context.Background(), uint(501))

	const (
		channel   = "douyin_web"
		accountID = "acc_echo_1"
		conv      = "conv_echo_1"
		content   = "您好，请问有什么可以帮您"
	)

	ob := &model.MessageHub{
		MsgID:          ContentHashMsgID(channel, conv, content),
		GroupCode:      channel,
		AccountID:      accountID,
		Direction:      "outbound",
		Status:         "delivered",
		MsgType:        "text",
		SenderID:       accountID,
		ReceiverID:     conv,
		Content:        content,
		ConversationID: conv,
		IsRead:         true,
		DedupHash:      ContentHashWithSender(channel, accountID, content),
	}
	if err := db.Create(ob).Error; err != nil {
		t.Fatalf("铺设出站记录失败: %v", err)
	}

	selfEvent := &model.MessageEvent{
		EventID:        "evt_self_echo",
		GroupCode:      channel,
		ConversationID: conv,
		Content:        content,
		SenderType:     "self",
		SenderID:       accountID,
	}
	dec, err := svc.interceptInbound(ctx, selfEvent)
	if err != nil {
		t.Fatalf("interceptInbound(self) 失败: %v", err)
	}
	if dec == nil {
		t.Fatal("self 回显判定不能为空")
	}
	if !dec.Blocked || !dec.IsSelfEcho {
		t.Fatalf("self 回显应被拦截(IsSelfEcho)，实际 Blocked=%v IsSelfEcho=%v reason=%q", dec.Blocked, dec.IsSelfEcho, dec.Reason)
	}

	customerEvent := &model.MessageEvent{
		EventID:        "evt_customer_echo",
		GroupCode:      channel,
		ConversationID: conv,
		Content:        content,
		SenderType:     "customer",
		SenderID:       "customer_998",
	}
	dec2, err := svc.interceptInbound(ctx, customerEvent)
	if err != nil {
		t.Fatalf("interceptInbound(customer) 失败: %v", err)
	}
	if dec2 == nil {
		t.Fatal("客户消息判定不能为空")
	}
	if dec2.Blocked {
		t.Fatalf("客户复述 AI 原话不应被拦截（否则丢失客户消息），实际 reason=%q", dec2.Reason)
	}
}
