package channelgw

import "testing"

func TestSagexTickerSender(t *testing.T) {
	cases := map[string]string{
		"成都单纯圈子群(100条以上新消息): 缘来缘去: @喊哥就算了": "缘来缘去",
		"[8165条]🇨: ？": "🇨",
		"意大利泡: 在吗":    "意大利泡",
		"没有发送者":       "",
	}
	for ticker, want := range cases {
		if got := sagexTickerSender(ticker); got != want {
			t.Errorf("sagexTickerSender(%q)=%q want %q", ticker, got, want)
		}
	}
}

func TestCleanSagexTitle(t *testing.T) {
	if got := cleanSagexTitle("成都单纯圈子群(100条以上新消息)"); got != "成都单纯圈子群" {
		t.Errorf("got %q", got)
	}
	if got := cleanSagexTitle("普通群(3)"); got != "普通群(3)" {
		t.Errorf("非消息后缀不应改写: %q", got)
	}
}

func TestIngestMessage_ToEvent_FillsSagexPeerAndSender(t *testing.T) {
	m := &IngestMessage{
		EventID:        "evt-1",
		Channel:        "personal_wx",
		AccountID:      "10",
		ConversationID: "hash-conv",
		SenderType:     "customer",
		Content:        "[动画表情]",
		IsGroup:        true,
		Extra: map[string]any{
			"raw_event": map[string]any{
				"conversation": map[string]any{
					"title": "成都非正常人类精神研究院(100条以上新消息)",
				},
				"raw_notification": map[string]any{
					"ticker_text": "成都非正常人类精神研究院(100条以上新消息): 意大利泡: [动画表情]",
				},
			},
		},
	}
	ev := m.ToEvent("http")
	if ev == nil {
		t.Fatal("nil event")
	}
	if ev.SenderName != "意大利泡" {
		t.Errorf("sender=%q", ev.SenderName)
	}
	if got := ev.Extra["ctx.peer_name"]; got != "成都非正常人类精神研究院" {
		t.Errorf("peer=%v", got)
	}
}

func TestIngestMessage_ToEvent_DirectKeepsNoPeer(t *testing.T) {
	m := &IngestMessage{
		EventID:        "evt-2",
		Channel:        "personal_wx",
		AccountID:      "10",
		ConversationID: "direct-conv",
		SenderType:     "customer",
		Content:        "你好",
		Extra: map[string]any{
			"raw_event": map[string]any{
				"conversation": map[string]any{"title": "张三"},
			},
		},
	}
	ev := m.ToEvent("http")
	if ev == nil {
		t.Fatal("nil event")
	}
	if _, ok := ev.Extra["ctx.peer_name"]; ok {
		t.Errorf("私聊不应写群展示名: %v", ev.Extra["ctx.peer_name"])
	}
}

func TestIngestMessage_ToEvent_InfersGroupFromSagexConversationType(t *testing.T) {
	m := &IngestMessage{
		EventID:        "evt-group-type",
		Channel:        "personal_wx",
		AccountID:      "10",
		ConversationID: "hash-group",
		SenderType:     "customer",
		Content:        "有人吗",
		Extra: map[string]any{
			"raw_event": map[string]any{
				"conversation": map[string]any{"type": "group", "title": "测试群(20条新消息)"},
			},
		},
	}
	ev := m.ToEvent("http")
	if ev == nil {
		t.Fatal("nil event")
	}
	if !ev.IsGroup || ev.GroupID != "hash-group" {
		t.Fatalf("group inference failed: is_group=%v group_id=%q", ev.IsGroup, ev.GroupID)
	}
	if got := ev.Extra["ctx.peer_name"]; got != "测试群" {
		t.Errorf("peer=%v", got)
	}
	if got := ev.Extra["group_name"]; got != "测试群" {
		t.Errorf("group_name=%v", got)
	}
}

func TestIngestMessage_ToEvent_InfersGroupFromUnknownTypeSenderMismatch(t *testing.T) {
	m := &IngestMessage{
		EventID:        "evt-unknown-group",
		Channel:        "personal_qq",
		AccountID:      "10",
		ConversationID: "hash-unknown",
		SenderName:     "意大利泡",
		SenderType:     "customer",
		Content:        "今晚喝酒",
		Extra: map[string]any{
			"raw_event": map[string]any{
				"conversation": map[string]any{"type": "unknown", "title": "成都成华姐妹喝酒群(100条以上新消息)"},
				"message":      map[string]any{"sender": "意大利泡"},
			},
		},
	}
	ev := m.ToEvent("http")
	if ev == nil {
		t.Fatal("nil event")
	}
	if !ev.IsGroup || ev.GroupID != "hash-unknown" {
		t.Fatalf("unknown group inference failed: is_group=%v group_id=%q", ev.IsGroup, ev.GroupID)
	}
	if got := ev.Extra["group_name"]; got != "成都成华姐妹喝酒群" {
		t.Errorf("group_name=%v", got)
	}
	if got := ev.Extra["ctx.peer_name"]; got != "成都成华姐妹喝酒群" {
		t.Errorf("peer=%v", got)
	}
}

func TestIngestMessage_ToEvent_UnknownTypeDirectWhenSenderEqualsTitle(t *testing.T) {
	m := &IngestMessage{
		EventID:        "evt-unknown-direct",
		Channel:        "personal_qq",
		AccountID:      "10",
		ConversationID: "hash-direct",
		SenderName:     "张三",
		SenderType:     "customer",
		Content:        "在吗",
		Extra: map[string]any{
			"raw_event": map[string]any{
				"conversation": map[string]any{"type": "unknown", "title": "张三"},
				"message":      map[string]any{"sender": "张三"},
			},
		},
	}
	ev := m.ToEvent("http")
	if ev == nil {
		t.Fatal("nil event")
	}
	if ev.IsGroup {
		t.Fatalf("direct unknown misclassified as group: %+v", ev.Extra)
	}
	if _, ok := ev.Extra["group_name"]; ok {
		t.Errorf("direct must not carry group_name: %v", ev.Extra["group_name"])
	}
	if _, ok := ev.Extra["ctx.peer_name"]; ok {
		t.Errorf("direct must not carry peer_name: %v", ev.Extra["ctx.peer_name"])
	}
}

func TestIngestMessage_ToEvent_GroupNameFieldInfersGroupAndCleans(t *testing.T) {
	m := &IngestMessage{
		EventID:        "evt-group-name-field",
		Channel:        "personal_qq",
		AccountID:      "10",
		ConversationID: "hash-named",
		SenderName:     "李四",
		SenderType:     "customer",
		Content:        "集合",
		GroupName:      "喝酒的来(3条新消息)",
	}
	ev := m.ToEvent("http")
	if ev == nil {
		t.Fatal("nil event")
	}
	if !ev.IsGroup || ev.GroupID != "hash-named" {
		t.Fatalf("group name field inference failed: is_group=%v group_id=%q", ev.IsGroup, ev.GroupID)
	}
	if got := ev.Extra["group_name"]; got != "喝酒的来" {
		t.Errorf("group_name=%v", got)
	}
	if got := ev.Extra["ctx.peer_name"]; got != "喝酒的来" {
		t.Errorf("peer=%v", got)
	}
}
