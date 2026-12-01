package service

import (
	"context"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/testutil"
)

// 历史帧是平台已发生的事实，不能落成待发送队列：出站应为 delivered，
// 入站应为 received；否则扩展开机回放历史会把客户消息/旧回复重新发出去。
func TestPersistBridgeHistory_StatusReflectsObservedDelivery(t *testing.T) {
	db := testutil.NewTestDBOrSkip(t, &model.MessageHub{})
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
			Channel:        model.ChannelDouyin,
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
		Channel:        model.ChannelDouyin,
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
		Platform:       ev.Channel,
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
			Channel:        model.ChannelDouyin,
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
