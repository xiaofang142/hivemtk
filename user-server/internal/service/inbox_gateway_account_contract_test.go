package service_test

import (
	"testing"

	"hivemtk-user/internal/channelgw"
	"hivemtk-user/internal/pkg/channelgroup"
)

func TestInboxGatewayContract_AccountIDReachesMessageEvent(t *testing.T) {
	for _, channel := range []string{"qq", "personal_wx", "douyin"} {
		for _, transport := range []string{"http", "websocket"} {
			t.Run(channel+"/"+transport, func(t *testing.T) {
				message := &channelgw.IngestMessage{
					EventID: "gateway-account-contract", Channel: channel, AccountID: "42",
					ConversationID: "customer-thread", SenderID: "customer", SenderType: "customer",
					MsgType: "text", Content: "hello",
					Extra: map[string]any{"account_id": "forged-account", "account_namespace": "forged-namespace"},
				}
				event := message.ToEvent(transport)
				if event == nil || event.Extra["account_id"] != "42" || event.Extra["account_namespace"] != "channel" {
					t.Fatalf("gateway 必须保留已绑定账号并隔离线路 Extra 伪造: %+v", event)
				}
				if event.GroupCode != channelgroup.LegacyChannelGroupCode(channel) || event.Extra["transport"] != transport {
					t.Fatalf("gateway 渠道/传输不得改写: %+v", event)
				}
			})
		}
	}
}
