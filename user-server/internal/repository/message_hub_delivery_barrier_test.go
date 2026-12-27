package repository

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/sourcechannel"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/pkg/tracing"

	"gorm.io/gorm"
)

func newDeliveryBarrierTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	return testutil.NewTestDB(t, &model.MessageHub{}, &model.DelayedOutboundReply{},
		&model.ReplyMessageScope{}, &model.ReplyMessageReceipt{}, &model.ReplyMessageBatch{},
		&model.ChannelAccount{}, &model.ReplyDispatchDecision{}, &model.ReplyGroupGrant{}, &model.AgentQualityPolicy{})
}

func ensureSyntheticReplyAccount(t *testing.T, databaseContext context.Context, database *gorm.DB, tenantID uint, platform string) {
	t.Helper()
	groupCode := channelGroupCodeForTest(platform)
	var account model.ChannelAccount
	agentID := uint(8)
	result := database.WithContext(databaseContext).Where("id = ?", 1).Limit(1).Find(&account)
	if result.Error != nil {
		t.Fatalf("准备合成渠道账号失败：%v", result.Error)
	}
	if result.RowsAffected == 0 {
		account = model.ChannelAccount{
			TenantID: tenantID, ID: 1, GroupCode: groupCode, Name: "synthetic", Status: 1,
			AutoReplyAgentID: &agentID, GroupReplyEnabled: true, PrivateReplyEnabled: true,
			OwnerUserIDs: model.JSONStrings{}, DataScope: "{}",
		}
		if err := database.WithContext(databaseContext).Create(&account).Error; err != nil {
			t.Fatalf("准备合成渠道账号失败：%v", err)
		}
	} else if account.TenantID != tenantID || account.GroupCode != groupCode || account.Status != 1 || account.AutoReplyAgentID == nil || *account.AutoReplyAgentID != agentID || !account.GroupReplyEnabled || !account.PrivateReplyEnabled {
		if err := database.WithContext(databaseContext).Exec("UPDATE channel_accounts SET tenant_id = ?, group_code = ?, status = 1, auto_reply_agent_id = ?, group_reply_enabled = true, private_reply_enabled = true WHERE id = 1", tenantID, groupCode, agentID).Error; err != nil {
			t.Fatalf("更新合成渠道账号失败：%v", err)
		}
	}
}

func seedDeliveryBarrierPair(t *testing.T, databaseContext context.Context, database *gorm.DB, tenantID uint, platform, accountID, conversationID, identity string, sourceAge time.Duration, sourceExtra model.JSONMap, outboundStatus string, delayedStatus string, delayedNamespace string) model.MessageHub {
	t.Helper()
	ensureSyntheticReplyAccount(t, databaseContext, database, tenantID, platform)
	now := time.Now().UTC().Truncate(time.Microsecond)
	turnID := tracing.BusinessTurnID(tenantID, platform, accountID, conversationID, "source-"+identity)
	source := model.MessageHub{
		TenantID: tenantID, GroupCode: platform, AccountID: accountID, ConversationID: conversationID,
		MsgID: "source-" + identity, Direction: "inbound", Status: "received", MsgType: "text",
		SenderID: "customer", SentAt: now.Add(-sourceAge), CreatedAt: now.Add(-sourceAge),
		Extra: model.JSONMap{"account_namespace": "channel", "turn_id": turnID, "ingress_entry": "gateway"},
	}
	for key, value := range sourceExtra {
		source.Extra[key] = value
	}
	if err := database.WithContext(databaseContext).Create(&source).Error; err != nil {
		t.Fatalf("准备来源消息失败：%v", err)
	}
	batchSource := model.MessageHub{
		TenantID: tenantID, GroupCode: platform, AccountID: accountID, ConversationID: conversationID,
		MsgID: "batch-source-" + identity, Direction: "inbound", Status: "received", MsgType: "text",
		SentAt: now.Add(-time.Hour), CreatedAt: now.Add(-time.Hour),
		Extra: model.JSONMap{"account_namespace": "channel"},
	}
	if err := database.WithContext(databaseContext).Create(&batchSource).Error; err != nil {
		t.Fatalf("准备批次计数消息失败：%v", err)
	}
	correlationID := "correlation-" + identity
	batchID := "batch-" + identity
	outbound := model.MessageHub{
		TenantID: tenantID, GroupCode: platform, AccountID: accountID, ConversationID: conversationID,
		MsgID: platform + "-out-" + correlationID, Direction: "outbound", Status: outboundStatus, MsgType: "text",
		SenderID: accountID, ReceiverID: source.SenderID,
		IsAIReply: true, PushAttempts: 0, PushError: "", SentAt: now, CreatedAt: now, UpdatedAt: now,
		Extra: model.JSONMap{
			"canonical_outbound": true, "correlation_id": correlationID, "turn_id": turnID, "origin": "ai",
			"source_message_id": source.MsgID, "source_direction": "inbound", "account_namespace": "channel",
			"reply_message_batch_id": batchID,
		},
	}
	if rawChannel := sourcechannel.Normalize(platform); rawChannel != "" && rawChannel != "sagex" && sourcechannel.GroupCode(rawChannel) == "sagex" {
		outbound.Extra["source_channel"] = rawChannel
	}
	if outboundStatus == "inflight" || outboundStatus == model.OutboundStatusCommitting {
		outbound.Extra["outbound_protocol"] = 4
		outbound.PushAttempts = 1
		outbound.ClaimedAt = &now
	}
	if err := database.WithContext(databaseContext).Create(&outbound).Error; err != nil {
		t.Fatalf("准备正式出站失败：%v", err)
	}
	scope := model.ReplyMessageScope{
		ScopeID: "scope-" + identity, TenantID: tenantID, CanonicalAccountID: 1, GroupCode: platform,
		Namespace: "channel", AccountID: accountID, ConversationID: conversationID,
	}
	batch := model.ReplyMessageBatch{
		BatchID: batchID, TenantID: tenantID, ScopeID: scope.ScopeID, Status: "completed",
		CreatedAt: now, ConsumedAt: now.UnixMilli(), LeaseUntil: now,
		MessageIDs: model.JSONStrings{fmt.Sprintf("%d", batchSource.ID)},
	}
	receipt := model.ReplyMessageReceipt{
		TenantID: tenantID, HubID: int64(batchSource.ID), ScopeID: scope.ScopeID, State: "consumed", BatchID: batchID,
	}
	triggerReceipt := model.ReplyMessageReceipt{
		TenantID: tenantID, HubID: int64(source.ID), ScopeID: scope.ScopeID, State: "pending", CreatedAt: source.CreatedAt,
	}
	for _, record := range []any{&scope, &batch, &receipt, &triggerReceipt} {
		if err := database.WithContext(databaseContext).Create(record).Error; err != nil {
			t.Fatalf("准备已消费合成批次失败：%v", err)
		}
	}
	if delayedStatus != "" {
		delayed := model.DelayedOutboundReply{
			TenantID: tenantID, GroupCode: platform, AccountID: accountID, ConversationID: conversationID,
			CorrelationID: correlationID, Content: "合成延迟回复", Status: delayedStatus, SendAt: now.Add(-time.Minute),
			HubExtra: model.JSONMap{"account_namespace": delayedNamespace},
		}
		if err := database.WithContext(databaseContext).Create(&delayed).Error; err != nil {
			t.Fatalf("准备延迟出站失败：%v", err)
		}
	}
	return outbound
}

func TestOutboundDeliveryBarrier_UsesFreshTrustedSourceAcrossPages(t *testing.T) {
	database := newDeliveryBarrierTestDB(t)
	ctx := tenant.WithTenantID(context.Background(), 6101)
	repository := NewMessageHubRepositoryWithDB(database)
	const platform = "custom"
	const accountID = "synthetic-account"
	const conversationID = "synthetic-conversation"
	for index := range OutboundDeliveryPageSize + 8 {
		seedDeliveryBarrierPair(t, ctx, database, 6101, platform, accountID, conversationID,
			fmt.Sprintf("historical-%d", index), 10*time.Minute, nil, "pending", "", "")
	}
	for _, sourceCase := range []struct {
		identity  string
		extra     model.JSONMap
		sourceAge time.Duration
	}{
		{identity: "sagex-source", extra: model.JSONMap{"ctx.sagex": true}, sourceAge: time.Minute},
		{identity: "sagex-top-level", extra: model.JSONMap{"sagex": true}, sourceAge: time.Minute},
		{identity: "history-source", extra: model.JSONMap{"history_only": true}, sourceAge: time.Minute},
		{identity: "untrusted-source", extra: model.JSONMap{"event_id_untrusted": true}, sourceAge: time.Minute},
		{identity: "no-turn", extra: model.JSONMap{"turn_id": "", "outbound_delivery_source": "live"}, sourceAge: time.Minute},
		{identity: "wrong-turn", extra: model.JSONMap{"turn_id": tracing.BusinessTurnID(6101, platform, accountID, conversationID, "other")}, sourceAge: time.Minute},
		{identity: "bridge-history", extra: model.JSONMap{"bridge": true, "ingress_entry": ""}, sourceAge: time.Minute},
		{identity: "time-corrected", extra: model.JSONMap{"original_occurred_at": time.Now().Add(time.Hour).UnixMilli()}, sourceAge: time.Minute},
		{identity: "unknown-direction", extra: model.JSONMap{"direction_observed": "unknown"}, sourceAge: time.Minute},
		{identity: "unknown-sender", extra: model.JSONMap{"sender_type": " Unknown "}, sourceAge: time.Minute},
		{identity: "notice", extra: model.JSONMap{"sender_type": "system"}, sourceAge: time.Minute},
		{identity: "audit-source", extra: model.JSONMap{"delivery_kind": "audit"}, sourceAge: time.Minute},
		{identity: "duplicate-source", extra: model.JSONMap{"duplicate_of": "source"}, sourceAge: time.Minute},
		{identity: "foreign-namespace", extra: model.JSONMap{"account_namespace": "platform"}, sourceAge: time.Minute},
	} {
		seedDeliveryBarrierPair(t, ctx, database, 6101, platform, accountID, conversationID,
			sourceCase.identity, sourceCase.sourceAge, sourceCase.extra, "pending", "", "")
	}
	bridgeOutbound := seedDeliveryBarrierPair(t, ctx, database, 6101, platform, accountID, conversationID,
		"fresh-bridge-source", time.Minute, model.JSONMap{"bridge": true}, "pending", "", "")
	syntheticOutbound := seedDeliveryBarrierPair(t, ctx, database, 6101, platform, accountID, conversationID,
		"synthetic-normal-outbound", time.Minute, nil, "pending", "", "")
	delete(syntheticOutbound.Extra, "reply_message_batch_id")
	syntheticOutbound.Extra["origin"] = "human"
	if err := database.WithContext(ctx).Model(&model.MessageHub{}).Where("id = ?", syntheticOutbound.ID).
		Updates(map[string]any{"is_ai_reply": false, "extra": syntheticOutbound.Extra}).Error; err != nil {
		t.Fatalf("准备普通合成出站失败：%v", err)
	}

	claimed, err := repository.ClaimPendingOutbound(ctx, platform, accountID, 3, time.Minute)
	if err != nil {
		t.Fatalf("认领符合资格的出站失败：%v", err)
	}
	if len(claimed) != 2 {
		t.Fatalf("旧消息与 SageX 来源不得占据新消息认领页，期望 2 条实际 %d 条", len(claimed))
	}
	claimedIDs := map[uint]bool{}
	for _, row := range claimed {
		if row.Status != "inflight" || row.PushAttempts != 1 || row.ClaimedAt == nil {
			t.Fatalf("批量认领必须返回更新后的租约，实际 ID=%d 状态=%s 尝试=%d", row.ID, row.Status, row.PushAttempts)
		}
		claimedIDs[row.ID] = true
	}
	if !claimedIDs[bridgeOutbound.ID] || !claimedIDs[syntheticOutbound.ID] {
		t.Fatalf("合法新出站与普通合成出站都应可认领，实际 IDs=%v", claimedIDs)
	}
}

func TestOutboundDeliveryBarrier_SagexRequiresRawSourceChannel(t *testing.T) {
	database := newDeliveryBarrierTestDB(t)
	ctx := tenant.WithTenantID(context.Background(), 6126)
	repository := NewMessageHubRepositoryWithDB(database)
	const platform = "sagex"
	const accountID = "sagex-account"
	const conversationID = "sagex-conversation"
	legacy := seedDeliveryBarrierPair(t, ctx, database, 6126, platform, accountID, conversationID,
		"legacy-sagex", time.Minute, nil, "pending", "", "")
	withRaw := seedDeliveryBarrierPair(t, ctx, database, 6126, platform, accountID, conversationID,
		"raw-sagex", time.Minute, nil, "pending", "", "")
	withRaw.Extra["source_channel"] = "qq"
	if err := database.WithContext(ctx).Model(&model.MessageHub{}).Where("id = ?", withRaw.ID).
		UpdateColumn("extra", withRaw.Extra).Error; err != nil {
		t.Fatalf("准备 raw source_channel 出站失败：%v", err)
	}
	claimed, err := repository.ClaimPendingOutbound(ctx, platform, accountID, 10, time.Minute)
	if err != nil {
		t.Fatalf("认领 SageX 出站失败：%v", err)
	}
	if len(claimed) != 1 || claimed[0].ID != withRaw.ID {
		t.Fatalf("仅带 raw source_channel 的 SageX 出站可被认领，期望 ID=%d，实际 %+v", withRaw.ID, claimed)
	}
	var storedLegacy model.MessageHub
	if err := database.WithContext(ctx).First(&storedLegacy, legacy.ID).Error; err != nil {
		t.Fatal(err)
	}
	if storedLegacy.Status != "pending" || storedLegacy.PushAttempts != 0 {
		t.Fatalf("缺少 raw source_channel 的 SageX 历史行不得被认领，status=%s attempts=%d", storedLegacy.Status, storedLegacy.PushAttempts)
	}
}

func TestOutboundDeliveryBarrier_UnresolvedDelayedIntentBlocksBatchAndSingleClaims(t *testing.T) {
	database := newDeliveryBarrierTestDB(t)
	ctx := tenant.WithTenantID(context.Background(), 6102)
	repository := NewMessageHubRepositoryWithDB(database)
	const platform = "custom"
	const accountID = "synthetic-account"
	const conversationID = "synthetic-conversation"
	var sentIntent model.MessageHub
	for index, status := range []string{
		model.DelayedStatusPending, model.DelayedStatusSending, model.DelayedStatusUnknown,
		model.DelayedStatusSuperseded, model.DelayedStatusFailed, model.DelayedStatusSent,
	} {
		row := seedDeliveryBarrierPair(t, ctx, database, 6102, platform, accountID, conversationID,
			fmt.Sprintf("delayed-%d", index), time.Minute, nil, "pending", status, "channel")
		if status == model.DelayedStatusSent {
			sentIntent = row
		}
	}
	otherNamespace := seedDeliveryBarrierPair(t, ctx, database, 6102, platform, accountID, conversationID,
		"other-namespace", time.Minute, nil, "pending", model.DelayedStatusUnknown, "platform")
	otherGroup := seedDeliveryBarrierPair(t, ctx, database, 6102, platform, accountID, conversationID,
		"other-group", time.Minute, nil, "pending", model.DelayedStatusUnknown, "channel")
	crossAccount := seedDeliveryBarrierPair(t, ctx, database, 6102, platform, accountID, conversationID,
		"cross-account", time.Minute, nil, "pending", "", "")
	crossTenant := seedDeliveryBarrierPair(t, ctx, database, 6102, platform, accountID, conversationID,
		"cross-tenant", time.Minute, nil, "pending", "", "")
	foreignAccountIntent := model.DelayedOutboundReply{
		TenantID: 6102, GroupCode: platform, AccountID: "different-account", ConversationID: conversationID,
		CorrelationID: "correlation-cross-account", Status: model.DelayedStatusUnknown,
		HubExtra: model.JSONMap{"account_namespace": "channel"},
	}
	if err := database.WithContext(ctx).Create(&foreignAccountIntent).Error; err != nil {
		t.Fatalf("准备跨账号延迟任务失败：%v", err)
	}
	foreignTenantContext := tenant.WithTenantID(context.Background(), 6108)
	foreignTenantIntent := model.DelayedOutboundReply{
		TenantID: 6108, GroupCode: platform, AccountID: accountID, ConversationID: conversationID,
		CorrelationID: "correlation-cross-tenant", Status: model.DelayedStatusUnknown,
		HubExtra: model.JSONMap{"account_namespace": "channel"},
	}
	if err := database.WithContext(foreignTenantContext).Create(&foreignTenantIntent).Error; err != nil {
		t.Fatalf("准备跨租户延迟任务失败：%v", err)
	}
	if err := database.WithContext(ctx).Model(&model.DelayedOutboundReply{}).
		Where("tenant_id = ? AND correlation_id = ?", 6102, "correlation-other-group").
		Updates(map[string]any{"is_group": true, "group_id": "different-group"}).Error; err != nil {
		t.Fatalf("准备不同群会话的延迟任务失败：%v", err)
	}

	claimed, err := repository.ClaimPendingOutbound(ctx, platform, accountID, 10, time.Minute)
	claimedIDs := map[uint]bool{}
	for _, row := range claimed {
		claimedIDs[row.ID] = true
	}
	if err != nil || len(claimed) != 5 || !claimedIDs[otherNamespace.ID] || !claimedIDs[otherGroup.ID] ||
		!claimedIDs[sentIntent.ID] || !claimedIDs[crossAccount.ID] || !claimedIDs[crossTenant.ID] {
		t.Fatalf("同租户渠道账号会话群组和命名空间内的延迟任务必须阻止批量认领，其他群组或命名空间独立，实际 rows=%+v err=%v", claimed, err)
	}

	for index, status := range []string{
		model.DelayedStatusPending, model.DelayedStatusSending, model.DelayedStatusUnknown,
		model.DelayedStatusSuperseded, model.DelayedStatusFailed, model.DelayedStatusSent,
	} {
		row := seedDeliveryBarrierPair(t, ctx, database, 6102, platform, accountID, conversationID,
			fmt.Sprintf("single-delayed-%d", index), time.Minute, nil, "pending", status, "channel")
		claimed, err := repository.ClaimOutboundForPush(ctx, uint64(row.ID), time.Minute)
		if status == model.DelayedStatusSent {
			if err != nil || !claimed {
				t.Fatalf("已完成的延迟任务不应继续阻止单条认领，实际 claimed=%v err=%v", claimed, err)
			}
			continue
		}
		if err != nil || claimed {
			t.Fatalf("延迟状态 %q 的关联正式出站不得单条认领，实际 claimed=%v err=%v", status, claimed, err)
		}
	}
}

func TestOutboundDeliveryBarrier_CommitRechecksFreshnessAndDelayedIntent(t *testing.T) {
	database := newDeliveryBarrierTestDB(t)
	ctx := tenant.WithTenantID(context.Background(), 6103)
	repository := NewMessageHubRepositoryWithDB(database)
	const platform = "custom"
	const accountID = "synthetic-account"
	const conversationID = "synthetic-conversation"
	unknown := seedDeliveryBarrierPair(t, ctx, database, 6103, platform, accountID, conversationID,
		"commit-unknown", time.Minute, nil, "inflight", model.DelayedStatusUnknown, "channel")
	superseded := seedDeliveryBarrierPair(t, ctx, database, 6103, platform, accountID, conversationID,
		"commit-superseded", time.Minute, nil, "inflight", model.DelayedStatusSuperseded, "channel")
	ready := seedDeliveryBarrierPair(t, ctx, database, 6103, platform, accountID, conversationID,
		"commit-ready", time.Minute, nil, "inflight", "", "")
	old := seedDeliveryBarrierPair(t, ctx, database, 6103, platform, accountID, conversationID,
		"commit-old-source", 10*time.Minute, nil, "inflight", "", "")
	commit := func(row model.MessageHub) (bool, error) {
		var current model.MessageHub
		if err := database.WithContext(ctx).First(&current, row.ID).Error; err != nil {
			return false, err
		}
		claim := model.OutboundClaim{
			TenantID: current.TenantID, GroupCode: current.GroupCode, AccountID: current.AccountID,
			ConversationID: current.ConversationID, MsgID: current.MsgID,
			ClaimedAt: *current.ClaimedAt, PushAttempts: 1,
		}
		return repository.CommitOutboundClaim(ctx, claim, time.Now().Add(-time.Minute))
	}
	if committed, err := commit(unknown); err != nil || committed {
		t.Fatalf("unknown 延迟任务不得通过提交栅栏，实际 committed=%v err=%v", committed, err)
	}
	if committed, err := commit(superseded); err != nil || committed {
		t.Fatalf("已替代延迟任务不得通过提交栅栏，实际 committed=%v err=%v", committed, err)
	}
	if committed, err := commit(old); err != nil || committed {
		t.Fatalf("过期来源不得通过提交栅栏，实际 committed=%v err=%v", committed, err)
	}
	if committed, err := commit(ready); err != nil || !committed {
		t.Fatalf("新鲜可信且无延迟意图的出站仍应允许提交，实际 committed=%v err=%v", committed, err)
	}
	if committed, err := commit(ready); err != nil || committed {
		t.Fatalf("同一租约重复提交不得再次授权，实际 committed=%v err=%v", committed, err)
	}
}

func TestOutboundDeliveryBarrier_RevivalRequiresFreshSourceWithoutDelayedIntent(t *testing.T) {
	database := newDeliveryBarrierTestDB(t)
	ctx := tenant.WithTenantID(context.Background(), 6104)
	repository := NewMessageHubRepositoryWithDB(database)
	const platform = "custom"
	const accountID = "synthetic-account"
	unknown := seedDeliveryBarrierPair(t, ctx, database, 6104, platform, accountID, "unknown-conversation",
		"revive-unknown", time.Minute, nil, "send_failed", model.DelayedStatusUnknown, "channel")
	old := seedDeliveryBarrierPair(t, ctx, database, 6104, platform, accountID, "old-conversation",
		"revive-old", 10*time.Minute, nil, "send_failed", "", "")
	fresh := seedDeliveryBarrierPair(t, ctx, database, 6104, platform, accountID, "fresh-conversation",
		"revive-fresh", time.Minute, nil, "send_failed", "", "")

	for _, row := range []model.MessageHub{unknown, old} {
		count, err := repository.ReviveSendFailedByConversation(ctx, platform, accountID, row.ConversationID)
		if err != nil || count != 0 {
			t.Fatalf("历史或未知延迟任务不得复活，实际 count=%d err=%v", count, err)
		}
	}
	count, err := repository.ReviveSendFailedByConversation(ctx, platform, accountID, fresh.ConversationID)
	if err != nil || count != 1 {
		t.Fatalf("新鲜可信来源且无延迟意图的失败回复仍应可复活，实际 count=%d err=%v", count, err)
	}
}

func TestCreateMessageHubIdempotent_DoesNotReviveDelayedIntent(t *testing.T) {
	database := newDeliveryBarrierTestDB(t)
	ctx := tenant.WithTenantID(context.Background(), 6105)
	row := seedDeliveryBarrierPair(t, ctx, database, 6105, "custom", "synthetic-account",
		"synthetic-conversation", "conflict-delayed", time.Minute, nil, "failed", model.DelayedStatusUnknown, "channel")
	row.DeletedAt.Valid = true
	if err := database.WithContext(ctx).Model(&row).Update("deleted_at", time.Now()).Error; err != nil {
		t.Fatalf("准备软删出站失败：%v", err)
	}
	incoming := row
	incoming.ID = 0
	incoming.Status = "pending"
	incoming.DeletedAt.Valid = false
	incoming.Content = "不得复活的合成回复"
	stored, err := NewDelayedOutboundRepositoryWithDB(database).CreateMessageHubIdempotent(ctx, &incoming)
	if err != nil {
		t.Fatalf("命中被隔离的冲突应保持幂等且无错误：%v", err)
	}
	var current model.MessageHub
	if err := database.WithContext(ctx).Unscoped().First(&current, row.ID).Error; err != nil {
		t.Fatalf("读取冲突行失败：%v", err)
	}
	if stored.ID != 0 || current.Status != "failed" || !current.DeletedAt.Valid || current.Content == incoming.Content {
		t.Fatalf("延迟结果未知的软删出站不得被幂等写入复活，返回 ID=%d 状态=%q 软删=%v", stored.ID, current.Status, current.DeletedAt.Valid)
	}
}

func TestOutboundDeliveryBarrier_RequiresConsumedBatchInMatchingNamespace(t *testing.T) {
	database := newDeliveryBarrierTestDB(t)
	ctx := tenant.WithTenantID(context.Background(), 6107)
	const platform = "custom"
	const accountID = "synthetic-account"
	const conversationID = "synthetic-conversation"
	const scopeID = "synthetic-scope"
	const batchID = "synthetic-batch"
	ensureSyntheticReplyAccount(t, ctx, database, 6107, platform)
	now := time.Now().UTC().Truncate(time.Microsecond)
	turnID := tracing.BusinessTurnID(6107, platform, accountID, conversationID, "synthetic-batch-source")
	source := model.MessageHub{
		TenantID: 6107, GroupCode: platform, AccountID: accountID, ConversationID: conversationID,
		MsgID: "synthetic-batch-source", Direction: "inbound", Status: "received", MsgType: "text",
		SenderID: "customer", SentAt: now, CreatedAt: now,
		Extra: model.JSONMap{"account_namespace": "channel", "turn_id": turnID},
	}
	if err := database.WithContext(ctx).Create(&source).Error; err != nil {
		t.Fatalf("准备批次入站消息失败：%v", err)
	}
	batchSource := model.MessageHub{
		TenantID: 6107, GroupCode: platform, AccountID: accountID, ConversationID: conversationID,
		MsgID: "synthetic-batch-count-source", Direction: "inbound", Status: "received", MsgType: "text",
		SentAt: now, CreatedAt: now,
		Extra: model.JSONMap{"account_namespace": "channel"},
	}
	if err := database.WithContext(ctx).Create(&batchSource).Error; err != nil {
		t.Fatalf("准备批次计数消息失败：%v", err)
	}
	outbound := model.MessageHub{
		TenantID: 6107, GroupCode: platform, AccountID: accountID, ConversationID: conversationID,
		MsgID: platform + "-out-synthetic-batch-correlation", Direction: "outbound", Status: "pending", MsgType: "text", IsAIReply: true,
		SenderID: accountID, ReceiverID: source.SenderID, SentAt: now, CreatedAt: now,
		Extra: model.JSONMap{
			"source_message_id": source.MsgID, "source_direction": "inbound", "account_namespace": "channel",
			"canonical_outbound": true, "turn_id": turnID, "origin": "ai",
			"correlation_id": "synthetic-batch-correlation", "reply_message_batch_id": batchID,
		},
	}
	if err := database.WithContext(ctx).Create(&outbound).Error; err != nil {
		t.Fatalf("准备批次出站消息失败：%v", err)
	}
	batchless := outbound
	batchless.ID = 0
	batchless.MsgID = platform + "-out-synthetic-batchless-correlation"
	batchless.Extra = model.JSONMap{
		"canonical_outbound": true, "turn_id": turnID, "origin": "ai",
		"source_message_id": source.MsgID, "source_direction": "inbound", "account_namespace": "channel",
		"correlation_id": "synthetic-batchless-correlation",
	}
	if err := database.WithContext(ctx).Create(&batchless).Error; err != nil {
		t.Fatalf("准备无批次出站消息失败：%v", err)
	}
	repository := NewMessageHubRepositoryWithDB(database)
	claim := func() ([]model.MessageHub, error) {
		return repository.ClaimPendingOutbound(ctx, platform, accountID, 1, time.Minute)
	}
	if rows, err := claim(); err != nil || len(rows) != 0 {
		t.Fatalf("没有批次收据的出站不得认领，实际 rows=%+v err=%v", rows, err)
	}
	scope := model.ReplyMessageScope{
		ScopeID: scopeID, TenantID: 6107, CanonicalAccountID: 1, GroupCode: platform,
		Namespace: "platform", AccountID: accountID, ConversationID: conversationID,
	}
	batch := model.ReplyMessageBatch{
		BatchID: batchID, TenantID: 6107, ScopeID: scopeID, Status: "running", LeaseToken: "synthetic-lease",
		CreatedAt: now, LeaseUntil: now.Add(time.Minute), MessageIDs: model.JSONStrings{fmt.Sprintf("%d", batchSource.ID)},
	}
	receipt := model.ReplyMessageReceipt{
		TenantID: 6107, HubID: int64(batchSource.ID), ScopeID: scopeID, State: "frozen", BatchID: batchID,
	}
	for _, record := range []any{&scope, &batch, &receipt} {
		if err := database.WithContext(ctx).Create(record).Error; err != nil {
			t.Fatalf("准备未完成或跨命名空间批次失败：%v", err)
		}
	}
	if rows, err := claim(); err != nil || len(rows) != 0 {
		t.Fatalf("未完成或命名空间不匹配的批次不得认领，实际 rows=%+v err=%v", rows, err)
	}
	if err := database.WithContext(ctx).Model(&model.ReplyMessageScope{}).Where("tenant_id = ? AND scope_id = ?", 6107, scopeID).Update("namespace", "channel").Error; err != nil {
		t.Fatalf("更新合成批次命名空间失败：%v", err)
	}
	if err := database.WithContext(ctx).Model(&model.ReplyMessageBatch{}).Where("tenant_id = ? AND batch_id = ?", 6107, batchID).
		Updates(map[string]any{"status": "completed", "lease_token": "", "lease_until": now, "consumed_at": now.UnixMilli()}).Error; err != nil {
		t.Fatalf("完成合成回复批次失败：%v", err)
	}
	if err := database.WithContext(ctx).Model(&model.ReplyMessageReceipt{}).Where("tenant_id = ? AND hub_id = ?", 6107, batchSource.ID).Update("state", "consumed").Error; err != nil {
		t.Fatalf("消费合成入站收据失败：%v", err)
	}
	if rows, err := claim(); err != nil || len(rows) != 0 {
		t.Fatalf("仅有其他消息的计数收据不得替代触发消息的登记，实际 rows=%+v err=%v", rows, err)
	}
	triggerReceipt := model.ReplyMessageReceipt{TenantID: 6107, HubID: int64(source.ID), ScopeID: scopeID, State: "pending", CreatedAt: now}
	if err := database.WithContext(ctx).Create(&triggerReceipt).Error; err != nil {
		t.Fatal(err)
	}
	for _, invalid := range []map[string]any{
		{"consumed_at": now.Add(-time.Minute).UnixMilli()},
		{"consumed_at": now.Add(time.Minute).UnixMilli()},
		{"lease_token": "still-running"},
		{"lease_until": now.Add(time.Minute)},
		{"message_ids": model.JSONStrings{fmt.Sprint(source.ID)}},
		{"message_ids": model.JSONStrings{fmt.Sprint(batchSource.ID), fmt.Sprint(batchSource.ID)}},
		{"message_ids": gorm.Expr("'{}'::jsonb")},
	} {
		if err := database.WithContext(ctx).Model(&model.ReplyMessageBatch{}).Where("tenant_id = ? AND batch_id = ?", 6107, batchID).Updates(invalid).Error; err != nil {
			t.Fatal(err)
		}
		if rows, err := claim(); err != nil || len(rows) != 0 {
			t.Fatalf("批次时间、租约或计数证据不符时不得认领，invalid=%v rows=%v err=%v", invalid, rows, err)
		}
		if err := database.WithContext(ctx).Model(&model.ReplyMessageBatch{}).Where("tenant_id = ? AND batch_id = ?", 6107, batchID).
			Updates(map[string]any{"consumed_at": now.UnixMilli(), "lease_token": "", "lease_until": now, "message_ids": batch.MessageIDs}).Error; err != nil {
			t.Fatal(err)
		}
	}
	if rows, err := claim(); err != nil || len(rows) != 1 || rows[0].ID != outbound.ID {
		t.Fatalf("同租户、账号、命名空间的已消费批次仍应正常认领，实际 rows=%+v err=%v", rows, err)
	}
}

func TestOutboundDeliveryBarrier_PagedClaimSkipsMoreThanOnePage(t *testing.T) {
	database := newDeliveryBarrierTestDB(t)
	ctx := tenant.WithTenantID(context.Background(), 6106)
	repository := NewMessageHubRepositoryWithDB(database)
	const platform = "custom"
	const accountID = "synthetic-account"
	const conversationID = "synthetic-conversation"
	for index := range OutboundDeliveryPageSize + 12 {
		seedDeliveryBarrierPair(t, ctx, database, 6106, platform, accountID, conversationID,
			fmt.Sprintf("paged-unknown-%d", index), time.Minute, nil, "pending", model.DelayedStatusUnknown, "channel")
	}
	ready := seedDeliveryBarrierPair(t, ctx, database, 6106, platform, accountID, conversationID,
		"paged-ready", time.Minute, nil, "pending", "", "")
	denied := seedDeliveryBarrierPair(t, ctx, database, 6106, platform, accountID, conversationID,
		"paged-denied", time.Minute, nil, "pending", "", "")
	var claimed []model.MessageHub
	_, err := repository.WithOutboundDeliveryPage(ctx, OutboundDeliveryPage{
		GroupCode: platform, AccountID: accountID, DueBefore: time.Now().Add(-time.Minute),
	}, func(rows []model.MessageHub) []uint {
		if len(rows) != 2 || rows[0].ID != ready.ID || rows[1].ID != denied.ID {
			t.Fatalf("授权前应先过滤超页未知任务，rows=%v", rows)
		}
		return []uint{ready.ID}
	}, func(pageRepository *MessageHubRepository) error {
		var claimErr error
		claimed, claimErr = pageRepository.ClaimPendingOutbound(ctx, platform, accountID, 10, time.Minute)
		return claimErr
	})
	if err != nil || len(claimed) != 1 || claimed[0].ID != ready.ID {
		t.Fatalf("跨过超页未知任务后应认领新行，实际 rows=%+v err=%v", claimed, err)
	}
	remaining, err := repository.FetchOutboundSince(ctx, platform, accountID, uint64(ready.ID), 1)
	if err != nil || len(remaining) != 1 || remaining[0].ID != denied.ID || remaining[0].PushAttempts != 0 {
		t.Fatalf("分页授权外的出站必须保持待发且不消耗次数，rows=%v err=%v", remaining, err)
	}
}

func TestOutboundDeliveryBarrier_RefetchAndClaimRespectScopeAndLease(t *testing.T) {
	database := newDeliveryBarrierTestDB(t)
	ctx := tenant.WithTenantID(context.Background(), 6109)
	repository := NewMessageHubRepositoryWithDB(database)
	const platform = "custom"
	const accountID = "synthetic-account"
	const conversationID = "synthetic-conversation"
	foreign := seedDeliveryBarrierPair(t, tenant.WithTenantID(context.Background(), 6110), database, 6110,
		platform, accountID, conversationID, "foreign-tenant", time.Minute, nil, "pending", "", "")
	if claimed, err := repository.ClaimOutboundForPush(ctx, uint64(foreign.ID), time.Minute); err != nil || claimed {
		t.Fatalf("不能跨租户认领同渠道账号出站，claimed=%v err=%v", claimed, err)
	}
	seedDeliveryBarrierPair(t, ctx, database, 6109, platform, accountID, conversationID, "in-use", time.Minute, nil, "inflight", "", "")
	seedDeliveryBarrierPair(t, ctx, database, 6109, platform, accountID, conversationID, "old-source", time.Hour, nil, "pending", "", "")
	seedDeliveryBarrierPair(t, ctx, database, 6109, platform, accountID, conversationID, "missing-namespace", time.Minute, nil, "pending", model.DelayedStatusUnknown, "")
	for _, state := range []string{"unknown", "expired", "sealed", "superseded", "committing", "delivered"} {
		row := seedDeliveryBarrierPair(t, ctx, database, 6109, platform, accountID, conversationID, "state-"+state, time.Minute, nil, "pending", "", "")
		row.Extra["delivery_state"] = state
		if err := database.WithContext(ctx).Model(&row).Update("extra", row.Extra).Error; err != nil {
			t.Fatal(err)
		}
	}
	held := seedDeliveryBarrierPair(t, ctx, database, 6109, platform, accountID, conversationID, "held-no-task", time.Minute, nil, "pending", "", "")
	held.Extra["quiet_hours_hold"] = true
	if err := database.WithContext(ctx).Model(&held).Update("extra", held.Extra).Error; err != nil {
		t.Fatal(err)
	}
	ready := seedDeliveryBarrierPair(t, ctx, database, 6109, platform, accountID, conversationID, "refetch-ready", time.Minute, nil, "pending", "", "")
	check := func(rows []model.MessageHub, err error) {
		t.Helper()
		if err != nil || len(rows) != 2 {
			t.Fatalf("补拉应返回当前租户来源有效的两条待发行，历史安静时段标记不得阻断，rows=%v err=%v", rows, err)
		}
		found := map[uint]bool{}
		for _, row := range rows {
			found[row.ID] = true
		}
		if !found[ready.ID] || !found[held.ID] {
			t.Fatalf("补拉包含非法来源、跨租户或已认领消息，rows=%v", rows)
		}
	}
	check(repository.FetchOutboundSince(ctx, platform, accountID, 0, 20))
	check(repository.FetchOutboundUndelivered(ctx, platform, accountID, time.Minute, 20))
	var pageRows []model.MessageHub
	_, err := repository.WithOutboundDeliveryPage(ctx, OutboundDeliveryPage{GroupCode: platform, AccountID: accountID}, func(rows []model.MessageHub) []uint {
		pageRows = rows
		return nil
	}, nil)
	check(pageRows, err)
	check(repository.ClaimPendingOutbound(ctx, platform, accountID, 20, time.Minute))
	if claimed, err := repository.ClaimOutboundForPush(ctx, uint64(ready.ID), time.Minute); err != nil || claimed {
		t.Fatalf("轮询租约存续时不能重复认领，claimed=%v err=%v", claimed, err)
	}
}

func TestOutboundDeliveryBarrier_CommitRejectsRevokedReceipt(t *testing.T) {
	database := newDeliveryBarrierTestDB(t)
	ctx := tenant.WithTenantID(context.Background(), 6111)
	repository := NewMessageHubRepositoryWithDB(database)
	row := seedDeliveryBarrierPair(t, ctx, database, 6111, "custom", "account", "conversation", "revocation", time.Minute, nil, "pending", "", "")
	rows, err := repository.ClaimPendingOutbound(ctx, row.GroupCode, row.AccountID, 1, time.Minute)
	if err != nil || len(rows) != 1 || rows[0].ClaimedAt == nil {
		t.Fatalf("认领有效出站失败，rows=%v err=%v", rows, err)
	}
	claim := model.OutboundClaim{
		TenantID: row.TenantID, GroupCode: row.GroupCode, AccountID: row.AccountID, ConversationID: row.ConversationID,
		MsgID: row.MsgID, ClaimedAt: *rows[0].ClaimedAt, PushAttempts: rows[0].PushAttempts,
	}
	if found, err := repository.FindOutboundClaim(ctx, claim); err != nil || found == nil || found.ID != row.ID {
		t.Fatalf("应找到当前有效租约，row=%v err=%v", found, err)
	}
	if err := database.WithContext(ctx).Model(&model.ReplyMessageReceipt{}).
		Where("tenant_id = ? AND batch_id = ?", row.TenantID, row.Extra["reply_message_batch_id"]).Update("state", "frozen").Error; err != nil {
		t.Fatal(err)
	}
	if found, err := repository.FindOutboundClaim(ctx, claim); err != nil || found != nil {
		t.Fatalf("批次收据失效后不得返回租约，row=%v err=%v", found, err)
	}
	if committed, err := repository.CommitOutboundClaim(ctx, claim, time.Now().Add(-time.Minute)); err != nil || committed {
		t.Fatalf("批次收据失效后不得提交，committed=%v err=%v", committed, err)
	}
}

func TestOutboundDeliveryBarrier_ExpiredCommitSettlesUnknownWithoutReplay(t *testing.T) {
	database := newDeliveryBarrierTestDB(t)
	ctx := tenant.WithTenantID(context.Background(), 6112)
	repository := NewMessageHubRepositoryWithDB(database)
	row := seedDeliveryBarrierPair(t, ctx, database, 6112, "custom", "account", "conversation", "expired-commit", time.Hour, nil, model.OutboundStatusCommitting, model.DelayedStatusUnknown, "channel")
	stale := time.Now().Add(-2 * time.Minute).UTC().Truncate(time.Microsecond)
	if err := database.WithContext(ctx).Model(&row).UpdateColumns(map[string]any{"claimed_at": stale, "updated_at": stale}).Error; err != nil {
		t.Fatal(err)
	}
	var settled int64
	_, err := repository.WithOutboundDeliveryPage(ctx, OutboundDeliveryPage{Reclaim: true, DueBefore: time.Now().Add(-time.Minute)}, func(rows []model.MessageHub) []uint {
		return []uint{row.ID}
	}, func(page *MessageHubRepository) error {
		var reclaimErr error
		_, _, settled, reclaimErr = page.ReclaimOutboundSweep(ctx, time.Minute, time.Hour)
		return reclaimErr
	})
	if err != nil || settled != 1 {
		t.Fatalf("来源过期也必须结算超时提交，settled=%d err=%v", settled, err)
	}
	claim := model.OutboundClaim{
		TenantID: row.TenantID, GroupCode: row.GroupCode, AccountID: row.AccountID, ConversationID: row.ConversationID,
		MsgID: row.MsgID, ClaimedAt: stale, PushAttempts: row.PushAttempts,
	}
	if _, applied, err := repository.AckOutboundClaim(ctx, claim, model.BridgeAckStatusDelivered, time.Minute); err != nil || applied {
		t.Fatalf("迟到回执不能覆盖未知结果，applied=%v err=%v", applied, err)
	}
	var current model.MessageHub
	if err := database.WithContext(ctx).First(&current, row.ID).Error; err != nil {
		t.Fatal(err)
	}
	if current.Status != model.BridgeAckStatusUnknown || current.PushError != "outbound_commit_expired" || current.PushAttempts != row.PushAttempts {
		t.Fatalf("提交超时必须保留未知结果及尝试次数，row=%v", current)
	}
	if rows, err := repository.ClaimPendingOutbound(ctx, row.GroupCode, row.AccountID, 1, time.Minute); err != nil || len(rows) != 0 {
		t.Fatalf("超时提交不得再次投递，rows=%v err=%v", rows, err)
	}
}

func TestOutboundDeliveryBarrier_OnlyRetriesUncommittedProtocolFourClaims(t *testing.T) {
	database := newDeliveryBarrierTestDB(t)
	ctx := tenant.WithTenantID(context.Background(), 6113)
	repository := NewMessageHubRepositoryWithDB(database)
	const platform = "custom"
	const accountID = "account"
	stale := time.Now().Add(-time.Minute).UTC().Truncate(time.Microsecond)
	for _, identity := range []string{"legacy", "current"} {
		row := seedDeliveryBarrierPair(t, ctx, database, 6113, platform, accountID, "conversation", identity, 2*time.Minute, nil, "inflight", "", "")
		if identity == "legacy" {
			delete(row.Extra, "outbound_protocol")
		}
		if err := database.WithContext(ctx).Model(&row).Updates(map[string]any{"claimed_at": stale, "extra": row.Extra}).Error; err != nil {
			t.Fatal(err)
		}
		claim := model.OutboundClaim{
			TenantID: row.TenantID, GroupCode: row.GroupCode, AccountID: row.AccountID, ConversationID: row.ConversationID,
			MsgID: row.MsgID, ClaimedAt: stale, PushAttempts: row.PushAttempts,
		}
		if identity == "legacy" {
			if granted, err := repository.CommitOutboundClaim(ctx, claim, stale.Add(-time.Minute)); err != nil || granted {
				t.Fatalf("旧协议租约不得取得新协议提交许可，granted=%v err=%v", granted, err)
			}
		}
		if granted, err := repository.CommitOutboundClaim(ctx, claim, stale); err != nil || granted {
			t.Fatalf("到期的租约不得提交，granted=%v err=%v", granted, err)
		}
	}
	rows, err := repository.ClaimPendingOutbound(ctx, platform, accountID, 2, 30*time.Second)
	if err != nil || len(rows) != 1 || rows[0].MsgID != platform+"-out-correlation-current" || rows[0].PushAttempts != 2 {
		t.Fatalf("只能重领等待提交的协议 4 租约并保留尝试次数，rows=%v err=%v", rows, err)
	}
}

func TestOutboundDeliveryBarrier_ConflictPreservesIdentityAndAllowsFreshRetry(t *testing.T) {
	database := newDeliveryBarrierTestDB(t)
	ctx := tenant.WithTenantID(context.Background(), 6114)
	repository := NewDelayedOutboundRepositoryWithDB(database)
	row := seedDeliveryBarrierPair(t, ctx, database, 6114, "custom", "account", "conversation", "fresh", time.Minute, nil, "failed", "", "")
	retry := row
	retry.ID = 0
	retry.Status = "pending"
	retry.Content = "同轮重新生成的合成回复"
	for _, change := range []func(*model.MessageHub){
		func(candidate *model.MessageHub) { candidate.ReceiverID = "other-customer" },
		func(candidate *model.MessageHub) { candidate.SenderID = "other-account" },
		func(candidate *model.MessageHub) { candidate.Extra["reply_message_batch_id"] = "other" },
		func(candidate *model.MessageHub) { candidate.Extra["quiet_hours_hold"] = true },
		func(candidate *model.MessageHub) { candidate.Extra["delivery_state"] = "unknown" },
	} {
		candidate := retry
		candidate.Extra = model.JSONMap{}
		for key, value := range retry.Extra {
			candidate.Extra[key] = value
		}
		change(&candidate)
		if stored, err := repository.CreateMessageHubIdempotent(ctx, &candidate); err != nil || stored == nil || stored.ID != 0 {
			t.Fatalf("身份变化、暂存或未知结果不能复活失败行，stored=%v err=%v", stored, err)
		}
	}
	if stored, err := repository.CreateMessageHubIdempotent(ctx, &retry); err != nil || stored == nil || stored.ID != row.ID {
		t.Fatalf("同轮可信的未认领失败行应能恢复，stored=%v err=%v", stored, err)
	}
	rows, err := NewMessageHubRepositoryWithDB(database).ClaimPendingOutbound(ctx, row.GroupCode, row.AccountID, 2, time.Minute)
	if err != nil || len(rows) != 1 || rows[0].ID != row.ID || rows[0].Content != retry.Content || rows[0].PushAttempts != 1 {
		t.Fatalf("恢复后只允许认领原行一次，rows=%v err=%v", rows, err)
	}
}

func TestOutboundDeliveryBarrier_SweepExpiresOldRowsWithoutRequeueing(t *testing.T) {
	database := newDeliveryBarrierTestDB(t)
	ctx := tenant.WithTenantID(context.Background(), 6115)
	repository := NewMessageHubRepositoryWithDB(database)
	old := time.Now().Add(-48 * time.Hour)
	for _, scenario := range []struct {
		identity, status, delayedStatus, expectedStatus string
		attempts                                        int
	}{
		{"waiting", "pending", "", "expired", 0},
		{"uncommitted", "inflight", "", "expired", 1},
		{"exhausted", "inflight", "", "failed", MaxOutboundPushAttempts},
		{"unconfirmed", "pending", model.DelayedStatusUnknown, "pending", 0},
		{"deferred", "pending", model.DelayedStatusPending, "pending", 0},
		{"legacy", "inflight", "", "inflight", 1},
	} {
		row := seedDeliveryBarrierPair(t, ctx, database, 6115, "custom", "account", "conversation", scenario.identity, 49*time.Hour, nil, scenario.status, scenario.delayedStatus, "channel")
		if scenario.identity == "legacy" {
			delete(row.Extra, "outbound_protocol")
		}
		updates := map[string]any{"created_at": old, "extra": row.Extra, "push_attempts": scenario.attempts}
		if row.ClaimedAt != nil {
			updates["claimed_at"] = old
		}
		if err := database.WithContext(ctx).Model(&row).UpdateColumns(updates).Error; err != nil {
			t.Fatal(err)
		}
		page := OutboundDeliveryPage{Reclaim: true, DueBefore: time.Now().Add(-time.Minute), AgeBefore: time.Now().Add(-24 * time.Hour)}
		_, err := repository.WithOutboundDeliveryPage(ctx, page, func(rows []model.MessageHub) []uint {
			if len(rows) != 1 || rows[0].ID != row.ID {
				t.Fatalf("回收候选与本轮范围不符，rows=%v", rows)
			}
			return []uint{row.ID}
		}, func(scoped *MessageHubRepository) error {
			reclaimed, _, _, err := scoped.ReclaimOutboundSweep(ctx, time.Minute, 24*time.Hour)
			if reclaimed != 0 {
				t.Errorf("历史行不应重新入队，reclaimed=%d", reclaimed)
			}
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		var stored model.MessageHub
		if err := database.WithContext(ctx).First(&stored, row.ID).Error; err != nil {
			t.Fatal(err)
		}
		if stored.Status != scenario.expectedStatus || stored.PushAttempts != scenario.attempts {
			t.Fatalf("%s 回收结果错误，status=%s attempts=%d", scenario.identity, stored.Status, stored.PushAttempts)
		}
	}
}

func TestOutboundDeliveryBarrier_ConcurrentClaimAndCommitHaveOneWinner(t *testing.T) {
	database := newDeliveryBarrierTestDB(t)
	ctx := tenant.WithTenantID(context.Background(), 6116)
	repository := NewMessageHubRepositoryWithDB(database)
	row := seedDeliveryBarrierPair(t, ctx, database, 6116, "custom", "account", "conversation", "concurrent", time.Minute, nil, "pending", "", "")
	assertOneWinner := func(attempt func(int) (bool, error)) {
		t.Helper()
		var workers sync.WaitGroup
		start := make(chan struct{})
		winners := make(chan struct{}, 6)
		for index := range cap(winners) {
			workers.Go(func() {
				<-start
				won, err := attempt(index)
				if err != nil {
					t.Error(err)
				} else if won {
					winners <- struct{}{}
				}
			})
		}
		close(start)
		workers.Wait()
		if len(winners) != 1 {
			t.Fatalf("每轮只能成功一次，实际成功 %d 次", len(winners))
		}
	}
	assertOneWinner(func(index int) (bool, error) {
		if index%2 == 0 {
			return repository.ClaimOutboundForPush(ctx, uint64(row.ID), time.Minute)
		}
		rows, err := repository.ClaimPendingOutbound(ctx, row.GroupCode, row.AccountID, 1, time.Minute)
		return len(rows) == 1, err
	})
	var current model.MessageHub
	if err := database.WithContext(ctx).First(&current, row.ID).Error; err != nil || current.ClaimedAt == nil || current.PushAttempts != 1 {
		t.Fatalf("并发认领应只消耗一次预算，row=%v err=%v", current, err)
	}
	claim := model.OutboundClaim{
		TenantID: row.TenantID, GroupCode: row.GroupCode, AccountID: row.AccountID, ConversationID: row.ConversationID,
		MsgID: row.MsgID, ClaimedAt: *current.ClaimedAt, PushAttempts: current.PushAttempts,
	}
	assertOneWinner(func(int) (bool, error) {
		return repository.CommitOutboundClaim(ctx, claim, time.Now().Add(-time.Minute))
	})
	if _, applied, err := repository.AckOutboundClaim(ctx, claim, model.BridgeAckStatusDelivered, time.Minute); err != nil || !applied {
		t.Fatalf("有效提交应接受一次成功回执，applied=%v err=%v", applied, err)
	}
	if _, applied, err := repository.AckOutboundClaim(ctx, claim, model.BridgeAckStatusFailed, time.Minute); err != nil || applied {
		t.Fatalf("迟到失败回执不得覆盖已送达，applied=%v err=%v", applied, err)
	}
}

func TestOutboundDeliveryBarrier_GroupRequiresMatchingSourceAndBatchScope(t *testing.T) {
	database := newDeliveryBarrierTestDB(t)
	ctx := tenant.WithTenantID(context.Background(), 6117)
	repository := NewMessageHubRepositoryWithDB(database)
	row := seedDeliveryBarrierPair(t, ctx, database, 6117, "custom", "group-account", "thread", "group", time.Minute, nil, "pending", "", "")
	setGroup := func(modelType any, filter string, identity any, groupField, groupID string) {
		t.Helper()
		if err := database.WithContext(ctx).Model(modelType).Where("tenant_id = ?", row.TenantID).Where(filter, identity).
			Updates(map[string]any{"is_group": true, groupField: groupID}).Error; err != nil {
			t.Fatal(err)
		}
	}
	check := func(want bool) {
		t.Helper()
		if claimed, err := repository.ClaimOutboundForPush(ctx, uint64(row.ID), time.Minute); err != nil || claimed != want {
			t.Fatalf("群聊认领结果不符，claimed=%v want=%v err=%v", claimed, want, err)
		}
	}
	setGroup(&model.MessageHub{}, "id = ?", row.ID, "group_id", "group-one")
	setGroup(&model.MessageHub{}, "direction = ?", "inbound", "group_id", "group-two")
	setGroup(&model.ReplyMessageScope{}, "scope_id = ?", "scope-group", "conversation_id", "group-two")
	check(false)
	setGroup(&model.MessageHub{}, "direction = ?", "inbound", "group_id", "group-one")
	check(false)
	setGroup(&model.ReplyMessageScope{}, "scope_id = ?", "scope-group", "conversation_id", "group-one")
	check(true)
}

func channelGroupCodeForTest(platform string) string {
	if group := sourcechannel.GroupCode(platform); group != "" {
		return group
	}
	return platform
}
