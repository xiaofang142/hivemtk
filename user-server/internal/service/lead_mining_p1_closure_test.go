package service

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/repository"

	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestP1DurableQueueFullRecoversPersistedMessages(t *testing.T) {
	svc, judge, database, ctx := cycleServiceFixture(t)
	first := cycleServiceMessage(t, database, ctx, 1, true)
	second := cycleServiceMessage(t, database, ctx, 2, true)
	svc.queue = make(chan *model.MessageHub, 1)
	svc.Enqueue(first)
	svc.Enqueue(second)
	require.EqualValues(t, first.ID, (<-svc.queue).ID)
	require.NoError(t, svc.processCycle(ctx, first))
	cursor, err := svc.recoverLeadMessages(tenant.WithSystemScope(ctx), 0, 2, 2)
	require.NoError(t, err)
	require.EqualValues(t, first.ID, cursor)
	require.EqualValues(t, first.ID, (<-svc.queue).ID)
	require.NoError(t, svc.processCycle(ctx, first))
	cursor, err = svc.recoverLeadMessages(tenant.WithSystemScope(ctx), cursor, 2, 2)
	require.NoError(t, err)
	require.Zero(t, cursor)
	require.EqualValues(t, second.ID, (<-svc.queue).ID)
	require.NoError(t, svc.processCycle(ctx, second))
	require.Len(t, judge.contexts, 1)
	var consumed int64
	require.NoError(t, database.WithContext(ctx).Model(&model.LeadAnalysisReceipt{}).Where("state = ?", "consumed").Count(&consumed).Error)
	require.EqualValues(t, 2, consumed)
}

func TestP1DurableReplayDoesNotRepeatCompletedCycle(t *testing.T) {
	svc, judge, database, ctx := cycleServiceFixture(t)
	first := cycleServiceMessage(t, database, ctx, 1, true)
	second := cycleServiceMessage(t, database, ctx, 2, true)
	require.NoError(t, svc.processCycle(ctx, first))
	require.NoError(t, svc.processCycle(ctx, second))
	svc.cycleRepo = repository.NewLeadAnalysisCycleRepositoryWithDB(database)
	svc.process(ctx, first, true)
	svc.process(ctx, second, true)
	require.Len(t, judge.contexts, 1)
	var judgements int64
	require.NoError(t, database.WithContext(ctx).Model(&model.LeadMiningJudgement{}).Count(&judgements).Error)
	require.EqualValues(t, 1, judgements)
}

func TestP1DurableJudgementWriteFailureDoesNotConsume(t *testing.T) {
	svc, judge, database, ctx := cycleServiceFixture(t)
	require.NoError(t, svc.processCycle(ctx, cycleServiceMessage(t, database, ctx, 1, true)))
	failure := errors.New("judgement write interrupted")
	require.NoError(t, database.Callback().Create().Before("gorm:create").Register("p1:reject-judgement", func(tx *gorm.DB) {
		if tx.Statement.Table == "lead_mining_judgements" {
			tx.AddError(failure)
		}
	}))
	second := cycleServiceMessage(t, database, ctx, 2, true)
	require.ErrorIs(t, svc.processCycle(ctx, second), failure)
	var receipts []model.LeadAnalysisReceipt
	require.NoError(t, database.WithContext(ctx).Find(&receipts).Error)
	require.Len(t, receipts, 2)
	for _, receipt := range receipts {
		require.Equal(t, "frozen", receipt.State)
	}
	var judgements int64
	require.NoError(t, database.WithContext(ctx).Model(&model.LeadMiningJudgement{}).Count(&judgements).Error)
	require.Zero(t, judgements)
	require.NoError(t, database.Callback().Create().Remove("p1:reject-judgement"))
	require.NoError(t, database.WithContext(ctx).Model(&model.LeadAnalysisCycle{}).Where("status = ?", "running").Update("due_at", time.Now().Add(-time.Second)).Error)
	require.NoError(t, svc.processCycle(ctx, second))
	require.Len(t, judge.contexts, 2)
	require.Equal(t, judge.contexts[0].JudgementID, judge.contexts[1].JudgementID)
	require.NoError(t, database.WithContext(ctx).Model(&model.LeadAnalysisReceipt{}).Where("state = ?", "consumed").Count(&judgements).Error)
	require.EqualValues(t, 2, judgements)
}

func TestP1DurableArchiveRetainsAssociations(t *testing.T) {
	svc, judge, database, ctx := cycleServiceFixture(t, &model.Customer{}, &model.Clue{}, &model.LeadNotifyOutbox{})
	svc.custRepo = repository.NewCustomerRepository()
	svc.clueRepo = repository.NewClueRepositoryWithDB(database)
	svc.notifier = &cycleDurableNotifier{repo: repository.NewLeadNotifyRepository(database)}
	svc.hitsProvider = func(context.Context, DetectionInput) ([]model.LeadMiningHit, error) {
		return []model.LeadMiningHit{{ID: 41, Type: "keyword", Complete: true}}, nil
	}
	judge.result = &LeadJudgement{IsLead: true, IntentScore: 80, Reason: "明确采购需求", Summary: "设备采购", LeadRole: "demand"}
	require.NoError(t, svc.processCycle(ctx, cycleServiceMessage(t, database, ctx, 1, true)))
	require.NoError(t, svc.processCycle(ctx, cycleServiceMessage(t, database, ctx, 2, true)))
	var clue model.Clue
	require.NoError(t, database.WithContext(ctx).First(&clue).Error)
	require.NotEmpty(t, clue.CustomerID)
	require.NotNil(t, clue.ArchivedAt)
	require.Equal(t, model.JSONStrings{"41"}, clue.SourceHitIDs)
	require.Contains(t, clue.EvidenceJSON, "cycle-1")
	require.Contains(t, clue.EvidenceJSON, "cycle-2")
	var profile map[string]any
	require.NoError(t, json.Unmarshal([]byte(clue.UserInfo), &profile))
	require.Equal(t, clue.CustomerID, profile["customer_id"])
	require.True(t, clue.IsGroup)
	require.Equal(t, "group", clue.GroupID)
	require.Equal(t, "采购讨论", clue.GroupName)
	require.True(t, strings.HasPrefix(clue.Account, "lead:91:"))
}

func TestP1ConfigSnapshotAppliedToConfig(t *testing.T) {
	snap := &LeadMiningConfigSnapshot{Version: "lm-v1", Enabled: true, MinIntentScore: 77, Model: "m2", Requirement: "req", Keywords: []string{"采购"}}
	got := applyLeadMiningSnapshotToConfig(nil, snap)
	if got.MinIntentScore != 77 || got.Model != "m2" || got.Requirement != "req" || len(got.Keywords) != 1 {
		t.Fatalf("快照未并入配置: %+v", got)
	}
	if got = applyLeadMiningSnapshotToConfig(nil, nil); got == nil {
		t.Fatal("nil 快照也必须返回可用配置副本")
	}
}

func TestP1EvidenceSnapshotReferences(t *testing.T) {
	s := NewLeadEvidenceSnapshot([]model.MessageHub{
		{MsgID: "real-a"}, {MsgID: "history_0"}, {MsgID: "real-b"}, {MsgID: "real-a"},
	})
	if len(s.RealMessageIDs()) != 2 {
		t.Fatalf("真实消息 ID 去重后应为 2，实际 %v", s.RealMessageIDs())
	}
	if !s.ReferencesValid([]string{"real-a", "real-b"}) {
		t.Fatal("授权快照内引用应通过")
	}
	if s.ReferencesValid([]string{"real-a", "history_0"}) || s.ReferencesValid([]string{"forged"}) {
		t.Fatal("合成/伪造 ID 必须拒绝")
	}
}
