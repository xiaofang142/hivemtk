// S020 P1 修复回归（F-S020-01 / F-S020-02）。
package repository

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/testutil"
)

// F-S020-01：并发释放同一预占只能返还一次额度。
// 旧实现是「读状态 → 无条件扣减 → 写状态」，两个并发调用各扣一次 used。
func TestReachQuotaReleaseIntent_ConcurrentReleaseRefundsOnce(t *testing.T) {
	db := testutil.NewTestDB(t, &model.ReachQuotaCounter{}, &model.ReachQuotaReservation{})
	repo := NewReachQuotaRepository(db)
	ctx := context.Background()
	const scope, day = "scope-s020", "2026-11-29"

	first, err := repo.Reserve(ctx, scope, day, "intent-s020-1", "hash-1", 10)
	if err != nil {
		t.Fatalf("reserve #1: %v", err)
	}
	if _, err := repo.Reserve(ctx, scope, day, "intent-s020-2", "hash-2", 10); err != nil {
		t.Fatalf("reserve #2: %v", err)
	}
	if used, err := repo.GetCounterUsed(ctx, scope, day); err != nil || used != 2 {
		t.Fatalf("used after reserve = %d (err %v), want 2", used, err)
	}

	const workers = 8
	start := make(chan struct{})
	errs := make([]error, workers)
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			<-start
			errs[idx] = repo.ReleaseIntent(ctx, "intent-s020-1", first.Token)
		}(i)
	}
	close(start)
	wg.Wait()

	for i, err := range errs {
		if err != nil {
			t.Fatalf("concurrent release #%d: %v", i, err)
		}
	}
	used, err := repo.GetCounterUsed(ctx, scope, day)
	if err != nil {
		t.Fatalf("GetCounterUsed: %v", err)
	}
	if used != 1 {
		t.Fatalf("used = %d, want 1 (exactly one refund for one reservation)", used)
	}
	rec, err := repo.GetReservation(ctx, "intent-s020-1")
	if err != nil || rec == nil {
		t.Fatalf("GetReservation: %v", err)
	}
	if rec.State != model.QuotaStateReleased {
		t.Fatalf("state = %q, want released", rec.State)
	}

	// 串行重复释放（幂等）与未释放的第二笔互不影响。
	if err := repo.ReleaseIntent(ctx, "intent-s020-1", first.Token); err != nil {
		t.Fatalf("idempotent release: %v", err)
	}
	if used, _ := repo.GetCounterUsed(ctx, scope, day); used != 1 {
		t.Fatalf("used after idempotent release = %d, want 1", used)
	}
	if err := repo.ReleaseIntent(ctx, "intent-s020-2", first.Token); !errors.Is(err, ErrQuotaTokenMismatch) {
		t.Fatalf("wrong token err = %v, want ErrQuotaTokenMismatch", err)
	}
	if used, _ := repo.GetCounterUsed(ctx, scope, day); used != 1 {
		t.Fatalf("wrong token must not refund, used = %d", used)
	}
}

// F-S020-01：committed 动作不得释放（守卫语义保持不变）。
func TestReachQuotaReleaseIntent_CommittedRejected(t *testing.T) {
	db := testutil.NewTestDB(t, &model.ReachQuotaCounter{}, &model.ReachQuotaReservation{})
	repo := NewReachQuotaRepository(db)
	ctx := context.Background()
	const scope, day = "scope-s020-committed", "2026-11-29"

	res, err := repo.Reserve(ctx, scope, day, "intent-s020-committed", "hash", 10)
	if err != nil {
		t.Fatalf("reserve: %v", err)
	}
	if err := repo.CommitIntent(ctx, "intent-s020-committed", res.Token); err != nil {
		t.Fatalf("commit: %v", err)
	}
	if err := repo.ReleaseIntent(ctx, "intent-s020-committed", res.Token); !errors.Is(err, ErrQuotaInvalidState) {
		t.Fatalf("release committed err = %v, want ErrQuotaInvalidState", err)
	}
	if used, err := repo.GetCounterUsed(ctx, scope, day); err != nil || used != 1 {
		t.Fatalf("used = %d (err %v), want 1 (no refund for committed)", used, err)
	}
}

// F-S020-02：两个锚点都为空必须直接拒绝，且不得触碰任何曝光行。
func TestScriptLibraryMarkExposuresConverted_EmptyAnchorsRejected(t *testing.T) {
	db := testutil.NewTestDB(t, &model.ScriptExposureLog{})
	repo := NewScriptLibraryRepository(db)
	ctx := context.Background()

	now := time.Now()
	exposures := []*model.ScriptExposureLog{
		{ScriptID: 1, Bucket: "A", OneID: "one-a", ConversationID: "conv-a", ExposedAt: now.Add(-time.Minute)},
		{ScriptID: 2, Bucket: "B", ConversationID: "conv-b", ExposedAt: now.Add(-time.Minute)},
		{ScriptID: 3, Bucket: "A", OneID: "one-c", ExposedAt: now.Add(-time.Minute)},
	}
	for _, e := range exposures {
		if err := db.Create(e).Error; err != nil {
			t.Fatalf("seed exposure: %v", err)
		}
	}

	n, err := repo.MarkScriptExposuresConverted(ctx, "", "", "order_paid", now, now.Add(-time.Hour))
	if !errors.Is(err, ErrScriptExposureAnchorRequired) {
		t.Fatalf("err = %v, want ErrScriptExposureAnchorRequired", err)
	}
	if n != 0 {
		t.Fatalf("RowsAffected = %d, want 0", n)
	}
	if ids, err := repo.ListScriptIDsByExposureAnchor(ctx, "", ""); !errors.Is(err, ErrScriptExposureAnchorRequired) {
		t.Fatalf("ListScriptIDsByExposureAnchor err = %v, want ErrScriptExposureAnchorRequired (ids %v)", err, ids)
	}

	var rows []model.ScriptExposureLog
	if err := db.Order("id ASC").Find(&rows).Error; err != nil {
		t.Fatalf("reload exposures: %v", err)
	}
	for _, row := range rows {
		if row.Converted {
			t.Fatalf("exposure %d was converted despite empty anchors", row.ID)
		}
	}
}

// F-S020-02：单锚点只翻转锚定的曝光；双锚点取交集；已转换行不重复计数。
func TestScriptLibraryMarkExposuresConverted_AnchorScoping(t *testing.T) {
	db := testutil.NewTestDB(t, &model.ScriptExposureLog{})
	repo := NewScriptLibraryRepository(db)
	ctx := context.Background()

	now := time.Now()
	exposedAt := now.Add(-time.Minute)
	rows := []*model.ScriptExposureLog{
		{ScriptID: 1, Bucket: "A", OneID: "one-a", ConversationID: "conv-a", ExposedAt: exposedAt},
		{ScriptID: 2, Bucket: "B", OneID: "one-b", ConversationID: "conv-b", ExposedAt: exposedAt},
		{ScriptID: 3, Bucket: "A", OneID: "one-a", ConversationID: "conv-b", ExposedAt: exposedAt},
		{ScriptID: 4, Bucket: "B", OneID: "one-a", ConversationID: "conv-c", ExposedAt: exposedAt},
	}
	for _, row := range rows {
		if err := db.Create(row).Error; err != nil {
			t.Fatalf("seed exposure: %v", err)
		}
	}
	since := now.Add(-time.Hour)

	// 单锚点（conversation_id）。
	n, err := repo.MarkScriptExposuresConverted(ctx, "", "conv-a", "order_paid", now, since)
	if err != nil {
		t.Fatalf("conversation anchor: %v", err)
	}
	if n != 1 {
		t.Fatalf("conversation anchor RowsAffected = %d, want 1", n)
	}

	// 单锚点（one_id）：only one-a 且未转换的 rows 3、4。
	n, err = repo.MarkScriptExposuresConverted(ctx, "one-a", "", "order_paid", now, since)
	if err != nil {
		t.Fatalf("one_id anchor: %v", err)
	}
	if n != 2 {
		t.Fatalf("one_id anchor RowsAffected = %d, want 2", n)
	}

	// 双锚点：只剩 row 2 未转换，但锚点不匹配 → 0。
	n, err = repo.MarkScriptExposuresConverted(ctx, "one-a", "conv-b", "order_refund", now, since)
	if err != nil {
		t.Fatalf("double anchor: %v", err)
	}
	if n != 0 {
		t.Fatalf("already-converted intersection RowsAffected = %d, want 0", n)
	}

	// 双锚点命中未转换行：重置 row 2 后按 one-b + conv-b 命中。
	if err := db.Model(&model.ScriptExposureLog{}).Where("id = ?", rows[1].ID).
		Update("converted", false).Error; err != nil {
		t.Fatalf("reset exposure: %v", err)
	}
	n, err = repo.MarkScriptExposuresConverted(ctx, "one-b", "conv-b", "order_paid", now, since)
	if err != nil {
		t.Fatalf("double anchor hit: %v", err)
	}
	if n != 1 {
		t.Fatalf("double anchor RowsAffected = %d, want 1", n)
	}

	var got []model.ScriptExposureLog
	if err := db.Order("id ASC").Find(&got).Error; err != nil {
		t.Fatalf("reload exposures: %v", err)
	}
	if !got[0].Converted || !got[1].Converted || !got[2].Converted || !got[3].Converted {
		t.Fatalf("all four anchored rows should be converted")
	}
	for _, row := range got {
		if row.Outcome == "" {
			t.Fatalf("exposure %d outcome not written", row.ID)
		}
	}

	// ListScriptIDsByExposureAnchor 的锚点校验与投影。
	ids, err := repo.ListScriptIDsByExposureAnchor(ctx, "one-a", "")
	if err != nil {
		t.Fatalf("list ids by one_id: %v", err)
	}
	if len(ids) != 3 {
		t.Fatalf("script ids for one-a = %v, want 3 distinct ids", ids)
	}
}
