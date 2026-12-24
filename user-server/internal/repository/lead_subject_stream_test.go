package repository

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"

	"github.com/stretchr/testify/require"
)

func legacyScopeID(t *testing.T, tenantID uint, platform string, accountID uint, isGroup bool, conversationID, module string) string {
	t.Helper()
	encoded, err := json.Marshal([]any{tenantID, platform, accountID, isGroup, conversationID, module})
	require.NoError(t, err)
	sum := sha256.Sum256(encoded)
	return hex.EncodeToString(sum[:])
}

func TestLeadSubjectStream_IdentityIsolationAndLegacyKeys(t *testing.T) {
	ctx7 := tenant.WithTenantID(context.Background(), 7)
	ctx8 := tenant.WithTenantID(context.Background(), 8)
	base := LeadAnalysisIdentity{CanonicalAccountID: 91, GroupCode: "qq", Namespace: "platform", AccountID: "41",
		IsGroup: true, ConversationID: "group", Module: "lead"}
	canonicalGroup := resolvedGroupCode("qq")
	legacy7 := legacyScopeID(t, 7, canonicalGroup, 91, true, "group", "lead")
	scope, err := leadAnalysisScope(ctx7, base)
	require.NoError(t, err)
	require.Equal(t, legacy7, scope.ScopeID)
	require.Equal(t, legacy7, scope.ConversationScopeID)
	reply := base
	reply.Module = "reply"
	replyScope, err := leadAnalysisScope(ctx7, reply)
	require.NoError(t, err)
	require.Equal(t, legacyScopeID(t, 7, canonicalGroup, 91, true, "group", "reply"), replyScope.ScopeID)

	fresh := base
	fresh.SubjectStream, fresh.SenderID, fresh.Partition, fresh.PolicyVersion = true, "甲", "fresh", 3
	history := fresh
	history.Partition = "history"
	freshScope, err := leadAnalysisScope(ctx7, fresh)
	require.NoError(t, err)
	historyScope, err := leadAnalysisScope(ctx7, history)
	require.NoError(t, err)
	require.Len(t, freshScope.ScopeID, 64)
	require.NotEqual(t, legacy7, freshScope.ScopeID)
	require.NotEqual(t, freshScope.ScopeID, historyScope.ScopeID)
	require.Equal(t, legacy7, freshScope.ConversationScopeID)
	require.Equal(t, freshScope.ConversationScopeID, historyScope.ConversationScopeID)
	require.Equal(t, "甲", freshScope.SenderID)
	require.Equal(t, "fresh", freshScope.Partition)

	otherGroup := fresh
	otherGroup.ConversationID = "group-b"
	otherGroupScope, err := leadAnalysisScope(ctx7, otherGroup)
	require.NoError(t, err)
	require.NotEqual(t, freshScope.ScopeID, otherGroupScope.ScopeID)

	tenant8 := fresh
	tenant8Scope, err := leadAnalysisScope(ctx8, tenant8)
	require.NoError(t, err)
	require.NotEqual(t, freshScope.ScopeID, tenant8Scope.ScopeID)

	boundaryA := LeadSubjectStreamScopeID(LeadSubjectStreamTuple{TenantID: 7, GroupCode: canonicalGroup, CanonicalAccountID: 91, Module: "lead",
		IsGroup: true, ConversationID: "group", SenderID: "ab", Partition: "fresh"})
	boundaryB := LeadSubjectStreamScopeID(LeadSubjectStreamTuple{TenantID: 7, GroupCode: canonicalGroup, CanonicalAccountID: 91, Module: "lead",
		IsGroup: true, ConversationID: "group", SenderID: "a", Partition: "bfresh"})
	boundaryC := LeadSubjectStreamScopeID(LeadSubjectStreamTuple{TenantID: 7, GroupCode: canonicalGroup, CanonicalAccountID: 91, Module: "lead",
		IsGroup: true, ConversationID: "group", SenderID: "abb", Partition: "resh"})
	require.NotEqual(t, boundaryA, boundaryB)
	require.NotEqual(t, boundaryA, boundaryC)
	require.Equal(t, freshScope.ScopeID, LeadSubjectStreamScopeID(LeadSubjectStreamTuple{TenantID: 7, GroupCode: canonicalGroup, CanonicalAccountID: 91,
		Module: "lead", IsGroup: true, ConversationID: "group", SenderID: "甲", Partition: "fresh"}))
}

func TestLeadSubjectStream_ThresholdDeadlineAndConversationBackground(t *testing.T) {
	f := newSubjectStreamFixture(t)
	base := *f.clock
	hub0 := f.message(t, 7, 1, "甲", true, base)
	hub30 := f.message(t, 7, 2, "甲", true, base.Add(30*time.Second))
	hub50 := f.message(t, 7, 3, "甲", true, base.Add(50*time.Second))
	hub10 := f.message(t, 7, 4, "乙", true, base.Add(10*time.Second))
	f.registerSubject(t, 7, hub0, "甲", "fresh", 3, 1)
	f.registerSubject(t, 7, hub30, "甲", "fresh", 3, 1)
	f.registerSubject(t, 7, hub50, "甲", "fresh", 3, 1)
	f.registerSubject(t, 7, hub10, "乙", "fresh", 3, 1)

	f.advance(50 * time.Second)
	claim, err := f.repo.ClaimScheduledLead(f.sys, LeadSchedulerClaimRequest{Module: "lead", Threshold: 3, Window: 180 * time.Second,
		Lease: time.Minute, ResourceScope: "lead", SlotCount: 4, Owner: "instance"})
	require.NoError(t, err)
	require.NotNil(t, claim)
	require.Equal(t, "甲", claim.Identity.SenderID)
	require.Equal(t, model.JSONStrings{"1", "2", "3"}, claim.Cycle.MessageIDs)
	require.Equal(t, "threshold", claim.Cycle.TriggerReason)
	require.Equal(t, base.Add(180*time.Second), claim.Cycle.DeadlineAt.UTC())
	var snapshot model.LeadAnalysisSnapshot
	require.NoError(t, json.Unmarshal([]byte(claim.Cycle.SnapshotJSON), &snapshot))
	require.Equal(t, model.JSONStrings{"1", "2", "3"}, snapshot.CycleMessageIDs)
	require.Contains(t, snapshot.BackgroundMessageIDs, "4")
	backgroundParticipant := false
	for _, row := range snapshot.Messages {
		if row.ID == 4 && row.SenderID == "乙" {
			backgroundParticipant = true
		}
	}
	require.True(t, backgroundParticipant, "other senders in original conversation remain background")
	for _, row := range snapshot.Messages {
		if row.ID == 4 {
			require.NotContains(t, snapshot.CycleMessageIDs, "4")
		}
	}

	notDue, err := f.repo.ClaimScheduledLead(f.sys, LeadSchedulerClaimRequest{Module: "lead", Threshold: 3, Window: 180 * time.Second,
		Lease: time.Minute, ResourceScope: "lead", SlotCount: 4, Owner: "instance"})
	require.NoError(t, err)
	require.Nil(t, notDue, "single member must wait until 180 seconds from its first receipt")
	require.NoError(t, f.repo.Complete(f.ctx, claim.Identity, claim.Cycle.CycleID, claim.Cycle.LeaseToken,
		&model.LeadMiningJudgement{EvidenceComplete: true, PolicyVersion: 1, Qualification: "miss", QualificationPartition: "fresh"},
		`{"members":[{"hub_id":1,"outcome":"miss"},{"hub_id":2,"outcome":"miss"},{"hub_id":3,"outcome":"miss"}]}`))
	f.advance(140 * time.Second)
	due, err := f.repo.ClaimScheduledLead(f.sys, LeadSchedulerClaimRequest{Module: "lead", Threshold: 3, Window: 180 * time.Second,
		Lease: time.Minute, ResourceScope: "lead", SlotCount: 4, Owner: "instance"})
	require.NoError(t, err)
	require.NotNil(t, due)
	require.Equal(t, "乙", due.Identity.SenderID)
	require.Equal(t, model.JSONStrings{"4"}, due.Cycle.MessageIDs)
	require.Equal(t, "deadline", due.Cycle.TriggerReason)
	require.Equal(t, base.Add(190*time.Second), due.Cycle.DeadlineAt.UTC())
}

func TestLeadSubjectStream_DeadlineBoundarySecondBatch(t *testing.T) {
	f := newSubjectStreamFixture(t)
	base := *f.clock
	for index, offset := range []time.Duration{0, 179 * time.Second, 180 * time.Second} {
		hub := f.message(t, 7, uint(index+1), "甲", true, base.Add(offset))
		f.registerSubject(t, 7, hub, "甲", "fresh", 3, 1)
	}
	f.advance(180 * time.Second)
	first, err := f.repo.ClaimScheduledLead(f.sys, LeadSchedulerClaimRequest{Module: "lead", Threshold: 3, Window: 180 * time.Second,
		Lease: time.Minute, ResourceScope: "lead", SlotCount: 2, Owner: "instance"})
	require.NoError(t, err)
	require.NotNil(t, first)
	require.Equal(t, model.JSONStrings{"1", "2"}, first.Cycle.MessageIDs)
	missing := &model.LeadMiningJudgement{EvidenceComplete: true, PolicyVersion: 1, Qualification: "miss", QualificationPartition: "fresh"}
	require.NoError(t, f.repo.Complete(f.ctx, first.Identity, first.Cycle.CycleID, first.Cycle.LeaseToken, missing,
		`{"members":[{"hub_id":1,"outcome":"miss"},{"hub_id":2,"outcome":"miss"}]}`))
	f.advance(5 * time.Second)
	waiting, err := f.repo.ClaimScheduledLead(f.sys, LeadSchedulerClaimRequest{Module: "lead", Threshold: 3, Window: 180 * time.Second,
		Lease: time.Minute, ResourceScope: "lead", SlotCount: 2, Owner: "instance"})
	require.NoError(t, err)
	require.Nil(t, waiting)
	f.advance(175 * time.Second)
	second, err := f.repo.ClaimScheduledLead(f.sys, LeadSchedulerClaimRequest{Module: "lead", Threshold: 3, Window: 180 * time.Second,
		Lease: time.Minute, ResourceScope: "lead", SlotCount: 2, Owner: "instance"})
	require.NoError(t, err)
	require.NotNil(t, second)
	require.Equal(t, model.JSONStrings{"3"}, second.Cycle.MessageIDs)
	require.Equal(t, "deadline", second.Cycle.TriggerReason)
}

func TestLeadSubjectStream_PrivateThresholdAndDeadline(t *testing.T) {
	t.Run("threshold", func(t *testing.T) {
		f := newSubjectStreamFixture(t)
		base := *f.clock
		hub0 := f.message(t, 7, 1, "甲", false, base)
		hub1 := f.message(t, 7, 2, "甲", false, base.Add(time.Second))
		f.registerSubject(t, 7, hub0, "甲", "fresh", 2, 1)
		f.registerSubject(t, 7, hub1, "甲", "fresh", 2, 1)
		f.advance(time.Second)
		claim, err := f.repo.ClaimScheduledLead(f.sys, LeadSchedulerClaimRequest{Module: "lead", Threshold: 2, Window: 180 * time.Second,
			Lease: time.Minute, ResourceScope: "lead", SlotCount: 2, Owner: "instance"})
		require.NoError(t, err)
		require.NotNil(t, claim)
		require.Equal(t, model.JSONStrings{"1", "2"}, claim.Cycle.MessageIDs)
		require.Equal(t, "threshold", claim.Cycle.TriggerReason)
	})
	t.Run("deadline", func(t *testing.T) {
		single := newSubjectStreamFixture(t)
		base := *single.clock
		hub := single.message(t, 7, 1, "甲", false, base)
		single.registerSubject(t, 7, hub, "甲", "fresh", 2, 1)
		single.advance(179 * time.Second)
		waiting, err := single.repo.ClaimScheduledLead(single.sys, LeadSchedulerClaimRequest{Module: "lead", Threshold: 2, Window: 180 * time.Second,
			Lease: time.Minute, ResourceScope: "lead", SlotCount: 2, Owner: "instance"})
		require.NoError(t, err)
		require.Nil(t, waiting)
		single.advance(time.Second)
		due, err := single.repo.ClaimScheduledLead(single.sys, LeadSchedulerClaimRequest{Module: "lead", Threshold: 2, Window: 180 * time.Second,
			Lease: time.Minute, ResourceScope: "lead", SlotCount: 2, Owner: "instance"})
		require.NoError(t, err)
		require.NotNil(t, due)
		require.Equal(t, model.JSONStrings{"1"}, due.Cycle.MessageIDs)
		require.Equal(t, "deadline", due.Cycle.TriggerReason)
	})
}

func (f *subjectStreamFixture) claimSubjectForTest(t *testing.T, identity LeadAnalysisIdentity, threshold int) *model.LeadAnalysisCycle {
	t.Helper()
	cycle, err := f.repo.Claim(f.ctx, identity, threshold, time.Minute, `{"agent_id":9}`)
	require.NoError(t, err)
	require.NotNil(t, cycle)
	return cycle
}

func TestLeadSubjectStream_StrictCoverageRejectsDuplicateMembers(t *testing.T) {
	f := newSubjectStreamFixture(t)
	base := *f.clock
	for index := 0; index < 3; index++ {
		id := uint(11 + index)
		hub := f.message(t, 7, id, "甲", true, base.Add(time.Duration(index)*time.Second))
		f.registerSubject(t, 7, hub, "甲", "fresh", 3, 1)
	}
	identity := subjectStreamIdentity(7, "甲", "fresh", 3)
	cycle := f.claimSubjectForTest(t, identity, 3)
	require.Equal(t, model.JSONStrings{"11", "12", "13"}, cycle.MessageIDs)
	result := `{"members":[{"hub_id":11,"outcome":"evidence"},{"hub_id":11,"outcome":"miss"},{"hub_id":13,"outcome":"miss"}]}`
	judgement := &model.LeadMiningJudgement{EvidenceComplete: true, Matched: true, PolicyVersion: 1, Qualification: "qualified", QualificationPartition: "fresh"}
	err := f.repo.Complete(f.ctx, identity, cycle.CycleID, cycle.LeaseToken, judgement, result)
	require.ErrorIs(t, err, ErrLeadAnalysisIdentity)
	var consumed int64
	require.NoError(t, f.db.WithContext(f.ctx).Model(&model.LeadAnalysisReceipt{}).Where("state = ?", "consumed").Count(&consumed).Error)
	require.Zero(t, consumed)
	var frozen int64
	require.NoError(t, f.db.WithContext(f.ctx).Model(&model.LeadAnalysisReceipt{}).Where("state = ?", "frozen").Count(&frozen).Error)
	require.EqualValues(t, 3, frozen)
	var judgements int64
	require.NoError(t, f.db.WithContext(f.ctx).Model(&model.LeadMiningJudgement{}).Count(&judgements).Error)
	require.Zero(t, judgements)
	require.NoError(t, f.db.WithContext(f.ctx).Model(&model.LeadAnalysisCycle{}).Where("cycle_id = ?", cycle.CycleID).Take(cycle).Error)
	require.Equal(t, "running", cycle.Status)
	var effects int64
	require.NoError(t, f.db.WithContext(f.ctx).Model(&model.LeadAnalysisEffect{}).Count(&effects).Error)
	require.Zero(t, effects)
}

func TestLeadSubjectStream_SettlementMemberOutcomes(t *testing.T) {
	t.Run("miss plus same demand evidence", func(t *testing.T) {
		f := newSubjectStreamFixture(t)
		base := *f.clock
		for index := 0; index < 3; index++ {
			hub := f.message(t, 7, uint(11+index), "甲", true, base.Add(time.Duration(index)*time.Second))
			f.registerSubject(t, 7, hub, "甲", "fresh", 3, 1)
		}
		identity := subjectStreamIdentity(7, "甲", "fresh", 3)
		cycle := f.claimSubjectForTest(t, identity, 3)
		result := `{"members":[{"hub_id":11,"outcome":"miss"},{"hub_id":12,"outcome":"evidence","evidence_hub_ids":[12]},{"hub_id":13,"outcome":"evidence","evidence_hub_ids":[13]}]}`
		judgement := &model.LeadMiningJudgement{EvidenceComplete: true, Matched: true, PolicyVersion: 1, Qualification: "qualified", QualificationPartition: "fresh"}
		require.NoError(t, f.repo.Complete(f.ctx, identity, cycle.CycleID, cycle.LeaseToken, judgement, result))
		var receipts []model.LeadAnalysisReceipt
		require.NoError(t, f.db.WithContext(f.ctx).Where("scope_id = ?", cycle.ScopeID).Order("hub_id").Find(&receipts).Error)
		require.Len(t, receipts, 3)
		for _, receipt := range receipts {
			require.Equal(t, "consumed", receipt.State)
		}
		require.Equal(t, "miss", receipts[0].ResultCode)
		require.Equal(t, "evidence", receipts[1].ResultCode)
		var judgements int64
		require.NoError(t, f.db.WithContext(f.ctx).Model(&model.LeadMiningJudgement{}).Count(&judgements).Error)
		require.EqualValues(t, 1, judgements)
		var stored model.LeadAnalysisCycle
		require.NoError(t, f.db.WithContext(f.ctx).Where("cycle_id = ?", cycle.CycleID).Take(&stored).Error)
		require.Equal(t, "effects_pending", stored.Status)
		require.NotNil(t, stored.AnalyzedAt)
	})
	t.Run("review members block formal effects", func(t *testing.T) {
		f := newSubjectStreamFixture(t)
		base := *f.clock
		for index := 0; index < 3; index++ {
			hub := f.message(t, 7, uint(11+index), "甲", true, base.Add(time.Duration(index)*time.Second))
			f.registerSubject(t, 7, hub, "甲", "fresh", 3, 1)
		}
		identity := subjectStreamIdentity(7, "甲", "fresh", 3)
		cycle := f.claimSubjectForTest(t, identity, 3)
		result := `{"members":[{"hub_id":11,"outcome":"miss"},{"hub_id":12,"outcome":"review"},{"hub_id":13,"outcome":"review"}]}`
		judgement := &model.LeadMiningJudgement{EvidenceComplete: true, Matched: true, PolicyVersion: 1, Qualification: "qualified", QualificationPartition: "fresh"}
		require.NoError(t, f.repo.Complete(f.ctx, identity, cycle.CycleID, cycle.LeaseToken, judgement, result))
		var receipts []model.LeadAnalysisReceipt
		require.NoError(t, f.db.WithContext(f.ctx).Where("scope_id = ?", cycle.ScopeID).Order("hub_id").Find(&receipts).Error)
		require.Equal(t, "consumed", receipts[0].State)
		require.Equal(t, "review", receipts[1].State)
		require.Equal(t, "review", receipts[2].State)
		var stored model.LeadAnalysisCycle
		require.NoError(t, f.db.WithContext(f.ctx).Where("cycle_id = ?", cycle.CycleID).Take(&stored).Error)
		require.Equal(t, "completed", stored.Status)
		var record model.LeadMiningJudgement
		require.NoError(t, f.db.WithContext(f.ctx).Where("judgement_id = ?", cycle.CycleID).Take(&record).Error)
		require.Equal(t, "review", record.Qualification)
		require.Equal(t, "none", record.EffectStatus)
		called := 0
		require.ErrorIs(t, f.repo.ApplyEffect(f.ctx, identity, cycle.CycleID, "archive", func(context.Context) error { called++; return nil }), ErrLeadAnalysisLeaseLost)
		require.Zero(t, called)
	})
}

func TestLeadSubjectStream_LateRegistrationAndRecoveryIdentity(t *testing.T) {
	f := newSubjectStreamFixture(t)
	base := *f.clock
	for index := 0; index < 3; index++ {
		hub := f.message(t, 7, uint(11+index), "甲", true, base.Add(time.Duration(index)*time.Second))
		f.registerSubject(t, 7, hub, "甲", "fresh", 3, 1)
	}
	identity := subjectStreamIdentity(7, "甲", "fresh", 3)
	cycle := f.claimSubjectForTest(t, identity, 3)
	result := `{"members":[{"hub_id":11,"outcome":"miss"},{"hub_id":12,"outcome":"miss"},{"hub_id":13,"outcome":"miss"}]}`
	judgement := &model.LeadMiningJudgement{EvidenceComplete: true, PolicyVersion: 1, Qualification: "miss", QualificationPartition: "fresh"}
	require.NoError(t, f.repo.Complete(f.ctx, identity, cycle.CycleID, cycle.LeaseToken, judgement, result))
	var scope model.LeadAnalysisScope
	require.NoError(t, f.db.WithContext(f.ctx).Where("scope_id = ?", cycle.ScopeID).Take(&scope).Error)
	require.EqualValues(t, 13, scope.CommittedHubID)
	late := f.message(t, 7, 10, "甲", true, base.Add(-time.Minute))
	require.NoError(t, f.repo.RegisterWithPolicy(f.ctx, identity, int64(late.ID), "{}"))
	var receipt model.LeadAnalysisReceipt
	require.NoError(t, f.db.WithContext(f.ctx).Where("hub_id = ? AND module = ?", late.ID, "lead").Take(&receipt).Error)
	require.Equal(t, "review", receipt.State)
	require.Equal(t, cycle.ScopeID, receipt.ScopeID)
	f.message(t, 7, 20, "乙", true, base.Add(10*time.Second))
	other := subjectStreamIdentity(7, "乙", "fresh", 3)
	require.NoError(t, f.repo.RegisterWithPolicy(f.ctx, other, 20, "{}"))
	var historyReceipt model.LeadAnalysisReceipt
	require.NoError(t, f.db.WithContext(f.ctx).Where("hub_id = ? AND module = ?", 20, "lead").Take(&historyReceipt).Error)
	require.NotEqual(t, cycle.ScopeID, historyReceipt.ScopeID)

	f.message(t, 7, 30, "丙", true, base)
	recoveryIdentity := subjectStreamIdentity(7, "丙", "fresh", 3)
	require.NoError(t, f.repo.RegisterWithPolicy(f.ctx, recoveryIdentity, 30, "{}"))
	f.advance(180 * time.Second)
	due, err := f.repo.RecoveryDue(f.sys, 10)
	require.NoError(t, err)
	require.Len(t, due, 1)
	require.EqualValues(t, 30, due[0].ID)
	claimed, err := f.repo.ClaimScheduledLead(f.sys, LeadSchedulerClaimRequest{Module: "lead", Threshold: 3, Window: 180 * time.Second,
		Lease: time.Minute, ResourceScope: "lead", SlotCount: 4, Owner: "instance"})
	require.NoError(t, err)
	require.NotNil(t, claimed)
	require.Equal(t, "丙", claimed.Identity.SenderID)
	require.Equal(t, model.JSONStrings{"30"}, claimed.Cycle.MessageIDs)
}

func TestLeadSubjectStream_AnalysisAndArchiveTiming(t *testing.T) {
	f := newSubjectStreamFixture(t)
	base := *f.clock
	hub := f.message(t, 7, 1, "甲", true, base.Add(-900*time.Second))
	f.registerSubject(t, 7, hub, "甲", "fresh", 1, 1)
	identity := subjectStreamIdentity(7, "甲", "fresh", 1)
	cycle, err := f.repo.Claim(f.ctx, identity, 1, 10*time.Minute, `{"agent_id":9}`)
	require.NoError(t, err)
	require.NotNil(t, cycle)
	result := `{"members":[{"hub_id":1,"outcome":"evidence","evidence_hub_ids":[1]}]}`
	judgement := &model.LeadMiningJudgement{EvidenceComplete: true, Matched: true, PolicyVersion: 1, Qualification: "qualified", QualificationPartition: "fresh"}
	require.NoError(t, f.repo.Complete(f.ctx, identity, cycle.CycleID, cycle.LeaseToken, judgement, result))
	var stored model.LeadAnalysisCycle
	require.NoError(t, f.db.WithContext(f.ctx).Where("cycle_id = ?", cycle.CycleID).Take(&stored).Error)
	require.NotNil(t, stored.AnalyzedAt)
	require.True(t, stored.AnalyzedAt.Equal(hub.CreatedAt.Add(900*time.Second)))
	var quality model.AgentQualityReceipt
	require.NoError(t, f.db.WithContext(f.ctx).Where("tenant_id = ? AND hub_id = ? AND module = ?", 7, 1, "lead").Take(&quality).Error)
	require.NotNil(t, quality.FirstCompletedAt)
	require.False(t, quality.FirstCompletedAt.After(hub.CreatedAt.Add(900*time.Second)), "analysis is on time within 15 minutes")
	f.advance(20 * time.Second)
	require.NoError(t, f.repo.ApplyEffect(f.ctx, identity, cycle.CycleID, "archive", func(context.Context) error { return nil }))
	var effect model.LeadAnalysisEffect
	require.NoError(t, f.db.WithContext(f.ctx).Where("tenant_id = ? AND cycle_id = ? AND name = ?", 7, cycle.CycleID, "archive").Take(&effect).Error)
	require.True(t, effect.CompletedAt.Equal(hub.CreatedAt.Add(920*time.Second)))
	require.True(t, effect.CompletedAt.After(*stored.AnalyzedAt))
}

func TestLeadSubjectStream_PendingEffectsUseSameStreamIdentity(t *testing.T) {
	f := newSubjectStreamFixture(t)
	base := *f.clock
	hub := f.message(t, 7, 1, "甲", true, base)
	f.registerSubject(t, 7, hub, "甲", "fresh", 1, 1)
	identity := subjectStreamIdentity(7, "甲", "fresh", 1)
	cycle, err := f.repo.Claim(f.ctx, identity, 1, time.Minute, `{"agent_id":9}`)
	require.NoError(t, err)
	result := `{"members":[{"hub_id":1,"outcome":"evidence","evidence_hub_ids":[1]}]}`
	judgement := &model.LeadMiningJudgement{EvidenceComplete: true, Matched: true, PolicyVersion: 1, Qualification: "qualified", QualificationPartition: "fresh"}
	require.NoError(t, f.repo.Complete(f.ctx, identity, cycle.CycleID, cycle.LeaseToken, judgement, result))
	freshPending, err := f.repo.PendingEffects(f.ctx, identity)
	require.NoError(t, err)
	require.Len(t, freshPending, 1)
	history := identity
	history.Partition = "history"
	historyPending, err := f.repo.PendingEffects(f.ctx, history)
	require.NoError(t, err)
	require.Empty(t, historyPending)
	other := identity
	other.SenderID = "乙"
	otherPending, err := f.repo.PendingEffects(f.ctx, other)
	require.NoError(t, err)
	require.Empty(t, otherPending)
	require.NoError(t, f.repo.ApplyEffect(f.ctx, identity, cycle.CycleID, "archive", func(context.Context) error { return nil }))
	require.NoError(t, f.repo.FinishEffects(f.ctx, identity, cycle.CycleID, []string{"archive"}))
}
