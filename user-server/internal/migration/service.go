package migration

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"hivemtk-user/internal/model"
	dbUtil "hivemtk-user/internal/pkg/db"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/utils"
	"hivemtk-user/internal/pkg/utils/logger"
	"hivemtk-user/internal/repository"
	"sync"
	"time"

	"gorm.io/gorm"
)

type RegistryInitializer func(*MigrationRegistry, *gorm.DB)

// ErrMigrationAlreadyRunning 另一条迁移链（本进程或其它实例）正在执行。
//
// 迁移链是平台级 DDL：并发执行不只是"慢"，而是两个执行者互相看不见对方的中间态
// （HasColumn 判完列还没加，另一侧就撞 42701/42710），败者把链中断在半途。
// 所以第二执行者一律快速失败，不排队、不重试。
var ErrMigrationAlreadyRunning = errors.New("已有迁移任务在执行，请等待其结束后重试")

// chainMutex 进程内串行化：HTTP 触发的升级、启动期升级与回滚同时只允许一条。
// 跨实例的互斥由会话级 advisory lock 承担（见 acquireAdvisoryLock）。
var chainMutex sync.Mutex

// migrationChainLockKey 迁移链的 advisory lock 键（"migrat" 的十六进制）。
// 全实例固定；与会话锁一样，进程崩溃时连接断开即自动释放，不会留下死锁。
const migrationChainLockKey int64 = 0x6D6967726174

// migrationLockWait 拿不到锁时短暂等待（对端可能刚好收尾），超时即报 already running。
const migrationLockWait = 5 * time.Second

// migrationRollbackTimeout 回滚的独立超时。
//
// 回滚用 context.WithoutCancel(reqCtx)：客户端断开不能把 Down 砍在 DDL 中间。
// 超时边界按"单版本 Down"给，远小于整链升级。
const migrationRollbackTimeout = 10 * time.Minute

// 仓储接口（便于无库单测注入失败/慢速桩；生产装配仍是 repository 实现）。
type upgradeTaskStore interface {
	Create(ctx context.Context, task *model.UpgradeTask) error
	GetByID(ctx context.Context, id uint) (*model.UpgradeTask, error)
	GetAll(ctx context.Context, page, pageSize int) ([]*model.UpgradeTask, int64, error)
	UpdateStatus(ctx context.Context, id uint, status string, progress int, currentStep int, stepDesc string, errorMessage string) error
}

type migrationRecordStore interface {
	Create(ctx context.Context, record *model.MigrationRecord) error
	GetAll(ctx context.Context) ([]*model.MigrationRecord, error)
	GetByVersion(ctx context.Context, version string) (*model.MigrationRecord, error)
	GetExecutedVersions(ctx context.Context) ([]string, error)
	Update(ctx context.Context, record *model.MigrationRecord) error
}

type MigrationService struct {
	registry       *MigrationRegistry
	db             *gorm.DB
	taskRepo       upgradeTaskStore
	recordRepo     migrationRecordStore
	checkpointRepo *repository.MigrationCheckpointRepository
}

// NewMigrationService 创建迁移服务实例(保留旧签名,兼容旧调用)
func NewMigrationService(registry *MigrationRegistry, db *gorm.DB, initFunc RegistryInitializer) *MigrationService {
	initFunc(registry, db)
	return &MigrationService{
		registry:       registry,
		db:             db,
		taskRepo:       repository.NewUpgradeTaskRepository(),
		recordRepo:     repository.NewMigrationRecordRepository(),
		checkpointRepo: repository.NewMigrationCheckpointRepository(),
	}
}

// NewMigrationServiceDefault 创建迁移服务实例(无 db,内部用 dbUtil.GetDB())
func NewMigrationServiceDefault(registry *MigrationRegistry, initFunc RegistryInitializer) *MigrationService {
	return NewMigrationService(registry, dbUtil.GetDB(), initFunc)
}

// ExecuteUpgrade 创建升级任务并异步执行迁移链。
//
// toVersion 为空表示"执行到最新"；非空必须是注册表里存在的版本，链只执行到该版本
// （含）。目标低于当前版本会被拒绝——本入口只做升级，降级走 Rollback。
//
// 已有一条链在跑时立即返回 ErrMigrationAlreadyRunning（进程内 Mutex + 跨实例
// advisory lock 两道闸，见 executeUpgradeAsync）。
func (s *MigrationService) ExecuteUpgrade(ctx context.Context, fromVersion, toVersion string) (*model.UpgradeTask, error) {
	if toVersion != "" {
		if _, ok := s.registry.Get(toVersion); !ok {
			return nil, fmt.Errorf("目标版本 %s 不在迁移注册表中", toVersion)
		}
	}
	if !chainMutex.TryLock() {
		return nil, ErrMigrationAlreadyRunning
	}
	task := &model.UpgradeTask{
		FromVersion: fromVersion,
		ToVersion:   toVersion,
		Status:      "pending",
	}
	if err := s.taskRepo.Create(ctx, task); err != nil {
		chainMutex.Unlock()
		return nil, err
	}

	// SafeGo：升级任务异步执行跑 DDL/数据迁移链，panic 不能击穿进程。
	// 互斥锁随 goroutine 生命周期释放（含 panic）。
	utils.SafeGo(ctx, "migration.execute_upgrade", func(_ context.Context) {
		defer chainMutex.Unlock()
		s.executeUpgradeAsync(ctx, task.ID, fromVersion, toVersion)
	})
	return task, nil
}

// WaitForTask 阻塞等待升级任务完成（main 启动期保证 audit 表就绪）
//
// 超时或任务失败返回 error；成功（completed）返回 nil。
// 通过轮询 upgrade_tasks 表 status 字段实现，间隔 200ms。
func (s *MigrationService) WaitForTask(ctx context.Context, taskID uint, timeout time.Duration) error {
	if timeout <= 0 {
		timeout = 60 * time.Second
	}
	deadline := time.Now().Add(timeout)
	for {
		task, err := s.taskRepo.GetByID(ctx, taskID)
		if err != nil {
			return fmt.Errorf("查询 upgrade_tasks 失败: %w", err)
		}
		if task == nil {
			return fmt.Errorf("upgrade_task %d not found", taskID)
		}
		switch task.Status {
		case "completed":
			return nil
		case "failed":
			return fmt.Errorf("upgrade_task %d failed: %s", taskID, task.ErrorMessage)
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("等待 upgrade_task %d 超时（%v）", taskID, timeout)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(200 * time.Millisecond):
		}
	}
}

// acquireAdvisoryLock 取跨实例迁移闸。acquired=false 时返回 ErrMigrationAlreadyRunning。
//
// 必须用 TryAdvisoryLockOnConn（把会话钉在独占连接上）：池句柄上加锁、另一次调用解锁
// 会落到池里别的连接，锁滞留而解锁静默失败（advisory_lock.go 已记录该实证）。
// s.db 为 nil 时无跨进程语义可做（无库环境/单测桩），只保留进程内 Mutex。
func (s *MigrationService) acquireAdvisoryLock(ctx context.Context) (*dbUtil.AdvisoryLockHandle, error) {
	if s.db == nil {
		return nil, nil
	}
	deadline := time.Now().Add(migrationLockWait)
	for {
		handle, acquired, err := dbUtil.TryAdvisoryLockOnConn(ctx, s.db, migrationChainLockKey)
		if err != nil {
			return nil, fmt.Errorf("获取迁移 advisory lock 失败: %w", err)
		}
		if acquired {
			return handle, nil
		}
		if time.Now().After(deadline) {
			return nil, ErrMigrationAlreadyRunning
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(200 * time.Millisecond):
		}
	}
}

// releaseAdvisoryLock 解锁并归还独占连接；失败只记日志（连接断开本身会释放会话锁）。
func releaseAdvisoryLock(handle *dbUtil.AdvisoryLockHandle) {
	if handle == nil {
		return
	}
	if err := handle.Release(context.Background()); err != nil {
		logger.Errorf("[Migration] 释放迁移 advisory lock 失败: %v", err)
	}
}

// executeUpgradeAsync 执行迁移链。调用方必须持有 chainMutex。
func (s *MigrationService) executeUpgradeAsync(parentCtx context.Context, taskID uint, fromVersion, toVersion string) {
	// 后台升级 goroutine 是平台级操作：它脱离请求 ctx（原先固定 context.Background()），
	// TENANT_MODE=on 时 upgrade_tasks 状态落库、migration_records 读写与 migration.Up 的
	// 租户表访问没有租户可绑，会被隔离 callback fail-closed —— 任务状态永远停在 pending，
	// WaitForTask 超时。走 tenant.WithSystemScope 豁免通道（与启动期调用点同源；
	// HTTP 触发的升级同样经这条后台链路，其请求 ctx 本就被这里丢弃，故不改变请求路径语义）。
	bgCtx := tenant.WithSystemScope(context.Background())

	fail := func(msg string) {
		if e := s.taskRepo.UpdateStatus(bgCtx, taskID, "failed", 0, 0, "升级失败", msg); e != nil {
			logger.Warnf("[Migration] 任务失败状态落库失败 taskID=%d: %v", taskID, e)
		}
		logger.Errorf("[Migration] 升级失败 taskID=%d: %s", taskID, msg)
	}

	lockHandle, err := s.acquireAdvisoryLock(bgCtx)
	if err != nil {
		fail(err.Error())
		return
	}
	defer releaseAdvisoryLock(lockHandle)

	if e := s.taskRepo.UpdateStatus(bgCtx, taskID, "running", 0, 0, "开始升级", ""); e != nil {
		logger.Warnf("[Migration] 任务状态落库失败 taskID=%d: %v", taskID, e)
	}

	// 已执行版本读取失败必须 fail-closed：把读错误当成"空集"会让 GetPending 返回
	// 全部注册迁移（含 v1.x），在已迁移库上重跑全局删除/回填，首个非幂等步骤即中断。
	executedVersions, err := s.recordRepo.GetExecutedVersions(bgCtx)
	if err != nil {
		fail(fmt.Sprintf("查询已执行迁移版本失败，拒绝重跑全链: %v", err))
		return
	}
	pendingMigrations := s.registry.GetPending(executedVersions)

	if toVersion != "" {
		currentVersion := highestVersion(executedVersions)
		if currentVersion != "" && compareVersions(toVersion, currentVersion) < 0 {
			fail(fmt.Sprintf("目标版本 %s 低于当前版本 %s：本入口只做升级，降级请用 /migration/rollback", toVersion, currentVersion))
			return
		}
		pendingMigrations = filterUpTo(pendingMigrations, toVersion)
	}

	if len(pendingMigrations) == 0 {
		if e := s.taskRepo.UpdateStatus(bgCtx, taskID, "completed", 100, 0, "无需升级", ""); e != nil {
			logger.Warnf("[Migration] 任务状态落库失败 taskID=%d: %v", taskID, e)
		}
		return
	}

	totalSteps := len(pendingMigrations)
	for i, migration := range pendingMigrations {
		currentStep := i + 1
		stepDesc := "执行迁移：" + migration.Name()

		progress := (currentStep * 100) / totalSteps
		if e := s.taskRepo.UpdateStatus(bgCtx, taskID, "running", progress, currentStep, stepDesc, ""); e != nil {
			logger.Warnf("[Migration] 任务进度落库失败 taskID=%d step=%d: %v", taskID, currentStep, e)
		}

		if err := migration.Up(bgCtx); err != nil {
			// 失败尝试落库（status=failed + 错误原因）：不动 completed 集合，下次启动
			// 会从该版本重试；失败版本/步骤同时写进任务行，不再只留在内存日志里。
			s.recordFailure(bgCtx, migration, err)
			if e := s.taskRepo.UpdateStatus(bgCtx, taskID, "failed", progress, currentStep,
				stepDesc, fmt.Sprintf("迁移 %s（%s）失败: %v", migration.Version(), migration.Name(), err)); e != nil {
				logger.Warnf("[Migration] 任务失败状态落库失败 taskID=%d: %v", taskID, e)
			}
			return
		}

		// DDL 已生效但版本记录没落库 = 下次启动会重跑该版本。不能记 completed：
		// 任务状态必须如实 failed，并把"已应用到哪个版本"写进 error_message 供运维重试。
		if err := s.recordCompleted(bgCtx, migration); err != nil {
			fail(fmt.Sprintf("迁移 %s 已执行，但版本记录落库失败（下次启动会重试该版本）: %v",
				migration.Version(), err))
			return
		}
	}

	if e := s.taskRepo.UpdateStatus(bgCtx, taskID, "completed", 100, totalSteps, "升级完成", ""); e != nil {
		logger.Warnf("[Migration] 任务完成状态落库失败 taskID=%d: %v", taskID, e)
	}
}

// recordCompleted 幂等写 completed 记录：既有行（此前 failed 尝试）改状态，无行才新建。
func (s *MigrationService) recordCompleted(ctx context.Context, m Migration) error {
	existing, err := s.recordRepo.GetByVersion(ctx, m.Version())
	if err == nil && existing != nil && existing.ID != 0 {
		existing.Name = m.Name()
		existing.Type = "database"
		existing.Status = "completed"
		existing.ExecutedAt = time.Now()
		existing.ExecutedBy = "system"
		existing.ErrorMessage = ""
		return s.recordRepo.Update(ctx, existing)
	}
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return fmt.Errorf("查询既有迁移记录失败: %w", err)
	}
	return s.recordRepo.Create(ctx, &model.MigrationRecord{
		Version:    m.Version(),
		Name:       m.Name(),
		Type:       "database",
		Status:     "completed",
		ExecutedAt: time.Now(),
		ExecutedBy: "system",
	})
}

// recordFailure 记录失败尝试（best effort；失败只记日志，任务行仍带版本与原因）。
func (s *MigrationService) recordFailure(ctx context.Context, m Migration, cause error) {
	msg := cause.Error()
	existing, err := s.recordRepo.GetByVersion(ctx, m.Version())
	if err == nil && existing != nil && existing.ID != 0 {
		existing.Name = m.Name()
		existing.Type = "database"
		existing.Status = "failed"
		existing.ExecutedAt = time.Now()
		existing.ExecutedBy = "system"
		existing.ErrorMessage = msg
		if e := s.recordRepo.Update(ctx, existing); e != nil {
			logger.Errorf("[Migration] 失败记录更新失败 version=%s: %v", m.Version(), e)
		}
		return
	}
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		logger.Errorf("[Migration] 查询迁移记录失败 version=%s: %v", m.Version(), err)
		return
	}
	if e := s.recordRepo.Create(ctx, &model.MigrationRecord{
		Version:      m.Version(),
		Name:         m.Name(),
		Type:         "database",
		Status:       "failed",
		ExecutedAt:   time.Now(),
		ExecutedBy:   "system",
		ErrorMessage: msg,
	}); e != nil {
		logger.Errorf("[Migration] 失败记录落库失败 version=%s: %v", m.Version(), e)
	}
}

// filterUpTo 只保留版本号 <= toVersion 的待执行迁移（toVersion 自身包含）。
func filterUpTo(pending []Migration, toVersion string) []Migration {
	out := make([]Migration, 0, len(pending))
	for _, m := range pending {
		if compareVersions(m.Version(), toVersion) <= 0 {
			out = append(out, m)
		}
	}
	return out
}

// highestVersion 取已执行版本中的最高版本（比较语义与迁移排序一致）。
func highestVersion(versions []string) string {
	best := ""
	for _, v := range versions {
		if best == "" || compareVersions(v, best) > 0 {
			best = v
		}
	}
	return best
}

func (s *MigrationService) GetUpgradeTask(ctx context.Context, id uint) (*model.UpgradeTask, error) {
	return s.taskRepo.GetByID(ctx, id)
}

func (s *MigrationService) GetUpgradeHistory(ctx context.Context, page, pageSize int) ([]*model.UpgradeTask, int64, error) {
	return s.taskRepo.GetAll(ctx, page, pageSize)
}

func (s *MigrationService) GetMigrationRecords(ctx context.Context) ([]*model.MigrationRecord, error) {
	return s.recordRepo.GetAll(ctx)
}

func (s *MigrationService) GetCurrentVersion(ctx context.Context) (string, error) {
	versions, err := s.recordRepo.GetExecutedVersions(ctx)
	if err != nil {
		return "", err
	}
	if len(versions) == 0 {
		return "v1.0.0", nil
	}
	// 不能取切片末元素：GetExecutedVersions 不保证顺序（无 ORDER BY），
	// current-version 与升级任务的 from_version 都依赖这里的确定性。
	return highestVersion(versions), nil
}

func (s *MigrationService) GetPendingMigrations(ctx context.Context) ([]Migration, error) {
	executedVersions, err := s.recordRepo.GetExecutedVersions(ctx)
	if err != nil {
		return nil, err
	}
	return s.registry.GetPending(executedVersions), nil
}

func (s *MigrationService) SaveCheckpoint(ctx context.Context, checkpoint string, data any) error {
	dataJSON, err := json.Marshal(data)
	if err != nil {
		return err
	}

	cp := &model.MigrationCheckpoint{
		Checkpoint: checkpoint,
		Data:       string(dataJSON),
	}
	return s.checkpointRepo.Upsert(ctx, cp)
}

func (s *MigrationService) GetCheckpoint(ctx context.Context, checkpoint string) (any, error) {
	cp, err := s.checkpointRepo.GetByCheckpoint(ctx, checkpoint)
	if err != nil {
		return nil, err
	}

	var data any
	if err := json.Unmarshal([]byte(cp.Data), &data); err != nil {
		return nil, err
	}
	return data, nil
}

// Rollback 回滚到 targetVersion（仅允许当前最高已执行版本）。
//
// 纪律（S025/F-S025-12）：
//   - 目标必须是**当前最高已执行版本**，否则中间版本回滚会让更高版本保持已应用而
//     schema 不再自洽（要降多级就按倒序逐次回滚）；
//   - 版本从未执行过（无 completed 记录）⇒ 明确报错，不返回"回滚成功"空操作；
//   - 与升级共用进程内 Mutex + advisory lock，Down 期间的并发升级被拒；
//   - 走 SystemScope + 脱离请求取消（WithoutCancel）+ 独立超时：TENANT_MODE=on 时
//     Down 的裸 SQL 不被隔离 callback 拒绝，客户端断开不会把 DDL 砍在中间。
func (s *MigrationService) Rollback(ctx context.Context, targetVersion string) error {
	migration, ok := s.registry.Get(targetVersion)
	if !ok {
		return errors.New("target version not found")
	}
	if !chainMutex.TryLock() {
		return ErrMigrationAlreadyRunning
	}
	defer chainMutex.Unlock()

	bgCtx := tenant.WithSystemScope(context.WithoutCancel(ctx))
	bgCtx, cancel := context.WithTimeout(bgCtx, migrationRollbackTimeout)
	defer cancel()

	lockHandle, err := s.acquireAdvisoryLock(bgCtx)
	if err != nil {
		return err
	}
	defer releaseAdvisoryLock(lockHandle)

	record, err := s.recordRepo.GetByVersion(bgCtx, targetVersion)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return fmt.Errorf("版本 %s 未执行过，无可回滚", targetVersion)
		}
		return fmt.Errorf("查询迁移记录失败: %w", err)
	}
	if record == nil || record.ID == 0 {
		return fmt.Errorf("版本 %s 未执行过，无可回滚", targetVersion)
	}
	if record.Status != "completed" {
		return fmt.Errorf("版本 %s 当前状态为 %s，不可回滚（只有 completed 的版本可回滚）", targetVersion, record.Status)
	}

	executedVersions, err := s.recordRepo.GetExecutedVersions(bgCtx)
	if err != nil {
		return fmt.Errorf("查询已执行版本失败，拒绝在未知状态下回滚: %w", err)
	}
	if current := highestVersion(executedVersions); current != "" && compareVersions(targetVersion, current) < 0 {
		return fmt.Errorf("只能回滚当前最高已执行版本 %s；请按版本倒序逐次回滚（目标 %s）", current, targetVersion)
	}

	if err := migration.Down(bgCtx); err != nil {
		return err
	}

	record.Status = "rolled_back"
	if e := s.recordRepo.Update(bgCtx, record); e != nil {
		return fmt.Errorf("回滚已执行但状态更新失败 version=%s: %w", targetVersion, e)
	}

	return nil
}
