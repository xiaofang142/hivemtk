package channelgw

import (
	"encoding/json"
	"testing"
	"time"
)

// TestIngestMessage_ToEvent 基础字段映射 + SessionID 规则 + Extra 可观测字段。
func TestIngestMessage_ToEvent(t *testing.T) {
	now := time.Now().UnixMilli()
	m := &IngestMessage{
		EventID:        "ev-1",
		Channel:        "douyin",
		AccountID:      "acc-1",
		ConversationID: "conv-1",
		SenderID:       "user-9",
		SenderName:     "客户",
		SenderType:     "customer",
		MsgType:        "text",
		Content:        "你好",
		Timestamp:      now,
		ContentHash:    "mh:abc",
	}
	ev := m.ToEvent(string(TransportHTTP))
	if ev == nil {
		t.Fatal("ToEvent 返回 nil")
	}
	if ev.SessionID != "douyin:acc-1:conv-1" {
		t.Errorf("SessionID = %q, want douyin:acc-1:conv-1", ev.SessionID)
	}
	if ev.EventID != "ev-1" || ev.Content != "你好" || ev.SenderID != "user-9" {
		t.Errorf("基础字段映射错误: %+v", ev)
	}
	if !ev.Timestamp.Equal(time.UnixMilli(now)) {
		t.Errorf("Timestamp 未按毫秒解析: %v", ev.Timestamp)
	}
	if ev.Extra["transport"] != "http" {
		t.Errorf("Extra[transport] = %v, want http", ev.Extra["transport"])
	}
	if ev.Extra["account_id"] != "acc-1" || ev.Extra["bridge"] != true {
		t.Errorf("Extra 缺 account_id/bridge: %+v", ev.Extra)
	}
	if ev.Extra["content_hash"] != "mh:abc" {
		t.Errorf("Extra[content_hash] = %v, want mh:abc", ev.Extra["content_hash"])
	}
}

// TestIngestMessage_ToEvent_ZeroTimestamp 时间戳缺省不再伪造 now()：
// 「不知道发生时间」必须是零值，由落库层写 time_untrusted 留痕。
func TestIngestMessage_ToEvent_ZeroTimestamp(t *testing.T) {
	m := &IngestMessage{Channel: "douyin", AccountID: "a", ConversationID: "c"}
	ev := m.ToEvent("")
	if _, ok := ev.Extra["transport"]; ok {
		t.Error("transport 为空时不应写入 Extra")
	}
	if !ev.Timestamp.IsZero() {
		t.Errorf("Timestamp=0/OccurredAt=0 应保持零值，got %v", ev.Timestamp)
	}
}

// TestIngestMessage_ToEvent_NaturalOrder 客户端冻结的 occurred_at/client_seq/
// conversation_key 必须原样透传，且 conversation_key 优先作为会话标识。
func TestIngestMessage_ToEvent_NaturalOrder(t *testing.T) {
	m := &IngestMessage{
		Channel: "qq", AccountID: "11", ConversationID: "polluted-(20条新消息)",
		OccurredAt: time.Date(2026, 11, 30, 15, 46, 30, 0, time.UTC).UnixMilli(),
		Timestamp:  time.Date(2026, 11, 30, 16, 0, 0, 0, time.UTC).UnixMilli(),
		ClientSeq:  42, ConversationKey: "g:ranker_group", ReplyToEventID: "evt-41",
	}
	ev := m.ToEvent("")
	if ev.ClientSeq != 42 || ev.ConversationKey != "g:ranker_group" || ev.ReplyToEventID != "evt-41" {
		t.Errorf("自然顺序字段未透传: %+v", ev)
	}
	if ev.ConversationID != "g:ranker_group" {
		t.Errorf("conversation_key 应优先作为会话标识, got %q", ev.ConversationID)
	}
	want := time.UnixMilli(m.OccurredAt)
	if !ev.Timestamp.Equal(want) {
		t.Errorf("occurred_at 应优先于 timestamp, got %v want %v", ev.Timestamp, want)
	}
}

// TestIngestMessage_ToEvent_Group 群聊扩展字段。
func TestIngestMessage_ToEvent_Group(t *testing.T) {
	m := &IngestMessage{
		Channel: "kuaishou", AccountID: "a", ConversationID: "c",
		IsGroup: true, GroupID: "g-1", GroupName: "测试群",
	}
	ev := m.ToEvent(string(TransportHTTP))
	if !ev.IsGroup || ev.GroupID != "g-1" {
		t.Errorf("群聊字段映射错误: %+v", ev)
	}
	if ev.Extra["is_group"] != true || ev.Extra["group_id"] != "g-1" || ev.Extra["group_name"] != "测试群" {
		t.Errorf("群聊 Extra 缺失: %+v", ev.Extra)
	}
}

// TestIngestMessage_ToEvent_InfersGroupFromConversationKey 上游只带群会话 ID 时补全群语义。
func TestIngestMessage_ToEvent_InfersGroupFromConversationKey(t *testing.T) {
	cases := []struct {
		conv      string
		wantGroup bool
	}{
		{"0|com.tencent.mm|g:ranker_group", true},
		{"g:12345", true},
		{"0|com.tencent.mm|group:12345", true},
		{"0|com.tencent.mm|-1258206989|null|10291", false},
		{"groupbuy_user", false},
	}
	for _, c := range cases {
		ev := (&IngestMessage{Channel: "personal_wx", AccountID: "10", ConversationID: c.conv, SenderID: "u"}).ToEvent(string(TransportHTTP))
		if ev.IsGroup != c.wantGroup {
			t.Errorf("conv %q IsGroup = %v, want %v", c.conv, ev.IsGroup, c.wantGroup)
		}
		if c.wantGroup && ev.GroupID != c.conv {
			t.Errorf("conv %q GroupID = %q, want %q", c.conv, ev.GroupID, c.conv)
		}
		if ev.Extra["ingress_entry"] != "gateway" {
			t.Errorf("conv %q 缺 ingress_entry=gateway: %+v", c.conv, ev.Extra)
		}
	}
}

// TestIngestMessage_ToEventFull History 拷贝与 Extra 冗余。
func TestIngestMessage_ToEventFull(t *testing.T) {
	m := &IngestMessage{
		Channel: "xianyu", AccountID: "a", ConversationID: "c",
		History: []*HistoryItem{
			{EventID: "h-1", Content: "轮次1", SenderType: "customer", Timestamp: 1700000000000},
			nil,
			{EventID: "h-2", Content: "轮次2", SenderType: "self", Direction: "outbound"},
		},
	}
	ev := m.ToEventFull(string(TransportHTTP))
	if len(ev.History) != 2 {
		t.Fatalf("History 长度 = %d, want 2（nil 跳过）", len(ev.History))
	}
	if ev.History[0].EventID != "h-1" || ev.History[1].Direction != "outbound" {
		t.Errorf("History 拷贝错误: %+v", ev.History)
	}
	if _, ok := ev.Extra["history"]; !ok {
		t.Error("Extra[history] 冗余缺失")
	}

	empty := &IngestMessage{Channel: "xianyu", AccountID: "a", ConversationID: "c"}
	if full := empty.ToEventFull("http"); len(full.History) != 0 {
		t.Errorf("无 History 时不应产生历史: %+v", full.History)
	}
}

// TestHistoryToEvent 轮次字段取自 item，会话元数据取自 parent。
func TestHistoryToEvent(t *testing.T) {
	parent := &IngestMessage{
		Channel: "douyin", AccountID: "acc-1", ConversationID: "conv-1",
		SenderType: "customer", IsGroup: true, GroupID: "g-1", GroupName: "群",
		ReceiverID: "recv-parent",
	}
	it := &HistoryItem{
		EventID: "h-9", Content: "出站轮次", Direction: "outbound",
		SenderType: "self", Timestamp: 1700000000000,
	}
	ev := HistoryToEvent(parent, it)
	if ev == nil {
		t.Fatal("HistoryToEvent 返回 nil")
	}
	if ev.GroupCode != "sagex" || ev.Extra["source_channel"] != "douyin" || ev.ConversationID != "conv-1" || ev.SessionID != "douyin:acc-1:g-1" {
		t.Errorf("会话元数据应取自 parent: %+v", ev)
	}
	if ev.EventID != "h-9" || ev.Content != "出站轮次" || ev.Extra["sender_type"] != "self" {
		t.Errorf("轮次字段应取自 item: %+v", ev)
	}
	if ev.ReceiverID != "recv-parent" {
		t.Errorf("ReceiverID = %q, want recv-parent（parent 兜底）", ev.ReceiverID)
	}
	if !ev.IsGroup || ev.Extra["group_name"] != "群" {
		t.Errorf("群元数据应继承 parent: %+v", ev.Extra)
	}

	parent2 := &IngestMessage{Channel: "douyin", AccountID: "a", ConversationID: "conv-2"}
	ev2 := HistoryToEvent(parent2, &HistoryItem{Direction: "outbound"})
	if ev2.ReceiverID != "conv-2" {
		t.Errorf("出站兜底 ReceiverID = %q, want conv-2", ev2.ReceiverID)
	}

	if HistoryToEvent(nil, it) != nil || HistoryToEvent(parent, nil) != nil {
		t.Error("nil 入参应返回 nil")
	}
}

// TestIsDuplicateReason 幂等/拦截原因判定。
// 批15 起判定改成「只认结论前缀」（见 protocol.go 注释），因此原先靠子串命中的两行翻面：
//   - "skip: locked"：人工接管根本不是重复（该分支 Accepted=true 且已落库），
//     判重只是碰巧撞上了 "skip" 这个词。
//   - "record already exists"：不是任何产出方会写的结论短语；真重复走
//     "msg_id already exists…"。留在这儿只会让嗅探表重新变成"任意文案都可能命中"。
func TestIsDuplicateReason(t *testing.T) {
	cases := map[string]bool{
		"":                          false,
		"ok":                        false,
		"msg_id already exists":     true,
		"intercepted by middleware": true,
		"self echo detected":        true,
		"duplicate delivery":        true,
		"skip: locked":              false,
		"record already exists":     false,
	}
	for reason, want := range cases {
		if got := IsDuplicateReason(reason); got != want {
			t.Errorf("IsDuplicateReason(%q) = %v, want %v", reason, got, want)
		}
	}
}

// TestIngestMessage_JSONCompat 线路 JSON tag 与既有前端协议兼容（v2 请求体样例）。
func TestIngestMessage_JSONCompat(t *testing.T) {
	raw := `{
		"event_id": "ev-1", "channel": "douyin", "account_id": "acc-1",
		"conversation_id": "conv-1", "sender_id": "u-9", "sender_type": "customer",
		"msg_type": "text", "content": "hi", "timestamp": 1700000000000,
		"is_group": true, "group_id": "g-1", "content_hash": "mh:x",
		"client_source": "sagex", "source_package": "com.example.sagex",
		"history": [{"event_id": "h-1", "content": "old", "timestamp": 1700000000000}]
	}`
	var m IngestMessage
	if err := json.Unmarshal([]byte(raw), &m); err != nil {
		t.Fatalf("反序列化失败: %v", err)
	}
	if m.EventID != "ev-1" || m.ContentHash != "mh:x" || !m.IsGroup {
		t.Errorf("JSON tag 不兼容: %+v", m)
	}
	if len(m.History) != 1 || m.History[0].EventID != "h-1" {
		t.Errorf("history JSON tag 不兼容: %+v", m.History)
	}

	out, err := json.Marshal(&m)
	if err != nil {
		t.Fatalf("序列化失败: %v", err)
	}
	for _, key := range []string{`"event_id"`, `"conversation_id"`, `"content_hash"`, `"is_group"`, `"client_source":"sagex"`, `"source_package":"com.example.sagex"`} {
		if !jsonContains(string(out), key) {
			t.Errorf("序列化结果缺 %s: %s", key, out)
		}
	}
}

func TestIngestAck_JSONCompat(t *testing.T) {
	var ack IngestAck
	if err := json.Unmarshal([]byte(`{"event_id":"ev-1","status":"retry","code":"INGRESS_FAILED"}`), &ack); err != nil {
		t.Fatalf("反序列化失败: %v", err)
	}
	out, err := json.Marshal(&ack)
	if err != nil {
		t.Fatalf("序列化失败: %v", err)
	}
	if !jsonContains(string(out), `"code":"INGRESS_FAILED"`) {
		t.Errorf("序列化结果缺 ACK code: %s", out)
	}
}

func jsonContains(s, key string) bool {
	return len(s) > 0 && len(key) > 0 && indexOf(s, key) >= 0
}

func indexOf(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}

// TestBridgeSessionKey_FallsBackToSender 私聊帧缺 conversation_id 时按发送者分桶，
// 不同买家不得共用同一个会话键（否则 AI 上下文与人工接管锁跨买家串台）。
func TestBridgeSessionKey_FallsBackToSender(t *testing.T) {
	zhang := (&IngestMessage{Channel: "douyin", AccountID: "acc-1", SenderID: "uid-zhang", SenderName: "张三"}).ToEvent("http").SessionID
	li := (&IngestMessage{Channel: "douyin", AccountID: "acc-1", SenderID: "uid-li", SenderName: "李四"}).ToEvent("http").SessionID
	if zhang == "" || li == "" {
		t.Fatalf("会话键不应为空: %q / %q", zhang, li)
	}
	if zhang == li {
		t.Fatalf("同账号不同买家串进了同一个会话: %q", zhang)
	}
	if zhang != "douyin:acc-1:uid-zhang" {
		t.Fatalf("会话键应含发送者身份, got %q", zhang)
	}
}

// TestBridgeSessionKey_SenderIDOverName sender_id 优先于 sender_name（昵称可重复/可改）。
func TestBridgeSessionKey_SenderIDOverName(t *testing.T) {
	ev := (&IngestMessage{Channel: "douyin", AccountID: "acc-1", SenderID: "uid-1", SenderName: "张三"}).ToEvent("http")
	if ev.SessionID != "douyin:acc-1:uid-1" {
		t.Fatalf("应优先用 sender_id, got %q", ev.SessionID)
	}
	onlyName := (&IngestMessage{Channel: "douyin", AccountID: "acc-1", SenderName: "张三"}).ToEvent("http")
	if onlyName.SessionID != "" {
		t.Fatalf("无稳定 sender_id 时不得使用昵称派生会话键, got %q", onlyName.SessionID)
	}
}

// TestBridgeSessionKey_GroupUsesGroupID 群帧缺 conversation_id 时按群分桶：
// 同一个群的多个发言人必须留在同一个会话里。
func TestBridgeSessionKey_GroupUsesGroupID(t *testing.T) {
	a := (&IngestMessage{Channel: "xiaohongshu", AccountID: "acc-1", IsGroup: true, GroupID: "group-1", SenderID: "u1"}).ToEvent("http").SessionID
	b := (&IngestMessage{Channel: "xiaohongshu", AccountID: "acc-1", IsGroup: true, GroupID: "group-1", ConversationID: "thread-2", SenderID: "u2"}).ToEvent("http").SessionID
	c := (&IngestMessage{Channel: "xiaohongshu", AccountID: "acc-1", IsGroup: true, GroupID: "group-1", ConversationID: "thread-3", SenderID: "u3"}).ToEvent("http").SessionID
	if a != b || a != c {
		t.Fatalf("同群不同线程或发言人被拆开: %q vs %q vs %q", a, b, c)
	}
	if a != "xiaohongshu:acc-1:group-1" {
		t.Fatalf("群会话键应取 group_id, got %q", a)
	}
}

func TestIngestMessage_BusLLMSessionIDPropagates(t *testing.T) {
	m := &IngestMessage{
		Channel: "douyin", AccountID: "acc-1", ConversationID: "conv-1",
		SenderID: "uid-1", BusLLMSessionID: "bus-llm-session-1", Timestamp: 1700000000000,
	}
	ev := m.ToEvent("http")
	if ev.BusLLMSessionID != "bus-llm-session-1" {
		t.Fatalf("ToEvent 未透传 BusLLMSessionID: %q", ev.BusLLMSessionID)
	}
	if ev.Extra["llm_session_id"] != "bus-llm-session-1" {
		t.Fatalf("Extra 未透传 llm_session_id: %+v", ev.Extra)
	}
	full := m.ToEventFull("http")
	if full.BusLLMSessionID != "bus-llm-session-1" {
		t.Fatalf("ToEventFull 未透传 BusLLMSessionID: %q", full.BusLLMSessionID)
	}
	if full.Timestamp.UnixMilli() != m.Timestamp {
		t.Fatalf("原始时间戳丢失: got %d want %d", full.Timestamp.UnixMilli(), m.Timestamp)
	}
}

// TestBridgeSessionKey_ExplicitConversationWins 显式 conversation_id 时行为不变（存量键形状不得漂移）。
func TestBridgeSessionKey_ExplicitConversationWins(t *testing.T) {
	ev := (&IngestMessage{Channel: "douyin", AccountID: "acc-1", ConversationID: "conv-9", SenderID: "uid-1"}).ToEvent("http")
	if ev.SessionID != "douyin:acc-1:conv-9" {
		t.Fatalf("显式 conversation_id 应原样入键, got %q", ev.SessionID)
	}
}

// TestBridgeSessionKey_HistorySharesFrameBucket 历史帧的每一轮与帧顶层同桶：
// 同一会话的多轮（客户问 + 客服答）不能被拆成两个会话。
func TestBridgeSessionKey_HistorySharesFrameBucket(t *testing.T) {
	parent := &IngestMessage{Channel: "douyin", AccountID: "acc-1", SenderID: "uid-zhang", SenderName: "张三"}
	turn := &HistoryItem{EventID: "h-1", SenderID: "acc-bot", SenderName: "客服", Direction: "outbound"}
	if got := HistoryToEvent(parent, turn).SessionID; got != parent.ToEvent("http").SessionID {
		t.Fatalf("history 轮次与帧顶层会话键不一致: %q vs %q", got, parent.ToEvent("http").SessionID)
	}
}
