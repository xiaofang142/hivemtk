package service

import (
	"context"
	"strings"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/utils/logger"
)

// applyServerDirection 在入库前用服务端证据裁决自他，覆盖前端结论。
//
// 只对桥接族（dorothy：bridge 渠道）生效：这些渠道的消息来自浏览器扩展，
// 前端过往用 DOM 布局与 isMyMessage 推导方向，真机已证伪。官方 webhook 渠道
// （feishu/wecom 等）由平台签名下发 sender_type，属可信来源，不在此重判。
//
// 证据来源只读 event 上已落地的客观字段（发送者/对方/账号自身），不反查平台。
// 因此本函数是纯计算的：拿不到足够证据就返回 unknown，调用方保持 fail-closed。
func (s *InboxIngressService) applyServerDirection(ctx context.Context, event *model.MessageEvent) {
	if s == nil || event == nil {
		return
	}
	if !directionServerDecidedChannels[strings.ToLower(strings.TrimSpace(event.GroupCode))] {
		return
	}
	evidence := InboundDirectionEvidence{
		SenderName:   event.SenderName,
		SenderAvatar: event.SenderAvatar,
		PeerName:     event.PeerName,
		PeerAvatar:   event.PeerAvatar,
		IsGroup:      event.IsGroup,
	}
	if s.identitySource != nil {
		selfName, selfAvatar := s.identitySource(ctx, event)
		evidence.SelfName = selfName
		evidence.SelfAvatar = selfAvatar
	}
	decision := ResolveInboundDirection(evidence)
	if ApplyInboundDirection(event, decision) {
		logger.Ctx(ctx).Info().
			Str("channel", event.GroupCode).
			Str("event_id", event.EventID).
			Str("direction", decision.Direction).
			Str("evidence", decision.Evidence).
			Msg("[Inbox] 服务端裁决自他方向，覆盖前端结论")
		return
	}
	if event.Extra == nil {
		event.Extra = map[string]any{}
	}
	event.Extra["direction_decided_by"] = "server"
	event.Extra["direction_evidence"] = decision.Evidence
}

// directionServerDecidedChannels 是需要服务端裁决方向的桥接渠道。
//
// 这些渠道的前端上报方向来自 DOM 推导，实测不可靠（抖音 isMyMessage 对客户
// 消息也返回 true；小红书正文叶子取不到祖先方向类）。新增桥接渠道时在此登记，
// 未登记的渠道保持既有行为，避免影响已验证的官方链路。
var directionServerDecidedChannels = map[string]bool{
	"douyin":      true,
	"xiaohongshu": true,
}
