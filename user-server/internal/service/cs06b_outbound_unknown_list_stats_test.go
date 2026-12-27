package service

import (
	"context"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/repository"
)

func TestUnknownAdminList_ReadsSameSetAsReconcile(t *testing.T) {
	database := testutil.NewTestDB(t, &model.MessageHub{})
	svc := NewInboxIngressService()
	ctx := tenant.WithTenantID(context.Background(), 1)

	idA := seedUnkRow(t, database, "unk5-list-a", "conv-5", model.BridgeAckStatusUnknown, 1)
	idB := seedUnkRow(t, database, "unk5-list-b", "conv-5", model.BridgeAckStatusUnknown, 1)
	rowC := &model.MessageHub{
		TenantID: 1, GroupCode: unkPlatform, AccountID: "acc2", ConversationID: "conv-6",
		MsgID: "unk5-list-c", MsgType: "text", Content: "c-unk5-list-c",
		Direction: "outbound", Status: model.BridgeAckStatusUnknown,
	}
	if err := database.WithContext(ctx).Create(rowC).Error; err != nil {
		t.Fatalf("seed acc2 失败: %v", err)
	}
	seedUnkRow(t, database, "unk5-list-ok", "conv-5", model.BridgeAckStatusDelivered, 1)

	res, err := svc.ListOutboundUnknownOutbound(ctx, unkPlatform, "acc1", 0, 0)
	if err != nil {
		t.Fatalf("清单失败: %v", err)
	}
	if res.Total != 2 || len(res.Rows) != 2 {
		t.Fatalf("清单应 2 行 total=2，实得 total=%d rows=%d", res.Total, len(res.Rows))
	}
	got := map[uint]bool{}
	for _, r := range res.Rows {
		got[r.ID] = true
		if r.Status != model.BridgeAckStatusUnknown || normalizeServiceGroupCode(r.GroupCode) != normalizeServiceGroupCode(unkPlatform) || r.AccountID != "acc1" {
			t.Errorf("清单行越谓词: %+v", r)
		}
		if r.MsgID == "" {
			t.Errorf("清单行缺 msg_id（定位辅助字段）: %+v", r)
		}
	}
	if !got[idA] || !got[idB] {
		t.Fatalf("清单应含 id %d/%d，实得 %v", idA, idB, got)
	}

	n, err := svc.CountOutboundUnknownOutbound(ctx, unkPlatform, "acc1")
	if err != nil || n != 2 {
		t.Fatalf("CountOutboundUnknownOutbound = %d err=%v, want 2", n, err)
	}

	resAll, err := svc.ListOutboundUnknownOutbound(ctx, unkPlatform, "", 0, 0)
	if err != nil || resAll.Total != 3 {
		t.Fatalf("全局清单应 total=3，实得 %d err=%v", resAll.Total, err)
	}

	p1, err := svc.ListOutboundUnknownOutbound(ctx, unkPlatform, "acc1", 1, 0)
	if err != nil || len(p1.Rows) != 1 || p1.Rows[0].ID != idA {
		t.Fatalf("第1页应恰 idA，实得 %+v err=%v", p1.Rows, err)
	}
	p2, err := svc.ListOutboundUnknownOutbound(ctx, unkPlatform, "acc1", 1, 1)
	if err != nil || len(p2.Rows) != 1 || p2.Rows[0].ID != idB {
		t.Fatalf("第2页应恰 idB，实得 %+v err=%v", p2.Rows, err)
	}

	if affected, err := svc.ReconcileUnknownOutbound(ctx, unkPlatform, "acc1", []uint{idA}, model.BridgeAckStatusDelivered, "ops_list"); err != nil || affected != 1 {
		t.Fatalf("对账应只迁移一行，实际 %d，错误 %v", affected, err)
	}
	resAfter, err := svc.ListOutboundUnknownOutbound(ctx, unkPlatform, "acc1", 0, 0)
	if err != nil || resAfter.Total != 1 || len(resAfter.Rows) != 1 || resAfter.Rows[0].ID != idB {
		t.Fatalf("迁移后清单应只剩 idB，实得 total=%d err=%v", resAfter.Total, err)
	}
}

func TestHubStats_OutboundUnknownTodo(t *testing.T) {
	database := testutil.NewTestDB(t, &model.MessageHub{})
	repo := repository.NewMessageHubRepositoryWithDB(database)
	ctx := tenant.WithTenantID(context.Background(), 1)

	now := time.Now()
	rows := []*model.MessageHub{
		{TenantID: 1, GroupCode: unkPlatform, AccountID: "acc1", ConversationID: "c1", MsgID: "unk5-st-a", MsgType: "text", Direction: "outbound", Status: model.BridgeAckStatusUnknown, SentAt: now.Add(-time.Hour)},
		{TenantID: 1, GroupCode: unkPlatform, AccountID: "acc1", ConversationID: "c1", MsgID: "unk5-st-b", MsgType: "text", Direction: "outbound", Status: model.BridgeAckStatusUnknown, SentAt: now.Add(-90 * time.Minute)},
		{TenantID: 1, GroupCode: unkPlatform, AccountID: "acc1", ConversationID: "c1", MsgID: "unk5-st-old", MsgType: "text", Direction: "outbound", Status: model.BridgeAckStatusUnknown, SentAt: now.Add(-5 * time.Hour)},
		{TenantID: 1, GroupCode: unkPlatform, AccountID: "acc1", ConversationID: "c1", MsgID: "unk5-st-in", MsgType: "text", Direction: "inbound", Status: model.BridgeAckStatusUnknown, SentAt: now.Add(-time.Hour)},
		{TenantID: 1, GroupCode: unkPlatform, AccountID: "acc1", ConversationID: "c1", MsgID: "unk5-st-ok", MsgType: "text", Direction: "outbound", Status: model.BridgeAckStatusDelivered, SentAt: now.Add(-time.Hour)},
	}
	for _, r := range rows {
		if err := database.WithContext(ctx).Create(r).Error; err != nil {
			t.Fatalf("seed %s 失败: %v", r.MsgID, err)
		}
	}

	since := now.Add(-2 * time.Hour)
	res, err := repo.GetHubStats(ctx, &since, nil)
	if err != nil {
		t.Fatalf("GetHubStats: %v", err)
	}
	if res.OutboundUnknown != 2 {
		t.Fatalf("OutboundUnknown 应恰 2（窗口内 outbound unknown），实得 %d", res.OutboundUnknown)
	}
	if res.Outbound != 3 {
		t.Fatalf("Outbound 总数应 3（窗口内 2 unknown+1 delivered），实得 %d", res.Outbound)
	}

	emptyDB := testutil.NewTestDB(t, &model.MessageHub{})
	var emptyRes *repository.HubStatsResult
	emptyRes, err = repository.NewMessageHubRepositoryWithDB(emptyDB).GetHubStats(ctx, nil, nil)
	if err != nil {
		t.Fatalf("空库 GetHubStats: %v", err)
	}
	if emptyRes.OutboundUnknown != 0 {
		t.Fatalf("空库 OutboundUnknown 应 0，实得 %d", emptyRes.OutboundUnknown)
	}
}
