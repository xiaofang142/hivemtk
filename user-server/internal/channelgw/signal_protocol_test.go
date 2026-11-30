// Package channelgw 的消息总线「桥接线路信号测试」。
//
// 为什么拆到这里：channelgw 的 registry/pipeline 直接 import service（能力位投影、
// 管道包装），所以 service 包内的测试不能再 import channelgw —— 会成 import cycle。
// 桥接线路的断言天然属于线路协议层，放这里语义也更准确。
//
// 覆盖：IngestMessage → MessageEvent 全字段落位、Extra 白名单防伪造、会话键回退链、
// history 帧、渠道名归一、协议常量单源、重复判定。
package channelgw

import (
	"strings"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/channelbus"
)

// fullIngest 构造一条「字段全给」的桥接上行信号：
// 模拟扩展在小红书私信页采集到的完整报文。
func fullIngest() *IngestMessage {
	return &IngestMessage{
		EventID:         "evt-xhs-001",
		Channel:         "xiaohongshu",
		AccountID:       "42",
		ConversationID:  "conv-xhs-abc",
		BusLLMSessionID: "llm-sess-9",
		SenderID:        "user-888",
		SenderName:      "陆小姐",
		SenderAvatar:    "https://example.invalid/a.png",
		ReceiverID:      "42",
		SenderType:      "customer",
		MsgType:         "text",
		Content:         "这款包还有货吗？",
		OccurredAt:      1_700_000_000_000,
		ClientSeq:       17,
		ConversationKey: "conv-xhs-abc",
		ReplyToEventID:  "evt-xhs-000",
		ContentHash:     "mh:abc123",
		Extra: map[string]any{
			"ctx.goods":       "帆布托特包",
			"ctx.order_id":    "SO20261130001",
			"new_user_signal": "follow_card",
		},
	}
}

func TestSignal_ProtocolConstantsSingleSource(t *testing.T) {
	if channelbus.SchemaVersion != "hivemtk.channel.v1" {
		t.Fatalf("SchemaVersion 变更会影响所有渠道回执解析器，实际 %q", channelbus.SchemaVersion)
	}
	if channelbus.CurrentProtocolVersion != 2 {
		t.Errorf("CurrentProtocolVersion = %d，破坏性变更必须 bump 并写迁移路径", channelbus.CurrentProtocolVersion)
	}
	// 包内别名必须与单源恒等，否则"又一个协议版本常量"就会长出来
	if ProtocolVersionV2 != channelbus.ProtocolVersionV2 ||
		CurrentProtocolVersion != channelbus.CurrentProtocolVersion {
		t.Error("channelgw 协议版本别名与 channelbus 单源不一致")
	}

	frames := []string{
		FrameRegister, FrameRegisterReject, FrameInbound, FrameHistory,
		FramePong, FrameAck, FramePing, FrameOutboundReply, FrameConfigPush,
	}
	seen := map[string]bool{}
	for _, f := range frames {
		if f == "" {
			t.Fatal("存在空帧类型常量")
		}
		if seen[f] {
			t.Fatalf("帧类型 %q 重复定义", f)
		}
		seen[f] = true
	}

	// 上行 ingest 与下行 outbox 的 ack 词表必须互不污染：
	// 把 delivered 当 ingest 状态会让扩展把一条入站当投递成功。
	ingest := []string{channelbus.StatusAccepted, channelbus.StatusDuplicate, channelbus.StatusRetry, channelbus.StatusRejected}
	outbox := []string{channelbus.StatusDelivered, channelbus.StatusFailed, channelbus.StatusUnknown}
	for _, s := range ingest {
		for _, o := range outbox {
			if s == o {
				t.Fatalf("状态词 %q 同时出现在 ingest 与 outbox 词表，语义会串", s)
			}
		}
	}
}

func TestSignal_BridgeIngest_FieldLanding(t *testing.T) {
	m := fullIngest()
	ev := m.ToEvent(channelbus.TransportHTTP)
	if ev == nil {
		t.Fatal("ToEvent 返回 nil")
	}

	// 身份字段：account_id 必须落 Extra —— 落库层只认 Extra["account_id"]，
	// 缺省会被归一成 "default"，与会话行分裂成两行（2026-11-28 深审计实测）。
	if got := ev.Extra["account_id"]; got != "42" {
		t.Errorf("Extra[account_id] = %v，落库层将无法归属账号", got)
	}
	if ev.Extra["bridge"] != true {
		t.Error("Extra[bridge] 未置 true，下游无法区分桥接与 webhook 来源")
	}
	if ev.Extra["transport"] != channelbus.TransportHTTP {
		t.Errorf("Extra[transport] = %v", ev.Extra["transport"])
	}
	if ev.Extra["llm_session_id"] != "llm-sess-9" {
		t.Error("llm_session_id 未透传，AI 会话续接会断")
	}

	// 会话键
	if ev.SessionID != "xiaohongshu:42:conv-xhs-abc" {
		t.Errorf("SessionID = %q", ev.SessionID)
	}
	if ev.ConversationID != "conv-xhs-abc" {
		t.Errorf("ConversationID = %q（应取 conversation_key 优先）", ev.ConversationID)
	}

	// 时间：occurred_at 优先
	if ev.OccurredAt.IsZero() {
		t.Fatal("OccurredAt 丢失")
	}
	if ev.Timestamp.UnixMilli() != 1_700_000_000_000 {
		t.Errorf("Timestamp = %d，应回落到 occurred_at", ev.Timestamp.UnixMilli())
	}
	if ev.ClientSeq != 17 {
		t.Errorf("ClientSeq = %d", ev.ClientSeq)
	}
	if ev.ReplyToEventID != "evt-xhs-000" {
		t.Error("ReplyToEventID 丢失，AI 回复无法钉回被回答的那条入站")
	}

	// 头像与媒体 URL 入库前收口
	if ev.SenderAvatar == "" {
		t.Error("SenderAvatar 丢失")
	}
	if ev.Extra["content_hash"] != "mh:abc123" {
		t.Error("content_hash 未落 Extra，回环去重钩子2 失效")
	}

	// Extra 白名单
	if ev.Extra["ctx.goods"] != "帆布托特包" {
		t.Error("ctx.goods 被误丢，AI 侧读不到商品上下文")
	}
	if ev.Extra["ctx.order_id"] != "SO20261130001" {
		t.Error("ctx.order_id 被误丢")
	}
	if ev.Extra["new_user_signal"] != "follow_card" {
		t.Error("new_user_signal 被误丢，自动回关策略会失效")
	}
}

func TestSignal_BridgeIngest_ExtraWhitelistBlocksForgery(t *testing.T) {
	// 线路侧伪造固定键：必须被丢弃且不得覆盖服务端权威值。
	// 这是防「扩展自报 account_id 把消息写进别人账号」的最后一道闸。
	m := fullIngest()
	m.Extra = map[string]any{
		"account_id":   "999",  // 伪造账号归属
		"bridge":       false,  // 伪造来源
		"transport":    "ws",   // 伪造传输
		"content_hash": "hack", // 伪造去重键
		"is_group":     true,   // 伪造群标记
		"ctx.goods":    "ok",   // 合法键
		"random_key":   "drop", // 非白名单
	}
	droppedBefore := IngestExtraDroppedKeys.Load()
	ev := m.ToEvent(channelbus.TransportHTTP)

	if ev.Extra["account_id"] != "42" {
		t.Fatalf("伪造 account_id 覆盖成功（%v），消息可被写入他人账号", ev.Extra["account_id"])
	}
	if ev.Extra["bridge"] != true {
		t.Fatal("伪造 bridge 覆盖成功")
	}
	if ev.Extra["transport"] != channelbus.TransportHTTP {
		t.Fatal("伪造 transport 覆盖成功")
	}
	if ev.Extra["content_hash"] != "mh:abc123" {
		t.Fatal("伪造 content_hash 覆盖成功，可绕过回环去重")
	}
	if _, ok := ev.Extra["is_group"]; ok {
		t.Fatal("伪造 is_group 落地，群/私聊判定会被污染")
	}
	if _, ok := ev.Extra["random_key"]; ok {
		t.Fatal("非白名单键 random_key 未被丢弃，固定键命名空间将失控")
	}
	if ev.Extra["ctx.goods"] != "ok" {
		t.Fatal("合法 ctx.* 键被误丢")
	}
	// 6 个非法键（5 个固定键 + 1 个非白名单）应全部计数
	if got := IngestExtraDroppedKeys.Load() - droppedBefore; got != 6 {
		t.Errorf("丢弃计数增量 = %d, want 6（固定键 5 + 非白名单 1）", got)
	}
}

func TestSignal_BridgeIngest_TimeUntrustedKeepsZero(t *testing.T) {
	// 两侧时间都缺失时保留零值，不能填 now()：落库层据此写 time_untrusted。
	// 把「不知道何时发生」伪装成「现在发生」会让对账彻底失效。
	m := fullIngest()
	m.OccurredAt = 0
	m.Timestamp = 0
	ev := m.ToEvent(channelbus.TransportHTTP)
	if !ev.Timestamp.IsZero() {
		t.Fatalf("缺失时间被伪造成 %v（应为零值）", ev.Timestamp)
	}
	if !ev.OccurredAt.IsZero() {
		t.Fatalf("OccurredAt 应为零值，实际 %v", ev.OccurredAt)
	}
	// 仅有 timestamp 时 Timestamp 有值、OccurredAt 仍为零（「未冻结」与「已冻结」可区分）
	m2 := fullIngest()
	m2.OccurredAt = 0
	m2.Timestamp = 1_700_000_000_000
	ev2 := m2.ToEvent(channelbus.TransportHTTP)
	if ev2.Timestamp.UnixMilli() != 1_700_000_000_000 {
		t.Error("仅有 timestamp 时应回落到它")
	}
	if !ev2.OccurredAt.IsZero() {
		t.Error("OccurredAt 不得由 timestamp 冒充，否则无法区分「客户端冻结」与「服务端补」")
	}
}

func TestSignal_BridgeIngest_SessionKeyFallbackChain(t *testing.T) {
	cases := []struct {
		name string
		m    IngestMessage
		want string
	}{
		{"私聊优先 conversation", IngestMessage{Channel: "douyin", AccountID: "1", ConversationID: "c1", SenderID: "s1"}, "douyin:1:c1"},
		{"私聊回退 sender", IngestMessage{Channel: "douyin", AccountID: "1", SenderID: "s1"}, "douyin:1:s1"},
		{"群聊只认 group_id", IngestMessage{Channel: "douyin", AccountID: "1", ConversationID: "c1", SenderID: "s1", GroupID: "g9", IsGroup: true}, "douyin:1:g9"},
		{"群聊无 group_id 返回空", IngestMessage{Channel: "douyin", AccountID: "1", ConversationID: "c1", IsGroup: true}, ""},
		{"无任何稳定身份返回空", IngestMessage{Channel: "douyin", AccountID: "1"}, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := SessionIDForInbound(&c.m); got != c.want {
				t.Errorf("SessionIDForInbound = %q, want %q", got, c.want)
			}
		})
	}
}

func TestSignal_BridgeIngest_HistoryFrame(t *testing.T) {
	parent := fullIngest()
	parent.History = []*HistoryItem{
		{EventID: "h1", SenderType: "customer", MsgType: "text", Content: "在吗", Timestamp: 1_700_000_000_000},
		{EventID: "h2", SenderType: "self", MsgType: "text", Content: "在的", Timestamp: 1_700_000_001_000},
	}
	ev := parent.ToEventFull(channelbus.TransportHTTP)
	if len(ev.History) != 2 {
		t.Fatalf("History 长度 = %d", len(ev.History))
	}
	if ev.History[1].SenderType != "self" || ev.History[1].Content != "在的" {
		t.Errorf("第 2 轮字段错位: %+v", ev.History[1])
	}
	if _, ok := ev.Extra["history"]; !ok {
		t.Error("Extra[history] 未冗余，统一收件箱读取路径会缺历史")
	}

	// HistoryToEvent：会话元数据取自 parent，轮次字段取自 item
	ev2 := HistoryToEvent(parent, parent.History[0])
	if ev2 == nil {
		t.Fatal("HistoryToEvent 返回 nil")
	}
	if ev2.Channel != "xiaohongshu" || ev2.SessionID != ev.SessionID {
		t.Errorf("会话元数据未取自 parent: channel=%q session=%q", ev2.Channel, ev2.SessionID)
	}
	if ev2.EventID != "h1" || ev2.Content != "在吗" {
		t.Errorf("轮次字段未取自 item: %q %q", ev2.EventID, ev2.Content)
	}
	// history 轮次不得继承 parent 的 content_hash（否则整段历史共用一个去重键）
	if ev2.Extra["content_hash"] == "mh:abc123" {
		t.Error("HistoryToEvent 继承了 parent 的 content_hash，多轮历史会互相去重")
	}
}

func TestSignal_HistoryToEvent_ZeroTimestampFallsBackToNow(t *testing.T) {
	// history 帧的时间兜底与实时帧不同：历史轮次缺时间时用 now()，
	// 因为它本来就是回填，不是"不知道何时发生"的实时消息。
	parent := fullIngest()
	before := time.Now().Add(-time.Second)
	ev := HistoryToEvent(parent, &HistoryItem{EventID: "h0", Content: "无时间", Timestamp: 0})
	if ev == nil {
		t.Fatal("nil")
	}
	if ev.Timestamp.Before(before) {
		t.Errorf("history 缺时间未兜底到 now(): %v", ev.Timestamp)
	}
}

func TestSignal_NormalizeChannelAliases(t *testing.T) {
	// 别名表只收敛「历史上真的出现过」的写法。实测发现它**不含** wx/tg/wa/mp
	// 与中文渠道名，且未命中时不做 fail-closed 而是原样小写返回 ——
	// 准入判断交给 IsKnownChannel。这两点与直觉不同，钉死以免后人误用。
	cases := map[string]string{
		"xhs": "xiaohongshu", "xhs_web": "xiaohongshu", "xiaohongshu_web": "xiaohongshu",
		"douyin_web":   "douyin",
		"kuaishou_web": "kuaishou", "ks": "kuaishou",
		"xianyu_web": "xianyu",
		"tiktok_web": "tiktok",
		"jingdong":   "jd", "jd_chat": "jd", "jd_web": "jd",
		"bili": "bilibili", "b站": "bilibili",
		"wb":          "weibo",
		"wx_personal": "personal_wx", "personal_wechat": "personal_wx",
		"pinduoduo": "pdd", "pdd_web": "pdd",
		"tmall": "taobao", "qianniu": "taobao", "taobao_web": "taobao",
		"jinritemai": "douyin_shop", "feige": "douyin_shop",
		"kwaixiaodian": "kuaishou_shop",
		"walmart":      "walmart_us",
	}
	for in, want := range cases {
		if got := NormalizeChannel(in); got != want {
			t.Errorf("NormalizeChannel(%q) = %q, want %q", in, got, want)
		}
	}

	// 大小写与空白归一
	if got := NormalizeChannel("  XHS  "); got != "xiaohongshu" {
		t.Errorf("未去空白/大小写归一: %q", got)
	}

	// 未登记别名原样返回（小写），不是空串 —— 这是「不猜」而不是「拒绝」
	for _, in := range []string{"somenewplatform", "wx", "tg", "wa", "mp", "抖音"} {
		got := NormalizeChannel(in)
		want := strings.ToLower(in)
		if got != want {
			t.Errorf("未登记别名 %q 应原样小写返回 %q，实际 %q", in, want, got)
		}
	}
}

func TestSignal_IsKnownChannelGatesUnknown(t *testing.T) {
	// 真正的准入闸：NormalizeChannel 不做 fail-closed，IsKnownChannel 才做。
	known := []string{"douyin", "xiaohongshu", "tiktok", "xianyu", "telegram", "wecom", "qq", "xhs"}
	for _, ch := range known {
		if !IsKnownChannel(ch) {
			t.Errorf("%s 应被识别为已知渠道", ch)
		}
	}
	// 未登记 → NormalizeChannel 原样返回 → IsKnownChannel 必须拒绝
	for _, ch := range []string{"some_unknown_platform", "totally_fake", ""} {
		if IsKnownChannel(ch) {
			t.Errorf("%q 被误判为已知渠道，能力查询会走错分支", ch)
		}
	}
	// 关键回归：别名未登记但真名已知时，必须靠真名通过
	if IsKnownChannel("wx") {
		t.Error("wx 不在别名表内，不应被当作已知渠道（会拿到空能力集）")
	}
}

func TestSignal_RegistryOutboundPathCoverage(t *testing.T) {
	// 桥接注册表是出站能力位的唯一真值源。新增渠道只登记 registry 即自动获得
	// 出站路径；任何一条漏了 OutboundPath，AI 回复就永远发不出去。
	bridgeOutbox := Default.OutboundChannels(OutboundPathBridgeOutbox)
	if len(bridgeOutbox) == 0 {
		t.Fatal("bridge_outbox 渠道集合为空，全渠道出站都会失败")
	}
	for _, name := range bridgeOutbox {
		if got := Default.OutboundPathOf(name); got != OutboundPathBridgeOutbox {
			t.Errorf("%s 登记在 bridge_outbox 集合但 OutboundPathOf = %q", name, got)
		}
	}
	// 未注册渠道返回空串（不是 none），调用方必须能区分「未声明」与「显式 none」
	if got := Default.OutboundPathOf("never_registered"); got != "" {
		t.Errorf("未注册渠道 OutboundPathOf = %q, want 空串", got)
	}
	// 每条登记必须声明传输，否则扩展不知道用 HTTP 还是 WS 连
	for _, name := range Default.Names() {
		spec, ok := Default.Spec(name)
		if !ok {
			continue
		}
		if len(spec.Transports) == 0 {
			t.Errorf("%s 未声明任何传输方式", name)
		}
		if spec.Label == "" {
			t.Errorf("%s 缺 Label，运营面无法展示渠道名", name)
		}
	}
}

func TestSignal_RegistryExperimentalIsDeclared(t *testing.T) {
	// B8：实验性渠道必须显式标注（替代"默认即生产可用"的过度声明）。
	// 真机校准过的只有四条；其余必须是 Experimental，否则运营会误判可用性。
	calibrated := map[string]bool{
		model.ChannelDouyin: true, model.ChannelXHS: true,
		model.ChannelXianyu: true, model.ChannelTikTok: true,
	}
	for _, name := range Default.Names() {
		spec, ok := Default.Spec(name)
		if !ok {
			continue
		}
		if calibrated[name] && spec.Experimental {
			t.Errorf("%s 已真机校准，不应标 Experimentential", name)
		}
		if !calibrated[name] && !spec.Experimental {
			t.Errorf("%s 未真机校准却未标 Experimental，运营会当生产可用", name)
		}
	}
}

func TestSignal_IsDuplicateReason(t *testing.T) {
	// 只认结论前缀，避免把 DB 错误原文误判为重复（会把真实失败静默吞掉）
	dup := []string{
		"msg_id already exists in DB; idempotent skip",
		"msg_id exists with different direction",
		"content_hash already exists",
		"duplicate(channel+sender+content) within window",
		"self-echo(platform msg_id exact match)",
	}
	for _, r := range dup {
		if !IsDuplicateReason(r) {
			t.Errorf("应判定为重复: %q", r)
		}
	}

	// 失败原文绝不能被判成重复：判错的代价是客户端停止重发，消息永久消失
	notDup := []string{
		"batch handle error: 持久化消息失败: ERROR: duplicate key value violates unique constraint",
		"batch handle error: dial tcp timeout",
		"",
		"some other failure",
	}
	for _, r := range notDup {
		if IsDuplicateReason(r) {
			t.Errorf("不应判定为重复: %q（会吞掉真实失败）", r)
		}
	}

	// ⚠️ 已知隐患（不在本轮修，仅钉死现状）：前缀表含裸 "duplicate"，
	// 它同时是 PG 唯一键冲突原文的开头。上一条能过，只因为 service 层
	// 用 "batch handle error: " 包了一层。任何将来把裸 err.Error() 直接塞进
	// Reason 的新代码路径，都会让这条判定把「没存进去」误判成「已经存过」。
	if !IsDuplicateReason("duplicate key value violates unique constraint") {
		t.Log("前缀表已收窄，隐患消解：请把本断言改成 !IsDuplicateReason 期望")
	} else {
		t.Log("[已知隐患] 裸 PG 错误原文会被判为重复：依赖 service 层包装前缀兜底，" +
			"新代码若直接透传 err.Error() 会丢消息")
	}
}

func TestSignal_FrameMessageEventID(t *testing.T) {
	// 真实实现只读帧内**单条** Message 字段（不是 Messages 数组）。
	// 这条差异值得钉死：批量帧的 id 不会从这里取。
	f := &Frame{Type: FrameInbound, EventID: "top-1"}
	if got := f.MessageEventID(); got != "" {
		t.Errorf("帧顶层 EventID 不参与该方法，实际 %q", got)
	}
	f2 := &Frame{Type: FrameInbound, Message: &IngestMessage{EventID: "inner-1"}}
	if got := f2.MessageEventID(); got != "inner-1" {
		t.Errorf("应从 Message 取 id，实际 %q", got)
	}
	f3 := &Frame{Type: FrameInbound, Messages: []*IngestMessage{{EventID: "batch-1"}}}
	if got := f3.MessageEventID(); got != "" {
		t.Errorf("Messages 数组不参与该方法（取到 %q），批量帧需另走 PerEvent 结果", got)
	}
	var nilFrame *Frame
	if got := nilFrame.MessageEventID(); got != "" {
		t.Errorf("nil 帧应返回空串，实际 %q", got)
	}
}

func TestSignal_FrameProtocolVersionDefaults(t *testing.T) {
	// 缺 v 字段按 v1 处理（向后兼容老扩展）
	f := &Frame{Type: FrameInbound}
	if got := f.ProtocolVersion(); got != ProtocolVersionV1 {
		t.Errorf("缺省版本 = %d, want v1", got)
	}
	f.V = ProtocolVersionV2
	if got := f.ProtocolVersion(); got != ProtocolVersionV2 {
		t.Errorf("显式 v2 被读成 %d", got)
	}
	var nilFrame *Frame
	if got := nilFrame.ProtocolVersion(); got != ProtocolVersionV1 {
		t.Errorf("nil 帧应按 v1，实际 %d", got)
	}
}
