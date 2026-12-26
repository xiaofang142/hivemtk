package repository

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"time"

	"hivemtk-user/internal/cache"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"

	"gorm.io/gorm"
)

type DashboardStatsRow struct {
	OnlineSessions int64
	AISessions     int64
	HumanSessions  int64
	WaitingCount   int64
}

type HumanizeScoreRow struct {
	Total int64
	Low   int64
	Mid   int64
	High  int64
	Avg   float64
}

type FunnelStageRow struct {
	Stage string
	Count int64
}

type FunnelStatusRow struct {
	Status string
	Count  int64
}

type MessageVolumeRawRow struct {
	HourBucket   time.Time
	GroupCode    string
	SessionCount int64
	AICount      int64
	HumanCount   int64
	MessageCount int64
}

type DashboardStatsRepository interface {
	Available(ctx context.Context) bool
	CountSessionsByStatus(ctx context.Context, statuses []model.SessionStatus, onlineThreshold time.Time) (int64, error)
	CountSessionsBySingleStatus(ctx context.Context, status model.SessionStatus) (int64, error)
	QueryHumanizeDistribution(ctx context.Context, since time.Time) (*HumanizeScoreRow, error)
	QueryJourneyFunnel(ctx context.Context, since time.Time) ([]FunnelStageRow, error)
	QuerySessionFunnel(ctx context.Context, since time.Time) ([]FunnelStatusRow, error)

	QueryMessageVolumeFromSummary(ctx context.Context, since time.Time) ([]model.MsgHourlySummary, error)
	LatestSummaryBucket(ctx context.Context) (*time.Time, error)
	QueryMessageVolumeRaw(ctx context.Context, since time.Time) ([]MessageVolumeRawRow, error)
}

type dashboardJourneyCache interface {
	LRange(ctx context.Context, key string, start, stop int64) ([]string, error)
	GetJSON(ctx context.Context, key string, destination any) error
}

type dashboardJourneyState struct {
	CustomerID   string    `json:"customer_id"`
	CurrentStage string    `json:"current_stage"`
	StageSince   time.Time `json:"stage_since"`
}

const dashboardJourneyScanLimit = 20000

type dashboardStatsRepo struct {
	db           *gorm.DB
	summaryRepo  MessageHubSummaryRepository
	journeyCache dashboardJourneyCache
}

func NewDashboardStatsRepositoryDefault() DashboardStatsRepository {
	return NewDashboardStatsRepository(GetDB())
}

func NewDashboardStatsRepository(db *gorm.DB) DashboardStatsRepository {
	return &dashboardStatsRepo{db: db, summaryRepo: NewMessageHubSummaryRepository(db), journeyCache: cache.GetGlobalCache()}
}

func (r *dashboardStatsRepo) Available(ctx context.Context) bool {
	return r.db != nil
}

func (r *dashboardStatsRepo) CountSessionsByStatus(ctx context.Context, statuses []model.SessionStatus, onlineThreshold time.Time) (int64, error) {
	var n int64
	err := r.db.WithContext(ctx).Model(&model.CustomerSession{}).
		Where("status IN ?", statuses).
		Where("(last_message_at > ? OR last_message_at IS NULL)", onlineThreshold).
		Count(&n).Error
	if err != nil {
		return 0, err
	}
	return n, nil
}

func (r *dashboardStatsRepo) CountSessionsBySingleStatus(ctx context.Context, status model.SessionStatus) (int64, error) {
	var n int64
	err := r.db.WithContext(ctx).Model(&model.CustomerSession{}).
		Where("status = ?", status).
		Count(&n).Error
	if err != nil {
		return 0, err
	}
	return n, nil
}

func (r *dashboardStatsRepo) QueryHumanizeDistribution(ctx context.Context, since time.Time) (*HumanizeScoreRow, error) {
	if r == nil || r.db == nil {
		return nil, gorm.ErrInvalidDB
	}
	var row HumanizeScoreRow
	err := r.db.WithContext(ctx).Model(&model.HumanizeScore{}).
		Select("COUNT(*) as total, "+
			"COUNT(*) FILTER (WHERE total_score < 0.7) as low, "+
			"COUNT(*) FILTER (WHERE total_score >= 0.7 AND total_score < 0.85) as mid, "+
			"COUNT(*) FILTER (WHERE total_score >= 0.85) as high, "+
			"COALESCE(AVG(total_score), 0) as avg").
		Where("created_at > ?", since).
		Scan(&row).Error
	if err != nil {
		return nil, err
	}
	return &row, nil
}

func (r *dashboardStatsRepo) QueryJourneyFunnel(ctx context.Context, since time.Time) ([]FunnelStageRow, error) {
	if tenant.IsMultiTenant() {
		if _, ok := tenant.FromContext(ctx); !ok {
			return nil, fmt.Errorf("journey funnel requires tenant context")
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if r == nil || r.journeyCache == nil {
		return nil, fmt.Errorf("journey cache is unavailable")
	}
	stages := [...]string{"stranger", "lead", "contact", "interested", "quoted", "won", "after_sale", "repurchase", "sleeping", "lost"}
	seen := make(map[string]struct{})
	counts := make(map[string]int64)
	for _, stage := range stages {
		members, err := r.journeyCache.LRange(ctx, "journey:stage_index:"+stage, 0, dashboardJourneyScanLimit)
		if err != nil {
			return nil, fmt.Errorf("read journey stage index %s: %w", stage, err)
		}
		if len(members) > dashboardJourneyScanLimit {
			return nil, fmt.Errorf("journey funnel exceeds scan limit of %d customers", dashboardJourneyScanLimit)
		}
		for _, customerID := range members {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			if customerID == "" {
				continue
			}
			if _, exists := seen[customerID]; exists {
				continue
			}
			if len(seen) >= dashboardJourneyScanLimit {
				return nil, fmt.Errorf("journey funnel exceeds scan limit of %d customers", dashboardJourneyScanLimit)
			}
			seen[customerID] = struct{}{}
			var state dashboardJourneyState
			if err := r.journeyCache.GetJSON(ctx, "journey:state:"+customerID, &state); err != nil {
				if errors.Is(err, cache.ErrCacheMiss) {
					continue
				}
				return nil, fmt.Errorf("read journey state: %w", err)
			}
			if state.CustomerID != customerID || state.CurrentStage == "" {
				return nil, fmt.Errorf("invalid authoritative journey state")
			}
			if !state.StageSince.After(since) {
				continue
			}
			currentStage := state.CurrentStage
			if currentStage == "quoted" {
				currentStage = "quote"
			}
			counts[currentStage]++
		}
	}
	stageNames := make([]string, 0, len(counts))
	for stage := range counts {
		stageNames = append(stageNames, stage)
	}
	sort.Strings(stageNames)
	rows := make([]FunnelStageRow, 0, len(stageNames))
	for _, stage := range stageNames {
		rows = append(rows, FunnelStageRow{Stage: stage, Count: counts[stage]})
	}
	return rows, nil
}

func (r *dashboardStatsRepo) QuerySessionFunnel(ctx context.Context, since time.Time) ([]FunnelStatusRow, error) {
	var rows []FunnelStatusRow
	err := r.db.WithContext(ctx).Table("customer_sessions").
		Select("status, COUNT(DISTINCT user_id) as count").
		Where("created_at > ?", since).
		Group("status").
		Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	return rows, nil
}

func (r *dashboardStatsRepo) QueryMessageVolumeFromSummary(ctx context.Context, since time.Time) ([]model.MsgHourlySummary, error) {
	if r.summaryRepo == nil {
		r.summaryRepo = NewMessageHubSummaryRepository(r.db)
	}
	return r.summaryRepo.QuerySince(ctx, since)
}

func (r *dashboardStatsRepo) LatestSummaryBucket(ctx context.Context) (*time.Time, error) {
	if r.summaryRepo == nil {
		r.summaryRepo = NewMessageHubSummaryRepository(r.db)
	}
	return r.summaryRepo.LatestUpdate(ctx)
}

func (r *dashboardStatsRepo) QueryMessageVolumeRaw(ctx context.Context, since time.Time) ([]MessageVolumeRawRow, error) {
	var rows []MessageVolumeRawRow
	err := r.db.WithContext(ctx).Table("message_hub").
		Select("date_trunc('hour', created_at) AS hour_bucket, group_code AS group_code, "+
			"COUNT(DISTINCT conversation_id) AS session_count, "+
			"COUNT(*) FILTER (WHERE is_ai_reply AND COALESCE(extra::jsonb->>'handler_type','') <> 'human') AS ai_count, "+
			"COUNT(*) FILTER (WHERE direction = 'outbound' AND NOT is_ai_reply) AS human_count, "+
			"COUNT(*) AS message_count").
		Where("created_at >= ?", since).
		Group("1, 2").
		Order("1 ASC").
		Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	return rows, nil
}
