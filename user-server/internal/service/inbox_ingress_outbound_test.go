package service

import (
	"context"
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/testutil"
)

func TestInboxIngress_OutboundRoundTrip(t *testing.T) {
	db := testutil.NewTestDBOrSkip(t, &model.MessageHub{})
	svc := NewInboxIngressService()
	ctx := context.Background()

	if err := db.Create(&model.MessageHub{
		MsgID:          "ob1",
		Platform:       "douyin",
		AccountID:      "1",
		Direction:      "outbound",
		Status:         "pending",
		MsgType:        "text",
		ConversationID: "c1",
		Content:        "AI 回复",
	}).Error; err != nil {
		t.Fatalf("插入下发消息失败: %v", err)
	}

	msgs, err := svc.ListPendingOutbound(ctx, "douyin", "1")
	if err != nil {
		t.Fatalf("ListPendingOutbound 失败: %v", err)
	}
	if len(msgs) != 1 || msgs[0].MsgID != "ob1" {
		t.Fatalf("下发队列应返回 1 条 ob1, 实际 %+v", msgs)
	}

	n, err := svc.AckOutboundDelivered(ctx, "douyin", "1", []string{"ob1"})
	if err != nil {
		t.Fatalf("AckOutboundDelivered 失败: %v", err)
	}
	if n != 1 {
		t.Fatalf("ack 应标记 1 条, 实际 %d", n)
	}

	msgs2, _ := svc.ListPendingOutbound(ctx, "douyin", "1")
	if len(msgs2) != 0 {
		t.Fatalf("ack 后下发队列应清空, 实际 %d", len(msgs2))
	}
}

func TestInboxIngress_AckOutboundScopeIsolation(t *testing.T) {
	db := testutil.NewTestDBOrSkip(t, &model.MessageHub{})
	svc := NewInboxIngressService()
	ctx := context.Background()

	db.Create(&model.MessageHub{
		MsgID:          "ob2",
		Platform:       "douyin",
		AccountID:      "1",
		Direction:      "outbound",
		Status:         "pending",
		MsgType:        "text",
		ConversationID: "c1",
		Content:        "AI 回复",
	})

	n, err := svc.AckOutboundDelivered(ctx, "douyin", "2", []string{"ob2"})
	if err != nil {
		t.Fatalf("AckOutboundDelivered 失败: %v", err)
	}
	if n != 0 {
		t.Fatalf("越权 ack 不应生效, 实际 %d", n)
	}
	msgs, _ := svc.ListPendingOutbound(ctx, "douyin", "1")
	if len(msgs) != 1 {
		t.Fatalf("越权 ack 不应清除原账号消息, 实际 %d", len(msgs))
	}
}

func TestAckOutboundDeliveredDetailed_HubRepoNil(t *testing.T) {
	svc := &InboxIngressService{}
	r, err := svc.AckOutboundDeliveredDetailed(context.Background(), "douyin", "acc", []string{"m1"}, "", "delivered", nil)
	if err == nil {
		t.Fatalf("hubRepo nil 应返回 error，实际 (result=%+v, err=nil)", r)
	}
	if r != nil {
		t.Errorf("hubRepo nil 应返 nil result，实际 %+v", r)
	}
}
