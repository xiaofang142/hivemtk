package service

import (
	"context"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/repository"

	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func qualificationFixture(t *testing.T, extra ...any) (*Service, *cycleCaptureJudge, *gorm.DB, context.Context) {
	t.Helper()
	models := []any{&model.Customer{}, &model.Clue{}, &model.Opportunity{}, &model.LeadNotifyOutbox{}, &model.OperationLog{}}
	svc, judge, database, ctx := cycleServiceFixture(t, append(models, extra...)...)
	svc.custRepo = repository.NewCustomerRepository()
	svc.clueRepo = repository.NewClueRepositoryWithDB(database)
	svc.notifier = &cycleDurableNotifier{repo: repository.NewLeadNotifyRepository(database)}
	cutoverAt := time.Now().Add(-time.Hour)
	require.NoError(t, database.WithContext(ctx).Create(&model.AgentQualityPolicy{TenantID: 7, AccountID: 91, AgentID: 9, GroupCode: "qq", Module: "lead", IsCurrent: true, Version: 1, Mode: "enforce", MinScore: 50, ValiditySeconds: 86400, CutoverAt: &cutoverAt, MaxHubID: 0}).Error)
	return svc, judge, database, ctx
}

func requireNoLeadBusiness(t *testing.T, database *gorm.DB, ctx context.Context) {
	t.Helper()
	for _, row := range []any{&model.Customer{}, &model.Clue{}, &model.Opportunity{}, &model.LeadNotifyOutbox{}, &model.LeadAnalysisEffect{}} {
		var count int64
		require.NoError(t, database.WithContext(ctx).Model(row).Count(&count).Error)
		require.Zero(t, count, "不应有 %T 写入", row)
	}
}

func TestLeadQualification_CandidateHasNoBusinessEffects(t *testing.T) {
	svc, judge, database, ctx := qualificationFixture(t)
	judge.result = &LeadJudgement{IsLead: true, IntentScore: 45, LeadRole: "unknown", Reason: "合成采购意向", MatchedTags: []string{"采购"}, EvidenceMsgIDs: model.JSONStrings{"hub:2"}}
	require.NoError(t, svc.processCycle(ctx, cycleServiceMessageFromSender(t, database, ctx, 1, true, "member-1")))
	require.Empty(t, judge.contexts)
	require.NoError(t, svc.processCycle(ctx, cycleServiceMessageFromSender(t, database, ctx, 2, true, "member-1")))
	require.Len(t, judge.contexts, 1)
	require.Len(t, judge.contexts[0].Messages, 2)
	for _, message := range judge.contexts[0].Evidence.Messages {
		require.Equal(t, "member-1", message.SenderID)
	}
	requireNoLeadBusiness(t, database, ctx)
	var record struct {
		Matched, IsClue             bool
		Qualification, EffectStatus string
		EffectiveMinScore           int
	}
	require.NoError(t, database.WithContext(ctx).Table("lead_mining_judgements").Take(&record).Error)
	require.True(t, record.Matched && record.IsClue)
	require.Equal(t, "candidate", record.Qualification)
	require.Equal(t, "none", record.EffectStatus)
	require.Equal(t, 50, record.EffectiveMinScore)
}

func TestLeadQualification_DifferentSendersCannotCombineThreshold(t *testing.T) {
	svc, judge, database, ctx := qualificationFixture(t)
	first := cycleServiceMessage(t, database, ctx, 1, true)
	second := cycleServiceMessage(t, database, ctx, 2, true)
	require.NotEqual(t, first.SenderID, second.SenderID)
	require.NoError(t, svc.processCycle(ctx, first))
	require.NoError(t, svc.processCycle(ctx, second))
	require.Empty(t, judge.contexts)
	requireNoLeadBusiness(t, database, ctx)
	var scopes []model.LeadAnalysisScope
	require.NoError(t, database.WithContext(ctx).Where("tenant_id = ?", 7).Order("sender_id").Find(&scopes).Error)
	require.Len(t, scopes, 2)
	require.Equal(t, first.SenderID, scopes[0].SenderID)
	require.Equal(t, second.SenderID, scopes[1].SenderID)
	require.NotEqual(t, scopes[0].ScopeID, scopes[1].ScopeID)
	var receipts []model.LeadAnalysisReceipt
	require.NoError(t, database.WithContext(ctx).Where("tenant_id = ?", 7).Order("hub_id").Find(&receipts).Error)
	require.Len(t, receipts, 2)
	for _, receipt := range receipts {
		require.Equal(t, "pending", receipt.State)
		require.Empty(t, receipt.CycleID)
	}
	var judgements int64
	require.NoError(t, database.WithContext(ctx).Model(&model.LeadMiningJudgement{}).Where("tenant_id = ?", 7).Count(&judgements).Error)
	require.Zero(t, judgements)
}

func TestLeadAnalysisProcess_FixtureClearsQualityDependencies(t *testing.T) {
	_, _, database, ctx := qualificationFixture(t)
	cutoverAt := time.Now().Add(-time.Hour)
	for _, row := range []any{
		&model.AgentQualityReceipt{TenantID: 7, HubID: 1, Module: "lead", AccountID: 91, GroupCode: "qq", AgentID: 9, PolicyVersion: 1, Mode: "enforce", ReceivedAt: cutoverAt},
		&model.AgentSchedulerSlot{Module: "lead", ResourceScope: "lead", SlotNo: 1, LeaseToken: "previous-fixture", LeaseUntil: time.Now().Add(time.Hour)},
		&model.LeadDemandEvidence{TenantID: 7, DemandID: "previous-fixture", HubID: 1, SenderID: "member-1", EvidenceAt: cutoverAt, ExpiresAt: time.Now().Add(time.Hour)},
		&model.LeadNoticeEvent{TenantID: 7, EventID: "previous-fixture", DemandID: "previous-fixture", EventType: model.LeadNoticeEventFirstQualified, GroupCode: model.LeadNotifyChannelInApp},
	} {
		require.NoError(t, database.WithContext(ctx).Create(row).Error)
	}
	svc, judge, freshDatabase, freshCtx := cycleServiceFixture(t)
	for _, row := range []any{
		&model.AgentQualityPolicy{}, &model.AgentQualityReceipt{}, &model.AgentSchedulerSlot{},
		&model.LeadDemandEvidence{}, &model.LeadNoticeEvent{},
	} {
		var count int64
		require.NoError(t, freshDatabase.WithContext(freshCtx).Model(row).Count(&count).Error)
		require.Zero(t, count, "新 fixture 不应继承 %T", row)
	}
	require.NoError(t, svc.processCycle(freshCtx, cycleServiceMessage(t, freshDatabase, freshCtx, 1, true)))
	require.NoError(t, svc.processCycle(freshCtx, cycleServiceMessage(t, freshDatabase, freshCtx, 2, true)))
	require.Len(t, judge.contexts, 1)
}
