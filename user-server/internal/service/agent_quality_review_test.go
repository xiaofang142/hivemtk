package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/repository"
)

func TestAgentQualityReviewServiceListsFailureAndSampleRecords(t *testing.T) {
	ctx := tenant.OnlyTenant(context.Background(), 7)
	db := testutil.NewTestDB(t,
		&model.AgentQualitySample{}, &model.AgentReviewVerdict{},
		&model.AgentQualityReview{}, &model.LeadAnalysisCycle{}, &model.LeadAnalysisScope{},
	).WithContext(ctx)
	now := time.Unix(1700605000, 0).UTC()
	scope := model.LeadAnalysisScope{ScopeID: "scope-91", TenantID: 7, CanonicalAccountID: 91, GroupCode: "qq", Module: "lead", ConversationID: "g-91"}
	if err := db.Create(&scope).Error; err != nil {
		t.Fatal(err)
	}
	cycle := model.LeadAnalysisCycle{CycleID: "cycle-1", TenantID: 7, ScopeID: "scope-91", DeadlineAt: now, LeaseUntil: now, DueAt: now}
	if err := db.Create(&cycle).Error; err != nil {
		t.Fatal(err)
	}
	failure := model.AgentQualityReview{TenantID: 7, WorkType: model.AgentWorkTypeLeadAnalysisCycle, WorkID: "cycle-1",
		MemberID: "member-1", Stage: model.AgentWorkStageAnalyse, ReasonCode: "parse_failures_exhausted",
		Source: model.AgentQualityReviewSourceFailureIsolation, Status: model.AgentQualityReviewStatusPending,
		Reason: "结构连续失败", CheckpointJSON: "{}"}
	if err := db.Create(&failure).Error; err != nil {
		t.Fatal(err)
	}
	sample := model.AgentQualitySample{
		TenantID: 7, WindowKey: "2026-W51", WindowStart: now.Add(-7 * 24 * time.Hour), WindowEnd: now,
		Module: model.AgentQualityModuleLead, Layer: "lead_hit", ObjectType: "judgement", ObjectID: "judgement-sample",
		AccountID: 91, GroupCode: "qq", Scene: "demand", PolicyVersion: 3,
		PopulationMode: model.AgentQualityPopulationImmutable, PopulationSize: 1, SampleSize: 1,
		InclusionProbability: 1, Seed: "seed", SampleKey: "sample-key", Selected: true, Purpose: "weekly",
		AuditAt: now, SampledAt: now, Version: 1,
		EvidenceHubIDs: model.JSONInts{101}, EvidenceRefs: model.JSONStrings{"hub-101"},
	}
	if err := db.Create(&sample).Error; err != nil {
		t.Fatal(err)
	}
	resolver := func(_ context.Context, userID uint) (CustomerDataScope, error) {
		if userID == 1 {
			return CustomerDataScope{UserID: 1, AllAccounts: true}, nil
		}
		if userID == 2 {
			return CustomerDataScope{UserID: 2, RestrictedAccounts: true, AccountIDs: []string{"91"}}, nil
		}
		return CustomerDataScope{UserID: userID, RestrictedAccounts: true, AccountIDs: []string{"92"}}, nil
	}
	service := NewAgentQualityReviewService(repository.NewAgentQualitySampleRepository(db), resolver)
	result, err := service.ListReviews(ctx, 2, AgentQualityReviewQuery{Kind: "failure", Module: model.AgentQualityModuleLead, Status: "pending", Reason: "parse_failures_exhausted", AccountID: 91})
	if err != nil || result.Total != 1 || len(result.List) != 1 {
		t.Fatalf("失败复核列表失败: result=%+v err=%v", result, err)
	}
	item := result.List[0]
	if item.Kind != "failure" || item.ID != failure.ID || item.Status != "pending" || item.AccountID != 91 || item.Module != model.AgentQualityModuleLead ||
		item.WorkType != model.AgentWorkTypeLeadAnalysisCycle || item.WorkID != "cycle-1" || item.MemberID != "member-1" ||
		item.ReasonCode != "parse_failures_exhausted" || item.Reason != "结构连续失败" || len(item.Verdicts) != 0 || result.NextCursor != failure.ID {
		t.Fatalf("失败复核条目错误: %+v", item)
	}
	if _, err := service.ListReviews(ctx, 3, AgentQualityReviewQuery{Kind: "failure", AccountID: 91}); !errors.Is(err, ErrAgentQualityReviewForbidden) {
		t.Fatalf("越权账号应拒绝: %v", err)
	}
	restricted, err := service.ListReviews(ctx, 3, AgentQualityReviewQuery{Kind: "failure"})
	if err != nil || restricted.Total != 0 || len(restricted.List) != 0 {
		t.Fatalf("受限账号不应看到其他账号失败复核: %+v err=%v", restricted, err)
	}
	samples, err := service.ListReviews(ctx, 2, AgentQualityReviewQuery{Kind: "sample"})
	if err != nil || samples.Total != 1 || len(samples.List) != 1 || samples.List[0].Kind != "sample" || samples.List[0].ID != sample.ID {
		t.Fatalf("随机样本列表行为错误: %+v err=%v", samples, err)
	}
	defaultList, err := service.ListReviews(ctx, 2, AgentQualityReviewQuery{})
	if err != nil || defaultList.Total != 1 || len(defaultList.List) != 1 || defaultList.List[0].Kind != "sample" {
		t.Fatalf("默认列表应保持随机样本: %+v err=%v", defaultList, err)
	}
	if _, err := service.ListReviews(ctx, 2, AgentQualityReviewQuery{Kind: "unknown"}); !errors.Is(err, ErrAgentQualityReviewInvalid) {
		t.Fatalf("非法类型应拒绝: %v", err)
	}
}
