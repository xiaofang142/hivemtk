package service

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	"hivemtk-user/internal/model"
)

// TestDispatchAIGenerationInOrder 同一会话内乱序到达的生成任务必须按 client_seq 升序执行。
func TestDispatchAIGenerationInOrder(t *testing.T) {
	seq := int64(2)
	hub := &model.MessageHub{
		Platform:       "qq",
		AccountID:      "11",
		ConversationID: fmt.Sprintf("order-test-%d", time.Now().UnixNano()),
		ClientSeq:      &seq,
	}

	var mu sync.Mutex
	var got []int64
	done := make(chan struct{}, 3)
	makeRun := func(n int64) func() {
		return func() {
			mu.Lock()
			got = append(got, n)
			mu.Unlock()
			done <- struct{}{}
		}
	}

	// 故意按 2,1,3 入队，验证worker按序号升序执行。
	dispatchAIGenerationInOrder(context.Background(), hub, makeRun(2))
	one := int64(1)
	hubOne := *hub
	hubOne.ClientSeq = &one
	dispatchAIGenerationInOrder(context.Background(), &hubOne, makeRun(1))
	three := int64(3)
	hubThree := *hub
	hubThree.ClientSeq = &three
	dispatchAIGenerationInOrder(context.Background(), &hubThree, makeRun(3))

	for i := 0; i < 3; i++ {
		select {
		case <-done:
		case <-time.After(3 * time.Second):
			t.Fatal("有序生成任务超时未执行")
		}
	}
	mu.Lock()
	defer mu.Unlock()
	for i, want := range []int64{1, 2, 3} {
		if got[i] != want {
			t.Fatalf("生成顺序应为 1,2,3，got %v", got)
		}
	}
}
