package channelgw

import (
	"strings"
	"sync/atomic"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/channelbus"
	"hivemtk-user/internal/pkg/channelgroup"
)

// 协议版本：
//   - v1: 初始版本（无 v 字段，默认按 v1 处理）
//   - v2: 加 protocol_version 字段、frame 增加 v 字段；保留 v1 向后兼容
//   - 后续破坏性变更必须 bump v+1，并写清迁移路径
const (
	ProtocolVersionV1      = channelbus.ProtocolVersionV1
	ProtocolVersionV2      = channelbus.ProtocolVersionV2
	CurrentProtocolVersion = channelbus.CurrentProtocolVersion
)

// 帧类型常量（渠道客户端 <-> 服务器 双向，HTTP 与 WS 传输共用同一套语义）。
const (
	FrameRegister       = "register"
	FrameRegisterReject = "register_rejected"
	FrameInbound        = "inbound_message"
	FrameHistory        = "history"
	FramePong           = "pong"
	FrameAck            = "ack"
	FramePing           = "ping"
	FrameOutboundReply  = "outbound_reply"
	FrameConfigPush     = "config_push"
)

// 传输类型标识（渠道注册表声明每渠道支持的传输）。
type Transport string

const (
	TransportHTTP      Transport = channelbus.TransportHTTP
	TransportWebSocket Transport = "websocket"
)

// HistoryItem 会话级 history 中的单轮消息（一个会话 = 一条消息，内含多轮历史）。
type HistoryItem struct {
	EventID      string         `json:"event_id,omitempty"`
	SenderType   string         `json:"sender_type,omitempty"`
	SenderID     string         `json:"sender_id,omitempty"`
	SenderName   string         `json:"sender_name,omitempty"`
	SenderAvatar string         `json:"sender_avatar,omitempty"`
	ReceiverID   string         `json:"receiver_id,omitempty"`
	MsgType      string         `json:"msg_type"`
	Content      string         `json:"content"`
	MediaURL     string         `json:"media_url,omitempty"`
	Timestamp    int64          `json:"timestamp"`
	Direction    string         `json:"direction,omitempty"`
	IsGroup      bool           `json:"is_group,omitempty"`
	GroupID      string         `json:"group_id,omitempty"`
	GroupName    string         `json:"group_name,omitempty"`
	Extra        map[string]any `json:"extra,omitempty"`
}

// IngestMessage 渠道 -> 服务器 上行统一消息（唯一线路协议）。
//
// 合并了历史三套结构（bridge.UnifiedMessage / bridge.HTTPIngestMessage /
// channelbot core.InboundMessage 的服务端侧对应物），字段名与 JSON tag
// 与既有前端（hivemtk-bridge types.js）严格兼容。
//
// 语义说明：
//   - inbound_message 与 history 两种上行帧复用本结构（通过 Frame.Type 区分语义）
//   - Direction / SenderType 仅在 history 场景使用（实时入站由服务端固定为 inbound）
//   - SenderType 是**前端上报的事实**，不是权威结论：抖音/小红书的方向由前端 DOM 推导，
//     真机实测不可靠（抖音 isMyMessage 对客户消息也返回 true）。服务端在入库环节用
//     ResolveInboundDirection（service/inbound_direction.go）按头像/名称证据重新裁决，
//     以服务端结论为准。前端不应在此字段上做业务假设。
//   - History 非空时为「会话级」帧：一个会话 = 一条消息，History 内含全部多轮
//   - ContentHash 前端按与服务端 ContentHashMsgID 同源算法生成（mh: 前缀 FNV-1a），
//     用作回环去重钩子2 的兜底依据
type IngestMessage struct {
	EventID         string         `json:"event_id,omitempty"`
	Channel         string         `json:"channel,omitempty"`
	AccountID       string         `json:"account_id,omitempty"`
	AgentID         uint           `json:"agent_id,omitempty"`
	AccountName     string         `json:"account_name,omitempty"`
	ConversationID  string         `json:"conversation_id"`
	BusLLMSessionID string         `json:"llm_session_id,omitempty"`
	SenderID        string         `json:"sender_id"`
	SenderName      string         `json:"sender_name,omitempty"`
	SenderAvatar    string         `json:"sender_avatar,omitempty"`
	ReceiverID      string         `json:"receiver_id,omitempty"`
	SenderType      string         `json:"sender_type,omitempty"`
	MsgType         string         `json:"msg_type"`
	Content         string         `json:"content"`
	MediaURL        string         `json:"media_url,omitempty"`
	Timestamp       int64          `json:"timestamp"`
	ClientSource    string         `json:"client_source,omitempty"`
	SourcePackage   string         `json:"source_package,omitempty"`
	OccurredAt      int64          `json:"occurred_at,omitempty"`
	ClientSeq       int64          `json:"client_seq,omitempty"`
	ConversationKey string         `json:"conversation_key,omitempty"`
	ReplyToEventID  string         `json:"reply_to_event_id,omitempty"`
	Direction       string         `json:"direction,omitempty"`
	IsGroup         bool           `json:"is_group,omitempty"`
	GroupID         string         `json:"group_id,omitempty"`
	GroupName       string         `json:"group_name,omitempty"`
	History         []*HistoryItem `json:"history,omitempty"`
	Extra           map[string]any `json:"extra,omitempty"`
	ContentHash     string         `json:"content_hash,omitempty"`
}

// IngestCtxKeys 电商上下文键约定（借鉴 ChatGPT-On-CS CTX_* 模型，2026-11 穷尽调研）。
//
// 驱动/扩展在能拿到平台上下文（商品卡、订单面板、会员标签）时，把这些键放进
// IngestMessage.Extra（前缀 `ctx.`），服务端随 message_hub.extra 落库、AI 侧按需读取；
// 拿不到不编造——缺键就是缺上下文，不得用占位值污染。
// 参考源：docs/research/CHATGPT-ON-CS-IMPLEMENTATION-DETAILS-2026-11.md §4.1/§7
// （对方经 CTX_* Map 注入 LLM variables 与 goods_append system 消息）。
const (
	IngestCtxGoods          = "ctx.goods"            // 当前咨询商品名
	IngestCtxGoodsID        = "ctx.goods_id"         // 商品 ID
	IngestCtxGoodsSpec      = "ctx.goods_spec"       // 商品规格
	IngestCtxOrderID        = "ctx.order_id"         // 订单号
	IngestCtxOrderStatus    = "ctx.order_status"     // 订单状态（待支付/备货中/已发货/售后中/已完成/已关闭…）
	IngestCtxOrderAmount    = "ctx.order_amount"     // 订单金额
	IngestCtxLogistics      = "ctx.logistics_status" // 物流状态
	IngestCtxMemberTag      = "ctx.member_tag"       // 会员标签
	IngestCtxFanTag         = "ctx.fan_tag"          // 粉丝标签
	IngestCtxNewCustomerTag = "ctx.new_customer_tag" // 新客标签
	IngestCtxSenderName     = "ctx.sender_name"      // 发送者昵称（与顶层 sender_name 同源冗余）

	// CH-37b 身份/会话扩展键：店铺归属、地域、接单/指派状态。
	IngestCtxAssignedStatus = "ctx.assigned_status" // 接单/指派状态（会话被人工接手或分配跟进的状态标记）
	IngestCtxShopID         = "ctx.shop_id"         // 店铺 ID（多店商家区分上下文归属）
	IngestCtxRegion         = "ctx.region"          // 地域/区域（买家或门店所属区域）
)

// —— 线路侧 Extra 透传白名单（CH-37b：ctx.* 通路修复 + 身份扩展键）——
//
// 下游 inbox_ingress_persist 把 event.Extra 全量落 message_hub.extra，而 account_id
// 等固定键被服务端用来判定账号归属；因此线路侧 IngestMessage.Extra 绝不能整包透传：
//
//   - 固定键（ingestExtraServerKeys）由转换层按消息字段权威写入，线路值一律丢弃；
//   - 仅 `ctx.` 前缀键与显式白名单键（IngestExtraAllowKeys）放行透传；
//   - 其余键丢弃并计数（IngestExtraDroppedKeys）——宁可缺键，不得污染固定键命名空间。
//
// 扩展端生产者（驱动/适配器负责写入这些键）属 CH-16 刀；本刀只修服务端通路与词表。
const IngestExtraAllowPrefix = "ctx."

// IngestExtraAllowKeys ctx. 前缀之外的显式透传白名单。
// M-6（2026-11-11）登记两个键：扩展端 parseMessageItem 命中「关注关系」系统文案
// （互相关注/你还不是对方好友/followed you 等）或 bilibili「未关注人消息」tab 归属时，
// 给消息 extra 打 new_user_unfollowed=true + new_user_signal=<来源>。服务端据此登记
// 新用户（非关注好友）首触事件并按策略触发自动回关（bridge/follow_user_enabled，默认关）。
// 键名与扩展端 hivemtk-bridge/src/core/follow-signal.js 逐字一致，改动两端同步；
// 登记新键必须同步补 protocol_extra_test.go 用例。
var IngestExtraAllowKeys = map[string]struct{}{
	"new_user_unfollowed": {},
	"new_user_signal":     {},
	"direction_observed":  {},
	"direction_source":    {},
}

// ingestExtraServerKeys 服务端固定键：转换层权威写入，线路侧 Extra 不得覆盖。
// 与 ToEvent/HistoryToEvent 的写入键位逐一对应（account_id/bridge/sender_type/transport/
// content_hash/is_group/group_id/group_name，另 ToEventFull 追加 history）。
var ingestExtraServerKeys = map[string]struct{}{
	"account_id":        {},
	"bridge":            {},
	"sender_type":       {},
	"transport":         {},
	"content_hash":      {},
	"is_group":          {},
	"group_id":          {},
	"group_name":        {},
	"history":           {},
	"llm_session_id":    {},
	"ingress_entry":     {},
	"account_namespace": {},
	"tenant_id":         {},
}

// IngestExtraDroppedKeys 因未通过白名单（或试图覆盖固定键）而被丢弃的线路侧 Extra 键
// 累计计数。进程级原子计数，供后续 metrics 接线；protocol_extra_test.go 据此断言丢弃行为。
var IngestExtraDroppedKeys atomic.Int64

// allowIngestExtraKey 判断线路侧 Extra 键是否允许透传进 event.Extra。
func allowIngestExtraKey(key string) bool {
	if _, ok := ingestExtraServerKeys[key]; ok {
		return false // 固定键：服务端权威写入，线路值不得覆盖
	}
	if strings.HasPrefix(key, IngestExtraAllowPrefix) {
		return true
	}
	_, ok := IngestExtraAllowKeys[key]
	return ok
}

// applyIngestExtra 把线路侧 IngestMessage.Extra 按白名单规则合并进 event.Extra。
// ToEvent/ToEventFull（经 ToEvent）/HistoryToEvent 三处转换共用本 helper，不得复制逻辑；
// extra 为空（含 nil）是无害 no-op。已存在的服务端值一律不被线路值覆盖（双保险）。
func applyIngestExtra(ev *model.MessageEvent, extra map[string]any) {
	if ev == nil || len(extra) == 0 {
		return
	}
	for k, v := range extra {
		if !allowIngestExtraKey(k) {
			IngestExtraDroppedKeys.Add(1)
			continue
		}
		if _, exists := ev.Extra[k]; exists {
			IngestExtraDroppedKeys.Add(1)
			continue
		}
		ev.Extra[k] = v
	}
}

// IngestRequest HTTP 上报请求体（与扩展端 http-ingest.js 严格对齐）。
//
// ExpectReply / TimeoutMs 目前**服务端不消费**：ingest 恒立即返回，回复由扩展经
// SSE 推送或 `/api/bridge/outbox` 轮询取回。扩展仍会带 timeout_ms（uplink.js），
// 它只是一个被忽略的字段 —— 别把它当成"这次请求会阻塞到回复或超时"。
type IngestRequest struct {
	V              int              `json:"v,omitempty"`
	Channel        string           `json:"channel"`
	AccountID      string           `json:"account_id"`
	ConversationID string           `json:"conversation_id,omitempty"`
	Messages       []*IngestMessage `json:"messages"`
	ExpectReply    bool             `json:"expect_reply,omitempty"`
	TimeoutMs      int              `json:"timeout_ms,omitempty"`
	AccountName    string           `json:"account_name,omitempty"`
	AgentID        uint             `json:"agent_id,omitempty"`
	InternalOnly   bool             `json:"internal_only,omitempty"`
}

// IngestResult 单条消息处理结果（HTTP 响应与 WS ack 帧共用）。
//
// 注意：Duplicate / AIHandled 不要加 omitempty —— 结果对象里的布尔标志位必须
// 「始终显式出现」，否则客户端无法安全读取 result.duplicate（被省略后变成
// undefined/null，只能退化为 `=== true` 判断，易踩坑）。accepted 已显式无
// omitempty，此处与之保持一致。
type IngestResult struct {
	EventID   string `json:"event_id"`
	Accepted  bool   `json:"accepted"`
	Duplicate bool   `json:"duplicate"`
	AIHandled bool   `json:"ai_handled"`
	Reason    string `json:"reason,omitempty"`
}

// IngestAck 统一网关 ACK 条目（与 sagex/wechat-listener 与 qq-listener 的
// AckValidator、浏览器扩展的 hivemtk.channel.v1 契约对齐）。status 取值：
// accepted / duplicate / retry / rejected。
type IngestAck struct {
	EventID string `json:"event_id"`
	Status  string `json:"status"`
	Code    string `json:"code,omitempty"`
}

type IngestResponse struct {
	OK       bool            `json:"ok"`
	Ingested []*IngestResult `json:"ingested"`
	// 以下两字段为 additve 兼容：桌面桥接扩展仍读 ingested；
	// SageX Android 客户端只认 schema_version + acks，缺一即判 ACK_INVALID 暂停上报。
	SchemaVersion string       `json:"schema_version,omitempty"`
	Acks          []*IngestAck `json:"acks,omitempty"`
	// SessionID 是总线会话键（SessionIDForInbound 的映射结果），供客户端缓存；
	// 不是 AI checkpoint 线程 ID，详见 SessionIDForInbound 注释（G-05）。7 天 TTL
	// 由 chat_history_redis 承载，客户端过期后重新上报即可重建。
	SessionID  string `json:"session_id,omitempty"`
	Reason     string `json:"reason,omitempty"`
	ServerTime int64  `json:"server_time"`
}

// OutboundReply 服务器 -> 渠道 下行统一回复（WS outbound_reply 帧载荷）。
//
// Truncated：服务端截断 content 到 4KB 后置 true，客户端可据此提示「消息被截断」。
type OutboundReply struct {
	Channel        string `json:"channel"`
	AccountID      string `json:"account_id"`
	ConversationID string `json:"conversation_id"`
	Content        string `json:"content"`
	MsgType        string `json:"msg_type"`
	MediaURL       string `json:"media_url,omitempty"`
	ReplyToEventID string `json:"reply_to_event_id,omitempty"`
	Truncated      bool   `json:"truncated,omitempty"`

	// CH-37b 刀2：认领租约透出（claim 时服务端写下的乐观并发锚点，均为 message_hub 既有列）。
	// 客户端回 ack 时原样带回（fence 入参按 msg_id → claimed_at），服务端据此做栅栏校验：
	// 仅当行仍 inflight 且 claimed_at 与认领所见一致才翻转。缺省省略（旧客户端不认识
	// 这些键也安全：JSON 反序列化忽略未知字段）。
	ClaimedAt    *time.Time `json:"claimed_at,omitempty"`
	PushAttempts int        `json:"push_attempts,omitempty"`
}

type OutboxMessage struct {
	MsgID          string         `json:"msg_id"`
	ConversationID string         `json:"conversation_id"`
	MsgType        string         `json:"msg_type"`
	Content        string         `json:"content"`
	MediaURL       string         `json:"media_url"`
	SenderID       string         `json:"sender_id"`
	ReceiverID     string         `json:"receiver_id"`
	IsAIReply      bool           `json:"is_ai_reply"`
	CreatedAt      time.Time      `json:"created_at"`
	Extra          map[string]any `json:"extra,omitempty"`
}

// Frame 通用帧（WS 传输线路格式；HTTP 传输使用 IngestRequest/Response）。
//
// 字段说明：
//   - V: 协议版本；缺省按 v1 处理，老客户端无需升级即可兼容
//   - Message: 单条上行消息（inbound_message / history / register 帧）
//   - Messages: 批量上行消息（inbound_message 帧可选，与 Message 合并处理）
//   - Reply: 下行回复（outbound_reply 帧载荷），MsgID 为下发队列关联键（ack 回写用）
//   - MsgIDs/Status: ack 帧（客户端确认下发结果；Status 空=delivered（legacy），
//     "failed"=发送失败终态，未知值按协议错误打点拒翻转——CH-37b 刀2 起 WS 消费）
//   - Results: ack 帧（服务端回执上行处理结果）
type Frame struct {
	V         int              `json:"v,omitempty"`
	Type      string           `json:"type"`
	Channel   string           `json:"channel,omitempty"`
	AccountID string           `json:"account_id,omitempty"`
	Seq       int64            `json:"seq,omitempty"`
	EventID   string           `json:"event_id,omitempty"`
	TraceID   string           `json:"trace_id,omitempty"`
	MsgID     string           `json:"msg_id,omitempty"`
	Message   *IngestMessage   `json:"message,omitempty"`
	Messages  []*IngestMessage `json:"messages,omitempty"`
	Reply     *OutboundReply   `json:"reply,omitempty"`
	MsgIDs    []string         `json:"msg_ids,omitempty"`
	Status    string           `json:"status,omitempty"`
	Results   []*IngestResult  `json:"results,omitempty"`
	Reason    string           `json:"reason,omitempty"`
}

// ack 帧 Status 字段的合法取值（CH-37b 刀2 起 WS 开始消费；刀4 R2/R6 起三值）：
//   - 空 / "delivered"：确认送达（legacy 仅-delivered 帧继续可用，行为不变）
//   - "failed"：确认发送失败，走详细 ack 的 failed 终态路径（停止重推）
//   - "unknown"：「已提交但结果不明」真终态（刀2 时拒翻转，刀4 起真翻转入 unknown 态，
//     永不自动重发，对账走 /api/inbox/outbound-unknown/reconcile 显式迁移）
//   - 其余值：协议错误——拒翻转 + Warn + FrameAckUnknownStatusCount 打点。
//
// 值复用 model.BridgeAckStatusDelivered / model.BridgeAckStatusFailed /
// model.BridgeAckStatusUnknown（model.IsBridgeAckTerminalStatus 判定），不再另立词表。

// FrameAckUnknownStatusCount ack 帧 Status 为未知值（既非 delivered/failed/unknown 也
// 非空）的累计计数。进程级原子计数（与 IngestExtraDroppedKeys 同款），同时暴露在
// metrics.GetBridge().FrameAckUnknownStatus（刀5 接线）。
var FrameAckUnknownStatusCount atomic.Int64

// MessageEventID 透传帧内单条上行消息的 EventID（便于日志/去重）。
func (f *Frame) MessageEventID() string {
	if f == nil || f.Message == nil {
		return ""
	}
	return f.Message.EventID
}

// ProtocolVersion 透传 Frame.V（缺省按 v1 处理，向后兼容）。
func (f *Frame) ProtocolVersion() int {
	if f == nil || f.V == 0 {
		return ProtocolVersionV1
	}
	return f.V
}

// bridgeSessionKey 组装桥接会话键 channel:account_id:conversation_id。
//
// 群聊始终以 group_id 为根，conversation/thread 只是群内子维度，不能拆散群上下文。
// 私聊优先 conversation_id，缺失时只允许稳定 sender_id 分桶；sender_name 可重复/可改，
// 绝不能作为身份。缺稳定身份时返回空键，由上层 fail-closed，避免跨用户共享上下文与锁。
func bridgeSessionKey(channel, accountID, conversationID, groupID, senderID, _ string, isGroup bool) string {
	var conv string
	if isGroup {
		conv = groupID
	} else {
		conv = firstNonEmpty(conversationID, senderID)
	}
	if conv == "" {
		return ""
	}
	return channel + ":" + accountID + ":" + conv
}

// SessionIDForInbound 返回总线在 IngestResponse.session_id 中告知客户端的会话键（G-05）。
//
// 映射约定（跨渠道唯一）：
//
//	session_id = channel : account_id : (group_id || conversation_id || sender_id)
//	群聊只以 group_id 为根；1v1 优先 conversation_id，缺失时只回退稳定 sender_id。
//	缺少稳定身份时返回空串，由上层拒绝或转人工，不能退回 sender_name。
//
// 这与 AI 侧的 ScopedCheckpointThreadID（aiagent/agent/runtime，thr_v3_<sha256>）
// 是**两个不同用途的键**：前者是渠道会话身份（可回读、可缓存、7 天 TTL），
// 后者是可恢复执行快照地址（含 tenant/message/agent 配置指纹，不可逆推）。
// 两者通过 MessageEvent.SessionID 单向关联——总线不生成 checkpoint 线程 ID，
// AI 也不得把 session_id 当作恢复地址直接使用。
func SessionIDForInbound(m *IngestMessage) string {
	if m == nil {
		return ""
	}
	return bridgeSessionKey(m.Channel, m.AccountID, m.ConversationID, m.GroupID, m.SenderID, m.SenderName, m.IsGroup)
}

// ToEvent 将上行消息转换为消息中台的 model.MessageEvent（不含 History 拷贝）。
//
// transport 标记来源传输（"http" / "websocket"），写入 Extra["transport"] 供可观测。
// 线路侧 Extra 仅按白名单透传（applyIngestExtra）：ctx.* 前缀键透传进 event.Extra，
// 固定键不被线路值覆盖，非白名单键丢弃并计数。
// History 字段不在此拷贝：HTTP/WS 传输均由传输层先逐条 PersistHistory 落库，
// 实时消息事件再入批处理管道，避免双重落库（与历史 handler 行为严格一致）。
func (m *IngestMessage) ToEvent(transport string) *model.MessageEvent {
	if m == nil {
		return nil
	}
	timestampMillis := m.OccurredAt
	if timestampMillis == 0 {
		timestampMillis = m.Timestamp
	}
	var timestamp time.Time
	if timestampMillis != 0 {
		timestamp = time.UnixMilli(timestampMillis)
	}
	var occurredAt time.Time
	if m.OccurredAt != 0 {
		occurredAt = time.UnixMilli(m.OccurredAt)
	}
	conversationKey := firstNonEmpty(m.ConversationKey, m.ConversationID)
	messageExtra := m.currentMessageExtra()
	senderName := m.SenderName
	if senderName == "" {
		senderName = sagexSenderName(messageExtra)
	}
	groupName := cleanSagexTitle(m.GroupName)
	isGroup := m.IsGroup || groupName != "" || isGroupConversationKey(conversationKey) || sagexConversationIsGroup(messageExtra)
	if isGroup && groupName == "" {
		groupName = cleanSagexTitle(sagexConversationTitle(messageExtra))
	}
	if !isGroup && sagexConversationLooksLikeGroup(messageExtra, senderName) {
		isGroup = true
		groupName = cleanSagexTitle(sagexConversationTitle(messageExtra))
	}
	groupID := m.GroupID
	if isGroup && groupID == "" {
		groupID = conversationKey
	}
	ev := &model.MessageEvent{
		EventID:         m.EventID,
		SessionID:       bridgeSessionKey(m.Channel, m.AccountID, conversationKey, groupID, m.SenderID, senderName, isGroup),
		BusLLMSessionID: m.BusLLMSessionID,
		GroupCode:       channelgroup.LegacyChannelGroupCode(m.Channel),
		SenderID:        m.SenderID,
		SenderName:      senderName,
		SenderAvatar:    model.TruncateMediaURL(m.SenderAvatar),
		SenderType:      m.SenderType,
		ReceiverID:      m.ReceiverID,
		MsgType:         m.MsgType,
		Content:         m.Content,
		MediaURL:        model.TruncateMediaURL(m.MediaURL),
		ConversationID:  conversationKey,
		ConversationKey: conversationKey,
		ClientSeq:       m.ClientSeq,
		OccurredAt:      occurredAt,
		ReplyToEventID:  m.ReplyToEventID,
		IsGroup:         isGroup,
		GroupID:         groupID,
		Timestamp:       timestamp,
		Extra: map[string]any{
			"account_id":        m.AccountID,
			"bridge":            true,
			"sender_type":       m.SenderType,
			"account_namespace": "channel",
			"ingress_entry":     "gateway",
		},
	}
	if transport != "" {
		ev.Extra["transport"] = transport
	}
	if m.ContentHash != "" {
		ev.Extra["content_hash"] = m.ContentHash
	}
	if m.BusLLMSessionID != "" {
		ev.Extra["llm_session_id"] = m.BusLLMSessionID
	}
	if isGroup {
		ev.Extra["is_group"] = true
	}
	if groupID != "" {
		ev.Extra["group_id"] = groupID
	}
	if groupName != "" {
		ev.Extra["group_name"] = groupName
	}
	if isGroup {
		if peerName := firstNonEmpty(groupName, cleanSagexTitle(sagexConversationTitle(messageExtra))); peerName != "" {
			ev.Extra["ctx.peer_name"] = peerName
		}
	}
	// 会话对方身份（单聊=对方、群聊=群名/群头像）供服务端自他裁决使用。
	// 桥接扩展在 extra 里以 ctx.peer_name / ctx.peer_avatar 上报，这里提升为事件一等字段，
	// 使判定逻辑不依赖 Extra 键名约定（Extra 是线路协议，字段是领域模型）。
	applyIngestExtra(ev, messageExtra)
	rawSourceChannel := strings.ToLower(strings.TrimSpace(m.Channel))
	if rawSourceChannel != "" && rawSourceChannel != ev.GroupCode {
		ev.Extra["source_channel"] = rawSourceChannel
	}
	ev.PeerName = ingestCtxString(ev.Extra, "ctx.peer_name")
	ev.PeerAvatar = model.TruncateMediaURL(ingestCtxString(ev.Extra, "ctx.peer_avatar"))
	if ev.SenderAvatar == "" {
		ev.SenderAvatar = model.TruncateMediaURL(ingestCtxString(ev.Extra, "ctx.sender_avatar"))
	}
	return ev
}

// ingestCtxString 读写线路 ctx.* 附加键的字符串值，缺失或类型不符返回空串。
func ingestCtxString(extra map[string]any, key string) string {
	if extra == nil {
		return ""
	}
	value, _ := extra[key].(string)
	return strings.TrimSpace(value)
}

func (m *IngestMessage) currentMessageExtra() map[string]any {
	if m.EventID == "" {
		return m.Extra
	}
	for _, historyItem := range m.History {
		if historyItem == nil || historyItem.EventID != m.EventID || historyItem.Extra == nil {
			continue
		}
		messageExtra := make(map[string]any, len(m.Extra)+2)
		for key, value := range m.Extra {
			if key != "direction_observed" && key != "direction_source" {
				messageExtra[key] = value
			}
		}
		for _, key := range []string{"direction_observed", "direction_source"} {
			if value, exists := historyItem.Extra[key]; exists {
				messageExtra[key] = value
			}
		}
		return messageExtra
	}
	return m.Extra
}

func isGroupConversationKey(conversationKey string) bool {
	conversationKey = strings.ToLower(strings.TrimSpace(conversationKey))
	return strings.HasPrefix(conversationKey, "g:") || strings.HasPrefix(conversationKey, "group:") ||
		strings.Contains(conversationKey, "|g:") || strings.Contains(conversationKey, "|group:")
}

// ToEventFull 与 ToEvent 相同，但额外把 History 拷贝到 MessageEvent.History
// 并冗余到 Extra["history"]（供统一收件箱展示/可观测；兼容旧统一收信中心读取路径）。
func (m *IngestMessage) ToEventFull(transport string) *model.MessageEvent {
	ev := m.ToEvent(transport)
	if ev == nil || len(m.History) == 0 {
		return ev
	}
	hist := make([]model.MessageEventHistoryItem, 0, len(m.History))
	for _, it := range m.History {
		if it == nil {
			continue
		}
		hist = append(hist, model.MessageEventHistoryItem{
			EventID:      it.EventID,
			SenderType:   it.SenderType,
			SenderID:     it.SenderID,
			SenderName:   it.SenderName,
			SenderAvatar: it.SenderAvatar,
			ReceiverID:   it.ReceiverID,
			MsgType:      it.MsgType,
			Content:      it.Content,
			MediaURL:     it.MediaURL,
			Timestamp:    it.Timestamp,
			Direction:    it.Direction,
			IsGroup:      it.IsGroup,
			GroupID:      it.GroupID,
			GroupName:    it.GroupName,
		})
	}
	ev.History = hist
	ev.Extra["history"] = hist
	return ev
}

// HistoryToEvent 把会话级 history 中的单轮（HistoryItem）映射为 model.MessageEvent。
// 会话元数据（channel/account/conversation/群）取自帧顶层消息 parent，轮次字段取自 item。
func HistoryToEvent(parent *IngestMessage, it *HistoryItem) *model.MessageEvent {
	if parent == nil || it == nil {
		return nil
	}
	var timestamp time.Time
	if it.Timestamp != 0 {
		timestamp = time.UnixMilli(it.Timestamp)
	}
	conversationKey := firstNonEmpty(parent.ConversationKey, parent.ConversationID)
	parentExtra := parent.currentMessageExtra()
	groupName := cleanSagexTitle(firstNonEmpty(it.GroupName, parent.GroupName))
	isGroup := it.IsGroup || parent.IsGroup || groupName != "" || isGroupConversationKey(conversationKey) || sagexConversationIsGroup(parentExtra)
	if isGroup && groupName == "" {
		groupName = cleanSagexTitle(sagexConversationTitle(parentExtra))
	}
	if !isGroup && sagexConversationLooksLikeGroup(parentExtra, it.SenderName) {
		isGroup = true
		groupName = cleanSagexTitle(sagexConversationTitle(parentExtra))
	}
	groupID := firstNonEmpty(it.GroupID, parent.GroupID)
	if isGroup && groupID == "" {
		groupID = conversationKey
	}
	ev := &model.MessageEvent{
		EventID:         it.EventID,
		SessionID:       bridgeSessionKey(parent.Channel, parent.AccountID, conversationKey, groupID, parent.SenderID, parent.SenderName, isGroup),
		BusLLMSessionID: parent.BusLLMSessionID,
		GroupCode:       channelgroup.LegacyChannelGroupCode(parent.Channel),
		SenderID:        it.SenderID,
		SenderName:      it.SenderName,
		SenderAvatar:    model.TruncateMediaURL(it.SenderAvatar),
		SenderType:      it.SenderType,
		ReceiverID:      firstNonEmpty(it.ReceiverID, parent.ReceiverID),
		MsgType:         it.MsgType,
		Content:         it.Content,
		MediaURL:        model.TruncateMediaURL(it.MediaURL),
		ConversationID:  conversationKey,
		ConversationKey: conversationKey,
		IsGroup:         isGroup,
		GroupID:         groupID,
		Timestamp:       timestamp,
		Extra: map[string]any{
			"account_id":        parent.AccountID,
			"bridge":            true,
			"sender_type":       it.SenderType,
			"account_namespace": "channel",
			"ingress_entry":     "gateway",
		},
	}
	if ev.ReceiverID == "" && it.Direction == "outbound" {
		ev.ReceiverID = conversationKey
	}
	if parent.BusLLMSessionID != "" {
		ev.Extra["llm_session_id"] = parent.BusLLMSessionID
	}
	if ev.IsGroup {
		ev.Extra["is_group"] = true
	}
	if ev.GroupID != "" {
		ev.Extra["group_id"] = ev.GroupID
	}
	if groupName != "" {
		ev.Extra["group_name"] = groupName
	}
	applyIngestExtra(ev, it.Extra)
	frameExtra := make(map[string]any, len(parent.Extra))
	for key, value := range parent.Extra {
		if key == "direction_observed" || key == "direction_source" {
			continue
		}
		if _, exists := ev.Extra[key]; exists && allowIngestExtraKey(key) {
			continue
		}
		frameExtra[key] = value
	}
	applyIngestExtra(ev, frameExtra)
	rawSourceChannel := strings.ToLower(strings.TrimSpace(parent.Channel))
	if rawSourceChannel != "" && rawSourceChannel != ev.GroupCode {
		ev.Extra["source_channel"] = rawSourceChannel
	}
	return ev
}

func sagexConversationType(extra map[string]any) string {
	rawEvent, _ := extra["raw_event"].(map[string]any)
	conversation, _ := rawEvent["conversation"].(map[string]any)
	conversationType, _ := conversation["type"].(string)
	return strings.ToLower(strings.TrimSpace(conversationType))
}

func sagexConversationIsGroup(extra map[string]any) bool {
	switch sagexConversationType(extra) {
	case "group", "groupchat", "group_chat":
		return true
	default:
		return false
	}
}

func sagexConversationLooksLikeGroup(extra map[string]any, senderName string) bool {
	if sagexConversationType(extra) != "unknown" {
		return false
	}
	title := cleanSagexTitle(sagexConversationTitle(extra))
	senderName = strings.TrimSpace(senderName)
	return title != "" && senderName != "" && senderName != title
}

func sagexConversationTitle(extra map[string]any) string {
	rawEvent, _ := extra["raw_event"].(map[string]any)
	conversation, _ := rawEvent["conversation"].(map[string]any)
	title, _ := conversation["title"].(string)
	return strings.TrimSpace(title)
}

func sagexSenderName(extra map[string]any) string {
	rawEvent, _ := extra["raw_event"].(map[string]any)
	message, _ := rawEvent["message"].(map[string]any)
	sender, _ := message["sender"].(string)
	if sender = strings.TrimSpace(sender); sender != "" {
		return sender
	}
	notification, _ := rawEvent["raw_notification"].(map[string]any)
	ticker, _ := notification["ticker_text"].(string)
	return sagexTickerSender(ticker)
}

func sagexTickerSender(ticker string) string {
	ticker = strings.TrimSpace(ticker)
	if strings.HasPrefix(ticker, "[") {
		if bracketIndex := strings.Index(ticker, "]"); bracketIndex >= 0 {
			ticker = strings.TrimSpace(ticker[bracketIndex+1:])
		}
	}
	segments := strings.Split(ticker, ": ")
	switch {
	case len(segments) >= 3:
		return strings.TrimSpace(segments[len(segments)-2])
	case len(segments) == 2:
		return strings.TrimSpace(segments[0])
	default:
		return ""
	}
}

func cleanSagexTitle(title string) string {
	title = strings.TrimSpace(title)
	if suffixIndex := strings.LastIndex(title, "("); suffixIndex > 0 && strings.HasSuffix(title, "消息)") {
		return strings.TrimSpace(title[:suffixIndex])
	}
	return title
}

// duplicateOutcomePrefixes 服务端「这条已处理过」的**结论短语**，按前缀认。
// 与产出方逐字对齐：`inbox_ingress.go` 钩子2（msg_id 命中 / 方向冲突 / content_hash 回声）、
// 中间件拦截包装（其内层 self-echo/duplicate 两类结论），以及夹具 mock 的同形文案。
var duplicateOutcomePrefixes = []string{
	"msg_id already exists",
	"msg_id exists with different direction",
	"content_hash already exists",
	"intercepted by middleware",
	"self-echo",
	"self echo",
	"duplicate",
}

// IsDuplicateReason 判断入站处理结果原因是否属于「已被服务端幂等/拦截确认为重复」。
// 命中则传输层把该 event_id 标记 Duplicate，客户端据此停止重发（允许重复上报，
// 服务端用 ack 确认去重）。
//
// 只认结论前缀、不认任意子串：这条判定的下游是「客户端从此不再上报该 event_id」
// （`hivemtk-bridge/src/core/uplink.js` 的 `accepted || duplicate`），判错的代价是
// 一条消息永久消失。而 reason 里混得进**失败原文**——`inbox_ingress.go` 的批量分支会把
// 落库错误包成 `batch handle error: 持久化消息失败: <DB 原文>`，PG 唯一键冲突原文天然带
// "duplicate key value violates unique constraint"。用子串嗅探时「没存进去」就成了
// 「已经存过」，一次 DB 抖动替客户端做了永久决定。宁可漏判（客户端重报，服务端下一轮
// 用真结论短语作答）也不可误判。
func IsDuplicateReason(reason string) bool {
	reason = strings.TrimSpace(reason)
	if reason == "" {
		return false
	}
	for _, prefix := range duplicateOutcomePrefixes {
		if strings.HasPrefix(reason, prefix) {
			return true
		}
	}
	return false
}

func firstNonEmpty(v, def string) string {
	if v != "" {
		return v
	}
	return def
}
