package service

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	agentcontext "hivemtk-user/internal/aiagent/context"
	"hivemtk-user/internal/channelcaps"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/sourcechannel"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/pkg/tracing"
	"hivemtk-user/internal/repository"
)

func TestChannelGroupRuntimeNormalization_OutboundCanonicalGroup(t *testing.T) {
	useLegacyBridgeFixture(t)
	cases := []struct {
		name           string
		channel        WebhookChannel
		wantGroup      string
		wantSourceRaw  string
		bridgeOutbound bool
	}{
		{name: "qq", channel: ChannelQQ, wantGroup: "sagex", wantSourceRaw: "qq", bridgeOutbound: true},
		{name: "douyin", channel: ChannelDouyin, wantGroup: "sagex", wantSourceRaw: "douyin", bridgeOutbound: true},
		{name: "wechat", channel: ChannelWechat, wantGroup: "wechat_official", wantSourceRaw: "wechat"},
		{name: "weixin", channel: WebhookChannel("weixin"), wantGroup: "wechat_official", wantSourceRaw: "wechat"},
		{name: "wecom", channel: ChannelWeCom, wantGroup: "wecom"},
		{name: "wecomcs", channel: ChannelWeComCS, wantGroup: "wecomcs"},
		{name: "feishu", channel: ChannelFeishu, wantGroup: "feishu"},
		{name: "telegram", channel: ChannelTelegram, wantGroup: "telegram"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			database := outboundParityDB(t)
			service := newOutboundParityService(t, database)
			service.ingressSvc = nil
			const tenantID uint = 71
			unique := time.Now().UnixNano()
			account := seedCanonicalOutboundAccount(t, database, tenantID, string(tc.channel), fmt.Sprintf("norm-out-%s-%d", tc.name, unique))
			conversationID := fmt.Sprintf("conv-norm-%s-%d", tc.name, unique)
			correlationID := fmt.Sprintf("corr-norm-%s-%d", tc.name, unique)
			eventID := fmt.Sprintf("evt-norm-%s-%d", tc.name, unique)
			releaseReplyClaimForTest(t, eventID)
			ctx := outboundParityContext(t, tenantID, tc.channel, account)
			ctx = OutboundCorrelationToContext(ctx, correlationID)
			source := outboundParitySource(tenantID, tc.channel, account, conversationID)
			source.Extra["turn_id"] = tracing.BusinessTurnID(tenantID, tc.wantGroup, account, conversationID, source.MsgID)
			sender := &lifecycleSenderStub{result: &OutboundResult{Sent: true, PlatformMsgID: "p-" + tc.name}}
			service.senders[tc.channel] = sender
			service.senders[WebhookChannel(tc.wantGroup)] = sender
			payload := &ParsedPayload{EventID: eventID, Sender: source.SenderID}
			sent, sendErr := service.sendOutbound(ctx, tc.channel, account, payload, "canonical reply", source, nil)
			if !sent || sendErr != nil {
				t.Fatalf("outbound %s: sent=%v err=%v", tc.channel, sent, sendErr)
			}
			row := readOutboundParityRow(t, database, tc.channel, correlationID)
			if row.GroupCode != tc.wantGroup {
				t.Fatalf("persisted GroupCode=%q, want %q", row.GroupCode, tc.wantGroup)
			}
			if row.Extra["turn_id"] != source.Extra["turn_id"] {
				t.Fatalf("turn_id=%v, want %q", row.Extra["turn_id"], source.Extra["turn_id"])
			}
			if tc.wantSourceRaw != "" {
				if got, _ := row.Extra["source_channel"].(string); got != tc.wantSourceRaw {
					t.Fatalf("source_channel=%q, want %q", got, tc.wantSourceRaw)
				}
			}
		})
	}
}

func TestChannelGroupRuntimeNormalization_DelayedReplayCanonicalGroup(t *testing.T) {
	cases := []struct {
		name           string
		channel        WebhookChannel
		wantGroup      string
		wantReplayChan WebhookChannel
	}{
		{name: "qq", channel: ChannelQQ, wantGroup: "sagex", wantReplayChan: ChannelQQ},
		{name: "douyin", channel: ChannelDouyin, wantGroup: "sagex", wantReplayChan: ChannelDouyin},
		{name: "wechat", channel: ChannelWechat, wantGroup: "wechat_official", wantReplayChan: ChannelWechat},
		{name: "weixin", channel: WebhookChannel("weixin"), wantGroup: "wechat_official", wantReplayChan: ChannelWechat},
		{name: "wecom", channel: ChannelWeCom, wantGroup: "wecom", wantReplayChan: ChannelWeCom},
		{name: "wecomcs", channel: ChannelWeComCS, wantGroup: "wecomcs", wantReplayChan: ChannelWeComCS},
		{name: "feishu", channel: ChannelFeishu, wantGroup: "feishu", wantReplayChan: ChannelFeishu},
		{name: "telegram", channel: ChannelTelegram, wantGroup: "telegram", wantReplayChan: ChannelTelegram},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fixture := claimDelayedReplyForTest(t, tc.channel, model.DelayedKindSendRetry)
			if fixture.claim.GroupCode != tc.wantGroup {
				t.Fatalf("delayed task GroupCode=%q, want %q", fixture.claim.GroupCode, tc.wantGroup)
			}
			if got := delayedReplayChannel(fixture.claim); got != tc.wantReplayChan {
				t.Fatalf("delayed replay channel=%q, want %q", got, tc.wantReplayChan)
			}
			eventID := fmt.Sprintf("delayed-%d-%s", fixture.claim.ID, fixture.claim.ClaimToken)
			releaseReplyClaimForTest(t, eventID)
			fixture.service.senders[delayedReplayChannel(fixture.claim)] = fixture.sender
			fixture.sender.err = nil
			fixture.sender.result = &OutboundResult{Sent: true, PlatformMsgID: "p-replayed"}
			fixture.service.replayDelayedOutbound(fixture.ctx, fixture.claim)
			stored := fixture.storedTask(t)
			if stored.Status != model.DelayedStatusSent || stored.SentAt == nil {
				t.Fatalf("delayed replay status=%q sent_at=%v last_error=%q", stored.Status, stored.SentAt, stored.LastError)
			}
			row := readOutboundParityRow(t, fixture.database, tc.channel, fixture.claim.CorrelationID)
			if row.GroupCode != tc.wantGroup {
				t.Fatalf("canonical outbound GroupCode=%q, want %q", row.GroupCode, tc.wantGroup)
			}
			if row.Status != OutboundStatusSent {
				t.Fatalf("canonical outbound status=%q, want %q", row.Status, OutboundStatusSent)
			}
			if fixture.sender.calls != 1 {
				t.Fatalf("sender calls=%d, want one replay call", fixture.sender.calls)
			}
			if sourcechannel.Normalize(string(tc.channel)) != tc.wantGroup {
				if raw, _ := row.Extra["source_channel"].(string); strings.TrimSpace(raw) == "" {
					t.Fatalf("canonical outbound lost raw source_channel: %+v", row.Extra)
				}
			}
		})
	}
}

func TestChannelGroupRuntimeNormalization_QuietHoursIdentity(t *testing.T) {
	cases := []struct {
		name    string
		hub     *model.MessageHub
		channel WebhookChannel
		account string
		want    bool
	}{
		{name: "qq-sagex", hub: &model.MessageHub{GroupCode: "sagex", AccountID: "7"}, channel: ChannelQQ, account: "7", want: true},
		{name: "douyin-sagex", hub: &model.MessageHub{GroupCode: "sagex", AccountID: "7"}, channel: ChannelDouyin, account: "7", want: true},
		{name: "wechat-official", hub: &model.MessageHub{GroupCode: "wechat_official", AccountID: "7"}, channel: ChannelWechat, account: "7", want: true},
		{name: "weixin-official", hub: &model.MessageHub{GroupCode: "wechat_official", AccountID: "7"}, channel: WebhookChannel("weixin"), account: "7", want: true},
		{name: "mismatched-group", hub: &model.MessageHub{GroupCode: "wechat_official", AccountID: "7"}, channel: ChannelQQ, account: "7", want: false},
		{name: "mismatched-account", hub: &model.MessageHub{GroupCode: "sagex", AccountID: "8"}, channel: ChannelQQ, account: "7", want: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := quietHoursProbeSourceMatches(tc.hub, tc.channel, tc.account); got != tc.want {
				t.Fatalf("quietHoursProbeSourceMatches=%v, want %v", got, tc.want)
			}
		})
	}

	t.Run("delayed-record-source-channel", func(t *testing.T) {
		ctx := OutboundOriginToContext(context.Background(), OutboundOriginAI)
		qqTask := newDelayedOutboundRecord(ctx, ChannelQQ, "acc", nil, "reply", &model.MessageHub{GroupCode: "sagex", ConversationID: "c1"}, nil, model.DelayedKindSendRetry)
		if qqTask.GroupCode != "sagex" || delayedReplayChannel(qqTask) != ChannelQQ {
			t.Fatalf("qq delayed record group=%q replay=%q", qqTask.GroupCode, delayedReplayChannel(qqTask))
		}
		if sourceRaw, _ := qqTask.HubExtra["source_channel"].(string); sourceRaw != "qq" {
			t.Fatalf("qq delayed source_channel=%q", sourceRaw)
		}
		weixinTask := newDelayedOutboundRecord(ctx, WebhookChannel("weixin"), "acc", nil, "reply", &model.MessageHub{GroupCode: "wechat_official", ConversationID: "c2"}, nil, model.DelayedKindSendRetry)
		if weixinTask.GroupCode != "wechat_official" || delayedReplayChannel(weixinTask) != ChannelWechat {
			t.Fatalf("weixin delayed record group=%q replay=%q", weixinTask.GroupCode, delayedReplayChannel(weixinTask))
		}
		legacyRecord := &model.DelayedOutboundReply{GroupCode: "wechat_official", HubExtra: model.JSONMap{}}
		if got := delayedReplayChannel(legacyRecord); got != WebhookChannel("wechat_official") {
			t.Fatalf("legacy replay channel=%q", got)
		}
	})

	t.Run("existing-delayed-correlation-match", func(t *testing.T) {
		useLegacyBridgeFixture(t)
		for _, tc := range []struct {
			channel   WebhookChannel
			wantGroup string
		}{
			{channel: ChannelQQ, wantGroup: "sagex"},
			{channel: ChannelWechat, wantGroup: "wechat_official"},
			{channel: WebhookChannel("weixin"), wantGroup: "wechat_official"},
		} {
			t.Run(string(tc.channel), func(t *testing.T) {
				database := delayedReplayTestDB(t)
				service := newOutboundParityService(t, database)
				const tenantID uint = 71
				unique := time.Now().UnixNano()
				tag := strings.ReplaceAll(string(tc.channel), "/", "_")
				account := seedCanonicalOutboundAccount(t, database, tenantID, string(tc.channel), fmt.Sprintf("quiet-existing-%s-%d", tag, unique))
				conversationID := fmt.Sprintf("conv-quiet-%s-%d", tag, unique)
				correlationID := fmt.Sprintf("corr-quiet-%s-%d", tag, unique)
				eventID := fmt.Sprintf("evt-quiet-%s-%d", tag, unique)
				releaseReplyClaimForTest(t, eventID)
				ctx := outboundParityContext(t, tenantID, tc.channel, account)
				ctx = OutboundCorrelationToContext(ctx, correlationID)
				source := &model.MessageHub{
					TenantID: tenantID, GroupCode: tc.wantGroup, AccountID: account,
					ConversationID: conversationID, MsgID: "in-" + eventID, Direction: "inbound",
					Status: "received", MsgType: model.MsgTypeText, SenderID: "customer-" + eventID,
					Content: "question", SentAt: time.Now(),
					Extra: model.JSONMap{"account_namespace": AccountNamespaceChannel, "ingress_entry": "gateway"},
				}
				source.Extra["turn_id"] = tracing.BusinessTurnID(tenantID, tc.wantGroup, account, conversationID, source.MsgID)
				if err := database.WithContext(ctx).Create(source).Error; err != nil {
					t.Fatal(err)
				}
				existing := &model.DelayedOutboundReply{
					TenantID: tenantID, GroupCode: tc.wantGroup, AccountID: account,
					ConversationID: conversationID, CorrelationID: correlationID,
					SenderID: source.SenderID, Content: "same reply", Origin: string(OutboundOriginAI),
					IsGroup: false, Status: model.DelayedStatusPending, Kind: model.DelayedKindQuietHours,
					SendAt: time.Now().Add(time.Hour),
					HubExtra: model.JSONMap{
						"quiet_hours_hold": true, "source_message_id": source.MsgID,
						"turn_id": source.Extra["turn_id"], "account_namespace": AccountNamespaceChannel,
					},
				}
				if err := database.WithContext(ctx).Create(existing).Error; err != nil {
					t.Fatal(err)
				}
				if existing.GroupCode != tc.wantGroup {
					t.Fatalf("fixture delayed GroupCode=%q", existing.GroupCode)
				}
				sent, sendErr := service.sendOutbound(ctx, tc.channel, account, &ParsedPayload{EventID: eventID, Sender: source.SenderID}, "same reply", source, nil)
				errText := ""
				if sendErr != nil {
					errText = sendErr.Error()
				}
				if strings.Contains(errText, "同一逻辑回复已有延迟任务") || strings.Contains(errText, "延迟出站状态未确认") {
					t.Fatalf("canonical delayed correlation must not be rejected as mismatched: sent=%v err=%v", sent, sendErr)
				}
			})
		}
	})

	t.Run("ai-reply-recovery-canonical-persistence", func(t *testing.T) {
		database := testutil.NewTestDB(t, &model.AIReplyRecovery{})
		repo := repository.NewAIReplyRecoveryRepository(database)
		ingress := &InboxIngressService{replyRecovery: repo}
		service := &WebhookService{ingressSvc: ingress}
		ctx := tenant.WithTenantID(context.Background(), 71)
		service.scheduleAIReplyRecovery(ctx, ChannelQQ, "acc", &model.MessageHub{
			GroupCode: "sagex", AccountID: "acc", ConversationID: "conv", MsgID: "in",
		}, aiReplyRecoveryReasonSemaphore)
		var stored model.AIReplyRecovery
		if err := database.WithContext(ctx).Where("tenant_id = ? AND conversation_id = ?", 71, "conv").First(&stored).Error; err != nil {
			t.Fatalf("load recovery task: %v", err)
		}
		if stored.GroupCode != "sagex" {
			t.Fatalf("persisted recovery GroupCode=%q", stored.GroupCode)
		}
	})
}

func TestChannelGroupRuntimeNormalization_ChannelCapsAlias(t *testing.T) {
	if got := channelcaps.OutboundFormatOf("wechat_official"); got != channelcaps.OutboundFormatPlain {
		t.Fatalf("wechat_official OutboundFormat=%q", got)
	}
	if got := channelcaps.MaxTextLenOf("wechat_official"); got != channelcaps.MaxTextLenOf("wechat") || got == 0 {
		t.Fatalf("wechat_official MaxTextLen=%d", got)
	}
	if !channelcaps.Known("weixin") || channelcaps.Known("not_a_channel") {
		t.Fatal("canonical alias lookup must preserve unknown channels")
	}
	if _, err := RenderForChannel("wechat_official", model.MsgTypeText, "reply", nil); err != nil {
		t.Fatalf("render canonical wechat_official: %v", err)
	}
	if _, err := RenderForChannel("weixin", model.MsgTypeText, "reply", nil); err != nil {
		t.Fatalf("render legacy weixin: %v", err)
	}
}

func TestChannelGroupRuntimeNormalization_SupplyChainEventHubGroupMatches(t *testing.T) {
	now := time.Now()
	event := &model.MessageEvent{
		EventID: "evt-sc-group", GroupCode: "wechat", SenderID: "sender",
		SenderType: "customer", MsgType: "text", Content: "procurement",
		ConversationID: "conv-sc-group", Timestamp: now, OccurredAt: now,
	}
	hub := &model.MessageHub{
		ID: 9, TenantID: 4, GroupCode: "wechat_official", Direction: "inbound",
		AccountID: "acc", ConversationID: event.ConversationID, MsgID: event.EventID,
		Content: event.Content, Visibility: model.VisibilityPrivate,
	}
	accountIDs, _ := json.Marshal([]string{hub.AccountID})
	binding := &model.SupplyChainAccountBinding{
		TenantID: hub.TenantID, ChannelAccountID: hub.AccountID, AgentID: 3,
		AccountGroupID: "auto-tenant-4-agent-3", AccountGroupVersion: 1, Enabled: true, Version: 1,
	}
	authorization := &model.SupplyChainMatchScopeAuthorization{
		ID: "scope-sc-group", TenantID: hub.TenantID, AgentID: 3,
		GrantedToGroupID: binding.AccountGroupID, GroupVersion: binding.AccountGroupVersion,
		AccountIDsJSON: string(accountIDs), Version: 1, Status: model.SupplyChainStatusActive,
	}
	if !supplyChainIngressEligible(event, hub, true, false, binding, authorization, time.Now()) {
		t.Fatal("legacy raw event GroupCode must normalize to hub canonical group")
	}
}

func TestChannelGroupRuntimeNormalization_ReadersAcceptLegacyGroup(t *testing.T) {
	hub := model.MessageHub{
		TenantID: 7, GroupCode: "sagex", AccountID: "acc", ConversationID: "conv",
		Direction: "inbound", Content: "hello",
	}
	query := UnifiedMessageQuery{
		TenantID: 7, GroupCode: "douyin", AccountIDs: []string{"acc"}, ConversationID: "conv",
	}
	if !hubMatchesUnifiedQuery(hub, query) {
		t.Fatal("unified reader must match canonical hub group with raw query group")
	}
	if !compatibleUnifiedDuplicate(
		UnifiedMessage{ContextMessage: agentcontext.ContextMessage{Content: "hello", Direction: "inbound"}, GroupCode: "sagex", AccountID: "acc", ConversationID: "conv"},
		UnifiedMessage{ContextMessage: agentcontext.ContextMessage{Content: "hello", Direction: "inbound"}, GroupCode: "douyin", AccountID: "acc", ConversationID: "conv"},
	) {
		t.Fatal("unified duplicate compatibility must normalize group codes")
	}
	history := MessageHistoryQuery{
		TenantID: 7, GroupCode: "douyin", AccountIDs: []string{"acc"}, ConversationID: "conv",
	}
	if !hubMatchesMessageHistoryQuery(hub, history) {
		t.Fatal("message history reader must match canonical hub group with raw query group")
	}
}
