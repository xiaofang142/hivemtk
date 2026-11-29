// sanction_active_test.go 处置"一个主体至多一行生效"的并发与解除断言。
//
// 原缺陷：Apply 是"读当前生效行 → 更新或新建"的 check-then-create，没有事务/锁，
// 默认 2 个 worker 并发处理同一主体的两条违规消息时会各插一行 active；
// Release 只解传进来的那一行，另一行仍让 IsBlocked 为真——运营看到"已解除"，
// 用户却还被拦。修复：进程内主体锁 + 过期收口 + 唯一冲突回读 + Release 批量解除。
package service_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"hivemtk-user/internal/contentguard/memory"
	"hivemtk-user/internal/contentguard/model"
	"hivemtk-user/internal/contentguard/service"
)

func TestSanctionApply_ConcurrentSameSubjectKeepsSingleActiveRow(t *testing.T) {
	svc, store, _ := newSanctionSvc(t)
	ctx := context.Background()

	const goroutines = 16
	var wg sync.WaitGroup
	errCh := make(chan error, goroutines)
	for i := 0; i < goroutines; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := svc.Apply(ctx, service.ApplyInput{
				SubjectType:     model.SubjectUser,
				SubjectID:       "u_race",
				Level:           model.SanctionLevelTemp,
				DurationMinutes: 60,
			})
			errCh <- err
		}()
	}
	wg.Wait()
	close(errCh)
	for err := range errCh {
		if err != nil {
			t.Fatalf("并发 Apply 报错：%v", err)
		}
	}

	rows := store.Sanctions()
	if len(rows) != 1 {
		t.Fatalf("处置行数 = %d（%+v），期望 1（同一主体只允许一行生效）", len(rows), rows)
	}
	if !rows[0].Active {
		t.Fatalf("唯一一行应处于 active：%+v", rows[0])
	}
}

func TestSanctionRelease_ClearsAllActiveRowsForSubject(t *testing.T) {
	svc, store, _ := newSanctionSvc(t)
	ctx := context.Background()
	repo := store.Deps().Sanctions

	// 直接造两行 active（模拟唯一索引上线前的历史重复数据）。
	first := &model.GuardSanction{
		SubjectType: model.SubjectUser, SubjectID: "u_dup",
		Kind: model.SanctionKindFreeze, Level: model.SanctionLevelPermanent,
		Active: true, Reason: "历史重复 1",
	}
	second := &model.GuardSanction{
		SubjectType: model.SubjectUser, SubjectID: "u_dup",
		Kind: model.SanctionKindFreeze, Level: model.SanctionLevelPermanent,
		Active: true, Reason: "历史重复 2",
	}
	for _, row := range []*model.GuardSanction{first, second} {
		if err := repo.Create(ctx, row); err != nil {
			t.Fatalf("写入重复处置失败：%v", err)
		}
	}
	if _, ok := svc.IsBlocked(ctx, model.SubjectUser, "u_dup"); !ok {
		t.Fatal("前置条件失败：有生效处置时应为拦截")
	}

	rel, err := svc.Release(ctx, first.ID, 7, "人工复核：误判")
	if err != nil {
		t.Fatalf("Release 报错：%v", err)
	}
	if rel.Active || rel.ReleasedAt == nil || rel.ReleaseReason != "人工复核：误判" || rel.OperatorID != 7 {
		t.Fatalf("解除结果 = %+v", rel)
	}
	for _, row := range store.Sanctions() {
		if row.Active {
			t.Fatalf("Release 后仍有生效行（用户仍会被拦）：%+v", row)
		}
	}
	if got, ok := svc.IsBlocked(ctx, model.SubjectUser, "u_dup"); ok {
		t.Fatalf("解除后热路径应放行，得 %+v", got)
	}
}

// conflictOnceSanctionStore 模拟"插入先落库、随后返回唯一索引冲突"的跨进程竞态。
type conflictOnceSanctionStore struct {
	service.SanctionStore
	conflicted bool
}

func (c *conflictOnceSanctionStore) Create(ctx context.Context, row *model.GuardSanction) error {
	if !c.conflicted {
		c.conflicted = true
		if err := c.SanctionStore.Create(ctx, row); err != nil {
			return err
		}
		return errors.New(`duplicate key value violates unique constraint "uq_guard_sanction_active_subject"`)
	}
	return c.SanctionStore.Create(ctx, row)
}

func TestSanctionApply_RecoversFromConcurrentCreateConflict(t *testing.T) {
	clock := newClock()
	store := memory.New()
	store.SetNow(clock.Now)
	conflict := &conflictOnceSanctionStore{SanctionStore: store.Deps().Sanctions}
	rt := service.NewRuntime(service.RuntimeDeps{Now: clock.Now, Sanctions: conflict})

	row, err := rt.Sanction.Apply(context.Background(), service.ApplyInput{
		SubjectType: model.SubjectUser,
		SubjectID:   "u_conflict",
		Level:       model.SanctionLevelPermanent,
		Reason:      "并发另一侧的同类处置",
	})
	if err != nil {
		t.Fatalf("唯一索引冲突应回读赢家行并合并，不应把这条处置丢掉：%v", err)
	}
	if row == nil || row.ID == 0 {
		t.Fatalf("冲突恢复后应返回已生效处置，得 %+v", row)
	}
	rows := store.Sanctions()
	if len(rows) != 1 || !rows[0].Active {
		t.Fatalf("冲突恢复后处置行 = %+v，期望恰好 1 行 active", rows)
	}
}

func TestSanctionApply_RetiresExpiredActiveRowBeforeCreate(t *testing.T) {
	svc, store, clock := newSanctionSvc(t)
	ctx := context.Background()

	past := clock.Now().Add(-time.Hour)
	expired := &model.GuardSanction{
		SubjectType: model.SubjectUser, SubjectID: "u_expired",
		Kind: model.SanctionKindFreeze, Level: model.SanctionLevelTemp,
		ExpiresAt: &past, Active: true,
	}
	if err := store.Deps().Sanctions.Create(ctx, expired); err != nil {
		t.Fatalf("写入过期处置失败：%v", err)
	}

	if _, err := svc.Apply(ctx, service.ApplyInput{
		SubjectType: model.SubjectUser, SubjectID: "u_expired",
		Level: model.SanctionLevelTemp, DurationMinutes: 60,
	}); err != nil {
		t.Fatalf("Apply 报错：%v", err)
	}

	rows := store.Sanctions()
	if len(rows) != 2 {
		t.Fatalf("处置行数 = %d，期望旧行 + 新行共 2 行（旧行收口而非删除）", len(rows))
	}
	active := 0
	for _, row := range rows {
		if row.Active {
			active++
			continue
		}
		if row.ID == expired.ID && row.ReleaseReason != "到期自动失效" {
			t.Fatalf("过期行收口原因 = %q，期望 到期自动失效", row.ReleaseReason)
		}
	}
	if active != 1 {
		t.Fatalf("生效行数 = %d，期望 1（过期行不得占住唯一槽位）", active)
	}
}
