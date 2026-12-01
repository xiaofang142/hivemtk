package egolite

// F-S061-03 回归（DB 腿）。三件事：
//   - on 模式下 Publish 不再因为 context.Background() 丢租户而失败；
//   - on 模式下 cron Upsert 不再「行已落库、回读被拒 → API 报失败」；
//   - cron Upsert 的回读失败与写在同一事务里整体回滚：API 报失败 ⇔ 库里没有
//     这条变更（新建不出行、已有行保持原值），不会留下下次 RestoreAll 才被
//     调度的 enabled 触发器。
//
// testutil.NewTestDB 在测试库不可达时按设计 t.Skipf（本地无 PG 时本文件整体 SKIP，
// 无 DB 的标准由 flow_ctx_tenant_test.go 覆盖）。

import (
	"context"
	"errors"
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"

	"gorm.io/gorm"
)

func TestFlowPublishOnModeDBKeepsTenant(t *testing.T) {
	prev := tenant.CurrentMode()
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() { tenant.SetMode(prev) })

	db := testutil.NewTestDB(t, &model.EgoliteFlow{})
	if db == nil {
		t.Fatal("测试库不可用")
	}
	flowRepo := NewEgoFlowRepositoryWithDB(db)
	svc := NewEgoFlowService(flowRepo, nil)
	ctx := tenant.OnlyTenant(context.Background(), 42)

	f, _, err := svc.Save(ctx, 7, 0, SaveRequest{
		Name: "on-mode 发布", Domains: []string{"github.com"}, Script: benignScript,
	})
	if err != nil {
		t.Fatalf("保存失败: %v", err)
	}
	// 自证隔离回调在本连接上生效：无租户绑定的读必须 fail-closed。
	// 否则本用例在旧实现下也可能"碰巧"通过，红绿判据就失效了。
	if _, err := flowRepo.GetForUser(context.Background(), f.ID, 7); err == nil {
		t.Fatal("on 模式无租户 ctx 竟能读到 flow——隔离回调未生效，本用例失去意义")
	}

	p, err := svc.Publish(ctx, 7, f.ID)
	if err != nil {
		t.Fatalf("on 模式发布必须成功（旧实现 Background 被隔离回调拒绝）: %v", err)
	}
	if p.Status != model.EgoFlowPublished {
		t.Fatalf("发布后应 published，got %s", p.Status)
	}
	if p.TenantID != 42 {
		t.Fatalf("发布行租户应为 42，got %d", p.TenantID)
	}
}

func TestFlowCronUpsertOnModeDBKeepsTenant(t *testing.T) {
	prev := tenant.CurrentMode()
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() { tenant.SetMode(prev) })

	db := testutil.NewTestDB(t, &model.EgoliteFlow{}, &model.EgoliteFlowCron{})
	if db == nil {
		t.Fatal("测试库不可用")
	}
	flowRepo := NewEgoFlowRepositoryWithDB(db)
	cronRepo := NewEgoFlowCronRepositoryWithDB(db)
	flowSvc := NewEgoFlowService(flowRepo, nil)
	cronSvc := NewEgoFlowCronService(cronRepo, flowRepo, nil)
	ctx := tenant.OnlyTenant(context.Background(), 42)

	f, _, err := flowSvc.Save(ctx, 7, 0, SaveRequest{
		Name: "on-mode 定时", Domains: []string{"github.com"}, Script: benignScript,
	})
	if err != nil {
		t.Fatalf("保存失败: %v", err)
	}
	// 隔离回调自证（同 Publish 用例）。
	if _, err := cronSvc.Upsert(context.Background(), 7, f.ID, UpsertCronRequest{CronExpr: "0 9 * * *"}); err == nil {
		t.Fatal("on 模式无租户 ctx 竟能挂载——隔离回调未生效，本用例失去意义")
	}

	tr, err := cronSvc.Upsert(ctx, 7, f.ID, UpsertCronRequest{CronExpr: "0 9 * * *"})
	if err != nil {
		t.Fatalf("on 模式挂载必须成功（旧实现 Background 回读被隔离回调拒绝）: %v", err)
	}
	t.Cleanup(func() { cronSvc.unregister(f.ID) })
	if tr.ID == 0 || tr.TenantID != 42 {
		t.Fatalf("返回行应带 ID 与租户 42: %+v", tr)
	}
	if !tr.Enabled || tr.CronExpr != "0 9 * * *" {
		t.Fatalf("返回行应为 enabled 且表达式原样: %+v", tr)
	}
	// 记账（next_run_at）必须落库：applySchedule 的收口写走 WithoutCancel，
	// on 模式下租户不丢才能写进去。
	got, err := cronSvc.Get(ctx, 7, f.ID)
	if err != nil {
		t.Fatalf("回读触发器失败: %v", err)
	}
	if got.NextRunAt == nil {
		t.Fatalf("next_run_at 应已记账: %+v", got)
	}

	// 二次挂载：同一行更新，不产生第二条触发器。
	tr2, err := cronSvc.Upsert(ctx, 7, f.ID, UpsertCronRequest{CronExpr: "*/10 * * * *"})
	if err != nil {
		t.Fatalf("二次挂载失败: %v", err)
	}
	if tr2.ID != tr.ID || tr2.CronExpr != "*/10 * * * *" || tr2.TenantID != 42 {
		t.Fatalf("二次挂载应更新同一行: first=%+v second=%+v", tr, tr2)
	}
}

// armReadFailureOnWrite 在 UPDATE/CREATE 成功后把 failRead 置位，只让**写之后**的
// 回读失败：这正是 F-S061-03 描述的时刻（行已落库、handler 拿不到最终行）。
func armReadFailureOnWrite(db *gorm.DB, failRead *bool) {
	arm := func(*gorm.DB) { *failRead = true }
	_ = db.Callback().Update().After("gorm:update").Register("test:arm_read_fail_on_update", arm)
	_ = db.Callback().Create().After("gorm:create").Register("test:arm_read_fail_on_create", arm)
	_ = db.Callback().Query().Before("gorm:query").Register("test:fail_flow_cron_read", func(tx *gorm.DB) {
		if *failRead {
			_ = tx.AddError(errors.New("injected: cron row read-back failure"))
		}
	})
}

func disarmReadFailure(db *gorm.DB) {
	_ = db.Callback().Update().Remove("test:arm_read_fail_on_update")
	_ = db.Callback().Create().Remove("test:arm_read_fail_on_create")
	_ = db.Callback().Query().Remove("test:fail_flow_cron_read")
}

// 新建路径：回读失败 ⇒ 报错且**不留行**（旧实现 FirstOrCreate 先落库再 Background
// 重读，报错时 enabled 行已在库里，下次 RestoreAll 会调度它）。
func TestFlowCronUpsertCreateRollsBackOnReadFailure(t *testing.T) {
	prev := tenant.CurrentMode()
	tenant.SetMode(tenant.ModeOff)
	t.Cleanup(func() { tenant.SetMode(prev) })

	db := testutil.NewTestDB(t, &model.EgoliteFlow{}, &model.EgoliteFlowCron{})
	if db == nil {
		t.Fatal("测试库不可用")
	}
	flowRepo := NewEgoFlowRepositoryWithDB(db)
	cronRepo := NewEgoFlowCronRepositoryWithDB(db)
	flowSvc := NewEgoFlowService(flowRepo, nil)
	ctx := context.Background()

	f, _, err := flowSvc.Save(ctx, 7, 0, SaveRequest{
		Name: "回滚-新建", Domains: []string{"github.com"}, Script: benignScript,
	})
	if err != nil {
		t.Fatalf("保存失败: %v", err)
	}

	var failRead bool
	armReadFailureOnWrite(db, &failRead)
	defer disarmReadFailure(db)

	if _, err := cronRepo.UpsertByFlow(ctx, &model.EgoliteFlowCron{
		FlowID: f.ID, UserID: 7, CronExpr: "0 9 * * *", Enabled: true,
	}); err == nil {
		t.Fatal("回读失败必须返回错误")
	}
	failRead = false

	if _, err := cronRepo.GetByFlow(ctx, f.ID); !errors.Is(err, ErrFlowCronNotFound) {
		t.Fatalf("API 报失败后库里不得留下触发器行（否则下次启动会调度用户被告知从未创建的任务）: %v", err)
	}
}

// 更新路径：回读失败 ⇒ 报错且**已有行保持原值**（旧实现 Assign 已写进库，
// 报错后前端/调度看到的是新表达式，与 API 结论相反）。
func TestFlowCronUpsertUpdateRollsBackOnReadFailure(t *testing.T) {
	prev := tenant.CurrentMode()
	tenant.SetMode(tenant.ModeOff)
	t.Cleanup(func() { tenant.SetMode(prev) })

	db := testutil.NewTestDB(t, &model.EgoliteFlow{}, &model.EgoliteFlowCron{})
	if db == nil {
		t.Fatal("测试库不可用")
	}
	flowRepo := NewEgoFlowRepositoryWithDB(db)
	cronRepo := NewEgoFlowCronRepositoryWithDB(db)
	flowSvc := NewEgoFlowService(flowRepo, nil)
	ctx := context.Background()

	f, _, err := flowSvc.Save(ctx, 7, 0, SaveRequest{
		Name: "回滚-更新", Domains: []string{"github.com"}, Script: benignScript,
	})
	if err != nil {
		t.Fatalf("保存失败: %v", err)
	}
	if _, err := cronRepo.UpsertByFlow(ctx, &model.EgoliteFlowCron{
		FlowID: f.ID, UserID: 7, CronExpr: "0 9 * * *", Enabled: true,
	}); err != nil {
		t.Fatalf("首次挂载失败: %v", err)
	}

	var failRead bool
	armReadFailureOnWrite(db, &failRead)
	defer disarmReadFailure(db)

	if _, err := cronRepo.UpsertByFlow(ctx, &model.EgoliteFlowCron{
		FlowID: f.ID, UserID: 7, CronExpr: "*/5 * * * *", Enabled: false,
	}); err == nil {
		t.Fatal("回读失败必须返回错误")
	}
	failRead = false

	row, err := cronRepo.GetByFlow(ctx, f.ID)
	if err != nil {
		t.Fatalf("回读原行失败: %v", err)
	}
	if row.CronExpr != "0 9 * * *" || !row.Enabled {
		t.Fatalf("回读失败必须整体回滚，行应保持原值: %+v", row)
	}
}
