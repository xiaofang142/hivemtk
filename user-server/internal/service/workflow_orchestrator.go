package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"hivemtk-user/internal/dto"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tracing"
	"hivemtk-user/internal/pkg/utils"
	"hivemtk-user/internal/pkg/utils/logger"
	"hivemtk-user/internal/repository"

	"gorm.io/gorm"
)

const (
	WorkflowNodeTypeTrigger   = "trigger"
	WorkflowNodeTypeAction    = "action"
	WorkflowNodeTypeCondition = "condition"
	WorkflowNodeTypeSubflow   = "subflow"
)

var (
	ErrNoPublishedVersion        = errors.New("no published version found")
	ErrExecutionNotRunning       = errors.New("execution is not in running state")
	ErrPublishedVersionImmutable = errors.New("published version definition is immutable; create a new version instead")
)

type WorkflowOrchestratorService struct {
	versionRepo  *repository.WorkflowVersionRepository
	execRepo     *repository.WorkflowExecutionRepository
	nodeExecRepo *repository.WorkflowNodeExecutionRepository
	dispatcher   *WorkflowDispatcher
	nodeRegistry *WorkflowNodeExecutorRegistry
}

func NewWorkflowOrchestratorService(
	versionRepo *repository.WorkflowVersionRepository,
	execRepo *repository.WorkflowExecutionRepository,
	nodeExecRepo *repository.WorkflowNodeExecutionRepository,
) *WorkflowOrchestratorService {
	return &WorkflowOrchestratorService{
		versionRepo:  versionRepo,
		execRepo:     execRepo,
		nodeExecRepo: nodeExecRepo,
	}
}

func (s *WorkflowOrchestratorService) SetDispatcher(d *WorkflowDispatcher) {
	if s == nil {
		return
	}
	s.dispatcher = d
}

func (s *WorkflowOrchestratorService) SetNodeRegistry(r *WorkflowNodeExecutorRegistry) {
	if s == nil {
		return
	}
	s.nodeRegistry = r
}

func (s *WorkflowOrchestratorService) CreateVersion(ctx context.Context, req *dto.WorkflowVersionCreateRequest) (*model.WorkflowVersion, error) {
	if s == nil {
		return nil, utils.ErrServiceNotInit
	}
	if req == nil || req.WorkflowID == "" {
		return nil, utils.ErrInvalidInput
	}
	if req.Definition == nil {
		return nil, utils.ErrInvalidInput
	}
	if err := ValidateWorkflowDefinitionForDraft(req.Definition, s.nodeRegistry); err != nil {
		return nil, fmt.Errorf("%w: %v", utils.ErrInvalidInput, err)
	}

	count, err := s.versionRepo.CountByWorkflowID(ctx, req.WorkflowID)
	if err != nil {
		return nil, fmt.Errorf("count versions failed: %w", err)
	}

	version := &model.WorkflowVersion{
		WorkflowID:  req.WorkflowID,
		Version:     int(count) + 1,
		Name:        req.Name,
		Description: req.Description,
		Definition:  req.Definition,
		Status:      model.WorkflowStatusDraft,
		Changelog:   req.Changelog,
		CreatedBy:   req.CreatedBy,
		CreatedAt:   time.Now(),
		UpdatedAt:   time.Now(),
	}

	if err := s.versionRepo.Save(ctx, version); err != nil {
		return nil, fmt.Errorf("save version failed: %w", err)
	}

	return version, nil
}

func (s *WorkflowOrchestratorService) GetVersion(ctx context.Context, id uint) (*model.WorkflowVersion, error) {
	if s == nil {
		return nil, utils.ErrServiceNotInit
	}
	return s.versionRepo.GetByID(ctx, id)
}

func (s *WorkflowOrchestratorService) GetLatestPublished(ctx context.Context, workflowID string) (*model.WorkflowVersion, error) {
	if s == nil {
		return nil, utils.ErrServiceNotInit
	}
	if workflowID == "" {
		return nil, utils.ErrInvalidInput
	}
	v, err := s.versionRepo.GetLatestPublished(ctx, workflowID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrNoPublishedVersion
		}
		return nil, err
	}
	return v, nil
}

func (s *WorkflowOrchestratorService) ListVersions(ctx context.Context, workflowID string) ([]model.WorkflowVersion, error) {
	if s == nil {
		return nil, utils.ErrServiceNotInit
	}
	return s.versionRepo.ListVersions(ctx, workflowID)
}

func (s *WorkflowOrchestratorService) ListAll(ctx context.Context, workflowID, status, keyword string, page, pageSize int) ([]model.WorkflowVersion, int64, error) {
	if s == nil {
		return nil, 0, utils.ErrServiceNotInit
	}
	return s.versionRepo.ListAll(ctx, workflowID, status, keyword, page, pageSize)
}

func (s *WorkflowOrchestratorService) UpdateVersion(ctx context.Context, id uint, req *dto.WorkflowVersionUpdateRequest) error {
	if s == nil {
		return utils.ErrServiceNotInit
	}
	if id == 0 || req == nil || req.Definition == nil {
		return utils.ErrInvalidInput
	}
	if req.ExpectedRevision == nil || *req.ExpectedRevision < 0 {
		return utils.ErrInvalidInput
	}
	expectedRevision := *req.ExpectedRevision
	version, err := s.versionRepo.GetByID(ctx, id)
	if err != nil {
		return err
	}
	if version.Revision != expectedRevision {
		return ErrVersionConflict
	}

	if version.Status != model.WorkflowStatusDraft && !definitionEqual(version.Definition, req.Definition) {
		return ErrPublishedVersionImmutable
	}
	if err := ValidateWorkflowDefinition(req.Definition, s.nodeRegistry); err != nil {
		return fmt.Errorf("%w: %v", utils.ErrInvalidInput, err)
	}

	version.Name = req.Name
	version.Description = req.Description
	version.Definition = req.Definition
	version.Changelog = req.Changelog

	var rows int64
	if version.Status == model.WorkflowStatusDraft {
		rows, err = s.versionRepo.UpdateDraft(ctx, version, expectedRevision)
	} else {
		rows, err = s.versionRepo.UpdateMetadataCAS(ctx, version, expectedRevision)
	}
	if err != nil {
		return err
	}
	if rows == 0 {
		return ErrVersionConflict
	}
	return nil
}

func definitionEqual(a, b model.JSONMap) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	na, nerr := ParseWorkflowDefinition(a)
	nb, berr := ParseWorkflowDefinition(b)
	if nerr != nil || berr != nil {
		aj, err1 := jsonMarshal(a)
		bj, err2 := jsonMarshal(b)
		return err1 == nil && err2 == nil && string(aj) == string(bj)
	}
	aj, err1 := jsonMarshal(na)
	bj, err2 := jsonMarshal(nb)
	return err1 == nil && err2 == nil && string(aj) == string(bj)
}

func jsonMarshal(v any) ([]byte, error) {
	return json.Marshal(v)
}

func (s *WorkflowOrchestratorService) PublishVersion(ctx context.Context, id uint, req *dto.WorkflowVersionPublishRequest) error {
	if s == nil {
		return utils.ErrServiceNotInit
	}
	if id == 0 || req == nil || req.ExpectedRevision == nil || *req.ExpectedRevision < 0 {
		return utils.ErrInvalidInput
	}
	expectedRevision := *req.ExpectedRevision
	version, err := s.versionRepo.GetByID(ctx, id)
	if err != nil {
		return err
	}
	if version.Revision != expectedRevision || version.Status != model.WorkflowStatusDraft {
		return ErrVersionConflict
	}
	if err := ValidateWorkflowDefinition(version.Definition, s.nodeRegistry); err != nil {
		return fmt.Errorf("%w: %v", utils.ErrInvalidInput, err)
	}
	rows, err := s.versionRepo.PublishDraft(ctx, id, expectedRevision)
	if err != nil {
		return err
	}
	if rows == 0 {
		return ErrVersionConflict
	}
	return nil
}

func (s *WorkflowOrchestratorService) ArchiveVersion(ctx context.Context, id uint) error {
	if s == nil {
		return utils.ErrServiceNotInit
	}
	if id == 0 {
		return utils.ErrInvalidInput
	}
	version, err := s.versionRepo.GetByID(ctx, id)
	if err != nil {
		return err
	}
	if version.Status == model.WorkflowStatusArchived {
		return ErrVersionConflict
	}
	rows, err := s.versionRepo.TransitionStatus(ctx, id, version.Status, model.WorkflowStatusArchived)
	if err != nil {
		return err
	}
	if rows == 0 {
		return ErrVersionConflict
	}
	return nil
}

var ErrVersionConflict = errors.New("workflow version: 版本已被并发修改，请重试")

var ErrVersionReferenced = errors.New("workflow version: 已被执行引用，不可删除（在途与历史执行依赖其不可变定义）")

func (s *WorkflowOrchestratorService) DeleteVersion(ctx context.Context, id uint) error {
	if s == nil {
		return utils.ErrServiceNotInit
	}
	if id == 0 {
		return utils.ErrInvalidInput
	}
	version, err := s.versionRepo.GetByID(ctx, id)
	if err != nil {
		return err
	}
	n, err := s.execRepo.CountByWorkflowVersion(ctx, version.WorkflowID, version.Version)
	if err != nil {
		return err
	}
	if n > 0 {
		return fmt.Errorf("%w：当前 %d 条执行（含在途/历史）引用 version %d", ErrVersionReferenced, n, version.Version)
	}
	return s.versionRepo.DeleteByID(ctx, id)
}

func (s *WorkflowOrchestratorService) Execute(ctx context.Context, req *dto.WorkflowExecuteRequest) (*model.WorkflowExecution, error) {
	if s == nil {
		return nil, utils.ErrServiceNotInit
	}
	if req == nil || req.WorkflowID == "" {
		return nil, utils.ErrInvalidInput
	}
	if req.TriggerPayload == nil {
		req.TriggerPayload = model.JSONMap{}
	}

	version, err := s.versionRepo.GetLatestPublished(ctx, req.WorkflowID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrNoPublishedVersion
		}
		return nil, fmt.Errorf("get latest published version failed: %w", err)
	}

	exec := &model.WorkflowExecution{
		WorkflowID:     req.WorkflowID,
		Version:        version.Version,
		TriggerPayload: req.TriggerPayload,
		Status:         model.WorkflowExecRunning,
		CurrentNodeID:  "",
		Context:        model.JSONMap{},
		StartedAt:      time.Now(),
		CreatedAt:      time.Now(),
		UpdatedAt:      time.Now(),
	}

	if err := s.execRepo.Create(ctx, exec); err != nil {
		return nil, fmt.Errorf("create execution failed: %w", err)
	}

	if s.dispatcher != nil {
		traceID := tracing.TraceIDFromContext(ctx)
		if traceID == "" {
			traceID = fmt.Sprintf("wf-%d-%d", exec.ID, time.Now().UnixNano())
		}
		runCtx := context.WithoutCancel(ctx)
		s.dispatcher.Run(runCtx, exec.ID, traceID)
	}

	return exec, nil
}

func (s *WorkflowOrchestratorService) RecoverStuckExecutions(ctx context.Context, threshold time.Time, limit int) (int64, error) {
	if s == nil {
		return 0, utils.ErrServiceNotInit
	}
	stuck, err := s.execRepo.FindStuck(ctx, threshold, limit)
	if err != nil {
		return 0, err
	}
	var marked int64
	for i := range stuck {
		applied, err := s.execRepo.UpdateStatusFenced(ctx, stuck[i].ID, map[string]any{
			"status":      model.WorkflowExecFailed,
			"error":       "recovery: 执行中断（疑似受理后崩溃/请求取消），由恢复扫描标记为失败；重试请重新触发",
			"finished_at": time.Now(),
		}, []string{model.WorkflowExecRunning})
		if err != nil {
			logger.Ctx(ctx).Error().Uint("execution_id", stuck[i].ID).Err(err).Msg("stuck execution recovery write failed")
			continue
		}
		if applied {
			marked++
			logger.Ctx(ctx).Warn().Uint("execution_id", stuck[i].ID).Msg("stuck running execution marked failed by recovery sweep")
		}
	}
	return marked, nil
}

func (s *WorkflowOrchestratorService) GetExecution(ctx context.Context, execID uint) (*model.WorkflowExecution, error) {
	if s == nil {
		return nil, utils.ErrServiceNotInit
	}
	if execID == 0 {
		return nil, utils.ErrInvalidInput
	}
	exec, err := s.execRepo.GetByID(ctx, execID)
	if err != nil {
		return nil, err
	}

	nodeExecs, err := s.nodeExecRepo.ListByExecutionID(ctx, execID)
	if err != nil {
		return nil, err
	}

	_ = nodeExecs
	return exec, nil
}

func (s *WorkflowOrchestratorService) GetNodeExecutions(ctx context.Context, execID uint) ([]model.WorkflowNodeExecution, error) {
	if s == nil {
		return nil, utils.ErrServiceNotInit
	}
	if execID == 0 {
		return nil, utils.ErrInvalidInput
	}
	return s.nodeExecRepo.ListByExecutionID(ctx, execID)
}

func (s *WorkflowOrchestratorService) ListExecutions(ctx context.Context, workflowID, status string, page, pageSize int) ([]model.WorkflowExecution, int64, error) {
	if s == nil {
		return nil, 0, utils.ErrServiceNotInit
	}
	return s.execRepo.List(ctx, workflowID, status, page, pageSize)
}

func (s *WorkflowOrchestratorService) StopExecution(ctx context.Context, execID uint) error {
	if s == nil {
		return utils.ErrServiceNotInit
	}
	if execID == 0 {
		return utils.ErrInvalidInput
	}
	if _, err := s.execRepo.GetByID(ctx, execID); err != nil {
		return err
	}

	applied, err := s.execRepo.UpdateStatusFenced(ctx, execID, map[string]any{
		"status":      model.WorkflowExecTerminated,
		"finished_at": time.Now(),
		"error":       "manual stopped",
	}, []string{model.WorkflowExecRunning})
	if err != nil {
		return err
	}
	if !applied {
		return ErrExecutionNotRunning
	}
	return nil
}

func (s *WorkflowOrchestratorService) FindStuckExecutions(ctx context.Context, threshold time.Time, limit int) ([]model.WorkflowExecution, error) {
	if s == nil {
		return nil, utils.ErrServiceNotInit
	}
	return s.execRepo.FindStuck(ctx, threshold, limit)
}
