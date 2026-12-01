package service_test

import (
	"testing"

	"hivemtk-user/internal/channelgw"
)

// 外部测试包避免 service ↔ channelgw 的 import cycle；不修改 gateway 产品代码。
// SageX 与浏览器桥现在共用该转换契约，身份绑定仍由 gateway 的独立用例覆盖。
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
				if event.Channel != channel || event.Extra["transport"] != transport {
					t.Fatalf("gateway 渠道/传输不得改写: %+v", event)
				}
			})
		}
	}
}
