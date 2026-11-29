// clue_dedup_concurrency_test.go 批量导入去重的并发口径（F-S014-02）。
//
// 旧的「先查后写」在 READ COMMITTED 下是 TOCTOU：两个导入源同时读到「不存在」
// 就各插一行，线索重复、通知/CRM 同步各触发两次，而且没有任何报错。修法是
// 迁移 v3.118.0 的部分唯一索引 + 仓库侧 ON CONFLICT DO NOTHING。这里用 GORM
// 查询回调把两个 goroutine 卡在「预扫完成、尚未写入」的同一点上，稳定复现那个
// 窗口：旧实现会写出 2 行同键线索，新实现只落 1 行且把另一侧计为跳过。
package repository_test

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"hivemtk-user/internal/migration/migrations"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/repository"

	"gorm.io/gorm"
)

const clueDedupRaceTenant = uint(417)

// ensureClueDedupIndex 用生产迁移 v3.118.0 建索引（不是测试里另抄一份 DDL）：
// 仓库侧的 ON CONFLICT 目标必须与迁移产出的部分索引逐列一致，抄一份 DDL
// 会让「测试通过、生产 42P10」成为可能。清理时撤掉索引，避免影响同进程里
// 不依赖库级唯一约束的其它 clue 用例。
func ensureClueDedupIndex(t *testing.T, db *gorm.DB) {
	t.Helper()
	sysCtx := tenant.WithSystemScope(context.Background())
	if err := db.WithContext(sysCtx).
		Exec("DROP INDEX IF EXISTS " + migrations.ClueDedupPartialUniqueIndexName).Error; err != nil {
		t.Fatalf("清理旧索引: %v", err)
	}
	if err := migrations.NewClueDedupPartialUniqueMigration(db).Up(sysCtx); err != nil {
		t.Fatalf("v3.118.0 建部分唯一索引失败（仓库侧 ON CONFLICT 依赖它）: %v", err)
	}
	t.Cleanup(func() {
		_ = db.Exec("DROP INDEX IF EXISTS " + migrations.ClueDedupPartialUniqueIndexName).Error
	})
}

func TestClueRepositoryBatchCreateWithDedupConcurrentSameBatch(t *testing.T) {
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() {
		tenant.ResetRegistryForTest()
		tenant.SetMode(tenant.ModeOff)
	})

	db := testutil.NewTestDB(t, &model.Clue{})
	if db == nil {
		t.Fatal("测试库不可达：并发去重口径判不了（不 Skip）")
	}
	ensureClueDedupIndex(t, db)

	// 两侧卡在「预扫读完、写入之前」：每个 goroutine 只在这个窗口里各等一次。
	var arrived int32
	release := make(chan struct{})
	callback := "test:clue-dedup-race-barrier"
	if err := db.Callback().Query().After("gorm:query").Register(callback, func(tx *gorm.DB) {
		if tx.Statement.Table != "clues" || !strings.Contains(tx.Statement.SQL.String(), "DISTINCT") {
			return // 只拦去重预扫，不拦计数断言
		}
		if atomic.AddInt32(&arrived, 1) == 2 {
			close(release)
		}
		select {
		case <-release:
		case <-time.After(10 * time.Second):
			t.Error("两侧未能同时到达预扫窗口：并发用例退化成顺序执行")
		}
	}); err != nil {
		t.Fatalf("注册并发屏障回调失败: %v", err)
	}
	t.Cleanup(func() { _ = db.Callback().Query().Remove(callback) })

	keys := []string{"race-a@example.com", "race-b@example.com", "race-c@example.com"}
	repo := repository.NewClueRepositoryWithDB(db)
	ctx := tenant.WithTenantID(context.Background(), clueDedupRaceTenant)

	type outcome struct {
		success int64
		skipped int64
		err     error
	}
	results := make([]outcome, 2)
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			batch := make([]*model.Clue, 0, len(keys))
			for _, account := range keys {
				batch = append(batch, &model.Clue{
					Type: 6, Account: account, Name: fmt.Sprintf("导入源 %d %s", i, account),
				})
			}
			<-start
			results[i].success, results[i].skipped, results[i].err = repo.BatchCreateWithDedup(ctx, batch)
		}(i)
	}
	close(start)
	wg.Wait()

	var totalSuccess, totalSkipped int64
	for i, r := range results {
		if r.err != nil {
			t.Fatalf("goroutine %d 导入失败: %v", i, r.err)
		}
		if r.success+r.skipped != int64(len(keys)) {
			t.Errorf("goroutine %d success+skip=%d，want %d（报数必须覆盖整批）",
				i, r.success+r.skipped, len(keys))
		}
		totalSuccess += r.success
		totalSkipped += r.skipped
	}
	if totalSuccess != int64(len(keys)) || totalSkipped != int64(len(keys)) {
		t.Errorf("两侧合计 success/skip=%d/%d，want %d/%d（同键只能由一个导入源写入）",
			totalSuccess, totalSkipped, len(keys), len(keys))
	}

	for _, account := range keys {
		var n int64
		if err := db.WithContext(tenant.WithSystemScope(context.Background())).Model(&model.Clue{}).
			Where("type = ? AND account = ?", 6, account).Count(&n).Error; err != nil {
			t.Fatalf("计数 %s 失败: %v", account, err)
		}
		if n != 1 {
			t.Errorf("account=%s 落库 %d 行，want 1（并发导入写出了重复线索）", account, n)
		}
	}
}
