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
		name      string
		direction string
		want      string
	}{
		{name: "出站历史已发送", direction: "outbound", want: "delivered"},
		{name: "入站历史已收到", direction: "inbound", want: "received"},
	}

	for i, tc := range cases {
		ev := &model.MessageEvent{
			Channel:        model.ChannelDouyin,
			SenderID:       "cust-1",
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
