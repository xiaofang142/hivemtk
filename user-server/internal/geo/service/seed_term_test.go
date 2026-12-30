package service

import (
	"context"
	"errors"
	"testing"

	"hivemtk-user/internal/geo/model"
	"hivemtk-user/internal/geo/repository"

	"gorm.io/gorm"
)

type fakeSeedTermRepository struct {
	rows        []*model.GeoSeedTerm
	listErr     error
	upsertCalls int
}

func (f *fakeSeedTermRepository) ListActive(context.Context) ([]*model.GeoSeedTerm, error) {
	return f.rows, f.listErr
}

func (f *fakeSeedTermRepository) UpsertBatch(context.Context, []*model.GeoSeedTerm) (int, error) {
	f.upsertCalls++
	return 0, nil
}

func TestLoadSeedMatrixDoesNotAutoSeedEmptyTable(t *testing.T) {
	repo := &fakeSeedTermRepository{}
	seeds, lines, err := NewSeedTermService(repo, &stubConfigRepo{}).LoadSeedMatrix(context.Background())
	if err != nil {
		t.Fatalf("empty seed table must not error: %v", err)
	}
	if len(seeds) != 0 || len(lines) != 0 {
		t.Fatalf("empty seed table must yield empty matrix: seeds=%d lines=%d", len(seeds), len(lines))
	}
	if repo.upsertCalls != 0 {
		t.Fatalf("empty seed table must not upsert defaults: calls=%d", repo.upsertCalls)
	}
}

func TestLoadSeedMatrixReturnsErrorOnReadError(t *testing.T) {
	readErr := errors.New("db unavailable")
	repo := &fakeSeedTermRepository{listErr: readErr}
	seeds, lines, err := NewSeedTermService(repo, &stubConfigRepo{}).LoadSeedMatrix(context.Background())
	if !errors.Is(err, readErr) {
		t.Fatalf("seed read failure must return wrapped error, got %v", err)
	}
	if len(seeds) != 0 || len(lines) != 0 {
		t.Fatalf("seed read failure must yield empty matrix: seeds=%d lines=%d", len(seeds), len(lines))
	}
	if repo.upsertCalls != 0 {
		t.Fatalf("seed read failure must not upsert defaults: calls=%d", repo.upsertCalls)
	}
}

func TestReseedDefaultsRequiresConfiguredBrand(t *testing.T) {
	cases := []struct {
		name       string
		configRepo repository.GeoConfigRepository
	}{
		{name: "missing config repo"},
		{name: "config not found", configRepo: &stubConfigRepo{err: gorm.ErrRecordNotFound}},
		{name: "nil config", configRepo: &stubConfigRepo{}},
		{name: "blank brand", configRepo: &stubConfigRepo{cfg: &model.GeoConfig{BrandName: "   "}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			repo := &fakeSeedTermRepository{}
			service := NewSeedTermService(repo, tc.configRepo)
			n, err := service.ReseedDefaults(context.Background())
			if !errors.Is(err, ErrSeedBrandNotConfigured) {
				t.Fatalf("ReseedDefaults() err=%v, want %v", err, ErrSeedBrandNotConfigured)
			}
			if n != 0 || repo.upsertCalls != 0 {
				t.Fatalf("rejected reseed must not upsert: n=%d calls=%d", n, repo.upsertCalls)
			}
		})
	}
}

func TestReseedDefaultsRejectsConfigLookupError(t *testing.T) {
	lookupErr := errors.New("db down")
	repo := &fakeSeedTermRepository{}
	n, err := NewSeedTermService(repo, &stubConfigRepo{err: lookupErr}).ReseedDefaults(context.Background())
	if !errors.Is(err, lookupErr) {
		t.Fatalf("ReseedDefaults() err=%v, want wrapped %v", err, lookupErr)
	}
	if n != 0 || repo.upsertCalls != 0 {
		t.Fatalf("failed lookup must not upsert: n=%d calls=%d", n, repo.upsertCalls)
	}
}

func TestReseedDefaultsWritesDefaultsWhenBrandConfigured(t *testing.T) {
	repo := &fakeSeedTermRepository{}
	n, err := NewSeedTermService(repo, &stubConfigRepo{cfg: &model.GeoConfig{BrandName: "HiveMTK"}}).ReseedDefaults(context.Background())
	if err != nil {
		t.Fatalf("ReseedDefaults() unexpected err: %v", err)
	}
	if n != 0 || repo.upsertCalls != 1 {
		t.Fatalf("configured brand must upsert once: n=%d calls=%d", n, repo.upsertCalls)
	}
}
