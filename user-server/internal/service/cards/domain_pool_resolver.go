package cards

import (
	"context"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/repository"
)

type DomainPoolResolver interface {
	GetByID(ctx context.Context, id int) (*model.DomainPool, error)
}

type repoDomainPoolResolver struct {
	repo repository.DomainPoolRepository
}

func newRepoDomainPoolResolver(repo repository.DomainPoolRepository) DomainPoolResolver {
	return &repoDomainPoolResolver{repo: repo}
}

func (r *repoDomainPoolResolver) GetByID(ctx context.Context, id int) (*model.DomainPool, error) {
	return r.repo.GetByID(ctx, id)
}
