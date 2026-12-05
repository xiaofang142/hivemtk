package service

import (
	"context"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/repository"
)

type SupportMetricsService interface {
	Available() bool
	Collect(ctx context.Context, days int) (*model.SupportMetrics, error)
}

type supportMetricsService struct {
	repo repository.SupportMetricsRepository
}

func NewSupportMetricsService(repo repository.SupportMetricsRepository) SupportMetricsService {
	return &supportMetricsService{repo: repo}
}

func (s *supportMetricsService) Available() bool {
	return s != nil && s.repo != nil && s.repo.Available()
}

func (s *supportMetricsService) Collect(ctx context.Context, days int) (*model.SupportMetrics, error) {
	days = normalizeDays(days)
	end := time.Now()
	start := end.AddDate(0, 0, -days)

	row, err := s.repo.QuerySupportMetrics(ctx, start, end)
	if err != nil {
		return nil, err
	}

	return &model.SupportMetrics{
		WindowStart:         start,
		WindowEnd:           end,
		TotalSessions:       row.TotalSessions,
		HandoffSessions:     row.HandoffSessions,
		SelfServiceSessions: row.SelfServiceSessions,
		SelfServiceRate:     supportRatio(row.SelfServiceSessions, row.TotalSessions),
		HandoffRate:         supportRatio(row.HandoffSessions, row.TotalSessions),
		AvgTurns:            avgCount(row.MessageTotal, row.TotalSessions),
		RagRecallAccuracy:   row.RagAvgRecall,
		RagPrecision:        row.RagAvgPrecision,
		RagTotalQueries:     row.RagTotal,
	}, nil
}

func normalizeDays(days int) int {
	if days <= 0 {
		return 30
	}
	if days > 365 {
		return 365
	}
	return days
}

func supportRatio(num, den int64) float64 {
	if den <= 0 {
		return 0
	}
	return float64(num) / float64(den) * 100
}

func avgCount(sum, count int64) float64 {
	if count <= 0 {
		return 0
	}
	return float64(sum) / float64(count)
}
