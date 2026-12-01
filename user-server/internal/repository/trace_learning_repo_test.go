// trace_learning_repo_test.go trace_learning 评估落库事务的回归测试（S021 / F-S021-01）。
//
// 缺陷回顾：UpsertEvalLogAtomic 曾把阻塞版 pg_advisory_xact_lock 的 void 返回值
// Scan 进 bool，事务第一条语句就报 "unsupported data type: <nil>" 并回滚，整条
// 自学习评估链路全灭。正确形态是 dbutil.AcquireAdvisoryXactLock（pg_try_ 变体
// 有界轮询）。这里两层覆盖：
//   - 离线源码守卫：不连库也能钉住「禁止 void 锁 Scan」与「不得用 Exec/Raw 绕过」；
//   - 真实 PG 用例（testutil.NewTestDB）：锁语句可执行、同 trace 并发只落一条、
//     等锁尊重 ctx 取消、调权与日志同事务落库。
package repository

import (
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	dbutil "hivemtk-user/internal/pkg/db"
	"hivemtk-user/internal/pkg/testutil"

	"gorm.io/gorm"
)

// TestTraceLearningRepoSource_NoVoidAdvisoryLockScan 离线静态守卫：
// 阻断版 pg_advisory_xact_lock 返回 void，Scan 进任何 Go 值都会失败；且业务包
// 被 GORM-only 门禁禁止用 Exec/Raw 绕过。修复必须走 try 变体的仓储接缝。
func TestTraceLearningRepoSource_NoVoidAdvisoryLockScan(t *testing.T) {
	src, err := os.ReadFile("trace_learning_repo.go")
	if err != nil {
		t.Fatalf("读取 trace_learning_repo.go 失败: %v", err)
	}
	body := string(src)

	// 旧缺陷的逐字形态（Select 函数 + Scan 进 bool 变量）。
	if strings.Contains(body, `Select("pg_advisory_xact_lock(?)"`) || strings.Contains(body, "lockHeld") {
		t.Fatal("trace_learning_repo.go 仍把阻塞版 pg_advisory_xact_lock 的 void 返回值 Scan 进 Go 值：" +
			"该语句在 PG 侧返回 NULL，会报 unsupported data type: <nil>，必须改用 dbutil.AcquireAdvisoryXactLock")
	}
	if !strings.Contains(body, "dbutil.AcquireAdvisoryXactLock(") {
		t.Fatal("UpsertEvalLogAtomic 未走 dbutil.AcquireAdvisoryXactLock：事务级锁的 try 变体接缝缺失")
	}
	// GORM-only 门禁：禁止业务包用 Exec/Raw 直连式数据访问绕过锁接口。
	for _, banned := range []string{".Exec(", ".Raw("} {
		if strings.Contains(body, banned) {
			t.Fatalf("trace_learning_repo.go 出现 %s：业务包禁止 Exec/Raw（GORM-only 门禁）", banned)
		}
	}
}

// newTraceLearningDBTestRepo 建独立测试库仓储；PG 不可达时由 testutil 跳过。
func newTraceLearningDBTestRepo(t *testing.T) (*TraceLearningRepository, *gorm.DB) {
	t.Helper()
	db := testutil.NewTestDB(t, &model.TraceEvalLog{}, &model.KnowledgeChunk{})
	return NewTraceLearningRepository(db), db
}

// TestTraceLearningRepository_UpsertEvalLogAtomic_LockStatementSucceeds 回归主用例：
// 锁语句本身必须可执行——旧实现第一条语句就回滚，一条评估日志都落不了库。
func TestTraceLearningRepository_UpsertEvalLogAtomic_LockStatementSucceeds(t *testing.T) {
	repo, db := newTraceLearningDBTestRepo(t)
	ctx := context.Background()
	traceID := "trace-lock-regression"

	log, changes, err := repo.UpsertEvalLogAtomic(ctx, traceID, 884422001, model.TraceEvalLog{
		TraceID:        traceID,
		ConversationID: "conv-lock-regression",
		Channel:        "test",
		Score:          91,
		DimensionsJSON: `{"quality":0.91}`,
		Reason:         "ok",
	}, nil, true, nil)
	if err != nil {
		t.Fatalf("UpsertEvalLogAtomic 不应因锁语句失败（旧缺陷报 unsupported data type: <nil>）: %v", err)
	}
	if log == nil || log.ID == 0 {
		t.Fatalf("评估日志应已落库并回填 ID: %+v", log)
	}
	if len(changes) != 0 {
		t.Fatalf("skipAdjust=true 不应产生调权结果: %+v", changes)
	}
	var stored model.TraceEvalLog
	if err := db.Where("trace_id = ?", traceID).First(&stored).Error; err != nil {
		t.Fatalf("回读评估日志失败: %v", err)
	}
	var n int64
	if err := db.Model(&model.TraceEvalLog{}).Where("trace_id = ?", traceID).Count(&n).Error; err != nil {
		t.Fatalf("统计评估日志失败: %v", err)
	}
	if n != 1 {
		t.Fatalf("同一 trace 应只落一条评估日志，实际 %d 条", n)
	}
	if stored.Score != 91 {
		t.Fatalf("落库 score=%d，期望 91", stored.Score)
	}
}

// TestTraceLearningRepository_UpsertEvalLogAtomic_ConcurrentSameTraceSerialized：
// 同 trace 并发评估必须在 advisory lock 上串行化——最终只允许一条 trace_eval_log，
// 且所有调用都成功返回（锁拿不到时是有界等待，不是报错或重复插入）。
func TestTraceLearningRepository_UpsertEvalLogAtomic_ConcurrentSameTraceSerialized(t *testing.T) {
	repo, db := newTraceLearningDBTestRepo(t)
	const workers = 6
	const lockKey = int64(884422002)
	traceID := "trace-lock-concurrent"

	start := make(chan struct{})
	errCh := make(chan error, workers)
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			_, _, err := repo.UpsertEvalLogAtomic(ctx, traceID, lockKey, model.TraceEvalLog{
				TraceID:        traceID,
				ConversationID: "conv-lock-concurrent",
				Channel:        "test",
				Score:          60 + i,
				DimensionsJSON: `{}`,
				Reason:         fmt.Sprintf("worker-%d", i),
			}, nil, true, nil)
			if err != nil {
				errCh <- fmt.Errorf("worker %d: %w", i, err)
			}
		}(i)
	}
	close(start)
	wg.Wait()
	close(errCh)
	for err := range errCh {
		t.Errorf("并发 UpsertEvalLogAtomic 不应报错: %v", err)
	}
	if t.Failed() {
		return
	}
	var n int64
	if err := db.Model(&model.TraceEvalLog{}).Where("trace_id = ?", traceID).Count(&n).Error; err != nil {
		t.Fatalf("统计评估日志失败: %v", err)
	}
	if n != 1 {
		t.Fatalf("同 trace 并发评估应只落一条日志（串行化），实际 %d 条", n)
	}
}

// TestTraceLearningRepository_UpsertEvalLogAtomic_LockWaitHonorsContext：
// 另一事务持有同键锁时，等锁必须尊重 ctx 截止时间并以显式错误返回（不得静默放行）。
func TestTraceLearningRepository_UpsertEvalLogAtomic_LockWaitHonorsContext(t *testing.T) {
	repo, db := newTraceLearningDBTestRepo(t)
	const lockKey = int64(884422003)

	holderStarted := make(chan struct{})
	release := make(chan struct{})
	var releaseOnce sync.Once
	releaseHolder := func() { releaseOnce.Do(func() { close(release) }) }
	t.Cleanup(releaseHolder)

	holderErr := make(chan error, 1)
	go func() {
		holderErr <- db.Transaction(func(tx *gorm.DB) error {
			if err := dbutil.AcquireAdvisoryXactLock(context.Background(), tx, lockKey, 5*time.Second); err != nil {
				return err
			}
			close(holderStarted)
			<-release
			return nil
		})
	}()

	select {
	case <-holderStarted:
	case <-time.After(10 * time.Second):
		t.Fatal("持锁事务未在 10s 内启动")
	}

	traceID := "trace-lock-cancel"
	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer cancel()
	_, _, err := repo.UpsertEvalLogAtomic(ctx, traceID, lockKey, model.TraceEvalLog{
		TraceID:        traceID,
		ConversationID: "conv-lock-cancel",
		DimensionsJSON: `{}`,
	}, nil, true, nil)
	if err == nil {
		t.Fatal("锁被另一事务持有且 ctx 已超时，UpsertEvalLogAtomic 仍返回 nil（会静默跳过互斥）")
	}
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("等锁应返回 context.DeadlineExceeded，实际 %v", err)
	}

	releaseHolder()
	if holderErrValue := <-holderErr; holderErrValue != nil {
		t.Fatalf("持锁事务提交失败: %v", holderErrValue)
	}

	var n int64
	if err := db.Model(&model.TraceEvalLog{}).Where("trace_id = ?", traceID).Count(&n).Error; err != nil {
		t.Fatalf("统计评估日志失败: %v", err)
	}
	if n != 0 {
		t.Fatalf("等锁超时的事务应整体回滚，不应留下评估日志，实际 %d 条", n)
	}
}

// TestTraceLearningRepository_UpsertEvalLogAtomic_PersistsAdjustedChunksInSameTx：
// 审计的验收口径——一次成功调用同时落评估日志与 adjusted_chunks / 权重调整。
func TestTraceLearningRepository_UpsertEvalLogAtomic_PersistsAdjustedChunksInSameTx(t *testing.T) {
	repo, db := newTraceLearningDBTestRepo(t)
	ctx := context.Background()

	chunk := model.KnowledgeChunk{
		DocumentID: 1,
		ProductID:  "s021-regression",
		ChunkIndex: 0,
		Content:    "回归用知识块",
		Weight:     1,
	}
	if err := db.Create(&chunk).Error; err != nil {
		t.Fatalf("预置 knowledge_chunk 失败: %v", err)
	}

	traceID := "trace-adjust-in-tx"
	log, changes, err := repo.UpsertEvalLogAtomic(ctx, traceID, 884422004, model.TraceEvalLog{
		TraceID:        traceID,
		ConversationID: "conv-adjust-in-tx",
		Channel:        "test",
		Score:          88,
		DimensionsJSON: `{"quality":0.88}`,
		Reason:         "boost",
	}, []string{strconv.FormatUint(chunk.ID, 10)}, false, func(old float64) (float64, bool) {
		return old + 0.5, true
	})
	if err != nil {
		t.Fatalf("UpsertEvalLogAtomic 调权事务不应报错: %v", err)
	}
	if len(changes) != 1 || changes[0].ID != chunk.ID {
		t.Fatalf("应返回 1 条调权结果且 ID=%d: %+v", chunk.ID, changes)
	}
	if log == nil {
		t.Fatal("评估日志不应为 nil")
	}
	if log.AdjustedChunks == "" || log.AdjustedChunks == "[]" {
		t.Fatalf("评估日志 adjusted_chunks 应记录实际调整，实际 %q", log.AdjustedChunks)
	}

	var got model.KnowledgeChunk
	if err := db.First(&got, chunk.ID).Error; err != nil {
		t.Fatalf("回读 knowledge_chunk 失败: %v", err)
	}
	if math.Abs(got.Weight-1.5) > 1e-9 {
		t.Fatalf("knowledge_chunks.weight 应被事务内更新为 1.5，实际 %v", got.Weight)
	}

	var stored model.TraceEvalLog
	if err := db.Where("trace_id = ?", traceID).First(&stored).Error; err != nil {
		t.Fatalf("回读评估日志失败: %v", err)
	}
	if stored.AdjustedChunks == "" || stored.AdjustedChunks == "[]" {
		t.Fatalf("落库 adjusted_chunks 应为非空 JSON，实际 %q", stored.AdjustedChunks)
	}
}
