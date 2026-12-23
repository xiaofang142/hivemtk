package repository

import (
	"context"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"

	"gorm.io/gorm"
)

type privateReplyScenario struct {
	name          string
	platform      string
	accountID     string
	sourceAge     time.Duration
	incoming      model.JSONMap
	outgoing      model.JSONMap
	delayedStatus string
}

func seedChannelBusPrivateReply(t *testing.T, ctx context.Context, database *gorm.DB, scenario privateReplyScenario) model.MessageHub {
	t.Helper()
	if scenario.platform == "" {
		scenario.platform = "qq"
	}
	if scenario.accountID == "" {
		scenario.accountID = "1"
	}
	incoming := model.JSONMap{"ctx.sagex": true, "sender_type": "customer"}
	for key, value := range scenario.incoming {
		incoming[key] = value
	}
	row := seedDeliveryBarrierPair(
		t, ctx, database, 6199, scenario.platform, scenario.accountID, "private-"+scenario.name, scenario.name,
		scenario.sourceAge, incoming, "pending", scenario.delayedStatus, "channel",
	)
	if err := database.WithContext(ctx).Model(&model.MessageHub{}).
		Where("tenant_id = ? AND msg_id = ?", row.TenantID, row.Extra["source_message_id"]).
		Update("sender_name", "测试客户").Error; err != nil {
		t.Fatal(err)
	}
	row.Extra["delivery_route"] = "channelbus"
	row.Extra["target_type"] = "private"
	row.Extra["target_name"] = "测试客户"
	for key, value := range scenario.outgoing {
		if value == nil {
			delete(row.Extra, key)
		} else {
			row.Extra[key] = value
		}
	}
	if err := database.WithContext(ctx).Model(&model.MessageHub{}).
		Where("tenant_id = ? AND id = ?", row.TenantID, row.ID).Update("extra", row.Extra).Error; err != nil {
		t.Fatal(err)
	}
	return row
}

func TestChannelBusReplyRoute_ClaimCommitAndAck(t *testing.T) {
	for _, scenario := range []struct {
		name     string
		platform string
		ack      string
		revoke   bool
	}{
		{"douyin", "douyin", model.BridgeAckStatusDelivered, false},
		{"xiaohongshu", "xiaohongshu", model.BridgeAckStatusDelivered, false},
		{"qq", "qq", model.BridgeAckStatusDelivered, false},
		{"unknown", "qq", model.BridgeAckStatusUnknown, false},
		{"revoked", "qq", "", true},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			database := newDeliveryBarrierTestDB(t)
			ctx := tenant.WithTenantID(context.Background(), 6199)
			repo := NewMessageHubRepositoryWithDB(database)
			reply := privateReplyScenario{name: scenario.name, platform: scenario.platform}
			if scenario.platform == "qq" {
				reply.incoming = model.JSONMap{"sagex": true}
			}
			row := seedChannelBusPrivateReply(t, ctx, database, reply)
			const lease = 30 * time.Second
			rows, err := repo.ClaimPendingOutbound(ctx, row.Platform, row.AccountID, 1, lease)
			if err != nil || len(rows) != 1 || rows[0].ID != row.ID || rows[0].ClaimedAt == nil {
				t.Fatalf("新私信回复无法领取，数量=%d err=%v", len(rows), err)
			}
			claim := model.OutboundClaim{
				TenantID: row.TenantID, Platform: row.Platform, AccountID: row.AccountID, ConversationID: row.ConversationID,
				MsgID: row.MsgID, ClaimedAt: *rows[0].ClaimedAt, PushAttempts: rows[0].PushAttempts,
			}
			if scenario.revoke {
				if err := database.WithContext(ctx).Model(&model.ChannelAccount{}).
					Where("tenant_id = ? AND id = ?", row.TenantID, 1).Update("private_reply_enabled", false).Error; err != nil {
					t.Fatal(err)
				}
			}
			committed, err := repo.CommitOutboundClaim(ctx, claim, time.Now().Add(-lease))
			if err != nil || committed == scenario.revoke {
				t.Fatalf("提交未按当前授权判定，committed=%v err=%v", committed, err)
			}
			if scenario.revoke {
				return
			}
			if _, applied, err := repo.AckOutboundClaim(ctx, claim, scenario.ack, lease); err != nil || !applied {
				t.Fatalf("未接受当前租约回执，applied=%v err=%v", applied, err)
			}
			if rows, err := repo.ClaimPendingOutbound(ctx, row.Platform, row.AccountID, 1, lease); err != nil || len(rows) != 0 {
				t.Fatalf("已回执消息不得再次领取，数量=%d err=%v", len(rows), err)
			}
		})
	}
}

func TestChannelBusReplyRoute_RejectsUnverifiedAndHistoricalSources(t *testing.T) {
	database := newDeliveryBarrierTestDB(t)
	ctx := tenant.WithTenantID(context.Background(), 6199)
	repo := NewMessageHubRepositoryWithDB(database)
	for _, scenario := range []privateReplyScenario{
		{name: "legacy", outgoing: model.JSONMap{"delivery_route": nil}},
		{name: "legacy-qq", incoming: model.JSONMap{"sagex": true, "ctx.sagex": false}, outgoing: model.JSONMap{"delivery_route": nil}},
		{name: "unsupported", platform: "personal_wx"},
		{name: "wrong-account", accountID: "2"},
		{name: "wrong-name", outgoing: model.JSONMap{"target_name": "其他人"}},
		{name: "wrong-name-without-marker", incoming: model.JSONMap{"ctx.sagex": false}, outgoing: model.JSONMap{"target_name": "其他人"}},
		{name: "wrong-target", outgoing: model.JSONMap{"target_type": "group"}},
		{name: "stale", sourceAge: 6 * time.Minute},
		{name: "unknown-sender", incoming: model.JSONMap{"sender_type": ""}},
		{name: "other-ingress", incoming: model.JSONMap{"ingress_entry": "import"}},
		{name: "history", incoming: model.JSONMap{"history_only": true}},
		{name: "untrusted", incoming: model.JSONMap{"time_untrusted": true}},
		{name: "duplicate", incoming: model.JSONMap{"duplicate_of": "prior"}},
		{name: "unknown-direction", incoming: model.JSONMap{"direction_observed": "unknown"}},
		{name: "outgoing-marker", outgoing: model.JSONMap{"sagex": true}},
		{name: "outgoing-context", outgoing: model.JSONMap{"ctx.sagex": true}},
		{name: "delayed-unknown", delayedStatus: model.DelayedStatusUnknown},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			row := seedChannelBusPrivateReply(t, ctx, database, scenario)
			if claimed, err := repo.ClaimOutboundForPush(ctx, uint64(row.ID), 30*time.Second); err != nil || claimed {
				t.Fatalf("不合规消息不得推送，claimed=%v err=%v", claimed, err)
			}
		})
	}
}

func TestChannelBusReplyRoute_DelayedRetryChecksTaskAndSourceSeparately(t *testing.T) {
	database := newDeliveryBarrierTestDB(t)
	ctx := tenant.WithTenantID(context.Background(), 6199)
	repo := NewDelayedOutboundRepository(database)
	for _, scenario := range []struct {
		name   string
		marker string
	}{
		{"marked-task", "sagex"},
		{"marked-task-context", "ctx.sagex"},
		{"marked-source-only", ""},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			row := seedChannelBusPrivateReply(t, ctx, database, privateReplyScenario{name: scenario.name})
			task := model.DelayedOutboundReply{
				TenantID: row.TenantID, Platform: row.Platform, AccountID: row.AccountID, ConversationID: row.ConversationID,
				SenderID: row.ReceiverID, CorrelationID: row.Extra["correlation_id"].(string), Origin: "ai",
				Content: row.Content, HubExtra: row.Extra, SendAt: time.Now().Add(-time.Second),
				Status: model.DelayedStatusPending, Kind: model.DelayedKindSendRetry,
			}
			if scenario.marker != "" {
				task.HubExtra[scenario.marker] = true
			}
			if err := repo.CreatePending(ctx, &task); err != nil {
				t.Fatal(err)
			}
			picked, err := repo.PickDueForUpdate(ctx, time.Now(), 10)
			if err != nil {
				t.Fatal(err)
			}
			if scenario.marker != "" {
				if len(picked) != 0 {
					t.Fatal("延迟任务自身带禁发标记时不得重试")
				}
				return
			}
			if len(picked) != 1 || picked[0].ID != task.ID || picked[0].ClaimToken == "" {
				t.Fatalf("仅入站带来源标记应允许本次到期重试，数量=%d", len(picked))
			}
		})
	}
}
