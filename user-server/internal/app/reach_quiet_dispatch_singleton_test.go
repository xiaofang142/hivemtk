package app

// reach_quiet_dispatch_singleton_test.go F-S040-02 回归：
// NewReachToolDepsWithAdapter 每次装配都会构造一个持久 quiet 延迟队列；修复前
// 每个实例都在 context.Background() 上 Start 一个 1s 轮询协程且没有 Stop，
// 进程内多个派发器抢同一批 reach_deferred_outbound 行，优雅停机也收不回来。
// 本文件钉住：同一 *gorm.DB 只允许一个派发器；StopReachQuietDispatchers 能把它
// 的轮询协程 join 回来。

import (
	"context"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/repository"
	"hivemtk-user/internal/service"
)

type quietDispatchNopPipeline struct{}

func (quietDispatchNopPipeline) Send(context.Context, *service.ReachSendRequest) *service.SendResponse {
	return &service.SendResponse{Success: true}
}

func TestStartReachQuietDispatch_SingletonPerDB(t *testing.T) {
	db := testutil.NewTestDB(t, &model.ReachDeferredOutbound{})
	first := service.NewPersistentQuietHoursQueue(repository.NewReachDeferredOutboundRepository(db))
	second := service.NewPersistentQuietHoursQueue(repository.NewReachDeferredOutboundRepository(db))
	sp := quietDispatchNopPipeline{}

	startReachQuietDispatch(db, first, sp)
	startReachQuietDispatch(db, second, sp)

	if !first.Running() {
		t.Fatal("首个构造应启动派发器")
	}
	if second.Running() {
		t.Fatal("重复装配不得启动第二个派发器")
	}

	reachQuietMu.Lock()
	// 登记表是进程级、按 *gorm.DB 索引；同进程其它用例的库仍可能在表里，
	// 这里只断言本 DB 的槽位。
	registered := reachQuietDispatchers[db]
	reachQuietMu.Unlock()
	if registered != first {
		t.Fatalf("同一 DB 应复用首个派发器，实际槽位=%p first=%p", registered, first)
	}

	stopCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	StopReachQuietDispatchers(stopCtx)

	if first.Running() {
		t.Fatal("StopReachQuietDispatchers 返回后派发器仍在运行")
	}
	reachQuietMu.Lock()
	registered = reachQuietDispatchers[db]
	reachQuietMu.Unlock()
	if registered != nil {
		t.Fatalf("停止后本 DB 的派发器应注销，实际 %p", registered)
	}
}

func TestPersistentQuietHoursQueue_StopJoinsWorker(t *testing.T) {
	db := testutil.NewTestDB(t, &model.ReachDeferredOutbound{})
	q := service.NewPersistentQuietHoursQueue(repository.NewReachDeferredOutboundRepository(db))
	q.Start(context.Background(), quietDispatchNopPipeline{})

	if !q.Running() {
		t.Fatal("Start 后 Running 应为 true")
	}

	stopCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := q.Stop(stopCtx); err != nil {
		t.Fatalf("Stop 应在一个 tick 内 join 协程，got %v", err)
	}
	if q.Running() {
		t.Fatal("Stop 返回后 Running 应为 false")
	}
	if err := q.Stop(context.Background()); err != nil {
		t.Fatalf("重复 Stop 应为幂等 no-op，got %v", err)
	}
}

func TestPersistentQuietHoursQueue_StartIsIdempotent(t *testing.T) {
	db := testutil.NewTestDB(t, &model.ReachDeferredOutbound{})
	q := service.NewPersistentQuietHoursQueue(repository.NewReachDeferredOutboundRepository(db))
	q.Start(context.Background(), quietDispatchNopPipeline{})
	q.Start(context.Background(), quietDispatchNopPipeline{})

	if !q.Running() {
		t.Fatal("重复 Start 后仍应只有一个在跑的 worker")
	}
	stopCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := q.Stop(stopCtx); err != nil {
		t.Fatalf("Stop 失败（可能起了两个 worker）: %v", err)
	}
}
