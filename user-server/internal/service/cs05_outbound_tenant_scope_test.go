package service

import (
	"context"
	"hivemtk-user/internal/capregistry"
	"testing"

	"hivemtk-user/internal/dto"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/pkg/testutil/outboundfixture"

	"gorm.io/gorm"
)

const cs05Platform = "douyin"

func cs05SeedOutbound(t *testing.T, db *gorm.DB, msgID, conv, status string, tenantID uint) string {
	t.Helper()
	row := &model.MessageHub{
		TenantID:       tenantID,
		GroupCode:      cs05Platform,
		AccountID:      "acc-shared",
		ConversationID: conv,
		MsgID:          msgID,
		MsgType:        "text",
		Content:        "c-" + msgID,
		Direction:      "outbound",
		Status:         status,
	}
	database := db.WithContext(tenant.WithTenantID(context.Background(), tenantID))
	outboundfixture.HumanReply(t, database, row)
	if err := database.Create(row).Error; err != nil {
		t.Fatalf("seed %s 失败: %v", msgID, err)
	}
	return row.MsgID
}

func TestCS05_OutboundClaimAndAck_TenantScope(t *testing.T) {
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() {
		tenant.ResetRegistryForTest()
		tenant.SetMode(tenant.ModeOff)
	})
	db := testutil.NewTestDB(t, &model.MessageHub{})
	outboundfixture.Migrate(t, db)
	svc := NewInboxIngressService(capregistry.AuthorizeBridgeSubmission)
	const (
		tenantA = uint(801)
		tenantB = uint(802)
	)
	ctxA := localBridgeSubmitContext(t, tenant.WithTenantID(context.Background(), tenantA), cs05Platform, "acc-shared", "text")
	ctxB := localBridgeSubmitContext(t, tenant.WithTenantID(context.Background(), tenantB), cs05Platform, "acc-shared", "text")

	messageA := cs05SeedOutbound(t, db, "cs05-claim-a", "conv-a", "pending", tenantA)
	messageB := cs05SeedOutbound(t, db, "cs05-claim-b", "conv-b", "pending", tenantB)

	claimedA, err := svc.ClaimPendingOutbound(ctxA, cs05Platform, "acc-shared", 10)
	if err != nil {
		t.Fatalf("A 认领失败: %v", err)
	}
	if len(claimedA) != 1 || claimedA[0].MsgID != messageA {
		t.Fatalf("A 应恰认领本租户 1 条(cs05-claim-a)，实际 %+v", claimedA)
	}
	claimedB, err := svc.ClaimPendingOutbound(ctxB, cs05Platform, "acc-shared", 10)
	if err != nil {
		t.Fatalf("B 认领失败: %v", err)
	}
	if len(claimedB) != 1 || claimedB[0].MsgID != messageB {
		t.Fatalf("B 应恰认领本租户 1 条(cs05-claim-b)，实际 %+v", claimedB)
	}

	itemsA := commitOutboundAckItems(t, svc, ctxA, claimedA...)
	itemsB := commitOutboundAckItems(t, svc, ctxB, claimedB...)
	spoofedB := itemsB[0]
	spoofedB.TenantID = tenantA
	gotA, err := svc.AckOutboundClaims(ctxA, cs05Platform, "acc-shared", append(itemsA, spoofedB))
	if err != nil || gotA.AffectedCount != 1 || gotA.Items[0].Status != "acked" || gotA.Items[1].Status != "stale_claim" {
		t.Fatalf("A必须仅确认本租户行，实际 %+v err=%v", gotA, err)
	}
	cs05AssertStatus(t, db, messageA, model.BridgeAckStatusDelivered)
	cs05AssertStatus(t, db, messageB, model.OutboundStatusCommitting)

	if _, err := svc.AckOutboundClaims(ctxB, cs05Platform, "acc-shared", []dto.BridgeOutboundAckItem{itemsA[0]}); err == nil {
		t.Fatal("客户端显式跨租户scope必须整批拒绝")
	}
	spoofedA := itemsA[0]
	spoofedA.TenantID = tenantB
	gotB, err := svc.AckOutboundClaims(ctxB, cs05Platform, "acc-shared", append(itemsB, spoofedA))
	if err != nil || gotB.AffectedCount != 1 || gotB.Items[0].Status != "acked" || gotB.Items[1].Status != "stale_claim" {
		t.Fatalf("B必须仅确认本租户行，实际 %+v err=%v", gotB, err)
	}
	cs05AssertStatus(t, db, messageA, model.BridgeAckStatusDelivered)
	cs05AssertStatus(t, db, messageB, model.BridgeAckStatusDelivered)

	legacyB := cs05SeedOutbound(t, db, "cs05-legacy-b", "conv-b2", "pending", tenantB)
	n, err := svc.AckOutboundDelivered(ctxA, cs05Platform, "acc-shared", []string{legacyB})
	if err != nil {
		t.Fatalf("legacy ack 失败: %v", err)
	}
	if n != 0 {
		t.Fatalf("A 的 legacy ack 对 B 行应 0 生效，实际 %d", n)
	}
	cs05AssertStatus(t, db, legacyB, "pending")
}

func cs05AssertStatus(t *testing.T, db *gorm.DB, msgID, want string) {
	t.Helper()
	var got string
	if err := db.WithContext(tenant.WithSystemScope(context.Background())).Model(&model.MessageHub{}).
		Select("status").Where("group_code = ? AND msg_id = ?", normalizeServiceGroupCode(cs05Platform), msgID).
		Scan(&got).Error; err != nil {
		t.Fatalf("回读 %s 失败: %v", msgID, err)
	}
	if got != want {
		t.Errorf("行 %s status=%q，期望 %q", msgID, got, want)
	}
}
