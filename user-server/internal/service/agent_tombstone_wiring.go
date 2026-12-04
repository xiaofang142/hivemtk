package service

import (
	"context"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/repository"
)

func NewRecallTombstoneService(repo *repository.MessageTombstoneRepository) *AgentContextTombstoneService {
	return NewAgentContextTombstoneService(MessageTombstoneHooks{
		Persist: func(ctx context.Context, item model.MessageTombstone) error {
			if repo == nil {
				return ErrAgentContextTombstoneHooks
			}
			return repo.Upsert(ctx, &item)
		},
		InvalidateSummary: func(context.Context, model.MessageTombstone) error { return nil },
		InvalidateNative:  func(context.Context, model.MessageTombstone) error { return nil },
	})
}
