package service

import (
	"context"
	"errors"
	"testing"

	"hivemtk-user/internal/geo/model"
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
	seeds, lines := NewSeedTermService(repo).LoadSeedMatrix(context.Background())
	if len(seeds) != 0 || len(lines) != 0 {
		t.Fatalf("empty seed table must yield empty matrix: seeds=%d lines=%d", len(seeds), len(lines))
	}
	if repo.upsertCalls != 0 {
		t.Fatalf("empty seed table must not upsert defaults: calls=%d", repo.upsertCalls)
	}
}

func TestLoadSeedMatrixReturnsEmptyOnReadError(t *testing.T) {
	repo := &fakeSeedTermRepository{listErr: errors.New("db unavailable")}
	seeds, lines := NewSeedTermService(repo).LoadSeedMatrix(context.Background())
	if len(seeds) != 0 || len(lines) != 0 {
		t.Fatalf("seed read failure must yield empty matrix: seeds=%d lines=%d", len(seeds), len(lines))
	}
	if repo.upsertCalls != 0 {
		t.Fatalf("seed read failure must not upsert defaults: calls=%d", repo.upsertCalls)
	}
}
