package service

import (
	"context"
	"encoding/json"
	"errors"
	"hivemtk-user/internal/ops/model"
	"hivemtk-user/internal/ops/repository"
	"hivemtk-user/internal/pkg/utils/logger"
	"math"
	"strconv"

	"gorm.io/gorm"
)

// FA-AB-01：启动后冻结实验版本与分桶身份；已有历史事件/结果时编辑会破坏可追溯性。
var (
	ErrExperimentNotEditable    = errors.New("实验已启动，版本与分桶身份已冻结，不可编辑变体")
	ErrExperimentHistoricalData = errors.New("实验已有转化事件或结果，编辑会破坏历史事件追溯，需先走数据迁移")
	// ErrExperimentNotDeletable 仅草稿可删除：运行中/已完成实验带着已收集的
	// 归因数据，直接删除会静默销毁实验历史。
	ErrExperimentNotDeletable = errors.New("仅草稿状态的实验可删除；运行中/已完成实验请先归档")
)

// ABExperimentService A/B 测试服务
type ABExperimentService struct {
	experimentRepo *repository.ABExperimentRepository
	variantRepo    *repository.ABVariantRepository
	conversionRepo *repository.ABConversionEventRepository
	resultRepo     *repository.ABExperimentResultRepository
}

// NewABExperimentService 创建 A/B 测试服务实例
func NewABExperimentService() *ABExperimentService {
	return &ABExperimentService{
		experimentRepo: repository.NewABExperimentRepository(),
		variantRepo:    repository.NewABVariantRepository(),
		conversionRepo: repository.NewABConversionEventRepository(),
		resultRepo:     repository.NewABExperimentResultRepository(),
	}
}

// CreateExperimentRequest 创建实验请求
type CreateExperimentRequest struct {
	Name         string          `json:"name" binding:"required"`
	Description  string          `json:"description"`
	SourceType   string          `json:"source_type" binding:"required"`
	SourceID     string          `json:"source_id" binding:"required"`
	TrafficSplit int             `json:"traffic_split"`
	StartDate    string          `json:"start_date"`
	EndDate      string          `json:"end_date"`
	Variants     []VariantConfig `json:"variants"`
	// CreatedBy 由控制器从 JWT 上下文注入，不信任请求体（避免伪造创建人）
	CreatedBy uint `json:"-"`
}

// VariantConfig 变体配置
type VariantConfig struct {
	Name      string         `json:"name" binding:"required"`
	IsControl bool           `json:"is_control"`
	Weight    int            `json:"weight"`
	Config    map[string]any `json:"config"`
}

// CreateExperiment 创建实验（FA-AB-01：主记录与变体在同一事务原子提交，
// 中途失败不留半套配置）。
func (s *ABExperimentService) CreateExperiment(ctx context.Context, req *CreateExperimentRequest) (*model.ABExperiment, error) {
	experiment := &model.ABExperiment{
		Name:         req.Name,
		Description:  req.Description,
		SourceType:   req.SourceType,
		SourceID:     req.SourceID,
		TrafficSplit: req.TrafficSplit,
		Status:       "draft",
		CreatedBy:    req.CreatedBy,
	}

	err := s.experimentRepo.WithTransaction(ctx, func(tx *gorm.DB) error {
		expRepo := repository.NewABExperimentRepositoryWithDB(tx)
		varRepo := repository.NewABVariantRepositoryWithDB(tx)
		if err := expRepo.Create(ctx, experiment); err != nil {
			return err
		}
		for i, v := range req.Variants {
			configJSON, _ := json.Marshal(v.Config)
			variant := &model.ABVariant{
				ExperimentID: experiment.ID,
				Name:         v.Name,
				IsControl:    v.IsControl,
				Weight:       v.Weight,
				Config:       string(configJSON),
			}
			if i == 0 {
				variant.IsControl = true
			}
			if err := varRepo.Create(ctx, variant); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return experiment, nil
}

// GetExperiment 获取实验详情
func (s *ABExperimentService) GetExperiment(ctx context.Context, id uint) (*model.ABExperiment, error) {
	return s.experimentRepo.GetByID(ctx, id)
}

// GetExperimentBySourceID 根据 sourceID 获取最新实验（不限状态）
func (s *ABExperimentService) GetExperimentBySourceID(ctx context.Context, sourceID string) (*model.ABExperiment, error) {
	return s.experimentRepo.GetLatestBySourceID(ctx, sourceID)
}

// GetExperimentList 获取实验列表
func (s *ABExperimentService) GetExperimentList(ctx context.Context, page, pageSize int) ([]*model.ABExperiment, int64, error) {
	return s.experimentRepo.GetAll(ctx, page, pageSize)
}

// UpdateExperiment 更新实验（FA-AB-01）。
// 仅草稿可编辑；事务内重读状态防止并发启动后仍被编辑；已有转化事件/结果时
// 拒绝重建变体以保证历史事件可追溯；主记录更新与变体重建在同一事务原子提交。
func (s *ABExperimentService) UpdateExperiment(ctx context.Context, id uint, req *CreateExperimentRequest) (*model.ABExperiment, error) {
	first, err := s.experimentRepo.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if first.Status != "draft" {
		return nil, ErrExperimentNotEditable
	}

	var updated *model.ABExperiment
	err = s.experimentRepo.WithTransaction(ctx, func(tx *gorm.DB) error {
		expRepo := repository.NewABExperimentRepositoryWithDB(tx)
		varRepo := repository.NewABVariantRepositoryWithDB(tx)

		// 事务内重读：并发 StartExperiment 后状态已非 draft 时必须放弃编辑。
		cur, err := expRepo.GetByID(ctx, id)
		if err != nil {
			return err
		}
		if cur.Status != "draft" {
			return ErrExperimentNotEditable
		}

		// 已有事件/结果说明分桶身份已进入历史，删掉重建会让旧 ID 悬空。
		var events, results int64
		if err := tx.WithContext(ctx).Model(&model.ABConversionEvent{}).
			Where("experiment_id = ?", id).Count(&events).Error; err != nil {
			return err
		}
		if err := tx.WithContext(ctx).Model(&model.ABExperimentResult{}).
			Where("experiment_id = ?", id).Count(&results).Error; err != nil {
			return err
		}
		if events > 0 || results > 0 {
			return ErrExperimentHistoricalData
		}

		// 草稿可编辑字段：基础信息 + 流量比例 + 变体配置。
		cur.Name = req.Name
		cur.Description = req.Description
		cur.SourceType = req.SourceType
		cur.SourceID = req.SourceID
		cur.TrafficSplit = req.TrafficSplit
		if err := expRepo.Update(ctx, cur); err != nil {
			return err
		}
		if err := varRepo.DeleteByExperiment(ctx, id); err != nil {
			return err
		}
		for i, v := range req.Variants {
			configJSON, _ := json.Marshal(v.Config)
			variant := &model.ABVariant{
				ExperimentID: id,
				Name:         v.Name,
				IsControl:    v.IsControl,
				Weight:       v.Weight,
				Config:       string(configJSON),
			}
			if i == 0 {
				variant.IsControl = true
			}
			if err := varRepo.Create(ctx, variant); err != nil {
				return err
			}
		}
		updated = cur
		return nil
	})
	if err != nil {
		return nil, err
	}
	return updated, nil
}

// DeleteExperiment 删除实验。
//
// 单事务 + 状态守卫：仅 draft 可删；events/results/variants/experiment 在同一事务
// 内按依赖顺序删除，任何一步失败整体回滚，不留下「变体已删、实验还在」或
// 「实验已删、事件/结果悬空」的半套数据。
func (s *ABExperimentService) DeleteExperiment(ctx context.Context, id uint) error {
	err := s.experimentRepo.DeleteDraftWithDependents(ctx, id)
	if errors.Is(err, repository.ErrABExperimentNotDraft) {
		return ErrExperimentNotDeletable
	}
	return err
}

// StartExperiment 启动实验
func (s *ABExperimentService) StartExperiment(ctx context.Context, id uint) error {
	return s.experimentRepo.UpdateStatus(ctx, id, "running")
}

// PauseExperiment 暂停实验
func (s *ABExperimentService) PauseExperiment(ctx context.Context, id uint) error {
	return s.experimentRepo.UpdateStatus(ctx, id, "paused")
}

// StopExperiment 停止实验
func (s *ABExperimentService) StopExperiment(ctx context.Context, id uint) error {
	if err := s.experimentRepo.UpdateStatus(ctx, id, "completed"); err != nil {
		return err
	}
	return s.CalculateResults(ctx, id)
}

// CalculateResults 计算实验结果
func (s *ABExperimentService) CalculateResults(ctx context.Context, experimentID uint) error {
	variants, err := s.variantRepo.GetByExperiment(ctx, experimentID)
	if err != nil {
		return err
	}

	for _, v := range variants {
		trafficCount := v.TrafficCount
		conversionCount := v.ConversionCount

		conversionRate := 0.0
		if trafficCount > 0 {
			conversionRate = float64(conversionCount) / float64(trafficCount) * 100
		}

		result := &model.ABExperimentResult{
			ExperimentID:    experimentID,
			VariantID:       v.ID,
			VariantName:     v.Name,
			IsControl:       v.IsControl,
			TrafficCount:    trafficCount,
			ConversionCount: conversionCount,
			ConversionRate:  conversionRate,
		}

		if err := s.resultRepo.Upsert(ctx, result); err != nil {
			return err
		}
	}

	return s.calculateWinner(ctx, experimentID)
}

func (s *ABExperimentService) calculateWinner(ctx context.Context, experimentID uint) error {
	results, err := s.resultRepo.GetByExperiment(ctx, experimentID)
	if err != nil {
		return err
	}

	if len(results) < 2 {
		return nil
	}

	var winner *model.ABExperimentResult
	maxRate := 0.0

	for _, r := range results {
		if r.ConversionRate > maxRate {
			maxRate = r.ConversionRate
			winner = r
		}
		r.ConfidenceLevel = s.calculateConfidence(r)
		if err := s.resultRepo.Upsert(ctx, r); err != nil {
			logger.Warnf("[ABExperiment] 结果统计落库失败 variantID=%d: %v", r.VariantID, err)
		}
	}

	if winner != nil {
		return s.resultRepo.UpdateWinner(ctx, experimentID, winner.VariantID)
	}

	return nil
}

func (s *ABExperimentService) calculateConfidence(result *model.ABExperimentResult) float64 {
	if result.TrafficCount == 0 {
		return 0
	}

	p := result.ConversionRate / 100
	n := float64(result.TrafficCount)

	se := math.Sqrt(p * (1 - p) / n)

	if se == 0 {
		return 0
	}

	z := (p - 0.5) / se

	confidence := 0.5 * (1 + math.Erf(z/math.Sqrt2))

	return confidence
}

// GetExperimentResults 获取实验结果
func (s *ABExperimentService) GetExperimentResults(ctx context.Context, experimentID uint) ([]*model.ABExperimentResult, error) {
	if err := s.ensureExperimentExists(ctx, experimentID); err != nil {
		return nil, err
	}
	return s.resultRepo.GetByExperiment(ctx, experimentID)
}

// GetConversionEvents 获取转化事件列表
func (s *ABExperimentService) GetConversionEvents(ctx context.Context, experimentID uint, page, pageSize int) ([]*model.ABConversionEvent, int64, error) {
	if err := s.ensureExperimentExists(ctx, experimentID); err != nil {
		return nil, 0, err
	}
	return s.conversionRepo.GetByExperiment(ctx, experimentID, page, pageSize)
}

func (s *ABExperimentService) variantCountsFromRepo(ctx context.Context, experimentID uint) ([]VariantCounts, error) {
	variants, err := s.variantRepo.GetByExperiment(ctx, experimentID)
	if err != nil {
		return nil, err
	}
	out := make([]VariantCounts, 0, len(variants))
	for _, v := range variants {
		out = append(out, VariantCounts{
			VariantID:       v.ID,
			VariantName:     v.Name,
			IsControl:       v.IsControl,
			TrafficCount:    v.TrafficCount,
			ConversionCount: v.ConversionCount,
		})
	}
	return out, nil
}

// ensureExperimentExists 校验实验存在。
// 统计类接口（stats/diagnostics/cuped/sequential/bayesian）只读分桶与事件表，
// 实验不存在时这些表查不出任何行，会静默返回"空统计"而不是 404，
// 前端会把"实验已被删除"误显示成"样本量为 0"。故统一前置一次存在性校验。
func (s *ABExperimentService) ensureExperimentExists(ctx context.Context, experimentID uint) error {
	_, err := s.experimentRepo.GetByID(ctx, experimentID)
	return err
}

// GetAdvancedStats 频率派 z 检验结果（method=frequentist）
func (s *ABExperimentService) GetAdvancedStats(ctx context.Context, experimentID uint) (map[string]any, error) {
	if err := s.ensureExperimentExists(ctx, experimentID); err != nil {
		return nil, err
	}
	counts, err := s.variantCountsFromRepo(ctx, experimentID)
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"method":   "frequentist",
		"variants": FrequentistStats(counts),
	}, nil
}

// GetBayesianTest 贝叶斯胜率
func (s *ABExperimentService) GetBayesianTest(ctx context.Context, experimentID uint) (map[string]any, error) {
	if err := s.ensureExperimentExists(ctx, experimentID); err != nil {
		return nil, err
	}
	counts, err := s.variantCountsFromRepo(ctx, experimentID)
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"method":   "bayesian",
		"variants": BayesianTest(counts, 20000, nil),
	}, nil
}

// GetSequentialTest SPRT 序贯检验
func (s *ABExperimentService) GetSequentialTest(ctx context.Context, experimentID uint, alpha float64) (map[string]any, error) {
	if err := s.ensureExperimentExists(ctx, experimentID); err != nil {
		return nil, err
	}
	counts, err := s.variantCountsFromRepo(ctx, experimentID)
	if err != nil {
		return nil, err
	}
	v := SequentialTest(counts, alpha)
	return map[string]any{"method": "sequential", "result": v}, nil
}

// abAnalyticsEventLimit 统计类读取的硬上限。达到上限即视为截断样本，
// 响应必须带 truncated/degraded 标记，不能把子集当全量结论。
const abAnalyticsEventLimit = 5000

// GetDiagnostics SRM + 最小样本 + 多曝光诊断
func (s *ABExperimentService) GetDiagnostics(ctx context.Context, experimentID uint) (map[string]any, error) {
	if err := s.ensureExperimentExists(ctx, experimentID); err != nil {
		return nil, err
	}
	counts, err := s.variantCountsFromRepo(ctx, experimentID)
	if err != nil {
		return nil, err
	}
	multi, truncated, err := s.countMultiExposeUsers(ctx, experimentID)
	if err != nil {
		// 读取失败不能伪装成「0 个多曝光用户 = 质量检查通过」。
		logger.Warnf("[ABExperiment] 多曝光诊断读取失败 experimentID=%d: %v", experimentID, err)
		return map[string]any{
			"diagnostics": nil,
			"degraded":    true,
			"error":       "转化事件读取失败，多曝光诊断不可用",
		}, nil
	}
	out := map[string]any{"diagnostics": Diagnostics(counts, multi)}
	if truncated {
		out["truncated"] = true
	}
	return out, nil
}

func (s *ABExperimentService) countMultiExposeUsers(ctx context.Context, experimentID uint) (int, bool, error) {
	events, err := s.conversionRepo.ListAllByExperiment(ctx, experimentID, abAnalyticsEventLimit)
	if err != nil {
		return 0, false, err
	}
	userVariants := map[string]map[uint]bool{}
	for _, e := range events {
		if e.UserID == "" {
			continue
		}
		if userVariants[e.UserID] == nil {
			userVariants[e.UserID] = map[uint]bool{}
		}
		userVariants[e.UserID][e.VariantID] = true
	}
	multi := 0
	for _, vs := range userVariants {
		if len(vs) > 1 {
			multi++
		}
	}
	return multi, len(events) >= abAnalyticsEventLimit, nil
}

// GetCUPED CUPED 方差缩减（协变量=实验前事件计数；无数据退化）
func (s *ABExperimentService) GetCUPED(ctx context.Context, experimentID uint) (map[string]any, error) {
	if err := s.ensureExperimentExists(ctx, experimentID); err != nil {
		return nil, err
	}
	counts, err := s.variantCountsFromRepo(ctx, experimentID)
	if err != nil {
		return nil, err
	}
	users, err := s.cupedUserMetrics(ctx, experimentID)
	if err != nil {
		// 降级但不静默：调用方必须知道这不是「无协变量可用」而是读取失败。
		logger.Warnf("[ABExperiment] CUPED 协变量读取失败 experimentID=%d: %v", experimentID, err)
		return map[string]any{
			"cuped":    CUPED(counts, nil),
			"degraded": true,
			"error":    "协变量读取失败，CUPED 结果已降级",
		}, nil
	}
	return map[string]any{"cuped": CUPED(counts, users)}, nil
}

func (s *ABExperimentService) cupedUserMetrics(ctx context.Context, experimentID uint) ([]cupedUserMetric, error) {
	exp, err := s.experimentRepo.GetByID(ctx, experimentID)
	if err != nil {
		return nil, err
	}
	events, err := s.conversionRepo.ListAllByExperiment(ctx, experimentID, abAnalyticsEventLimit)
	if err != nil {
		return nil, err
	}
	type agg struct {
		post int
		pre  int
	}
	byUser := map[string]*agg{}
	for _, e := range events {
		if e.UserID == "" {
			continue
		}
		a, ok := byUser[e.UserID]
		if !ok {
			a = &agg{}
			byUser[e.UserID] = a
		}
		if exp.StartDate != nil && e.CreatedAt.Before(*exp.StartDate) {
			a.pre++
		} else {
			a.post++
		}
	}
	out := make([]cupedUserMetric, 0, len(byUser))
	for _, a := range byUser {
		out = append(out, cupedUserMetric{y: float64(a.post), x: float64(a.pre)})
	}
	return out, nil
}

// GetResultsWithReach 结果 + 触达维度聚合（reach 回流：按事件类型分桶）
func (s *ABExperimentService) GetResultsWithReach(ctx context.Context, experimentID uint) (map[string]any, error) {
	results, err := s.resultRepo.GetByExperiment(ctx, experimentID)
	if err != nil {
		return nil, err
	}
	events, err := s.conversionRepo.ListAllByExperiment(ctx, experimentID, abAnalyticsEventLimit)
	if err != nil {
		return nil, err
	}
	byEventType := map[string]int64{}
	byVariantEvent := map[string]int64{}
	for _, e := range events {
		byEventType[e.EventType]++
		// variant_event 的键必须是变体 ID：旧实现用 EventType，导致它与
		// event_breakdown 是同一份数字，任何「哪个变体产生哪种事件」的图表都错。
		byVariantEvent[strconv.FormatUint(uint64(e.VariantID), 10)]++
	}
	out := map[string]any{
		"results":         results,
		"event_breakdown": byEventType,
		"variant_event":   byVariantEvent,
	}
	if len(events) >= abAnalyticsEventLimit {
		out["truncated"] = true
	}
	return out, nil
}
