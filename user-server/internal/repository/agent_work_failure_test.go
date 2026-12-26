package repository

import (
	"context"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"

	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func agentWorkRepositoryFixture(t *testing.T) (*gorm.DB, context.Context, LeadAnalysisIdentity, LeadAnalysisCycleRepository, AgentWorkFailureRepository, AgentQualityReviewRepository) {
	t.Helper()
	database := testutil.NewTestDB(t, &model.MessageHub{}, &model.LeadAnalysisScope{}, &model.LeadAnalysisReceipt{},
		&model.LeadAnalysisCycle{}, &model.LeadAnalysisEffect{}, &model.LeadMiningJudgement{},
		&model.AgentWorkFailure{}, &model.AgentQualityReview{}, &model.CustomerProfileTask{}, &model.ProfileTagReceipt{})
	ctx := tenant.WithTenantID(context.Background(), 7)
	identity := LeadAnalysisIdentity{CanonicalAccountID: 91, GroupCode: "qq", AccountID: "41", Namespace: "platform", ConversationID: "group", IsGroup: true, Module: "lead"}
	return database, ctx, identity, NewLeadAnalysisCycleRepositoryWithDB(database), NewAgentWorkFailureRepositoryWithDB(database), NewAgentQualityReviewRepositoryWithDB(database)
}

func TestAgentWorkFailure_RepositoryParseFailuresIsolateAndReleaseSuccessor(t *testing.T) {
	database, ctx, identity, cycles, failures, reviews := agentWorkRepositoryFixture(t)
	t0 := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)
	for _, id := range []int64{1, 2} {
		leadCycleMessage(t, database, ctx, id)
		require.NoError(t, cycles.Register(ctx, identity, id))
	}
	cycle, err := cycles.ClaimAt(ctx, identity, 2, 10*time.Minute, `{"agent_id":8}`, t0)
	require.NoError(t, err)
	require.NotNil(t, cycle)
	originalToken := cycle.LeaseToken
	require.Equal(t, 1, cycle.Generation)
	for _, id := range []int64{3, 4} {
		leadCycleMessage(t, database, ctx, id)
		require.NoError(t, cycles.Register(ctx, identity, id))
	}
	parseEvent := func(now time.Time, settlement string) AgentWorkFailureEvent {
		return AgentWorkFailureEvent{TenantID: 7, WorkType: model.AgentWorkTypeLeadAnalysisCycle, WorkID: cycle.CycleID,
			Stage: model.AgentWorkStageAnalyse, InputDigest: "digest-a", StructureVersion: "structure-v1",
			FailureClass: model.AgentFailureClassParse, ReasonCode: "invalid_structure", Reason: "bad output " + settlement,
			SettlementID: settlement, BlockBudget: 14 * time.Minute, Now: now}
	}
	first, err := failures.Record(ctx, parseEvent(t0, "settlement-1"))
	require.NoError(t, err)
	require.Equal(t, 1, first.ParseFailures)
	require.Equal(t, 1, first.FailureCount)
	require.NotNil(t, first.FirstFailureAt)
	require.True(t, first.FirstFailureAt.Equal(t0))
	require.NotNil(t, first.BlockDeadline)
	require.True(t, first.BlockDeadline.Equal(t0.Add(14*time.Minute)))
	duplicate, err := failures.Record(ctx, parseEvent(t0, "settlement-1"))
	require.NoError(t, err)
	require.Equal(t, 1, duplicate.ParseFailures)
	require.Equal(t, 1, duplicate.FailureCount)
	second, err := failures.Record(ctx, parseEvent(t0.Add(30*time.Second), "settlement-2"))
	require.NoError(t, err)
	require.Equal(t, 2, second.ParseFailures)
	require.True(t, second.FirstFailureAt.Equal(t0))
	third := parseEvent(t0.Add(150*time.Second), "settlement-3")
	review, err := cycles.IsolateCycleByID(ctx, 7, cycle.CycleID, originalToken, "", "parse_failures_exhausted",
		model.AgentWorkStageAnalyse, "{}", &third, t0.Add(150*time.Second))
	require.NoError(t, err)
	require.NotNil(t, review)
	require.Equal(t, model.AgentQualityReviewSourceFailureIsolation, review.Source)
	require.Equal(t, model.AgentQualityReviewStatusPending, review.Status)
	require.Equal(t, cycle.CycleID, review.WorkID)
	require.Equal(t, "parse_failures_exhausted", review.ReasonCode)
	sameReview, err := reviews.GetByIdentity(ctx, model.AgentWorkTypeLeadAnalysisCycle, cycle.CycleID, "", model.AgentWorkStageAnalyse, "parse_failures_exhausted")
	require.NoError(t, err)
	require.NotNil(t, sameReview)
	require.Equal(t, review.ID, sameReview.ID)
	storedFailure, err := failures.Get(ctx, model.AgentWorkTypeLeadAnalysisCycle, cycle.CycleID, "", model.AgentWorkStageAnalyse)
	require.NoError(t, err)
	require.NotNil(t, storedFailure)
	require.Equal(t, model.AgentWorkFailureStatusIsolated, storedFailure.Status)
	require.Equal(t, 3, storedFailure.ParseFailures)
	require.True(t, storedFailure.FirstFailureAt.Equal(t0))
	require.True(t, storedFailure.IsolatedAt.Equal(t0.Add(150*time.Second)))
	require.Equal(t, review.ID, storedFailure.ReviewID)
	var storedCycle model.LeadAnalysisCycle
	require.NoError(t, database.WithContext(ctx).Where("tenant_id = ? AND cycle_id = ?", 7, cycle.CycleID).Take(&storedCycle).Error)
	require.Equal(t, "isolated", storedCycle.Status)
	require.Empty(t, storedCycle.LeaseToken)
	require.Greater(t, storedCycle.Generation, cycle.Generation)
	require.Equal(t, "parse_failures_exhausted", storedCycle.FailureReason)
	var receipts []model.LeadAnalysisReceipt
	require.NoError(t, database.WithContext(ctx).Where("tenant_id = ? AND hub_id IN ?", 7, []int64{1, 2}).Order("hub_id").Find(&receipts).Error)
	for _, receipt := range receipts {
		require.Equal(t, "review", receipt.State)
		require.Empty(t, receipt.CycleID)
	}
	var scope model.LeadAnalysisScope
	require.NoError(t, database.WithContext(ctx).Where("tenant_id = ? AND scope_id = ?", 7, cycle.ScopeID).Take(&scope).Error)
	require.Empty(t, scope.ActiveCycleID)
	require.ErrorIs(t, cycles.CompleteAt(ctx, identity, cycle.CycleID, originalToken,
		&model.LeadMiningJudgement{EvidenceComplete: true}, "{}", t0.Add(150*time.Second)), ErrLeadAnalysisLeaseLost)
	require.ErrorIs(t, cycles.ReleaseFailureAt(ctx, identity, cycle.CycleID, originalToken, time.Second, nil, nil, "", t0.Add(150*time.Second)), ErrLeadAnalysisLeaseLost)
	_, err = cycles.IsolateCycleByID(ctx, 7, cycle.CycleID, "", "", "parse_failures_exhausted", model.AgentWorkStageAnalyse, "{}", nil, t0.Add(160*time.Second))
	require.NoError(t, err)
	var reviewCount int64
	require.NoError(t, database.WithContext(ctx).Model(&model.AgentQualityReview{}).Where("tenant_id = ?", 7).Count(&reviewCount).Error)
	require.EqualValues(t, 1, reviewCount)
	again, err := failures.Get(ctx, model.AgentWorkTypeLeadAnalysisCycle, cycle.CycleID, "", model.AgentWorkStageAnalyse)
	require.NoError(t, err)
	require.True(t, again.IsolatedAt.Equal(t0.Add(150*time.Second)))
	successor, err := cycles.ClaimAt(ctx, identity, 2, 10*time.Minute, `{"agent_id":8}`, t0.Add(150*time.Second))
	require.NoError(t, err)
	require.NotNil(t, successor)
	require.NotEqual(t, cycle.CycleID, successor.CycleID)
	require.Equal(t, model.JSONStrings{"3", "4"}, successor.MessageIDs)
	require.Equal(t, 1, successor.Generation)
}

func TestAgentWorkFailure_IsolateMissingCycleResolvesActiveFailure(t *testing.T) {
	database, ctx, _, cycles, failures, _ := agentWorkRepositoryFixture(t)
	t0 := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)
	failure, err := failures.Record(ctx, AgentWorkFailureEvent{TenantID: 7, WorkType: model.AgentWorkTypeLeadAnalysisCycle,
		WorkID: "missing-cycle", Stage: model.AgentWorkStageAnalyse, FailureClass: model.AgentFailureClassToolUnavailable,
		ReasonCode: "tool_unavailable", Reason: "tool unavailable", SettlementID: "settlement-missing", BlockBudget: 14 * time.Minute, Now: t0})
	require.NoError(t, err)
	require.Equal(t, model.AgentWorkFailureStatusActive, failure.Status)
	systemCtx := tenant.WithSystemScope(context.Background())
	isolatedAt := t0.Add(15 * time.Minute)
	review, err := cycles.IsolateCycleByID(systemCtx, 7, "missing-cycle", "", "", "block_budget_exceeded",
		model.AgentWorkStageAnalyse, "{}", nil, isolatedAt)
	require.NoError(t, err)
	require.Nil(t, review)
	stored, err := failures.Get(ctx, model.AgentWorkTypeLeadAnalysisCycle, "missing-cycle", "", model.AgentWorkStageAnalyse)
	require.NoError(t, err)
	require.NotNil(t, stored)
	require.Equal(t, model.AgentWorkFailureStatusResolved, stored.Status)
	require.Zero(t, stored.ParseFailures)
	require.Zero(t, stored.ToolFailures)
	require.Nil(t, stored.NextAttemptAt)
	require.True(t, stored.UpdatedAt.Equal(isolatedAt))
	var reviewCount int64
	require.NoError(t, database.WithContext(systemCtx).Model(&model.AgentQualityReview{}).Where("tenant_id = ?", 7).Count(&reviewCount).Error)
	require.Zero(t, reviewCount)
}

func TestAgentWorkFailure_RepositoryProfileReviewReleasesSameSessionSuccessor(t *testing.T) {
	database := testutil.NewTestDB(t, &model.CustomerProfileTask{}, &model.AgentWorkFailure{}, &model.AgentQualityReview{}, &model.ProfileTagReceipt{},
		&model.ProfileSubjectProgress{}, &model.ProfileBatch{}, &model.ProfileBatchMember{})
	ctx := tenant.WithTenantID(context.Background(), 7)
	tasks := NewCustomerProfileTaskRepositoryWithDB(database)
	failures := NewAgentWorkFailureRepositoryWithDB(database)
	t0 := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)
	for _, hubID := range []uint{901, 902} {
		require.NoError(t, tasks.Accept(ctx, hubID, "shared-session", t0))
	}
	receipt := model.ProfileTagReceipt{TenantID: 7, HubID: 901, Module: "profile", AccountID: 41, GroupCode: "qq",
		AgentID: 9, Mode: "enforce", Eligibility: "eligible", Partition: "fresh", EffectStatus: "pending", CreatedAt: t0}
	require.NoError(t, database.WithContext(ctx).Create(&receipt).Error)
	due, err := tasks.ClaimDue(ctx, t0, time.Minute, 10)
	require.NoError(t, err)
	require.Len(t, due, 1)
	require.Equal(t, uint(901), due[0].HubID)
	require.Equal(t, 1, due[0].Attempts)
	blocked, err := tasks.ClaimHub(ctx, 902, t0, time.Minute)
	require.NoError(t, err)
	require.Nil(t, blocked)
	isolateAt := t0.Add(150 * time.Second)
	event := AgentWorkFailureEvent{TenantID: 7, WorkType: model.AgentWorkTypeProfileTask, WorkID: "901", MemberID: "speaker",
		Stage: model.AgentWorkStageAnalyse, InputDigest: "digest", StructureVersion: "structure-v1",
		FailureClass: model.AgentFailureClassParse, ReasonCode: "parse_failures_exhausted", SettlementID: "settle-3",
		BlockBudget: 14 * time.Minute, Now: t0}
	review, err := tasks.IsolateTask(ctx, 7, 901, due[0].ClaimToken, "speaker", "parse_failures_exhausted",
		model.AgentWorkStageAnalyse, "{}", &event, "invalid_structure", isolateAt)
	require.NoError(t, err)
	require.NotNil(t, review)
	require.Equal(t, model.AgentQualityReviewSourceFailureIsolation, review.Source)
	stored, err := tasks.GetByHub(ctx, 901)
	require.NoError(t, err)
	require.NotNil(t, stored)
	require.Equal(t, model.CustomerProfileTaskReview, stored.Status)
	require.Empty(t, stored.ClaimToken)
	require.Nil(t, stored.LeaseUntil)
	require.Equal(t, 1, stored.Attempts)
	require.Equal(t, "parse_failures_exhausted", stored.FailureReason)
	require.True(t, stored.IsolatedAt.Equal(isolateAt))
	require.Greater(t, stored.Generation, due[0].Generation)
	var storedReceipt model.ProfileTagReceipt
	require.NoError(t, database.WithContext(ctx).Where("tenant_id = ? AND hub_id = ? AND module = ?", 7, 901, "profile").Take(&storedReceipt).Error)
	require.Equal(t, "invalid_structure", storedReceipt.ResultCode)
	require.Equal(t, "review", storedReceipt.EffectStatus)
	require.Nil(t, storedReceipt.FirstCompletedAt)
	require.ErrorIs(t, tasks.CheckClaim(ctx, &due[0], isolateAt), ErrCustomerProfileTaskClaimLost)
	require.ErrorIs(t, tasks.Complete(ctx, &due[0], isolateAt), ErrCustomerProfileTaskClaimLost)
	require.ErrorIs(t, tasks.ScheduleFailureRetryAt(ctx, &due[0], isolateAt, isolateAt.Add(time.Minute), "stale", nil, nil, ""), ErrCustomerProfileTaskClaimLost)
	byHub, err := tasks.ClaimHub(ctx, 901, isolateAt, time.Minute)
	require.NoError(t, err)
	require.Nil(t, byHub)
	successor, err := tasks.ClaimHub(ctx, 902, isolateAt, time.Minute)
	require.NoError(t, err)
	require.NotNil(t, successor)
	require.Equal(t, uint(902), successor.HubID)
	require.Equal(t, 1, successor.Attempts)
	storedOld, err := tasks.GetByHub(ctx, 901)
	require.NoError(t, err)
	require.Equal(t, 1, storedOld.Attempts)
	_, err = tasks.IsolateTask(ctx, 7, 901, "", "speaker", "parse_failures_exhausted", model.AgentWorkStageAnalyse, "{}", nil, "", isolateAt.Add(time.Second))
	require.NoError(t, err)
	var reviewCount int64
	require.NoError(t, database.WithContext(ctx).Model(&model.AgentQualityReview{}).Where("tenant_id = ?", 7).Count(&reviewCount).Error)
	require.EqualValues(t, 1, reviewCount)
	storedAfter, err := failures.Get(ctx, model.AgentWorkTypeProfileTask, "901", "speaker", model.AgentWorkStageAnalyse)
	require.NoError(t, err)
	require.NotNil(t, storedAfter)
	require.Equal(t, model.AgentWorkFailureStatusIsolated, storedAfter.Status)
	require.True(t, storedAfter.IsolatedAt.Equal(isolateAt))
	require.Equal(t, 1, storedAfter.ParseFailures)
}
