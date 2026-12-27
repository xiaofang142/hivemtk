package service

import (
	"context"
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/repository"
)

func TestChannelBusReplyRoute_OnlyServerSelectsPrivateAIExit(t *testing.T) {
	for _, scenario := range []struct {
		name    string
		channel WebhookChannel
		origin  OutboundOrigin
		group   bool
		routed  bool
	}{
		{"douyin", ChannelDouyin, OutboundOriginAI, false, true},
		{"xiaohongshu", ChannelXiaohongshu, OutboundOriginAI, false, true},
		{"qq", ChannelQQ, OutboundOriginAI, false, true},
		{"other", "personal_wx", OutboundOriginAI, false, false},
		{"human", ChannelDouyin, OutboundOriginHuman, false, false},
		{"group", ChannelQQ, OutboundOriginAI, true, false},
		{"no-claim", ChannelQQ, OutboundOriginAI, false, false},
		{"wrong-batch", ChannelQQ, OutboundOriginAI, false, false},
		{"missing-name", ChannelDouyin, OutboundOriginAI, false, false},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			groupCode := normalizeServiceGroupCode(string(scenario.channel))
			source := &model.MessageHub{
				TenantID: 71, GroupCode: groupCode, AccountID: "1", MsgID: "source",
				ConversationID: "chat", SenderID: "customer", SenderName: "测试客户", Direction: "inbound",
				IsGroup: scenario.group, Extra: model.JSONMap{
					"account_namespace": "channel", "reply_message_batch_id": "batch", "delivery_route": "forged",
					"sagex": true, "ctx.sagex": true, "history_only": true,
				},
			}
			if scenario.name == "missing-name" {
				source.SenderName = "  "
			}
			ctx := context.Background()
			claim := &replyMessageBatchClaim{
				identity: repository.ReplyMessageBatchIdentity{
					CanonicalAccountID: 1, GroupCode: groupCode, Namespace: "channel", AccountID: "1", ConversationID: "chat",
				},
				batch: &model.ReplyMessageBatch{BatchID: "batch", TenantID: source.TenantID},
			}
			if scenario.name == "wrong-batch" {
				claim.batch.BatchID = "another-batch"
			}
			if scenario.name != "no-claim" {
				ctx = context.WithValue(ctx, replyMessageBatchClaimContextKey{}, claim)
			}
			row, err := newOutboundLifecycle(newLifecycleStoreStub()).Begin(ctx, outboundLifecycleRequest{
				Channel: scenario.channel, AccountID: "1", Source: source, Origin: scenario.origin, Content: "测试回复",
			})
			if err != nil {
				t.Fatal(err)
			}
			if source.Extra["sagex"] != true || source.Extra["ctx.sagex"] != true || row.Extra["history_only"] != true {
				t.Fatal("必须保留原始上报及历史消息保护")
			}
			if !scenario.routed {
				if _, exists := row.Extra["delivery_route"]; exists || row.Extra["sagex"] != true {
					t.Fatal("非目标消息不得继承入站指定的投递出口或改变来源保护")
				}
				return
			}
			if row.Extra["delivery_route"] != "channelbus" || row.Extra["sagex"] != nil || row.Extra["ctx.sagex"] != nil {
				t.Fatal("新私信的投递出口应由服务端指定，不能继承上报端身份")
			}
			if row.GroupCode != groupCode || row.Extra["source_channel"] != string(scenario.channel) {
				t.Fatalf("投递渠道与分组归属错误: group=%q source=%v", row.GroupCode, row.Extra["source_channel"])
			}
			if row.MsgID[:len(string(scenario.channel))+len("-out-")] != string(scenario.channel)+"-out-" {
				t.Fatalf("msg_id 应使用原始投递渠道: %q", row.MsgID)
			}
		})
	}
}
