package service

import "testing"

// 用生产库真实头像值验证服务端判定：URL 取自 2026-12-07 真机采集 +
// channel_accounts.self_avatar 回填，与 message_hub 实际发送者头像同源。
func TestResolveInboundDirectionWithProductionAvatars(t *testing.T) {
	douyinSelf := "https://p3.douyinpic.com/img/aweme-avatar/tos-cn-i-0813c001_o03DS89H2Ae2M1AQAfNQAfI06CDXIVEfqmbUAE.jpeg"
	douyinCustomer := "https://p26.douyinpic.com/img/aweme-avatar/tos-cn-avt-0015_1f63eab5bb61351c2435a7a2285b74b8~c5_168x168.webp"
	xhsSelf := "https://sns-avatar-qc.xhscdn.com/avatar/1040g2jo3240i263cnu6g5qe64shcnc7uh9pchv8"
	xhsCustomer := "https://sns-avatar-qc.xhscdn.com/avatar/645b7f4a9262aeee795c99e7"

	t.Run("抖音：客户催问消息被判为 customer", func(t *testing.T) {
		got := ResolveInboundDirection(InboundDirectionEvidence{
			SenderAvatar: douyinCustomer,
			SelfAvatar:   douyinSelf,
			PeerAvatar:   douyinCustomer,
			SenderName:   "做点吃的也不是很难啊",
			IsGroup:      false,
		})
		if got.Direction != "customer" {
			t.Fatalf("方向 = %s (%s)，客户消息必须判为 customer", got.Direction, got.Evidence)
		}
	})

	t.Run("抖音：自己发的气泡被判为 self，即使带了对方对照", func(t *testing.T) {
		got := ResolveInboundDirection(InboundDirectionEvidence{
			SenderAvatar: douyinSelf,
			SelfAvatar:   douyinSelf,
			PeerAvatar:   douyinCustomer,
			IsGroup:      false,
		})
		if got.Direction != "self" {
			t.Fatalf("方向 = %s (%s)，自己消息必须判为 self", got.Direction, got.Evidence)
		}
	})

	t.Run("小红书：客户消息被判为 customer", func(t *testing.T) {
		got := ResolveInboundDirection(InboundDirectionEvidence{
			SenderAvatar: xhsCustomer,
			SelfAvatar:   xhsSelf,
			PeerAvatar:   xhsCustomer,
			SenderName:   "xapptool",
			IsGroup:      false,
		})
		if got.Direction != "customer" {
			t.Fatalf("方向 = %s (%s)，客户消息必须判为 customer", got.Direction, got.Evidence)
		}
	})

	t.Run("小红书：自己消息被判为 self", func(t *testing.T) {
		got := ResolveInboundDirection(InboundDirectionEvidence{
			SenderAvatar: xhsSelf,
			SelfAvatar:   xhsSelf,
			PeerAvatar:   xhsCustomer,
			IsGroup:      false,
		})
		if got.Direction != "self" {
			t.Fatalf("方向 = %s (%s)，自己消息必须判为 self", got.Direction, got.Evidence)
		}
	})

	t.Run("同一头像跨 CDN 与尺寸变体必须归一为同一身份", func(t *testing.T) {
		got := ResolveInboundDirection(InboundDirectionEvidence{
			SenderAvatar: "https://p26.douyinpic.com/img/aweme-avatar/tos-cn-i-0813c001_o03DS89H2Ae2M1AQAfNQAfI06CDXIVEfqmbUAE~c5_168x168.webp",
			SelfAvatar:   douyinSelf,
		})
		if got.Direction != "self" {
			t.Fatalf("方向 = %s，跨 CDN 的同一头像必须判为 self", got.Direction)
		}
	})

	t.Run("群聊里对方头像不参与判定，避免把群头像当成员", func(t *testing.T) {
		got := ResolveInboundDirection(InboundDirectionEvidence{
			SenderAvatar: douyinCustomer,
			SelfAvatar:   douyinSelf,
			PeerAvatar:   douyinCustomer,
			IsGroup:      true,
		})
		if got.Direction != "unknown" {
			t.Fatalf("方向 = %s，群聊不应据对方头像判 customer", got.Direction)
		}
	})
}
