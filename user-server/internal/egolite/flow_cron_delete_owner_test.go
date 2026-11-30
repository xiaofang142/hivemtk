package egolite

import (
	"context"
	"errors"
	"testing"
	"time"

	"hivemtk-user/internal/model"

	cronv3 "github.com/robfig/cron/v3"
)

// F-S061-05 回归：Delete 必须先做归属校验再 unregister。
// 用纯内存 fake 观察两件事：调度条目是否被摘（s.entryIDs）、DeleteByFlow 是否调用。

type deleteOwnerCronRepo struct {
	row     *model.EgoliteFlowCron
	getErr  error
	deletes []struct{ flowID, userID uint }
}

func (f *deleteOwnerCronRepo) UpsertByFlow(_ context.Context, tr *model.EgoliteFlowCron) (*model.EgoliteFlowCron, error) {
	return tr, nil
}
func (f *deleteOwnerCronRepo) GetByFlow(_ context.Context, _ uint) (*model.EgoliteFlowCron, error) {
	if f.getErr != nil {
		return nil, f.getErr
	}
	return f.row, nil
}
func (f *deleteOwnerCronRepo) DeleteByFlow(_ context.Context, flowID, userID uint) error {
	f.deletes = append(f.deletes, struct{ flowID, userID uint }{flowID, userID})
	return nil
}
func (f *deleteOwnerCronRepo) UpdateTimes(_ context.Context, _ uint, _, _ *time.Time) error {
	return nil
}
func (f *deleteOwnerCronRepo) ListEnabled(_ context.Context) ([]*model.EgoliteFlowCron, error) {
	return nil, nil
}

func newDeleteOwnerSvc(repo EgoFlowCronRepository, flowID uint) *EgoFlowCronService {
	return &EgoFlowCronService{
		cronRepo: repo,
		entryIDs: map[uint]cronv3.EntryID{flowID: 987654321},
	}
}

func TestEgoFlowCronDeleteChecksOwnerBeforeUnregister(t *testing.T) {
	ctx := context.Background()
	const flowID, ownerID, intruderID = 7, 42, 99
	repo := &deleteOwnerCronRepo{row: &model.EgoliteFlowCron{FlowID: flowID, UserID: ownerID}}
	svc := newDeleteOwnerSvc(repo, flowID)

	// 他人（含跨租户用户）：判据失败 ⇒ 未挂载，且**不能**摘掉别人的调度。
	err := svc.Delete(ctx, intruderID, flowID)
	if !errors.Is(err, ErrFlowCronNotFound) {
		t.Fatalf("他人 Delete 应返回 ErrFlowCronNotFound，实得 %v", err)
	}
	if _, ok := svc.entryIDs[flowID]; !ok {
		t.Fatal("他人 Delete 不该 unregister——调度条目仍在")
	}
	if len(repo.deletes) != 0 {
		t.Fatalf("他人 Delete 不该删行，实得 %+v", repo.deletes)
	}

	// 读取失败同样 fail-closed（不摘调度、不删行）。
	repo.getErr = errors.New("db down")
	err = svc.Delete(ctx, ownerID, flowID)
	if !errors.Is(err, ErrFlowCronNotFound) {
		t.Fatalf("GetByFlow 失败应返回 ErrFlowCronNotFound，实得 %v", err)
	}
	if _, ok := svc.entryIDs[flowID]; !ok {
		t.Fatal("读取失败不该 unregister")
	}
	if len(repo.deletes) != 0 {
		t.Fatalf("读取失败不该删行，实得 %+v", repo.deletes)
	}

	// 归属人：摘调度 + 删行。
	repo.getErr = nil
	if err := svc.Delete(ctx, ownerID, flowID); err != nil {
		t.Fatalf("归属人 Delete 应成功: %v", err)
	}
	if _, ok := svc.entryIDs[flowID]; ok {
		t.Fatal("归属人 Delete 应摘除调度条目")
	}
	if len(repo.deletes) != 1 || repo.deletes[0].flowID != flowID || repo.deletes[0].userID != ownerID {
		t.Fatalf("归属人 Delete 应删 1 行 (flow=%d,user=%d)，实得 %+v", flowID, ownerID, repo.deletes)
	}
}
