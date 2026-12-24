package service

import (
	"context"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/pkg/testutil/inboundfixture"
)

// 历史帧是平台已发生的事实，不能落成待发送队列：出站应为 delivered，
// 入站应为 received；否则扩展开机回放历史会把客户消息/旧回复重新发出去。
func TestPersistBridgeHistory_StatusReflectsObservedDelivery(t *testing.T) {
	db := inboundfixture.NewTestDBOrSkip(t)
	svc := NewInboxIngressService()
	ctx := context.Background()

	base := time.Now().Add(-time.Hour)
	cases := []struct {
		name       string
		direction  string
		senderType string
		want       string
	}{
		{name: "出站历史已发送", direction: "outbound", senderType: "self", want: "delivered"},
		{name: "入站历史已收到", direction: "inbound", senderType: "customer", want: "received"},
	}

	for i, tc := range cases {
		ev := &model.MessageEvent{
			GroupCode:      model.ChannelDouyin,
			SenderID:       "cust-1",
			SenderType:     tc.senderType,
			Content:        tc.name,
			EventID:        "hist-status-" + tc.direction,
			ConversationID: "conv-hist-status",
			MsgType:        "text",
			Timestamp:      base.Add(time.Duration(i) * time.Minute),
			Extra:          map[string]any{"account_id": "12"},
		}
		if err := svc.PersistBridgeHistory(ctx, ev, tc.direction); err != nil {
			t.Fatalf("%s: PersistBridgeHistory: %v", tc.name, err)
		}
		var row model.MessageHub
		if err := db.Where("msg_id = ?", ev.EventID).First(&row).Error; err != nil {
			t.Fatalf("%s: 读取落库行: %v", tc.name, err)
		}
		if row.Status != tc.want {
			t.Fatalf("%s: status=%q, want %q（历史帧不得进入待发送队列）", tc.name, row.Status, tc.want)
		}
	}
}

// 旧客户端曾把客户消息回放成 outbound；同一 msg_id 后续带可信方向重报时必须修正，
// 否则错误行会永久留在收件箱并进入 AI 上下文。
func TestPersistBridgeHistory_CorrectsDirectionOnRepeat(t *testing.T) {
	db := testutil.NewTestDBOrSkip(t, &model.MessageHub{})
	svc := NewInboxIngressService()
	ctx := context.Background()
	ev := &model.MessageEvent{
		GroupCode:      model.ChannelDouyin,
		SenderID:       "peer-1",
		SenderType:     "customer",
		Content:        "内容太多了，简短一点",
		EventID:        "hist-correct-1",
		ConversationID: "conv-hist-correct",
		MsgType:        "text",
		Timestamp:      time.Now().Add(-time.Hour),
		Extra:          map[string]any{"account_id": "12"},
	}
	if err := db.Create(&model.MessageHub{
		MsgID:          ev.EventID,
		GroupCode:      ev.GroupCode,
		AccountID:      "12",
		Direction:      "outbound",
		Status:         "delivered",
		MsgType:        "text",
		ConversationID: ev.ConversationID,
		Content:        ev.Content,
		Extra:          map[string]any{"sender_type": "unknown"},
	}).Error; err != nil {
		t.Fatal(err)
	}

	ev.SenderName = "做点吃的也不是很难啊"
	if err := svc.PersistBridgeHistory(ctx, ev, "inbound"); err != nil {
		t.Fatal(err)
	}

	var row model.MessageHub
	if err := db.Where("msg_id = ?", ev.EventID).First(&row).Error; err != nil {
		t.Fatal(err)
	}
	if row.Direction != "inbound" || row.SenderName != "做点吃的也不是很难啊" {
		t.Fatalf("direction=%q sender_name=%q，期望 inbound/做点吃的也不是很难啊", row.Direction, row.SenderName)
	}
}

func TestPersistBridgeHistory_CorrectsSelfLoopToOutbound(t *testing.T) {
	db := testutil.NewTestDBOrSkip(t, &model.MessageHub{})
	svc := NewInboxIngressService()
	ctx := context.Background()
	ev := &model.MessageEvent{
		GroupCode:      model.ChannelXHS,
		SenderID:       "self-account",
		SenderType:     "self",
		Content:        "您好，系统正在为您处理该业务",
		EventID:        "hist-self-1",
		ConversationID: "conv-hist-self",
		MsgType:        "text",
		Timestamp:      time.Now().Add(-time.Hour),
		Extra:          map[string]any{"account_id": "13", "direction_observed": "self"},
	}
	if err := db.Create(&model.MessageHub{
		MsgID:          ev.EventID,
		GroupCode:      ev.GroupCode,
		AccountID:      "13",
		Direction:      "inbound",
		Status:         "received",
		MsgType:        "text",
		ConversationID: ev.ConversationID,
		Content:        ev.Content,
		Extra:          map[string]any{"sender_type": "unknown"},
	}).Error; err != nil {
		t.Fatal(err)
	}

	if err := svc.PersistBridgeHistory(ctx, ev, "outbound"); err != nil {
		t.Fatal(err)
	}

	var row model.MessageHub
	if err := db.Where("msg_id = ?", ev.EventID).First(&row).Error; err != nil {
		t.Fatal(err)
	}
	senderType, _ := row.Extra["sender_type"].(string)
	if row.Direction != "outbound" || senderType != "self" {
		t.Fatalf("direction=%q sender_type=%q，期望 outbound/self", row.Direction, senderType)
	}
}

func TestPersistBridgeHistory_SkipsDirectionConflict(t *testing.T) {
	db := testutil.NewTestDBOrSkip(t, &model.MessageHub{})
	svc := NewInboxIngressService()
	ctx := context.Background()

	cases := []struct {
		name       string
		direction  string
		senderType string
	}{
		{name: "方向未知", direction: "unknown", senderType: ""},
		{name: "客户却被标出站", direction: "outbound", senderType: "customer"},
		{name: "自己却被标入站", direction: "inbound", senderType: "self"},
	}
	for i, tc := range cases {
		ev := &model.MessageEvent{
			GroupCode:      model.ChannelDouyin,
			SenderID:       "cust-1",
			SenderType:     tc.senderType,
			Content:        tc.name,
			EventID:        "hist-conflict-" + tc.name,
			ConversationID: "conv-hist-conflict",
			MsgType:        "text",
			Timestamp:      time.Now().Add(-time.Duration(i) * time.Minute),
			Extra:          map[string]any{"account_id": "12"},
		}
		if err := svc.PersistBridgeHistory(ctx, ev, tc.direction); err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		var count int64
		if err := db.Model(&model.MessageHub{}).Where("msg_id = ?", ev.EventID).Count(&count).Error; err != nil {
			t.Fatalf("%s: count: %v", tc.name, err)
		}
		if count != 0 {
			t.Fatalf("%s: 冲突历史行被落库 %d 条", tc.name, count)
		}
	}
}

// 扩展把页面上我们自己的回复认成客户气泡时，会带 `mh:<hash>#<n>` 发生次数 id 上报。
// 这种 id 只能区分同方向的两句话，撞上本会话出站原文时必须按回显挡掉（生产实证：
// 小红书 159891 `mh:a0e81a5b#1` 是 9 秒前出站 159888 的原文，被存成了客户消息）。
func TestPersistBridgeHistory_SkipsOwnReplyEchoWithOccurrenceID(t *testing.T) {
	db := inboundfixture.NewTestDBOrSkip(t)
	svc := NewInboxIngressService()
	ctx := context.Background()
	conv := "conv-hist-echo-occurrence"
	reply := "当前没有在线客服，您的诉求已记录，客服上线后会第一时间回复您"
	if err := db.Create(&model.MessageHub{
		MsgID:          "xiaohongshu-out-hist-echo-1",
		GroupCode:      model.ChannelXHS,
		AccountID:      "13",
		Direction:      "outbound",
		Status:         "delivered",
		MsgType:        "text",
		ConversationID: conv,
		Content:        reply,
		SentAt:         time.Now().Add(-time.Minute),
	}).Error; err != nil {
		t.Fatal(err)
	}

	echo := &model.MessageEvent{
		GroupCode:      model.ChannelXHS,
		SenderID:       conv,
		SenderType:     "customer",
		Content:        reply,
		EventID:        "mh:a0e81a5b#1",
		ConversationID: conv,
		MsgType:        "text",
		Timestamp:      time.Now(),
		Extra:          map[string]any{"account_id": "13"},
	}
	if err := svc.PersistBridgeHistory(ctx, echo, "inbound"); err != nil {
		t.Fatal(err)
	}
	var count int64
	if err := db.Model(&model.MessageHub{}).Where("msg_id = ? AND conversation_id = ?", echo.EventID, conv).Count(&count).Error; err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatalf("出站原文的 #n 回显被存成入站 %d 条", count)
	}

	// 客户真的把同一句话说第二遍（只撞入站、不撞出站）时，#n 行照常落库。
	repeat := "好的我再看看"
	for _, id := range []string{"mh:b1b2b3b4", "mh:b1b2b3b4#1"} {
		ev := &model.MessageEvent{
			GroupCode:      model.ChannelXHS,
			SenderID:       conv,
			SenderType:     "customer",
			Content:        repeat,
			EventID:        id,
			ConversationID: conv,
			MsgType:        "text",
			Timestamp:      time.Now(),
			Extra:          map[string]any{"account_id": "13"},
		}
		if err := svc.PersistBridgeHistory(ctx, ev, "inbound"); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Model(&model.MessageHub{}).Where("conversation_id = ? AND content = ?", conv, repeat).Count(&count).Error; err != nil {
		t.Fatal(err)
	}
	if count != 2 {
		t.Fatalf("客户重复的两句话落库 %d 条，期望 2", count)
	}
}

// 方向证据为 unknown 的 customer 上报（小红书认不出方向时的默认值）不能翻转已有行的方向。
func TestPersistBridgeHistory_UnverifiedCustomerDoesNotCorrectDirection(t *testing.T) {
	db := testutil.NewTestDBOrSkip(t, &model.MessageHub{})
	svc := NewInboxIngressService()
	ctx := context.Background()
	ev := &model.MessageEvent{
		GroupCode:      model.ChannelXHS,
		SenderID:       "peer-unverified",
		SenderType:     "customer",
		Content:        "认不出方向的气泡",
		EventID:        "hist-correct-unverified",
		ConversationID: "conv-hist-correct-unverified",
		MsgType:        "text",
		Timestamp:      time.Now().Add(-time.Hour),
		Extra:          map[string]any{"account_id": "13", "direction_observed": "unknown"},
	}
	if err := db.Create(&model.MessageHub{
		MsgID:          ev.EventID,
		GroupCode:      ev.GroupCode,
		AccountID:      "13",
		Direction:      "outbound",
		Status:         "delivered",
		MsgType:        "text",
		ConversationID: ev.ConversationID,
		Content:        ev.Content,
		Extra:          map[string]any{"sender_type": "unknown"},
	}).Error; err != nil {
		t.Fatal(err)
	}
	if err := svc.PersistBridgeHistory(ctx, ev, "inbound"); err != nil {
		t.Fatal(err)
	}
	var row model.MessageHub
	if err := db.Where("msg_id = ?", ev.EventID).First(&row).Error; err != nil {
		t.Fatal(err)
	}
	if row.Direction != "outbound" {
		t.Fatalf("direction=%q，方向未验证的上报不应修正已有行", row.Direction)
	}
}

func TestPersistBridgeHistory_CorrectsSenderTypeOnSameDirection(t *testing.T) {
	db := testutil.NewTestDBOrSkip(t, &model.MessageHub{})
	svc := NewInboxIngressService()
	ctx := context.Background()
	ev := &model.MessageEvent{
		GroupCode:      model.ChannelXHS,
		SenderID:       "peer-xhs",
		SenderType:     "customer",
		SenderName:     "Libin Cui",
		Content:        "可以先回答我问题呢",
		EventID:        "hist-sender-1",
		ConversationID: "conv-xhs",
		MsgType:        "text",
		Timestamp:      time.Now().Add(-10 * time.Minute),
		Extra:          map[string]any{"account_id": "13", "direction_observed": "customer"},
	}
	if err := db.Create(&model.MessageHub{
		MsgID:          ev.EventID,
		GroupCode:      ev.GroupCode,
		AccountID:      "13",
		Direction:      "inbound",
		Status:         "received",
		MsgType:        "text",
		ConversationID: ev.ConversationID,
		Content:        ev.Content,
		Extra:          map[string]any{"sender_type": "unknown"},
	}).Error; err != nil {
		t.Fatal(err)
	}
	if err := svc.PersistBridgeHistory(ctx, ev, "inbound"); err != nil {
		t.Fatal(err)
	}
	var row model.MessageHub
	if err := db.Where("msg_id = ?", ev.EventID).First(&row).Error; err != nil {
		t.Fatal(err)
	}
	if row.Direction != "inbound" || row.SenderName != "Libin Cui" {
		t.Fatalf("direction=%q sender_name=%q", row.Direction, row.SenderName)
	}
	if got, _ := row.Extra["sender_type"].(string); got != "customer" {
		t.Fatalf("sender_type=%q, want customer", got)
	}
}
