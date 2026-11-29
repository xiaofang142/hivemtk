package cron

import (
	"context"
	"errors"
	"fmt"
	georepo "hivemtk-user/internal/geo/repository"
	geoservice "hivemtk-user/internal/geo/service"
	opsservice "hivemtk-user/internal/ops/service"
	"hivemtk-user/internal/pkg/db"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/utils/logger"
	"hivemtk-user/internal/service"
	"sync"
	"time"

	"github.com/robfig/cron/v3"

	"hivemtk-user/internal/repository"
)

var (
	taskManager *TaskManager
	once        sync.Once
)

// cronLocation 是全部 cron 表达式的解释时区（审计 F-S002-10）。
//
// robfig/cron 默认按 time.Local 解释 spec，而容器里 time.Local 通常是 UTC：
// `0 30 3 * * *` 会变成 11:30 CST 才跑，与 DB 会话的 TimeZone=Asia/Shanghai
// 和业务口径（每日 03:30 本地）错开 8 小时。中国不实行夏令时，固定 +8 与
// Asia/Shanghai 等价且不依赖容器 tzdata，故用 FixedZone 钉死。
var cronLocation = time.FixedZone("CST", 8*3600)

type TaskManager struct {
	cron     *cron.Cron
	mu       sync.Mutex
	ctx      context.Context
	cancel   context.CancelFunc
	stopping context.Context
}

func newTaskManager() *TaskManager {
	ctx, cancel := context.WithCancel(context.Background())
	return &TaskManager{
		ctx: ctx, cancel: cancel,
		cron: cron.New(cron.WithSeconds(), cron.WithLocation(cronLocation), cron.WithChain(
			cron.SkipIfStillRunning(cron.PrintfLogger(logger.StdLogger())),
			// Recover 必须在 Skip 内侧，否则 panic 跳过令牌归还，任务会永久被跳过。
			cron.Recover(cron.PrintfLogger(logger.StdLogger())),
		)),
	}
}

func GetTaskManager() *TaskManager {
	once.Do(func() {
		taskManager = newTaskManager()
		taskManager.cron.Start()
	})
	return taskManager
}

// goTask 在 cron 自己的 goroutine 内同步执行，恢复、防重入和 Stop 都覆盖真实任务体。
func (tm *TaskManager) goTask(name string, fn func(ctx context.Context)) func() {
	return func() {
		ctx := tm.ctx
		if ctx == nil {
			ctx = context.Background()
		}
		if ctx.Err() == nil {
			fn(ctx)
		}
	}
}

func (tm *TaskManager) AddTask(spec string, cmd func()) (cron.EntryID, error) {
	tm.mu.Lock()
	defer tm.mu.Unlock()
	if tm.stopping != nil {
		return 0, errors.New("cron task manager is stopped")
	}
	return tm.cron.AddFunc(spec, func() {
		if tm.ctx.Err() == nil {
			cmd()
		}
	})
}

// Stop 停止新 tick，取消任务上下文，最多等待十秒排空；可重复或并发调用。
// 不配合上下文取消的任务无法强杀，超时必须由调用方记录。
func (tm *TaskManager) Stop(ctx context.Context) error {
	tm.mu.Lock()
	if tm.stopping == nil {
		tm.stopping = tm.cron.Stop()
		tm.cancel()
	}
	stopping := tm.stopping
	tm.mu.Unlock()
	wait, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	select {
	case <-stopping.Done():
		return nil
	case <-wait.Done():
		return fmt.Errorf("cron shutdown did not drain: %w", wait.Err())
	}
}

func (tm *TaskManager) RemoveTask(id cron.EntryID) {
	tm.mu.Lock()
	defer tm.mu.Unlock()
	tm.cron.Remove(id)
}

// fanoutTask 按活跃租户逐个执行后台任务。
//
// cron 交来的 ctx 不含租户，而带 tenant_id 列的表在 on 模式下要求绑定租户，
// 未绑定即被隔离守卫拒绝（活码、令牌、升级链规则都属此类）。
// Fanout 只在全部租户都失败时才把错误汇总回调用方，单租户失败由它就地出声并继续其余租户。
func fanoutTask(ctx context.Context, run func(ctx context.Context) error) error {
	_, err := tenant.Fanout(ctx, nil, func(ctx context.Context, _ uint) (int64, error) {
		return 0, run(ctx)
	})
	return err
}

func InitCron() {
	mgr := GetTaskManager()
	_, err := mgr.AddTask("0 * * * * *", func() {
		EmailListCron()
	})
	if err != nil {
		logger.Info(fmt.Sprintf("添加email列表定时任务失败 %s", err.Error()))
		panic(err)
	}

	_, err = mgr.AddTask("0 0 * * * *", func() {
		LiveCodeRotateCron()
	})
	if err != nil {
		logger.Info(fmt.Sprintf("添加活码轮询定时任务失败 %s", err.Error()))
		panic(err)
	}

	_, err = mgr.AddTask("0 30 3 * * *", func() {
		ChurnCalculationCron()
	})
	if err != nil {
		logger.Info(fmt.Sprintf("添加流失预测计算任务失败 %s", err.Error()))
		panic(err)
	}

	_, err = mgr.AddTask("0 0 4 * * *", func() {
		PasswordResetTokenCleanupCron()
	})
	if err != nil {
		logger.Info(fmt.Sprintf("添加密码重置令牌清理任务失败 %s", err.Error()))
		panic(err)
	}

	// 租户注入（specs/001-saas-multi-tenant T020）：必须走逐租户扇出。
	// cron 交来的 ctx 不含租户，而 bridge_accounts / message_hub / reach_delayed_outbound
	// 都带 tenant_id 列 —— on 模式下未绑定租户即被隔离守卫 fail-closed 拒绝，
	// 于是渠道快照恒空、延后出站永远不补投、孤儿出站永远不结算，
	// 现场只有每 5 分钟一行 "[BridgeReplay] 渠道快照读取失败: [tenant] 表 bridge_accounts 需要租户上下文但 ctx 未绑定"。
	// 与同文件的活码轮询 / 过期令牌清理 / 工单升级链同一口径：逐活跃租户各跑一遍。
	_, err = mgr.AddTask("0 */5 * * * *", mgr.goTask("bridge_offline_replay", func(ctx context.Context) {
		service.NewBridgeOfflineReplayService().RunOnceAllTenants(ctx)
	}))
	if err != nil {
		logger.Info(fmt.Sprintf("添加离线消息回扫定时任务失败 %s", err.Error()))
		panic(err)
	}

	_, err = mgr.AddTask("5 */5 * * * *", mgr.goTask("handoff_chain", func(ctx context.Context) {
		// 升级链规则存放在租户维的参数表里：不逐租户注入 ctx 则每轮每条会话都被守卫拒于门外。
		cerr := fanoutTask(ctx, func(ctx context.Context) error {
			_, nerr := service.NewHandoffChainService().RunCron(ctx, 200)
			return nerr
		})
		if cerr != nil {
			logger.Info(fmt.Sprintf("工单升级链定时任务执行失败 %s", cerr.Error()))
		}
	}))
	if err != nil {
		logger.Info(fmt.Sprintf("添加工单升级链定时任务失败 %s", err.Error()))
		panic(err)
	}

	// GEO 任务的模块闸（FR-5.6）：每次 tick 由 service.AllowWorker 判
	// 「任一租户开通 GEO 才跑」。worker 名 → 模块 key 的映射在
	// service.workerModuleKey；必须在 SetupGeoJobs 之前注入。
	geoservice.SetGeoJobModuleGate(service.AllowWorker)
	geoservice.SetupGeoJobs(mgr)
	// AV-04c 批次3：JobManager 不再持 *gorm.DB，分布式锁经 GeoJobLockRepository
	// 注入（连接不变：仍是本装配点的 db.GetDB() 句柄）。
	geoservice.GetGeoJobManager().SetJobManagerLockRepo(georepo.NewGeoJobLockRepositoryWithDB(db.GetDB()))

	_, err = mgr.AddTask("0 5 3 * * *", mgr.goTask("daily_backup", func(ctx context.Context) {
		if err := service.NewScheduleBackupService().CreateDailyBackup(ctx); err != nil {
			logger.Errorf("[Backup] 定时备份任务失败: %v", err)
		}
	}))
	if err != nil {
		logger.Info(fmt.Sprintf("添加每日自动备份定时任务失败 %s", err.Error()))
		panic(err)
	}
	logger.Info("[Backup] 每日自动备份 cron 已注册 (03:05:00)")
}

// ChurnCalculationCron 流失预测定时任务：从 customer_events 真实聚合全部客户行为并执行流失计算。
// 解决此前 churn_predictions 表永远为空（流失页面无真实数据）的断头功能问题。
//
// 租户注入（specs/001-saas-multi-tenant T020）：必须走 fanoutTask。
// cron 交来的 ctx 不含租户，而 customer_events / churn_predictions 都带
// tenant_id 列 —— on 模式下未绑定租户即被隔离守卫 fail-closed 拒绝，于是
// 整轮流失计算读不到任何行为数据、算不出任何预测（页面上就是「流失预测
// 永远是空的」），而且这条 cron 走的是 context.Background() 直连，
// 失败只会在日志里留一行，接口层完全无感。
//
// 与同文件的活码轮询 / 过期令牌清理同一口径：逐活跃租户各跑一遍。
func ChurnCalculationCron() {
	logger.Info("开始执行流失预测计算定时任务...")
	churnService := opsservice.NewChurnPredictionService()
	// tenant.Fanout 自己跨租户求和（fn 的第一个返回值），所以计数走它的返回值，
	// 不在回调里自己累加 —— 回调里的累加依赖扇出是串行的，那是实现细节，
	// 不是契约。
	total, err := tenant.Fanout(context.Background(), nil, func(ctx context.Context, _ uint) (int64, error) {
		n, err := churnService.RunChurnCalculationForAllCustomers(ctx)
		return int64(n), err
	})
	if err != nil {
		logger.Error(err, "流失预测计算定时任务执行失败")
		return
	}
	logger.Info(fmt.Sprintf("流失预测计算定时任务执行完成，覆盖客户数=%d", total))
}

// LiveCodeRotateCron 活码轮询定时任务
func LiveCodeRotateCron() {
	logger.Info("开始执行活码轮询定时任务...")

	liveCodeService := service.NewLiveCodeService()

	if err := fanoutTask(context.Background(), liveCodeService.RotateLiveCodes); err != nil {
		logger.Error(err, "活码轮询定时任务执行失败")
		return
	}

	logger.Info("活码轮询定时任务执行完成")
}

// PasswordResetTokenCleanupCron 密码重置令牌清理定时任务
func PasswordResetTokenCleanupCron() {
	logger.Info("开始执行密码重置令牌清理定时任务...")
	resetService := service.NewPasswordResetService(repository.NewPasswordResetTokenRepository(db.GetDB()))
	if err := fanoutTask(context.Background(), resetService.CleanupExpiredTokens); err != nil {
		logger.Error(err, "密码重置令牌清理定时任务执行失败")
		return
	}
	logger.Info("密码重置令牌清理定时任务执行完成")
}
