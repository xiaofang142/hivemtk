package service

// T-P1-0197 / F-S093-02 回归：OneBot 反向 WS 的上线回调必须按账号归属绑定租户。
//
// 坑：回调只有 account_id、没有请求 ctx，此前直接把 context.Background()
// 传给 repo 的读和写 —— on 模式下 tenant 回调 fail-closed 拒掉写，
// last_online_at 永远不刷新；若改成全程 SystemScope 又会绕过隔离。
// 修法：SystemScope 只用于按 id 反查归属，写回用 OnlyTenant 钉死该账号租户。

import (
	"context"
	"errors"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
)

type fakeOneBotAccountRepo struct {
	acc       *model.OneBotAccount
	getCtx    context.Context
	updateCtx context.Context
	updates   int
	updated   model.OneBotAccount
}

func (f *fakeOneBotAccountRepo) GetByID(ctx context.Context, _ uint) (*model.OneBotAccount, error) {
	f.getCtx = ctx
	if f.acc == nil {
		return nil, errors.New("account not found")
	}
	return f.acc, nil
}

func (f *fakeOneBotAccountRepo) Update(ctx context.Context, acc *model.OneBotAccount) error {
	f.updateCtx = ctx
	f.updates++
	f.updated = *acc
	return nil
}

func TestOneBotOnlineHook(t *testing.T) {
	const tid = uint(18)

	t.Run("上线写回绑定账号租户", func(t *testing.T) {
		repo := &fakeOneBotAccountRepo{acc: &model.OneBotAccount{ID: 42, TenantID: tid, AccountName: "bot"}}
		svc := &WebhookService{onebotRepo: repo}

		svc.oneBotOnlineHook()(42, true)

		if repo.updates != 1 {
			t.Fatalf("上线应写回一次，实际 %d 次", repo.updates)
		}
		if repo.getCtx == nil || !tenant.IsSystemScope(repo.getCtx) {
			t.Error("按 id 反查归属必须走系统作用域（回调没有请求 ctx）")
		}
		if repo.updateCtx == nil {
			t.Fatal("写回必须携带 ctx，不得直接用 context.Background()")
		}
		got, ok := tenant.FromContext(repo.updateCtx)
		if !ok || got != tid {
			t.Errorf("写回 ctx 必须绑定账号所属租户 %d，实际 (%d, %v)", tid, got, ok)
		}
		if tenant.IsSystemScope(repo.updateCtx) {
			t.Error("写回 ctx 必须剥离系统作用域（OnlyTenant），否则绕过租户隔离")
		}
		if repo.updated.LastOnlineAt == nil {
			t.Error("上线必须刷新 last_online_at")
		}
	})

	t.Run("掉线不刷新在线时间", func(t *testing.T) {
		old := time.Now().Add(-time.Hour)
		repo := &fakeOneBotAccountRepo{acc: &model.OneBotAccount{ID: 42, TenantID: tid, LastOnlineAt: &old}}
		svc := &WebhookService{onebotRepo: repo}

		svc.oneBotOnlineHook()(42, false)

		if repo.updates != 1 {
			t.Fatalf("掉线也应写回账号，实际 %d 次", repo.updates)
		}
		if repo.updated.LastOnlineAt == nil || !repo.updated.LastOnlineAt.Equal(old) {
			t.Errorf("掉线不得刷新 last_online_at，实际 %v", repo.updated.LastOnlineAt)
		}
		got, ok := tenant.FromContext(repo.updateCtx)
		if !ok || got != tid {
			t.Errorf("掉线写回同样必须绑定租户 %d，实际 (%d, %v)", tid, got, ok)
		}
	})

	t.Run("账号不存在不写库", func(t *testing.T) {
		repo := &fakeOneBotAccountRepo{}
		svc := &WebhookService{onebotRepo: repo}

		svc.oneBotOnlineHook()(42, true)

		if repo.updates != 0 {
			t.Errorf("反查失败时不得写库，实际 %d 次", repo.updates)
		}
	})
}
