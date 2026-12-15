package service

import (
	"context"
	"fmt"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/repository"
)

// OperationLogService 操作日志门面服务
type OperationLogService struct {
	logRepo repository.OperationLogRepository
}

// NewOperationLogService 创建操作日志门面服务
func NewOperationLogService() *OperationLogService {
	return &OperationLogService{logRepo: repository.NewOperationLogRepository()}
}

// OperationLogView 操作日志视图（脱离 model 的 DTO）
type OperationLogView struct {
	ID           uint      `json:"id"`
	UserID       uint      `json:"user_id"`
	Username     string    `json:"username"`
	Action       string    `json:"action"`
	Module       string    `json:"module"`
	Resource     string    `json:"resource"`
	ResourceID   string    `json:"resource_id"`
	Detail       string    `json:"detail,omitempty"`
	IP           string    `json:"ip"`
	CreatedAt    time.Time `json:"created_at"`
	Rollbackable bool      `json:"rollbackable"`
}

func toOperationLogView(log *model.OperationLog) *OperationLogView {
	if log == nil {
		return nil
	}
	// 可回滚口径：操作带了旧值快照（update/delete 类写操作），才谈得上回滚
	return &OperationLogView{
		ID:           log.ID,
		UserID:       log.UserID,
		Username:     log.Username,
		Action:       log.Action,
		Module:       log.Module,
		Resource:     log.Resource,
		ResourceID:   log.ResourceID,
		Detail:       crmOperationDetail(log),
		IP:           log.IP,
		CreatedAt:    log.CreatedAt,
		Rollbackable: log.OldValue != "",
	}
}

// Create 写入操作日志（审计 sink 用，保持 Router→Service→Repository 分层）
func (s *OperationLogService) Create(ctx context.Context, log *model.OperationLog) error {
	return s.logRepo.Create(ctx, log)
}

// GetAll 获取操作日志列表
func (s *OperationLogService) GetAll(ctx context.Context, page, pageSize int, filters map[string]any) ([]*OperationLogView, int64, error) {
	if page < 1 {
		page = 1
	}
	if pageSize < 1 || pageSize > 50000 {
		pageSize = 20
	}
	logs, total, err := s.logRepo.GetAll(ctx, page, pageSize, filters)
	if err != nil {
		return nil, 0, err
	}
	out := make([]*OperationLogView, 0, len(logs))
	for _, l := range logs {
		out = append(out, toOperationLogView(l))
	}
	return out, total, nil
}

// GetAllKeyset 获取操作日志列表（keyset 分页）。
// cursor 为空表示首页；返回 nextCursor 为空表示已到末页。
func (s *OperationLogService) GetAllKeyset(ctx context.Context, cursor string, pageSize int, filters map[string]any) ([]*OperationLogView, int64, string, error) {
	if pageSize < 1 || pageSize > 50000 {
		pageSize = 20
	}
	logs, total, nextCursor, err := s.logRepo.GetAllKeyset(ctx, cursor, pageSize, filters)
	if err != nil {
		return nil, 0, "", err
	}
	out := make([]*OperationLogView, 0, len(logs))
	for _, l := range logs {
		out = append(out, toOperationLogView(l))
	}
	return out, total, nextCursor, nil
}

// GetByID 获取操作日志详情
func (s *OperationLogService) GetByID(ctx context.Context, id uint) (*OperationLogView, error) {
	log, err := s.logRepo.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if log == nil {
		return nil, nil
	}
	return toOperationLogView(log), nil
}

// GetByUserID 获取指定用户的操作日志
func (s *OperationLogService) GetByUserID(ctx context.Context, userID uint, page, pageSize int) ([]*OperationLogView, int64, error) {
	if page < 1 {
		page = 1
	}
	if pageSize < 1 || pageSize > 50000 {
		pageSize = 20
	}
	logs, total, err := s.logRepo.GetByUserID(ctx, userID, page, pageSize)
	if err != nil {
		return nil, 0, err
	}
	out := make([]*OperationLogView, 0, len(logs))
	for _, l := range logs {
		view := toOperationLogView(l)
		if view.Module == "crm" {
			view.ResourceID = ""
			view.Detail = ""
		}
		out = append(out, view)
	}
	return out, total, nil
}

// DeleteOldLogs 清理指定日期之前的操作日志
func (s *OperationLogService) DeleteOldLogs(ctx context.Context, cutoff time.Time) error {
	return s.logRepo.DeleteOldLogs(ctx, cutoff)
}

// DeleteByIDs 批量删除操作日志，返回删除条数
func (s *OperationLogService) DeleteByIDs(ctx context.Context, ids []uint) (int64, error) {
	return s.logRepo.DeleteByIDs(ctx, ids)
}

// Rollback 回滚一条操作日志：把日志中记录的 old_value 写回 new_value 快照位，
// 并追加一条 rollback 审计日志。诚实口径：old_value 为空的日志不可回滚。
func (s *OperationLogService) Rollback(ctx context.Context, id uint, operator string) (*model.OperationLog, error) {
	log, err := s.logRepo.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if log == nil {
		return nil, fmt.Errorf("日志 %d 不存在", id)
	}
	if log.OldValue == "" {
		return nil, fmt.Errorf("该操作无可回滚的旧值快照")
	}
	// FA-AUDITLOG-01：本功能仅做审计快照标记，不执行业务数据补偿。
	// 原实现在此处 UpdateNewValue(id, log.OldValue) 覆盖原 new_value——既没有恢复
	// Resource 指向的业务行，又销毁了"原操作新值"的审计证据。改为保留原日志不动，
	// 只追加一条不可改写的回滚审计记录（诚实快照语义，不宣称业务已回滚）。
	rollbackLog := &model.OperationLog{
		UserID:     log.UserID,
		Username:   operator,
		Action:     "rollback",
		Module:     log.Module,
		Resource:   log.Resource,
		ResourceID: log.ResourceID,
		Detail:     fmt.Sprintf("审计快照标记回滚 #%d（%s %s）—不含业务数据恢复", log.ID, log.Action, log.Resource),
		OldValue:   log.NewValue,
		NewValue:   log.OldValue,
	}
	if err := s.logRepo.Create(ctx, rollbackLog); err != nil {
		return nil, err
	}
	return rollbackLog, nil
}

// OperationLogStats 操作日志统计
type OperationLogStats struct {
	Total       int64            `json:"total"`
	ModuleStats map[string]int64 `json:"module_stats"`
	ActionStats map[string]int64 `json:"action_stats"`
	UserStats   map[string]int64 `json:"user_stats"`
}

// GetStatistics 获取操作日志统计（统计整表）
func (s *OperationLogService) GetStatistics(ctx context.Context) (*OperationLogStats, error) {
	logs, total, err := s.logRepo.GetAll(ctx, 1, 1000, nil)
	if err != nil {
		return nil, err
	}
	moduleStats := make(map[string]int64)
	actionStats := make(map[string]int64)
	userStats := make(map[string]int64)
	for _, log := range logs {
		moduleStats[log.Module]++
		actionStats[log.Action]++
		if log.Username != "" {
			userStats[log.Username]++
		}
	}
	return &OperationLogStats{
		Total:       total,
		ModuleStats: moduleStats,
		ActionStats: actionStats,
		UserStats:   userStats,
	}, nil
}

// ExportAll 导出操作日志（返回视图列表，controller 负责渲染 CSV）。
// filters 与列表接口同口径（user_id/action/module/start_time/end_time），
// 导出必须尊重调用方的筛选条件，不能永远全量。
func (s *OperationLogService) ExportAll(ctx context.Context, pageSize int, filters map[string]any) ([]*OperationLogView, error) {
	if pageSize <= 0 || pageSize > 50000 {
		pageSize = 10000
	}
	logs, _, err := s.logRepo.GetAll(ctx, 1, pageSize, filters)
	if err != nil {
		return nil, err
	}
	out := make([]*OperationLogView, 0, len(logs))
	for _, l := range logs {
		out = append(out, toOperationLogView(l))
	}
	return out, nil
}
