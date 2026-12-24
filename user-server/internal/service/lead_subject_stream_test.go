package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/repository"

	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

type leadSubjectServiceFixture struct {
	svc   *Service
	judge *cycleCaptureJudge
	db    *gorm.DB
	ctx   context.Context
	clock *time.Time
}

func newLeadSubjectServiceFixture(t *testing.T, groupThreshold, privateThreshold int) *leadSubjectServiceFixture {
	t.Helper()
	database := testutil.NewTestDB(t, &model.MessageHub{}, &model.LeadAnalysisScope{}, &model.LeadAnalysisReceipt{},
		&model.LeadAnalysisCycle{}, &model.LeadAnalysisEffect{}, &model.LeadMiningJudgement{}, &model.AgentQualityReceipt{},
		&model.AgentSchedulerSlot{}, &model.AgentQualityPolicy{}, &model.Customer{}, &model.Clue{}, &model.LeadNotifyOutbox{},
		&model.LeadDemandEvidence{}, &model.LeadNoticeEvent{})
	base := time.Now().Add(-10 * time.Minute).Truncate(time.Second)
	clock := base
	repo := repository.NewLeadAnalysisCycleRepositoryWithClock(database, func() time.Time { return clock })
	judge := &cycleCaptureJudge{}
	svc := &Service{
		cycleRepo: repo, judge: judge,
		hubRepo:            repository.NewMessageHubRepositoryWithDB(database),
		qualificationRepo:  repository.NewLeadQualificationRepositoryWithDB(database),
		demandEvidenceRepo: repository.NewLeadDemandEvidenceRepositoryWithDB(database),
		noticeEventRepo:    repository.NewLeadNoticeEventRepositoryWithDB(database),
		cfgRepo:            &fakeCfgRepo{cfg: &model.LeadMiningConfig{MinIntentScore: 50}},
		ruleService: NewLeadRuleServiceWithRepo(&lmRuleRepoStub{rows: map[string]*model.LeadMiningRule{
			"account": {Scope: "account", ScopeID: 91, Enabled: true, Keywords: model.JSONStrings{"采购"}},
		}}),
		messageGate: &AccountMessageGate{resolve: func(context.Context, AccountMessageScope) (*model.ChannelAccount, error) {
			return &model.ChannelAccount{ID: 91, TenantID: 7, Status: 1,
				GroupLeadEnabled: true, GroupLeadMessageThreshold: groupThreshold, PrivateLeadEnabled: true,
				PrivateLeadMessageThreshold: privateThreshold, LeadMiningAgentID: uintPtr(9)}, nil
		}},
		hitsProvider: func(context.Context, DetectionInput) ([]model.LeadMiningHit, error) {
			return []model.LeadMiningHit{{Type: "keyword", Complete: true}}, nil
		},
	}
	svc.configResolver = NewLeadMiningConfigResolverWithDeps(svc.ruleService.repo,
		&explicitLeadAgentReader{agent: &model.AIAgent{ID: 9, Status: 1, AgentType: "lead_mining"}})
	return &leadSubjectServiceFixture{svc: svc, judge: judge, db: database, ctx: tenant.WithTenantID(context.Background(), 7), clock: &clock}
}

func (f *leadSubjectServiceFixture) setPolicy(t *testing.T, cutover time.Time, maxHubID uint) {
	t.Helper()
	policy := model.AgentQualityPolicy{TenantID: 7, GroupCode: "qq", AccountID: 91, Module: "lead", AgentID: 9, Version: 1,
		Mode: "enforce", IsCurrent: true, MinScore: 50, ValiditySeconds: 86400, BatchWindowSeconds: 180,
		CutoverAt: &cutover, MaxHubID: maxHubID, ChangedBy: 1, CreatedAt: cutover}
	require.NoError(t, f.db.WithContext(f.ctx).Create(&policy).Error)
}

func (f *leadSubjectServiceFixture) hub(t *testing.T, id uint, sender, groupID string, isGroup bool, content string, at time.Time) *model.MessageHub {
	t.Helper()
	conversation := "private-conversation"
	if isGroup {
		conversation = groupID
	}
	hub := &model.MessageHub{ID: id, TenantID: 7, GroupCode: "qq", AccountID: "41", MsgID: fmt.Sprintf("subject-service-%d", id),
		Direction: "inbound", MsgType: "text", Content: content, SenderID: sender, SenderName: sender,
		IsGroup: isGroup, GroupID: groupID, ConversationID: conversation, Visibility: model.VisibilityPublic,
		SentAt: at, CreatedAt: at,
		Extra: model.JSONMap{"account_namespace": AccountNamespacePlatform, "analysis_eligible": true, "analysis_account_id": "91"}}
	require.NoError(t, f.db.WithContext(f.ctx).Create(hub).Error)
	return hub
}

func legacyLeadConversationScope(t *testing.T, tenantID uint, platform string, accountID uint, isGroup bool, conversation, module string) string {
	t.Helper()
	encoded, err := json.Marshal([]any{tenantID, platform, accountID, isGroup, conversation, module})
	require.NoError(t, err)
	sum := sha256.Sum256(encoded)
	return hex.EncodeToString(sum[:])
}

func TestLeadSubjectStream_ServicePartitionRoutingAndHistoryNoWrites(t *testing.T) {
	f := newLeadSubjectServiceFixture(t, 1, 1)
	base := *f.clock
	f.setPolicy(t, base, 500)
	history := f.hub(t, 100, "甲", "group", true, "历史采购需求", base.Add(-time.Second))
	fresh := f.hub(t, 1000, "甲", "group", true, "今天的采购需求", base.Add(time.Second))
	otherGroup := f.hub(t, 1001, "甲", "group-b", true, "另一群采购需求", base.Add(time.Second))
	*f.clock = base.Add(2 * time.Second)

	f.judge.result = &LeadJudgement{IsLead: true, IntentScore: 90, Reason: "采购", Summary: "采购", LeadRole: "demand",
		EvidenceMsgIDs: model.JSONStrings{"hub:100"}, ScoreRubricVersion: leadTwoLayerRubricVersion}
	require.NoError(t, f.svc.processCycle(f.ctx, history))
	var historyCycle model.LeadAnalysisCycle
	require.NoError(t, f.db.WithContext(f.ctx).Where("tenant_id = ? AND partition = ?", 7, "history").Take(&historyCycle).Error)
	require.Equal(t, "completed", historyCycle.Status)
	require.Contains(t, historyCycle.PolicyJSON, `"quality"`)
	historyScopeID := repository.LeadSubjectStreamScopeID(repository.LeadSubjectStreamTuple{TenantID: 7, GroupCode: normalizeServiceGroupCode("qq"), CanonicalAccountID: 91,
		Module: "lead", IsGroup: true, ConversationID: "group", SenderID: "甲", Partition: "history"})
	require.Equal(t, historyScopeID, historyCycle.ScopeID)
	legacyKey := legacyLeadConversationScope(t, 7, normalizeServiceGroupCode("qq"), 91, true, "group", "lead")
	var historyScope model.LeadAnalysisScope
	require.NoError(t, f.db.WithContext(f.ctx).Where("scope_id = ?", historyCycle.ScopeID).Take(&historyScope).Error)
	require.Equal(t, legacyKey, historyScope.ConversationScopeID)
	require.Equal(t, "甲", historyScope.SenderID)
	for _, entity := range []any{&model.Customer{}, &model.Clue{}, &model.LeadNotifyOutbox{}} {
		var count int64
		require.NoError(t, f.db.WithContext(f.ctx).Model(entity).Count(&count).Error)
		require.Zero(t, count, "history must never create formal business writes")
	}

	f.judge.result = nil
	require.NoError(t, f.svc.processCycle(f.ctx, fresh))
	require.NoError(t, f.svc.processCycle(f.ctx, otherGroup))
	var freshScopes []model.LeadAnalysisScope
	require.NoError(t, f.db.WithContext(f.ctx).Where("tenant_id = ? AND module = ? AND partition = ? AND sender_id = ?", 7, "lead", "fresh", "甲").
		Order("conversation_id ASC").Find(&freshScopes).Error)
	require.Len(t, freshScopes, 2)
	require.Equal(t, "group", freshScopes[0].ConversationID)
	require.Equal(t, "group-b", freshScopes[1].ConversationID)
	require.NotEqual(t, historyCycle.ScopeID, freshScopes[0].ScopeID)
	require.NotEqual(t, freshScopes[0].ScopeID, freshScopes[1].ScopeID)
	require.Equal(t, repository.LeadSubjectStreamScopeID(repository.LeadSubjectStreamTuple{TenantID: 7, GroupCode: normalizeServiceGroupCode("qq"),
		CanonicalAccountID: 91, Module: "lead", IsGroup: true, ConversationID: "group", SenderID: "甲", Partition: "fresh"}), freshScopes[0].ScopeID)
	require.Equal(t, legacyLeadConversationScope(t, 7, normalizeServiceGroupCode("qq"), 91, true, "group", "lead"), freshScopes[0].ConversationScopeID)
	require.Equal(t, legacyLeadConversationScope(t, 7, normalizeServiceGroupCode("qq"), 91, true, "group-b", "lead"), freshScopes[1].ConversationScopeID)
	for _, scope := range freshScopes {
		var cycle model.LeadAnalysisCycle
		require.NoError(t, f.db.WithContext(f.ctx).Where("tenant_id = ? AND scope_id = ?", 7, scope.ScopeID).Take(&cycle).Error)
		require.Equal(t, "fresh", cycle.Partition)
		require.Equal(t, "completed", cycle.Status)
	}
}

func TestLeadSubjectStream_ServiceBatchMembersAndExactCoverage(t *testing.T) {
	f := newLeadSubjectServiceFixture(t, 3, 2)
	base := *f.clock
	f.setPolicy(t, base.Add(-time.Hour), 1)
	f.judge.result = nil
	for index := uint(0); index < 3; index++ {
		hub := f.hub(t, 100+index, "甲", "group", true, fmt.Sprintf("采购咨询%d", index), base.Add(time.Duration(index)*time.Second))
		require.NoError(t, f.svc.processCycle(f.ctx, hub))
	}
	require.Len(t, f.judge.contexts, 1)
	require.Len(t, f.judge.contexts[0].Evidence.RealMessageIDs(), 3)
	require.ElementsMatch(t, []string{"hub:100", "hub:101", "hub:102"}, f.judge.contexts[0].ContextView.Provenance.Included)
	var cycle model.LeadAnalysisCycle
	require.NoError(t, f.db.WithContext(f.ctx).Where("tenant_id = ?", 7).Take(&cycle).Error)
	require.Equal(t, "completed", cycle.Status)
	require.Equal(t, "fresh", cycle.Partition)
	require.Equal(t, "threshold", cycle.TriggerReason)
	var result leadCycleResult
	require.NoError(t, json.Unmarshal([]byte(cycle.ResultJSON), &result))
	require.Len(t, result.Members, 3)
	for _, member := range result.Members {
		require.Equal(t, "miss", member.Outcome)
	}
	var receipts []model.LeadAnalysisReceipt
	require.NoError(t, f.db.WithContext(f.ctx).Where("tenant_id = ? AND module = ?", 7, "lead").Order("hub_id").Find(&receipts).Error)
	require.Len(t, receipts, 3)
	for _, receipt := range receipts {
		require.Equal(t, "consumed", receipt.State)
		require.Equal(t, "miss", receipt.ResultCode)
	}
	var judgements int64
	require.NoError(t, f.db.WithContext(f.ctx).Model(&model.LeadMiningJudgement{}).Count(&judgements).Error)
	require.EqualValues(t, 1, judgements)
}

func TestLeadSubjectStream_History852DoesNotBlockFreshAtDeadline(t *testing.T) {
	f := newLeadSubjectServiceFixture(t, 3, 2)
	base := *f.clock
	cutover := base.Add(-time.Second)
	f.setPolicy(t, cutover, 500)
	sender := "甲"
	historyBase := base.Add(-10 * time.Minute)
	hubs := make([]model.MessageHub, 0, 852)
	for index := 1; index <= 852; index++ {
		hubs = append(hubs, model.MessageHub{ID: uint(index), TenantID: 7, GroupCode: "qq", AccountID: "41",
			MsgID: fmt.Sprintf("history-852-%d", index), Direction: "inbound", MsgType: "text", Content: fmt.Sprintf("历史消息%d", index),
			SenderID: sender, SenderName: sender, IsGroup: true, GroupID: "group", ConversationID: "group",
			Visibility: model.VisibilityPublic, SentAt: historyBase, CreatedAt: historyBase,
			Extra: model.JSONMap{"account_namespace": AccountNamespacePlatform, "analysis_eligible": true, "analysis_account_id": "91"}})
	}
	require.NoError(t, f.db.WithContext(f.ctx).CreateInBatches(&hubs, 200).Error)
	historyIdentity := repository.LeadAnalysisIdentity{CanonicalAccountID: 91, GroupCode: "qq", Namespace: AccountNamespacePlatform,
		AccountID: "41", IsGroup: true, ConversationID: "group", Module: "lead", SubjectStream: true, SenderID: sender,
		Partition: "history", PolicyVersion: 1, BatchThreshold: 3}
	policyJSON := `{"agent_id":9,"quality":{"version":1}}`
	require.NoError(t, f.svc.cycleRepo.RegisterWithPolicy(f.ctx, historyIdentity, 1, policyJSON))
	var historyScope model.LeadAnalysisScope
	require.NoError(t, f.db.WithContext(f.ctx).Where("tenant_id = ? AND module = ? AND partition = ?", 7, "lead", "history").Take(&historyScope).Error)
	receipts := make([]model.LeadAnalysisReceipt, 0, 851)
	for index := 2; index <= 852; index++ {
		receipts = append(receipts, model.LeadAnalysisReceipt{TenantID: 7, HubID: int64(index), Module: "lead", ScopeID: historyScope.ScopeID,
			State: "pending", ReceivedAt: historyBase, Partition: "history", PolicyVersion: 1, BatchThreshold: 3, PolicyJSON: policyJSON})
	}
	require.NoError(t, f.db.WithContext(f.ctx).CreateInBatches(&receipts, 200).Error)
	freshHub := f.hub(t, 1000, sender, "group", true, "实时采购", base)
	f.judge.result = nil
	*f.clock = base.Add(180 * time.Second)
	require.NoError(t, f.svc.processCycle(f.ctx, freshHub))
	require.Len(t, f.judge.contexts, 1)
	require.Len(t, f.judge.contexts[0].Evidence.RealMessageIDs(), 4, "one frozen fresh member plus limited conversation background")
	var freshCycle model.LeadAnalysisCycle
	require.NoError(t, f.db.WithContext(f.ctx).Where("tenant_id = ? AND partition = ?", 7, "fresh").Take(&freshCycle).Error)
	require.Equal(t, model.JSONStrings{"1000"}, freshCycle.MessageIDs)
	require.Equal(t, "deadline", freshCycle.TriggerReason)
	require.EqualValues(t, 180, freshCycle.DeadlineAt.Sub(freshHub.CreatedAt).Seconds())
	var actions model.LeadAnalysisSnapshot
	require.NoError(t, json.Unmarshal([]byte(freshCycle.SnapshotJSON), &actions))
	require.Less(t, len(actions.Messages), 20, "history background must be trimmed")
	require.Contains(t, actions.CycleMessageIDs, "1000")
	var historyPending, historyCycles int64
	require.NoError(t, f.db.WithContext(f.ctx).Model(&model.LeadAnalysisReceipt{}).Where("tenant_id = ? AND scope_id = ? AND state = ?", 7, historyScope.ScopeID, "pending").Count(&historyPending).Error)
	require.EqualValues(t, 852, historyPending)
	require.NoError(t, f.db.WithContext(f.ctx).Model(&model.LeadAnalysisCycle{}).Where("tenant_id = ? AND scope_id = ?", 7, historyScope.ScopeID).Count(&historyCycles).Error)
	require.Zero(t, historyCycles)
	for _, entity := range []any{&model.Customer{}, &model.Clue{}, &model.LeadNotifyOutbox{}} {
		var count int64
		require.NoError(t, f.db.WithContext(f.ctx).Model(entity).Count(&count).Error)
		require.Zero(t, count)
	}
}
