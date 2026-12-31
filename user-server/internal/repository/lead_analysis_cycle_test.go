package repository

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/pkg/utils"

	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func leadCycleFixture(t *testing.T) (*gorm.DB, context.Context, LeadAnalysisIdentity, LeadAnalysisCycleRepository) {
	t.Helper()
	database := testutil.NewTestDB(t, &model.MessageHub{}, &model.LeadAnalysisScope{}, &model.LeadAnalysisReceipt{}, &model.LeadAnalysisCycle{}, &model.LeadAnalysisEffect{}, &model.LeadMiningJudgement{})
	ctx := tenant.WithTenantID(context.Background(), 7)
	identity := LeadAnalysisIdentity{CanonicalAccountID: 91, GroupCode: "qq", AccountID: "41", Namespace: "platform", ConversationID: "group", IsGroup: true, Module: "lead"}
	return database, ctx, identity, NewLeadAnalysisCycleRepositoryWithDB(database)
}

func leadCycleMessage(t *testing.T, database *gorm.DB, ctx context.Context, id int64) {
	t.Helper()
	hub := &model.MessageHub{ID: uint(id), TenantID: 7, GroupCode: "qq", AccountID: "41", MsgID: fmt.Sprintf("message-%d", id),
		Direction: "inbound", MsgType: "text", Content: "same content", IsGroup: true, GroupID: "group", ConversationID: "group",
		SenderID: "speaker", Visibility: model.VisibilityPublic,
		Extra: model.JSONMap{"account_namespace": "platform", "analysis_eligible": true, "analysis_account_id": "91"}}
	if err := database.WithContext(ctx).Create(hub).Error; err != nil {
		t.Fatal(err)
	}
}

func TestLeadAnalysisCycle_ExactFrozenReceiptsAndStableRetry(t *testing.T) {
	database, ctx, identity, repo := leadCycleFixture(t)
	for _, id := range []int64{100, 200} {
		leadCycleMessage(t, database, ctx, id)
		if err := repo.Register(ctx, identity, id); err != nil {
			t.Fatal(err)
		}
	}
	if err := repo.Register(ctx, identity, 100); err != nil {
		t.Fatal(err)
	}
	first, err := repo.Claim(ctx, identity, 3, time.Second, `{"agent_id":8}`)
	if err != nil || first != nil {
		t.Fatalf("未达阈值却领取: %+v %v", first, err)
	}
	first, err = repo.Claim(ctx, identity, 2, time.Second, `{"agent_id":8}`)
	if err != nil || first == nil || len(first.MessageIDs) != 2 {
		t.Fatalf("领取失败: %+v %v", first, err)
	}
	if other, err := repo.Claim(ctx, identity, 2, time.Second, "{}"); err != nil || other != nil {
		t.Fatalf("租约重复领取: %+v %v", other, err)
	}
	leadCycleMessage(t, database, ctx, 50)
	if err := repo.Register(ctx, identity, 50); err != nil {
		t.Fatal(err)
	}
	if err := repo.Release(ctx, identity, first.CycleID, first.LeaseToken, 0); err != nil {
		t.Fatal(err)
	}
	retry, err := NewLeadAnalysisCycleRepositoryWithDB(database).Claim(ctx, identity, 999, time.Second, `{"agent_id":99}`)
	if err != nil || retry == nil || retry.CycleID != first.CycleID || retry.LeaseToken == first.LeaseToken || len(retry.MessageIDs) != 2 {
		t.Fatalf("重试改变冻结周期: %+v %v", retry, err)
	}
	require.JSONEq(t, first.PolicyJSON, retry.PolicyJSON)
	if err := repo.Complete(ctx, identity, first.CycleID, first.LeaseToken, &model.LeadMiningJudgement{EvidenceComplete: true}, "{}"); !errors.Is(err, ErrLeadAnalysisLeaseLost) {
		t.Fatalf("旧租约发布结果: %v", err)
	}
	judgement := &model.LeadMiningJudgement{JudgementID: retry.CycleID, TenantID: 7, ContextJSON: "{}", ResultJSON: "{}", EvidenceComplete: true}
	if err := repo.Complete(ctx, identity, retry.CycleID, retry.LeaseToken, judgement, "{}"); err != nil {
		t.Fatal(err)
	}
	var receipts []model.LeadAnalysisReceipt
	if err := database.WithContext(ctx).Order("hub_id").Find(&receipts).Error; err != nil {
		t.Fatal(err)
	}
	if len(receipts) != 3 || receipts[0].State != "pending" || receipts[1].State != "consumed" || receipts[2].State != "consumed" {
		t.Fatalf("消费了在途晚提交消息: %+v", receipts)
	}
	next, err := repo.Claim(ctx, identity, 1, time.Second, "{}")
	if err != nil || next == nil || next.CycleID == retry.CycleID || len(next.MessageIDs) != 1 || next.MessageIDs[0] != "50" {
		t.Fatalf("新周期遗漏低ID: %+v %v", next, err)
	}
}

func TestLeadAnalysisCycle_BackgroundWindowScalesWithThreshold(t *testing.T) {
	for _, threshold := range []int{2, 20, 100} {
		t.Run(fmt.Sprint(threshold), func(t *testing.T) {
			database, ctx, identity, repo := leadCycleFixture(t)
			total := int64(threshold + 30)
			for id := int64(1); id <= total; id++ {
				leadCycleMessage(t, database, ctx, id)
			}
			for id := total - int64(threshold) + 1; id <= total; id++ {
				require.NoError(t, repo.Register(ctx, identity, id))
			}
			cycle, err := repo.Claim(ctx, identity, threshold, time.Minute, "{}")
			require.NoError(t, err)
			require.NotNil(t, cycle)
			var snapshot model.LeadAnalysisSnapshot
			require.NoError(t, json.Unmarshal([]byte(cycle.SnapshotJSON), &snapshot))
			background := min(threshold, leadCycleBackgroundMaxMessages)
			require.Len(t, snapshot.Messages, threshold+background)
			require.EqualValues(t, total-int64(threshold)-int64(background)+1, snapshot.Messages[0].ID)
			require.EqualValues(t, total, snapshot.Messages[len(snapshot.Messages)-1].ID)
		})
	}
}

func TestLeadAnalysisCycle_OnlyAuthorizedContextCanFillTheWindow(t *testing.T) {
	for _, group := range []bool{false, true} {
		t.Run(fmt.Sprintf("group=%t", group), func(t *testing.T) {
			database, ctx, identity, repo := leadCycleFixture(t)
			identity.IsGroup = group
			for id := int64(1); id <= 7; id++ {
				leadCycleMessage(t, database, ctx, id)
			}
			hubs := database.WithContext(ctx).Model(&model.MessageHub{}).Where("tenant_id = ?", 7)
			if group {
				require.NoError(t, hubs.Session(&gorm.Session{}).Where("id IN ?", []int{2, 3}).Update("visibility", model.VisibilityMember).Error)
				require.NoError(t, hubs.Session(&gorm.Session{}).Where("id = ?", 2).Update("audience_json", model.JSONStrings{"group"}).Error)
			} else {
				require.NoError(t, hubs.Session(&gorm.Session{}).Updates(map[string]any{"is_group": false, "group_id": "", "visibility": model.VisibilityPrivate}).Error)
				require.NoError(t, hubs.Session(&gorm.Session{}).Where("id = ?", 3).Update("visibility", "unknown").Error)
			}
			require.NoError(t, hubs.Session(&gorm.Session{}).Where("id IN ?", []int{4, 6}).Update("visibility", "unknown").Error)
			require.NoError(t, repo.Register(ctx, identity, 5))
			require.NoError(t, repo.Register(ctx, identity, 7))
			cycle, err := repo.Claim(ctx, identity, 2, time.Minute, "{}")
			require.NoError(t, err)
			require.NotNil(t, cycle)
			var snapshot model.LeadAnalysisSnapshot
			require.NoError(t, json.Unmarshal([]byte(cycle.SnapshotJSON), &snapshot))
			var ids []uint
			for _, message := range snapshot.Messages {
				ids = append(ids, message.ID)
			}
			require.Equal(t, []uint{1, 2, 5, 7}, ids)
			require.Equal(t, model.JSONStrings{"5", "7"}, snapshot.CycleMessageIDs)
		})
	}
}

func TestLeadAnalysisCycle_UnprovenTriggerCannotBeOmitted(t *testing.T) {
	database, ctx, identity, repo := leadCycleFixture(t)
	leadCycleMessage(t, database, ctx, 1)
	require.NoError(t, repo.Register(ctx, identity, 1))
	require.NoError(t, database.WithContext(ctx).Model(&model.MessageHub{}).Where("id = ?", 1).Update("visibility", "unknown").Error)
	cycle, err := repo.Claim(ctx, identity, 1, time.Minute, "{}")
	require.ErrorIs(t, err, ErrLeadAnalysisIdentity)
	require.Nil(t, cycle)
	var receipt model.LeadAnalysisReceipt
	require.NoError(t, database.WithContext(ctx).Where("hub_id = ?", 1).Take(&receipt).Error)
	require.Equal(t, "pending", receipt.State)
}

func TestLeadAnalysisCycle_ConcurrentClaimAndIdentity(t *testing.T) {
	database, ctx, identity, repo := leadCycleFixture(t)
	for id := int64(1); id <= 20; id++ {
		leadCycleMessage(t, database, ctx, id)
		if err := repo.Register(ctx, identity, id); err != nil {
			t.Fatal(err)
		}
	}
	var wg sync.WaitGroup
	var mu sync.Mutex
	var claimed []*model.LeadAnalysisCycle
	for i := 0; i < 8; i++ {
		wg.Add(1)
		utils.SafeGo(ctx, "lead-cycle-claim-test", func(context.Context) {
			defer wg.Done()
			cycle, err := repo.Claim(ctx, identity, 20, time.Minute, "{}")
			if err != nil {
				t.Error(err)
				return
			}
			if cycle != nil {
				mu.Lock()
				claimed = append(claimed, cycle)
				mu.Unlock()
			}
		})
	}
	wg.Wait()
	if len(claimed) != 1 {
		t.Fatalf("并发领取数量=%d", len(claimed))
	}
	if err := repo.Renew(tenant.WithTenantID(ctx, 8), identity, claimed[0].CycleID, claimed[0].LeaseToken, time.Minute); err == nil {
		t.Fatal("跨租户续租成功")
	}
	wrong := identity
	wrong.CanonicalAccountID++
	if err := repo.Renew(ctx, wrong, claimed[0].CycleID, claimed[0].LeaseToken, time.Minute); err == nil {
		t.Fatal("跨账号续租成功")
	}
	if err := repo.Register(ctx, wrong, 1); err == nil {
		t.Fatal("同消息绑定到不同账号")
	}
	if err := repo.Register(context.Background(), identity, 1); err == nil {
		t.Fatal("无租户登记成功")
	}
}

func TestLeadAnalysisCycle_FailedJudgementDoesNotConsume(t *testing.T) {
	database, ctx, identity, repo := leadCycleFixture(t)
	leadCycleMessage(t, database, ctx, 1)
	if err := repo.Register(ctx, identity, 1); err != nil {
		t.Fatal(err)
	}
	cycle, err := repo.Claim(ctx, identity, 1, time.Minute, "{}")
	if err != nil || cycle == nil {
		t.Fatalf("领取失败 %v", err)
	}
	degraded := &model.LeadMiningJudgement{TenantID: 7, JudgementID: cycle.CycleID, Degraded: true, EvidenceComplete: false, ContextJSON: "{}", ResultJSON: "{}"}
	if err := repo.Complete(ctx, identity, cycle.CycleID, cycle.LeaseToken, degraded, "{}"); err == nil {
		t.Fatal("降级判定消费了周期")
	}
	var count int64
	if err := database.WithContext(ctx).Model(&model.LeadAnalysisReceipt{}).Where("state = ?", "frozen").Count(&count).Error; err != nil || count != 1 {
		t.Fatalf("冻结消息丢失: %d %v", count, err)
	}
}

func TestLeadAnalysisCycle_FrozenSnapshotCoversLongCycle(t *testing.T) {
	database, ctx, identity, repo := leadCycleFixture(t)
	for id := int64(1); id <= 145; id++ {
		leadCycleMessage(t, database, ctx, id)
		if id > 20 {
			require.NoError(t, repo.Register(ctx, identity, id))
		}
	}
	cycle, err := repo.Claim(ctx, identity, 125, time.Minute, "{}")
	require.NoError(t, err)
	require.NotNil(t, cycle)
	var snapshot model.LeadAnalysisSnapshot
	require.NoError(t, json.Unmarshal([]byte(cycle.SnapshotJSON), &snapshot))
	require.Len(t, snapshot.Messages, 145)
	require.Len(t, snapshot.CycleMessageIDs, 125)
	require.EqualValues(t, 1, snapshot.Messages[0].ID)
	require.EqualValues(t, 145, snapshot.Messages[144].ID)
	require.NoError(t, database.WithContext(ctx).Model(&model.MessageHub{}).Where("id = ?", 21).Update("content", "changed after freeze").Error)
	require.NoError(t, repo.Release(ctx, identity, cycle.CycleID, cycle.LeaseToken, 0))
	retry, err := repo.Claim(ctx, identity, 1, time.Minute, "{}")
	require.NoError(t, err)
	require.JSONEq(t, cycle.SnapshotJSON, retry.SnapshotJSON)
	require.NotContains(t, retry.SnapshotJSON, "changed after freeze")
}

func TestLeadAnalysisCycle_RecoveryFindsUnregisteredLowID(t *testing.T) {
	database, ctx, identity, repo := leadCycleFixture(t)
	for _, id := range []int64{100, 200} {
		leadCycleMessage(t, database, ctx, id)
		require.NoError(t, repo.Register(ctx, identity, id))
	}
	cycle, err := repo.Claim(ctx, identity, 2, time.Minute, "{}")
	require.NoError(t, err)
	require.NoError(t, repo.Complete(ctx, identity, cycle.CycleID, cycle.LeaseToken, &model.LeadMiningJudgement{EvidenceComplete: true, ContextJSON: "{}", ResultJSON: "{}"}, "{}"))
	leadCycleMessage(t, database, ctx, 50)
	rows, err := repo.Recoverable(ctx, 10)
	require.NoError(t, err)
	require.Len(t, rows, 1)
	require.EqualValues(t, 50, rows[0].ID)
	require.NoError(t, repo.Register(ctx, identity, 50))
	rows, err = repo.Recoverable(tenant.WithTenantID(ctx, 8), 10)
	require.NoError(t, err)
	require.Empty(t, rows)
	_, err = repo.Recoverable(context.Background(), 10)
	require.Error(t, err)
}

func TestLeadAnalysisCycle_SuccessClearsFailureState(t *testing.T) {
	database, ctx, identity, repo := leadCycleFixture(t)
	leadCycleMessage(t, database, ctx, 1)
	require.NoError(t, repo.Register(ctx, identity, 1))
	cycle, err := repo.Claim(ctx, identity, 1, time.Minute, "{}")
	require.NoError(t, err)
	require.NotNil(t, cycle)
	firstFailure := time.Now().Add(-time.Minute).Truncate(time.Microsecond)
	blockDeadline := time.Now().Add(time.Minute).Truncate(time.Microsecond)
	now := time.Now()
	require.NoError(t, repo.ReleaseFailureAt(ctx, identity, cycle.CycleID, cycle.LeaseToken, 0, &firstFailure, &blockDeadline, "upstream_timeout", now))
	time.Sleep(5 * time.Millisecond)
	retry, err := repo.Claim(ctx, identity, 1, time.Minute, "{}")
	require.NoError(t, err)
	require.NotNil(t, retry)
	var before model.LeadAnalysisCycle
	require.NoError(t, database.WithContext(ctx).Where("cycle_id = ?", retry.CycleID).Take(&before).Error)
	require.Equal(t, "upstream_timeout", before.FailureReason)
	require.NotNil(t, before.FirstFailureAt)
	require.NotNil(t, before.BlockDeadline)

	require.NoError(t, repo.Complete(ctx, identity, retry.CycleID, retry.LeaseToken,
		&model.LeadMiningJudgement{Matched: true, EvidenceComplete: true, ContextJSON: "{}", ResultJSON: "{}"}, "{}"))
	var afterComplete model.LeadAnalysisCycle
	require.NoError(t, database.WithContext(ctx).Where("cycle_id = ?", retry.CycleID).Take(&afterComplete).Error)
	require.Equal(t, "effects_pending", afterComplete.Status)
	require.Empty(t, afterComplete.FailureReason)
	require.Nil(t, afterComplete.FirstFailureAt)
	require.Nil(t, afterComplete.BlockDeadline)

	require.NoError(t, repo.ApplyEffect(ctx, identity, retry.CycleID, "archive", func(effectCtx context.Context) error {
		return dbFromCtx(effectCtx).Model(&model.MessageHub{}).Where("tenant_id = ? AND id = ?", 7, 1).Update("content", "archived").Error
	}))
	require.NoError(t, database.WithContext(ctx).Model(&model.LeadAnalysisCycle{}).Where("cycle_id = ?", retry.CycleID).
		Updates(map[string]any{"failure_reason": "retry_noise", "first_failure_at": firstFailure, "block_deadline": blockDeadline}).Error)
	require.NoError(t, repo.FinishEffects(ctx, identity, retry.CycleID, []string{"archive"}))
	var afterFinish model.LeadAnalysisCycle
	require.NoError(t, database.WithContext(ctx).Where("cycle_id = ?", retry.CycleID).Take(&afterFinish).Error)
	require.Equal(t, "completed", afterFinish.Status)
	require.Empty(t, afterFinish.FailureReason)
	require.Nil(t, afterFinish.FirstFailureAt)
	require.Nil(t, afterFinish.BlockDeadline)
}

func TestLeadAnalysisCycle_EffectsCheckpointRetriesWithoutRepeating(t *testing.T) {
	database, ctx, identity, repo := leadCycleFixture(t)
	leadCycleMessage(t, database, ctx, 1)
	require.NoError(t, repo.Register(ctx, identity, 1))
	cycle, err := repo.Claim(ctx, identity, 1, time.Minute, "{}")
	require.NoError(t, err)
	require.NoError(t, repo.Complete(ctx, identity, cycle.CycleID, cycle.LeaseToken, &model.LeadMiningJudgement{Matched: true, EvidenceComplete: true, ContextJSON: "{}", ResultJSON: "{}"}, "{}"))
	failure := errors.New("business write unavailable")
	require.ErrorIs(t, repo.ApplyEffect(ctx, identity, cycle.CycleID, "archive", func(context.Context) error { return failure }), failure)
	calls := 0
	require.NoError(t, repo.ApplyEffect(ctx, identity, cycle.CycleID, "archive", func(effectCtx context.Context) error {
		calls++
		return dbFromCtx(effectCtx).Model(&model.MessageHub{}).Where("tenant_id = ? AND id = ?", 7, 1).Update("content", "archived").Error
	}))
	require.NoError(t, repo.ApplyEffect(ctx, identity, cycle.CycleID, "archive", func(context.Context) error { calls++; return nil }))
	require.Equal(t, 1, calls)
	require.NoError(t, repo.FinishEffects(ctx, identity, cycle.CycleID, []string{"archive"}))
	var stored model.LeadAnalysisCycle
	require.NoError(t, database.WithContext(ctx).First(&stored, "cycle_id = ?", cycle.CycleID).Error)
	require.Equal(t, "completed", stored.Status)
}

func TestLeadAnalysisCycle_SnapshotIncludesInterveningConversation(t *testing.T) {
	database, ctx, identity, repo := leadCycleFixture(t)
	for _, id := range []int64{10, 20, 30, 40, 50} {
		leadCycleMessage(t, database, ctx, id)
	}
	require.NoError(t, database.WithContext(ctx).Model(&model.MessageHub{}).Where("id = ?", 20).Updates(map[string]any{"direction": "outbound", "content": "previous answer"}).Error)
	require.NoError(t, database.WithContext(ctx).Model(&model.MessageHub{}).Where("id = ?", 30).Updates(map[string]any{"conversation_id": "other-member", "content": "another group member"}).Error)
	require.NoError(t, database.WithContext(ctx).Model(&model.MessageHub{}).Where("id = ?", 40).Update("extra", model.JSONMap{"account_namespace": "channel"}).Error)
	leadCycleMessage(t, database, ctx, 25)
	require.NoError(t, database.WithContext(ctx).Model(&model.MessageHub{}).Where("id = ?", 25).Update("sender_id", "bad\u0011sender").Error)
	leadCycleMessage(t, database, ctx, 35)
	require.NoError(t, database.WithContext(ctx).Model(&model.MessageHub{}).Where("id = ?", 35).Update("sender_id", " padded ").Error)
	for _, id := range []int64{10, 50} {
		require.NoError(t, repo.Register(ctx, identity, id))
	}
	cycle, err := repo.Claim(ctx, identity, 2, time.Minute, "{}")
	require.NoError(t, err)
	var snapshot model.LeadAnalysisSnapshot
	require.NoError(t, json.Unmarshal([]byte(cycle.SnapshotJSON), &snapshot))
	var ids []uint
	for _, message := range snapshot.Messages {
		ids = append(ids, message.ID)
	}
	require.Equal(t, []uint{10, 20, 30, 50}, ids)
	require.Equal(t, model.JSONStrings{"10", "50"}, snapshot.CycleMessageIDs)
}

func TestLeadAnalysisCycle_RegisterRequiresCanonicalAccountMarker(t *testing.T) {
	database, ctx, identity, repo := leadCycleFixture(t)
	leadCycleMessage(t, database, ctx, 1)
	require.NoError(t, database.WithContext(ctx).Model(&model.MessageHub{}).Where("id = ?", 1).Update("extra", model.JSONMap{"account_namespace": "platform", "analysis_eligible": true, "analysis_account_id": "92"}).Error)
	require.ErrorIs(t, repo.Register(ctx, identity, 1), ErrLeadAnalysisIdentity)
}

func TestLeadAnalysisCycle_RecoveryPaginationDoesNotStarveLaterScopes(t *testing.T) {
	database, ctx, identity, repo := leadCycleFixture(t)
	paged, ok := repo.(interface {
		RecoveryTenants(context.Context, uint, int) ([]uint, error)
		RecoverableAfter(context.Context, uint, int) ([]model.MessageHub, error)
	})
	require.True(t, ok, "recovery must paginate both tenants and messages")
	for _, id := range []int64{10, 20, 30} {
		leadCycleMessage(t, database, ctx, id)
		require.NoError(t, repo.Register(ctx, identity, id))
	}
	rows, err := paged.RecoverableAfter(ctx, 0, 2)
	require.NoError(t, err)
	require.Len(t, rows, 2)
	rows, err = paged.RecoverableAfter(ctx, rows[1].ID, 2)
	require.NoError(t, err)
	require.Len(t, rows, 1)
	require.EqualValues(t, 30, rows[0].ID)
	leadCycleMessage(t, database, ctx, 5)
	rows, err = paged.RecoverableAfter(ctx, 30, 2)
	require.NoError(t, err)
	require.Empty(t, rows)
	rows, err = paged.RecoverableAfter(ctx, 0, 2)
	require.NoError(t, err)
	require.EqualValues(t, 5, rows[0].ID)
	tenant8 := tenant.WithTenantID(ctx, 8)
	require.NoError(t, database.WithContext(tenant8).Create(&model.MessageHub{TenantID: 8, GroupCode: "qq", AccountID: "41", MsgID: "tenant8", SenderID: "tenant8", Direction: "inbound", Content: "pending", Extra: model.JSONMap{"analysis_eligible": true}}).Error)
	system := tenant.WithSystemScope(context.Background())
	ids, err := paged.RecoveryTenants(system, 0, 1)
	require.NoError(t, err)
	require.Equal(t, []uint{7}, ids)
	ids, err = paged.RecoveryTenants(system, 7, 1)
	require.NoError(t, err)
	require.Equal(t, []uint{8}, ids)
	_, err = paged.RecoveryTenants(ctx, 0, 10)
	require.Error(t, err)
	_, err = paged.RecoverableAfter(system, 0, 10)
	require.Error(t, err)
}

func TestLeadAnalysisCycle_RecoveryHonorsCycleBackoff(t *testing.T) {
	database, ctx, identity, repo := leadCycleFixture(t)
	paged, ok := repo.(interface {
		RecoveryCeiling(context.Context) (uint, error)
		RecoveryPage(context.Context, uint, uint, int) ([]model.MessageHub, error)
	})
	require.True(t, ok)
	leadCycleMessage(t, database, ctx, 10)
	require.NoError(t, repo.Register(ctx, identity, 10))
	cycle, err := repo.Claim(ctx, identity, 1, time.Minute, `{"agent_id":8}`)
	require.NoError(t, err)
	require.NotNil(t, cycle)
	require.NoError(t, repo.Release(ctx, identity, cycle.CycleID, cycle.LeaseToken, time.Hour))
	system := tenant.WithSystemScope(context.Background())
	ceiling, err := paged.RecoveryCeiling(system)
	require.NoError(t, err)
	rows, err := paged.RecoveryPage(system, 0, ceiling, 10)
	require.NoError(t, err)
	require.Empty(t, rows, "退避中的待重试回执不得被恢复扫描再次入队")
	require.NoError(t, database.WithContext(ctx).Model(&model.LeadAnalysisCycle{}).
		Where("cycle_id = ?", cycle.CycleID).Update("due_at", time.Now().Add(-time.Second)).Error)
	rows, err = paged.RecoveryPage(system, 0, ceiling, 10)
	require.NoError(t, err)
	require.Len(t, rows, 1)
	require.EqualValues(t, 10, rows[0].ID)
}

func TestLeadAnalysisCycle_RecoveryPassFreezesUpperBound(t *testing.T) {
	database, ctx, _, repo := leadCycleFixture(t)
	paged, ok := repo.(interface {
		RecoveryCeiling(context.Context) (uint, error)
		RecoveryPage(context.Context, uint, uint, int) ([]model.MessageHub, error)
	})
	require.True(t, ok, "recovery must bound each pass across tenants")
	for _, id := range []int64{10, 20, 30} {
		leadCycleMessage(t, database, ctx, id)
	}
	system := tenant.WithSystemScope(context.Background())
	ceiling, err := paged.RecoveryCeiling(system)
	require.NoError(t, err)
	require.EqualValues(t, 30, ceiling)
	leadCycleMessage(t, database, ctx, 40)
	rows, err := paged.RecoveryPage(system, 0, ceiling, 2)
	require.NoError(t, err)
	require.Len(t, rows, 2)
	rows, err = paged.RecoveryPage(system, rows[1].ID, ceiling, 2)
	require.NoError(t, err)
	require.Len(t, rows, 1)
	require.EqualValues(t, 30, rows[0].ID)
	leadCycleMessage(t, database, ctx, 5)
	rows, err = paged.RecoveryPage(system, 30, ceiling, 2)
	require.NoError(t, err)
	require.Empty(t, rows)
	rows, err = paged.RecoveryPage(system, 0, 40, 2)
	require.NoError(t, err)
	require.EqualValues(t, 5, rows[0].ID)
	_, err = paged.RecoveryCeiling(ctx)
	require.ErrorIs(t, err, ErrLeadAnalysisIdentity)
	_, err = paged.RecoveryPage(ctx, 0, 40, 2)
	require.ErrorIs(t, err, ErrLeadAnalysisIdentity)
}

func TestLeadAnalysisCycle_RecoveryLatestFeedsNewestFirst(t *testing.T) {
	database, ctx, identity, repo := leadCycleFixture(t)
	for _, id := range []int64{100, 200, 300, 400} {
		leadCycleMessage(t, database, ctx, id)
		require.NoError(t, repo.Register(ctx, identity, id))
	}
	system := tenant.WithSystemScope(context.Background())
	latest, err := repo.RecoveryLatest(system, 2)
	require.NoError(t, err)
	require.Len(t, latest, 2)
	if latest[0].ID != 400 || latest[1].ID != 300 {
		t.Fatalf("最新优先必须是 400、300，实际 %d、%d", latest[0].ID, latest[1].ID)
	}
	oldest, err := repo.RecoveryPage(system, 0, 400, 2)
	require.NoError(t, err)
	require.Len(t, oldest, 2)
	if oldest[0].ID != 100 {
		t.Fatalf("回填路径必须从最老开始，实际 %d", oldest[0].ID)
	}
}

func TestLeadAnalysisCycle_RecoverySkipsPendingScopesBelowThreshold(t *testing.T) {
	database, ctx, identity, repo := leadCycleFixture(t)
	for _, id := range []int64{1, 2} {
		leadCycleMessage(t, database, ctx, id)
		require.NoError(t, repo.Register(ctx, identity, id))
	}
	system := tenant.WithSystemScope(context.Background())
	latest, err := repo.RecoveryLatest(system, 10)
	require.NoError(t, err)
	require.Empty(t, latest)
	leadCycleMessage(t, database, ctx, 3)
	require.NoError(t, repo.Register(ctx, identity, 3))
	latest, err = repo.RecoveryLatest(system, 10)
	require.NoError(t, err)
	require.Len(t, latest, 3)
}

func TestLeadAnalysisCycle_RecoverySkipsMessagesOutsideAnalysisWindow(t *testing.T) {
	database, ctx, identity, repo := leadCycleFixture(t)
	leadCycleMessage(t, database, ctx, 10)
	leadCycleMessage(t, database, ctx, 20)
	leadCycleMessage(t, database, ctx, 30)
	require.NoError(t, repo.Register(ctx, identity, 10))
	require.NoError(t, database.WithContext(ctx).Model(&model.MessageHub{}).Where("id = ?", 10).
		Update("created_at", time.Now().Add(-leadRecoveryWindow-time.Hour)).Error)
	require.NoError(t, database.WithContext(ctx).Model(&model.MessageHub{}).Where("id = ?", 30).
		Update("created_at", time.Now().Add(-leadMissingReceiptLookback-time.Hour)).Error)
	system := tenant.WithSystemScope(context.Background())
	latest, err := repo.RecoveryLatest(system, 10)
	require.NoError(t, err)
	require.Len(t, latest, 1)
	require.EqualValues(t, 20, latest[0].ID)
	recoverable, err := repo.Recoverable(ctx, 10)
	require.NoError(t, err)
	require.Len(t, recoverable, 1)
	require.EqualValues(t, 20, recoverable[0].ID)
	paged, ok := repo.(interface {
		RecoveryCeiling(context.Context) (uint, error)
		RecoveryPage(context.Context, uint, uint, int) ([]model.MessageHub, error)
	})
	require.True(t, ok)
	ceiling, err := paged.RecoveryCeiling(system)
	require.NoError(t, err)
	page, err := paged.RecoveryPage(system, 0, ceiling, 10)
	require.NoError(t, err)
	require.Len(t, page, 1)
	require.EqualValues(t, 20, page[0].ID)
}
