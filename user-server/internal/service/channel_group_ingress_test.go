package service

import (
	"context"
	"strconv"
	"strings"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/channelgroup"
	_db "hivemtk-user/internal/pkg/db"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
)

func TestWebhookGroupParsePayloadUsesGroupRegistryAndLegacyCompatibility(t *testing.T) {
	s := &WebhookService{}
	ctx := context.Background()

	custom := []byte(`{"event_id":"c1","channel_msg_id":"m1","conversation_id":"conv1","sender":{"id":"u1","name":"Alice"},"msg_type":"text","content":"hello"}`)
	for _, channel := range []WebhookChannel{ChannelCustom, WebhookChannel(channelgroup.CodeCustom)} {
		payload, err := s.ParsePayload(ctx, channel, custom)
		if err != nil || payload == nil || payload.EventID != "c1" || payload.Sender != "u1" || payload.Content != "hello" {
			t.Fatalf("ParsePayload(%s) payload=%+v err=%v", channel, payload, err)
		}
	}

	sagex := []byte(`{"event_id":"s1","event_type":"message","content":"from bridge","sender":"u2","chat_id":"c2"}`)
	payload, err := s.ParsePayload(ctx, WebhookChannel(channelgroup.CodeSageX), sagex)
	if err != nil || payload == nil || payload.EventID != "s1" || payload.Content != "from bridge" || payload.ChatID != "c2" {
		t.Fatalf("sagex group parse payload=%+v err=%v", payload, err)
	}

	legacy := []byte(`{"event_id":"d1","event_type":"message","content":"from legacy","sender":"u3","chat_id":"c3"}`)
	payload, err = s.ParsePayload(ctx, ChannelDouyin, legacy)
	if err != nil || payload == nil || payload.EventID != "d1" || payload.Content != "from legacy" {
		t.Fatalf("legacy brand parse payload=%+v err=%v", payload, err)
	}

	slackBody := []byte(`{"type":"event_callback","team_id":"T1","event_id":"Ev1","event":{"type":"message","user":"U1","text":"slack hi","channel":"C1","ts":"1700000000.000100","channel_type":"im"}}`)
	for _, channel := range []WebhookChannel{ChannelSlack, WebhookChannel(channelgroup.CodeSlack)} {
		payload, err = s.ParsePayload(ctx, channel, slackBody)
		if err != nil || payload == nil || payload.Content != "slack hi" || payload.Sender != "U1" {
			t.Fatalf("slack ParsePayload(%s) payload=%+v err=%v", channel, payload, err)
		}
	}

	botPayload, err := s.ParsePayload(ctx, WebhookChannel(channelgroup.CodeWeComBot), []byte(`{"encrypt":"cipher"}`))
	if err != nil || botPayload == nil || botPayload.Extra == nil || len(botPayload.Extra) != 0 {
		t.Fatalf("wecombot group parse payload=%+v err=%v", botPayload, err)
	}
}

func TestWebhookGroupEnvelopeAndVerifierSelection(t *testing.T) {
	xmlBody := []byte(`<xml><FromUserName><![CDATA[u1]]></FromUserName><MsgType><![CDATA[text]]></MsgType><Content><![CDATA[hi]]></Content><MsgId>m1</MsgId></xml>`)
	for _, channel := range []WebhookChannel{ChannelWeCom, WebhookChannel(channelgroup.CodeWeCom), ChannelWeComCS, WebhookChannel(channelgroup.CodeWeComCS)} {
		if _, err := webhookEnvelopeMap(channel, xmlBody); err != nil {
			t.Fatalf("webhookEnvelopeMap(%s) rejected XML: %v", channel, err)
		}
	}
	if _, err := webhookEnvelopeMap(ChannelFeishu, xmlBody); err == nil {
		t.Fatal("feishu must continue to reject XML envelope")
	}
	for _, channel := range []WebhookChannel{ChannelWeCom, ChannelWeComCS, WebhookChannel(channelgroup.CodeWeCom), WebhookChannel(channelgroup.CodeWeComCS)} {
		if _, ok := webhookGroupIngressVerifiers[normalizeServiceGroupCode(string(channel))]; !ok {
			t.Fatalf("missing verifier for %s", channel)
		}
	}
	svc := &WebhookService{}
	for _, channel := range []WebhookChannel{ChannelWhatsapp, WebhookChannel(channelgroup.CodeWhatsApp)} {
		err := svc.validateInboundAccountBinding(context.Background(), channel, "1", []byte(`{}`))
		if err == nil || !strings.Contains(err.Error(), "whatsapp account repository unavailable") {
			t.Fatalf("validateInboundAccountBinding(%s) err=%v", channel, err)
		}
	}
	if _, ok := webhookGroupPayloadParsers[normalizeServiceGroupCode(string(ChannelWeCom))]; !ok {
		t.Fatal("wecom group parser not registered")
	}
}

func TestWebhookGroupReceiveDispatchVerifierWithGroupCode(t *testing.T) {
	t.Setenv("ALLOW_INSECURE_WEBHOOK", "true")
	newD03DispatchDB(t)
	svc := NewWebhookService()
	t.Cleanup(func() { svc.Stop(context.Background()) })
	for _, channel := range []WebhookChannel{ChannelWeCom, WebhookChannel(channelgroup.CodeWeCom)} {
		result, err := svc.Receive(context.Background(), &ReceiveRequest{
			Channel: channel, AccountID: "1", Body: []byte(`{"event_id":"group-verify"}`),
		})
		if err != nil {
			t.Fatalf("Receive(%s) err=%v", channel, err)
		}
		if !result.VerifyFail || result.Reason != "invalid wecom callback" {
			t.Fatalf("Receive(%s) result=%+v", channel, result)
		}
	}
}

func TestWebhookGroupCapabilitiesDrivePoliciesAndLegacyAliases(t *testing.T) {
	cases := []struct {
		channel    string
		capability string
		want       bool
	}{
		{string(ChannelFeishu), groupCapabilityPublishCustomerOnly, true},
		{string(ChannelDouyin), groupCapabilityPublishCustomerOnly, true},
		{channelgroup.CodeSageX, groupCapabilityPublishCustomerOnly, true},
		{string(ChannelTelegram), groupCapabilityPublishCustomerOnly, false},
		{string(ChannelQQ), groupCapabilityOwnsInboundAITrigger, false},
		{string(ChannelWeCom), groupCapabilityOwnsInboundAITrigger, true},
		{string(ChannelDouyin), groupCapabilityOwnsInboundAITrigger, false},
		{model.ChannelWeComListener, groupCapabilityMemberSessionLock, false},
		{channelgroup.CodeWeCom, groupCapabilityMemberSessionLock, true},
		{string(ChannelDouyin), groupCapabilityMemberSessionLock, false},
		{string(ChannelWeComCS), groupCapabilityAutoReplyTextOnly, true},
		{channelgroup.CodeWeComCS, groupCapabilityAutoReplyTextOnly, true},
		{string(ChannelWeCom), groupCapabilityAutoReplyTextOnly, false},
		{channelgroup.CodeSageX, groupCapabilityGatewayGroupMention, true},
		{channelgroup.CodeCustom, groupCapabilityGatewayGroupMention, false},
	}
	for _, tc := range cases {
		if got := channelHasGroupCapability(tc.channel, tc.capability); got != tc.want {
			t.Fatalf("channelHasGroupCapability(%s,%s)=%v want %v", tc.channel, tc.capability, got, tc.want)
		}
	}
	policy := newChannelAutoReplyPolicy("", "")
	if decision := policy.Decide(&model.MessageEvent{GroupCode: channelgroup.CodeWeComCS, MsgType: model.MsgTypeImage}); decision.Allowed || decision.Reason != "non_text_message" {
		t.Fatalf("wecomcs group non-text decision=%+v", decision)
	}
	if decision := policy.Decide(&model.MessageEvent{GroupCode: string(ChannelDouyin), MsgType: model.MsgTypeImage}); !decision.Allowed {
		t.Fatalf("sagex image decision=%+v", decision)
	}
	if !gatewayGroupRequiresMention(string(ChannelDouyin)) || !gatewayGroupRequiresMention(channelgroup.CodeSageX) || gatewayGroupRequiresMention(channelgroup.CodeCustom) {
		t.Fatal("gateway group mention capability drifted")
	}
}

func TestWebhookGroupAccountConfigDrivesCapabilityResolution(t *testing.T) {
	database := testutil.NewTestDB(t, &model.ChannelGroup{}, &model.ChannelAccount{})
	_db.SetTestDB(database)
	t.Cleanup(func() { _db.SetTestDB(nil) })
	ctx := tenant.WithTenantID(customEditionTestCtx(), 7)
	account := model.ChannelAccount{
		TenantID: 7, GroupCode: channelgroup.CodeSageX, Name: "group account",
		IdentifyCode: "cid_group_capability", Status: 1, DataScope: "{}", OwnerUserIDs: model.JSONStrings{},
	}
	if err := database.WithContext(ctx).Create(&account).Error; err != nil {
		t.Fatalf("seed group account: %v", err)
	}
	svc := &WebhookService{}
	accountRef := strconv.FormatUint(uint64(account.ID), 10)
	if got := svc.webhookGroupCode(ctx, WebhookChannel(channelgroup.CodeCustom), accountRef); got != channelgroup.CodeSageX {
		t.Fatalf("account group code=%q want sagex", got)
	}
	if !svc.webhookCapability(ctx, WebhookChannel(channelgroup.CodeCustom), accountRef, groupCapabilityPublishCustomerOnly) {
		t.Fatal("account group sagex must grant publish_customer_message_only")
	}
	if svc.webhookCapability(ctx, WebhookChannel(channelgroup.CodeSageX), accountRef, groupCapabilityOwnsInboundAITrigger) {
		t.Fatal("account group sagex must not own inbound AI trigger")
	}
	if got := svc.webhookGroupCode(ctx, WebhookChannel("unknown_channel"), "999999"); got != "" {
		t.Fatalf("unknown channel group code=%q want empty", got)
	}
}

func TestUnresolvedWebhookAccountDeniesGroupCapability(t *testing.T) {
	svc := NewWebhookService()
	t.Cleanup(func() { svc.Stop(context.Background()) })
	ctx := customEditionTestCtx()
	for _, capability := range []string{groupCapabilityAIAgentSwitch, groupCapabilityAIAccountGate, groupCapabilityGatewayGroupMention} {
		if svc.webhookCapability(ctx, ChannelTelegram, "999999", capability) {
			t.Fatalf("unresolved telegram account must not be granted %s", capability)
		}
	}
	if got := svc.webhookGroupCode(ctx, ChannelTelegram, "999999"); got != channelgroup.CodeTelegram {
		t.Fatalf("known telegram channel group code=%q want telegram", got)
	}
	svc.SetSalesEngine(ctx, &SalesEngine{})
	t.Cleanup(func() { svc.Stop(context.Background()) })
	if svc.shouldTriggerAI(ctx, WebhookChannel("line_channel_unknown"), "1") {
		t.Fatal("unknown channel without canonical group must not trigger AI")
	}
}

func TestNotificationGroupProfilesMapLegacyAliasesAndIdentity(t *testing.T) {
	user := &model.SystemUser{ID: 9, NotifyIdentities: model.JSONMap{"wecom": "zhangsan", "feishu": "ou_1", "telegram": "-1001"}}
	for _, tc := range []struct {
		raw      string
		canon    string
		identity string
	}{
		{"telegram", channelgroup.CodeTelegram, "-1001"},
		{"feishu", channelgroup.CodeFeishu, "ou_1"},
		{"wecom", channelgroup.CodeWeCom, "zhangsan"},
		{"", model.LeadNotifyChannelInApp, "9"},
		{"tg", "tg", ""},
	} {
		got := normalizeLeadNotifyChannel(tc.raw)
		if got != tc.canon {
			t.Fatalf("normalizeLeadNotifyChannel(%q)=%q want %q", tc.raw, got, tc.canon)
		}
		if identity := leadNotifyUserIdentity(user, got); identity != tc.identity {
			t.Fatalf("leadNotifyUserIdentity(%q)=%q want %q", got, identity, tc.identity)
		}
	}
	pref := &model.EmployeeNotifyPreference{SenderBindings: model.JSONUintMap{"wecom": 11, "feishu": 22, "telegram": 33}}
	if leadNotifySenderID(pref, channelgroup.CodeWeCom) != 11 || leadNotifySenderID(pref, channelgroup.CodeFeishu) != 22 || leadNotifySenderID(pref, channelgroup.CodeTelegram) != 33 {
		t.Fatalf("sender bindings not resolved: %+v", pref)
	}
	if employeeNotifySenderIDForChannel(pref, channelgroup.CodeTelegram) != 33 {
		t.Fatal("employee notify sender lookup must use group profile")
	}
	if len(employeeNotifyChannelOrder) != 4 || employeeNotifyChannelOrder[0] != model.LeadNotifyChannelInApp || !isExternalLeadNotifyChannel(employeeNotifyChannelOrder[1]) {
		t.Fatalf("employee channel order=%v", employeeNotifyChannelOrder)
	}
	if leadNotifyChannelLabel(channelgroup.CodeFeishu) != channelgroup.GroupName(channelgroup.CodeFeishu) || leadNotifyChannelLabel("unknown") != "未知" {
		t.Fatal("notify channel labels must use channel group configuration")
	}
	if !isSupportedLeadNotifyChannel(channelgroup.CodeWeCom) || isSupportedLeadNotifyChannel("wecomcs") {
		t.Fatal("notify channel support must follow external group profiles")
	}
}

func TestRecoveryEventUsesMemberSessionCapability(t *testing.T) {
	last := &model.MessageHub{
		TenantID: 1, GroupCode: model.ChannelWeComListener, AccountID: "7", SenderID: "u1",
		MsgID: "m1", ConversationID: "c1", Direction: "inbound", SentAt: time.Now(),
	}
	legacyEvent := aiReplyRecoveryEvent(last)
	last.GroupCode = channelgroup.CodeSageX
	canonicalEvent := aiReplyRecoveryEvent(last)
	if legacyEvent.SessionID != canonicalEvent.SessionID {
		t.Fatalf("legacy and group paths must agree: legacy=%q canonical=%q", legacyEvent.SessionID, canonicalEvent.SessionID)
	}
	if canonicalEvent.SessionID != "" {
		t.Fatalf("sagex recovery event must not set member session by default: %q", canonicalEvent.SessionID)
	}
}
