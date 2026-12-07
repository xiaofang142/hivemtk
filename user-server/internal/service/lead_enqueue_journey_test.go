package service

import (
	"testing"

	"hivemtk-user/internal/model"
)

func TestEnqueue_QueueFullDoesNotBlockOrPanic(t *testing.T) {
	svc := &Service{queue: make(chan *model.MessageHub, 1)}
	hub := &model.MessageHub{ID: 1, TenantID: 7, Direction: "inbound", Content: "求购帐篷"}

	svc.Enqueue(hub)
	if len(svc.queue) != 1 {
		t.Fatalf("容量 1 的队列应放入 1 条，实际 %d", len(svc.queue))
	}

	svc.Enqueue(&model.MessageHub{ID: 2, TenantID: 7, Direction: "inbound", Content: "再问一次"})
	if len(svc.queue) != 1 {
		t.Fatalf("队列满时应丢弃而非扩容，实际 %d", len(svc.queue))
	}
}

func TestEnqueue_RejectsNonEligibleMessages(t *testing.T) {
	svc := &Service{queue: make(chan *model.MessageHub, 4)}
	cases := []*model.MessageHub{
		nil,
		{ID: 0, TenantID: 7, Direction: "inbound", Content: "没有主键"},
		{ID: 1, TenantID: 0, Direction: "inbound", Content: "没有租户"},
		{ID: 1, TenantID: 7, Direction: "outbound", Content: "自己发的"},
		{ID: 1, TenantID: 7, Direction: "inbound", IsAIReply: true, Content: "AI 回复"},
		{ID: 1, TenantID: 7, Direction: "inbound", Content: "   "},
	}
	for i, hub := range cases {
		svc.Enqueue(hub)
		if len(svc.queue) != 0 {
			t.Fatalf("第 %d 个用例不应入队，队列长度 %d", i, len(svc.queue))
		}
	}

	svc.Enqueue(&model.MessageHub{ID: 1, TenantID: 7, Direction: "inbound", Content: "求购"})
	if len(svc.queue) != 1 {
		t.Fatalf("合格消息应入队，实际 %d", len(svc.queue))
	}
}
