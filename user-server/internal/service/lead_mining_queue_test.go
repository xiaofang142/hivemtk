package service

import (
	"testing"

	"hivemtk-user/internal/model"
)

// 队列满时必须挤掉最老一条，而不是丢弃新消息。
//
// 线上实测：8192 条老积压长期占满队列，新消息（7448/7449）被 Enqueue 直接丢弃，
// 恢复扫描又往同一个满队列里反复推存量，连推 20 分钟都没能把新消息送进去，
// 结果是 AI 回复有了、线索一条都产不出。enqueueFresh 保证「刚来的」一定有位子。
func TestLeadMiningEnqueueFreshEvictsOldestWhenFull(t *testing.T) {
	svc := &Service{queue: make(chan *model.MessageHub, 2)}
	svc.queue <- &model.MessageHub{ID: 1}
	svc.queue <- &model.MessageHub{ID: 2}

	svc.enqueueFresh(&model.MessageHub{ID: 999, TenantID: 18})

	first := <-svc.queue
	second := <-svc.queue
	if first.ID != 2 || second.ID != 999 {
		t.Fatalf("满队列时应挤掉最老一条（1），保留 2 与新的 999，实际 %d、%d", first.ID, second.ID)
	}
}

// 队列没满时 enqueueFresh 不能误删已有元素。
func TestLeadMiningEnqueueFreshKeepsExistingWhenNotFull(t *testing.T) {
	svc := &Service{queue: make(chan *model.MessageHub, 4)}
	svc.queue <- &model.MessageHub{ID: 1}
	svc.enqueueFresh(&model.MessageHub{ID: 2, TenantID: 18})
	if len(svc.queue) != 2 {
		t.Fatalf("未满时不得丢弃任何一条，实际队列长度 %d", len(svc.queue))
	}
}
