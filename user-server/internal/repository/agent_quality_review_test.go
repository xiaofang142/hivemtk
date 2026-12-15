package repository

import (
	"context"
	"errors"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
)

func reviewTestSample(t *testing.T, tenantID uint) model.AgentQualitySample {
	t.Helper()
	now := time.Unix(1700605000, 0).UTC()
	return model.AgentQualitySample{
		TenantID: tenantID, WindowKey: "2026-W51", WindowStart: now.Add(-7 * 24 * time.Hour), WindowEnd: now,
		Module: model.AgentQualityModuleLead, Layer: "lead_hit", ObjectType: "judgement", ObjectID: "j-1",
		AccountID: 42, Platform: "qq", IsGroup: true, Scene: "demand", PolicyVersion: 3,
		PopulationMode: model.AgentQualityPopulationImmutable, PopulationSize: 1, SampleSize: 1,
		InclusionProbability: 1, Seed: "seed", SampleKey: "sample-key", Selected: true, Purpose: "weekly",
		AuditAt: now, SampledAt: now, Version: 1,
		EvidenceHubIDs: model.JSONInts{101}, EvidenceRefs: model.JSONStrings{"hub-101"},
	}
}

func TestAgentQualityReviewAppendVerdictIdempotencyAndRevision(t *testing.T) {
	ctx := tenant.OnlyTenant(context.Background(), 7)
	db := testutil.NewTestDB(t,
		&model.AgentQualitySample{}, &model.AgentReviewVerdict{},
		&model.MessageHub{}, &model.Clue{}, &model.LeadNotifyOutbox{},
	).WithContext(ctx)
	sample := reviewTestSample(t, 7)
	if err := db.Create(&sample).Error; err != nil {
		t.Fatal(err)
	}
	repo := NewAgentQualitySampleRepository(db)
	first, replay, updated, all, idempotent, err := repo.AppendVerdict(ctx, sample.ID, 1, model.AgentReviewVerdict{
		Round: 1, ReviewerID: 9, RequestID: "req-1", PayloadHash: "hash-a",
		Verdict: model.AgentQualityVerdictPass, ReasonCode: "accurate",
		Dimensions: map[string]model.AgentReviewDimension{}, EvidenceRefs: model.JSONStrings{"101"},
	})
	if err != nil || idempotent || first.Revision != 1 || updated.Version != 2 || len(all) != 1 || first.ReviewID != sample.ID {
		t.Fatalf("首次复核失败: first=%+v updated=%+v all=%d idem=%v err=%v", first, updated, len(all), idempotent, err)
	}
	_, replay, updated, all, idempotent, err = repo.AppendVerdict(ctx, sample.ID, 1, model.AgentReviewVerdict{
		Round: 1, ReviewerID: 9, RequestID: "req-1", PayloadHash: "hash-a",
		Verdict: model.AgentQualityVerdictPass, ReasonCode: "accurate",
		Dimensions: map[string]model.AgentReviewDimension{}, EvidenceRefs: model.JSONStrings{"101"},
	})
	if err != nil || !idempotent || replay.ID != first.ID || updated.Version != 2 || len(all) != 1 {
		t.Fatalf("相同请求应幂等: replay=%+v updated=%+v all=%d idem=%v err=%v", replay, updated, len(all), idempotent, err)
	}
	_, _, _, _, _, err = repo.AppendVerdict(ctx, sample.ID, 1, model.AgentReviewVerdict{
		Round: 1, ReviewerID: 9, RequestID: "req-1", PayloadHash: "hash-different",
		Verdict: model.AgentQualityVerdictFail, ReasonCode: "wrong",
		Dimensions: map[string]model.AgentReviewDimension{}, EvidenceRefs: model.JSONStrings{"101"},
	})
	if !errors.Is(err, ErrAgentQualityReviewRequestConflict) {
		t.Fatalf("相同请求 ID 不同内容应拒绝: %v", err)
	}
	_, _, _, _, _, err = repo.AppendVerdict(ctx, sample.ID, 1, model.AgentReviewVerdict{
		Round: 1, ReviewerID: 9, RequestID: "req-2", PayloadHash: "hash-b",
		Verdict: model.AgentQualityVerdictFail, ReasonCode: "wrong",
		Dimensions: map[string]model.AgentReviewDimension{}, EvidenceRefs: model.JSONStrings{"101"},
	})
	if !errors.Is(err, ErrAgentQualityReviewVersionConflict) {
		t.Fatalf("旧版本写入应冲突: %v", err)
	}
	second, _, updated, all, idempotent, err := repo.AppendVerdict(ctx, sample.ID, 2, model.AgentReviewVerdict{
		Round: 1, ReviewerID: 9, RequestID: "req-2", PayloadHash: "hash-b",
		Verdict: model.AgentQualityVerdictFail, ReasonCode: "wrong",
		Dimensions: map[string]model.AgentReviewDimension{}, EvidenceRefs: model.JSONStrings{"101"},
	})
	if err != nil || idempotent || second.Revision != 2 || updated.Version != 3 || len(all) != 2 {
		t.Fatalf("修订记录失败: second=%+v updated=%+v all=%d idem=%v err=%v", second, updated, len(all), idempotent, err)
	}
	var verdictCount int64
	if err := db.Model(&model.AgentReviewVerdict{}).Where("tenant_id = ? AND review_id = ?", 7, sample.ID).Count(&verdictCount).Error; err != nil || verdictCount != 2 {
		t.Fatalf("修订历史应保留两条: count=%d err=%v", verdictCount, err)
	}
	otherCtx := tenant.OnlyTenant(context.Background(), 8)
	if _, err := repo.GetReview(otherCtx, sample.ID); !errors.Is(err, ErrAgentQualityReviewNotFound) {
		t.Fatalf("跨租户读取应不可见: %v", err)
	}
	if _, _, _, _, _, err := repo.AppendVerdict(otherCtx, sample.ID, 3, model.AgentReviewVerdict{
		Round: 1, ReviewerID: 9, RequestID: "req-other", PayloadHash: "hash-other",
		Verdict: model.AgentQualityVerdictPass, Dimensions: map[string]model.AgentReviewDimension{},
	}); !errors.Is(err, ErrAgentQualityReviewNotFound) {
		t.Fatalf("跨租户写入应不可见: %v", err)
	}
	for name, row := range map[string]any{
		"message_hub": &model.MessageHub{}, "clues": &model.Clue{}, "lead_notify_outbox": &model.LeadNotifyOutbox{},
	} {
		var count int64
		if err := db.Model(row).Where("tenant_id = ?", 7).Count(&count).Error; err != nil || count != 0 {
			t.Fatalf("复核产生业务写入 %s=%d err=%v", name, count, err)
		}
	}
}

func TestAgentQualitySampleRepositoryRejectsWrongTenant(t *testing.T) {
	ctx := tenant.OnlyTenant(context.Background(), 7)
	db := testutil.NewTestDB(t, &model.AgentQualitySample{}, &model.AgentReviewVerdict{}).WithContext(ctx)
	repo := NewAgentQualitySampleRepository(db)
	row := reviewTestSample(t, 8)
	if _, err := repo.SaveSamples(ctx, []model.AgentQualitySample{row}, false); !errors.Is(err, ErrAgentQualitySampleInvalid) {
		t.Fatalf("跨租户保存应拒绝: %v", err)
	}
}
