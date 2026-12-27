package channelgw

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"hivemtk-user/internal/capregistry"
	"hivemtk-user/internal/dto"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/db"
	"hivemtk-user/internal/pkg/sourcechannel"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/pkg/testutil/outboundfixture"
	"hivemtk-user/internal/service"
)

func newAckFencePipeline(t *testing.T) (IngressPipeline, *service.InboxIngressService) {
	t.Helper()
	database := testutil.NewTestDB(t, &model.MessageHub{})
	db.SetTestDB(database)
	t.Cleanup(func() { db.SetTestDB(nil) })
	ingress := service.NewInboxIngressService(capregistry.AuthorizeBridgeSubmission)
	return NewPipeline(ingress), ingress
}

func newOutboundClaimPipeline(t *testing.T) (IngressPipeline, *service.InboxIngressService) {
	t.Helper()
	pipeline, ingress := newAckFencePipeline(t)
	outboundfixture.Migrate(t, db.GetDB())
	return pipeline, ingress
}

func seedClaimableHumanReply(
	t *testing.T,
	ctx context.Context,
	ingress *service.InboxIngressService,
	reply model.MessageHub,
) string {
	t.Helper()
	tenantID, ok := tenant.FromContext(ctx)
	if !ok || tenant.IsSystemScope(ctx) {
		t.Fatal("人工回复夹具需要明确的普通租户上下文")
	}
	reply.TenantID = tenantID
	rawGroup := strings.ToLower(strings.TrimSpace(reply.GroupCode))
	reply.GroupCode = sourcechannel.GroupCode(rawGroup)
	if reply.GroupCode != "" && reply.GroupCode != rawGroup {
		if rawChannel := sourcechannel.Normalize(rawGroup); rawChannel != "" && rawChannel != "sagex" {
			if existing, ok := reply.Extra["source_channel"].(string); !ok || strings.TrimSpace(existing) == "" {
				if reply.Extra == nil {
					reply.Extra = model.JSONMap{}
				}
				reply.Extra["source_channel"] = rawChannel
			}
		}
	}
	reply.MsgID = service.ContentHashMsgID(reply.GroupCode, reply.ConversationID, reply.Content)
	reply.Direction = "outbound"
	reply.Status = "pending"
	reply.MsgType = "text"
	reply.IsRead = true
	outboundfixture.HumanReply(t, db.GetDB().WithContext(ctx), &reply)
	if err := ingress.DeliverOutbound(ctx, &reply); err != nil {
		t.Fatalf("可信人工回复入队失败，错误 %v", err)
	}
	return reply.MsgID
}

func requireBareBridgeOutboundUnclaimed(
	t *testing.T,
	ctx context.Context,
	pipeline IngressPipeline,
	ingress *service.InboxIngressService,
	channel, accountID string,
) {
	t.Helper()
	claimed, err := pipeline.ClaimOutbound(ctx, channel, accountID, 10)
	if err != nil || len(claimed) != 0 {
		t.Fatalf("缺少可信入站来源的桥接记录不得被认领，实际 %d 条，错误 %v", len(claimed), err)
	}
	pending, err := ingress.ListPendingOutbound(ctx, channel, accountID)
	if err != nil || len(pending) != 1 {
		t.Fatalf("无来源记录应保留在待发队列中，实际 %d 条，错误 %v", len(pending), err)
	}
	if row := pending[0]; row.ClaimedAt != nil || row.PushAttempts != 0 {
		t.Fatalf("无来源记录不得取得租约或消耗认领次数，实际 %+v", row)
	}
}

func seedLegacyOutbound(t *testing.T, ingress *service.InboxIngressService, channel, accountID, conv, content string) string {
	t.Helper()
	h := &model.MessageHub{
		MsgID:          service.ContentHashMsgID(channel, conv, content),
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
	ctx := localBridgeSubmitContext(t, tenant.ContextWithDefault(context.Background()), channel, accountID)
	if err := ingress.DeliverOutbound(ctx, h); err != nil {
		t.Fatalf("DeliverOutbound 失败: %v", err)
	}
	return h.MsgID
}

func hubRow(t *testing.T, msgID string) *model.MessageHub {
	t.Helper()
	gdb := db.GetDB()
	if gdb == nil {
		t.Fatal("测试 DB 未就绪")
	}
	var hub model.MessageHub
	if err := gdb.WithContext(tenant.ContextWithDefault(context.Background())).Where("msg_id = ?", msgID).First(&hub).Error; err != nil {
		t.Fatalf("读行失败 msg_id=%s: %v", msgID, err)
	}
	return &hub
}

func mustClaimedAt(t *testing.T, h *model.MessageHub) time.Time {
	t.Helper()
	if h.ClaimedAt == nil {
		t.Fatalf("claimed_at 不应为空（认领返回行必带租约）")
	}
	return *h.ClaimedAt
}

func deliveredOutboundClaim(t *testing.T, row *model.MessageHub) dto.BridgeOutboundAckItem {
	t.Helper()
	return dto.BridgeOutboundAckItem{BridgeOutboundClaim: dto.BridgeOutboundClaim{
		TenantID: row.TenantID, Platform: row.GroupCode, AccountID: row.AccountID,
		MsgID: row.MsgID, ConversationID: row.ConversationID,
		ClaimedAt: mustClaimedAt(t, row), PushAttempts: row.PushAttempts,
	}, Status: model.BridgeAckStatusDelivered}
}

func seedLegacyClaimLeases(t *testing.T, msgIDs ...string) []*model.MessageHub {
	t.Helper()
	rows := make([]*model.MessageHub, 0, len(msgIDs))
	for _, msgID := range msgIDs {
		row := hubRow(t, msgID)
		if _, ok := row.Extra["outbound_protocol"]; ok {
			t.Fatalf("旧协议夹具不得携带v4认领标记：%+v", row.Extra)
		}
		claimed := time.Now().UTC().Truncate(time.Microsecond)
		row.Status, row.ClaimedAt, row.PushAttempts = "inflight", &claimed, row.PushAttempts+1
		ctx := tenant.ContextWithDefault(context.Background())
		if err := db.GetDB().WithContext(ctx).Model(row).Updates(map[string]any{
			"status": row.Status, "claimed_at": claimed, "push_attempts": row.PushAttempts,
		}).Error; err != nil {
			t.Fatal(err)
		}
		rows = append(rows, row)
	}
	return rows
}

func TestPipeline_AckOutboundDetailed_DelegationClassification(t *testing.T) {
	p, ingress := newAckFencePipeline(t)
	ctx := tenant.ContextWithDefault(context.Background())

	const (
		channel   = "douyin"
		accountID = "acc_detailed_1"
		conv      = "conv_detailed_1"
	)
	idA := seedLegacyOutbound(t, ingress, channel, accountID, conv, "detailed A")
	idB := seedLegacyOutbound(t, ingress, channel, accountID, conv, "detailed B")
	idOther := seedLegacyOutbound(t, ingress, channel, "acc_detailed_other", conv, "detailed other")
	const idGhost = "detail-msg-not-exist"

	hubs := seedLegacyClaimLeases(t, idA, idB)
	if len(hubs) != 2 {
		t.Fatalf("应认领到本账号 2 条，实际 %d", len(hubs))
	}

	res, err := p.AckOutboundDetailed(ctx, channel, accountID, []string{idA, idB, idGhost, idOther}, "", model.BridgeAckStatusDelivered, nil, nil)
	if err != nil {
		t.Fatalf("AckOutboundDetailed 不应失败: %v", err)
	}
	if res.AckedItemsCount != 2 {
		t.Errorf("AckedItemsCount = %d, want 2", res.AckedItemsCount)
	}
	if res.NotFoundCount != 1 || res.NotInScopeCount != 1 {
		t.Errorf("NotFound/NotInScope = %d/%d, want 1/1", res.NotFoundCount, res.NotInScopeCount)
	}
	byID := map[string]OutboundAckItem{}
	for _, it := range res.Items {
		byID[it.MsgID] = it
	}
	if it := byID[idA]; it.Status != model.BridgeAckStatusAcked {
		t.Errorf("idA 分类 = %q, want acked", it.Status)
	}
	if it := byID[idB]; it.Status != model.BridgeAckStatusAcked {
		t.Errorf("idB 分类 = %q, want acked", it.Status)
	}
	if it := byID[idGhost]; it.Status != model.BridgeAckStatusNotFound {
		t.Errorf("idGhost 分类 = %q, want not_found", it.Status)
	}
	if it := byID[idOther]; it.Status != model.BridgeAckStatusNotInScope {
		t.Errorf("idOther 分类 = %q, want not_in_scope", it.Status)
	}

	res2, err := p.AckOutboundDetailed(ctx, channel, accountID, []string{idA, idB}, "", model.BridgeAckStatusDelivered, nil, nil)
	if err != nil {
		t.Fatalf("重 ack 不应失败: %v", err)
	}
	if res2.DuplicateCount != 2 {
		t.Errorf("重 ack DuplicateCount = %d, want 2", res2.DuplicateCount)
	}
	if got := hubRow(t, idA).Status; got != model.BridgeAckStatusDelivered {
		t.Errorf("idA 状态 = %q, want delivered", got)
	}
}

func TestPipeline_AckOutboundDetailed_FailedPath(t *testing.T) {
	p, ingress := newAckFencePipeline(t)
	ctx := tenant.ContextWithDefault(context.Background())

	const (
		channel   = "douyin"
		accountID = "acc_detailed_failed"
		conv      = "conv_detailed_failed"
	)
	idF := seedLegacyOutbound(t, ingress, channel, accountID, conv, "detailed failed")

	seedLegacyClaimLeases(t, idF)

	res, err := p.AckOutboundDetailed(ctx, channel, accountID, []string{idF}, "", model.BridgeAckStatusFailed, nil, nil)
	if err != nil {
		t.Fatalf("AckOutboundDetailed(failed) 不应失败: %v", err)
	}
	if res.FailedItemsCount != 1 || len(res.Items) != 1 || res.Items[0].Status != model.BridgeAckStatusFailed {
		t.Errorf("failed 分类异常: count=%d items=%+v", res.FailedItemsCount, res.Items)
	}
	if got := hubRow(t, idF).Status; got != model.BridgeAckStatusFailed {
		t.Errorf("行状态 = %q, want failed（停止重推）", got)
	}
}

func TestPipeline_ClaimOutbound_ExposesClaimLeaseFields(t *testing.T) {
	p, ingress := newOutboundClaimPipeline(t)

	const (
		channel   = "douyin"
		accountID = "acc_lease_1"
		conv      = "conv_lease_1"
	)
	ctx := localBridgeSubmitContext(t, tenant.ContextWithDefault(context.Background()), channel, accountID)
	msgID := seedClaimableHumanReply(t, ctx, ingress, model.MessageHub{
		GroupCode: channel, AccountID: accountID, ConversationID: conv, Content: "lease row",
	})

	hubs, err := p.ClaimOutbound(ctx, channel, accountID, 10)
	if err != nil {
		t.Fatalf("ClaimOutbound 不应失败: %v", err)
	}
	if len(hubs) != 1 || hubs[0].MsgID != msgID {
		t.Fatalf("应认领到 1 条 %s，实际 %+v", msgID, hubs)
	}
	h := hubs[0]
	if h.ClaimedAt == nil {
		t.Error("认领返回行 ClaimedAt 不应为空（栅栏锚点必须随认领透出）")
	}
	if h.PushAttempts != 1 {
		t.Errorf("首次认领 PushAttempts = %d, want 1", h.PushAttempts)
	}

	if err := ingressRawShiftClaimedAt(t, ctx, channel, msgID); err != nil {
		t.Fatalf("拨动 claimed_at 失败: %v", err)
	}
	again, err := p.ClaimOutbound(ctx, channel, accountID, 10)
	if err != nil || len(again) != 1 || again[0].MsgID != msgID {
		t.Fatalf("回收重领应取回同一条 %s，实际 %+v，错误 %v", msgID, again, err)
	}
	if again[0].PushAttempts != 2 {
		t.Errorf("重领后 PushAttempts = %d, want 2", again[0].PushAttempts)
	}
	if !mustClaimedAt(t, again[0]).After(mustClaimedAt(t, h)) {
		t.Error("重领后 claimed_at 应晚于首次认领")
	}
}

func ingressRawShiftClaimedAt(t *testing.T, ctx context.Context, channel, msgID string) error {
	t.Helper()
	database := db.GetDB()
	if database == nil {
		t.Fatal("测试 DB 未就绪")
	}
	stale := time.Now().Add(-2 * service.InboxOutboundClaimTimeout)
	return database.WithContext(ctx).Model(&model.MessageHub{}).
		Where("group_code = ? AND msg_id = ?", Default.GroupCodeOf(channel), msgID).
		Update("claimed_at", stale).Error
}

func TestPipeline_AckOutboundDetailed_Fence_MatchingClaimFlips(t *testing.T) {
	p, ingress := newAckFencePipeline(t)
	ctx := tenant.ContextWithDefault(context.Background())

	const (
		channel   = "douyin"
		accountID = "acc_fence_ok"
		conv      = "conv_fence_ok"
	)
	idM := seedLegacyOutbound(t, ingress, channel, accountID, conv, "fence match")

	hubs := seedLegacyClaimLeases(t, idM)
	lease := mustClaimedAt(t, hubs[0])

	res, err := p.AckOutboundDetailed(ctx, channel, accountID, []string{idM}, "", model.BridgeAckStatusDelivered, nil,
		AckOutboundClaimFence{idM: lease})
	if err != nil {
		t.Fatalf("栅栏 ack 不应失败: %v", err)
	}
	if res.AckedItemsCount != 1 {
		t.Errorf("栅栏匹配应翻转 1 条, got %d", res.AckedItemsCount)
	}
	if got := hubRow(t, idM).Status; got != model.BridgeAckStatusDelivered {
		t.Errorf("行状态 = %q, want delivered", got)
	}
}

func TestPipeline_AckOutboundDetailed_Fence_StaleClaimedAtNotFlipped(t *testing.T) {
	p, ingress := newAckFencePipeline(t)
	ctx := tenant.ContextWithDefault(context.Background())

	const (
		channel   = "douyin"
		accountID = "acc_fence_stale"
		conv      = "conv_fence_stale"
	)
	idS := seedLegacyOutbound(t, ingress, channel, accountID, conv, "fence stale")

	first := seedLegacyClaimLeases(t, idS)
	staleLease := mustClaimedAt(t, first[0])

	if err := ingressRawShiftClaimedAt(t, ctx, channel, idS); err != nil {
		t.Fatalf("拨动 claimed_at 失败: %v", err)
	}
	reclaimed := seedLegacyClaimLeases(t, idS)
	freshLease := mustClaimedAt(t, reclaimed[0])
	if !freshLease.After(staleLease) {
		t.Fatalf("重领应产生新租约: stale=%v fresh=%v", staleLease, freshLease)
	}

	res, err := p.AckOutboundDetailed(ctx, channel, accountID, []string{idS}, "", model.BridgeAckStatusDelivered, nil,
		AckOutboundClaimFence{idS: staleLease})
	if err != nil {
		t.Fatalf("过期租约 ack 不应报错: %v", err)
	}
	if res.AckedItemsCount != 0 || res.AffectedCount != 0 {
		t.Errorf("过期租约绝不能翻转: acked=%d affected=%d", res.AckedItemsCount, res.AffectedCount)
	}
	if res.DuplicateCount != 1 {
		t.Errorf("过期租约分类 = DuplicateCount %d, want 1", res.DuplicateCount)
	}
	row := hubRow(t, idS)
	if row.Status != "inflight" {
		t.Errorf("行状态 = %q, want 仍 inflight（未被旧 acker 覆盖）", row.Status)
	}
	if row.ClaimedAt == nil || !row.ClaimedAt.Equal(freshLease) {
		t.Errorf("行租约应仍是新认领的 claimed_at，实际 %v", row.ClaimedAt)
	}

	res2, err := p.AckOutboundDetailed(ctx, channel, accountID, []string{idS}, "", model.BridgeAckStatusDelivered, nil,
		AckOutboundClaimFence{idS: freshLease})
	if err != nil {
		t.Fatalf("新租约 ack 不应失败: %v", err)
	}
	if res2.AckedItemsCount != 1 {
		t.Errorf("新租约应翻转 1 条, got %d", res2.AckedItemsCount)
	}
	if got := hubRow(t, idS).Status; got != model.BridgeAckStatusDelivered {
		t.Errorf("行状态 = %q, want delivered", got)
	}
}

func TestPipeline_AckOutboundDetailed_Fence_AbsentLegacyBehavior(t *testing.T) {
	p, ingress := newAckFencePipeline(t)
	ctx := tenant.ContextWithDefault(context.Background())

	const (
		channel   = "douyin"
		accountID = "acc_fence_none"
		conv      = "conv_fence_none"
	)
	idN := seedLegacyOutbound(t, ingress, channel, accountID, conv, "fence absent legacy")

	res, err := p.AckOutboundDetailed(ctx, channel, accountID, []string{idN}, "", model.BridgeAckStatusDelivered, nil, nil)
	if err != nil {
		t.Fatalf("legacy ack 不应失败: %v", err)
	}
	if res.AckedItemsCount != 1 {
		t.Errorf("legacy（无栅栏）应翻转 pending 行 1 条, got %d", res.AckedItemsCount)
	}
	if got := hubRow(t, idN).Status; got != model.BridgeAckStatusDelivered {
		t.Errorf("行状态 = %q, want delivered", got)
	}
}

func TestPipeline_AckOutbound_LegacyZeroBehaviorChange(t *testing.T) {
	p, ingress := newAckFencePipeline(t)
	ctx := tenant.ContextWithDefault(context.Background())

	const (
		channel   = "douyin"
		accountID = "acc_legacy_ack"
		conv      = "conv_legacy_ack"
	)
	idPending := seedLegacyOutbound(t, ingress, channel, accountID, conv, "legacy pending")
	idInflight := seedLegacyOutbound(t, ingress, channel, accountID, conv, "legacy inflight")

	seedLegacyClaimLeases(t, idInflight)

	n, err := p.AckOutbound(ctx, channel, accountID, []string{idPending, idInflight})
	if err != nil {
		t.Fatalf("legacy ack 不应失败: %v", err)
	}
	if n != 2 {
		t.Errorf("legacy ack 翻转行数 = %d, want 2（pending/inflight 均可翻转，语义零变化）", n)
	}
	if got := hubRow(t, idPending).Status; got != model.BridgeAckStatusDelivered {
		t.Errorf("pending 行状态 = %q, want delivered", got)
	}
	if got := hubRow(t, idInflight).Status; got != model.BridgeAckStatusDelivered {
		t.Errorf("inflight 行状态 = %q, want delivered", got)
	}

	n2, err := p.AckOutbound(ctx, channel, accountID, []string{idPending, idInflight})
	if err != nil || n2 != 0 {
		t.Errorf("重 ack 应幂等返回 0, got n=%d err=%v", n2, err)
	}
}

func TestPipeline_AckOutboundDetailed_Fence_ConcurrentAckersSingleWinner(t *testing.T) {
	p, ingress := newAckFencePipeline(t)
	ctx := tenant.ContextWithDefault(context.Background())

	const (
		channel   = "douyin"
		accountID = "acc_fence_race"
		conv      = "conv_fence_race"
	)
	idR := seedLegacyOutbound(t, ingress, channel, accountID, conv, "fence race")

	hubs := seedLegacyClaimLeases(t, idR)
	lease := mustClaimedAt(t, hubs[0])

	const racers = 2
	type outcome struct {
		acked     int
		duplicate int
		affected  int
	}
	results := make([]outcome, racers)
	var wg sync.WaitGroup
	for i := 0; i < racers; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			res, err := p.AckOutboundDetailed(ctx, channel, accountID, []string{idR}, "", model.BridgeAckStatusDelivered, nil,
				AckOutboundClaimFence{idR: lease})
			if err != nil {
				t.Errorf("竞速 ack 不应报错: %v", err)
				return
			}
			results[idx] = outcome{acked: res.AckedItemsCount, duplicate: res.DuplicateCount, affected: res.AffectedCount}
		}(i)
	}
	wg.Wait()

	totalAcked, totalDup, totalAffected := 0, 0, 0
	for _, r := range results {
		totalAcked += r.acked
		totalDup += r.duplicate
		totalAffected += r.affected
	}
	if totalAcked != 1 || totalAffected != 1 {
		t.Errorf("仅应一个 acker 成功: acked=%d affected=%d (want 1/1)", totalAcked, totalAffected)
	}
	if totalDup != racers-1 {
		t.Errorf("败者应归 duplicate: %d (want %d)", totalDup, racers-1)
	}
	if got := hubRow(t, idR).Status; got != model.BridgeAckStatusDelivered {
		t.Errorf("行状态 = %q, want delivered", got)
	}
}

func TestPipeline_LegacyAckRejectsProtocol4Claims(t *testing.T) {
	p, ingress := newOutboundClaimPipeline(t)
	const channel, accountID, conv = "douyin", "protocol4-account", "protocol4-conversation"
	ctx := localBridgeSubmitContext(t, tenant.ContextWithDefault(context.Background()), channel, accountID)
	msgID := seedClaimableHumanReply(t, ctx, ingress, model.MessageHub{
		GroupCode: channel, AccountID: accountID, ConversationID: conv, Content: "protocol4-legacy-denied",
	})
	rows, err := p.ClaimOutbound(ctx, channel, accountID, 1)
	if err != nil || len(rows) != 1 || rows[0].MsgID != msgID {
		t.Fatalf("v4领取夹具失败：rows=%+v err=%v", rows, err)
	}
	if n, err := p.AckOutbound(ctx, channel, accountID, []string{msgID}); err != nil || n != 0 {
		t.Fatalf("无scope ACK不得绕过提交许可：n=%d err=%v", n, err)
	}
	for _, fence := range []AckOutboundClaimFence{nil, {msgID: mustClaimedAt(t, rows[0])}} {
		result, err := p.AckOutboundDetailed(ctx, channel, accountID, []string{msgID}, conv, model.BridgeAckStatusDelivered, nil, fence)
		if err != nil || result.AffectedCount != 0 {
			t.Fatalf("旧详细ACK即使有时间栅栏也不得确认v4：result=%+v err=%v", result, err)
		}
	}
	if row := hubRow(t, msgID); row.Status != "inflight" {
		t.Fatalf("旧ACK不得改变v4租约：%+v", row)
	}
}
