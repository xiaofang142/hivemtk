package channelgw

import (
	"context"
	"sync"
	"testing"
	"time"

	"hivemtk-user/internal/capregistry"
	"hivemtk-user/internal/dto"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/channelgroup"
	"hivemtk-user/internal/pkg/db"
	"hivemtk-user/internal/pkg/edition"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil/inboundfixture"
	"hivemtk-user/internal/service"
)

const (
	cg01Channel   = "douyin"
	cg01AccountA1 = "cs01-acc-a1"
	cg01ConvA     = "cs01-conv-a1-001"
	cg01CustA     = "cs01-openid-a-001"
	cg01EventA    = "cs01-evt-a-0001"

	cg01Reply = "CS01-FAQ-5199 标准版 1999 元/年。"
)

type cg01CountingTrigger struct {
	mu    sync.Mutex
	calls int
	last  map[string]string
}

func (f *cg01CountingTrigger) TriggerInboundAI(_ context.Context, channel, accountID, conversationID, customerID, content, eventID string, _ ...service.TriggerInboundOption) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	f.last = map[string]string{
		"channel": channel, "account": accountID, "conv": conversationID,
		"cust": customerID, "content": content, "event": eventID,
	}
}

func (f *cg01CountingTrigger) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls
}

func (f *cg01CountingTrigger) snapshot() map[string]string {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make(map[string]string, len(f.last))
	for k, v := range f.last {
		out[k] = v
	}
	return out
}

func cg01SampleFrame(eventID, content string) *IngestMessage {
	return &IngestMessage{
		EventID:        eventID,
		Channel:        cg01Channel,
		AccountID:      cg01AccountA1,
		ConversationID: cg01ConvA,
		SenderID:       cg01CustA,
		ReceiverID:     cg01AccountA1,
		SenderType:     "customer",
		MsgType:        "text",
		Content:        content,
		Timestamp:      time.Now().UnixMilli(),
	}
}

func cg01Pipeline(t *testing.T) (context.Context, IngressPipeline, *cg01CountingTrigger, *service.InboxIngressService) {
	t.Helper()
	return newChannelReplyPipeline(t, cg01Channel, cg01AccountA1)
}

func newChannelReplyPipeline(
	t *testing.T,
	channelCode, accountName string,
) (context.Context, IngressPipeline, *cg01CountingTrigger, *service.InboxIngressService) {
	t.Helper()
	ctx := edition.WithContext(tenant.ContextWithDefault(context.Background()), edition.TypeCustom)
	database := inboundfixture.NewTestDB(t,
		&model.ReplyMessageScope{}, &model.ReplyMessageReceipt{}, &model.ReplyMessageBatch{},
		&model.DelayedOutboundReply{},
	)
	channel := model.Channel{TenantID: tenant.DefaultTenantID, Name: channelCode, Code: channelCode, Enabled: true}
	if err := database.WithContext(ctx).Create(&channel).Error; err != nil {
		t.Fatalf("创建渠道 %s 失败，错误 %v", channelCode, err)
	}
	agentID := uint(8)
	if err := database.WithContext(ctx).Create(&model.ChannelAccount{
		TenantID: channel.TenantID, GroupCode: channelgroup.LegacyChannelGroupCode(channelCode),
		Name: accountName, IdentifyCode: "cid_" + accountName, DataScope: "{}",
		Status: 1, AutoReplyAgentID: &agentID, PrivateReplyEnabled: true, PrivateReplyMessageThreshold: 1,
	}).Error; err != nil {
		t.Fatalf("创建自动回复账号 %s 失败，错误 %v", accountName, err)
	}
	ingress := service.NewInboxIngressService(capregistry.AuthorizeBridgeSubmission)
	tr := &cg01CountingTrigger{}
	ingress.SetAITrigger(tr)
	return ctx, NewPipeline(ingress), tr, ingress
}

func TestIngressCS01_PipelineDouyinSampleA_BatchPerEventContract(t *testing.T) {
	ctx, p, tr, _ := cg01Pipeline(t)

	res, err := p.IngestBatch(ctx, []*model.MessageEvent{cg01SampleFrame(cg01EventA, "你们的标准版套餐多少钱？").ToEvent("ws")})
	if err != nil {
		t.Fatalf("样本①入站失败: %v", err)
	}
	if !res.TriggeredAI {
		t.Error("triggered_ai 应为 true（管道按协议回读触发事实）")
	}
	if len(res.PerEvent) != 1 || res.PerEvent[0] == nil {
		t.Fatalf("per_event[0] 必须非空回读: %+v", res.PerEvent)
	}
	ev := res.PerEvent[0]
	if !ev.Accepted {
		t.Error("accepted = false（期望一条有效入站）")
	}
	if ev.HumanLocked {
		t.Error("样本①新访客不应 human_locked")
	}
	if !ev.QueuedForAI {
		t.Errorf("queued_for_ai = false，reason=%q", ev.Reason)
	}
	if ev.Reason != "batched; will be merged and triggered at batch end" {
		t.Errorf("reason = %q，期望批次路径的实际协议值（合并到批尾触发）", ev.Reason)
	}
	if tr.count() != 1 {
		t.Fatalf("AI 触发应恰 1 次，实际 %d", tr.count())
	}
	if tr.snapshot()["channel"] != cg01Channel || tr.snapshot()["account"] != cg01AccountA1 ||
		tr.snapshot()["conv"] != cg01ConvA || tr.snapshot()["event"] != cg01EventA {
		t.Errorf("触发身份元组不符: %+v", tr.snapshot())
	}
}

func TestPersistBridgeCS01_SampleA_OutboundClaimAckReconciliation(t *testing.T) {
	ctx, p, _, ingress := cg01Pipeline(t)
	service.SetBridgeChannels([]string{cg01Channel})
	t.Cleanup(func() { service.SetBridgeChannels(Default.Names()) })
	previous := service.GlobalInboxIngressService()
	service.SetGlobalInboxIngressService(ingress)
	t.Cleanup(func() { service.SetGlobalInboxIngressService(previous) })
	ctx = localBridgeSubmitContext(t, ctx, cg01Channel, cg01AccountA1)

	if err := service.DeliverBridgeOutbound(ctx, cg01Channel, cg01AccountA1, cg01ConvA, "text", cg01Reply, "cs01-evt-a-0009"); err != nil {
		t.Fatalf("获准外发失败: %v", err)
	}
	requireBareBridgeOutboundUnclaimed(t, ctx, p, ingress, cg01Channel, cg01AccountA1)
	msgID := seedClaimableHumanReply(t, ctx, ingress, model.MessageHub{
		GroupCode: cg01Channel, AccountID: cg01AccountA1, ConversationID: cg01ConvA,
		ReceiverID: cg01CustA, Content: cg01Reply,
	})

	claimed, err := p.ClaimOutbound(ctx, cg01Channel, cg01AccountA1, 10)
	if err != nil || len(claimed) != 1 {
		t.Fatalf("认领应恰 1 条，实际 %d (err=%v)", len(claimed), err)
	}
	row := claimed[0]
	if row.MsgID != msgID || row.Status != "inflight" {
		t.Errorf("认领行 %s status=%s，期望 %s/inflight", row.MsgID, row.Status, msgID)
	}
	if row.ClaimedAt == nil {
		t.Error("认领返回行必须带 claimed_at（push_attempts/租约栅栏的凭据）")
	}
	if row.SenderID != cg01AccountA1 {
		t.Errorf("bridge 单一 sender：SenderID=%q 期望 ≡ accountID", row.SenderID)
	}
	if sourceID, _ := row.Extra["source_message_id"].(string); sourceID == "" || row.MsgID == sourceID {
		t.Errorf("出站消息必须关联独立入站来源，实际出站 %q，来源 %q", row.MsgID, sourceID)
	}

	item := deliveredOutboundClaim(t, row)
	if err := ingress.CommitOutboundClaim(ctx, cg01Channel, cg01AccountA1, item.BridgeOutboundClaim); err != nil {
		t.Fatalf("当前租约须获得唯一提交许可：%v", err)
	}
	acked, err := ingress.AckOutboundClaims(ctx, cg01Channel, cg01AccountA1, []dto.BridgeOutboundAckItem{item})
	if err != nil || acked.AffectedCount != 1 {
		t.Fatalf("首次ACK应确认1行，实际 result=%+v err=%v", acked, err)
	}
	res, err := ingress.AckOutboundClaims(ctx, cg01Channel, cg01AccountA1, []dto.BridgeOutboundAckItem{item})
	if err != nil {
		t.Fatalf("详细 ack 失败: %v", err)
	}
	if res.Items[0].Status != model.BridgeAckStatusDuplicate {
		t.Errorf("重复 ack 应归 duplicate，实际 %s（重复送达=0 的对账依据）", res.Items[0].Status)
	}

	again, err := p.ClaimOutbound(ctx, cg01Channel, cg01AccountA1, 10)
	if err != nil || len(again) != 0 {
		t.Errorf("delivered 后不得再被认领（重复送达=0），实际 %d 条 err=%v", len(again), err)
	}
}

func TestIngressCS01_ReplayNegative_DuplicateReasonWordlist(t *testing.T) {
	ctx, p, tr, _ := cg01Pipeline(t)

	const (
		replayConv    = "cs01-conv-a1-009"
		replayCust    = "cs01-openid-a-replay"
		replayContent = "CS01重放负例专用：查订单发货"
	)
	frame := cg01SampleFrame(cg01EventA, replayContent)
	frame.SenderID = replayCust
	frame.ConversationID = replayConv

	first, err := p.IngestBatch(ctx, []*model.MessageEvent{frame.ToEvent("ws")})
	if err != nil {
		t.Fatalf("首帧失败: %v", err)
	}
	if !first.PerEvent[0].QueuedForAI || tr.count() != 1 {
		t.Fatalf("首帧应触发 AI 1 次: %+v called=%d", first.PerEvent[0], tr.count())
	}

	replay, err := p.IngestBatch(ctx, []*model.MessageEvent{frame.ToEvent("ws")})
	if err != nil {
		t.Fatalf("重放帧失败: %v", err)
	}
	r := replay.PerEvent[0]
	if !r.Accepted {
		t.Error("重放帧应 accepted=true（幂等回执）")
	}
	if r.QueuedForAI || replay.TriggeredAI {
		t.Errorf("重放不得再触 AI: queued=%v triggered=%v", r.QueuedForAI, replay.TriggeredAI)
	}
	if !IsDuplicateReason(r.Reason) {
		t.Errorf("重放 reason %q 不在服务端明确重复结论词表——扩展侧将永久重报或永久闭嘴", r.Reason)
	}
	if tr.count() != 1 {
		t.Errorf("AI 触发应仍为 1 次，实际 %d（不重复触 AI）", tr.count())
	}
	var n int64
	if err := db.GetDB().WithContext(ctx).Model(&model.MessageHub{}).Where("msg_id = ?", cg01EventA).Count(&n).Error; err != nil {
		t.Fatalf("数行失败: %v", err)
	}
	if n != 1 {
		t.Errorf("同 event_id 库内行应仍 1 条（不增有效入站），实际 %d", n)
	}
	if err := db.GetDB().WithContext(ctx).Model(&model.ReplyMessageReceipt{}).Where("tenant_id = ?", tenant.DefaultTenantID).Count(&n).Error; err != nil || n != 1 {
		t.Fatalf("重放后应仍只有一条回复收据，实际 %d 条，错误 %v", n, err)
	}
}
