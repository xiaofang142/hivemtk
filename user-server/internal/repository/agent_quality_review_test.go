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
		AccountID: 42, GroupCode: "qq", IsGroup: true, Scene: "demand", PolicyVersion: 3,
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

func TestAgentQualityReviewListFailureRecordsFiltersAndPaginates(t *testing.T) {
	ctx := tenant.OnlyTenant(context.Background(), 7)
	db := testutil.NewTestDB(t,
		&model.AgentQualitySample{}, &model.AgentReviewVerdict{},
		&model.AgentQualityReview{}, &model.LeadAnalysisCycle{}, &model.LeadAnalysisScope{},
		&model.ProfileTagReceipt{}, &model.CustomerProfileTask{},
	).WithContext(ctx)
	now := time.Unix(1700605000, 0).UTC()
	for _, scope := range []model.LeadAnalysisScope{
		{ScopeID: "scope-91", TenantID: 7, CanonicalAccountID: 91, GroupCode: "qq", Module: "lead", ConversationID: "g-91"},
		{ScopeID: "scope-92", TenantID: 7, CanonicalAccountID: 92, GroupCode: "qq", Module: "lead", ConversationID: "g-92"},
	} {
		if err := db.Create(&scope).Error; err != nil {
			t.Fatal(err)
		}
	}
	for _, cycle := range []model.LeadAnalysisCycle{
		{CycleID: "cycle-1", TenantID: 7, ScopeID: "scope-91", DeadlineAt: now, LeaseUntil: now, DueAt: now},
		{CycleID: "cycle-2", TenantID: 7, ScopeID: "scope-91", DeadlineAt: now, LeaseUntil: now, DueAt: now},
		{CycleID: "cycle-3", TenantID: 7, ScopeID: "scope-92", DeadlineAt: now, LeaseUntil: now, DueAt: now},
	} {
		if err := db.Create(&cycle).Error; err != nil {
			t.Fatal(err)
		}
	}
	receipt := model.ProfileTagReceipt{TenantID: 7, HubID: 901, Module: "profile", AccountID: 91, GroupCode: "qq", AgentID: 9, Mode: "enforce", Eligibility: "eligible", Partition: "fresh", EffectStatus: "pending", CreatedAt: now}
	if err := db.Create(&receipt).Error; err != nil {
		t.Fatal(err)
	}
	reviews := []model.AgentQualityReview{
		{TenantID: 7, WorkType: model.AgentWorkTypeLeadAnalysisCycle, WorkID: "cycle-1", Stage: model.AgentWorkStageAnalyse, ReasonCode: "parse_failures_exhausted", Source: model.AgentQualityReviewSourceFailureIsolation, Status: model.AgentQualityReviewStatusPending, CheckpointJSON: "{}"},
		{TenantID: 7, WorkType: model.AgentWorkTypeLeadAnalysisCycle, WorkID: "cycle-2", Stage: model.AgentWorkStageAnalyse, ReasonCode: "parse_failures_exhausted", Source: model.AgentQualityReviewSourceFailureIsolation, Status: model.AgentQualityReviewStatusPending, CheckpointJSON: "{}"},
		{TenantID: 7, WorkType: model.AgentWorkTypeLeadAnalysisCycle, WorkID: "cycle-3", Stage: model.AgentWorkStageAnalyse, ReasonCode: "block_budget_exceeded", Source: model.AgentQualityReviewSourceFailureIsolation, Status: model.AgentQualityReviewStatusPending, CheckpointJSON: "{}"},
		{TenantID: 7, WorkType: model.AgentWorkTypeProfileTask, WorkID: "901", MemberID: "speaker", Stage: model.AgentWorkStageAnalyse, ReasonCode: "identity_conflict", Source: model.AgentQualityReviewSourceFailureIsolation, Status: model.AgentQualityReviewStatusPending, CheckpointJSON: "{}"},
		{TenantID: 8, WorkType: model.AgentWorkTypeLeadAnalysisCycle, WorkID: "cycle-1", Stage: model.AgentWorkStageAnalyse, ReasonCode: "parse_failures_exhausted", Source: model.AgentQualityReviewSourceFailureIsolation, Status: model.AgentQualityReviewStatusPending, CheckpointJSON: "{}"},
	}
	for i := range reviews {
		if err := db.Create(&reviews[i]).Error; err != nil {
			t.Fatal(err)
		}
	}
	sample := reviewTestSample(t, 7)
	sample.AccountID = 91
	if err := db.Create(&sample).Error; err != nil {
		t.Fatal(err)
	}
	repo := NewAgentQualitySampleRepository(db)
	records, total, err := repo.ListReviewRecords(ctx, AgentQualityReviewFilter{Kind: "failure", Module: model.AgentQualityModuleLead, AccountID: 91, Reason: "parse_failures_exhausted"})
	if err != nil || total != 2 || len(records) != 2 {
		t.Fatalf("失败复核按账号模块原因过滤失败: total=%d len=%d err=%v", total, len(records), err)
	}
	for _, record := range records {
		if record.Kind != "failure" || record.Failure == nil || record.AccountID != 91 || record.Module != model.AgentQualityModuleLead || record.Failure.ReasonCode != "parse_failures_exhausted" {
			t.Fatalf("失败复核归属错误: %+v", record)
		}
	}
	next, nextTotal, err := repo.ListReviewRecords(ctx, AgentQualityReviewFilter{Kind: "failure", Module: model.AgentQualityModuleLead, AccountID: 91, Reason: "parse_failures_exhausted", Cursor: records[0].Failure.ID, Limit: 1})
	if err != nil || nextTotal != 2 || len(next) != 1 || next[0].Failure.ID != records[1].Failure.ID {
		t.Fatalf("失败复核游标分页错误: next=%+v total=%d err=%v", next, nextTotal, err)
	}
	other, otherTotal, err := repo.ListReviewRecords(ctx, AgentQualityReviewFilter{Kind: "failure", AccountID: 92})
	if err != nil || otherTotal != 1 || len(other) != 1 || other[0].Failure.WorkID != "cycle-3" {
		t.Fatalf("失败复核账号过滤错误: other=%+v total=%d err=%v", other, otherTotal, err)
	}
	profile, profileTotal, err := repo.ListReviewRecords(ctx, AgentQualityReviewFilter{Kind: "failure", Module: model.AgentQualityModuleProfile, AccountID: 91, Reason: "identity_conflict"})
	if err != nil || profileTotal != 1 || len(profile) != 1 || profile[0].Module != model.AgentQualityModuleProfile || profile[0].Failure.WorkID != "901" {
		t.Fatalf("画像失败复核过滤错误: profile=%+v total=%d err=%v", profile, profileTotal, err)
	}
	empty, emptyTotal, err := repo.ListReviewRecords(ctx, AgentQualityReviewFilter{Kind: "failure", Module: model.AgentQualityModuleReply})
	if err != nil || emptyTotal != 0 || len(empty) != 0 {
		t.Fatalf("无匹配模块应返回空: empty=%+v total=%d err=%v", empty, emptyTotal, err)
	}
	sampleRecords, sampleTotal, err := repo.ListReviewRecords(ctx, AgentQualityReviewFilter{Kind: "", AccountID: 91, Limit: 10})
	if err != nil || sampleTotal != 1 || len(sampleRecords) != 1 || sampleRecords[0].Failure != nil || sampleRecords[0].Sample.ID != sample.ID {
		t.Fatalf("默认样例列表行为不应改变: records=%+v total=%d err=%v", sampleRecords, sampleTotal, err)
	}
}
