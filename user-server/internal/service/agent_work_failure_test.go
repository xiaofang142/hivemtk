package service

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"hivemtk-user/internal/aiagent/llm"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/repository"

	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

type agentWorkTestClock struct {
	mu sync.Mutex
	at time.Time
}

func newAgentWorkTestClock() *agentWorkTestClock {
	return &agentWorkTestClock{at: time.Now().UTC().Truncate(time.Second)}
}

func (c *agentWorkTestClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.at
}

func (c *agentWorkTestClock) Set(at time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.at = at
}

func (c *agentWorkTestClock) Advance(duration time.Duration) time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.at = c.at.Add(duration)
	return c.at
}

func newAgentWorkFailureServiceWithRepositories(failures repository.AgentWorkFailureRepository, reviews repository.AgentQualityReviewRepository, clock func() time.Time) *agentWorkFailureService {
	if clock == nil {
		clock = time.Now
	}
	return &agentWorkFailureService{failures: failures, reviews: reviews, clock: clock}
}

func newAgentWorkLeadFixture(t *testing.T) (*Service, *cycleCaptureJudge, *gorm.DB, context.Context, *agentWorkTestClock) {
	t.Helper()
	svc, judge, database, ctx := cycleServiceFixture(t, &model.AgentWorkFailure{}, &model.AgentQualityReview{},
		&model.Customer{}, &model.Clue{}, &model.LeadNotifyOutbox{}, &model.Opportunity{}, &model.OperationLog{})
	clock := newAgentWorkTestClock()
	svc.workFailures = newAgentWorkFailureServiceWithRepositories(
		repository.NewAgentWorkFailureRepositoryWithDB(database),
		repository.NewAgentQualityReviewRepositoryWithDB(database), clock.Now)
	return svc, judge, database, ctx, clock
}

func cloneAgentWorkLeadService(svc *Service, database *gorm.DB, clock *agentWorkTestClock) *Service {
	svc.workFailures = newAgentWorkFailureServiceWithRepositories(
		repository.NewAgentWorkFailureRepositoryWithDB(database),
		repository.NewAgentQualityReviewRepositoryWithDB(database), clock.Now)
	return svc
}

func agentWorkLeadCycle(t *testing.T, database *gorm.DB, ctx context.Context) model.LeadAnalysisCycle {
	t.Helper()
	var cycle model.LeadAnalysisCycle
	require.NoError(t, database.WithContext(ctx).Where("tenant_id = ?", 7).Order("created_at DESC, cycle_id DESC").First(&cycle).Error)
	return cycle
}

func TestAgentWorkFailure_LeadParseFailuresBackoffReviewAndSuccessor(t *testing.T) {
	svc, judge, database, ctx, clock := newAgentWorkLeadFixture(t)
	t0 := clock.Now()
	first := cycleServiceMessage(t, database, ctx, 1, true)
	require.NoError(t, svc.processCycle(ctx, first))
	second := cycleServiceMessage(t, database, ctx, 2, true)
	judge.err = fmt.Errorf("%w: invalid json body one", llm.ErrLLMOutputInvalid)
	require.Error(t, svc.processCycle(ctx, second))
	cycle := agentWorkLeadCycle(t, database, ctx)
	failures := repository.NewAgentWorkFailureRepositoryWithDB(database)
	row, err := failures.Get(ctx, model.AgentWorkTypeLeadAnalysisCycle, cycle.CycleID, "", model.AgentWorkStageAnalyse)
	require.NoError(t, err)
	require.NotNil(t, row)
	require.Equal(t, 1, row.ParseFailures)
	require.Equal(t, model.AgentFailureClassParse, row.FailureClass)
	require.True(t, row.FirstFailureAt.Equal(t0))
	require.True(t, row.BlockDeadline.Equal(t0.Add(14*time.Minute)))
	require.NotNil(t, row.NextAttemptAt)
	require.True(t, row.NextAttemptAt.Equal(t0.Add(30*time.Second)))
	require.Equal(t, "running", cycle.Status)
	require.True(t, cycle.DueAt.Equal(t0.Add(30*time.Second)))
	oldToken := cycle.LeaseToken
	secondInstance := cloneAgentWorkLeadService(svc, database, clock)
	clock.Set(t0.Add(30 * time.Second))
	judge.err = fmt.Errorf("%w: different output bytes two", llm.ErrLLMOutputInvalid)
	require.Error(t, secondInstance.processCycle(ctx, second))
	cycle = agentWorkLeadCycle(t, database, ctx)
	row, err = failures.Get(ctx, model.AgentWorkTypeLeadAnalysisCycle, cycle.CycleID, "", model.AgentWorkStageAnalyse)
	require.NoError(t, err)
	require.Equal(t, 2, row.ParseFailures)
	require.True(t, row.FirstFailureAt.Equal(t0))
	require.True(t, row.NextAttemptAt.Equal(t0.Add(150*time.Second)))
	require.Equal(t, "running", cycle.Status)
	clock.Set(t0.Add(150 * time.Second))
	judge.err = fmt.Errorf("%w: invalid json body three", llm.ErrLLMOutputInvalid)
	require.Error(t, svc.processCycle(ctx, second))
	cycle = agentWorkLeadCycle(t, database, ctx)
	row, err = failures.Get(ctx, model.AgentWorkTypeLeadAnalysisCycle, cycle.CycleID, "", model.AgentWorkStageAnalyse)
	require.NoError(t, err)
	require.Equal(t, model.AgentWorkFailureStatusIsolated, row.Status)
	require.Equal(t, 3, row.ParseFailures)
	require.True(t, row.IsolatedAt.Equal(t0.Add(150*time.Second)))
	require.Equal(t, "isolated", cycle.Status)
	require.Empty(t, cycle.LeaseToken)
	require.Greater(t, cycle.Generation, 3)
	reviews := repository.NewAgentQualityReviewRepositoryWithDB(database)
	review, err := reviews.GetByIdentity(ctx, model.AgentWorkTypeLeadAnalysisCycle, cycle.CycleID, "", model.AgentWorkStageAnalyse, "parse_failures_exhausted")
	require.NoError(t, err)
	require.NotNil(t, review)
	identity := repository.LeadAnalysisIdentity{CanonicalAccountID: 91, GroupCode: "qq", Namespace: AccountNamespacePlatform,
		AccountID: "41", IsGroup: true, ConversationID: "group", Module: "lead"}
	require.ErrorIs(t, svc.cycleRepo.CompleteAt(ctx, identity, cycle.CycleID, oldToken,
		&model.LeadMiningJudgement{EvidenceComplete: true}, "{}", clock.Now()), repository.ErrLeadAnalysisLeaseLost)
	judge.err = nil
	judge.result = &LeadJudgement{IntentScore: 10, Reason: "无采购需求"}
	third := cycleServiceMessage(t, database, ctx, 3, true)
	require.NoError(t, svc.processCycle(ctx, third))
	fourth := cycleServiceMessage(t, database, ctx, 4, true)
	require.NoError(t, svc.processCycle(ctx, fourth))
	var successor model.LeadAnalysisCycle
	require.NoError(t, database.WithContext(ctx).Where("tenant_id = ? AND cycle_id <> ? AND status = ?", 7, cycle.CycleID, "completed").First(&successor).Error)
	require.NotEqual(t, cycle.CycleID, successor.CycleID)
	require.Equal(t, model.JSONStrings{"3", "4"}, successor.MessageIDs)
}

func TestAgentWorkFailure_LeadToolBackoffJitterDistinctClassesAndPreservedFirstFailure(t *testing.T) {
	svc, judge, database, ctx, clock := newAgentWorkLeadFixture(t)
	t0 := clock.Now()
	first := cycleServiceMessage(t, database, ctx, 1, true)
	require.NoError(t, svc.processCycle(ctx, first))
	second := cycleServiceMessage(t, database, ctx, 2, true)
	failures := repository.NewAgentWorkFailureRepositoryWithDB(database)
	judge.err = context.DeadlineExceeded
	require.Error(t, svc.processCycle(ctx, second))
	cycle := agentWorkLeadCycle(t, database, ctx)
	row, err := failures.Get(ctx, model.AgentWorkTypeLeadAnalysisCycle, cycle.CycleID, "", model.AgentWorkStageAnalyse)
	require.NoError(t, err)
	require.Equal(t, model.AgentFailureClassTimeout, row.FailureClass)
	require.Equal(t, 1, row.ToolFailures)
	require.True(t, row.FirstFailureAt.Equal(t0))
	delay := row.NextAttemptAt.Sub(t0)
	require.GreaterOrEqual(t, delay, 30*time.Second)
	require.LessOrEqual(t, delay, 33*time.Second)
	clock.Set(*row.NextAttemptAt)
	judge.err = &llm.RateLimitError{StatusCode: 429}
	require.Error(t, svc.processCycle(ctx, second))
	cycle = agentWorkLeadCycle(t, database, ctx)
	row, err = failures.Get(ctx, model.AgentWorkTypeLeadAnalysisCycle, cycle.CycleID, "", model.AgentWorkStageAnalyse)
	require.NoError(t, err)
	require.Equal(t, model.AgentFailureClassRateLimited, row.FailureClass)
	require.Equal(t, 2, row.ToolFailures)
	require.True(t, row.FirstFailureAt.Equal(t0))
	delay = row.NextAttemptAt.Sub(clock.Now())
	require.GreaterOrEqual(t, delay, 120*time.Second)
	require.LessOrEqual(t, delay, 132*time.Second)
	clock.Set(*row.NextAttemptAt)
	judge.err = llm.ErrModelUnavailable
	require.Error(t, svc.processCycle(ctx, second))
	cycle = agentWorkLeadCycle(t, database, ctx)
	row, err = failures.Get(ctx, model.AgentWorkTypeLeadAnalysisCycle, cycle.CycleID, "", model.AgentWorkStageAnalyse)
	require.NoError(t, err)
	require.Equal(t, model.AgentFailureClassToolUnavailable, row.FailureClass)
	require.Equal(t, 3, row.ToolFailures)
	require.True(t, row.FirstFailureAt.Equal(t0))
	delay = row.NextAttemptAt.Sub(clock.Now())
	require.GreaterOrEqual(t, delay, 300*time.Second)
	require.LessOrEqual(t, delay, 330*time.Second)
}

func TestAgentWorkFailure_LeadToolRetryHintBeyondBudgetIsolatesImmediately(t *testing.T) {
	svc, judge, database, ctx, clock := newAgentWorkLeadFixture(t)
	t0 := clock.Now()
	first := cycleServiceMessage(t, database, ctx, 1, true)
	require.NoError(t, svc.processCycle(ctx, first))
	second := cycleServiceMessage(t, database, ctx, 2, true)
	judge.err = &llm.RateLimitError{StatusCode: 429, RetryAfter: 20 * time.Minute}
	require.Error(t, svc.processCycle(ctx, second))
	cycle := agentWorkLeadCycle(t, database, ctx)
	require.Equal(t, "isolated", cycle.Status)
	require.True(t, cycle.IsolatedAt.Equal(t0))
	failures := repository.NewAgentWorkFailureRepositoryWithDB(database)
	row, err := failures.Get(ctx, model.AgentWorkTypeLeadAnalysisCycle, cycle.CycleID, "", model.AgentWorkStageAnalyse)
	require.NoError(t, err)
	require.Equal(t, model.AgentWorkFailureStatusIsolated, row.Status)
	require.Equal(t, model.AgentFailureClassRateLimited, row.FailureClass)
	require.Equal(t, "block_budget_exceeded", row.ReasonCode)
	require.Nil(t, row.NextAttemptAt)
	reviews := repository.NewAgentQualityReviewRepositoryWithDB(database)
	review, err := reviews.GetByIdentity(ctx, model.AgentWorkTypeLeadAnalysisCycle, cycle.CycleID, "", model.AgentWorkStageAnalyse, "block_budget_exceeded")
	require.NoError(t, err)
	require.NotNil(t, review)
	judge.err = nil
	judge.result = &LeadJudgement{IntentScore: 10, Reason: "无采购需求"}
	third := cycleServiceMessage(t, database, ctx, 3, true)
	require.NoError(t, svc.processCycle(ctx, third))
	fourth := cycleServiceMessage(t, database, ctx, 4, true)
	require.NoError(t, svc.processCycle(ctx, fourth))
	var successor model.LeadAnalysisCycle
	require.NoError(t, database.WithContext(ctx).Where("tenant_id = ? AND cycle_id <> ? AND status = ?", 7, cycle.CycleID, "completed").First(&successor).Error)
}

func TestAgentWorkFailure_LeadIdentityConflictDirectReview(t *testing.T) {
	svc, judge, database, ctx, _ := newAgentWorkLeadFixture(t)
	first := cycleServiceMessage(t, database, ctx, 1, true)
	require.NoError(t, svc.processCycle(ctx, first))
	second := cycleServiceMessage(t, database, ctx, 2, true)
	judge.err = repository.ErrLeadAnalysisIdentity
	require.Error(t, svc.processCycle(ctx, second))
	cycle := agentWorkLeadCycle(t, database, ctx)
	require.Equal(t, "isolated", cycle.Status)
	failures := repository.NewAgentWorkFailureRepositoryWithDB(database)
	row, err := failures.Get(ctx, model.AgentWorkTypeLeadAnalysisCycle, cycle.CycleID, "", model.AgentWorkStageAnalyse)
	require.NoError(t, err)
	require.Equal(t, model.AgentWorkFailureStatusIsolated, row.Status)
	require.Equal(t, model.AgentFailureClassIdentityConflict, row.FailureClass)
	require.Zero(t, row.ParseFailures)
	require.Zero(t, row.ToolFailures)
	reviews := repository.NewAgentQualityReviewRepositoryWithDB(database)
	review, err := reviews.GetByIdentity(ctx, model.AgentWorkTypeLeadAnalysisCycle, cycle.CycleID, "", model.AgentWorkStageAnalyse, "identity_conflict")
	require.NoError(t, err)
	require.NotNil(t, review)
}

func TestAgentWorkFailure_LeadEffectFailureRecoversOnlyMissingStep(t *testing.T) {
	svc, judge, database, ctx, clock := newAgentWorkLeadFixture(t)
	svc.custRepo = repository.NewCustomerRepository()
	svc.clueRepo = repository.NewClueRepositoryWithDB(database)
	notifier := &cycleDurableNotifier{repo: repository.NewLeadNotifyRepository(database)}
	svc.notifier = notifier
	opportunities := &leadCycleOpportunityRepo{OpportunityRepository: repository.NewOpportunityRepositoryWithDB(database), err: errors.New("opportunity read interrupted")}
	converter := NewOpportunityConvertService(opportunities, convGate{convGateOn()},
		NewOwnerAssigner(fixedRoster{ids: []string{"owner-29"}}, opportunities), repository.NewOperationLogRepositoryWithDB(database))
	previous := GlobalOpportunityConverter()
	SetGlobalOpportunityConverter(converter)
	t.Cleanup(func() { SetGlobalOpportunityConverter(previous) })
	judge.result = &LeadJudgement{IsLead: true, IntentScore: 90, Confidence: 0.95, Summary: "采购设备", Reason: "明确采购需求", LeadRole: "demand"}
	first := cycleServiceMessage(t, database, ctx, 1, true)
	second := cycleServiceMessage(t, database, ctx, 2, true)
	require.NoError(t, svc.processCycle(ctx, first))
	require.ErrorContains(t, svc.processCycle(ctx, second), "opportunity read interrupted")
	cycle := agentWorkLeadCycle(t, database, ctx)
	require.Equal(t, "effects_pending", cycle.Status)
	failures := repository.NewAgentWorkFailureRepositoryWithDB(database)
	row, err := failures.Get(ctx, model.AgentWorkTypeLeadAnalysisCycle, cycle.CycleID, "", model.AgentWorkStageOpportunity)
	require.NoError(t, err)
	require.NotNil(t, row)
	require.Equal(t, model.AgentWorkFailureStatusActive, row.Status)
	require.Equal(t, model.AgentFailureClassEffectFailed, row.FailureClass)
	archiveRow, err := failures.Get(ctx, model.AgentWorkTypeLeadAnalysisCycle, cycle.CycleID, "", model.AgentWorkStageArchive)
	require.NoError(t, err)
	require.Nil(t, archiveRow)
	var count int64
	for _, row := range []any{&model.Customer{}, &model.Clue{}, &model.LeadNotifyOutbox{}, &model.LeadAnalysisEffect{}} {
		require.NoError(t, database.WithContext(ctx).Model(row).Count(&count).Error)
		require.EqualValues(t, 1, count)
	}
	require.NoError(t, database.WithContext(ctx).Model(&model.Opportunity{}).Count(&count).Error)
	require.Zero(t, count)
	opportunities.err = nil
	clock.Advance(30 * time.Second)
	restarted := cloneAgentWorkLeadService(svc, database, clock)
	require.NoError(t, restarted.processCycle(ctx, second))
	require.NoError(t, restarted.processCycle(ctx, second))
	for _, row := range []any{&model.Customer{}, &model.Clue{}, &model.LeadNotifyOutbox{}, &model.Opportunity{}, &model.OperationLog{}} {
		require.NoError(t, database.WithContext(ctx).Model(row).Count(&count).Error)
		require.EqualValues(t, 1, count)
	}
	require.Equal(t, 1, notifier.calls)
	require.Len(t, judge.contexts, 1)
	row, err = failures.Get(ctx, model.AgentWorkTypeLeadAnalysisCycle, cycle.CycleID, "", model.AgentWorkStageOpportunity)
	require.NoError(t, err)
	require.Equal(t, model.AgentWorkFailureStatusResolved, row.Status)
}

func TestAgentWorkFailure_LeadScannerIsolatesAtDeadlineAndBackfillsOverdue(t *testing.T) {
	for _, scenario := range []struct {
		name          string
		scanAfter     time.Duration
		overdueWorks  int
		overdueSecond int
	}{
		{name: "deadline", scanAfter: 840 * time.Second, overdueWorks: 0, overdueSecond: 0},
		{name: "downtime", scanAfter: 900 * time.Second, overdueWorks: 1, overdueSecond: 60},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			svc, judge, database, ctx, clock := newAgentWorkLeadFixture(t)
			t0 := clock.Now()
			first := cycleServiceMessage(t, database, ctx, 1, true)
			require.NoError(t, svc.processCycle(ctx, first))
			second := cycleServiceMessage(t, database, ctx, 2, true)
			judge.err = context.DeadlineExceeded
			require.Error(t, svc.processCycle(ctx, second))
			cycle := agentWorkLeadCycle(t, database, ctx)
			require.Equal(t, "running", cycle.Status)
			deadline := t0.Add(14 * time.Minute)
			clock.Set(t0.Add(scenario.scanAfter))
			result, err := svc.scanLeadWorkFailures(ctx, clock.Now(), 100)
			require.NoError(t, err)
			require.Equal(t, 1, result.Scanned)
			require.Equal(t, 1, result.Isolated)
			require.Equal(t, scenario.overdueWorks, result.Overdue)
			require.Zero(t, result.DatabaseErrors)
			stored := agentWorkLeadCycle(t, database, ctx)
			require.Equal(t, "isolated", stored.Status)
			require.Empty(t, stored.LeaseToken)
			require.True(t, stored.IsolatedAt.Equal(clock.Now()))
			failures := repository.NewAgentWorkFailureRepositoryWithDB(database)
			row, err := failures.Get(ctx, model.AgentWorkTypeLeadAnalysisCycle, cycle.CycleID, "", model.AgentWorkStageAnalyse)
			require.NoError(t, err)
			require.Equal(t, model.AgentWorkFailureStatusIsolated, row.Status)
			require.True(t, row.BlockDeadline.Equal(deadline))
			require.True(t, row.IsolatedAt.Equal(clock.Now()))
			require.Equal(t, scenario.overdueSecond, row.IsolatedOverdueSeconds)
			reviews := repository.NewAgentQualityReviewRepositoryWithDB(database)
			review, err := reviews.GetByIdentity(ctx, model.AgentWorkTypeLeadAnalysisCycle, cycle.CycleID, "", model.AgentWorkStageAnalyse, "block_budget_exceeded")
			require.NoError(t, err)
			require.NotNil(t, review)
			judge.err = nil
			judge.result = &LeadJudgement{IntentScore: 10, Reason: "无采购需求"}
			third := cycleServiceMessage(t, database, ctx, 3, true)
			require.NoError(t, svc.processCycle(ctx, third))
			fourth := cycleServiceMessage(t, database, ctx, 4, true)
			require.NoError(t, svc.processCycle(ctx, fourth))
			var successor model.LeadAnalysisCycle
			require.NoError(t, database.WithContext(ctx).Where("tenant_id = ? AND cycle_id <> ? AND status = ?", 7, cycle.CycleID, "completed").First(&successor).Error)
			require.True(t, clock.Now().Before(t0.Add(15*time.Minute)) || scenario.name == "downtime")
		})
	}
}

func TestAgentWorkFailure_ClassificationHelpers(t *testing.T) {
	rateErr := &llm.RateLimitError{StatusCode: 429, RetryAfter: 45 * time.Second}
	require.Equal(t, 45*time.Second, extractAgentWorkRetryAfter(rateErr))
	require.Equal(t, model.AgentFailureClassRateLimited, classifyAgentToolFailure(rateErr))
	require.Equal(t, model.AgentFailureClassTimeout, classifyAgentToolFailure(context.DeadlineExceeded))
	require.Equal(t, model.AgentFailureClassToolUnavailable, classifyAgentToolFailure(llm.ErrModelUnavailable))
	require.True(t, isAgentWorkLockContention(errors.New("canceling statement due to lock timeout")))
	require.False(t, isAgentWorkLockContention(errors.New("model unavailable")))
	require.True(t, isProfileParseFailure(ErrProfileTagStructure))
	require.True(t, isLeadAnalysisParseFailure(fmt.Errorf("%w: bad", llm.ErrLLMOutputInvalid)))
	require.Len(t, leadAnalysisCycleDigest(&model.LeadAnalysisCycle{SnapshotJSON: "{}", PolicyJSON: "{}"}), 64)
	require.GreaterOrEqual(t, agentWorkBoundedJitter("key", 30*time.Second), time.Duration(0))
	require.LessOrEqual(t, agentWorkBoundedJitter("key", 30*time.Second), 3*time.Second)
}
