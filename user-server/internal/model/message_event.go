package model

import "time"

const (
	ChannelWeb           = "web"
	ChannelTelegram      = "telegram"
	ChannelWhatsApp      = "whatsapp"
	ChannelXHS           = "xiaohongshu"
	ChannelWeCom         = "wecom"
	ChannelWeComListener = "wecom_listener"
	ChannelXianyu        = "xianyu"
	ChannelDouyin        = "douyin"
	ChannelKuaishou      = "kuaishou"
	ChannelTikTok        = "tiktok"
	// 2026-11 六渠道统一接待：京东/B站/微博走蜂桥网页私信；个人微信走桌面伴生
	// （服务端协议同蜂桥，伴生为外部工程）。
	ChannelJD         = "jd"
	ChannelBilibili   = "bilibili"
	ChannelWeibo      = "weibo"
	ChannelPersonalWX = "personal_wx"
	// CH-16 首切片（2026-11-09）：拼多多商家网页聊天，canonical=pdd。
	ChannelPDD      = "pdd"
	ChannelEmail    = "email"
	ChannelFeishu   = "feishu"
	ChannelDingTalk = "dingtalk"
	ChannelQQ       = "qq"
	// 2026-11 specs/025：新平台接入（企微客服 / OneBot v11 / Slack / 企微智能机器人）。
	ChannelWeComCS   = "wecomcs"
	ChannelOneBot    = "onebot"
	ChannelSlack     = "slack"
	ChannelWeCombBot = "wecombot"
	ChannelCustom    = "custom"
	// 2026-11-18 电商店铺网页桥五渠道（§3.9 D 包骨架，模拟信号验收；canonical 与
	// docs/未完成任务清单.md §3.9 CH-15/18/19/28/35 一致）。选择器未经真机校准，
	// 一律 Experimental：适配器 fail-closed（无校准选择器=拒启/拒发），真机校准后
	// 才移出实验集。
	ChannelTaobao       = "taobao"        // CH-15 千牛工作台网页接待中心（work.taobao.com）
	ChannelDouyinShop   = "douyin_shop"   // CH-18 抖店飞鸽客服（im.jinritemai.com）
	ChannelKuaishouShop = "kuaishou_shop" // CH-19 快手小店快语（im.kwaixiaodian.com）
	ChannelShopee       = "shopee"        // CH-28 Shopee Seller Centre Webchat（seller.shopee.*）
	ChannelWalmartUS    = "walmart_us"    // CH-35 Walmart Seller Center Inbox（seller.walmart.com）
)

// 消息类型
const (
	MsgTypeText     = "text"
	MsgTypeImage    = "image"
	MsgTypeFile     = "file"
	MsgTypeAudio    = "audio"
	MsgTypeVideo    = "video"
	MsgTypeLink     = "link"
	MsgTypeCard     = "card"
	MsgTypeLocation = "location"
)

const (
	SenderTypeCustomer = "customer"
)

// 事件类型（specs/024 D2，取 LangBot 12 类事件中与收件箱语义兼容的子集）。
//
// 约定：
//   - 空串等价 message.received（存量渠道零改动，NormalizeEvent 收口归一）；
//   - 只有 message.received 触发 AI 回复；其余类型只做「改内容 / 标撤回 / 审计 / 回 ack」；
//   - 成员与机器人事件不落 message_hub，只写审计 + 事件总线（总线可丢，审计是证据）。
const (
	EventTypeMessageReceived     = "message.received"
	EventTypeMessageEdited       = "message.edited"
	EventTypeMessageDeleted      = "message.deleted"
	EventTypeMessageReaction     = "message.reaction"
	EventTypeGroupMemberJoined   = "group.member_joined"
	EventTypeGroupMemberLeft     = "group.member_left"
	EventTypeGroupMemberBanned   = "group.member_banned"
	EventTypeBotInvited          = "bot.invited_to_group"
	EventTypeBotRemoved          = "bot.removed_from_group"
	EventTypeInteractionCallback = "interaction.callback"
)

// IsKnownEventType 判定是否为本轮登记的事件类型（未知类型按 message.received 处理，保持兼容）。
func IsKnownEventType(t string) bool {
	switch t {
	case EventTypeMessageReceived, EventTypeMessageEdited, EventTypeMessageDeleted,
		EventTypeMessageReaction, EventTypeGroupMemberJoined, EventTypeGroupMemberLeft,
		EventTypeGroupMemberBanned, EventTypeBotInvited, EventTypeBotRemoved,
		EventTypeInteractionCallback:
		return true
	}
	return false
}

// MessageEvent 渠道接入消息中台标准
//
// 设计要点：
//  1. 作为 InboxService.HandleIngressMessage 的入参，是渠道适配器与中台之间的协议
//  2. 包含唯一的 EventID（用于幂等去重）和 SessionID（用于会话锁定）
//  3. 不映射到数据库表，仅作为运行时事件结构在内存与 Redis 中流转
//  4. 与 model.MessageHub（持久化消息）通过 Normalize 转换：MessageEvent -> MessageHub
type MessageEvent struct {
	EventID   string `json:"event_id"`
	SessionID string `json:"session_id"`
	// BusLLMSessionID 是消息总线提供的 LLM 续接键；仅用于 LLM 会话关联，不替代 SessionID。
	BusLLMSessionID string `json:"llm_session_id,omitempty"`
	// EventType 事件类型（specs/024 D2）；空串在 NormalizeEvent 归一为 message.received。
	EventType  string `json:"event_type,omitempty"`
	GroupCode  string `json:"group_code"`
	SenderID   string `json:"sender_id"`
	SenderName string `json:"sender_name,omitempty"`
	// SenderAvatar 发送者头像 URL（M-2 客户头像链路，2026-11-11）：与 SenderName 同语义 ——
	// 桥端 1v1 私信抓「对方」头像，群聊/抓不到时为空。列宽同 media_url（varchar(500)），
	// 入库前由 TruncateMediaURL 收口（channelgw ToEvent/HistoryToEvent 与 persist 双保险）。
	SenderAvatar string `json:"sender_avatar,omitempty"`
	SenderType   string `json:"sender_type,omitempty"`
	// PeerName / PeerAvatar 是本会话对方（单聊）或群名（群聊）的展示名与头像。
	// 服务端 ResolveInboundDirection 用它们与发送者身份比对，得出权威方向；
	// 前端角色因此收敛为「只报事实、不报结论」。群聊下 PeerName 为群名，
	// 不参与成员比对（同名成员无法唯一归属），由 IsGroup 抑制。
	PeerName       string         `json:"peer_name,omitempty"`
	PeerAvatar     string         `json:"peer_avatar,omitempty"`
	ReceiverID     string         `json:"receiver_id,omitempty"`
	MsgType        string         `json:"msg_type"`
	Content        string         `json:"content"`
	MediaURL       string         `json:"media_url,omitempty"`
	ConversationID string         `json:"conversation_id,omitempty"`
	IsGroup        bool           `json:"is_group,omitempty"`
	GroupID        string         `json:"group_id,omitempty"`
	IsAIReply      bool           `json:"is_ai_reply,omitempty"`
	AIAgent        string         `json:"ai_agent,omitempty"`
	Extra          map[string]any `json:"extra,omitempty"`
	Timestamp      time.Time      `json:"timestamp"`
	// OccurredAt 为客户端冻结的消息发生时间；零值表示上报方没有提供可信时间，
	// 落库层必须显式标记 time_untrusted，不得静默用 now() 冒充。
	OccurredAt time.Time `json:"occurred_at,omitempty"`
	// ClientSeq / ConversationKey / ReplyTo* 为自然顺序链路的附加字段。
	ClientSeq                 int64                     `json:"client_seq,omitempty"`
	ConversationKey           string                    `json:"conversation_key,omitempty"`
	InstallationID            string                    `json:"installation_id,omitempty"`
	ReplyToEventID            string                    `json:"reply_to_event_id,omitempty"`
	ReplyToSeq                int64                     `json:"reply_to_seq,omitempty"`
	History                   []MessageEventHistoryItem `json:"history,omitempty"`
	BridgeHistoryPersistedIDs []string                  `json:"-"`
}

// MessageEventHistoryItem 多轮历史中的单轮（与扩展 HistoryItem 对齐的轻量镜像）
type MessageEventHistoryItem struct {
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
}
