package service

import (
	"context"
	"strconv"
	"sync"
	"testing"
	"time"

	"hivemtk-user/internal/capregistry"
	"hivemtk-user/internal/dto"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/pkg/testutil/outboundfixture"

	"gorm.io/gorm"
)

func seedPendingOutbound(t *testing.T, db *gorm.DB, channel, accountID, conv, content string) *model.MessageHub {
	t.Helper()
	h := &model.MessageHub{
		TenantID:       tenant.DefaultTenantID,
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
	outboundfixture.HumanReply(t, db, h)
	if err := db.Create(h).Error; err != nil {
		t.Fatalf("seed pending outbound 失败: %v", err)
	}
	return h
}

func TestInboxIngress_ClaimPendingOutbound_ConcurrentNoDuplicate(t *testing.T) {
	db := testutil.NewTestDB(t, &model.MessageHub{})
	outboundfixture.Migrate(t, db)
	if err := db.Exec("DELETE FROM message_hub").Error; err != nil {
		t.Fatalf("清理失败: %v", err)
	}
	prevConfig := GlobalConfigParam()
	SetGlobalForTest(&ConfigParamService{
		cache: map[string]paramEntry{
			"bridge." + BridgeDeliverRateLimitParam: {value: "0", expiresAt: time.Now().Add(time.Hour)},
		},
		loaded: map[string]bool{},
		nowFn:  time.Now,
	})
	t.Cleanup(func() { SetGlobalForTest(prevConfig) })
	svc := NewInboxIngressService(capregistry.AuthorizeBridgeSubmission)
	ctx := context.Background()

	const (
		channel   = "douyin"
		accountID = "acc_conc_1"
		total     = 100
		workers   = 16
	)
	ctx = localBridgeSubmitContext(t, ctx, channel, accountID, "text")
	for i := 0; i < total; i++ {
		seedPendingOutbound(t, db, channel, accountID, "conv_c", "concurrent outbound "+string(rune('A'+i%26))+strconv.Itoa(i))
	}

	results := make([][]uint, workers)
	var wg sync.WaitGroup
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func(w int) {
			defer wg.Done()
			for iter := 0; iter < 50; iter++ {
				claimed, err := svc.ClaimPendingOutbound(ctx, channel, accountID, 10)
				if err != nil {
					t.Errorf("worker %d 认领失败: %v", w, err)
					return
				}
				if len(claimed) == 0 {
					return
				}
				for _, m := range claimed {
					results[w] = append(results[w], m.ID)
				}
			}
		}(w)
	}
	wg.Wait()

	seen := make(map[uint]int)
	var order []uint
	for w := 0; w < workers; w++ {
		for _, id := range results[w] {
			if seen[id] == 0 {
				order = append(order, id)
			}
			seen[id]++
		}
	}
	if len(order) != total {
		t.Fatalf("并发认领后覆盖的 distinct id 应为 %d，实际 %d（存在未被认领或重复认领）", total, len(order))
	}
	for _, id := range order {
		if seen[id] > 1 {
			t.Fatalf("id=%d 被 %d 个并发轮询重复认领（重复转发！）", id, seen[id])
		}
	}

	var rows []*model.MessageHub
	for _, id := range order {
		var h model.MessageHub
		if err := db.First(&h, id).Error; err != nil {
			t.Fatalf("取回已认领行失败: %v", err)
		}
		rows = append(rows, &h)
	}
	result, err := svc.AckOutboundClaims(ctx, channel, accountID, commitOutboundAckItems(t, svc, ctx, rows...))
	if err != nil {
		t.Fatalf("完整租约ACK失败: %v", err)
	}
	if result.AffectedCount != total {
		t.Fatalf("期望确认%d条，实际 %+v", total, result)
	}
	if again, err := svc.ClaimPendingOutbound(ctx, channel, accountID, 10); err != nil || len(again) != 0 {
		t.Fatalf("已 delivered 不应再认领，again=%d err=%v", len(again), err)
	}
}

func TestInboxIngress_ClaimPendingOutbound_RespectsLimit(t *testing.T) {
	db := testutil.NewTestDB(t, &model.MessageHub{})
	outboundfixture.Migrate(t, db)
	if err := db.Exec("DELETE FROM message_hub").Error; err != nil {
		t.Fatalf("清理失败: %v", err)
	}
	svc := NewInboxIngressService(capregistry.AuthorizeBridgeSubmission)
	ctx := context.Background()

	const (
		channel   = "douyin"
		accountID = "acc_limit_1"
		total     = 10
		batch     = 3
	)
	ctx = localBridgeSubmitContext(t, ctx, channel, accountID, "text")
	for i := 0; i < total; i++ {
		seedPendingOutbound(t, db, channel, accountID, "conv_l", "limit outbound "+strconv.Itoa(i))
	}

	claimedIDs := make([]uint, 0, total)
	for round := 0; round < total/batch+2; round++ {
		claimed, err := svc.ClaimPendingOutbound(ctx, channel, accountID, batch)
		if err != nil {
			t.Fatalf("第 %d 轮认领失败: %v", round, err)
		}
		if len(claimed) > batch {
			t.Fatalf("第 %d 轮返回 %d 条，超过 limit=%d", round, len(claimed), batch)
		}
		for _, m := range claimed {
			if m.Status != "inflight" {
				t.Errorf("认领状态应为 inflight，实际 %q", m.Status)
			}
			claimedIDs = append(claimedIDs, m.ID)
		}
		if len(claimed) == 0 {
			break
		}
	}
	if len(claimedIDs) != total {
		t.Fatalf("分轮认领应恰好取回 %d 条，实际 %d", total, len(claimedIDs))
	}
	if extra, err := svc.ClaimPendingOutbound(ctx, channel, accountID, batch); err != nil || len(extra) != 0 {
		t.Fatalf("耗尽后不应再认领，extra=%d err=%v", len(extra), err)
	}
}

func TestInboxIngress_AckOutboundDelivered_CrossSession(t *testing.T) {
	ctx := tenant.ContextWithDefault(context.Background())
	db := testutil.NewTestDB(t, &model.MessageHub{}).WithContext(ctx)
	var initialRows int64
	if err := db.Model(&model.MessageHub{}).Count(&initialRows).Error; err != nil || initialRows != 0 {
		t.Fatalf("跨会话测试应从空表开始，实际 %d 行，错误 %v", initialRows, err)
	}
	svc := NewInboxIngressService()

	const (
		channel   = "douyin_web"
		accountID = "acc_xsess_1"
		content   = "跨会话相同内容"
	)
	msgID := ContentHashMsgID(channel, "conv_x1", content)
	for _, conv := range []string{"conv_x1", "conv_x2"} {
		h := &model.MessageHub{
			TenantID:       tenant.DefaultTenantID,
			MsgID:          msgID,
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
		if err := db.Create(h).Error; err != nil {
			t.Fatalf("插入跨会话行失败: %v", err)
		}
	}
	otherConversation := seedPendingOutbound(t, db, channel, accountID, "conv_other", "另一条内容")
	oth := &model.MessageHub{
		TenantID:       tenant.DefaultTenantID,
		MsgID:          msgID,
		GroupCode:      channel,
		AccountID:      "acc_xsess_OTHER",
		Direction:      "outbound",
		Status:         "pending",
		MsgType:        "text",
		SenderID:       "agent_1",
		ReceiverID:     "conv_x1b",
		Content:        content,
		ConversationID: "conv_x1b",
		IsRead:         true,
	}
	if err := db.Create(oth).Error; err != nil {
		t.Fatalf("插入越权行失败: %v", err)
	}

	n, err := svc.AckOutboundDelivered(ctx, channel, accountID, []string{msgID})
	if err != nil {
		t.Fatalf("AckOutboundDelivered 失败: %v", err)
	}
	if int(n) != 2 {
		t.Fatalf("跨会话同 msg_id 应翻转 2 条，实际 %d", n)
	}
	assertStatus(t, db, channel, accountID, "conv_x1", msgID, "delivered")
	assertStatus(t, db, channel, accountID, "conv_x2", msgID, "delivered")
	assertStatus(t, db, channel, accountID, "conv_other", otherConversation.MsgID, "pending")

	var o model.MessageHub
	if err := db.First(&o, oth.ID).Error; err != nil {
		t.Fatalf("取回越权行失败: %v", err)
	}
	if o.Status != "pending" {
		t.Fatalf("越权账号的行不应被翻转，实际 %q", o.Status)
	}
}

func TestInboxIngress_AckOutboundDelivered_OwnershipIsolation(t *testing.T) {
	db := testutil.NewTestDB(t, &model.MessageHub{})
	if err := db.Exec("DELETE FROM message_hub").Error; err != nil {
		t.Fatalf("清理失败: %v", err)
	}
	svc := NewInboxIngressService()
	ctx := context.Background()

	const (
		channel  = "douyin_web"
		accountA = "acc_owner_A"
		accountB = "acc_owner_B"
		content  = "归属隔离内容"
		conv     = "conv_owner"
	)
	hA := seedPendingOutbound(t, db, channel, accountA, conv, content)
	_ = seedPendingOutbound(t, db, channel, accountB, conv, "归属隔离内容_B")

	n, err := svc.AckOutboundDelivered(ctx, channel, accountB, []string{hA.MsgID})
	if err != nil {
		t.Fatalf("AckOutboundDelivered(B) 失败: %v", err)
	}
	if int(n) != 0 {
		t.Fatalf("越权 ack 应影响 0 条，实际 %d", n)
	}
	assertStatus(t, db, channel, accountA, conv, hA.MsgID, "pending")

	n2, err := svc.AckOutboundDelivered(ctx, channel, accountA, []string{hA.MsgID})
	if err != nil {
		t.Fatalf("AckOutboundDelivered(A) 失败: %v", err)
	}
	if int(n2) != 1 {
		t.Fatalf("A 自 ack 应翻转 1 条，实际 %d", n2)
	}
}

func TestInboxIngress_AckOutboundDelivered_Idempotent(t *testing.T) {
	db := testutil.NewTestDB(t, &model.MessageHub{})
	if err := db.Exec("DELETE FROM message_hub").Error; err != nil {
		t.Fatalf("清理失败: %v", err)
	}
	svc := NewInboxIngressService()
	ctx := context.Background()

	const (
		channel   = "douyin_web"
		accountID = "acc_idem_1"
		conv      = "conv_idem"
		content   = "幂等内容"
	)
	h := seedPendingOutbound(t, db, channel, accountID, conv, content)

	if n, err := svc.AckOutboundDelivered(ctx, channel, accountID, nil); err != nil || n != 0 {
		t.Fatalf("空 msgIDs 应返回 (0,nil)，实际 (%d,%v)", n, err)
	}
	if n, err := svc.AckOutboundDelivered(ctx, channel, accountID, []string{"nope"}); err != nil || n != 0 {
		t.Fatalf("不存在 msg_id 应返回 (0,nil)，实际 (%d,%v)", n, err)
	}
	n, err := svc.AckOutboundDelivered(ctx, channel, accountID, []string{h.MsgID})
	if err != nil || int(n) != 1 {
		t.Fatalf("首次 ack 应返回 1，实际 (%d,%v)", n, err)
	}
	n2, err := svc.AckOutboundDelivered(ctx, channel, accountID, []string{h.MsgID})
	if err != nil || int(n2) != 0 {
		t.Fatalf("二次 ack 应幂等返回 0，实际 (%d,%v)", n2, err)
	}
}

func TestInboxIngress_ClaimPendingOutbound_CommitThenAck(t *testing.T) {
	db := testutil.NewTestDB(t, &model.MessageHub{})
	outboundfixture.Migrate(t, db)
	if err := db.Exec("DELETE FROM message_hub").Error; err != nil {
		t.Fatalf("清理失败: %v", err)
	}
	svc := NewInboxIngressService(capregistry.AuthorizeBridgeSubmission)
	ctx := context.Background()

	const (
		channel   = "douyin"
		accountID = "acc_inf_1"
		conv      = "conv_inf"
		content   = "inflight 内容"
	)
	ctx = localBridgeSubmitContext(t, ctx, channel, accountID, "text")
	h := seedPendingOutbound(t, db, channel, accountID, conv, content)

	claimed, err := svc.ClaimPendingOutbound(ctx, channel, accountID, 10)
	if err != nil || len(claimed) != 1 {
		t.Fatalf("认领失败 len=%d err=%v", len(claimed), err)
	}
	assertStatus(t, db, channel, accountID, conv, h.MsgID, "inflight")

	items := commitOutboundAckItems(t, svc, ctx, claimed...)
	result, err := svc.AckOutboundClaims(ctx, channel, accountID, items)
	if err != nil || result.AffectedCount != 1 {
		t.Fatalf("提交许可后应确认1条，实际 (%+v,%v)", result, err)
	}
	assertStatus(t, db, channel, accountID, conv, h.MsgID, "delivered")
}

func TestInboxIngress_ClaimPendingOutbound_AckReclaimRace(t *testing.T) {
	db := testutil.NewTestDB(t, &model.MessageHub{})
	outboundfixture.Migrate(t, db)
	if err := db.Exec("DELETE FROM message_hub").Error; err != nil {
		t.Fatalf("清理失败: %v", err)
	}
	svc := NewInboxIngressService(capregistry.AuthorizeBridgeSubmission)
	ctx := context.Background()

	const (
		channel   = "douyin"
		accountID = "acc_race_1"
		conv      = "conv_race"
		content   = "reclaim 竞态内容"
	)
	ctx = localBridgeSubmitContext(t, ctx, channel, accountID, "text")
	h := seedPendingOutbound(t, db, channel, accountID, conv, content)

	first, err := svc.ClaimPendingOutbound(ctx, channel, accountID, 10)
	if err != nil || len(first) != 1 {
		t.Fatalf("首次认领失败 len=%d err=%v", len(first), err)
	}
	stale := time.Now().Add(-60 * time.Second)
	if err := db.Model(&model.MessageHub{}).Where("msg_id = ?", h.MsgID).Update("claimed_at", stale).Error; err != nil {
		t.Fatalf("拨动 claimed_at 失败: %v", err)
	}
	again, err := svc.ClaimPendingOutbound(ctx, channel, accountID, 10)
	if err != nil || len(again) != 1 {
		t.Fatalf("回收重认领失败 len=%d err=%v", len(again), err)
	}
	if again[0].ID != first[0].ID {
		t.Fatalf("回收重认领应返回同一行 id=%d，实际 %d", first[0].ID, again[0].ID)
	}
	assertStatus(t, db, channel, accountID, conv, h.MsgID, "inflight")
	oldClaim := outboundAckClaim(t, first[0])
	if err := svc.CommitOutboundClaim(ctx, channel, accountID, oldClaim); err == nil {
		t.Fatal("被回收旧租约不得获得提交许可")
	}
	staleResult, err := svc.AckOutboundClaims(ctx, channel, accountID, []dto.BridgeOutboundAckItem{{BridgeOutboundClaim: oldClaim, Status: "unknown"}})
	if err != nil || staleResult.AffectedCount != 0 || staleResult.Items[0].Status != "stale_claim" {
		t.Fatalf("迟到旧租约不得确认接管后的行：result=%+v err=%v", staleResult, err)
	}
	result, err := svc.AckOutboundClaims(ctx, channel, accountID, commitOutboundAckItems(t, svc, ctx, again...))
	if err != nil || result.AffectedCount != 1 {
		t.Fatalf("当前接管租约应确认1条，实际 (%+v,%v)", result, err)
	}
	assertStatus(t, db, channel, accountID, conv, h.MsgID, "delivered")
	if extra, err := svc.ClaimPendingOutbound(ctx, channel, accountID, 10); err != nil || len(extra) != 0 {
		t.Fatalf("已 delivered 不应再认领，extra=%d err=%v", len(extra), err)
	}
}

func TestInboxOutboundClaimTimeoutCoversBridgeSendBudget(t *testing.T) {
	const bridgeSendBudgetMs = 20000
	bridgeSendBudget := time.Duration(bridgeSendBudgetMs) * time.Millisecond
	if InboxOutboundClaimTimeout < bridgeSendBudget {
		t.Fatalf("InboxOutboundClaimTimeout=%v < 桥端单次发送预算 %v：发送还没结束、ack 还没回来，"+
			"这一行就被回收重投 ⇒ 双发", InboxOutboundClaimTimeout, bridgeSendBudget)
	}
}

func TestInboxIngress_ClaimPendingOutbound_GuardZeroNegative(t *testing.T) {
	db := testutil.NewTestDB(t, &model.MessageHub{})
	if err := db.Exec("DELETE FROM message_hub").Error; err != nil {
		t.Fatalf("清理失败: %v", err)
	}
	svc := NewInboxIngressService()
	ctx := context.Background()

	for _, lim := range []int{0, -1, -100} {
		got, err := svc.ClaimPendingOutbound(ctx, "douyin_web", "acc_guard", lim)
		if err != nil {
			t.Fatalf("limit=%d 不应报错，err=%v", lim, err)
		}
		if len(got) != 0 {
			t.Fatalf("limit=%d 不应认领任何行（无数据），实际 %d 条", lim, len(got))
		}
	}
}

func assertStatus(t *testing.T, db *gorm.DB, channel, accountID, conv, msgID, want string) {
	t.Helper()
	var h model.MessageHub
	if err := db.Where("tenant_id = ? AND direction = 'outbound' AND group_code = ? AND account_id = ? AND conversation_id = ? AND msg_id = ?",
		tenant.DefaultTenantID, normalizeServiceGroupCode(channel), accountID, conv, msgID).First(&h).Error; err != nil {
		t.Fatalf("查行失败(channel=%s conv=%s msg=%s): %v", channel, conv, msgID, err)
	}
	if h.Status != want {
		t.Fatalf("状态应为 %q，实际 %q", want, h.Status)
	}
}
