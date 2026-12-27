package model

// 消息旅程（Message Journey）的读侧视图。
//
// 这条链路是产品的价值主干，过去没有任何一处能回答「卡在哪一段」：
//
//	SageX（微信/QQ） ┐
//	                 ├→ 消息总线 message_hub ─→ 自动回复（产品服务智能体）
//	Bridge（抖音/小红书/…）┘                     └→ 线索总结（线索发现智能体）
//	                                                  └→ 通知（飞书/企微/TG/站内）
//
// 每一段都有自己的表与状态词，但没有任何一段的记录能说明「同一批消息走完了
// 哪几步、哪一步掉队」。本视图把五段按同一租户、同一时间窗对齐，逐段给出
// 「进来了多少 / 过去了多少 / 卡住多少」，并列出真实掉队的证据。

// JourneyStageKey 旅程段标识（顺序即链路顺序）。
type JourneyStageKey string

const (
	JourneyStageIngest    JourneyStageKey = "ingest"    // 接入：SageX / Bridge 上报
	JourneyStageBus       JourneyStageKey = "bus"       // 总线：message_hub 落库
	JourneyStageReply     JourneyStageKey = "reply"     // 自动回复（产品服务智能体）
	JourneyStageDiscovery JourneyStageKey = "discovery" // 线索总结（线索发现智能体）
	JourneyStageNotify    JourneyStageKey = "notify"    // 通知送达
)

// JourneyStageStatus 单段健康判定。
//
// 与「有没有数据」分开：空段不是故障（这个租户可能没接那个渠道），
// 只有「有输入、无输出」才是阻塞（blocked），部分流失是 degraded。
type JourneyStageStatus string

const (
	JourneyStageStatusHealthy  JourneyStageStatus = "healthy"
	JourneyStageStatusDegraded JourneyStageStatus = "degraded"
	JourneyStageStatusBlocked  JourneyStageStatus = "blocked"
	JourneyStageStatusEmpty    JourneyStageStatus = "empty"
)

// JourneyChannelSource 一条接入来源（SageX / Bridge）的分渠道读数。
type JourneyChannelSource struct {
	// Bus 是上报消息的链路名：sagex / bridge / webhook / web_embed 等。
	Bus       string `json:"bus"`
	GroupCode string `json:"group_code"`
	Inbound   int64  `json:"inbound"`
	Outbound  int64  `json:"outbound"`
	// Eligible 是被链路标记为「可进线索分析」的条数（analysis_eligible / bridge_lead_eligible）。
	Eligible int64 `json:"eligible"`
	// LastSeenAt 是该来源最近一条消息时间（unix 秒），用于判断链路是否还活着。
	LastSeenAt int64 `json:"last_seen_at"`
}

// JourneyStage 一段的读数与判定。
type JourneyStage struct {
	Key    JourneyStageKey    `json:"key"`
	Title  string             `json:"title"`
	Input  int64              `json:"input"`
	Output int64              `json:"output"`
	Stuck  int64              `json:"stuck"`
	Status JourneyStageStatus `json:"status"`
	// Detail 是人读结论：为什么判成这个状态、卡在哪。
	Detail string `json:"detail"`
	// Gaps 是具体缺口（最多若干条，供页面直接展示，不用再点开）。
	Gaps []string `json:"gaps,omitempty"`
}

// JourneyQuality 质量读数（任务四第 5 条：据实分析线索发掘与自动回复质量）。
type JourneyQuality struct {
	// 线索侧
	Judged       int64   `json:"judged"`
	Matched      int64   `json:"matched"`
	CluesCreated int64   `json:"clues_created"`
	FalsePosRate float64 `json:"false_positive_rate"`
	Feedbacked   int64   `json:"feedbacked"`
	// 自动回复侧
	ReplyAttempts  int64   `json:"reply_attempts"`
	ReplyOk        int64   `json:"reply_ok"`
	ReplyRate      float64 `json:"reply_success_rate"`
	AvgReplyMs     int64   `json:"avg_reply_latency_ms"`
	ReplyGenerated int64   `json:"reply_generated"`
	ReplyHandedOff int64   `json:"reply_handed_off"`
	ReplyConfirmed int64   `json:"reply_confirmed"`
	ReplyFailed    int64   `json:"reply_failed"`
	ReplyUnknown   int64   `json:"reply_unknown"`
	ReplySkipped   int64   `json:"reply_skipped"`
	// 判定失败的真实原因分布（前若干条），不隐藏失败。
	FailureReasons []JourneyReasonCount          `json:"failure_reasons,omitempty"`
	Metrics        map[string]AgentQualityMetric `json:"metrics"`
}

// JourneyReasonCount 一个原因及其条数。
type JourneyReasonCount struct {
	Reason string `json:"reason"`
	Count  int64  `json:"count"`
}

// MessageJourneyView 消息旅程总览（一次请求返回整条链路）。
type MessageJourneyView struct {
	TenantID    uint                   `json:"tenant_id"`
	WindowHours int                    `json:"window_hours"`
	GeneratedAt int64                  `json:"generated_at"`
	Stages      []JourneyStage         `json:"stages"`
	Sources     []JourneyChannelSource `json:"sources"`
	Quality     JourneyQuality         `json:"quality"`
	// BlockedAt 是第一个阻塞段（空串表示全链路通）。
	BlockedAt JourneyStageKey `json:"blocked_at,omitempty"`
}
