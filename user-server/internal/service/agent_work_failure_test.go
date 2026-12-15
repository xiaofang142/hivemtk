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
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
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
	cloned := *svc
	cloned.workFailures = newAgentWorkFailureServiceWithRepositories(
		repository.NewAgentWorkFailureRepositoryWithDB(database),
		repository.NewAgentQualityReviewRepositoryWithDB(database), clock.Now)
	return &cloned
}

func agentWorkLeadCycle(t *testing.T, database *gorm.DB, ctx context.Context) model.LeadAnalysisCycle {
	t.Helper()
	var cycle model.LeadAnalysisCycle
	require.NoError(t, database.WithContext(ctx).Where("tenant_id = ?", 7).Order("created_at DESC, cycle_id DESC").First(&cycle).Error)
	return cycle
}

type agentWorkProfileJudge struct {
	mu     sync.Mutex
	calls  int
	err    error
	result *customerProfileJudgement
}

func (j *agentWorkProfileJudge) Judge(_ context.Context, _ customerProfileJudgeRequest) (*customerProfileJudgement, error) {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.calls++
	if j.err != nil {
		return nil, j.err
	}
	if j.result != nil {
		return j.result, nil
	}
	return &customerProfileJudgement{ValidEmptyTags: true}, nil
}

func (j *agentWorkProfileJudge) Calls() int {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.calls
}

func (j *agentWorkProfileJudge) SetError(err error) {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.err = err
}

type agentWorkProfileFixture struct {
	database *gorm.DB
	ctx      context.Context
	service  *CustomerProfileService
	account  *model.ChannelAccount
	judge    *agentWorkProfileJudge
	clock    *agentWorkTestClock
}

func newAgentWorkProfileFixture(t *testing.T, initialDecision bool) *agentWorkProfileFixture {
	t.Helper()
	database := testutilNewAgentWorkProfileDB(t)
	ctx := tenant.OnlyTenant(t.Context(), 7)
	agents := repository.NewAIAgentRepositoryWithDB(database)
	agent := &model.AIAgent{TenantID: 7, AgentCode: "agent-work-failure-profile", AgentType: string(model.AgentTypeCustomerProfile), Status: 1}
	require.NoError(t, agents.Create(ctx, agent))
	account := &model.ChannelAccount{ID: 41, TenantID: 7, Status: 1, CustomerProfileAgentID: &agent.ID,
		PrivateProfileEnabled: true, PrivateProfileMessageThreshold: 1,
		GroupProfileEnabled: true, GroupProfileMessageThreshold: 1}
	judge := &agentWorkProfileJudge{}
	clock := newAgentWorkTestClock()
	hubs := repository.NewMessageHubRepositoryWithDB(database)
	service := &CustomerProfileService{
		gate: &AccountMessageGate{resolve: func(context.Context, AccountMessageScope) (*model.ChannelAccount, error) {
			return account, nil
		}},
		hubRepo:        hubs,
		runRepo:        repository.NewCustomerProfileRunRepositoryWithDB(database),
		custRepo:       repository.NewCustomerRepository(),
		agentRepo:      agents,
		ruleRepo:       repository.NewCustomerProfileRuleRepositoryWithDB(database),
		assignmentRepo: repository.NewCustomerTagAssignmentRepositoryWithDB(database),
		history:        NewMessageHistoryReader(hubs, repository.NewSessionMessageRepositoryWithDB(database)),
		judge:          judge,
		taskRepo:       repository.NewCustomerProfileTaskRepositoryWithDB(database),
		workFailures: newAgentWorkFailureServiceWithRepositories(
			repository.NewAgentWorkFailureRepositoryWithDB(database),
			repository.NewAgentQualityReviewRepositoryWithDB(database), clock.Now),
	}
	return &agentWorkProfileFixture{database: database, ctx: ctx, service: service, account: account, judge: judge, clock: clock}
}

func (f *agentWorkProfileFixture) createHub(t *testing.T, sender, conversation string) *model.MessageHub {
	t.Helper()
	at := f.clock.Now()
	hub := &model.MessageHub{
		TenantID: 7, Platform: "qq", AccountID: "41", MsgID: fmt.Sprintf("agent-work-%s-%d", sender, at.UnixNano()),
		SenderID: sender, SenderName: sender, ConversationID: conversation, Direction: "inbound",
		Status: "received", MsgType: model.MsgTypeText, Content: "请问价格是多少？", SentAt: at, OccurredAt: &at,
		Visibility: model.VisibilityPrivate, Extra: model.JSONMap{"account_namespace": AccountNamespaceChannel},
	}
	require.NoError(t, f.database.WithContext(f.ctx).Create(hub).Error)
	return hub
}

func (f *agentWorkProfileFixture) acceptTask(t *testing.T, hub *model.MessageHub) {
	t.Helper()
	require.NoError(t, f.service.taskRepo.Accept(f.ctx, hub.ID, customerProfileSessionKey(hub), f.clock.Now()))
}

func (f *agentWorkProfileFixture) claimHub(t *testing.T, hub *model.MessageHub) *model.CustomerProfileTask {
	t.Helper()
	task, err := f.service.taskRepo.ClaimHub(f.ctx, hub.ID, f.clock.Now(), 10*time.Minute)
	require.NoError(t, err)
	return task
}

func (f *agentWorkProfileFixture) taskFailure(t *testing.T, hubID uint) *model.AgentWorkFailure {
	t.Helper()
	row, err := f.service.workFailures.failures.Get(f.ctx, model.AgentWorkTypeProfileTask, fmt.Sprint(hubID), "speaker-1", model.AgentWorkStageAnalyse)
	require.NoError(t, err)
	if row == nil {
		row, err = f.service.workFailures.failures.Get(f.ctx, model.AgentWorkTypeProfileTask, fmt.Sprint(hubID), "speaker-2", model.AgentWorkStageAnalyse)
		require.NoError(t, err)
	}
	return row
}

func testutilNewAgentWorkProfileDB(t *testing.T) *gorm.DB {
	t.Helper()
	return testutil.NewTestDB(t, &model.MessageHub{}, &model.AIAgent{}, &model.CustomerProfileRule{},
		&model.Customer{}, &model.CustomerProfileRun{}, &model.CustomerTagAssignment{},
		&model.CustomerProfileTask{}, &model.AgentWorkFailure{}, &model.AgentQualityReview{}, &model.ProfileTagReceipt{},
		&model.ProfileSubjectProgress{}, &model.ProfileBatch{}, &model.ProfileBatchMember{})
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
	identity := repository.LeadAnalysisIdentity{CanonicalAccountID: 91, Platform: "qq", Namespace: AccountNamespacePlatform,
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

func TestAgentWorkFailure_ProfileParseFailuresBackoffReviewAndSuccessor(t *testing.T) {
	fixture := newAgentWorkProfileFixture(t, false)
	t0 := fixture.clock.Now()
	firstHub := fixture.createHub(t, "speaker-1", "shared-chat")
	secondHub := fixture.createHub(t, "speaker-2", "shared-chat")
	fixture.acceptTask(t, firstHub)
	fixture.acceptTask(t, secondHub)
	fixture.judge.SetError(errCustomerProfileInvalidTags)
	task := fixture.claimHub(t, firstHub)
	require.NotNil(t, task)
	require.Equal(t, 1, task.Attempts)
	require.Nil(t, fixture.claimHub(t, secondHub))
	fixture.service.processCustomerProfileTask(fixture.ctx, task)
	stored, err := fixture.service.taskRepo.GetByHub(fixture.ctx, firstHub.ID)
	require.NoError(t, err)
	require.Equal(t, model.CustomerProfileTaskRetry, stored.Status)
	require.True(t, stored.NextAttemptAt.Equal(t0.Add(30*time.Second)))
	require.True(t, stored.FirstFailureAt.Equal(t0))
	row := fixture.taskFailure(t, firstHub.ID)
	require.Equal(t, 1, row.ParseFailures)
	require.True(t, row.FirstFailureAt.Equal(t0))
	require.True(t, row.NextAttemptAt.Equal(t0.Add(30*time.Second)))
	require.Nil(t, fixture.claimHub(t, secondHub))
	fixture.clock.Set(t0.Add(30 * time.Second))
	task = fixture.claimHub(t, firstHub)
	require.NotNil(t, task)
	require.Equal(t, 2, task.Attempts)
	fixture.service.processCustomerProfileTask(fixture.ctx, task)
	stored, err = fixture.service.taskRepo.GetByHub(fixture.ctx, firstHub.ID)
	require.NoError(t, err)
	require.Equal(t, model.CustomerProfileTaskRetry, stored.Status)
	require.True(t, stored.NextAttemptAt.Equal(t0.Add(150*time.Second)))
	row = fixture.taskFailure(t, firstHub.ID)
	require.Equal(t, 2, row.ParseFailures)
	require.True(t, row.FirstFailureAt.Equal(t0))
	require.Nil(t, fixture.claimHub(t, secondHub))
	fixture.clock.Set(t0.Add(150 * time.Second))
	task = fixture.claimHub(t, firstHub)
	require.NotNil(t, task)
	require.Equal(t, 3, task.Attempts)
	oldToken := task.ClaimToken
	fixture.service.processCustomerProfileTask(fixture.ctx, task)
	stored, err = fixture.service.taskRepo.GetByHub(fixture.ctx, firstHub.ID)
	require.NoError(t, err)
	require.Equal(t, model.CustomerProfileTaskReview, stored.Status)
	require.Equal(t, 3, stored.Attempts)
	require.Empty(t, stored.ClaimToken)
	require.Nil(t, stored.LeaseUntil)
	require.Equal(t, "parse_failures_exhausted", stored.FailureReason)
	row = fixture.taskFailure(t, firstHub.ID)
	require.Equal(t, model.AgentWorkFailureStatusIsolated, row.Status)
	require.Equal(t, 3, row.ParseFailures)
	require.True(t, row.IsolatedAt.Equal(t0.Add(150*time.Second)))
	reviews := repository.NewAgentQualityReviewRepositoryWithDB(fixture.database)
	review, err := reviews.GetByIdentity(fixture.ctx, model.AgentWorkTypeProfileTask, fmt.Sprint(firstHub.ID), "speaker-1", model.AgentWorkStageAnalyse, "parse_failures_exhausted")
	require.NoError(t, err)
	require.NotNil(t, review)
	require.ErrorIs(t, fixture.service.taskRepo.Complete(fixture.ctx, &model.CustomerProfileTask{ID: task.ID, TenantID: 7, ClaimToken: oldToken, Status: model.CustomerProfileTaskProcessing}, fixture.clock.Now()), repository.ErrCustomerProfileTaskClaimLost)
	successor := fixture.claimHub(t, secondHub)
	require.NotNil(t, successor)
	require.Equal(t, 1, successor.Attempts)
	storedOld, err := fixture.service.taskRepo.GetByHub(fixture.ctx, firstHub.ID)
	require.NoError(t, err)
	require.Equal(t, 3, storedOld.Attempts)
	require.Nil(t, fixture.claimHub(t, firstHub))
}

func TestAgentWorkFailure_ProfileLockContentionDoesNotCountAsParseFailure(t *testing.T) {
	fixture := newAgentWorkProfileFixture(t, false)
	t0 := fixture.clock.Now()
	hub := fixture.createHub(t, "speaker-1", "locked-chat")
	fixture.acceptTask(t, hub)
	unlock, ok := fixture.service.conversationLock(fmt.Sprintf("%d:%s", fixture.account.ID, "locked-chat"))
	require.True(t, ok)
	task := fixture.claimHub(t, hub)
	require.NotNil(t, task)
	fixture.service.processCustomerProfileTask(fixture.ctx, task)
	stored, err := fixture.service.taskRepo.GetByHub(fixture.ctx, hub.ID)
	require.NoError(t, err)
	require.Equal(t, model.CustomerProfileTaskRetry, stored.Status)
	require.True(t, stored.NextAttemptAt.Equal(t0.Add(customerProfileLockRetryDelay)))
	require.Equal(t, 1, stored.Attempts)
	rows, err := fixture.service.workFailures.failures.ListByWork(fixture.ctx, model.AgentWorkTypeProfileTask, fmt.Sprint(hub.ID))
	require.NoError(t, err)
	require.Empty(t, rows)
	fixture.clock.Set(t0.Add(customerProfileLockRetryDelay))
	task = fixture.claimHub(t, hub)
	require.NotNil(t, task)
	require.Equal(t, 2, task.Attempts)
	fixture.service.processCustomerProfileTask(fixture.ctx, task)
	rows, err = fixture.service.workFailures.failures.ListByWork(fixture.ctx, model.AgentWorkTypeProfileTask, fmt.Sprint(hub.ID))
	require.NoError(t, err)
	require.Empty(t, rows)
	fixture.clock.Set(t0.Add(2 * customerProfileLockRetryDelay))
	task = fixture.claimHub(t, hub)
	require.NotNil(t, task)
	require.Equal(t, 3, task.Attempts)
	unlock()
	fixture.judge.SetError(errCustomerProfileInvalidTags)
	fixture.service.processCustomerProfileTask(fixture.ctx, task)
	row := fixture.taskFailure(t, hub.ID)
	require.NotNil(t, row)
	require.Equal(t, 1, row.ParseFailures)
	require.Zero(t, row.ToolFailures)
	require.True(t, row.FirstFailureAt.Equal(fixture.clock.Now()))
	require.True(t, row.NextAttemptAt.Equal(fixture.clock.Now().Add(30*time.Second)))
}

func TestAgentWorkFailure_ProfileToolHintAndScannerIsolateReleaseSameSession(t *testing.T) {
	t.Run("hint", func(t *testing.T) {
		fixture := newAgentWorkProfileFixture(t, false)
		t0 := fixture.clock.Now()
		firstHub := fixture.createHub(t, "speaker-1", "hint-chat")
		secondHub := fixture.createHub(t, "speaker-2", "hint-chat")
		fixture.acceptTask(t, firstHub)
		fixture.acceptTask(t, secondHub)
		fixture.judge.SetError(&llm.RateLimitError{StatusCode: 429, RetryAfter: 20 * time.Minute})
		task := fixture.claimHub(t, firstHub)
		require.NotNil(t, task)
		fixture.service.processCustomerProfileTask(fixture.ctx, task)
		stored, err := fixture.service.taskRepo.GetByHub(fixture.ctx, firstHub.ID)
		require.NoError(t, err)
		require.Equal(t, model.CustomerProfileTaskReview, stored.Status)
		require.True(t, stored.IsolatedAt.Equal(t0))
		row := fixture.taskFailure(t, firstHub.ID)
		require.NotNil(t, row)
		require.Equal(t, model.AgentWorkFailureStatusIsolated, row.Status)
		require.Equal(t, model.AgentFailureClassRateLimited, row.FailureClass)
		require.Equal(t, "block_budget_exceeded", row.ReasonCode)
		successor := fixture.claimHub(t, secondHub)
		require.NotNil(t, successor)
	})
	t.Run("scanner", func(t *testing.T) {
		fixture := newAgentWorkProfileFixture(t, false)
		t0 := fixture.clock.Now()
		firstHub := fixture.createHub(t, "speaker-1", "scan-chat")
		secondHub := fixture.createHub(t, "speaker-2", "scan-chat")
		fixture.acceptTask(t, firstHub)
		fixture.acceptTask(t, secondHub)
		fixture.judge.SetError(context.DeadlineExceeded)
		task := fixture.claimHub(t, firstHub)
		require.NotNil(t, task)
		fixture.service.processCustomerProfileTask(fixture.ctx, task)
		stored, err := fixture.service.taskRepo.GetByHub(fixture.ctx, firstHub.ID)
		require.NoError(t, err)
		require.Equal(t, model.CustomerProfileTaskRetry, stored.Status)
		fixture.clock.Set(t0.Add(14 * time.Minute))
		result, err := fixture.service.scanProfileWorkFailures(fixture.ctx, fixture.clock.Now(), 100)
		require.NoError(t, err)
		require.Equal(t, 1, result.Scanned)
		require.Equal(t, 1, result.Isolated)
		stored, err = fixture.service.taskRepo.GetByHub(fixture.ctx, firstHub.ID)
		require.NoError(t, err)
		require.Equal(t, model.CustomerProfileTaskReview, stored.Status)
		require.Empty(t, stored.ClaimToken)
		require.Nil(t, stored.LeaseUntil)
		successor := fixture.claimHub(t, secondHub)
		require.NotNil(t, successor)
	})
}

func TestAgentWorkFailure_ProfileLateResultCannotWriteAfterIsolation(t *testing.T) {
	fixture := newAgentWorkProfileFixture(t, false)
	t0 := fixture.clock.Now()
	firstHub := fixture.createHub(t, "speaker-1", "late-chat")
	secondHub := fixture.createHub(t, "speaker-2", "late-chat")
	fixture.acceptTask(t, firstHub)
	fixture.acceptTask(t, secondHub)
	task := fixture.claimHub(t, firstHub)
	require.NotNil(t, task)
	stale := *task
	review, err := fixture.service.taskRepo.IsolateTask(fixture.ctx, 7, firstHub.ID, task.ClaimToken, "speaker-1",
		"block_budget_exceeded", model.AgentWorkStageAnalyse, "{}", nil, "", t0)
	require.NoError(t, err)
	require.NotNil(t, review)
	stored, err := fixture.service.taskRepo.GetByHub(fixture.ctx, firstHub.ID)
	require.NoError(t, err)
	require.Equal(t, model.CustomerProfileTaskReview, stored.Status)
	fixture.service.processCustomerProfileTask(fixture.ctx, &stale)
	var customerCount, tagCount, runCount int64
	require.NoError(t, fixture.database.WithContext(fixture.ctx).Model(&model.Customer{}).Count(&customerCount).Error)
	require.NoError(t, fixture.database.WithContext(fixture.ctx).Model(&model.CustomerTagAssignment{}).Count(&tagCount).Error)
	require.NoError(t, fixture.database.WithContext(fixture.ctx).Model(&model.CustomerProfileRun{}).Count(&runCount).Error)
	require.Zero(t, customerCount)
	require.Zero(t, tagCount)
	require.Zero(t, runCount)
	require.Zero(t, fixture.judge.Calls())
	require.ErrorIs(t, fixture.service.taskRepo.Complete(fixture.ctx, &stale, fixture.clock.Now()), repository.ErrCustomerProfileTaskClaimLost)
	require.ErrorIs(t, fixture.service.taskRepo.ScheduleFailureRetryAt(fixture.ctx, &stale, fixture.clock.Now(),
		fixture.clock.Now().Add(time.Minute), "late", nil, nil, ""), repository.ErrCustomerProfileTaskClaimLost)
	require.NoError(t, fixture.database.WithContext(fixture.ctx).Create(&model.CustomerProfileRun{
		ChannelAccountID: fixture.account.ID, ConversationID: "late-chat", Status: "failed", LastRunAt: &t0,
	}).Error)
	successor := fixture.claimHub(t, secondHub)
	require.NotNil(t, successor)
	fixture.service.processCustomerProfileTask(fixture.ctx, successor)
	storedSuccessor, err := fixture.service.taskRepo.GetByHub(fixture.ctx, secondHub.ID)
	require.NoError(t, err)
	require.Equal(t, model.CustomerProfileTaskCompleted, storedSuccessor.Status)
	require.Equal(t, 1, fixture.judge.Calls())
	var reviews int64
	require.NoError(t, fixture.database.WithContext(fixture.ctx).Model(&model.AgentQualityReview{}).Where("tenant_id = ?", 7).Count(&reviews).Error)
	require.EqualValues(t, 1, reviews)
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
