package channelgw

import (
	"strings"
	"sync/atomic"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/channelbus"
	"hivemtk-user/internal/pkg/metrics"
)

// 协议版本：
//   - v1: 初始版本（无 v 字段，默认按 v1 处理）
//   - v2: 加 protocol_version 字段、frame 增加 v 字段；保留 v1 向后兼容
//   - 后续破坏性变更必须 bump v+1，并写清迁移路径
//
// 线路协议常量单一权威在 internal/pkg/channelbus；此处保留别名导出，既有
// 调用方零改动，且不可能再出现"又一个协议版本常量"。
const (
	ProtocolVersionV1      = channelbus.ProtocolVersionV1
	ProtocolVersionV2      = channelbus.ProtocolVersionV2
	CurrentProtocolVersion = channelbus.CurrentProtocolVersion
)

// 传输类型标识（渠道注册表声明每渠道支持的传输）。
type Transport string

const (
	TransportHTTP Transport = channelbus.TransportHTTP
)

// HistoryItem 会话级 history 中的单轮消息（一个会话 = 一条消息，内含多轮历史）。
type HistoryItem struct {
	EventID      string `json:"event_id,omitempty"`
	SenderType   string `json:"sender_type,omitempty"`
	SenderID     string `json:"sender_id,omitempty"`
	SenderName   string `json:"sender_name,omitempty"`
	SenderAvatar string `json:"sender_avatar,omitempty"`
	ReceiverID   string `json:"receiver_id,omitempty"`
	MsgType      string `json:"msg_type"`
	Content      string `json:"content"`
	MediaURL     string `json:"media_url,omitempty"`
	Timestamp    int64  `json:"timestamp"`
	Direction    string `json:"direction,omitempty"`
	IsGroup      bool   `json:"is_group,omitempty"`
	GroupID      string `json:"group_id,omitempty"`
	GroupName    string `json:"group_name,omitempty"`
	// Extra 本轮消息自己的扩展键（方向证据、ctx.* 等），透传规则与 IngestMessage.Extra 相同。
	Extra map[string]any `json:"extra,omitempty"`
}

// IngestMessage 渠道 -> 服务器 上行消息（唯一线路协议）。
//
// 字段名与 JSON tag 与 bridge 扩展（user-web/bridge types.js）严格兼容。
//
// 语义说明：
//   - 实时入站与 history 两种上报复用本结构，由 gateway 请求的 action 区分
//   - Direction / SenderType 仅在 history 场景使用（实时入站由服务端固定为 inbound）
//   - SenderType 仅供前端参考；服务端在入库环节按「内容是否命中本会话平台下发
//     (outbound)」权威重判自/他（见 InboxIngressService.isPlatformOutboundEcho）
//   - History 非空时为会话级上报：一个会话 = 一条消息，History 内含全部多轮
//   - ContentHash 前端按与服务端 ContentHashMsgID 同源算法生成（mh: 前缀 FNV-1a），
//     用作回环去重钩子2 的兜底依据
type IngestMessage struct {
	EventID         string `json:"event_id,omitempty"`
	Channel         string `json:"channel,omitempty"`
	AccountID       string `json:"account_id,omitempty"`
	AgentID         uint   `json:"agent_id,omitempty"`
	AccountName     string `json:"account_name,omitempty"`
	ConversationID  string `json:"conversation_id"`
	BusLLMSessionID string `json:"llm_session_id,omitempty"`
	SenderID        string `json:"sender_id"`
	SenderName      string `json:"sender_name,omitempty"`
	SenderAvatar    string `json:"sender_avatar,omitempty"`
	ReceiverID      string `json:"receiver_id,omitempty"`
	SenderType      string `json:"sender_type,omitempty"`
	MsgType         string `json:"msg_type"`
	Content         string `json:"content"`
	MediaURL        string `json:"media_url,omitempty"`
	Timestamp       int64  `json:"timestamp"`
	// 来源声明只用于网关完成身份绑定后的通知限制，不是鉴权或安装证明。
	ClientSource  string `json:"client_source,omitempty"`
	SourcePackage string `json:"source_package,omitempty"`
	// 以下四字段为自然顺序链（客户端在消息发生当下冻结，重试不重算）：
	//   occurred_at     unix ms，消息发生时间；优先于 timestamp
	//   client_seq      (installation, conversation_key) 内单调递增
	//   conversation_key 稳定会话键（group_key / 稳定对端），不再被群标题污染
	//   reply_to_event_id 本条回复针对的入站 event_id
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
// （互相关注/你还不是对方好友/followed you 等）或 bilibili「未关注人消息」tab 归属时，
// 给消息 extra 打 new_user_unfollowed=true + new_user_signal=<来源>。服务端据此登记
// 新用户（非关注好友）首触事件并按策略触发自动回关（bridge/follow_user_enabled，默认关）。
// 键名与扩展端 user-web/bridge/src/core/follow-signal.js 逐字一致，改动两端同步；
// 登记新键必须同步补 protocol_extra_test.go 用例。
var IngestExtraAllowKeys = map[string]struct{}{
	"new_user_unfollowed": {},
	"new_user_signal":     {},
	// diagnostic：扩展/伴生客户端的诊断元信息（版本、选择器命中、失败原因）。
	// 它不参与任何业务判定，也不覆盖固定键，放行它是为了让现场排查能在库里看到
	// "这条消息是哪个客户端版本、用哪套选择器抓到的"。
	"diagnostic": {},
	// 扩展端对单个气泡的方向判定（self/customer/unknown）及其依据。服务端的
	// inboundDirectionUnverified / historyRowDirectionVerified 靠 direction_observed
	// 拦住「方向没认出来」的气泡触发 AI 或进入上下文。
	"direction_observed": {},
	"direction_source":   {},
}

// ingestMessageLevelExtraKeys 只描述某一个气泡的键，不能从帧顶层 Extra 继承。
// 扩展端巡检/回填帧的顶层 Extra 是整批消息首见键的合并（collectBatchExtra），
// 这些键在顶层上属于批内第一条，而帧顶层消息是批内最后一条。
var ingestMessageLevelExtraKeys = map[string]struct{}{
	"direction_observed": {},
	"direction_source":   {},
}

// ingestExtraServerKeys 服务端固定键：转换层权威写入，线路侧 Extra 不得覆盖。
// 与 ToEvent/HistoryToEvent 的写入键位逐一对应（account_id/bridge/sender_type/transport/
// content_hash/is_group/group_id/group_name，另 ToEventFull 追加 history）。
var ingestExtraServerKeys = map[string]struct{}{
	"account_id":     {},
	"bridge":         {},
	"sender_type":    {},
	"transport":      {},
	"content_hash":   {},
	"is_group":       {},
	"group_id":       {},
	"group_name":     {},
	"history":        {},
	"llm_session_id": {},
	// 入口标记与租户：由 gateway/ingest 入口按识别码解析结果权威写入，
	// 线路侧不得伪造（伪造 ingress_entry 可绕过群 AI 闸门，伪造 tenant_id 可污染统计）。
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
			metrics.GetBridge().IngestExtraDropped.WithLabel().Inc()
			continue
		}
		if _, exists := ev.Extra[k]; exists {
			IngestExtraDroppedKeys.Add(1)
			metrics.GetBridge().IngestExtraDropped.WithLabel().Inc()
			continue
		}
		ev.Extra[k] = v
	}
}

// frameExtraFor 返回帧顶层 Extra 中可以合并给某条消息的部分：去掉单气泡键，
// 去掉该消息自己已经写入的放行键（消息自身的值优先，不计入丢弃计数）。
func frameExtraFor(ev *model.MessageEvent, frame map[string]any) map[string]any {
	if len(frame) == 0 {
		return nil
	}
	out := make(map[string]any, len(frame))
	for k, v := range frame {
		if _, ok := ingestMessageLevelExtraKeys[k]; ok {
			continue
		}
		if _, exists := ev.Extra[k]; exists && allowIngestExtraKey(k) {
			continue
		}
		out[k] = v
	}
	return out
}

// messageLevelExtra 只取 extra 中的单气泡键。
func messageLevelExtra(extra map[string]any) map[string]any {
	out := make(map[string]any, len(ingestMessageLevelExtraKeys))
	for k := range ingestMessageLevelExtraKeys {
		if v, ok := extra[k]; ok {
			out[k] = v
		}
	}
	return out
}

// ownHistoryItem 找出帧 history 里代表帧顶层消息自己的那一轮（扩展端实时帧会把
// 当前消息也放进 history 窗口；巡检帧的顶层消息就是批内最后一条）。
func (m *IngestMessage) ownHistoryItem() *HistoryItem {
	if m == nil || m.EventID == "" {
		return nil
	}
	for _, it := range m.History {
		if it != nil && it.EventID == m.EventID {
			return it
		}
	}
	return nil
}

// IngestRequest HTTP 上报请求体（与扩展端 http-ingest.js 严格对齐）。
//
// ExpectReply / TimeoutMs 目前**服务端不消费**：ingest 恒立即返回，回复由扩展经
// SSE 推送或 `/api/channelbus/outbox` 轮询取回。扩展仍会带 timeout_ms（uplink.js），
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
	// Code 是稳定机器码（INGRESS_FAILED / INGRESS_RESULT_MISSING / INGRESS_NOT_ACCEPTED）；
	// 成功与重复不带。客户端按 code 分支，不解析文案。
	Code string `json:"code,omitempty"`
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
	SessionID string `json:"session_id,omitempty"`
	// Truncated / DroppedEventIDs 截断信号（additive）：批次超过 ingest_max_messages
	// 时被丢弃的条数与 event_id 列表。以前只落一行 Warn，客户端完全不知道哪些消息
	// 没进库；现在可据此让下一轮巡检补齐，而不是等客户发现回复丢了。
	Truncated       int      `json:"truncated,omitempty"`
	DroppedEventIDs []string `json:"dropped_event_ids,omitempty"`
	Reason          string   `json:"reason,omitempty"`
	// Code 是稳定机器码（如 account_mismatch / tenant_unresolved），additive 字段。
	Code       string `json:"code,omitempty"`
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
	ReplyToSeq     int64  `json:"reply_to_seq,omitempty"`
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
	ReplyToEventID string         `json:"reply_to_event_id,omitempty"`
	ReplyToSeq     int64          `json:"reply_to_seq,omitempty"`
	Extra          map[string]any `json:"extra,omitempty"`

	// 认领栅栏锚点：客户端 ack 时原样回传 claimed_at，服务端据此拒绝陈旧认领的翻转。
	ClaimedAt    *time.Time `json:"claimed_at,omitempty"`
	PushAttempts int        `json:"push_attempts,omitempty"`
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

// isGroupConversationKey 识别 SageX/桥接共同使用的群会话键形态：
// `…|g:<id>`、`g:<id>`、`…|group:<id>`、`group:<id>`。只匹配显式前缀，
// 避免把包含 "group" 字样的普通用户名误判成群。
func isGroupConversationKey(conv string) bool {
	conv = strings.TrimSpace(strings.ToLower(conv))
	if conv == "" {
		return false
	}
	return strings.HasPrefix(conv, "g:") || strings.HasPrefix(conv, "group:") ||
		strings.Contains(conv, "|g:") || strings.Contains(conv, "|group:")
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
// transport 标记来源传输（当前固定为 "http"），写入 Extra["transport"] 供可观测。
// 线路侧 Extra 仅按白名单透传（applyIngestExtra）：ctx.* 前缀键透传进 event.Extra，
// 固定键不被线路值覆盖，非白名单键丢弃并计数。
// History 字段不在此拷贝：gateway 传输层会先逐条 PersistHistory 落库，
// 实时消息事件再入批处理管道，避免双重落库（与历史 handler 行为严格一致）。
func (m *IngestMessage) ToEvent(transport string) *model.MessageEvent {
	if m == nil {
		return nil
	}
	// 发生时间优先取客户端冻结的 occurred_at；缺失再退回历史 timestamp。
	// 两者都缺时保留零值——落库层会把 time_untrusted 写进 extra，
	// 不再用 now() 把「不知道何时发生」伪装成「现在发生」。
	tsMillis := m.OccurredAt
	if tsMillis == 0 {
		tsMillis = m.Timestamp
	}
	// UnixMilli(0) 是 1970-01-01，不是消息事件里的「时间未知」零值；
	// 必须显式保留 time.Time{}，否则落库层会把 1970 年当成可信发生时间。
	var ts time.Time
	if tsMillis != 0 {
		ts = time.UnixMilli(tsMillis)
	}
	var occurredAt time.Time
	if m.OccurredAt != 0 {
		occurredAt = time.UnixMilli(m.OccurredAt)
	}
	convKey := m.ConversationKey
	if convKey == "" {
		convKey = m.ConversationID
	}
	ownExtra := m.ownExtra()
	// 上游可能只给群会话键或 raw_event.conversation.type=group 而未带 is_group；
	// 群语义必须补全，否则群消息会被当成私聊触发 AI 与线索终判。
	isGroup := m.IsGroup || isGroupConversationKey(convKey) || sagexConversationIsGroup(ownExtra)
	groupID := m.GroupID
	if isGroup && groupID == "" {
		groupID = convKey
	}
	senderName := m.SenderName
	peerName := ""
	if isGroup {
		peerName = cleanSagexTitle(sagexConversationTitle(ownExtra))
	}
	if senderName == "" {
		senderName = sagexSenderName(ownExtra)
	}
	ev := &model.MessageEvent{
		EventID:         m.EventID,
		SessionID:       bridgeSessionKey(m.Channel, m.AccountID, convKey, groupID, m.SenderID, senderName, isGroup),
		BusLLMSessionID: m.BusLLMSessionID,
		Channel:         m.Channel,
		SenderID:        m.SenderID,
		SenderName:      senderName,
		SenderAvatar:    model.TruncateMediaURL(m.SenderAvatar),
		SenderType:      m.SenderType,
		ReceiverID:      m.ReceiverID,
		MsgType:         m.MsgType,
		Content:         m.Content,
		MediaURL:        model.TruncateMediaURL(m.MediaURL),
		ConversationID:  convKey,
		ConversationKey: convKey,
		ClientSeq:       m.ClientSeq,
		OccurredAt:      occurredAt,
		ReplyToEventID:  m.ReplyToEventID,
		IsGroup:         isGroup,
		GroupID:         groupID,
		Timestamp:       ts,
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
	if m.GroupName != "" {
		ev.Extra["group_name"] = m.GroupName
	}
	if peerName != "" {
		ev.Extra["ctx.peer_name"] = peerName
	}
	applyIngestExtra(ev, ownExtra)
	return ev
}

// ownExtra 返回帧顶层消息自己的 Extra。顶层 Extra 里的单气泡键可能来自批内别的消息，
// 所以当 history 里有代表本消息的那一轮且它带了 Extra 时，单气泡键只取那一轮的；
// 旧客户端（history 轮次无 Extra）维持原样。
func (m *IngestMessage) ownExtra() map[string]any {
	own := m.ownHistoryItem()
	if own == nil || own.Extra == nil {
		return m.Extra
	}
	out := messageLevelExtra(own.Extra)
	for k, v := range m.Extra {
		if _, ok := ingestMessageLevelExtraKeys[k]; ok {
			continue
		}
		out[k] = v
	}
	return out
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
	var ts time.Time
	if it.Timestamp != 0 {
		ts = time.UnixMilli(it.Timestamp)
	}
	convKey := firstNonEmpty(parent.ConversationKey, parent.ConversationID)
	isGroup := it.IsGroup || parent.IsGroup || isGroupConversationKey(convKey) || sagexConversationIsGroup(parent.ownExtra())
	groupID := firstNonEmpty(it.GroupID, parent.GroupID)
	if isGroup && groupID == "" {
		groupID = convKey
	}
	ev := &model.MessageEvent{
		EventID:         it.EventID,
		SessionID:       bridgeSessionKey(parent.Channel, parent.AccountID, parent.ConversationID, groupID, parent.SenderID, parent.SenderName, isGroup),
		BusLLMSessionID: parent.BusLLMSessionID,
		Channel:         parent.Channel,
		SenderID:        it.SenderID,
		SenderName:      it.SenderName,
		SenderAvatar:    model.TruncateMediaURL(it.SenderAvatar),
		// 发送者身份只认本轮自己的 sender_type。parent 是批内最后一条，
		// 拿它兜底会把别人的身份安到这一轮上；缺失就留空，由入库契约归一为 unknown。
		SenderType:     it.SenderType,
		ReceiverID:     firstNonEmpty(it.ReceiverID, parent.ReceiverID),
		MsgType:        it.MsgType,
		Content:        it.Content,
		MediaURL:       model.TruncateMediaURL(it.MediaURL),
		ConversationID: parent.ConversationID,
		IsGroup:        isGroup,
		GroupID:        groupID,
		Timestamp:      ts,
		Extra: map[string]any{
			"account_id":  parent.AccountID,
			"bridge":      true,
			"sender_type": it.SenderType,
		},
	}
	if ev.ReceiverID == "" && it.Direction == "outbound" {
		ev.ReceiverID = parent.ConversationID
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
	if groupName := firstNonEmpty(it.GroupName, parent.GroupName); groupName != "" {
		ev.Extra["group_name"] = groupName
	}
	// 本轮自己的 Extra 先合并；帧顶层 Extra 只补本轮没有的会话级键，单气泡键不继承。
	// 透传规则与 ToEvent 完全一致（applyIngestExtra 统一处理）。
	applyIngestExtra(ev, it.Extra)
	applyIngestExtra(ev, frameExtraFor(ev, parent.Extra))
	return ev
}

// sagexConversationTitle 从 SageX raw_event 取会话标题。
// 群聊标题是群名，私聊标题是联系人名；网关脱离 raw_event 后无法再恢复。
// sagexConversationIsGroup 判断 SageX raw_event 的会话类型是否为群聊。
func sagexConversationIsGroup(extra map[string]any) bool {
	if extra == nil {
		return false
	}
	raw, _ := extra["raw_event"].(map[string]any)
	if raw == nil {
		return false
	}
	conv, _ := raw["conversation"].(map[string]any)
	if conv == nil {
		return false
	}
	typ, _ := conv["type"].(string)
	switch strings.ToLower(strings.TrimSpace(typ)) {
	case "group", "groupchat", "group_chat":
		return true
	default:
		return false
	}
}

func sagexConversationTitle(extra map[string]any) string {
	if extra == nil {
		return ""
	}
	raw, _ := extra["raw_event"].(map[string]any)
	if raw == nil {
		return ""
	}
	conv, _ := raw["conversation"].(map[string]any)
	if conv == nil {
		return ""
	}
	title, _ := conv["title"].(string)
	return strings.TrimSpace(title)
}

// sagexSenderName 从 SageX raw_event 补发送者名称。
//
// 通知聚合后 message.sender 可能为空，但 ticker_text 仍保留「发送者: 内容」；
// 取最后一段冒号前的发送者，避免整条消息因为通知体缺字段就丢掉发送者。
func sagexSenderName(extra map[string]any) string {
	if extra == nil {
		return ""
	}
	raw, _ := extra["raw_event"].(map[string]any)
	if raw == nil {
		return ""
	}
	if msg, _ := raw["message"].(map[string]any); msg != nil {
		if s, _ := msg["sender"].(string); strings.TrimSpace(s) != "" {
			return strings.TrimSpace(s)
		}
	}
	notif, _ := raw["raw_notification"].(map[string]any)
	if notif == nil {
		return ""
	}
	ticker, _ := notif["ticker_text"].(string)
	return sagexTickerSender(ticker)
}

func sagexTickerSender(ticker string) string {
	ticker = strings.TrimSpace(ticker)
	if ticker == "" {
		return ""
	}
	if strings.HasPrefix(ticker, "[") {
		if i := strings.Index(ticker, "]"); i >= 0 {
			ticker = strings.TrimSpace(ticker[i+1:])
		}
	}
	parts := strings.Split(ticker, ": ")
	switch {
	case len(parts) >= 3:
		return strings.TrimSpace(parts[len(parts)-2])
	case len(parts) == 2:
		return strings.TrimSpace(parts[0])
	default:
		return ""
	}
}

// cleanSagexTitle 去掉微信/QQ 群通知标题里的「(100条以上新消息)」后缀。
func cleanSagexTitle(title string) string {
	title = strings.TrimSpace(title)
	if i := strings.LastIndex(title, "("); i > 0 && strings.HasSuffix(title, "消息)") {
		return strings.TrimSpace(title[:i])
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
// （`user-web/bridge/src/core/uplink.js` 的 `accepted || duplicate`），判错的代价是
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
