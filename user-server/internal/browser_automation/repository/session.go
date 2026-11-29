package repository

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"hivemtk-user/internal/browser_automation/model"

	"github.com/jackc/pgx/v5/pgconn"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// ErrInflightSessionConflict 同用户已有在途会话（DB 部分唯一索引兜底）。
// RunTask 的「先 count 再 create」在并发下存在 TOCTOU 窗口：两个请求同时读到 0，
// 各自插一条 created。应用层的 CountRunningByUser 只能缩小窗口，收口必须靠
// browser_sessions (tenant_id,user_id) WHERE created/active 的部分唯一索引
// （v3.120.0）。本哨兵把 23505 翻译成调用方能判的语义（→ ErrUserBusy），
// 而不是把一条裸 SQL 错误冒成 500。
var ErrInflightSessionConflict = errors.New("同用户已有在途浏览器会话（库级唯一约束）")

// BrowserSessionRepository 会话仓储
type BrowserSessionRepository interface {
	Create(ctx context.Context, s *model.BrowserSession) error
	GetByID(ctx context.Context, id, userID uint) (*model.BrowserSession, error)
	ListByTaskID(ctx context.Context, taskID, userID uint, page, limit int) ([]*model.BrowserSession, int64, error)
	ListByUser(ctx context.Context, userID uint, status string, page, limit int) ([]*model.BrowserSession, int64, error)
	UpdateStatus(ctx context.Context, id uint, status, errMsg string) error
	UpdateChromeTabID(ctx context.Context, id uint, tabID int) error
	// UpdateMetrics 步数计数收口（G9：hand_latency 恒 0 死列已移除，签名收窄）
	UpdateMetrics(ctx context.Context, id uint, total, success, failed int) error
	// UpdateSnapshot 页面快照落库（G9：原 UpdateTitleAndSnapshot 的 title 参数从未写入，已收窄）
	UpdateSnapshot(ctx context.Context, id uint, snapshot string) error
	UpdateExtractedData(ctx context.Context, id uint, extractedData ExtractedJSON) error
	// UpdateArtifacts 反馈产物（截图 URL / LLM 总结）。G9：console_errors 不采集，参数已删。
	UpdateArtifacts(ctx context.Context, id uint, extractedData []byte, finalScreenshotURL, llmSummary string) error
	// FailRunningByUser Host 断连清理钩子：该用户所有 running session 置 failed，返回受影响 session 列表
	FailRunningByUser(ctx context.Context, userID uint, reason string) ([]*model.BrowserSession, error)
	HasSuccess(ctx context.Context, taskID uint) (bool, error)
	GetLatestByTaskID(ctx context.Context, taskID uint) (*model.BrowserSession, error)
	CountRunningByUser(ctx context.Context, userID uint) (int64, error)
	// CountRunningByTask 同任务运行中 session 数（RunTask 幂等防重）
	CountRunningByTask(ctx context.Context, userID, taskID uint) (int64, error)
	// FailStaleUnfinished 对账：某任务下在途且老于 before 的会话收口 failed（僵尸会话会永久占住并发闸）
	FailStaleUnfinished(ctx context.Context, taskID uint, before time.Time, reason string) (int64, error)
	// ListInFlightByTask 某任务下仍在途（created/active）的会话清单。
	// 与 CountRunningByTask 分工：计数用于闸门拒绝（只需知道有没有），清单用于生命周期收口
	// （必须知道是哪几条——收口方要逐条判「本进程有没有它在跑的执行协程」）。
	ListInFlightByTask(ctx context.Context, taskID uint) ([]*model.BrowserSession, error)
}

// ExtractedJSON extracted_data 列的 JSON 载荷（避免 repo 直接依赖 datatypes 的写法扩散）
type ExtractedJSON = []byte

type browserSessionRepo struct {
	db *gorm.DB
}

// NewBrowserSessionRepositoryWithDB 显式注入 gormDB（路由装配用，测试可替换）
func NewBrowserSessionRepositoryWithDB(db *gorm.DB) BrowserSessionRepository {
	return &browserSessionRepo{db: db}
}

func (r *browserSessionRepo) Create(ctx context.Context, s *model.BrowserSession) error {
	err := r.db.WithContext(ctx).Create(s).Error
	if err != nil && isInflightSessionConflict(err) {
		return fmt.Errorf("%w: %v", ErrInflightSessionConflict, err)
	}
	return err
}

// isInflightSessionConflict 判定是否为在途会话唯一索引冲突（23505）。
// 本仓连接未开 gorm TranslateError，拿到的是底层 *pgconn.PgError；错误串匹配
// 是兜底（既有成例：repository/bill.go 同口径），约束名必须一起认——把主键
// 或其他唯一键的冲突读成「用户忙」会把真正的写入损坏藏起来。
func isInflightSessionConflict(err error) bool {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		return pgErr.Code == "23505" && pgErr.ConstraintName == model.InflightSessionUniqueIndex
	}
	msg := err.Error()
	return strings.Contains(msg, "23505") && strings.Contains(msg, model.InflightSessionUniqueIndex)
}

func (r *browserSessionRepo) GetByID(ctx context.Context, id, userID uint) (*model.BrowserSession, error) {
	var s model.BrowserSession
	err := r.db.WithContext(ctx).Where("id = ? AND user_id = ?", id, userID).First(&s).Error
	if err != nil {
		return nil, err
	}
	return &s, nil
}

func (r *browserSessionRepo) ListByTaskID(ctx context.Context, taskID, userID uint, page, limit int) ([]*model.BrowserSession, int64, error) {
	if page <= 0 {
		page = 1
	}
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	q := r.db.WithContext(ctx).Model(&model.BrowserSession{}).Where("task_id = ? AND user_id = ?", taskID, userID)
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var list []*model.BrowserSession
	if err := q.Order("id DESC").Offset((page - 1) * limit).Limit(limit).Find(&list).Error; err != nil {
		return nil, 0, err
	}
	return list, total, nil
}

func (r *browserSessionRepo) ListByUser(ctx context.Context, userID uint, status string, page, limit int) ([]*model.BrowserSession, int64, error) {
	if page <= 0 {
		page = 1
	}
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	q := r.db.WithContext(ctx).Model(&model.BrowserSession{}).Where("user_id = ?", userID)
	if status != "" {
		q = q.Where("status = ?", status)
	}
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var list []*model.BrowserSession
	if err := q.Order("id DESC").Offset((page - 1) * limit).Limit(limit).Find(&list).Error; err != nil {
		return nil, 0, err
	}
	return list, total, nil
}

// durationExpr 终态时长：在收口那一条 UPDATE 里由数据库算，起点
// COALESCE(started_at, created_at)（排队中就被判死的会话没进过 active，但它确实占了
// 一次完整的任务生命周期，留 0 等于显示成瞬时结束），终点与 completed_at 共用同一个
// now——两个值不同源就会各自漂。不做「读 started_at 再写差值」：批量收口一次结多行，
// 每行起点不同，应用侧算出的差值会把慢的那条压成快的那条。
// GREATEST(...,0) 兜时钟回拨：负耗时在监控页是「-2.0s」这种用户无法解释的值，比 0 更糟。
func durationExpr(now time.Time) clause.Expr {
	return gorm.Expr(
		"GREATEST(CAST(EXTRACT(EPOCH FROM (?::timestamptz) - COALESCE(started_at, created_at)) * 1000 AS BIGINT), 0)",
		now,
	)
}

func (r *browserSessionRepo) UpdateStatus(ctx context.Context, id uint, status, errMsg string) error {
	updates := map[string]any{"status": status, "error_msg": errMsg}
	switch status {
	case "active":
		now := time.Now()
		updates["started_at"] = &now
	case "completed", "failed", "stopped":
		now := time.Now()
		updates["completed_at"] = &now
		updates["duration_ms"] = durationExpr(now)
	}
	return r.db.WithContext(ctx).Model(&model.BrowserSession{}).Where("id = ?", id).Updates(updates).Error
}

func (r *browserSessionRepo) UpdateChromeTabID(ctx context.Context, id uint, tabID int) error {
	return r.db.WithContext(ctx).Model(&model.BrowserSession{}).Where("id = ?", id).
		Update("chrome_tab_id", tabID).Error
}

func (r *browserSessionRepo) UpdateMetrics(ctx context.Context, id uint, total, success, failed int) error {
	return r.db.WithContext(ctx).Model(&model.BrowserSession{}).Where("id = ?", id).Updates(map[string]any{
		"total_steps":   total,
		"success_steps": success,
		"failed_steps":  failed,
	}).Error
}

func (r *browserSessionRepo) UpdateSnapshot(ctx context.Context, id uint, snapshot string) error {
	if snapshot == "" {
		return nil
	}
	return r.db.WithContext(ctx).Model(&model.BrowserSession{}).Where("id = ?", id).
		Update("snapshot", snapshot).Error
}

// UpdateExtractedData 合并后的 extract 结果落库（executor 负责合并，repo 只写列）
func (r *browserSessionRepo) UpdateExtractedData(ctx context.Context, id uint, extractedData ExtractedJSON) error {
	if len(extractedData) == 0 {
		return nil
	}
	return r.db.WithContext(ctx).Model(&model.BrowserSession{}).Where("id = ?", id).
		Update("extracted_data", extractedData).Error
}

func (r *browserSessionRepo) UpdateArtifacts(ctx context.Context, id uint, extractedData ExtractedJSON, finalScreenshotURL, llmSummary string) error {
	updates := map[string]any{}
	if len(extractedData) > 0 {
		updates["extracted_data"] = extractedData
	}
	if finalScreenshotURL != "" {
		updates["final_screenshot_url"] = finalScreenshotURL
	}
	if llmSummary != "" {
		updates["llm_summary"] = llmSummary
	}
	if len(updates) == 0 {
		return nil
	}
	return r.db.WithContext(ctx).Model(&model.BrowserSession{}).Where("id = ?", id).Updates(updates).Error
}

func (r *browserSessionRepo) FailRunningByUser(ctx context.Context, userID uint, reason string) ([]*model.BrowserSession, error) {
	var running []*model.BrowserSession
	if err := r.db.WithContext(ctx).Where("user_id = ? AND status IN ?", userID, []string{"created", "active"}).Find(&running).Error; err != nil {
		return nil, err
	}
	if len(running) == 0 {
		return nil, nil
	}
	now := time.Now()
	ids := make([]uint, 0, len(running))
	for _, s := range running {
		ids = append(ids, s.ID)
	}
	if err := r.db.WithContext(ctx).Model(&model.BrowserSession{}).Where("id IN ?", ids).Updates(map[string]any{
		"status":       "failed",
		"error_msg":    reason,
		"completed_at": &now,
		"duration_ms":  durationExpr(now),
	}).Error; err != nil {
		return nil, err
	}
	return running, nil
}

func (r *browserSessionRepo) HasSuccess(ctx context.Context, taskID uint) (bool, error) {
	var n int64
	err := r.db.WithContext(ctx).Model(&model.BrowserSession{}).
		Where("task_id = ? AND status = ?", taskID, "completed").Count(&n).Error
	return n > 0, err
}

func (r *browserSessionRepo) GetLatestByTaskID(ctx context.Context, taskID uint) (*model.BrowserSession, error) {
	var s model.BrowserSession
	err := r.db.WithContext(ctx).Where("task_id = ?", taskID).Order("id DESC").First(&s).Error
	if err != nil {
		return nil, err
	}
	return &s, nil
}

func (r *browserSessionRepo) CountRunningByUser(ctx context.Context, userID uint) (int64, error) {
	var n int64
	err := r.db.WithContext(ctx).Model(&model.BrowserSession{}).
		Where("user_id = ? AND status IN ?", userID, []string{"created", "active"}).Count(&n).Error
	return n, err
}

// CountRunningByTask 同任务运行中 session 数（RunTask 幂等防重）
func (r *browserSessionRepo) CountRunningByTask(ctx context.Context, userID, taskID uint) (int64, error) {
	var n int64
	err := r.db.WithContext(ctx).Model(&model.BrowserSession{}).
		Where("user_id = ? AND task_id = ? AND status IN ?", userID, taskID, []string{"created", "active"}).Count(&n).Error
	return n, err
}

// FailStaleUnfinished 对账器专用：把某任务下 created/active 且创建于 before 之前的会话收口为 failed。
// before 由调用方给（不是无条件按 task_id 收口）：对账判据以「任务快照超出自身执行预算」为门槛，
// 会话侧再设一道时间下限，避免把刚创建、正要被新一轮执行使用的行判死。
// 条件更新（status IN 在途态）保证与执行协程同刻收口时后到者自动让位，real 终态不被覆盖。
func (r *browserSessionRepo) FailStaleUnfinished(ctx context.Context, taskID uint, before time.Time, reason string) (int64, error) {
	now := time.Now()
	res := r.db.WithContext(ctx).Model(&model.BrowserSession{}).
		Where("task_id = ? AND status IN ? AND created_at <= ?", taskID, []string{"created", "active"}, before).
		Updates(map[string]any{"status": "failed", "error_msg": reason, "completed_at": &now, "duration_ms": durationExpr(now)})
	if res.Error != nil {
		return 0, res.Error
	}
	return res.RowsAffected, nil
}

// ListInFlightByTask 不带 user_id 条件：调用方是「任务已被删除」的级联收口，
// 归属只由任务侧那道 SoftDelete（id + user_id）判定一次；任务确属该用户后，
// 这个任务下的在途会话就是它的会话，不再重复设一层过滤。
func (r *browserSessionRepo) ListInFlightByTask(ctx context.Context, taskID uint) ([]*model.BrowserSession, error) {
	var list []*model.BrowserSession
	err := r.db.WithContext(ctx).
		Where("task_id = ? AND status IN ?", taskID, []string{"created", "active"}).
		Order("id ASC").Find(&list).Error
	if err != nil {
		return nil, err
	}
	return list, nil
}
