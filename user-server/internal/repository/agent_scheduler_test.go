package repository

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"

	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

type subjectStreamFixture struct {
	db    *gorm.DB
	repo  *leadAnalysisCycleRepo
	clock *time.Time
	ctx   context.Context
	sys   context.Context
}

func newSubjectStreamFixture(t *testing.T) *subjectStreamFixture {
	t.Helper()
	database := testutil.NewTestDB(t, &model.MessageHub{}, &model.LeadAnalysisScope{}, &model.LeadAnalysisReceipt{},
		&model.LeadAnalysisCycle{}, &model.LeadAnalysisEffect{}, &model.LeadMiningJudgement{}, &model.AgentQualityReceipt{}, &model.AgentSchedulerSlot{})
	base := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)
	clock := base
	repo := NewLeadAnalysisCycleRepositoryWithClock(database, func() time.Time { return clock })
	return &subjectStreamFixture{db: database, repo: repo, clock: &clock, ctx: tenant.WithTenantID(context.Background(), 7), sys: tenant.WithSystemScope(context.Background())}
}

func (f *subjectStreamFixture) advance(d time.Duration) {
	*f.clock = f.clock.Add(d)
}

func subjectStreamIdentity(tenantID uint, sender, partition string, threshold int) LeadAnalysisIdentity {
	return LeadAnalysisIdentity{CanonicalAccountID: 91, GroupCode: "qq", Namespace: "platform", AccountID: "41",
		IsGroup: true, ConversationID: "group", Module: "lead", SubjectStream: true, SenderID: sender,
		Partition: partition, PolicyVersion: 1, BatchThreshold: threshold}
}

func (f *subjectStreamFixture) message(t *testing.T, tenantID uint, id uint, sender string, group bool, at time.Time) *model.MessageHub {
	t.Helper()
	conversation := "conversation"
	if group {
		conversation = "group"
	}
	hub := &model.MessageHub{ID: id, TenantID: tenantID, GroupCode: "qq", AccountID: "41", MsgID: fmt.Sprintf("subject-%d-%d", tenantID, id),
		Direction: "inbound", MsgType: "text", Content: fmt.Sprintf("subject message %d", id), SenderID: sender, SenderName: sender,
		IsGroup: group, ConversationID: conversation, GroupID: func() string {
			if group {
				return "group"
			}
			return ""
		}(), Visibility: model.VisibilityPublic, SentAt: at, CreatedAt: at,
		Extra: model.JSONMap{"account_namespace": "platform", "analysis_eligible": true, "analysis_account_id": "91"}}
	require.NoError(t, f.db.WithContext(tenant.WithTenantID(context.Background(), tenantID)).Create(hub).Error)
	return hub
}

func (f *subjectStreamFixture) registerSubject(t *testing.T, tenantID uint, hub *model.MessageHub, sender, partition string, threshold int, policyVersion uint) LeadAnalysisIdentity {
	t.Helper()
	identity := subjectStreamIdentity(tenantID, sender, partition, threshold)
	identity.IsGroup = hub.IsGroup
	if hub.IsGroup {
		identity.ConversationID = hub.GroupID
	} else {
		identity.ConversationID = hub.ConversationID
	}
	identity.PolicyVersion = policyVersion
	ctx := tenant.WithTenantID(context.Background(), tenantID)
	require.NoError(t, f.repo.RegisterWithPolicy(ctx, identity, int64(hub.ID), fmt.Sprintf(`{"agent_id":9,"quality":{"version":%d}}`, policyVersion)))
	return identity
}

func TestAgentScheduler_QuotaRotationAcrossInstances(t *testing.T) {
	f := newSubjectStreamFixture(t)
	base := *f.clock
	for partition, offset := range map[string]int64{"fresh": 0, "history": 2000} {
		for stream := 0; stream < 40; stream++ {
			sender := fmt.Sprintf("%s-%d", partition, stream)
			id := uint(offset + int64(stream) + 1)
			hub := f.message(t, 7, id, sender, true, base)
			f.registerSubject(t, 7, hub, sender, partition, 1, 1)
		}
	}
	second := NewLeadAnalysisCycleRepositoryWithClock(f.db, func() time.Time { return *f.clock })
	repos := []*leadAnalysisCycleRepo{f.repo, second}
	var mu sync.Mutex
	var claims []*LeadSubjectClaim
	var wg sync.WaitGroup
	for worker := 0; worker < 2; worker++ {
		attempts := 13
		if worker == 1 {
			attempts = 12
		}
		wg.Add(1)
		go func(repo *leadAnalysisCycleRepo, attempts int) {
			defer wg.Done()
			for i := 0; i < attempts; i++ {
				claim, err := repo.ClaimScheduledLead(f.sys, LeadSchedulerClaimRequest{Module: "lead", Threshold: 1, Window: 180 * time.Second,
					Lease: time.Minute, ResourceScope: "lead", SlotCount: 40, Owner: "instance"})
				if err != nil {
					t.Errorf("scheduler claim failed: %v", err)
					return
				}
				if claim != nil {
					mu.Lock()
					claims = append(claims, claim)
					mu.Unlock()
				}
			}
		}(repos[worker], attempts)
	}
	wg.Wait()
	require.Len(t, claims, 25)
	counts := map[string]int{}
	for _, claim := range claims {
		counts[claim.Partition]++
	}
	require.Equal(t, 20, counts["fresh"])
	require.Equal(t, 5, counts["history"])
	rotation, err := f.repo.RotationState(f.sys, "lead")
	require.NoError(t, err)
	require.EqualValues(t, 25, rotation.ClaimSequence)
	require.EqualValues(t, 20, rotation.FreshClaims)
	require.EqualValues(t, 5, rotation.HistoryClaims)
}

func TestAgentScheduler_TenantRotationAndBorrowedQueue(t *testing.T) {
	t.Run("tenant rotation", func(t *testing.T) {
		f := newSubjectStreamFixture(t)
		base := *f.clock
		for _, tenantID := range []uint{7, 8} {
			for i := uint(0); i < 4; i++ {
				id := tenantID*100 + uint(i) + 1
				sender := fmt.Sprintf("tenant-%d-%d", tenantID, i)
				hub := f.message(t, tenantID, id, sender, true, base)
				f.registerSubject(t, tenantID, hub, sender, "fresh", 1, 1)
			}
		}
		var tenants []uint
		for i := 0; i < 4; i++ {
			claim, err := f.repo.ClaimScheduledLead(f.sys, LeadSchedulerClaimRequest{Module: "lead", Threshold: 1, Window: 180 * time.Second,
				Lease: time.Minute, ResourceScope: "lead", SlotCount: 8, Owner: "instance"})
			require.NoError(t, err)
			require.NotNil(t, claim)
			tenants = append(tenants, claim.Cycle.TenantID)
		}
		require.Equal(t, []uint{7, 8, 7, 8}, tenants)
	})
	t.Run("borrow history when fresh empty", func(t *testing.T) {
		f := newSubjectStreamFixture(t)
		base := *f.clock
		hub := f.message(t, 7, 1, "history-sender", true, base)
		f.registerSubject(t, 7, hub, "history-sender", "history", 1, 1)
		claim, err := f.repo.ClaimScheduledLead(f.sys, LeadSchedulerClaimRequest{Module: "lead", Threshold: 1, Window: 180 * time.Second,
			Lease: time.Minute, ResourceScope: "lead", SlotCount: 2, Owner: "instance"})
		require.NoError(t, err)
		require.NotNil(t, claim)
		require.Equal(t, "history", claim.Partition)
		require.True(t, claim.Borrowed)
		rotation, err := f.repo.RotationState(f.sys, "lead")
		require.NoError(t, err)
		require.EqualValues(t, 1, rotation.BorrowedHistory)
		require.Zero(t, rotation.BorrowedFresh)
	})
	t.Run("borrow fresh when history turn empty", func(t *testing.T) {
		f := newSubjectStreamFixture(t)
		base := *f.clock
		hub := f.message(t, 7, 1, "fresh-sender", true, base)
		f.registerSubject(t, 7, hub, "fresh-sender", "fresh", 1, 1)
		rotation, err := f.repo.RotationState(f.sys, "lead")
		require.Error(t, err)
		_, err = f.repo.ClaimScheduledLead(f.sys, LeadSchedulerClaimRequest{Module: "lead", Threshold: 1, Window: 180 * time.Second,
			Lease: time.Minute, ResourceScope: "lead", SlotCount: 2, Owner: "instance"})
		require.NoError(t, err)
		rotation, err = f.repo.RotationState(f.sys, "lead")
		require.NoError(t, err)
		require.EqualValues(t, 1, rotation.ClaimSequence)
	})
	t.Run("explicit history turn falls back to fresh", func(t *testing.T) {
		f := newSubjectStreamFixture(t)
		base := *f.clock
		hub := f.message(t, 7, 1, "fresh-sender", true, base)
		f.registerSubject(t, 7, hub, "fresh-sender", "fresh", 1, 1)
		_, err := f.repo.ClaimScheduledLead(f.sys, LeadSchedulerClaimRequest{Module: "lead", Threshold: 1, Window: 180 * time.Second,
			Lease: time.Minute, ResourceScope: "lead", SlotCount: 4, Owner: "instance"})
		require.NoError(t, err)
		require.NoError(t, f.db.WithContext(f.sys).Model(&model.AgentSchedulerSlot{}).
			Where("module = ? AND resource_scope = ? AND slot_no = ?", "lead", AgentSchedulerRotationScope, 0).Update("claim_sequence", 4).Error)
		hub = f.message(t, 7, 100, "fresh-borrow", true, base)
		f.registerSubject(t, 7, hub, "fresh-borrow", "fresh", 1, 1)
		claim, err := f.repo.ClaimScheduledLead(f.sys, LeadSchedulerClaimRequest{Module: "lead", Threshold: 1, Window: 180 * time.Second,
			Lease: time.Minute, ResourceScope: "lead", SlotCount: 4, Owner: "instance"})
		require.NoError(t, err)
		require.NotNil(t, claim)
		require.True(t, claim.Borrowed)
		require.Equal(t, "fresh", claim.Partition)
		rotation, err := f.repo.RotationState(f.sys, "lead")
		require.NoError(t, err)
		require.EqualValues(t, 1, rotation.BorrowedFresh)
	})
}

func TestAgentScheduler_SlotLeaseAndExpiredTakeover(t *testing.T) {
	f := newSubjectStreamFixture(t)
	slotA, err := f.repo.AcquireSlot(f.sys, "lead", "lead", "instance-a", 2, 30*time.Second)
	require.NoError(t, err)
	require.NotNil(t, slotA)
	slotB, err := f.repo.AcquireSlot(f.sys, "lead", "lead", "instance-b", 2, 30*time.Second)
	require.NoError(t, err)
	require.NotNil(t, slotB)
	require.NotEqual(t, slotA.SlotNo, slotB.SlotNo)
	third, err := f.repo.AcquireSlot(f.sys, "lead", "lead", "instance-c", 2, 30*time.Second)
	require.NoError(t, err)
	require.Nil(t, third)
	f.advance(10 * time.Second)
	require.NoError(t, f.repo.RenewSlot(f.sys, "lead", "lead", slotA.SlotNo, slotA.LeaseToken, 30*time.Second))
	f.advance(35 * time.Second)
	require.ErrorIs(t, f.repo.RenewSlot(f.sys, "lead", "lead", slotB.SlotNo, slotB.LeaseToken, 30*time.Second), ErrAgentSchedulerLeaseLost)
	takeover, err := f.repo.AcquireSlot(f.sys, "lead", "lead", "instance-d", 2, 30*time.Second)
	require.NoError(t, err)
	require.NotNil(t, takeover)
	require.Equal(t, 1, takeover.SlotNo)
	require.Greater(t, takeover.Generation, slotA.Generation)
	require.NotEqual(t, slotA.LeaseToken, takeover.LeaseToken)
	require.ErrorIs(t, f.repo.RenewSlot(f.sys, "lead", "lead", slotA.SlotNo, slotA.LeaseToken, 30*time.Second), ErrAgentSchedulerLeaseLost)
	require.ErrorIs(t, f.repo.ReleaseSlot(f.sys, "lead", "lead", slotA.SlotNo, slotA.LeaseToken), ErrAgentSchedulerLeaseLost)
	require.NoError(t, f.repo.ReleaseSlot(f.sys, "lead", "lead", takeover.SlotNo, takeover.LeaseToken))
	require.NoError(t, f.repo.ReleaseSlot(f.sys, "lead", "lead", slotB.SlotNo, slotB.LeaseToken))
	next, err := f.repo.AcquireSlot(f.sys, "lead", "lead", "instance-e", 2, 30*time.Second)
	require.NoError(t, err)
	require.NotNil(t, next)
	require.Equal(t, takeover.SlotNo, next.SlotNo)
	require.Greater(t, next.Generation, takeover.Generation)
	require.ErrorIs(t, f.repo.ReleaseSlot(f.sys, "lead", "lead", next.SlotNo, "stale-token"), ErrAgentSchedulerLeaseLost)
}

func TestAgentScheduler_ClaimWithoutFreeSlotDoesNotMoveQuota(t *testing.T) {
	f := newSubjectStreamFixture(t)
	base := *f.clock
	for i := uint(0); i < 3; i++ {
		hub := f.message(t, 7, i+1, fmt.Sprintf("sender-%d", i), true, base)
		f.registerSubject(t, 7, hub, fmt.Sprintf("sender-%d", i), "fresh", 1, 1)
	}
	first, err := f.repo.ClaimScheduledLead(f.sys, LeadSchedulerClaimRequest{Module: "lead", Threshold: 1, Window: 180 * time.Second,
		Lease: time.Minute, ResourceScope: "lead", SlotCount: 1, Owner: "instance"})
	require.NoError(t, err)
	require.NotNil(t, first)
	before, err := f.repo.RotationState(f.sys, "lead")
	require.NoError(t, err)
	blocked, err := f.repo.ClaimScheduledLead(f.sys, LeadSchedulerClaimRequest{Module: "lead", Threshold: 1, Window: 180 * time.Second,
		Lease: time.Minute, ResourceScope: "lead", SlotCount: 1, Owner: "instance"})
	require.NoError(t, err)
	require.Nil(t, blocked)
	after, err := f.repo.RotationState(f.sys, "lead")
	require.NoError(t, err)
	require.Equal(t, before.ClaimSequence, after.ClaimSequence)
	f.advance(2 * time.Minute)
	next, err := f.repo.ClaimScheduledLead(f.sys, LeadSchedulerClaimRequest{Module: "lead", Threshold: 1, Window: 180 * time.Second,
		Lease: time.Minute, ResourceScope: "lead", SlotCount: 1, Owner: "instance"})
	require.NoError(t, err)
	require.NotNil(t, next)
	require.Greater(t, next.Slot.Generation, first.Slot.Generation)
	require.True(t, errors.Is(f.repo.ReleaseSlot(f.sys, "lead", "lead", first.Slot.SlotNo, first.Slot.LeaseToken), ErrAgentSchedulerLeaseLost))
}
