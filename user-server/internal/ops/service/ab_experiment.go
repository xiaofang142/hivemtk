package service

import (
	"context"
	"encoding/json"
	"errors"
	"hivemtk-user/internal/ops/model"
	"hivemtk-user/internal/ops/repository"
	"hivemtk-user/internal/pkg/timeutil"
	"hivemtk-user/internal/pkg/utils/logger"
	"math"
	"strconv"
	"time"

	"gorm.io/gorm"
)

var (
	ErrExperimentDates          = errors.New("实验日期无效或结束日早于开始日")
	ErrExperimentNotEditable    = errors.New("实验已启动，版本与分桶身份已冻结，不可编辑变体")
	ErrExperimentHistoricalData = errors.New("实验已有转化事件或结果，编辑会破坏历史事件追溯，需先走数据迁移")
	ErrExperimentNotDeletable   = errors.New("仅草稿状态的实验可删除；运行中/已完成实验请先归档")
)

type ABExperimentService struct {
	experimentRepo *repository.ABExperimentRepository
	variantRepo    *repository.ABVariantRepository
	conversionRepo *repository.ABConversionEventRepository
	resultRepo     *repository.ABExperimentResultRepository
}

func NewABExperimentService() *ABExperimentService {
	return &ABExperimentService{
		experimentRepo: repository.NewABExperimentRepository(),
		variantRepo:    repository.NewABVariantRepository(),
		conversionRepo: repository.NewABConversionEventRepository(),
		resultRepo:     repository.NewABExperimentResultRepository(),
	}
}

type CreateExperimentRequest struct {
	Name         string          `json:"name" binding:"required"`
	Description  string          `json:"description"`
	SourceType   string          `json:"source_type" binding:"required"`
	SourceID     string          `json:"source_id" binding:"required"`
	TrafficSplit int             `json:"traffic_split"`
	StartDate    string          `json:"start_date"`
	EndDate      string          `json:"end_date"`
	Variants     []VariantConfig `json:"variants"`
	CreatedBy    uint            `json:"-"`
}

type VariantConfig struct {
	Name      string         `json:"name" binding:"required"`
	IsControl bool           `json:"is_control"`
	Weight    int            `json:"weight"`
	Config    map[string]any `json:"config"`
}

func parseExperimentDate(value string) (*time.Time, error) {
	if value == "" {
		return nil, nil
	}
	date, err := timeutil.ParseBusinessDate(value)
	if err != nil {
		return nil, ErrExperimentDates
	}
	return &date, nil
}

func (req *CreateExperimentRequest) dates() (*time.Time, *time.Time, error) {
	start, err := parseExperimentDate(req.StartDate)
	if err != nil {
		return nil, nil, err
	}
	end, err := parseExperimentDate(req.EndDate)
	if err != nil {
		return nil, nil, err
	}
	if start != nil && end != nil && end.Before(*start) {
		return nil, nil, ErrExperimentDates
	}
	return start, end, nil
}

func (s *ABExperimentService) CreateExperiment(ctx context.Context, req *CreateExperimentRequest) (*model.ABExperiment, error) {
	start, end, err := req.dates()
	if err != nil {
		return nil, err
	}
	experiment := &model.ABExperiment{
		StartDate:    start,
		EndDate:      end,
		Name:         req.Name,
		Description:  req.Description,
		SourceType:   req.SourceType,
		SourceID:     req.SourceID,
		TrafficSplit: req.TrafficSplit,
		Status:       "draft",
		CreatedBy:    req.CreatedBy,
	}

	err = s.experimentRepo.WithTransaction(ctx, func(tx *gorm.DB) error {
		expRepo := repository.NewABExperimentRepositoryWithDB(tx)
		varRepo := repository.NewABVariantRepositoryWithDB(tx)
		if err := expRepo.Create(ctx, experiment); err != nil {
			return err
		}
		if experiment.TrafficSplit != req.TrafficSplit {
			experiment.TrafficSplit = req.TrafficSplit
			if err := expRepo.Update(ctx, experiment); err != nil {
				return err
			}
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

func (s *ABExperimentService) GetExperiment(ctx context.Context, id uint) (*model.ABExperiment, error) {
	return s.experimentRepo.GetByID(ctx, id)
}

type ExperimentDetail struct {
	*model.ABExperiment
	Variants []*model.ABVariant `json:"variants"`
}

func (s *ABExperimentService) GetExperimentDetail(ctx context.Context, id uint) (*ExperimentDetail, error) {
	experiment, err := s.GetExperiment(ctx, id)
	if err != nil {
		return nil, err
	}
	variants, err := s.variantRepo.GetByExperiment(ctx, id)
	if err != nil {
		return nil, err
	}
	return &ExperimentDetail{ABExperiment: experiment, Variants: variants}, nil
}

func (s *ABExperimentService) GetExperimentBySourceID(ctx context.Context, sourceID string) (*model.ABExperiment, error) {
	return s.experimentRepo.GetLatestBySourceID(ctx, sourceID)
}

func (s *ABExperimentService) GetExperimentList(ctx context.Context, page, pageSize int) ([]*model.ABExperiment, int64, error) {
	return s.experimentRepo.GetAll(ctx, page, pageSize)
}

func (s *ABExperimentService) UpdateExperiment(ctx context.Context, id uint, req *CreateExperimentRequest) (*model.ABExperiment, error) {
	first, err := s.experimentRepo.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if first.Status != "draft" {
		return nil, ErrExperimentNotEditable
	}
	start, end, err := req.dates()
	if err != nil {
		return nil, err
	}

	var updated *model.ABExperiment
	err = s.experimentRepo.WithTransaction(ctx, func(tx *gorm.DB) error {
		expRepo := repository.NewABExperimentRepositoryWithDB(tx)
		varRepo := repository.NewABVariantRepositoryWithDB(tx)

		cur, err := expRepo.GetByID(ctx, id)
		if err != nil {
			return err
		}
		if cur.Status != "draft" {
			return ErrExperimentNotEditable
		}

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

		cur.StartDate = start
		cur.EndDate = end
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

func (s *ABExperimentService) DeleteExperiment(ctx context.Context, id uint) error {
	err := s.experimentRepo.DeleteDraftWithDependents(ctx, id)
	if errors.Is(err, repository.ErrABExperimentNotDraft) {
		return ErrExperimentNotDeletable
	}
	return err
}

func (s *ABExperimentService) StartExperiment(ctx context.Context, id uint) error {
	return s.experimentRepo.UpdateStatus(ctx, id, "running")
}

func (s *ABExperimentService) PauseExperiment(ctx context.Context, id uint) error {
	return s.experimentRepo.UpdateStatus(ctx, id, "paused")
}

func (s *ABExperimentService) StopExperiment(ctx context.Context, id uint) error {
	if err := s.experimentRepo.UpdateStatus(ctx, id, "completed"); err != nil {
		return err
	}
	return s.CalculateResults(ctx, id)
}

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

func (s *ABExperimentService) GetExperimentResults(ctx context.Context, experimentID uint) ([]*model.ABExperimentResult, error) {
	if err := s.ensureExperimentExists(ctx, experimentID); err != nil {
		return nil, err
	}
	return s.resultRepo.GetByExperiment(ctx, experimentID)
}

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

func (s *ABExperimentService) ensureExperimentExists(ctx context.Context, experimentID uint) error {
	_, err := s.experimentRepo.GetByID(ctx, experimentID)
	return err
}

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

const abAnalyticsEventLimit = 5000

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
