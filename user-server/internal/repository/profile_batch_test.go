package repository

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"testing"
	"time"

	"gorm.io/gorm"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
)

func profileBatchTestDatabase(t *testing.T) *gorm.DB {
	t.Helper()
	previous := tenant.CurrentMode()
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() { tenant.SetMode(previous) })
	return testutil.NewTestDB(t,
		&model.MessageHub{},
		&model.CustomerProfileTask{},
		&model.ProfileSubjectProgress{},
		&model.ProfileBatch{},
		&model.ProfileBatchMember{},
		&model.ProfileEvidencePolicy{},
		&model.ProfileTagReceipt{},
		&model.ProfileTagEvidence{},
		&model.ProfileTagSuggestion{},
		&model.ProfileTagVocabulary{},
		&model.Customer{},
		&model.CustomerTagAssignment{},
		&model.ChannelAccount{},
	)
}

func profileBatchTestContext(tenantID uint) context.Context {
	return tenant.OnlyTenant(context.Background(), tenantID)
}

func profileBatchTestTask(t *testing.T, database *gorm.DB, ctx context.Context, task model.CustomerProfileTask) model.CustomerProfileTask {
	t.Helper()
	if task.SessionKey == "" {
		task.SessionKey = task.SubjectKey
	}
	if task.GroupCode == "" {
		task.GroupCode = "qq"
	}
	if task.AccountRef == "" {
		task.AccountRef = "41"
	}
	if task.Partition == "" {
		task.Partition = "fresh"
	}
	if task.Status == "" {
		task.Status = model.CustomerProfileTaskPending
	}
	if err := database.WithContext(ctx).Create(&task).Error; err != nil {
		t.Fatalf("create task hub=%d: %v", task.HubID, err)
	}
	return task
}

func TestProfileBatchRepositoryEnforcesThreeLayerSlotsAcrossInstances(t *testing.T) {
	database := profileBatchTestDatabase(t)
	ctx := profileBatchTestContext(41)
	now := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)
	received := now.Add(-2 * time.Minute)
	hubID := uint(1)
	for groupIndex := range 12 {
		groupID := fmt.Sprintf("group-%d", groupIndex)
		for senderIndex := range 3 {
			sender := fmt.Sprintf("sender-%d-%d", groupIndex, senderIndex)
			subject := fmt.Sprintf("subject-%d-%d", groupIndex, senderIndex)
			profileBatchTestTask(t, database, ctx, model.CustomerProfileTask{
				TenantID: 41, HubID: hubID, SubjectKey: subject, SessionKey: subject,
				IsGroup: true, GroupID: groupID, ConversationID: "thread-" + sender, SenderID: sender,
				NextAttemptAt: received, ReceivedAt: &received, CreatedAt: received,
			})
			hubID++
		}
	}
	repoOne := NewProfileBatchRepositoryWithDB(database)
	repoTwo := NewProfileBatchRepositoryWithDB(database)
	limits := model.ProfileBatchLimits{Total: 8, PerGroup: 2}
	claims, err := repoOne.ClaimBatchDue(ctx, now, 10*time.Minute, limits, 100)
	if err != nil {
		t.Fatalf("claim due: %v", err)
	}
	if len(claims) != 8 {
		t.Fatalf("total slots must cap at 8, got %d", len(claims))
	}
	groupCounts := map[string]int{}
	subjects := map[string]int{}
	for _, claim := range claims {
		groupCounts[claim.Batch.GroupID]++
		subjects[claim.Batch.SubjectKey]++
		if claim.Batch.ClaimToken == "" || claim.Batch.Generation == 0 || claim.Batch.LeaseUntil == nil {
			t.Fatalf("claimed batch must carry token, generation and lease: %+v", claim.Batch)
		}
	}
	for group, count := range groupCounts {
		if count > 2 {
			t.Fatalf("group %s has %d active batches, want <=2", group, count)
		}
	}
	for subject, count := range subjects {
		if count > 1 {
			t.Fatalf("subject %s has %d active batches, want <=1", subject, count)
		}
	}
	secondClaims, err := repoTwo.ClaimBatchDue(ctx, now, 10*time.Minute, limits, 100)
	if err != nil || len(secondClaims) != 0 {
		t.Fatalf("second instance must not exceed total slots, claims=%d err=%v", len(secondClaims), err)
	}
	if err := repoOne.CompleteLegacyBatch(ctx, claims[0].Batch, claims[0].Members, now); err != nil {
		t.Fatalf("complete legacy batch: %v", err)
	}
	followup, err := repoTwo.ClaimBatchDue(ctx, now, 10*time.Minute, limits, 100)
	if err != nil || len(followup) != 1 {
		t.Fatalf("released slot must admit one batch, claims=%d err=%v", len(followup), err)
	}
	var activeTotal int64
	if err := database.WithContext(ctx).Model(&model.ProfileBatch{}).Where("tenant_id = ? AND status = ? AND lease_until > ?", 41, model.ProfileBatchStatusProcessing, now).Count(&activeTotal).Error; err != nil || activeTotal != 8 {
		t.Fatalf("active total must stay 8, got %d err=%v", activeTotal, err)
	}
	var activeGroups []struct {
		GroupID string
		Count   int64
	}
	if err := database.WithContext(ctx).Model(&model.ProfileBatch{}).
		Select("group_id, COUNT(*) AS count").
		Where("tenant_id = ? AND status = ? AND lease_until > ?", 41, model.ProfileBatchStatusProcessing, now).
		Group("group_id").Scan(&activeGroups).Error; err != nil {
		t.Fatal(err)
	}
	for _, row := range activeGroups {
		if row.Count > 2 {
			t.Fatalf("group %s exceeds per-group slots: %d", row.GroupID, row.Count)
		}
	}
}

func TestProfileBatchRepositoryClaimHubAndClaimDueCompeteForSameFrozenBatch(t *testing.T) {
	database := profileBatchTestDatabase(t)
	ctx := profileBatchTestContext(42)
	now := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)
	received := now.Add(-2 * time.Minute)
	for hubID := uint(1); hubID <= 3; hubID++ {
		profileBatchTestTask(t, database, ctx, model.CustomerProfileTask{
			TenantID: 42, HubID: hubID, SubjectKey: "group-subject", IsGroup: true,
			GroupID: "g1", ConversationID: "room", SenderID: "甲",
			NextAttemptAt: received, ReceivedAt: &received, CreatedAt: received,
		})
	}
	repoHub := NewProfileBatchRepositoryWithDB(database)
	repoDue := NewProfileBatchRepositoryWithDB(database)
	limits := model.ProfileBatchLimits{Total: 1, PerGroup: 2}
	type claimResult struct {
		claim *model.ProfileBatchClaim
		err   error
	}
	results := make(chan claimResult, 2)
	go func() {
		claim, err := repoHub.ClaimBatchHub(ctx, 3, now, 10*time.Minute, limits)
		results <- claimResult{claim: claim, err: err}
	}()
	go func() {
		claims, err := repoDue.ClaimBatchDue(ctx, now, 10*time.Minute, limits, 20)
		var claim *model.ProfileBatchClaim
		if len(claims) > 0 {
			claim = claims[0]
		}
		results <- claimResult{claim: claim, err: err}
	}()
	winners := 0
	var winner *model.ProfileBatchClaim
	for range 2 {
		result := <-results
		if result.err != nil {
			t.Fatalf("claim err: %v", result.err)
		}
		if result.claim != nil {
			winners++
			winner = result.claim
		}
	}
	if winners != 1 || winner == nil {
		t.Fatalf("exactly one claimer may win the batch, winners=%d", winners)
	}
	if len(winner.Members) != 3 || winner.Members[0].HubID != 1 || winner.Members[1].HubID != 2 || winner.Members[2].HubID != 3 {
		t.Fatalf("frozen batch members must be identical ordered set, got %+v", winner.Members)
	}
	var stored model.ProfileBatch
	if err := database.WithContext(ctx).Where("tenant_id = ? AND id = ?", 42, winner.Batch.ID).First(&stored).Error; err != nil {
		t.Fatal(err)
	}
	if stored.ClaimToken != winner.Batch.ClaimToken || stored.Generation != 1 || stored.MemberCount != 3 {
		t.Fatalf("only one valid token may exist, stored=%+v", stored)
	}
}

func TestProfileBatchRepositorySealsGroupWindowByTimeAndCount(t *testing.T) {
	database := profileBatchTestDatabase(t)
	limits := model.ProfileBatchLimits{Total: 8, PerGroup: 2}
	repo := NewProfileBatchRepositoryWithDB(database)

	t.Run("group window", func(t *testing.T) {
		ctx := profileBatchTestContext(51)
		now := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)
		base := now.Add(-2 * time.Minute)
		for index, spec := range []struct {
			hubID    uint
			sender   string
			received time.Time
		}{
			{1, "甲", base}, {2, "甲", base.Add(30 * time.Second)}, {3, "甲", base.Add(31 * time.Second)}, {4, "乙", base.Add(10 * time.Second)},
		} {
			_ = index
			received := spec.received
			subject := "subject-" + spec.sender
			profileBatchTestTask(t, database, ctx, model.CustomerProfileTask{
				TenantID: 51, HubID: spec.hubID, SubjectKey: subject, IsGroup: true,
				GroupID: "g51", ConversationID: "room", SenderID: spec.sender,
				NextAttemptAt: base, ReceivedAt: &received, CreatedAt: received,
			})
		}
		claims, err := repo.ClaimBatchDue(ctx, now, 10*time.Minute, limits, 20)
		if err != nil {
			t.Fatal(err)
		}
		if len(claims) != 2 {
			t.Fatalf("expect 甲 first batch and 乙 batch, got %d", len(claims))
		}
		var firstBatch *model.ProfileBatchClaim
		for _, claim := range claims {
			if claim.Batch.SubjectKey == "subject-甲" {
				firstBatch = claim
				if len(claim.Members) != 2 || claim.Members[0].HubID != 1 || claim.Members[1].HubID != 2 {
					t.Fatalf("甲 must freeze received_at <= first+30s, got %+v", claim.Members)
				}
			}
			if claim.Batch.SubjectKey == "subject-乙" && (len(claim.Members) != 1 || claim.Members[0].HubID != 4) {
				t.Fatalf("乙 must form independent batch, got %+v", claim.Members)
			}
		}
		if firstBatch == nil {
			t.Fatal("missing 甲 batch")
		}
		if err := repo.CompleteLegacyBatch(ctx, firstBatch.Batch, firstBatch.Members, now); err != nil {
			t.Fatal(err)
		}
		nextClaims, err := repo.ClaimBatchDue(ctx, now, 10*time.Minute, limits, 20)
		if err != nil || len(nextClaims) != 1 || len(nextClaims[0].Members) != 1 || nextClaims[0].Members[0].HubID != 3 {
			t.Fatalf("甲 third message must form next batch, claims=%+v err=%v", nextClaims, err)
		}
	})

	t.Run("twenty one same second", func(t *testing.T) {
		ctx := profileBatchTestContext(52)
		now := time.Date(2026, 12, 15, 11, 0, 0, 0, time.UTC)
		for hubID := uint(1); hubID <= 21; hubID++ {
			received := now
			profileBatchTestTask(t, database, ctx, model.CustomerProfileTask{
				TenantID: 52, HubID: hubID, SubjectKey: "same-second", IsGroup: true,
				GroupID: "g52", ConversationID: "room", SenderID: "甲",
				NextAttemptAt: now, ReceivedAt: &received, CreatedAt: received,
			})
		}
		claims, err := repo.ClaimBatchDue(ctx, now, 10*time.Minute, limits, 50)
		if err != nil || len(claims) != 1 {
			t.Fatalf("twenty messages must seal immediately, claims=%d err=%v", len(claims), err)
		}
		if claims[0].Batch.MemberCount != 20 || claims[0].Members[19].HubID != 20 {
			t.Fatalf("first batch must take first 20 hubs in order, batch=%+v", claims[0].Batch)
		}
		if second, err := repo.ClaimBatchDue(ctx, now, 10*time.Minute, limits, 50); err != nil || len(second) != 0 {
			t.Fatalf("second batch must wait previous settlement, claims=%d err=%v", len(second), err)
		}
		if err := repo.CompleteLegacyBatch(ctx, claims[0].Batch, claims[0].Members, now); err != nil {
			t.Fatal(err)
		}
		if waiting, err := repo.ClaimBatchDue(ctx, now, 10*time.Minute, limits, 50); err != nil || len(waiting) != 0 {
			t.Fatalf("remaining single message must still wait window, claims=%d err=%v", len(waiting), err)
		}
		remaining, err := repo.ClaimBatchDue(ctx, now.Add(30*time.Second), 10*time.Minute, limits, 50)
		if err != nil || len(remaining) != 1 || len(remaining[0].Members) != 1 || remaining[0].Members[0].HubID != 21 {
			t.Fatalf("remaining message must become one batch after window, claims=%+v err=%v", remaining, err)
		}
	})

	t.Run("private messages one per batch", func(t *testing.T) {
		ctx := profileBatchTestContext(53)
		now := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
		received := now.Add(-time.Minute)
		for hubID := uint(1); hubID <= 2; hubID++ {
			profileBatchTestTask(t, database, ctx, model.CustomerProfileTask{
				TenantID: 53, HubID: hubID, SubjectKey: "private-subject", IsGroup: false,
				ConversationID: "private-room", SenderID: "甲",
				NextAttemptAt: received, ReceivedAt: &received, CreatedAt: received,
			})
		}
		first, err := repo.ClaimBatchDue(ctx, now, 10*time.Minute, limits, 20)
		if err != nil || len(first) != 1 || len(first[0].Members) != 1 || first[0].Members[0].HubID != 1 {
			t.Fatalf("private first batch must have one member, claims=%+v err=%v", first, err)
		}
		if again, err := repo.ClaimBatchDue(ctx, now, 10*time.Minute, limits, 20); err != nil || len(again) != 0 {
			t.Fatalf("same subject must wait first batch, claims=%d err=%v", len(again), err)
		}
		if err := repo.CompleteLegacyBatch(ctx, first[0].Batch, first[0].Members, now); err != nil {
			t.Fatal(err)
		}
		second, err := repo.ClaimBatchDue(ctx, now, 10*time.Minute, limits, 20)
		if err != nil || len(second) != 1 || len(second[0].Members) != 1 || second[0].Members[0].HubID != 2 {
			t.Fatalf("private second batch must have one member, claims=%+v err=%v", second, err)
		}
	})

	t.Run("partition and policy version do not mix", func(t *testing.T) {
		ctx := profileBatchTestContext(54)
		now := time.Date(2026, 12, 15, 13, 0, 0, 0, time.UTC)
		received := now.Add(-2 * time.Minute)
		specs := []struct {
			hubID     uint
			partition string
			version   uint
		}{{1, "fresh", 2}, {2, "fresh", 3}, {3, "history", 2}, {4, "fresh", 2}}
		for _, spec := range specs {
			profileBatchTestTask(t, database, ctx, model.CustomerProfileTask{
				TenantID: 54, HubID: spec.hubID, SubjectKey: "shared-subject", IsGroup: true,
				GroupID: "g54", ConversationID: "room", SenderID: "甲",
				Partition: spec.partition, PolicyVersion: spec.version,
				NextAttemptAt: received, ReceivedAt: &received, CreatedAt: received,
			})
		}
		claims, err := repo.ClaimBatchDue(ctx, now, 10*time.Minute, limits, 20)
		if err != nil || len(claims) != 1 {
			t.Fatalf("expect one batch, claims=%d err=%v", len(claims), err)
		}
		if len(claims[0].Members) != 2 || claims[0].Members[0].HubID != 1 || claims[0].Members[1].HubID != 4 {
			t.Fatalf("batch must only share partition and policy version, members=%+v", claims[0].Members)
		}
	})
}

func profileBatchTestHub(t *testing.T, database *gorm.DB, hub model.MessageHub) model.MessageHub {
	t.Helper()
	if hub.GroupCode == "" {
		hub.GroupCode = "qq"
	}
	if hub.AccountID == "" {
		hub.AccountID = "41"
	}
	if hub.MsgType == "" {
		hub.MsgType = model.MsgTypeText
	}
	if hub.Direction == "" {
		hub.Direction = "inbound"
	}
	if hub.Visibility == "" {
		hub.Visibility = model.VisibilityPublic
	}
	if hub.Extra == nil {
		hub.Extra = model.JSONMap{"account_namespace": "channel"}
	}
	if err := database.WithContext(context.Background()).Create(&hub).Error; err != nil {
		t.Fatalf("create hub %d: %v", hub.ID, err)
	}
	return hub
}

func profileBatchTestValidatedMember(hub model.MessageHub, triggerID uint, tagName, category string, confidence float64, hash string) model.ProfileBatchMemberResult {
	checksum := sha256.Sum256([]byte(hub.Content))
	hash = fmt.Sprintf("%x", checksum[:])
	return model.ProfileBatchMemberResult{
		Outcome: "supported", ResultCode: "supported", EffectStatus: "none",
		Items:             []model.ProfileBatchTagItem{{Name: tagName, Category: category, Confidence: confidence, EvidenceHubIDs: []uint{triggerID}}},
		EvidenceHashes:    map[string]string{fmt.Sprint(triggerID): hash},
		VocabularyVersion: 1, InputDigest: "digest", RequestedModel: "preferred", Model: "selected",
	}
}

func profileBatchTestCommitInput(t *testing.T, claim *model.ProfileBatchClaim, hub model.MessageHub, result model.ProfileBatchMemberResult, tenantID uint) ProfileBatchCommitInput {
	t.Helper()
	member := claim.Members[0]
	encoded, err := json.Marshal(result)
	if err != nil {
		t.Fatal(err)
	}
	member.State = model.ProfileBatchMemberValidated
	member.ResultCode = result.ResultCode
	member.EffectStatus = result.EffectStatus
	member.ResultJSON = string(encoded)
	member.InputDigest = result.InputDigest
	member.ProcessedAt = &claim.Batch.CreatedAt
	return ProfileBatchCommitInput{
		Batch: claim.Batch, AccountID: 41, AgentID: 1, Members: []model.ProfileBatchMember{member},
		Customers: map[uint]*model.Customer{hub.ID: {TenantID: tenantID, Name: "甲", UnifiedID: "qq:甲"}},
	}
}

func TestProfileBatchRepositoryCommitIsAtomicAndRejectsLostToken(t *testing.T) {
	database := profileBatchTestDatabase(t)
	ctx := profileBatchTestContext(61)
	base := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)
	hub := profileBatchTestHub(t, database, model.MessageHub{
		ID: 101, TenantID: 61, MsgID: "pb-61-101", SenderID: "甲", SenderName: "甲",
		IsGroup: true, GroupID: "g61", ConversationID: "room", Visibility: model.VisibilityPublic,
		Content: "想学游泳，求推荐课程", CreatedAt: base, SentAt: base, UpdatedAt: base,
	})
	if err := database.WithContext(ctx).Create(&model.ProfileTagVocabulary{
		TenantID: 61, GroupCode: "qq", AccountID: 41, Version: 1, Name: "游泳意向",
		Category: "interest", Synonyms: model.JSONStrings{}, CreatedAt: base.Add(-time.Hour),
	}).Error; err != nil {
		t.Fatal(err)
	}
	received := base
	profileBatchTestTask(t, database, ctx, model.CustomerProfileTask{
		TenantID: 61, HubID: 101, SubjectKey: "stream-61", IsGroup: true,
		GroupID: "g61", ConversationID: "room", SenderID: "甲",
		NextAttemptAt: base, ReceivedAt: &received, CreatedAt: base,
	})
	repo := NewProfileBatchRepositoryWithDB(database)
	limits := model.ProfileBatchLimits{Total: 8, PerGroup: 2}
	claimTime := base.Add(1800 * time.Second)
	claims, err := repo.ClaimBatchDue(ctx, claimTime, 10*time.Minute, limits, 20)
	if err != nil || len(claims) != 1 {
		t.Fatalf("claim for commit: claims=%d err=%v", len(claims), err)
	}
	result := profileBatchTestValidatedMember(hub, 101, "游泳意向", "interest", 0.9, "")
	input := profileBatchTestCommitInput(t, claims[0], hub, result, 61)
	badInput := input
	badBatch := *input.Batch
	badBatch.ClaimToken = "stale-token"
	badInput.Batch = &badBatch
	if err := repo.CommitProfileBatch(ctx, badInput, claimTime); !errors.Is(err, ErrProfileBatchClaimLost) {
		t.Fatalf("stale token must be rejected, got %v", err)
	}
	assertEmpty := func(stage string) {
		t.Helper()
		var customerCount, assignmentCount, evidenceCount, receiptCount, progressCount int64
		if err := database.WithContext(ctx).Model(&model.Customer{}).Where("tenant_id = ?", 61).Count(&customerCount).Error; err != nil {
			t.Fatal(err)
		}
		if err := database.WithContext(ctx).Model(&model.CustomerTagAssignment{}).Where("tenant_id = ?", 61).Count(&assignmentCount).Error; err != nil {
			t.Fatal(err)
		}
		if err := database.WithContext(ctx).Model(&model.ProfileTagEvidence{}).Where("tenant_id = ?", 61).Count(&evidenceCount).Error; err != nil {
			t.Fatal(err)
		}
		if err := database.WithContext(ctx).Model(&model.ProfileTagReceipt{}).Where("tenant_id = ?", 61).Count(&receiptCount).Error; err != nil {
			t.Fatal(err)
		}
		if err := database.WithContext(ctx).Model(&model.ProfileSubjectProgress{}).Where("tenant_id = ?", 61).Count(&progressCount).Error; err != nil {
			t.Fatal(err)
		}
		if customerCount != 0 || assignmentCount != 0 || evidenceCount != 0 || receiptCount != 0 || progressCount != 0 {
			t.Fatalf("%s wrote partial projections: customer=%d assignment=%d evidence=%d receipt=%d progress=%d",
				stage, customerCount, assignmentCount, evidenceCount, receiptCount, progressCount)
		}
		var task model.CustomerProfileTask
		if err := database.WithContext(ctx).Where("tenant_id = ? AND hub_id = ?", 61, 101).First(&task).Error; err != nil || task.Status != model.CustomerProfileTaskProcessing {
			t.Fatalf("%s changed task status: %+v err=%v", stage, task, err)
		}
	}
	assertEmpty("stale token")
	repo.commitHook = func(*gorm.DB) error { return errors.New("injected after first evidence write") }
	commitTime := claimTime.Add(time.Second)
	if err := repo.CommitProfileBatch(ctx, input, commitTime); err == nil {
		t.Fatal("hook must rollback commit")
	}
	assertEmpty("rollback after evidence")
	repo.commitHook = nil
	if err := repo.CommitProfileBatch(ctx, input, claimTime); err != nil {
		t.Fatalf("commit at exact 1800s: %v", err)
	}
	var receipt model.ProfileTagReceipt
	if err := database.WithContext(ctx).Where("tenant_id = ? AND hub_id = ? AND module = ?", 61, 101, "profile").First(&receipt).Error; err != nil {
		t.Fatal(err)
	}
	if receipt.FirstCompletedAt == nil || !receipt.FirstCompletedAt.Equal(claimTime) || !receipt.FirstCompletedAt.Equal(base.Add(1800*time.Second)) {
		t.Fatalf("commit time must be recorded as first completion, receipt=%+v", receipt)
	}
	if !receipt.FirstCompletedAt.After(base.Add(1800*time.Second - time.Nanosecond)) {
		t.Fatal("boundary completion must equal deadline")
	}
	var assignment model.CustomerTagAssignment
	if err := database.WithContext(ctx).Where("tenant_id = ? AND tag = ?", 61, "游泳意向").First(&assignment).Error; err != nil || assignment.Source != "ai_profile" {
		t.Fatalf("assignment not written: %+v err=%v", assignment, err)
	}
	var evidence model.ProfileTagEvidence
	if err := database.WithContext(ctx).Where("tenant_id = ? AND tag = ?", 61, "游泳意向").First(&evidence).Error; err != nil || evidence.TriggerHubID != 101 || evidence.EvidenceHubID != 101 || evidence.AssignmentID != assignment.ID {
		t.Fatalf("evidence not linked to assignment: %+v err=%v", evidence, err)
	}
	var progress model.ProfileSubjectProgress
	if err := database.WithContext(ctx).Where("tenant_id = ? AND stream_key = ?", 61, "stream-61").First(&progress).Error; err != nil || progress.LastSettledHubID != 101 {
		t.Fatalf("progress not advanced: %+v err=%v", progress, err)
	}
	var task model.CustomerProfileTask
	if err := database.WithContext(ctx).Where("tenant_id = ? AND hub_id = ?", 61, 101).First(&task).Error; err != nil || task.Status != model.CustomerProfileTaskCompleted {
		t.Fatalf("task not completed: %+v err=%v", task, err)
	}
	var batch model.ProfileBatch
	if err := database.WithContext(ctx).Where("tenant_id = ? AND id = ?", 61, claims[0].Batch.ID).First(&batch).Error; err != nil || batch.Status != model.ProfileBatchStatusCompleted {
		t.Fatalf("batch not completed: %+v err=%v", batch, err)
	}
}

func TestProfileBatchRepositoryLateOlderGroupPreservesNewerAndManualFacts(t *testing.T) {
	database := profileBatchTestDatabase(t)
	ctx := profileBatchTestContext(62)
	base := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)
	hubNew := profileBatchTestHub(t, database, model.MessageHub{
		ID: 203, TenantID: 62, MsgID: "pb-62-203", SenderID: "甲", SenderName: "甲",
		IsGroup: true, GroupID: "g-new", ConversationID: "room-new", Visibility: model.VisibilityPublic,
		Content: "想学游泳新课", CreatedAt: base.Add(40 * time.Second), SentAt: base.Add(40 * time.Second), UpdatedAt: base.Add(40 * time.Second),
	})
	hubOld := profileBatchTestHub(t, database, model.MessageHub{
		ID: 101, TenantID: 62, MsgID: "pb-62-101", SenderID: "甲", SenderName: "甲",
		IsGroup: true, GroupID: "g-old", ConversationID: "room-old", Visibility: model.VisibilityPublic,
		Content: "想学游泳旧课", CreatedAt: base, SentAt: base, UpdatedAt: base,
	})
	if err := database.WithContext(ctx).Create(&model.ProfileTagVocabulary{
		TenantID: 62, GroupCode: "qq", AccountID: 41, Version: 1, Name: "游泳意向",
		Category: "interest", Synonyms: model.JSONStrings{}, CreatedAt: base.Add(-time.Hour),
	}).Error; err != nil {
		t.Fatal(err)
	}
	customer := model.Customer{TenantID: 62, ID: "customer-62", Name: "甲", UnifiedID: "qq:甲", Tags: `["人工标签"]`}
	if err := database.WithContext(ctx).Create(&customer).Error; err != nil {
		t.Fatal(err)
	}
	manual := model.CustomerTagAssignment{
		TenantID: 62, CustomerID: customer.ID, Tag: "人工标签", Category: "behavioral",
		Source: "user", Confidence: 0.95, Sources: map[string]model.CRMTagSource{"user": {Category: "behavioral", Confidence: 0.95}},
	}
	if err := database.WithContext(ctx).Create(&manual).Error; err != nil {
		t.Fatal(err)
	}
	for _, hub := range []model.MessageHub{hubOld, hubNew} {
		received := hub.CreatedAt
		subject := "stream-" + hub.GroupID
		profileBatchTestTask(t, database, ctx, model.CustomerProfileTask{
			TenantID: 62, HubID: hub.ID, SubjectKey: subject, IsGroup: true,
			GroupID: hub.GroupID, ConversationID: hub.ConversationID, SenderID: "甲",
			NextAttemptAt: received, ReceivedAt: &received, CreatedAt: received,
		})
	}
	repo := NewProfileBatchRepositoryWithDB(database)
	limits := model.ProfileBatchLimits{Total: 8, PerGroup: 2}
	claimAt := base.Add(5 * time.Minute)
	claims, err := repo.ClaimBatchDue(ctx, claimAt, 10*time.Minute, limits, 20)
	if err != nil || len(claims) != 2 {
		t.Fatalf("claim two groups: claims=%d err=%v", len(claims), err)
	}
	byHub := map[uint]*model.ProfileBatchClaim{}
	for _, claim := range claims {
		byHub[uint(claim.Batch.FirstHubID)] = claim
	}
	newResult := profileBatchTestValidatedMember(hubNew, 203, "游泳意向", "interest", 0.7, "")
	oldResult := profileBatchTestValidatedMember(hubOld, 101, "游泳意向", "interest", 0.9, "")
	if err := repo.CommitProfileBatch(ctx, profileBatchTestCommitInput(t, byHub[203], hubNew, newResult, 62), claimAt.Add(time.Second)); err != nil {
		t.Fatalf("commit newer batch: %v", err)
	}
	if err := repo.CommitProfileBatch(ctx, profileBatchTestCommitInput(t, byHub[101], hubOld, oldResult, 62), claimAt.Add(2*time.Second)); err != nil {
		t.Fatalf("commit older batch: %v", err)
	}
	var assignments []model.CustomerTagAssignment
	if err := database.WithContext(ctx).Where("tenant_id = ? AND customer_id = ?", 62, customer.ID).Order("tag").Find(&assignments).Error; err != nil {
		t.Fatal(err)
	}
	byTag := map[string]model.CustomerTagAssignment{}
	for _, assignment := range assignments {
		byTag[assignment.Tag] = assignment
	}
	if manualAfter, exists := byTag["人工标签"]; !exists || manualAfter.Source != "user" || manualAfter.Confidence != 0.95 {
		t.Fatalf("manual tag must be preserved, got %+v", manualAfter)
	}
	profileTag, exists := byTag["游泳意向"]
	if !exists || profileTag.Source != "ai_profile" || profileTag.Confidence != 0.7 {
		t.Fatalf("older fact must not overwrite newer fact, got %+v", profileTag)
	}
	var evidenceRows []model.ProfileTagEvidence
	if err := database.WithContext(ctx).Where("tenant_id = ? AND customer_id = ? AND tag = ?", 62, customer.ID, "游泳意向").Order("trigger_hub_id").Find(&evidenceRows).Error; err != nil {
		t.Fatal(err)
	}
	if len(evidenceRows) != 2 || evidenceRows[0].TriggerHubID != 101 || evidenceRows[1].TriggerHubID != 203 {
		t.Fatalf("both sources must remain queryable, evidence=%+v", evidenceRows)
	}
	for _, row := range evidenceRows {
		if row.AssignmentID != profileTag.ID {
			t.Fatalf("evidence must reference merged assignment, row=%+v assignment=%s", row, profileTag.ID)
		}
	}
	var refreshed model.Customer
	if err := database.WithContext(ctx).Where("tenant_id = ? AND id = ?", 62, customer.ID).First(&refreshed).Error; err != nil {
		t.Fatal(err)
	}
	tags := model.GetCustomerTags(&refreshed)
	hasManual, hasSwim := false, false
	for _, tag := range tags {
		if tag == "人工标签" {
			hasManual = true
		}
		if tag == "游泳意向" {
			hasSwim = true
		}
	}
	if !hasManual || !hasSwim {
		t.Fatalf("customer tags projection must merge manual and profile tags, got %v", tags)
	}
}

func TestProfileBatchRepositoryReservesClaimsForDueRetryBatches(t *testing.T) {
	database := profileBatchTestDatabase(t)
	ctx := profileBatchTestContext(43)
	now := time.Date(2026, 12, 15, 11, 0, 0, 0, time.UTC)
	received := now.Add(-3 * time.Minute)
	for index := range 25 {
		subject := fmt.Sprintf("pending-subject-%d", index)
		profileBatchTestTask(t, database, ctx, model.CustomerProfileTask{
			TenantID: 43, HubID: uint(1000 + index), SubjectKey: subject, SessionKey: subject,
			GroupCode: "qq", AccountRef: "41", Partition: "fresh", Status: model.CustomerProfileTaskPending,
			NextAttemptAt: received, ReceivedAt: &received, CreatedAt: received,
		})
	}
	retryDue := now.Add(-time.Minute)
	for index := range 4 {
		subject := fmt.Sprintf("retry-subject-%d", index)
		task := profileBatchTestTask(t, database, ctx, model.CustomerProfileTask{
			TenantID: 43, HubID: uint(2000 + index), SubjectKey: subject, SessionKey: subject,
			GroupCode: "qq", AccountRef: "41", Partition: "fresh", Status: model.CustomerProfileTaskRetry,
			NextAttemptAt: retryDue, ReceivedAt: &received, CreatedAt: received,
		})
		batch := model.ProfileBatch{
			TenantID: 43, Status: model.ProfileBatchStatusRetry, SubjectKey: subject,
			GroupCode: "qq", AccountRef: "41", ConversationID: "thread-" + subject, SenderID: "sender",
			Partition: "fresh", PolicyVersion: 1, FirstHubID: task.HubID, NextAttemptAt: retryDue,
			CreatedAt: received, UpdatedAt: received,
		}
		if err := database.WithContext(ctx).Create(&batch).Error; err != nil {
			t.Fatal(err)
		}
		if err := database.WithContext(ctx).Model(&model.CustomerProfileTask{}).
			Where("tenant_id = ? AND id = ?", 43, task.ID).Updates(map[string]any{"batch_id": batch.ID}).Error; err != nil {
			t.Fatal(err)
		}
		if err := database.WithContext(ctx).Create(&model.ProfileBatchMember{
			TenantID: 43, BatchID: batch.ID, HubID: task.HubID, Position: 1,
		}).Error; err != nil {
			t.Fatal(err)
		}
	}
	repo := NewProfileBatchRepositoryWithDB(database)
	limits := model.ProfileBatchLimits{Total: 8, PerGroup: 2}
	claims, err := repo.ClaimBatchDue(ctx, now, 10*time.Minute, limits, 20)
	if err != nil {
		t.Fatalf("claim due: %v", err)
	}
	if len(claims) != 8 {
		t.Fatalf("expected 4 new + 4 retry claims, got %d", len(claims))
	}
	retried := 0
	for _, claim := range claims {
		if claim.Batch.Status != model.ProfileBatchStatusProcessing {
			t.Fatalf("claimed batch must be processing: %+v", claim.Batch)
		}
		if claim.Batch.SubjectKey[:6] == "retry-" {
			retried++
		}
	}
	if retried != 4 || len(claims)-retried != 4 {
		t.Fatalf("due retry batches must be reserved half of slots, retried=%d total=%d", retried, len(claims))
	}
}
