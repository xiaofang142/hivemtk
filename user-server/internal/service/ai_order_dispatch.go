// ai_order_dispatch.go 同一会话的 AI 生成按客户端冻结的自然序号串行执行。
//
// 旧实现直接在 triggerSmartOrchestrator 里 go runAIGeneration：同一会话的多条消息
// 先入站的顺序即便正确，goroutine 调度 + 信号量也会让回复乱序。补报/重试场景下
// 更是如此。这里把「有序入站」转为「按会话排队、按 seq 升序执行」，并把无序号
// 的旧消息保持原有并发语义，避免影响未升级客户端。
package service

import (
	"context"
	"fmt"
	"sort"
	"sync"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/utils"
)

type aiOrderJob struct {
	seq     int64
	eventID string
	run     func()
}

type aiOrderDispatcher struct {
	mu     sync.Mutex
	queues map[string]chan aiOrderJob
}

var globalAIOrderDispatcher = &aiOrderDispatcher{queues: make(map[string]chan aiOrderJob)}

const aiOrderQueueSize = 256

// dispatchAIGenerationInOrder 把 AI 生成交给对应会话的串行 worker。
// 无 client_seq 的历史/非 SageX 消息仍走原并发路径。
func dispatchAIGenerationInOrder(ctx context.Context, hub *model.MessageHub, run func()) {
	if hub == nil || hub.ClientSeq == nil || *hub.ClientSeq <= 0 {
		utils.SafeGo(ctx, "ai-generation", func(context.Context) { run() })
		return
	}
	tid, _ := tenant.FromContext(ctx)
	key := fmt.Sprintf("%d|%s|%s|%s", tid, hub.GroupCode, hub.AccountID,
		firstNonEmpty(hub.ConversationKey, hub.ConversationID))
	globalAIOrderDispatcher.enqueue(ctx, key, aiOrderJob{
		seq: *hub.ClientSeq, eventID: hub.MsgID, run: run,
	})
}

func (d *aiOrderDispatcher) enqueue(ctx context.Context, key string, job aiOrderJob) {
	d.mu.Lock()
	ch := d.queues[key]
	if ch == nil {
		ch = make(chan aiOrderJob, aiOrderQueueSize)
		d.queues[key] = ch
		// worker 生命周期跨越单次请求：必须脱离请求 ctx，但保留租户身份，
		// 否则首个请求结束后后续同会话消息会因为 ctx 取消而被全部丢弃。
		workerCtx := tenant.BackgroundWithTenant(ctx)
		utils.SafeGo(workerCtx, "ai-order-worker:"+key, func(ctx context.Context) {
			d.worker(ctx, ch)
		})
	}
	d.mu.Unlock()

	select {
	case ch <- job:
	default:
		// 队列积压超过上限时退化为并发执行，宁可乱序也不能丢回复。
		utils.SafeGo(ctx, "ai-generation-overflow", func(context.Context) { job.run() })
	}
}

func (d *aiOrderDispatcher) worker(ctx context.Context, ch <-chan aiOrderJob) {
	for job := range ch {
		batch := []aiOrderJob{job}
	drain:
		for {
			select {
			case next := <-ch:
				batch = append(batch, next)
			default:
				break drain
			}
		}
		// 同一批内按捕获序号升序；同序号按 event_id 稳定排序。
		sort.SliceStable(batch, func(i, j int) bool {
			if batch[i].seq != batch[j].seq {
				return batch[i].seq < batch[j].seq
			}
			return batch[i].eventID < batch[j].eventID
		})
		for _, j := range batch {
			// 每轮都检查 ctx，避免租户关闭后继续生成。
			if ctx.Err() != nil {
				return
			}
			j.run()
		}
	}
}
