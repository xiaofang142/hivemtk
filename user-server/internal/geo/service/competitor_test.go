package service

import (
	"context"
	"testing"

	"hivemtk-user/internal/geo/model"
)

type fakeGeoCompetitorRepo struct{}

func (fakeGeoCompetitorRepo) List(context.Context, string) ([]*model.GeoCompetitor, error) {
	panic("unexpected List call")
}
func (fakeGeoCompetitorRepo) GetByID(context.Context, uint) (*model.GeoCompetitor, error) {
	panic("unexpected GetByID call")
}
func (fakeGeoCompetitorRepo) Create(context.Context, *model.GeoCompetitor) error {
	panic("unexpected Create call")
}
func (fakeGeoCompetitorRepo) Update(context.Context, *model.GeoCompetitor) error {
	panic("unexpected Update call")
}
func (fakeGeoCompetitorRepo) Delete(context.Context, uint) error {
	panic("unexpected Delete call")
}
func (fakeGeoCompetitorRepo) ListActive(context.Context) ([]*model.GeoCompetitor, error) {
	panic("unexpected ListActive call")
}

func TestCreateCompetitorRejectsBlankName(t *testing.T) {
	svc := NewGeoCompetitorService(fakeGeoCompetitorRepo{})
	_, err := svc.CreateCompetitor(context.Background(), CompetitorDTO{
		Name:   "   ",
		Domain: "example.com",
	})
	if err == nil {
		t.Fatal("expected error for blank name")
	}
}

func TestCreateCompetitorRejectsEmptyName(t *testing.T) {
	svc := NewGeoCompetitorService(fakeGeoCompetitorRepo{})
	_, err := svc.CreateCompetitor(context.Background(), CompetitorDTO{
		Name:   "",
		Domain: "example.com",
	})
	if err == nil {
		t.Fatal("expected error for empty name")
	}
}
