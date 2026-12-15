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
	models := []any{&model.AgentQualityPolicy{}, &model.AgentQualityReceipt{}, &model.LeadDemandEvidence{}, &model.LeadNoticeEvent{}, &model.Customer{}, &model.Clue{}, &model.Opportunity{}, &model.LeadNotifyOutbox{}, &model.OperationLog{}}
	svc, judge, database, ctx := cycleServiceFixture(t, append(models, extra...)...)
	svc.custRepo = repository.NewCustomerRepository()
	svc.clueRepo = repository.NewClueRepositoryWithDB(database)
	svc.notifier = &cycleDurableNotifier{repo: repository.NewLeadNotifyRepository(database)}
	cutoverAt := time.Now().Add(-time.Hour)
	require.NoError(t, database.WithContext(ctx).Create(&model.AgentQualityPolicy{TenantID: 7, AccountID: 91, AgentID: 9, Platform: "qq", Module: "lead", IsCurrent: true, Version: 1, Mode: "enforce", MinScore: 50, ValiditySeconds: 86400, CutoverAt: &cutoverAt, MaxHubID: 0}).Error)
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
	require.NoError(t, svc.processCycle(ctx, cycleServiceMessage(t, database, ctx, 1, true)))
	require.NoError(t, svc.processCycle(ctx, cycleServiceMessage(t, database, ctx, 2, true)))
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
