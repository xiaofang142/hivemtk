package repository

import (
	"context"
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
)

func TestCreateMessageHubIdempotent_TenantGate(t *testing.T) {
	gormDB := newDeliveryBarrierTestDB(t)
	r := &DelayedOutboundRepository{db: gormDB}
	ctx := context.Background()

	orphan := &model.MessageHub{GroupCode: "douyin", MsgID: "mh:tgate_a", ConversationID: "conv:a", Direction: "outbound", MsgType: "text", Content: "x"}
	if _, err := r.CreateMessageHubIdempotent(ctx, orphan); err == nil {
		t.Fatalf("无租户上下文应拒绝落库（fail-closed），实际成功")
	}
	var n int64
	if err := gormDB.Model(&model.MessageHub{}).Where("msg_id = ?", "mh:tgate_a").Count(&n).Error; err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Fatalf("被拒绝的行不应落库，实际 %d 行", n)
	}

	withT := tenant.OnlyTenant(ctx, 18)
	filled := &model.MessageHub{GroupCode: "douyin", MsgID: "mh:tgate_b", ConversationID: "conv:b", Direction: "outbound", MsgType: "text", Content: "x"}
	got, err := r.CreateMessageHubIdempotent(withT, filled)
	if err != nil {
		t.Fatalf("ctx 带租户应成功: %v", err)
	}
	if got.TenantID != 18 || got.ID == 0 {
		t.Fatalf("应自动补租户 18 且回填 ID，实际 tenant=%d id=%d", got.TenantID, got.ID)
	}

	explicit := &model.MessageHub{TenantID: 7, GroupCode: "douyin", MsgID: "mh:tgate_c", ConversationID: "conv:c", Direction: "outbound", MsgType: "text", Content: "x"}
	got2, err := r.CreateMessageHubIdempotent(ctx, explicit)
	if err != nil {
		t.Fatalf("显式租户应成功: %v", err)
	}
	if got2.TenantID != 7 {
		t.Fatalf("显式租户应原样保留，实际 %d", got2.TenantID)
	}
	dup := &model.MessageHub{TenantID: 7, GroupCode: "douyin", MsgID: "mh:tgate_c", ConversationID: "conv:c", Direction: "outbound", MsgType: "text", Content: "x"}
	if _, err := r.CreateMessageHubIdempotent(ctx, dup); err != nil {
		t.Fatalf("幂等重复应无错: %v", err)
	}
	if err := gormDB.Model(&model.MessageHub{}).Where("msg_id = ?", "mh:tgate_c").Count(&n).Error; err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("同键幂等应仅 1 行，实际 %d", n)
	}
}
