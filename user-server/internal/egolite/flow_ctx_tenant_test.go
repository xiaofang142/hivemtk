package egolite

// F-S061-03 回归（无 DB 腿）。
//
// 钉住两条口径：
//   - publish/republish 与 cron upsert 的租户 ctx 不得被 context.Background()
//     替换（on 模式下丢失租户 = 隔离回调拒绝，发布/挂载整条链路失败）；
//   - 决策已定之后的收口动作（发布状态写 / 归属回读 / 调度记账）必须走
//     WithoutCancel 类机制：请求恰在收口阶段被取消，也不能把已成功的写
//     报成失败，或让记账空着。
//
// 真实租户隔离与 cron「行已落库但 API 报失败」的回滚语义见 flow_tenant_db_test.go
// （测试库不可达时按设计 SKIP）。

import (
	"context"
	"errors"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"

	cronv3 "github.com/robfig/cron/v3"
)

// publishCtxRepo 只实现 Publish/republish 用到的两个仓储方法，记录 ctx 的
// 租户绑定与取消状态；第一次 GetForUser（Publish 前置归属读）返回后立刻
// 取消请求 ctx，模拟「读已过、写未落，客户端断了」。
type publishCtxRepo struct {
	EgoFlowRepository

	flow      *model.EgoliteFlow
	cancel    context.CancelFunc
	updateErr error

	updateCalls    int
	readCalls      int
	updateTenant   uint
	updateBound    bool
	updateCanceled bool
	readTenant     uint
	readBound      bool
	readCanceled   bool
}

func (f *publishCtxRepo) GetForUser(ctx context.Context, _ uint, _ uint) (*model.EgoliteFlow, error) {
	f.readCalls++
	cp := *f.flow
	if f.readCalls == 1 {
		if f.cancel != nil {
			f.cancel()
		}
		return &cp, nil
	}
	f.readTenant, f.readBound = tenant.FromContext(ctx)
	f.readCanceled = ctx.Err() != nil
	cp.Status = model.EgoFlowPublished
	return &cp, nil
}

func (f *publishCtxRepo) Update(ctx context.Context, _ uint, _ uint, _ map[string]any) error {
	f.updateCalls++
	f.updateTenant, f.updateBound = tenant.FromContext(ctx)
	f.updateCanceled = ctx.Err() != nil
	return f.updateErr
}

func TestFlowPublishTenantCtxAndCanceledRequest(t *testing.T) {
	prev := tenant.CurrentMode()
	t.Cleanup(func() { tenant.SetMode(prev) })

	cases := []struct {
		name    string
		mode    tenant.Mode
		tenant  uint
		wantCtx bool // 是否要求 ctx 带租户绑定（on 模式）
	}{
		{name: "off-mode", mode: tenant.ModeOff},
		{name: "on-mode", mode: tenant.ModeOn, tenant: 42, wantCtx: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tenant.SetMode(tc.mode)

			base, cancel := context.WithCancel(context.Background())
			defer cancel()
			var ctx context.Context = base
			if tc.tenant != 0 {
				ctx = tenant.OnlyTenant(base, tc.tenant)
			}

			repo := &publishCtxRepo{
				flow: &model.EgoliteFlow{
					ID: 9, UserID: 7, Status: model.EgoFlowDraft, Version: 1, ScanPassed: true,
				},
				cancel: cancel,
			}
			svc := NewEgoFlowService(repo, nil)

			got, err := svc.Publish(ctx, 7, 9)
			if err != nil {
				t.Fatalf("发布失败（收口写/回读不应被请求取消连带砍掉）: %v", err)
			}
			if got == nil || got.Status != model.EgoFlowPublished {
				t.Fatalf("发布后应为 published: %+v", got)
			}
			if repo.updateCalls != 1 || repo.readCalls != 2 {
				t.Fatalf("调用次数异常: update=%d read=%d（want 1/2）", repo.updateCalls, repo.readCalls)
			}
			if repo.updateCanceled {
				t.Error("发布状态写用了已取消的请求 ctx——收口写必须走 WithoutCancel")
			}
			if repo.readCanceled {
				t.Error("发布回读用了已取消的请求 ctx——收口回读必须走 WithoutCancel")
			}
			if tc.wantCtx {
				// F-S061-03 的正面判据：旧实现 context.Background() 在这里租户=0。
				if !repo.updateBound || repo.updateTenant != tc.tenant {
					t.Errorf("状态写 ctx 丢了租户: bound=%v tenant=%d want=%d",
						repo.updateBound, repo.updateTenant, tc.tenant)
				}
				if !repo.readBound || repo.readTenant != tc.tenant {
					t.Errorf("回读 ctx 丢了租户: bound=%v tenant=%d want=%d",
						repo.readBound, repo.readTenant, tc.tenant)
				}
			}
		})
	}
}

func TestFlowPublishUpdateErrorSkipsPostRead(t *testing.T) {
	repo := &publishCtxRepo{
		flow:      &model.EgoliteFlow{ID: 9, UserID: 7, ScanPassed: true},
		updateErr: errors.New("db down"),
	}
	svc := NewEgoFlowService(repo, nil)

	if _, err := svc.Publish(context.Background(), 7, 9); err == nil {
		t.Fatal("状态写失败必须返回错误")
	}
	if repo.readCalls != 1 {
		t.Fatalf("写失败后不该再回读: readCalls=%d want=1", repo.readCalls)
	}
}

// cronCtxRepo 记录 UpsertByFlow / UpdateTimes 看到的 ctx；UpsertByFlow 返回后
// 立刻取消请求 ctx（模拟「行已提交、响应未发出，客户端断开」）。
type cronCtxRepo struct {
	EgoFlowCronRepository

	upsertErr         error
	cancelAfterUpsert context.CancelFunc

	upsertTenant   uint
	upsertBound    bool
	upsertCanceled bool

	timesCalls    int
	timesTenant   uint
	timesBound    bool
	timesCanceled bool
	timesNext     *time.Time
}

func (f *cronCtxRepo) UpsertByFlow(ctx context.Context, tr *model.EgoliteFlowCron) (*model.EgoliteFlowCron, error) {
	f.upsertTenant, f.upsertBound = tenant.FromContext(ctx)
	f.upsertCanceled = ctx.Err() != nil
	if f.upsertErr != nil {
		return nil, f.upsertErr
	}
	cp := *tr
	cp.ID = 77
	cp.TenantID = f.upsertTenant
	if f.cancelAfterUpsert != nil {
		f.cancelAfterUpsert()
	}
	return &cp, nil
}

func (f *cronCtxRepo) UpdateTimes(ctx context.Context, _ uint, next, last *time.Time) error {
	f.timesCalls++
	f.timesTenant, f.timesBound = tenant.FromContext(ctx)
	f.timesCanceled = ctx.Err() != nil
	f.timesNext = next
	return nil
}

// cronFlowRepo 只给 Upsert 的归属/纯读闸提供 flow 行。
type cronFlowRepo struct {
	EgoFlowRepository
	flow *model.EgoliteFlow
}

func (f *cronFlowRepo) GetForUser(_ context.Context, _ uint, _ uint) (*model.EgoliteFlow, error) {
	cp := *f.flow
	return &cp, nil
}

func newCronCtxFlowRepo(flowID uint) *cronFlowRepo {
	return &cronFlowRepo{flow: &model.EgoliteFlow{
		ID: flowID, UserID: 7, WritesJSON: []byte(`[]`),
	}}
}

func TestFlowCronUpsertTenantCtxAndCanceledRequest(t *testing.T) {
	prev := tenant.CurrentMode()
	t.Cleanup(func() { tenant.SetMode(prev) })

	cases := []struct {
		name    string
		mode    tenant.Mode
		tenant  uint
		wantCtx bool
	}{
		{name: "off-mode", mode: tenant.ModeOff},
		{name: "on-mode", mode: tenant.ModeOn, tenant: 42, wantCtx: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tenant.SetMode(tc.mode)

			base, cancel := context.WithCancel(context.Background())
			defer cancel()
			var ctx context.Context = base
			if tc.tenant != 0 {
				ctx = tenant.OnlyTenant(base, tc.tenant)
			}

			repo := &cronCtxRepo{cancelAfterUpsert: cancel}
			svc := NewEgoFlowCronService(repo, newCronCtxFlowRepo(9), nil)
			t.Cleanup(func() { svc.unregister(9) })

			tr, err := svc.Upsert(ctx, 7, 9, UpsertCronRequest{CronExpr: "0 9 * * *"})
			if err != nil {
				t.Fatalf("挂载失败: %v", err)
			}
			if tr == nil || tr.ID != 77 {
				t.Fatalf("应返回仓储给出的最终行: %+v", tr)
			}
			if repo.upsertCanceled {
				t.Error("UpsertByFlow 收到已取消的请求 ctx")
			}
			if repo.timesCalls != 1 {
				t.Fatalf("调度记账次数=%d want=1", repo.timesCalls)
			}
			if repo.timesNext == nil {
				t.Error("调度记账必须写入 next_run_at（请求取消不该把记账空着）")
			}
			if repo.timesCanceled {
				t.Error("调度记账用了已取消的请求 ctx——收口记账必须走 WithoutCancel")
			}
			if tc.wantCtx {
				if !repo.upsertBound || repo.upsertTenant != tc.tenant {
					t.Errorf("UpsertByFlow ctx 丢了租户: bound=%v tenant=%d want=%d",
						repo.upsertBound, repo.upsertTenant, tc.tenant)
				}
				if !repo.timesBound || repo.timesTenant != tc.tenant {
					t.Errorf("调度记账 ctx 丢了租户: bound=%v tenant=%d want=%d",
						repo.timesBound, repo.timesTenant, tc.tenant)
				}
			}
		})
	}
}

// F-S061-03 同族：仓储报失败时 API 返回失败，则**不能**改动已经在跑的调度
// 条目（旧实现先 unregister 再落库：失败后触发器停摆而用户只看到一条报错）。
func TestFlowCronUpsertFailureLeavesLiveScheduleIntact(t *testing.T) {
	repo := &cronCtxRepo{upsertErr: errors.New("db down")}
	svc := NewEgoFlowCronService(repo, newCronCtxFlowRepo(9), nil)
	svc.entryIDs[9] = cronv3.EntryID(987654321) // 该 flow 之前已挂载且在跑

	if _, err := svc.Upsert(context.Background(), 7, 9, UpsertCronRequest{CronExpr: "0 9 * * *"}); err == nil {
		t.Fatal("仓储失败必须返回错误")
	}
	if _, ok := svc.entryIDs[9]; !ok {
		t.Fatal("仓储失败后调度条目被摘——API 报失败而触发器实际停摆")
	}
	if repo.timesCalls != 0 {
		t.Fatalf("仓储失败不该记账: timesCalls=%d", repo.timesCalls)
	}
	// 假 EntryID 不对应真实调度条目，直接清 map，别去碰 TaskManager。
	delete(svc.entryIDs, 9)
}
