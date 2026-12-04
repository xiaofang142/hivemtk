package service

import (
	"context"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/repository"
)

type AISuggestionService struct {
	suggestionRepo *repository.AISuggestionRepository
}

func NewAISuggestionServiceWithRepo(repo *repository.AISuggestionRepository) *AISuggestionService {
	return &AISuggestionService{suggestionRepo: repo}
}

func NewAISuggestionService() *AISuggestionService {
	return NewAISuggestionServiceWithRepo(repository.NewAISuggestionRepository())
}

func (s *AISuggestionService) GetSuggestions(ctx context.Context, sessionID string) ([]*model.AISuggestion, error) {
	return s.suggestionRepo.GetBySessionID(ctx, sessionID)
}

func (s *AISuggestionService) UseSuggestion(ctx context.Context, id uint, agentID uint) error {
	return s.suggestionRepo.MarkAsUsed(ctx, id, agentID)
}
