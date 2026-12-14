package service

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/pkg/tracing"
	"hivemtk-user/internal/repository"

	"gorm.io/gorm"
)

func TestSendOutboundQuietHoursDefersWithoutReportingFailure(t *testing.T) {
	useLegacyBridgeFixture(t)
	releaseReplyClaimForTest(t, "quiet-success-event", "quiet-human-event")
	database := outboundParityDB(t)
	service := newOutboundParityService(t, database)
	service.ingressSvc = nil
	sender := &lifecycleSenderStub{result: &OutboundResult{Queued: true}}
	service.senders[ChannelDouyin] = sender
	defer DisableAIQuietHoursForTest(false)()
	accountID := seedCanonicalOutboundAccount(t, database, tenant.DefaultTenantID, string(ChannelDouyin), "quiet-success")
	ctx := localBridgeSubmitContext(t, tenant.WithTenantID(context.Background(), tenant.DefaultTenantID), string(ChannelDouyin), accountID, "text")
	storeAIReplyQuietHoursFn(func(time.Time) bool { return true })
	source := outboundParitySource(tenant.DefaultTenantID, ChannelDouyin, accountID, "quiet-success-conversation")
	sent, sendErr := service.sendOutbound(ctx, ChannelDouyin, accountID,
		&ParsedPayload{EventID: "quiet-success-event", Sender: source.SenderID}, "quiet answer", source, nil)
	if !sent || sendErr != nil {
		t.Fatalf("deferred outbound must be accepted without a send failure: accepted=%v error=%v", sent, sendErr)
	}
	var outbound model.MessageHub
	if err := database.Where("platform = ? AND conversation_id = ? AND direction = 'outbound'", string(ChannelDouyin), source.ConversationID).First(&outbound).Error; err != nil {
		t.Fatal(err)
	}
	if outbound.Status != OutboundStatusPending || outbound.Extra["quiet_hours_hold"] != true {
		t.Fatalf("quiet outbound must remain pending and held: status=%q extra=%v", outbound.Status, outbound.Extra)
	}
	var delayed model.DelayedOutboundReply
	if err := database.Where("correlation_id = ?", hubCorrelationID(outbound.Extra)).First(&delayed).Error; err != nil {
		t.Fatalf("quiet outbound must retain its delayed task: %v", err)
	}
	if delayed.HubExtra["quiet_hours_hold"] != true || delayed.SenderID != source.SenderID || !delayed.SendAt.After(time.Now()) || delayed.SentAt != nil {
		t.Fatalf("静默延迟任务的范围、放行时间或状态错误 %v", delayed)
	}
	duplicate := &ParsedPayload{EventID: "quiet-success-event", Sender: source.SenderID}
	accepted, err := service.sendOutbound(ctx, ChannelDouyin, accountID, duplicate, "quiet answer", source, nil)
	if !accepted || err != nil || sender.calls != 0 {
		t.Fatalf("已暂存事件重复到达应仍为受理，受理 %v，错误 %v，调用次数 %d", accepted, err, sender.calls)
	}
	var taskCount int64
	if err := database.WithContext(ctx).Model(&model.DelayedOutboundReply{}).Where("correlation_id = ?", delayed.CorrelationID).Count(&taskCount).Error; err != nil || taskCount != 1 {
		t.Fatalf("重复事件应仅有一条暂存任务，任务数 %d，错误 %v", taskCount, err)
	}
	otherSource := *source
	otherSource.GroupID = "another-group"
	if accepted, _ := service.sendOutbound(ctx, ChannelDouyin, accountID, duplicate, "quiet answer", &otherSource, nil); accepted || sender.calls != 0 {
		t.Fatal("其他群不能借同一事件的去重记录取得受理结果")
	}
	otherSource = *source
	otherSource.Extra = model.JSONMap{"turn_id": strings.Repeat("a", 64)}
	if accepted, _ := service.sendOutbound(ctx, ChannelDouyin, accountID, duplicate, "quiet answer", &otherSource, nil); accepted || sender.calls != 0 {
		t.Fatal("冲突的业务轮次不能借同一事件的去重记录取得受理结果")
	}
	if err := database.WithContext(ctx).Model(&delayed).Updates(map[string]any{
		"status": model.DelayedStatusSending, "claim_token": "invalid-lease", "claimed_at": delayed.CreatedAt.Add(-time.Minute),
		"lease_until": time.Now().Add(time.Minute), "send_at": time.Now().Add(-time.Second),
	}).Error; err != nil {
		t.Fatal(err)
	}
	if accepted, err := service.sendOutbound(ctx, ChannelDouyin, accountID, duplicate, "quiet answer", source, nil); accepted || err != nil || sender.calls != 0 {
		t.Fatalf("认领时间早于任务创建时间不能确认受理，受理 %v，错误 %v，发送 %d", accepted, err, sender.calls)
	}
	if err := database.WithContext(ctx).Model(&delayed).Update("status", model.DelayedStatusUnknown).Error; err != nil {
		t.Fatal(err)
	}
	if accepted, _ := service.sendOutbound(ctx, ChannelDouyin, accountID, duplicate, "quiet answer", source, nil); accepted || sender.calls != 0 {
		t.Fatal("已转为未知的任务不能借同一事件的去重记录取得受理结果")
	}
	humanCtx := OutboundOriginToContext(ctx, OutboundOriginHuman)
	humanCtx = OutboundCorrelationToContext(humanCtx, "quiet-human")
	humanSent, humanErr := service.sendOutbound(humanCtx, ChannelDouyin, accountID,
		&ParsedPayload{EventID: "quiet-human-event", Sender: source.SenderID}, "human answer", source, nil)
	if humanSent || humanErr != nil || sender.calls != 0 {
		t.Fatalf("人工暂存须允许调用方查询延迟状态，实际发送 %v，错误 %v，调用次数 %d", humanSent, humanErr, sender.calls)
	}
	humanTask, err := service.delayedRepo.FindByCorrelationID(ctx, tenant.DefaultTenantID, "quiet-human")
	if err != nil || humanTask == nil || humanTask.Status != model.DelayedStatusPending || humanTask.Origin != string(OutboundOriginHuman) {
		t.Fatalf("未找到待发人工回复 %v，错误 %v", humanTask, err)
	}
}

func TestDelayedQuietReplayDuringQuietHoursOnlyRecoversExpiredLease(t *testing.T) {
	database := outboundParityDB(t)
	service := newOutboundParityService(t, database)
	defer DisableAIQuietHoursForTest(false)()
	storeAIReplyQuietHoursFn(func(time.Time) bool { return true })
	ctx := tenant.ContextWithDefault(context.Background())
	now := time.Now().Truncate(time.Microsecond)
	task := model.DelayedOutboundReply{
		TenantID: tenant.DefaultTenantID, Platform: "douyin", AccountID: "quiet-account", ConversationID: "quiet-window",
		SenderID: "customer", CorrelationID: "quiet-pending", Kind: model.DelayedKindQuietHours, HubExtra: model.JSONMap{"quiet_hours_hold": true},
		Status: model.DelayedStatusPending, SendAt: now.Add(-time.Minute), CreatedAt: now.Add(-time.Hour),
	}
	expired := task
	claimedAt := now.Add(-10 * time.Minute)
	leaseUntil := now.Add(-time.Minute)
	expired.Status, expired.CorrelationID = model.DelayedStatusSending, "quiet-expired"
	expired.ClaimToken, expired.ClaimedAt, expired.LeaseUntil = "quiet-expired-token", &claimedAt, &leaseUntil
	if err := database.WithContext(ctx).Create(&task).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.WithContext(ctx).Create(&expired).Error; err != nil {
		t.Fatal(err)
	}
	service.dispatchDueDelayedOutbound(context.Background())
	var pending, recovered model.DelayedOutboundReply
	if err := database.WithContext(ctx).First(&pending, task.ID).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.WithContext(ctx).First(&recovered, expired.ID).Error; err != nil {
		t.Fatal(err)
	}
	if pending.Status != model.DelayedStatusPending || pending.ClaimToken != "" || recovered.Status != model.DelayedStatusUnknown || recovered.SentAt != nil {
		t.Fatalf("静默期间只应回收过期租约，待发状态 %s，回收状态 %s", pending.Status, recovered.Status)
	}
}

func TestSendOutboundQuietHoursRollsBackWhenDelayedInsertFails(t *testing.T) {
	database := outboundParityDB(t)
	service := newOutboundParityService(t, database)
	service.ingressSvc = nil
	defer DisableAIQuietHoursForTest(false)()
	storeAIReplyQuietHoursFn(func(time.Time) bool { return true })
	accountID := seedCanonicalOutboundAccount(t, database, tenant.DefaultTenantID, string(ChannelCustom), "quiet-rollback")
	ctx := OutboundCorrelationToContext(tenant.ContextWithDefault(context.Background()), "quiet-rollback")
	source := outboundParitySource(tenant.DefaultTenantID, ChannelCustom, accountID, "quiet-rollback")
	payload := &ParsedPayload{EventID: "quiet-rollback-event", Sender: source.SenderID}
	releaseReplyClaimForTest(t, payload.EventID)
	sender := &lifecycleSenderStub{result: &OutboundResult{Sent: true}}
	service.senders[ChannelCustom] = sender
	invalid := OutboundSessionIDToContext(ctx, strings.Repeat("x", 121))
	accepted, err := service.sendOutbound(invalid, ChannelCustom, accountID, payload, "quiet answer", source, nil)
	if accepted || err == nil || sender.calls != 0 {
		t.Fatalf("延迟记录写入失败仍受理或发送，受理 %v，错误 %v，调用次数 %d", accepted, err, sender.calls)
	}
	var outboundCount, taskCount int64
	if err := database.WithContext(ctx).Model(&model.MessageHub{}).Where("conversation_id = ?", source.ConversationID).Count(&outboundCount).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.WithContext(ctx).Model(&model.DelayedOutboundReply{}).Where("conversation_id = ?", source.ConversationID).Count(&taskCount).Error; err != nil {
		t.Fatal(err)
	}
	if outboundCount != 0 || taskCount != 0 {
		t.Fatalf("延迟记录写入失败后应整笔回滚，正式行 %d，延迟任务 %d", outboundCount, taskCount)
	}
	accepted, err = service.sendOutbound(OutboundSessionIDToContext(ctx, "valid-session"), ChannelCustom, accountID, payload, "quiet answer", source, nil)
	if !accepted || err != nil || sender.calls != 0 {
		t.Fatalf("纠正会话标识后应能暂存，受理 %v，错误 %v，调用次数 %d", accepted, err, sender.calls)
	}
	stored, err := service.delayedRepo.FindByCorrelationID(ctx, tenant.DefaultTenantID, "quiet-rollback")
	if err != nil || stored == nil || stored.SessionID != "valid-session" || stored.Status != model.DelayedStatusPending {
		t.Fatalf("未找到纠正会话标识后的暂存记录，记录 %v，错误 %v", stored, err)
	}
}

func TestSendOutboundQuietHoursExistingPendingStaysHeldAfterInsertFailure(t *testing.T) {
	database := outboundParityDB(t)
	service := newOutboundParityService(t, database)
	service.ingressSvc = nil
	defer DisableAIQuietHoursForTest(false)()
	storeAIReplyQuietHoursFn(func(time.Time) bool { return true })
	accountID := seedCanonicalOutboundAccount(t, database, tenant.DefaultTenantID, string(ChannelCustom), "existing-pending")
	ctx := OutboundCorrelationToContext(tenant.ContextWithDefault(context.Background()), "existing-pending")
	source := outboundParitySource(tenant.DefaultTenantID, ChannelCustom, accountID, "existing-pending")
	payload := &ParsedPayload{EventID: "existing-pending-event", Sender: source.SenderID}
	releaseReplyClaimForTest(t, payload.EventID)
	sender := &lifecycleSenderStub{result: &OutboundResult{Sent: true}}
	service.senders[ChannelCustom] = sender
	row, err := newOutboundLifecycle(service.messageHubRepo).Begin(ctx, outboundLifecycleRequest{
		Channel: ChannelCustom, AccountID: accountID, Payload: payload, Source: source, Content: "existing answer", SessionID: strings.Repeat("x", 121),
	})
	if err != nil || quietHoursHeld(row) {
		t.Fatalf("构造已存在的待发行失败，错误 %v", err)
	}
	accepted, err := service.sendOutbound(ctx, ChannelCustom, accountID, payload, row.Content, source, nil)
	if accepted || err == nil || sender.calls != 0 {
		t.Fatalf("既有待发行的延迟写入失败仍受理或发送，受理 %v，错误 %v，发送 %d", accepted, err, sender.calls)
	}
	stored := readOutboundParityRow(t, database, ChannelCustom, "existing-pending")
	if stored.ID != row.ID || !quietHoursHeld(stored) || stored.Status != OutboundStatusPending {
		t.Fatalf("写入失败后既有待发行必须保留隔离，实际 %v", stored)
	}
	if task, err := service.delayedRepo.FindByCorrelationID(ctx, source.TenantID, "existing-pending"); err != nil || task != nil {
		t.Fatalf("失败后不得残留可投递任务，任务 %v，错误 %v", task, err)
	}
}

func TestSendOutboundQuietHoursStartsWhileCreatingCanonical(t *testing.T) {
	for _, scenario := range []string{"stage", "rollback"} {
		t.Run(scenario, func(t *testing.T) {
			database := outboundParityDB(t)
			service := newOutboundParityService(t, database)
			service.ingressSvc = nil
			defer DisableAIQuietHoursForTest(true)()
			correlationID := "quiet-switch-" + scenario
			ctx := OutboundCorrelationToContext(tenant.ContextWithDefault(context.Background()), correlationID)
			if scenario == "rollback" {
				ctx = OutboundSessionIDToContext(ctx, strings.Repeat("x", 121))
			}
			accountID := seedCanonicalOutboundAccount(t, database, tenant.DefaultTenantID, string(ChannelCustom), correlationID)
			source := outboundParitySource(tenant.DefaultTenantID, ChannelCustom, accountID, correlationID)
			payload := &ParsedPayload{EventID: correlationID, Sender: source.SenderID}
			releaseReplyClaimForTest(t, payload.EventID)
			sender := &lifecycleSenderStub{result: &OutboundResult{Sent: true}}
			service.senders[ChannelCustom] = sender
			msgID := outboundHubMsgID(ChannelCustom, correlationID)
			switched := false
			callback := "quiet-switch:" + scenario
			if err := database.Callback().Create().After("gorm:commit_or_rollback_transaction").Register(callback, func(tx *gorm.DB) {
				row, ok := tx.Statement.Dest.(*model.MessageHub)
				if !ok || row.MsgID != msgID || tx.Error != nil || switched {
					return
				}
				switched = true
				storeAIReplyQuietHoursFn(func(time.Time) bool { return true })
				var visible int64
				if err := database.WithContext(ctx).Model(&model.MessageHub{}).Where("msg_id = ?", msgID).Count(&visible).Error; err != nil || visible != 0 {
					t.Errorf("静默切换时其他连接提前看到了出站行，行数 %d，错误 %v", visible, err)
				}
			}); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { database.Callback().Create().Remove(callback) })
			accepted, sendErr := service.sendOutbound(ctx, ChannelCustom, accountID, payload, "switch answer", source, nil)
			if !switched || sender.calls != 0 {
				t.Fatalf("写入期间切换静默应阻止直发，切换 %v，发送 %d", switched, sender.calls)
			}
			task, err := service.delayedRepo.FindByCorrelationID(ctx, source.TenantID, correlationID)
			if err != nil {
				t.Fatal(err)
			}
			if scenario == "rollback" {
				var remaining int64
				if err := database.WithContext(ctx).Model(&model.MessageHub{}).Where("msg_id = ?", msgID).Count(&remaining).Error; err != nil || remaining != 0 || accepted || sendErr == nil || task != nil {
					t.Fatalf("切换后暂存失败必须回滚新出站，记录数 %d，任务 %v，受理 %v，发送错误 %v，查询错误 %v", remaining, task, accepted, sendErr, err)
				}
				return
			}
			row := readOutboundParityRow(t, database, ChannelCustom, correlationID)
			if !accepted || sendErr != nil || !quietHoursHeld(row) || task == nil || task.Kind != model.DelayedKindQuietHours || task.Status != model.DelayedStatusPending {
				t.Fatalf("切换后应隔离并暂存，受理 %v，错误 %v，出站 %v，任务 %v", accepted, sendErr, row, task)
			}
		})
	}
}

func TestSendOutboundQuietHoursDelayCreationFailureFailsClosed(t *testing.T) {
	useLegacyBridgeFixture(t)
	releaseReplyClaimForTest(t, "quiet-failure-event")
	database := outboundParityDB(t)
	service := newOutboundParityService(t, database)
	service.delayedRepo = nil
	service.ingressSvc = nil
	defer DisableAIQuietHoursForTest(false)()
	accountID := seedCanonicalOutboundAccount(t, database, tenant.DefaultTenantID, string(ChannelDouyin), "quiet-failure")
	ctx := localBridgeSubmitContext(t, tenant.WithTenantID(context.Background(), tenant.DefaultTenantID), string(ChannelDouyin), accountID, "text")
	storeAIReplyQuietHoursFn(func(time.Time) bool { return true })
	sender := &lifecycleSenderStub{result: &OutboundResult{Sent: true}}
	service.senders[ChannelDouyin] = sender
	source := outboundParitySource(tenant.DefaultTenantID, ChannelDouyin, accountID, "quiet-failure-conversation")
	accepted, sendErr := service.sendOutbound(ctx, ChannelDouyin, accountID,
		&ParsedPayload{EventID: "quiet-failure-event", Sender: source.SenderID}, "quiet answer", source, nil)
	if accepted || sendErr == nil {
		t.Fatalf("failed delay persistence must reject without claiming success: accepted=%v error=%v", accepted, sendErr)
	}
	if sender.calls != 0 {
		t.Fatalf("quiet delay failure must not call the sender: %d", sender.calls)
	}
	var outbound model.MessageHub
	if err := database.Where("platform = ? AND conversation_id = ? AND direction = 'outbound'", string(ChannelDouyin), source.ConversationID).First(&outbound).Error; err != nil {
		t.Fatal(err)
	}
	if outbound.Status != OutboundStatusPending || outbound.Extra["quiet_hours_hold"] != true {
		t.Fatalf("failed deferred outbound must stay held: status=%q extra=%v", outbound.Status, outbound.Extra)
	}
	var retryCount int64
	if err := database.Model(&model.DelayedOutboundReply{}).Where("correlation_id = ? AND kind = ?", hubCorrelationID(outbound.Extra), model.DelayedKindSendRetry).Count(&retryCount).Error; err != nil {
		t.Fatal(err)
	}
	if retryCount != 0 {
		t.Fatalf("delay persistence failure must not create an automatic send retry: %d", retryCount)
	}
}

type quietHoursConflictFailure struct {
	*lifecycleStoreStub
	checks int
}

func (store *quietHoursConflictFailure) FindConflictingOutboundReply(context.Context, *model.MessageHub) (*model.MessageHub, error) {
	store.checks++
	return nil, errors.New("合成查重失败")
}

func TestSendOutboundQuietHoursEarlyFailuresNeverCreateSendRetry(t *testing.T) {
	useLegacyBridgeFixture(t)
	database := outboundParityDB(t)
	service := newOutboundParityService(t, database)
	service.ingressSvc = nil
	defer DisableAIQuietHoursForTest(false)()
	storeAIReplyQuietHoursFn(func(time.Time) bool { return true })
	accountID := seedCanonicalOutboundAccount(t, database, tenant.DefaultTenantID, string(ChannelDouyin), "quiet-prepare")
	ctx := localBridgeSubmitContext(t, tenant.ContextWithDefault(context.Background()), string(ChannelDouyin), accountID, "text")
	sender := &lifecycleSenderStub{result: &OutboundResult{Queued: true}}
	service.senders[ChannelDouyin] = sender
	for _, stage := range []string{"conflict", "prepare"} {
		t.Run(stage, func(t *testing.T) {
			eventID := "quiet-early-" + stage
			releaseReplyClaimForTest(t, eventID)
			store := newLifecycleStoreStub()
			conflict := &quietHoursConflictFailure{lifecycleStoreStub: store}
			if stage == "conflict" {
				service.outboundLifecycleStore = conflict
			} else {
				store.prepareErr = errors.New("connection refused")
				service.outboundLifecycleStore = store
			}
			source := outboundParitySource(tenant.DefaultTenantID, ChannelDouyin, accountID, eventID)
			accepted, err := service.sendOutbound(ctx, ChannelDouyin, accountID, &ParsedPayload{EventID: eventID, Sender: source.SenderID}, "quiet early failure", source, nil)
			if accepted || err == nil || sender.calls != 0 || store.settleCalls != 0 || conflict.checks+store.prepareCalls != 1 {
				t.Fatalf("静默前置故障处理异常，受理 %v，错误 %v，发送 %d，查重 %d，写入 %d", accepted, err, sender.calls, conflict.checks, store.prepareCalls)
			}
			var count int64
			if err := database.WithContext(ctx).Model(&model.DelayedOutboundReply{}).Where("conversation_id = ?", source.ConversationID).Count(&count).Error; err != nil || count != 0 {
				t.Fatalf("静默前置失败不得产生重试任务，实际 %d，错误 %v", count, err)
			}
		})
	}
}

func TestSendOutboundQuietHoursExistingHoldRestoresMissingTask(t *testing.T) {
	useLegacyBridgeFixture(t)
	releaseReplyClaimForTest(t, "quiet-existing-event", "quiet-same-event", "quiet-terminal-event", "quiet-without-lease")
	database := outboundParityDB(t)
	service := newOutboundParityService(t, database)
	service.ingressSvc = nil
	defer DisableAIQuietHoursForTest(true)()
	accountID := seedCanonicalOutboundAccount(t, database, tenant.DefaultTenantID, string(ChannelDouyin), "quiet-existing-hold")
	source := outboundParitySource(tenant.DefaultTenantID, ChannelDouyin, accountID, "quiet-existing-hold-conversation")
	ctx := localBridgeSubmitContext(t, tenant.WithTenantID(context.Background(), tenant.DefaultTenantID), string(ChannelDouyin), accountID, "text")
	ctx = OutboundCorrelationToContext(ctx, "quiet-existing-held-correlation")
	storeAIReplyQuietHoursFn(func(time.Time) bool { return false })
	row, err := newOutboundLifecycle(service.messageHubRepo).Begin(ctx, outboundLifecycleRequest{
		Channel: ChannelDouyin, AccountID: accountID, Payload: &ParsedPayload{EventID: "quiet-existing-event"},
		Content: "held answer", Source: source, QuietHoursDeferred: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	sender := &lifecycleSenderStub{result: &OutboundResult{Sent: true}}
	service.senders[ChannelDouyin] = sender
	accepted, sendErr := service.sendOutbound(ctx, ChannelDouyin, accountID,
		&ParsedPayload{EventID: "quiet-existing-event", Sender: source.SenderID}, "different answer", source, nil)
	if !accepted || sendErr != nil || sender.calls != 0 {
		t.Fatalf("ordinary retry must remain accepted without bypassing an existing quiet hold: accepted=%v error=%v sender calls=%d", accepted, sendErr, sender.calls)
	}
	var stored model.MessageHub
	if err := database.First(&stored, row.ID).Error; err != nil {
		t.Fatal(err)
	}
	if stored.Extra["quiet_hours_hold"] != true {
		t.Fatal("refused retry must preserve the quiet hold")
	}
	var delayed model.DelayedOutboundReply
	if err := database.Where("tenant_id = ? AND correlation_id = ?", tenant.DefaultTenantID, "quiet-existing-held-correlation").First(&delayed).Error; err != nil {
		t.Fatalf("existing held canonical row must restore its missing delayed task: %v", err)
	}
	if delayed.Status != model.DelayedStatusPending || delayed.Kind != model.DelayedKindQuietHours || delayed.AccountID != accountID || delayed.ConversationID != source.ConversationID || delayed.Content != row.Content {
		t.Fatalf("restored quiet task scope or state mismatch: %+v", delayed)
	}
	accepted, sendErr = service.sendOutbound(ctx, ChannelDouyin, accountID,
		&ParsedPayload{EventID: "quiet-same-event", Sender: source.SenderID}, row.Content, source, nil)
	if !accepted || sendErr != nil || sender.calls != 0 {
		t.Fatalf("同一条静默回复重复入队应复用任务，受理 %v，错误 %v，调用次数 %d", accepted, sendErr, sender.calls)
	}
	accepted, sendErr = service.sendOutbound(DelayedReplayToContext(ctx), ChannelDouyin, accountID,
		&ParsedPayload{EventID: "quiet-without-lease", Sender: source.SenderID}, row.Content, source, nil)
	if accepted || sendErr == nil || sender.calls != 0 {
		t.Fatalf("仅携带重放标记不得跳过租约，受理 %v，错误 %v，调用次数 %d", accepted, sendErr, sender.calls)
	}
	if err := database.Model(&delayed).Update("status", model.DelayedStatusUnknown).Error; err != nil {
		t.Fatal(err)
	}
	accepted, sendErr = service.sendOutbound(ctx, ChannelDouyin, accountID,
		&ParsedPayload{EventID: "quiet-terminal-event", Sender: source.SenderID}, row.Content, source, nil)
	if accepted || sendErr == nil || sender.calls != 0 {
		t.Fatalf("不得重新受理结果未知的任务，受理 %v，错误 %v，调用次数 %d", accepted, sendErr, sender.calls)
	}
}

func TestSendOutboundQuietHoursLegacyTerminalIntentBlocksDirectSend(t *testing.T) {
	database := outboundParityDB(t)
	service := newOutboundParityService(t, database)
	service.ingressSvc = nil
	defer DisableAIQuietHoursForTest(true)()
	accountID := seedCanonicalOutboundAccount(t, database, tenant.DefaultTenantID, string(ChannelCustom), "quiet-old-terminal")
	sender := &lifecycleSenderStub{result: &OutboundResult{Sent: true}}
	service.senders[ChannelCustom] = sender
	for _, status := range []string{model.DelayedStatusUnknown, model.DelayedStatusSuperseded} {
		t.Run(status, func(t *testing.T) {
			correlationID := "quiet-legacy-" + status
			ctx := OutboundCorrelationToContext(tenant.ContextWithDefault(context.Background()), correlationID)
			source := outboundParitySource(tenant.DefaultTenantID, ChannelCustom, accountID, correlationID)
			payload := &ParsedPayload{EventID: correlationID, Sender: source.SenderID}
			releaseReplyClaimForTest(t, payload.EventID)
			row, err := newOutboundLifecycle(service.messageHubRepo).Begin(ctx, outboundLifecycleRequest{
				Channel: ChannelCustom, AccountID: accountID, Source: source, Payload: payload, Content: "legacy answer",
			})
			if err != nil {
				t.Fatal(err)
			}
			task := newDelayedOutboundRecord(ctx, ChannelCustom, accountID, payload, row.Content, row, nil, model.DelayedKindQuietHours)
			task.Status, task.SendAt = status, time.Now().Add(-time.Hour)
			if err := database.WithContext(ctx).Create(task).Error; err != nil {
				t.Fatal(err)
			}
			accepted, err := service.sendOutbound(ctx, ChannelCustom, accountID, payload, row.Content, source, nil)
			if accepted || err == nil || sender.calls != 0 {
				t.Fatalf("历史终态记录不得再次触发直发，受理 %v，错误 %v，调用次数 %d", accepted, err, sender.calls)
			}
		})
	}
}

func TestSendOutboundQuietHoursRejectsAmbiguousPendingCanonical(t *testing.T) {
	database := outboundParityDB(t)
	service := newOutboundParityService(t, database)
	service.ingressSvc = nil
	defer DisableAIQuietHoursForTest(true)()
	accountID := seedCanonicalOutboundAccount(t, database, tenant.DefaultTenantID, string(ChannelCustom), "quiet-ambiguous")
	sender := &lifecycleSenderStub{result: &OutboundResult{Sent: true}}
	service.senders[ChannelCustom] = sender
	for _, scenario := range []struct {
		name  string
		key   string
		value any
	}{
		{"unknown", "unknown", "true"},
		{"partial", "partial", true},
		{"history", "history_only", true},
		{"audit", "delivery_kind", "audit"},
		{"previous-attempt", "outbound_protocol", 4},
		{"superseded", "delivery_state", "superseded"},
		{"sealed", "delivery_state", "sealed"},
		{"invalid-hold", "quiet_hours_hold", "false"},
		{"null-hold", "quiet_hours_hold", nil},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			correlationID := "quiet-ambiguous-" + scenario.name
			ctx := OutboundCorrelationToContext(tenant.ContextWithDefault(context.Background()), correlationID)
			source := outboundParitySource(tenant.DefaultTenantID, ChannelCustom, accountID, correlationID)
			payload := &ParsedPayload{EventID: correlationID, Sender: source.SenderID}
			releaseReplyClaimForTest(t, payload.EventID)
			row, err := newOutboundLifecycle(service.messageHubRepo).Begin(ctx, outboundLifecycleRequest{
				Channel: ChannelCustom, AccountID: accountID, Source: source, Payload: payload, Content: "ambiguous answer",
			})
			if err != nil {
				t.Fatal(err)
			}
			row.Extra[scenario.key] = scenario.value
			if err := database.WithContext(ctx).Model(row).Update("extra", row.Extra).Error; err != nil {
				t.Fatal(err)
			}
			accepted, err := service.sendOutbound(ctx, ChannelCustom, accountID, payload, row.Content, source, nil)
			if accepted || err == nil || sender.calls != 0 {
				t.Fatalf("历史结果不明确时不得直发，受理 %v，错误 %v，发送 %d", accepted, err, sender.calls)
			}
			if task, err := service.delayedRepo.FindByCorrelationID(ctx, source.TenantID, correlationID); err != nil || task != nil {
				t.Fatalf("历史结果不明确时不得创建新任务，任务 %v，错误 %v", task, err)
			}
		})
	}
}

func TestDelayedQuietReplayIgnoresOnlyItsOwnCanonicalDuplicate(t *testing.T) {
	for _, testCase := range []struct {
		name          string
		otherConflict bool
		unknown       bool
		replaced      bool
		wantAccepted  bool
	}{
		{name: "own", wantAccepted: true},
		{name: "retry", wantAccepted: true},
		{name: "other", otherConflict: true},
		{name: "unknown", unknown: true},
		{name: "partial", unknown: true},
		{name: "ambiguous-handoff", unknown: true},
		{name: "handoff-with-error", unknown: true},
		{name: "no-result", unknown: true},
		{name: "replaced", replaced: true},
		{name: "policy-disabled"},
		{name: "source-recalled"},
		{name: "batch-changed"},
		{name: "canonical-missing"},
		{name: "lease-changed-during-send"},
		{name: "session-changed"},
		{name: "quiet-reopened"},
		{name: "batch-lease-lost", wantAccepted: true},
		{name: "existing-batch-lease-lost", wantAccepted: true},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			useLegacyBridgeFixture(t)
			database := testutil.NewTestDB(t, &model.Channel{}, &model.ChannelAccount{}, &model.MessageHub{}, &model.SessionMessage{},
				&model.DelayedOutboundReply{}, &model.CustomerSession{}, &model.ReplyMessageScope{}, &model.ReplyMessageReceipt{}, &model.ReplyMessageBatch{})
			service := newOutboundParityService(t, database)
			service.ingressSvc.cache = newIsolatedCacheForTest(t)
			defer DisableAIQuietHoursForTest(true)()
			accountID := seedCanonicalOutboundAccount(t, database, tenant.DefaultTenantID, string(ChannelDouyin), "quiet-replay-duplicate-"+testCase.name)
			seedCanonicalAccountReplyPolicy(t, database, tenant.DefaultTenantID, accountID, 71)
			canonicalAccountID, err := strconv.ParseUint(accountID, 10, 64)
			if err != nil {
				t.Fatal(err)
			}
			conversationID := "quiet-replay-duplicate-conversation-" + testCase.name
			source := outboundParitySource(tenant.DefaultTenantID, ChannelDouyin, accountID, conversationID)
			correlationID := "quiet-replay-duplicate-correlation-" + testCase.name
			ctx := localBridgeSubmitContext(t, tenant.WithTenantID(context.Background(), tenant.DefaultTenantID), string(ChannelDouyin), accountID, "text")
			ctx = OutboundCorrelationToContext(ctx, correlationID)
			ctx = OutboundSessionIDToContext(ctx, "quiet-session-"+testCase.name)
			source.Status = "received"
			source.Extra["account_namespace"] = AccountNamespaceChannel
			source.Extra["turn_id"] = tracing.BusinessTurnID(source.TenantID, source.Platform, accountID, conversationID, source.MsgID)
			if err := database.WithContext(ctx).Create(source).Error; err != nil {
				t.Fatal(err)
			}
			identity := repository.ReplyMessageBatchIdentity{
				CanonicalAccountID: uint(canonicalAccountID), Platform: source.Platform, Namespace: AccountNamespaceChannel, AccountID: accountID,
				IsGroup: true, ConversationID: source.GroupID,
			}
			batches := repository.NewReplyMessageBatchRepositoryWithDB(database)
			if err := batches.Register(ctx, identity, int64(source.ID)); err != nil {
				t.Fatal(err)
			}
			batch, err := batches.Claim(ctx, identity, 1, time.Minute)
			if err != nil || batch == nil {
				t.Fatalf("未取得本轮合成回复批次，错误 %v", err)
			}
			claim := &replyMessageBatchClaim{repository: batches, identity: identity, batch: batch}
			stagingCtx := context.WithValue(ctx, replyMessageBatchClaimContextKey{}, claim)
			stagingCtx, err = service.accountReplyContext(stagingCtx, messagePolicyScope(source.Platform, accountID, true, source.Extra))
			if err != nil {
				t.Fatal(err)
			}
			request := outboundLifecycleRequest{
				Channel: ChannelDouyin, AccountID: accountID, Payload: &ParsedPayload{EventID: "quiet-replay-duplicate-event-" + testCase.name, Sender: source.SenderID},
				Content: "quiet replay answer", Source: source, QuietHoursDeferred: true,
			}
			releaseReplyClaimForTest(t, request.Payload.EventID)
			sender := &lifecycleSenderStub{result: &OutboundResult{Queued: true}}
			service.senders[ChannelDouyin] = sender
			storeAIReplyQuietHoursFn(func(time.Time) bool { return true })
			var existing *model.MessageHub
			if testCase.name == "existing-batch-lease-lost" {
				existingRequest := request
				existingRequest.QuietHoursDeferred = false
				existingRequest.SessionID = outboundSessionIDFromContext(stagingCtx)
				sourceWithBatch := *source
				sourceWithBatch.Extra = cloneJSONMap(source.Extra)
				sourceWithBatch.Extra["reply_message_batch_id"] = batch.BatchID
				existingRequest.Source = &sourceWithBatch
				existing, err = newOutboundLifecycle(service.messageHubRepo).Begin(stagingCtx, existingRequest)
				if err != nil || existing == nil || quietHoursHeld(existing) {
					t.Fatalf("未能创建待隔离的原出站记录，错误 %v", err)
				}
			}
			if testCase.name == "batch-lease-lost" || existing != nil {
				validToken := batch.LeaseToken
				batch.LeaseToken = "stale-batch-token"
				accepted, stageErr := service.sendOutbound(stagingCtx, ChannelDouyin, accountID, request.Payload, request.Content, source, nil)
				if accepted || stageErr == nil || sender.calls != 0 || claim.consumed.Load() {
					t.Fatalf("批次租约无效时仍受理或发送，受理 %v，错误 %v，发送 %d", accepted, stageErr, sender.calls)
				}
				if existing != nil {
					held := readOutboundParityRow(t, database, ChannelDouyin, correlationID)
					if held.ID != existing.ID || held.Status != OutboundStatusPending || !quietHoursHeld(held) {
						t.Fatalf("消费失败必须保留既有出站行的静默隔离，实际 %v", held)
					}
				} else {
					var outboundCount int64
					if err := database.WithContext(ctx).Model(&model.MessageHub{}).Where("msg_id = ? AND direction = 'outbound'", outboundHubMsgID(ChannelDouyin, correlationID)).Count(&outboundCount).Error; err != nil || outboundCount != 0 {
						t.Fatalf("消费失败应回滚新建正式行，行数 %d，错误 %v", outboundCount, err)
					}
				}
				if pending, err := service.delayedRepo.FindByCorrelationID(ctx, tenant.DefaultTenantID, correlationID); err != nil || pending != nil {
					t.Fatalf("消费失败应回滚延迟任务，任务 %v，错误 %v", pending, err)
				}
				batch.LeaseToken = validToken
			}
			accepted, err := service.sendOutbound(stagingCtx, ChannelDouyin, accountID, request.Payload, request.Content, source, nil)
			if !accepted || err != nil || sender.calls != 0 || !claim.consumed.Load() {
				t.Fatalf("静默暂存或批次消费失败，受理 %v，错误 %v，发送 %d", accepted, err, sender.calls)
			}
			storeAIReplyQuietHoursFn(func(time.Time) bool { return false })
			row := readOutboundParityRow(t, database, ChannelDouyin, correlationID)
			if existing != nil && row.ID != existing.ID {
				t.Fatal("恢复批次租约后必须复用原出站行")
			}
			if testCase.otherConflict {
				if _, err := newOutboundLifecycle(service.messageHubRepo).Begin(OutboundCorrelationToContext(ctx, correlationID+"-other"), request); err != nil {
					t.Fatal(err)
				}
			}
			task, err := service.delayedRepo.FindByCorrelationID(ctx, tenant.DefaultTenantID, correlationID)
			if err != nil || task == nil || task.HubExtra["reply_message_batch_id"] != batch.BatchID {
				t.Fatalf("未找到同一批次的暂存任务，错误 %v", err)
			}
			if testCase.name == "retry" {
				delete(row.Extra, "quiet_hours_hold")
				delete(task.HubExtra, "quiet_hours_hold")
				if err := database.WithContext(ctx).Model(row).Update("extra", row.Extra).Error; err != nil {
					t.Fatal(err)
				}
				if err := database.WithContext(ctx).Model(task).Updates(map[string]any{"kind": model.DelayedKindSendRetry, "hub_extra": task.HubExtra}).Error; err != nil {
					t.Fatal(err)
				}
			}
			if err := database.WithContext(ctx).Model(task).Update("send_at", time.Now().Add(-time.Second)).Error; err != nil {
				t.Fatal(err)
			}
			session := seedReplayAISession(t, database, ctx, task)
			if testCase.name != "session-changed" {
				if err := database.WithContext(ctx).Model(session).Update("session_id", task.SessionID).Error; err != nil {
					t.Fatal(err)
				}
			}
			claims, err := service.delayedRepo.PickDueForUpdate(ctx, time.Now(), 1)
			if err != nil || len(claims) != 1 || claims[0].ID != task.ID {
				t.Fatalf("未能认领有效静默任务 %v", err)
			}
			claimed := &claims[0]
			releaseReplyClaimForTest(t, fmt.Sprintf("delayed-%d-%s", claimed.ID, claimed.ClaimToken))
			switch testCase.name {
			case "canonical-missing":
				if err := database.WithContext(ctx).Unscoped().Delete(row).Error; err != nil {
					t.Fatal(err)
				}
				source.Extra = cloneJSONMap(claimed.HubExtra)
				payload := &ParsedPayload{EventID: fmt.Sprintf("delayed-%d-%s", claimed.ID, claimed.ClaimToken), Sender: claimed.SenderID}
				accepted, replayErr := service.sendOutboundWithLease(DelayedReplayToContext(ctx), ChannelDouyin, accountID, payload, claimed.Content, source, nil, claimed)
				if accepted || !errors.Is(replayErr, errDelayedReplyUnconfirmed) || sender.calls != 0 {
					t.Fatalf("缺少原记录仍交接，受理 %v，错误 %v，发送 %d", accepted, replayErr, sender.calls)
				}
				var recreated int64
				if err := database.WithContext(ctx).Model(&model.MessageHub{}).Where("msg_id = ? AND direction = 'outbound'", row.MsgID).Count(&recreated).Error; err != nil || recreated != 0 {
					t.Fatalf("重放不能重新创建已移除的原记录，记录数 %d，错误 %v", recreated, err)
				}
				return
			case "lease-changed-during-send":
				sender.result = &OutboundResult{Sent: true, PlatformMsgID: "old-handoff"}
				sender.onSend = func(*OutboundRequest) {
					result := database.WithContext(ctx).Model(&model.DelayedOutboundReply{}).
						Where("id = ? AND claim_token = ?", claimed.ID, claimed.ClaimToken).Update("claim_token", "new-claim")
					if result.Error != nil || result.RowsAffected != 1 {
						t.Fatalf("切换租约失败，更新 %d，错误 %v", result.RowsAffected, result.Error)
					}
				}
			case "quiet-reopened":
				storeAIReplyQuietHoursFn(func(time.Time) bool { return true })
			case "policy-disabled":
				if err := database.WithContext(ctx).Model(&model.ChannelAccount{}).Where("id = ?", accountID).Update("group_reply_enabled", false).Error; err != nil {
					t.Fatal(err)
				}
			case "source-recalled":
				if err := database.WithContext(ctx).Model(source).Update("recalled_at", time.Now()).Error; err != nil {
					t.Fatal(err)
				}
			case "batch-changed":
				if err := database.WithContext(ctx).Model(batch).Update("status", "running").Error; err != nil {
					t.Fatal(err)
				}
			}
			if testCase.name == "no-result" {
				sender.result = nil
			} else if testCase.name == "partial" {
				sender.result = &OutboundResult{Sent: true, Partial: true}
			} else if testCase.name == "ambiguous-handoff" {
				sender.result = &OutboundResult{Queued: true, Unknown: true}
			} else if testCase.name == "handoff-with-error" {
				sender.result = &OutboundResult{Sent: true}
				sender.err = errors.New("合成交接结果冲突")
			} else if testCase.unknown {
				sender.result = &OutboundResult{Unknown: true}
			}
			if testCase.replaced {
				replacement := &model.MessageHub{
					TenantID: task.TenantID, Platform: task.Platform, AccountID: task.AccountID, MsgID: "newer-answer",
					Direction: "outbound", Status: "delivered", MsgType: model.MsgTypeText, Content: "newer answer",
					SenderID: task.AccountID, ReceiverID: task.SenderID,
					ConversationID: task.ConversationID, IsGroup: task.IsGroup, GroupID: task.GroupID, SentAt: time.Now(),
					Extra: model.JSONMap{"account_namespace": AccountNamespaceChannel},
				}
				if err := database.WithContext(ctx).Create(replacement).Error; err != nil {
					t.Fatal(err)
				}
			}
			service.replayDelayedOutbound(ctx, claimed)
			service.replayDelayedOutbound(ctx, claimed)
			after := readOutboundParityRow(t, database, ChannelDouyin, correlationID)
			var stored model.DelayedOutboundReply
			if err := database.WithContext(ctx).First(&stored, task.ID).Error; err != nil {
				t.Fatal(err)
			}
			wantCanonical := OutboundStatusPending
			if testCase.unknown {
				wantCanonical = OutboundStatusUnknown
			}
			if after.ID != row.ID || after.Status != wantCanonical || quietHoursHeld(after) == testCase.wantAccepted {
				t.Fatalf("重放必须复用原出站行并按交接结果解除隔离，实际 %v", after)
			}
			if testCase.name == "lease-changed-during-send" {
				if sender.calls != 1 || stored.ClaimToken != "new-claim" || stored.Status != model.DelayedStatusSending || stored.SentAt != nil || after.PlatformMsgID != "" || after.Extra["receipts"] != nil {
					t.Fatalf("旧执行者不得结算正式行或新租约，发送 %d，任务 %v，正式行 %v", sender.calls, stored, after)
				}
				return
			}
			if testCase.wantAccepted && (stored.Status != model.DelayedStatusSent || sender.calls != 1) {
				t.Fatalf("自身待发记录应交接一次，实际状态 %s，次数 %d", stored.Status, sender.calls)
			}
			if testCase.otherConflict && (stored.Status != model.DelayedStatusFailed || sender.calls != 0) {
				t.Fatalf("其他关联键的同文案必须拦截，实际状态 %s，次数 %d", stored.Status, sender.calls)
			}
			if testCase.unknown && (stored.Status != model.DelayedStatusUnknown || sender.calls != 1 || stored.SentAt != nil) {
				t.Fatalf("未知结果必须隔离，实际状态 %s，次数 %d", stored.Status, sender.calls)
			}
			if testCase.replaced && (stored.Status != model.DelayedStatusSuperseded || sender.calls != 0 || stored.SentAt != nil) {
				t.Fatalf("已送达的新回复必须阻止旧任务发送，实际状态 %s，次数 %d", stored.Status, sender.calls)
			}
			if !testCase.wantAccepted && !testCase.unknown && !testCase.replaced && !testCase.otherConflict {
				if sender.calls != 0 || stored.SentAt != nil || stored.Status == model.DelayedStatusSent {
					t.Fatalf("认领后资格变化仍发生交接，实际状态 %s，次数 %d", stored.Status, sender.calls)
				}
			}
			var retries int64
			if err := database.WithContext(ctx).Model(&model.DelayedOutboundReply{}).Where("kind = ? AND id <> ?", model.DelayedKindSendRetry, task.ID).Count(&retries).Error; err != nil || retries != 0 {
				t.Fatalf("静默重放不得进入自动重试，实际 %d，错误 %v", retries, err)
			}
		})
	}
}
