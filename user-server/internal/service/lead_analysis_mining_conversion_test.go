package service

import (
	"context"
	"errors"
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/repository"

	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

type miningClueCreateFails struct {
	repository.ClueRepository
}

func (f miningClueCreateFails) Create(ctx context.Context, clue *model.Clue) error {
	clue.ID = "clue-create-failed"
	return errors.New("boom: 线索写入失败")
}

func miningConversionFixture(t *testing.T, owner string) (*Service, *cycleCaptureJudge, *gorm.DB, context.Context) {
	t.Helper()
	svc, judge, database, ctx := cycleServiceFixture(t, &model.Customer{}, &model.Clue{}, &model.LeadNotifyOutbox{}, &model.Opportunity{}, &model.OperationLog{})
	svc.custRepo = repository.NewCustomerRepository()
	svc.clueRepo = repository.NewClueRepositoryWithDB(database)
	svc.notifier = &cycleDurableNotifier{repo: repository.NewLeadNotifyRepository(database)}
	opportunities := repository.NewOpportunityRepositoryWithDB(database)
	converter := NewOpportunityConvertService(opportunities, convGate{convGateOn()},
		NewOwnerAssigner(fixedRoster{ids: []string{owner}}, opportunities), repository.NewOperationLogRepositoryWithDB(database))
	previous := GlobalOpportunityConverter()
	SetGlobalOpportunityConverter(converter)
	t.Cleanup(func() { SetGlobalOpportunityConverter(previous) })
	judge.result = &LeadJudgement{IsLead: true, IntentScore: 88, Confidence: 0.91,
		Summary: "有明确采购意向", Reason: "完整周期内明确提出采购设备", LeadRole: "demand"}
	return svc, judge, database, ctx
}

func miningConversionMessages(t *testing.T, svc *Service, database *gorm.DB, ctx context.Context) *model.MessageHub {
	t.Helper()
	first := cycleServiceMessage(t, database, ctx, 1, true)
	second := cycleServiceMessage(t, database, ctx, 2, true)
	require.NoError(t, svc.processCycle(ctx, first))
	return second
}

func TestMiningConvertsNewlyCreatedClue(t *testing.T) {
	svc, _, database, ctx := miningConversionFixture(t, "alpha")
	second := miningConversionMessages(t, svc, database, ctx)
	require.NoError(t, svc.processCycle(ctx, second))
	var clue model.Clue
	require.NoError(t, database.WithContext(ctx).First(&clue).Error)
	var judgement model.LeadMiningJudgement
	require.NoError(t, database.WithContext(ctx).Where("tenant_id = ? AND matched = ?", 7, true).Order("id DESC").First(&judgement).Error)
	require.Equal(t, clue.ID, judgement.ClueID)
	var rows []model.Opportunity
	require.NoError(t, database.WithContext(ctx).Where("clue_id = ?", clue.ID).Find(&rows).Error)
	require.Len(t, rows, 1)
	require.Equal(t, "alpha", rows[0].OwnerUserID)
	var customer model.Customer
	require.NoError(t, database.WithContext(ctx).First(&customer).Error)
	require.Equal(t, customer.UnifiedID, rows[0].OneID)
	require.Equal(t, customer.ID, clue.CustomerID)
	require.NotEmpty(t, clue.ID)
}

func TestMiningConvertsExistingClue(t *testing.T) {
	svc, judge, database, ctx := miningConversionFixture(t, "beta")
	second := miningConversionMessages(t, svc, database, ctx)
	identity := repository.LeadAnalysisIdentity{CanonicalAccountID: 91}
	account := leadCycleArchiveAccount(identity, second, judge.result)
	customer, err := svc.resolveLeadCycleCustomer(ctx, identity, second)
	require.NoError(t, err)
	old := &model.Clue{TenantID: 7, Type: ClueTypeLeadMining, Account: account, Name: "老线索", IntentScore: 10, Status: "candidate",
		SourceID: "lead_mining", SourceChannel: second.GroupCode, SourceAccountID: second.AccountID,
		IsGroup: second.IsGroup, GroupID: second.GroupID, CustomerID: customer.ID, OneID: customer.UnifiedID}
	require.NoError(t, svc.clueRepo.Create(ctx, old))
	require.NoError(t, svc.processCycle(ctx, second))
	var rows []model.Opportunity
	require.NoError(t, database.WithContext(ctx).Find(&rows).Error)
	require.Len(t, rows, 1)
	require.Equal(t, old.ID, rows[0].ClueID)
	require.Equal(t, "beta", rows[0].OwnerUserID)
	require.Equal(t, customer.UnifiedID, rows[0].OneID)
	var count int64
	require.NoError(t, database.WithContext(ctx).Model(&model.Clue{}).Count(&count).Error)
	require.EqualValues(t, 1, count)
}

func TestMiningRearchiveRefreshesClueAndOpportunityIdentity(t *testing.T) {
	service, judge, database, ctx := miningConversionFixture(t, "alpha")
	message := miningConversionMessages(t, service, database, ctx)
	identity := repository.LeadAnalysisIdentity{CanonicalAccountID: 91}
	prior := &model.Clue{
		TenantID: 7, Type: ClueTypeLeadMining, Account: leadCycleArchiveAccount(identity, message, judge.result),
		Status: "candidate", SourceID: "lead_mining", SourceChannel: message.GroupCode, SourceAccountID: message.AccountID,
		CustomerID: "retired-customer", OneID: "retired-identity",
	}
	require.NoError(t, service.clueRepo.Create(ctx, prior))
	require.NoError(t, service.processCycle(ctx, message))

	var customer model.Customer
	var archived model.Clue
	var opportunity model.Opportunity
	require.NoError(t, database.WithContext(ctx).First(&customer).Error)
	require.NoError(t, database.WithContext(ctx).First(&archived, "id = ?", prior.ID).Error)
	require.NoError(t, database.WithContext(ctx).First(&opportunity, "clue_id = ?", prior.ID).Error)
	require.NotEmpty(t, customer.UnifiedID)
	require.Equal(t, customer.ID, archived.CustomerID)
	require.Equal(t, customer.ID, opportunity.CustomerID)
	require.Equal(t, []string{customer.UnifiedID, customer.UnifiedID}, []string{archived.OneID, opportunity.OneID})
}

func TestMiningRepeatedLeadConvertsOnce(t *testing.T) {
	svc, judge, database, ctx := miningConversionFixture(t, "alpha")
	second := miningConversionMessages(t, svc, database, ctx)
	require.NoError(t, svc.processCycle(ctx, second))
	require.NoError(t, svc.processCycle(ctx, second))
	require.NoError(t, svc.processCycle(ctx, second))
	for _, row := range []any{&model.Clue{}, &model.Opportunity{}, &model.OperationLog{}, &model.LeadNotifyOutbox{}} {
		var count int64
		require.NoError(t, database.WithContext(ctx).Model(row).Count(&count).Error)
		require.EqualValues(t, 1, count, "%T must be applied once", row)
	}
	require.Len(t, judge.contexts, 1)
}

func TestMiningUnaffectedWhenConverterAbsent(t *testing.T) {
	svc, _, database, ctx := miningConversionFixture(t, "alpha")
	SetGlobalOpportunityConverter(nil)
	second := miningConversionMessages(t, svc, database, ctx)
	require.NoError(t, svc.processCycle(ctx, second))
	var cycle model.LeadAnalysisCycle
	require.NoError(t, database.WithContext(ctx).First(&cycle).Error)
	require.Equal(t, "completed", cycle.Status)
	var count int64
	require.NoError(t, database.WithContext(ctx).Model(&model.Clue{}).Count(&count).Error)
	require.EqualValues(t, 1, count)
	require.NoError(t, database.WithContext(ctx).Model(&model.Opportunity{}).Count(&count).Error)
	require.Zero(t, count)
}

func TestMiningSkipsConvertWhenClueWriteFails(t *testing.T) {
	svc, judge, database, ctx := miningConversionFixture(t, "alpha")
	clues := svc.clueRepo
	svc.clueRepo = miningClueCreateFails{ClueRepository: clues}
	second := miningConversionMessages(t, svc, database, ctx)
	require.ErrorContains(t, svc.processCycle(ctx, second), "线索写入失败")
	for _, row := range []any{&model.Customer{}, &model.Clue{}, &model.Opportunity{}, &model.OperationLog{}, &model.LeadNotifyOutbox{}, &model.LeadAnalysisEffect{}} {
		var count int64
		require.NoError(t, database.WithContext(ctx).Model(row).Count(&count).Error)
		require.Zero(t, count, "%T must not survive the failed archive", row)
	}
	var cycle model.LeadAnalysisCycle
	require.NoError(t, database.WithContext(ctx).First(&cycle).Error)
	require.Equal(t, "effects_pending", cycle.Status)
	svc.clueRepo = clues
	require.NoError(t, svc.processCycle(ctx, second))
	require.NoError(t, svc.processCycle(ctx, second))
	var count int64
	require.NoError(t, database.WithContext(ctx).Model(&model.Opportunity{}).Count(&count).Error)
	require.EqualValues(t, 1, count)
	require.Len(t, judge.contexts, 1)
}

func TestMiningDoesNotNormalizeOutOfRangeConfidence(t *testing.T) {
	svc, judge, database, ctx := miningConversionFixture(t, "alpha")
	judge.result.Confidence = 88
	second := miningConversionMessages(t, svc, database, ctx)
	require.Error(t, svc.processCycle(ctx, second))
	for _, row := range []any{&model.Clue{}, &model.Opportunity{}, &model.LeadMiningJudgement{}} {
		var count int64
		require.NoError(t, database.WithContext(ctx).Model(row).Count(&count).Error)
		require.Zero(t, count, "%T must reject invalid model confidence", row)
	}
	var receipts []model.LeadAnalysisReceipt
	require.NoError(t, database.WithContext(ctx).Find(&receipts).Error)
	require.Len(t, receipts, 2)
	for _, receipt := range receipts {
		require.Equal(t, "frozen", receipt.State)
	}
}
