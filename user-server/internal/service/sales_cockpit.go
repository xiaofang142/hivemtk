package service

import (
	"context"
	"fmt"
	"time"

	"hivemtk-user/internal/pkg/timeutil"
	"hivemtk-user/internal/repository"
)

type SalesCockpitService struct {
	repo *repository.SalesCockpitRepository
}

func NewSalesCockpitService() *SalesCockpitService {
	return &SalesCockpitService{repo: repository.NewSalesCockpitRepository()}
}

func (s *SalesCockpitService) GetCockpit(ctx context.Context) (map[string]any, error) {
	today := timeutil.BusinessToday()
	weekAgo := time.Now().AddDate(0, 0, -7)

	reactRuns, err := s.repo.CountWhereWithError(ctx, "llm_routing_logs", "created_at >= ?", today)
	if err != nil {
		return nil, fmt.Errorf("count sales cockpit react runs: %w", err)
	}
	sopRunning, err := s.repo.CountWhereWithError(ctx, "sop_executions", "created_at >= ? AND status IN ('running','pending','completed')", today)
	if err != nil {
		return nil, fmt.Errorf("count sales cockpit SOP executions: %w", err)
	}
	ragQueries, err := s.repo.CountWhereWithError(ctx, "rag_query_logs", "created_at >= ?", today)
	if err != nil {
		return nil, fmt.Errorf("count sales cockpit RAG queries: %w", err)
	}
	reachSent, err := s.repo.CountWhereWithError(ctx, "reach_jobs", "created_at >= ? AND state IS NOT NULL", today)
	if err != nil {
		return nil, fmt.Errorf("count sales cockpit reach jobs: %w", err)
	}

	llmRoutes, err := s.repo.LLMRouteStats(ctx, today)
	if err != nil {
		return nil, fmt.Errorf("read sales cockpit LLM routes: %w", err)
	}

	channelHealth, err := s.repo.ChannelHealth(ctx)
	if err != nil {
		return nil, fmt.Errorf("read sales cockpit channel health: %w", err)
	}

	intentDist, err := s.repo.IntentDistribution(ctx, weekAgo)
	if err != nil {
		return nil, fmt.Errorf("read sales cockpit intent distribution: %w", err)
	}

	topTools, err := s.repo.TopTools(ctx, weekAgo)
	if err != nil {
		return nil, fmt.Errorf("read sales cockpit top tools: %w", err)
	}

	return map[string]any{
		"react":              map[string]any{"totalRuns": reactRuns},
		"sop":                map[string]any{"executions": sopRunning},
		"rag":                map[string]any{"queries": ragQueries},
		"reach":              map[string]any{"sentToday": reachSent},
		"llmRoutes":          llmRoutes,
		"channelHealth":      channelHealth,
		"intentDistribution": intentDist,
		"topTools":           topTools,
	}, nil
}
