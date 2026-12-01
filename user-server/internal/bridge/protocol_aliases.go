package bridge

import gw "hivemtk-user/internal/channelgw"

// 协议版本（别名引用 channelgw 权威定义）。
const (
	ProtocolVersionV1      = gw.ProtocolVersionV1
	ProtocolVersionV2      = gw.ProtocolVersionV2
	CurrentProtocolVersion = gw.CurrentProtocolVersion
)

// HistoryItem 会话级 history 上报中的单轮消息（别名 channelgw.HistoryItem）。
type HistoryItem = gw.HistoryItem
