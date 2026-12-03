package service

import (
	"context"
	"errors"
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/repository"

	"github.com/stretchr/testify/require"
)

type leadCycleOpportunityRepo struct {
	repository.OpportunityRepository
	err error
}

func (r *leadCycleOpportunityRepo) GetByClueID(ctx context.Context, id string) (*model.Opportunity, error) {
	if r.err != nil {
		return nil, r.err
	}
	return r.OpportunityRepository.GetByClueID(ctx, id)
}

type leadCycleOpportunityAudit struct {
	repository.OperationLogRepository
	fail bool
}

func (a *leadCycleOpportunityAudit) Create(ctx context.Context, row *model.OperationLog) error {
	if err := a.OperationLogRepository.Create(ctx, row); err != nil {
		return err
	}
	if a.fail {
		return errors.New("opportunity audit interrupted after write")
	}
	return nil
}

func TestLeadAnalysisProcess_OpportunityFailureRecoversWithoutRearchive(t *testing.T) {
	svc, judge, database, ctx := cycleServiceFixture(t, &model.Customer{}, &model.Clue{}, &model.LeadNotifyOutbox{}, &model.Opportunity{}, &model.OperationLog{})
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
	var cycle model.LeadAnalysisCycle
	require.NoError(t, database.WithContext(ctx).First(&cycle).Error)
	require.Equal(t, "effects_pending", cycle.Status)
	for _, row := range []any{&model.Customer{}, &model.Clue{}, &model.LeadNotifyOutbox{}, &model.LeadAnalysisEffect{}} {
		var count int64
		require.NoError(t, database.WithContext(ctx).Model(row).Count(&count).Error)
		require.EqualValues(t, 1, count, "%T must retain the committed archive", row)
	}
	var count int64
	require.NoError(t, database.WithContext(ctx).Model(&model.Opportunity{}).Count(&count).Error)
	require.Zero(t, count)
	opportunities.err = nil
	restarted := &Service{cycleRepo: repository.NewLeadAnalysisCycleRepositoryWithDB(database), judge: judge,
		hubRepo: svc.hubRepo, cfgRepo: svc.cfgRepo, ruleService: svc.ruleService, messageGate: svc.messageGate,
		hitsProvider: svc.hitsProvider, custRepo: svc.custRepo, clueRepo: svc.clueRepo, notifier: notifier,
		configResolver: svc.configResolver}
	require.NoError(t, restarted.processCycle(ctx, second))
	require.NoError(t, restarted.processCycle(ctx, second))
	for _, row := range []any{&model.Customer{}, &model.Clue{}, &model.LeadNotifyOutbox{}, &model.Opportunity{}, &model.OperationLog{}} {
		require.NoError(t, database.WithContext(ctx).Model(row).Count(&count).Error)
		require.EqualValues(t, 1, count, "%T must recover once", row)
	}
	require.NoError(t, database.WithContext(ctx).First(&cycle, "cycle_id = ?", cycle.CycleID).Error)
	require.Equal(t, "completed", cycle.Status)
	require.Len(t, judge.contexts, 1)
	require.Equal(t, 1, notifier.calls)
}

func TestLeadAnalysisProcess_OpportunityAuditFailureRollsBackAndRecovers(t *testing.T) {
	svc, judge, database, ctx := cycleServiceFixture(t, &model.Customer{}, &model.Clue{}, &model.LeadNotifyOutbox{}, &model.Opportunity{}, &model.OperationLog{})
	svc.custRepo = repository.NewCustomerRepository()
	svc.clueRepo = repository.NewClueRepositoryWithDB(database)
	notifier := &cycleDurableNotifier{repo: repository.NewLeadNotifyRepository(database)}
	svc.notifier = notifier
	opportunities := repository.NewOpportunityRepositoryWithDB(database)
	audit := &leadCycleOpportunityAudit{OperationLogRepository: repository.NewOperationLogRepositoryWithDB(database), fail: true}
	converter := NewOpportunityConvertService(opportunities, convGate{convGateOn()},
		NewOwnerAssigner(fixedRoster{ids: []string{"owner-29"}}, opportunities), audit)
	previous := GlobalOpportunityConverter()
	SetGlobalOpportunityConverter(converter)
	t.Cleanup(func() { SetGlobalOpportunityConverter(previous) })
	judge.result = &LeadJudgement{IsLead: true, IntentScore: 90, Confidence: 0.95, Summary: "采购设备", Reason: "明确采购需求", LeadRole: "demand"}
	first := cycleServiceMessage(t, database, ctx, 1, true)
	second := cycleServiceMessage(t, database, ctx, 2, true)
	require.NoError(t, svc.processCycle(ctx, first))
	require.ErrorContains(t, svc.processCycle(ctx, second), "opportunity audit interrupted after write")
	var cycle model.LeadAnalysisCycle
	require.NoError(t, database.WithContext(ctx).First(&cycle).Error)
	require.Equal(t, "effects_pending", cycle.Status)
	var count int64
	for _, row := range []any{&model.Customer{}, &model.Clue{}, &model.LeadNotifyOutbox{}, &model.LeadAnalysisEffect{}} {
		require.NoError(t, database.WithContext(ctx).Model(row).Count(&count).Error)
		require.EqualValues(t, 1, count, "%T must retain only the committed archive", row)
	}
	for _, row := range []any{&model.Opportunity{}, &model.OperationLog{}} {
		require.NoError(t, database.WithContext(ctx).Model(row).Count(&count).Error)
		require.Zero(t, count, "%T must roll back with the failed checkpoint", row)
	}
	audit.fail = false
	restarted := &Service{cycleRepo: repository.NewLeadAnalysisCycleRepositoryWithDB(database), judge: judge,
		hubRepo: svc.hubRepo, cfgRepo: svc.cfgRepo, ruleService: svc.ruleService, messageGate: svc.messageGate,
		hitsProvider: svc.hitsProvider, custRepo: svc.custRepo, clueRepo: svc.clueRepo, notifier: notifier,
		configResolver: svc.configResolver}
	require.NoError(t, restarted.processCycle(ctx, second))
	require.NoError(t, restarted.processCycle(ctx, second))
	for _, row := range []any{&model.Customer{}, &model.Clue{}, &model.LeadNotifyOutbox{}, &model.Opportunity{}, &model.OperationLog{}} {
		require.NoError(t, database.WithContext(ctx).Model(row).Count(&count).Error)
		require.EqualValues(t, 1, count, "%T must recover once", row)
	}
	require.NoError(t, database.WithContext(ctx).First(&cycle, "cycle_id = ?", cycle.CycleID).Error)
	require.Equal(t, "completed", cycle.Status)
	require.NoError(t, database.WithContext(ctx).Model(&model.LeadAnalysisEffect{}).Where("cycle_id = ?", cycle.CycleID).Count(&count).Error)
	require.EqualValues(t, 2, count)
	require.Len(t, judge.contexts, 1)
	require.Equal(t, 1, notifier.calls)
}
