package service

import (
	"context"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/repository"
)

type PromptService struct {
	repo *repository.PromptRepo
}

func NewPromptService() *PromptService {
	return &PromptService{repo: repository.NewPromptRepo()}
}

func NewPromptServiceWithRepo(repo *repository.PromptRepo) *PromptService {
	return &PromptService{repo: repo}
}

func (s *PromptService) ListVersions(ctx context.Context, idStr string, sopID uint, sopNodeID string, status string) ([]model.PromptCandidate, error) {
	return s.repo.ListVersions(ctx, idStr, sopID, sopNodeID, status)
}

func (s *PromptService) ListABTests(ctx context.Context, status string) ([]model.PromptABTest, error) {
	return s.repo.ListABTests(ctx, status)
}

func (s *PromptService) Create(ctx context.Context, p *model.PromptCandidate) error {
	return s.repo.Create(ctx, p)
}

func (s *PromptService) GetByID(ctx context.Context, id uint) (*model.PromptCandidate, error) {
	return s.repo.GetByID(ctx, id)
}

func (s *PromptService) List(ctx context.Context, page, pageSize int, status, sopNodeID string, sopID uint) ([]model.PromptCandidate, int64, error) {
	return s.repo.List(ctx, page, pageSize, status, sopNodeID, sopID)
}
