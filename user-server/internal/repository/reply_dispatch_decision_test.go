package repository

import (
	"context"
	"fmt"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
)

func TestReplyDispatch_OnlyCustomerServiceIndividualReceiptsCount(t *testing.T) {
	database := testutil.NewTestDB(t, &model.MessageHub{}, &model.ReplyDispatchDecision{}, &model.AgentQualityPolicy{}, &model.MessageTrace{})
	ctx := tenant.OnlyTenant(context.Background(), 7519)
	for i := range 18 {
		kind := "internal_notification"
		if i == 17 {
			kind = "batch_ack"
		}
		row := model.MessageHub{TenantID: 7519, GroupCode: "synthetic", AccountID: "12", MsgID: fmt.Sprint(i), Direction: "outbound", Status: "delivered", IsAIReply: true, Extra: model.JSONMap{"delivery_kind": kind}, SentAt: time.Now()}
		if err := database.WithContext(ctx).Create(&row).Error; err != nil {
			t.Fatal(err)
		}
	}
	counts, err := NewMessageJourneyRepository(database).ReplySummary(ctx, time.Now().Add(-time.Hour))
	if err != nil || counts.Confirmed != 0 {
		t.Fatalf("17 条内部通知与 1 个批量确认不能算客服逐条确认，实际 %d，错误 %v", counts.Confirmed, err)
	}
}

func TestReplyDispatch_UnboundLegacyReplyCannotOccupyFirstPage(t *testing.T) {
	database := testutil.NewTestDB(t, &model.MessageHub{}, &model.DelayedOutboundReply{}, &model.ReplyMessageScope{}, &model.ReplyMessageReceipt{}, &model.ReplyMessageBatch{}, &model.ReplyGroupGrant{}, &model.AgentQualityPolicy{}, &model.ChannelAccount{}, &model.ReplyDispatchDecision{})
	ctx := tenant.OnlyTenant(context.Background(), 7519)
	policy := model.AgentQualityPolicy{TenantID: 7519, GroupCode: "synthetic", AccountID: 1, Module: "reply", Mode: "enforce", AgentID: 8, Version: 4, IsCurrent: true, MinScore: 50, ValiditySeconds: 86400, BatchWindowSeconds: 30, ChangedBy: 1}
	if err := database.WithContext(ctx).Create(&policy).Error; err != nil {
		t.Fatal(err)
	}
	for i := range OutboundDeliveryPageSize {
		seedDeliveryBarrierPair(t, ctx, database, 7519, "synthetic", "1", "conversation", fmt.Sprint(i), time.Minute, nil, "pending", "", "")
	}
	allowed := seedDeliveryBarrierPair(t, ctx, database, 7519, "synthetic", "1", "conversation", "human", time.Minute, nil, "pending", "", "")
	delete(allowed.Extra, "reply_message_batch_id")
	allowed.Extra["origin"] = "human"
	if err := database.WithContext(ctx).Model(&allowed).Updates(map[string]any{"is_ai_reply": false, "extra": allowed.Extra}).Error; err != nil {
		t.Fatal(err)
	}
	repo := NewMessageHubRepositoryWithDB(database)
	rows, err := repo.ClaimPendingOutbound(ctx, "synthetic", "1", 1, time.Minute)
	if err != nil || len(rows) != 1 || rows[0].ID != allowed.ID {
		t.Fatalf("首屏自动回复缺授权绑定，应取下一页人工出站 %d，实际 %+v，错误 %v", allowed.ID, rows, err)
	}
}

func TestReplyDispatch_EnforcedPolicyRechecksGroupGrantAndAllowsDirectReply(t *testing.T) {
	database := testutil.NewTestDB(t, &model.MessageHub{}, &model.DelayedOutboundReply{}, &model.ReplyMessageScope{}, &model.ReplyMessageReceipt{}, &model.ReplyMessageBatch{}, &model.ReplyGroupGrant{}, &model.AgentQualityPolicy{}, &model.ChannelAccount{}, &model.ReplyDispatchDecision{})
	ctx := tenant.OnlyTenant(context.Background(), 7519)
	policy := model.AgentQualityPolicy{TenantID: 7519, GroupCode: "synthetic", AccountID: 1, Module: "reply", Mode: "enforce", AgentID: 8, Version: 4, IsCurrent: true, MinScore: 50, ValiditySeconds: 86400, BatchWindowSeconds: 30, ChangedBy: 1}
	if err := database.WithContext(ctx).Create(&policy).Error; err != nil {
		t.Fatal(err)
	}
	activeGrant := model.ReplyGroupGrant{TenantID: 7519, AccountID: 1, GroupCode: "synthetic", GroupID: "authorized-group", AgentID: 8, Version: 5, Topics: model.JSONStrings{"deploy"}, HelpExpressions: model.JSONStrings{"how"}, Exclusions: model.JSONStrings{}}
	if err := database.WithContext(ctx).Create(&activeGrant).Error; err != nil {
		t.Fatal(err)
	}
	revokedAt := time.Now().UTC()
	revokedGrant := model.ReplyGroupGrant{TenantID: 7519, AccountID: 1, GroupCode: "synthetic", GroupID: "revoked-group", AgentID: 8, Version: 5, Topics: model.JSONStrings{"deploy"}, HelpExpressions: model.JSONStrings{"how"}, Exclusions: model.JSONStrings{}, RevokedAt: &revokedAt}
	if err := database.WithContext(ctx).Create(&revokedGrant).Error; err != nil {
		t.Fatal(err)
	}

	seedGroupReply := func(identity, groupID string, grant model.ReplyGroupGrant) model.MessageHub {
		t.Helper()
		row := seedDeliveryBarrierPair(t, ctx, database, 7519, "synthetic", "1", "conversation-"+identity, identity, time.Minute, nil, "pending", "", "")
		metadata := model.JSONMap{}
		for key, value := range row.Extra {
			metadata[key] = value
		}
		metadata["reply_authorization_checked"] = true
		metadata["reply_authorization_account_id"] = uint(1)
		metadata["reply_authorization_agent_id"] = uint(8)
		metadata["reply_authorization_policy_version"] = uint(4)
		metadata["reply_authorization_grant_id"] = grant.ID
		metadata["reply_authorization_grant_version"] = uint(5)
		if err := database.WithContext(ctx).Model(&row).Updates(map[string]any{"is_group": true, "group_id": groupID, "extra": metadata}).Error; err != nil {
			t.Fatal(err)
		}
		if err := database.WithContext(ctx).Model(&model.MessageHub{}).Where("tenant_id = ? AND msg_id = ?", 7519, "source-"+identity).Updates(map[string]any{"is_group": true, "group_id": groupID}).Error; err != nil {
			t.Fatal(err)
		}
		if err := database.WithContext(ctx).Model(&model.ReplyMessageScope{}).Where("tenant_id = ? AND scope_id = ?", 7519, "scope-"+identity).Updates(map[string]any{"is_group": true, "conversation_id": groupID}).Error; err != nil {
			t.Fatal(err)
		}
		return row
	}
	authorized := seedGroupReply("authorized", "authorized-group", activeGrant)
	revoked := seedGroupReply("revoked", "revoked-group", revokedGrant)
	direct := seedDeliveryBarrierPair(t, ctx, database, 7519, "synthetic", "1", "conversation-direct", "direct-direct", time.Minute, nil, "pending", "", "")
	directMetadata := model.JSONMap{}
	for key, value := range direct.Extra {
		directMetadata[key] = value
	}
	directMetadata["reply_authorization_checked"] = true
	directMetadata["reply_authorization_account_id"] = uint(1)
	directMetadata["reply_authorization_agent_id"] = uint(8)
	directMetadata["reply_authorization_policy_version"] = uint(4)
	if err := database.WithContext(ctx).Model(&direct).Updates(map[string]any{"extra": directMetadata}).Error; err != nil {
		t.Fatal(err)
	}
	rows, err := NewMessageHubRepositoryWithDB(database).ClaimPendingOutbound(ctx, "synthetic", "1", 10, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	claimed := make(map[uint]bool, len(rows))
	for _, row := range rows {
		claimed[row.ID] = true
	}
	t.Logf("合成出站 ID：authorized=%d revoked=%d direct=%d，领取=%v", authorized.ID, revoked.ID, direct.ID, claimed)
	if !claimed[authorized.ID] || !claimed[direct.ID] || claimed[revoked.ID] {
		t.Fatalf("有效群授权与私聊应可领取、撤销授权应阻断：授权群=%t 私聊=%t 撤销群=%t，实际领取 %v", claimed[authorized.ID], claimed[direct.ID], claimed[revoked.ID], claimed)
	}
}

func TestReplySummary_CountsDirectAIReplyOutboxWithoutDoubleCountingDecisions(t *testing.T) {
	database := testutil.NewTestDB(t, &model.MessageHub{}, &model.ReplyDispatchDecision{}, &model.MessageTrace{})
	ctx := tenant.OnlyTenant(context.Background(), 7521)
	now := time.Now().UTC().Truncate(time.Millisecond)
	sequence := 0
	createOutbound := func(tenantID uint, status string, extra model.JSONMap, sentAfter time.Duration) model.MessageHub {
		t.Helper()
		sequence++
		row := model.MessageHub{
			TenantID: tenantID, GroupCode: "synthetic", AccountID: "57", MsgID: fmt.Sprintf("summary-%d", sequence),
			Direction: "outbound", Status: status, MsgType: "text", ConversationID: "summary-conversation",
			IsAIReply: true, Extra: extra, CreatedAt: now, SentAt: now.Add(sentAfter),
		}
		if err := database.WithContext(ctx).Create(&row).Error; err != nil {
			t.Fatal(err)
		}
		return row
	}
	autoReply := func(scenario string) model.JSONMap {
		return model.JSONMap{"origin": "ai", "scenario": scenario}
	}
	createOutbound(7521, "pending", autoReply("auto_reply"), 0)
	createOutbound(7521, "delivered", autoReply("auto_reply"), 500*time.Millisecond)
	createOutbound(7521, "failed", autoReply("auto_reply"), 0)
	createOutbound(7521, "expired", autoReply("auto_reply"), 0)
	createOutbound(7521, "unknown", autoReply("auto_reply"), 0)
	createOutbound(7521, "delivered", model.JSONMap{"delivery_kind": "internal_notification"}, 0)
	createOutbound(7521, "delivered", model.JSONMap{"delivery_kind": "batch_ack"}, 0)
	createOutbound(7522, "pending", autoReply("auto_reply"), 0)
	decisionCovered := createOutbound(7521, "delivered", autoReply("other"), time.Second)
	decision := model.ReplyDispatchDecision{
		TenantID: 7521, OutboundHubID: decisionCovered.ID, SourceHubID: 1, AccountID: 1,
		GrantID: 1, GrantVersion: 1, PolicyVersion: 1, AgentID: 1,
		Decision: "confirmed", Reason: "synthetic_confirmed", DeliveryStatus: "confirmed",
	}
	if err := database.WithContext(ctx).Create(&decision).Error; err != nil {
		t.Fatal(err)
	}
	counts, err := NewMessageJourneyRepository(database).ReplySummary(ctx, now.Add(-time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if counts.Generated != 1 || counts.Confirmed != 2 || counts.Failed != 2 || counts.Unknown != 1 || counts.AvgMs != 750 {
		t.Fatalf("直接自动回复与派发决策聚合不符: %+v", counts)
	}
}
