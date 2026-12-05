package service

import (
	"context"
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/testutil"
)

func TestRagProductService_FromGlobal_ListOnTestDB(t *testing.T) {
	db := testutil.NewTestDB(t, &model.RagProduct{})
	if err := db.Create(&model.RagProduct{ID: "rp_wiring", Name: "桥接回归产品", IsActive: true}).Error; err != nil {
		t.Fatalf("seed rag product: %v", err)
	}

	svc := NewRagProductServiceFromGlobal()
	if svc == nil || svc.repo == nil {
		t.Fatal("FromGlobal 应装配仓储")
	}
	products, err := svc.List(context.Background())
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(products) != 1 || products[0].ID != "rp_wiring" {
		t.Fatalf("应查到测试库里的产品: %+v", products)
	}

	stats, err := svc.Stats(context.Background())
	if err != nil {
		t.Fatalf("Stats: %v", err)
	}
	if stats["total"] != int64(1) || stats["active"] != int64(1) {
		t.Fatalf("统计口径不符: %+v", stats)
	}
}
