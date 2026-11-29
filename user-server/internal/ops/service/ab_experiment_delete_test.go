// ab_experiment_delete_test.go —— F-S052-06 回归：删除必须单事务 + 仅草稿。
package service

import (
	"context"
	"errors"
	"testing"

	"hivemtk-user/internal/ops/model"
)

func TestDeleteExperiment_CascadesInTransaction(t *testing.T) {
	db := setupABExperimentServiceTestDB(t)
	ctx := context.Background()
	svc := NewABExperimentService()

	exp := &model.ABExperiment{Name: "draft", SourceType: "page", SourceID: "src-d1", Status: "draft", CreatedBy: 1}
	if err := db.Create(exp).Error; err != nil {
		t.Fatalf("seed experiment: %v", err)
	}
	variant := &model.ABVariant{ExperimentID: exp.ID, Name: "control"}
	if err := db.Create(variant).Error; err != nil {
		t.Fatalf("seed variant: %v", err)
	}
	if err := db.Create(&model.ABConversionEvent{
		ExperimentID: exp.ID, EventName: "click", EventType: "click", VariantID: variant.ID,
	}).Error; err != nil {
		t.Fatalf("seed event: %v", err)
	}
	if err := db.Create(&model.ABExperimentResult{
		ExperimentID: exp.ID, VariantID: variant.ID, VariantName: "control",
	}).Error; err != nil {
		t.Fatalf("seed result: %v", err)
	}

	if err := svc.DeleteExperiment(ctx, exp.ID); err != nil {
		t.Fatalf("DeleteExperiment draft: %v", err)
	}

	var expLeft model.ABExperiment
	if err := db.First(&expLeft, exp.ID).Error; err == nil {
		t.Fatal("experiment 未删除")
	}

	for name, dest := range map[string]any{
		"variant": &model.ABVariant{},
		"event":   &model.ABConversionEvent{},
		"result":  &model.ABExperimentResult{},
	} {
		var count int64
		if err := db.Model(dest).Where("experiment_id = ?", exp.ID).Count(&count).Error; err != nil {
			t.Fatalf("count %s: %v", name, err)
		}
		if count != 0 {
			t.Fatalf("%s 未随实验删除（残留 %d 行）", name, count)
		}
	}
}

func TestDeleteExperiment_RejectsRunningExperiment(t *testing.T) {
	db := setupABExperimentServiceTestDB(t)
	ctx := context.Background()
	svc := NewABExperimentService()

	exp := &model.ABExperiment{Name: "running", SourceType: "page", SourceID: "src-d2", Status: "running", CreatedBy: 1}
	if err := db.Create(exp).Error; err != nil {
		t.Fatalf("seed experiment: %v", err)
	}
	if err := db.Create(&model.ABVariant{ExperimentID: exp.ID, Name: "control"}).Error; err != nil {
		t.Fatalf("seed variant: %v", err)
	}

	err := svc.DeleteExperiment(ctx, exp.ID)
	if !errors.Is(err, ErrExperimentNotDeletable) {
		t.Fatalf("running 实验期望 ErrExperimentNotDeletable，got %v", err)
	}

	var variants int64
	if err := db.Model(&model.ABVariant{}).Where("experiment_id = ?", exp.ID).Count(&variants).Error; err != nil {
		t.Fatalf("count variants: %v", err)
	}
	if variants != 1 {
		t.Fatalf("拒绝删除时变体不得被删，got %d", variants)
	}
}
