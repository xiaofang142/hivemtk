package repository

import (
	"context"
	"errors"
	"strconv"
	"time"

	"hivemtk-user/internal/model"
	_db "hivemtk-user/internal/pkg/db"
	"hivemtk-user/internal/pkg/tenant"

	"gorm.io/gorm"
)

type WorkflowVersionRepository struct {
	db *gorm.DB
}

func NewWorkflowVersionRepository(db *gorm.DB) *WorkflowVersionRepository {
	return &WorkflowVersionRepository{db: db}
}

func (r *WorkflowVersionRepository) Save(ctx context.Context, w *model.WorkflowVersion) error {
	if r == nil || r.db == nil {
		return errors.New("workflow version repository not initialized")
	}
	if w == nil {
		return errors.New("workflow version: nil 不是保存对象")
	}
	if w.ID == 0 {
		return r.db.WithContext(ctx).Create(w).Error
	}
	return _db.SaveWholeRow(r.db.WithContext(ctx), w)
}

func (r *WorkflowVersionRepository) GetByID(ctx context.Context, id uint) (*model.WorkflowVersion, error) {
	if r == nil || r.db == nil {
		return nil, errors.New("workflow version repository not initialized")
	}
	var w model.WorkflowVersion
	if err := r.db.WithContext(ctx).First(&w, id).Error; err != nil {
		return nil, err
	}
	return &w, nil
}

func (r *WorkflowVersionRepository) GetLatestPublished(ctx context.Context, workflowID string) (*model.WorkflowVersion, error) {
	if r == nil || r.db == nil {
		return nil, errors.New("workflow version repository not initialized")
	}
	var w model.WorkflowVersion
	if err := r.db.WithContext(ctx).
		Where("workflow_id = ? AND status = ?", workflowID, model.WorkflowStatusPublished).
		Order("version DESC").
		First(&w).Error; err != nil {
		return nil, err
	}
	return &w, nil
}

func (r *WorkflowVersionRepository) GetByWorkflowIDAndVersion(ctx context.Context, workflowID string, version int) (*model.WorkflowVersion, error) {
	if r == nil || r.db == nil {
		return nil, errors.New("workflow version repository not initialized")
	}
	var w model.WorkflowVersion
	if err := r.db.WithContext(ctx).
		Where("workflow_id = ? AND version = ?", workflowID, version).
		First(&w).Error; err != nil {
		return nil, err
	}
	return &w, nil
}

func (r *WorkflowVersionRepository) ListVersions(ctx context.Context, workflowID string) ([]model.WorkflowVersion, error) {
	if r == nil || r.db == nil {
		return nil, errors.New("workflow version repository not initialized")
	}
	var list []model.WorkflowVersion
	if err := r.db.WithContext(ctx).
		Where("workflow_id = ?", workflowID).
		Order("version DESC").
		Find(&list).Error; err != nil {
		return nil, err
	}
	return list, nil
}

func (r *WorkflowVersionRepository) ListAll(ctx context.Context, workflowID, status, keyword string, page, pageSize int) ([]model.WorkflowVersion, int64, error) {
	if r == nil || r.db == nil {
		return nil, 0, errors.New("workflow version repository not initialized")
	}
	if page < 1 {
		page = 1
	}
	if pageSize < 1 || pageSize > 200 {
		pageSize = 20
	}
	q := r.db.WithContext(ctx).Model(&model.WorkflowVersion{})
	if workflowID != "" {
		q = q.Where("workflow_id = ?", workflowID)
	}
	if status != "" {
		q = q.Where("status = ?", status)
	}
	if keyword != "" {
		like := "%" + keyword + "%"
		q = q.Where("(name LIKE ? OR workflow_id LIKE ?)", like, like)
	}
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var list []model.WorkflowVersion
	err := q.Order("updated_at DESC").
		Offset((page - 1) * pageSize).Limit(pageSize).
		Find(&list).Error
	return list, total, err
}

func (r *WorkflowVersionRepository) DeleteByID(ctx context.Context, id uint) error {
	if r == nil || r.db == nil {
		return errors.New("workflow version repository not initialized")
	}
	res := r.db.WithContext(ctx).Where("id = ?", id).Delete(&model.WorkflowVersion{})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return gorm.ErrRecordNotFound
	}
	return nil
}

func (r *WorkflowVersionRepository) UpdateStatus(ctx context.Context, id uint, status string) error {
	if r == nil || r.db == nil {
		return errors.New("workflow version repository not initialized")
	}
	res := r.db.WithContext(ctx).Model(&model.WorkflowVersion{}).
		Where("id = ?", id).
		Update("status", status)
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return gorm.ErrRecordNotFound
	}
	return nil
}

func (r *WorkflowVersionRepository) UpdateDraft(ctx context.Context, w *model.WorkflowVersion, expectedRevision int) (int64, error) {
	if r == nil || r.db == nil {
		return 0, errors.New("workflow version repository not initialized")
	}
	if w == nil {
		return 0, errors.New("workflow version: nil 不是保存对象")
	}
	tenantID := tenant.WriteTenantID(ctx)
	if tenantID == 0 {
		return 0, errors.New("workflow version tenant context required")
	}
	res := r.db.WithContext(ctx).Model(&model.WorkflowVersion{}).
		Where("tenant_id = ? AND id = ? AND status = ? AND revision = ?", tenantID, w.ID, model.WorkflowStatusDraft, expectedRevision).
		Updates(map[string]any{
			"name":        w.Name,
			"description": w.Description,
			"definition":  w.Definition,
			"changelog":   w.Changelog,
			"revision":    expectedRevision + 1,
			"updated_at":  time.Now(),
		})
	if res.Error != nil {
		return 0, res.Error
	}
	return res.RowsAffected, nil
}

func (r *WorkflowVersionRepository) UpdateMetadataCAS(ctx context.Context, w *model.WorkflowVersion, expectedRevision int) (int64, error) {
	if r == nil || r.db == nil {
		return 0, errors.New("workflow version repository not initialized")
	}
	if w == nil {
		return 0, errors.New("workflow version: nil 不是保存对象")
	}
	tenantID := tenant.WriteTenantID(ctx)
	if tenantID == 0 {
		return 0, errors.New("workflow version tenant context required")
	}
	res := r.db.WithContext(ctx).Model(&model.WorkflowVersion{}).
		Where("tenant_id = ? AND id = ? AND status = ? AND revision = ?", tenantID, w.ID, w.Status, expectedRevision).
		Updates(map[string]any{
			"name":        w.Name,
			"description": w.Description,
			"changelog":   w.Changelog,
			"revision":    expectedRevision + 1,
			"updated_at":  time.Now(),
		})
	if res.Error != nil {
		return 0, res.Error
	}
	return res.RowsAffected, nil
}

func (r *WorkflowVersionRepository) PublishDraft(ctx context.Context, id uint, expectedRevision int) (int64, error) {
	if r == nil || r.db == nil {
		return 0, errors.New("workflow version repository not initialized")
	}
	tenantID := tenant.WriteTenantID(ctx)
	if tenantID == 0 {
		return 0, errors.New("workflow version tenant context required")
	}
	res := r.db.WithContext(ctx).Model(&model.WorkflowVersion{}).
		Where("tenant_id = ? AND id = ? AND status = ? AND revision = ?", tenantID, id, model.WorkflowStatusDraft, expectedRevision).
		Updates(map[string]any{
			"status":     model.WorkflowStatusPublished,
			"revision":   expectedRevision + 1,
			"updated_at": time.Now(),
		})
	if res.Error != nil {
		return 0, res.Error
	}
	return res.RowsAffected, nil
}

func (r *WorkflowVersionRepository) TransitionStatus(ctx context.Context, id uint, from, to string) (int64, error) {
	if r == nil || r.db == nil {
		return 0, errors.New("workflow version repository not initialized")
	}
	res := r.db.WithContext(ctx).Model(&model.WorkflowVersion{}).
		Where("id = ? AND status = ?", id, from).
		Update("status", to)
	if res.Error != nil {
		return 0, res.Error
	}
	return res.RowsAffected, nil
}

func (r *WorkflowVersionRepository) CountByWorkflowID(ctx context.Context, workflowID string) (int64, error) {
	if r == nil || r.db == nil {
		return 0, errors.New("workflow version repository not initialized")
	}
	var count int64
	if err := r.db.WithContext(ctx).Model(&model.WorkflowVersion{}).
		Where("workflow_id = ?", workflowID).
		Count(&count).Error; err != nil {
		return 0, err
	}
	return count, nil
}

type WorkflowExecutionRepository struct {
	db *gorm.DB
}

func NewWorkflowExecutionRepository(db *gorm.DB) *WorkflowExecutionRepository {
	return &WorkflowExecutionRepository{db: db}
}

func (r *WorkflowExecutionRepository) Create(ctx context.Context, e *model.WorkflowExecution) error {
	if r == nil || r.db == nil {
		return errors.New("workflow execution repository not initialized")
	}
	return r.db.WithContext(ctx).Create(e).Error
}

func (r *WorkflowExecutionRepository) GetByID(ctx context.Context, id uint) (*model.WorkflowExecution, error) {
	if r == nil || r.db == nil {
		return nil, errors.New("workflow execution repository not initialized")
	}
	var e model.WorkflowExecution
	if err := r.db.WithContext(ctx).First(&e, id).Error; err != nil {
		return nil, err
	}
	return &e, nil
}

func (r *WorkflowExecutionRepository) Update(ctx context.Context, e *model.WorkflowExecution) error {
	if r == nil || r.db == nil {
		return errors.New("workflow execution repository not initialized")
	}
	if e == nil || e.ID == 0 {
		return errors.New("workflow execution: 缺主键，不能整行回写")
	}
	return _db.SaveWholeRow(r.db.WithContext(ctx), e)
}

var ErrExecutionStatusFenced = errors.New("workflow execution: 状态栅栏拦截（旧状态不允许本次迁移）")

func (r *WorkflowExecutionRepository) UpdateStatusFenced(ctx context.Context, id uint, fields map[string]any, fromStatuses []string) (bool, error) {
	if r == nil || r.db == nil {
		return false, errors.New("workflow execution repository not initialized")
	}
	q := r.db.WithContext(ctx).Model(&model.WorkflowExecution{}).Where("id = ?", id)
	if len(fromStatuses) > 0 {
		q = q.Where("status IN ?", fromStatuses)
	} else {
		q = q.Where("status <> ?", model.WorkflowExecTerminated)
	}
	res := q.Updates(fields)
	if res.Error != nil {
		return false, res.Error
	}
	return res.RowsAffected > 0, nil
}

func (r *WorkflowExecutionRepository) UpdateFields(ctx context.Context, id uint, fields map[string]any) error {
	if r == nil || r.db == nil {
		return errors.New("workflow execution repository not initialized")
	}
	return r.db.WithContext(ctx).Model(&model.WorkflowExecution{}).
		Where("id = ?", id).
		Updates(fields).Error
}

func (r *WorkflowExecutionRepository) List(ctx context.Context, workflowID, status string, page, pageSize int) ([]model.WorkflowExecution, int64, error) {
	if r == nil || r.db == nil {
		return nil, 0, errors.New("workflow execution repository not initialized")
	}
	if page < 1 {
		page = 1
	}
	if pageSize < 1 || pageSize > 200 {
		pageSize = 20
	}
	q := r.db.WithContext(ctx).Model(&model.WorkflowExecution{})
	if workflowID != "" {
		q = q.Where("workflow_id = ?", workflowID)
	}
	if status != "" {
		q = q.Where("status = ?", status)
	}
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var list []model.WorkflowExecution
	err := q.Order("started_at DESC").
		Offset((page - 1) * pageSize).Limit(pageSize).
		Find(&list).Error
	return list, total, err
}

func (r *WorkflowExecutionRepository) FindStuck(ctx context.Context, threshold time.Time, limit int) ([]model.WorkflowExecution, error) {
	if r == nil || r.db == nil {
		return nil, errors.New("workflow execution repository not initialized")
	}
	if limit <= 0 {
		limit = 50
	}
	var list []model.WorkflowExecution
	err := r.db.WithContext(ctx).
		Where("status = ? AND started_at < ?", model.WorkflowExecRunning, threshold).
		Order("started_at ASC").
		Limit(limit).
		Find(&list).Error
	return list, err
}

func (r *WorkflowExecutionRepository) CountByWorkflowVersion(ctx context.Context, workflowID string, version int) (int64, error) {
	if r == nil || r.db == nil {
		return 0, errors.New("workflow execution repository not initialized")
	}
	var n int64
	if err := r.db.WithContext(ctx).Model(&model.WorkflowExecution{}).
		Where("workflow_id = ? AND version = ?", workflowID, version).
		Count(&n).Error; err != nil {
		return 0, err
	}
	return n, nil
}

func (r *WorkflowExecutionRepository) CountSubflowChildren(ctx context.Context, parentExecID uint, parentNodeID, subWorkflowID string) (int64, error) {
	if r == nil || r.db == nil {
		return 0, errors.New("workflow execution repository not initialized")
	}
	var n int64
	if err := r.db.WithContext(ctx).Model(&model.WorkflowExecution{}).
		Where("workflow_id = ?", subWorkflowID).
		Where("trigger_payload->>'_parent_exec_id' = ?", strconv.FormatUint(uint64(parentExecID), 10)).
		Where("trigger_payload->>'_parent_node_id' = ?", parentNodeID).
		Count(&n).Error; err != nil {
		return 0, err
	}
	return n, nil
}

type WorkflowNodeExecutionRepository struct {
	db *gorm.DB
}

func NewWorkflowNodeExecutionRepository(db *gorm.DB) *WorkflowNodeExecutionRepository {
	return &WorkflowNodeExecutionRepository{db: db}
}

func (r *WorkflowNodeExecutionRepository) Create(ctx context.Context, n *model.WorkflowNodeExecution) error {
	if r == nil || r.db == nil {
		return errors.New("workflow node execution repository not initialized")
	}
	return r.db.WithContext(ctx).Create(n).Error
}

func (r *WorkflowNodeExecutionRepository) Update(ctx context.Context, n *model.WorkflowNodeExecution) error {
	if r == nil || r.db == nil {
		return errors.New("workflow node execution repository not initialized")
	}
	if n == nil || n.ID == 0 {
		return errors.New("workflow node execution: 缺主键，不能整行回写")
	}
	return _db.SaveWholeRow(r.db.WithContext(ctx), n)
}

func (r *WorkflowNodeExecutionRepository) ListByExecutionID(ctx context.Context, executionID uint) ([]model.WorkflowNodeExecution, error) {
	if r == nil || r.db == nil {
		return nil, errors.New("workflow node execution repository not initialized")
	}
	var list []model.WorkflowNodeExecution
	if err := r.db.WithContext(ctx).
		Where("execution_id = ?", executionID).
		Order("started_at ASC").
		Find(&list).Error; err != nil {
		return nil, err
	}
	return list, nil
}
