package repository

import (
	"context"
	"crypto/sha256"
	"fmt"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
)

func TestProfileTagEvidenceRepositoryAppliesBothMessageCutoffs(t *testing.T) {
	previousMode := tenant.CurrentMode()
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() { tenant.SetMode(previousMode) })
	database := testutil.NewTestDB(t, &model.MessageHub{}, &model.ProfileTagEvidence{})
	repository := NewProfileTagEvidenceRepositoryWithDB(database)
	ctx := tenant.OnlyTenant(context.Background(), 71)
	base := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)
	sequence := func(value int64) *int64 { return &value }
	messages := []model.MessageHub{
		{ID: 101, TenantID: 71, GroupCode: "qq", AccountID: "41", MsgID: "profile-101", ConversationID: "stable", SenderID: "person", Direction: "inbound", Content: "arrived and sent earlier", SentAt: base.Add(-time.Minute), CreatedAt: base.Add(-time.Minute)},
		{ID: 102, TenantID: 71, GroupCode: "qq", AccountID: "41", MsgID: "profile-102", ConversationID: "stable", SenderID: "person", Direction: "inbound", Content: "sent after trigger", SentAt: base.Add(time.Minute), CreatedAt: base.Add(-2 * time.Minute)},
		{ID: 103, TenantID: 71, GroupCode: "qq", AccountID: "41", MsgID: "profile-103", ConversationID: "stable", SenderID: "person", Direction: "inbound", Content: "trigger", SentAt: base, ClientSeq: sequence(3), CreatedAt: base},
		{ID: 104, TenantID: 71, GroupCode: "qq", AccountID: "41", MsgID: "profile-104", ConversationID: "stable", SenderID: "person", Direction: "inbound", Content: "arrived after trigger", SentAt: base.Add(-2 * time.Minute), CreatedAt: base.Add(time.Second)},
		{ID: 105, TenantID: 71, GroupCode: "qq", AccountID: "41", MsgID: "profile-105", ConversationID: "stable", SenderID: "person", Direction: "inbound", Content: "higher sequence", SentAt: base, ClientSeq: sequence(4), CreatedAt: base.Add(-time.Minute)},
		{ID: 106, TenantID: 71, GroupCode: "qq", AccountID: "41", MsgID: "profile-106", ConversationID: "stable", SenderID: "person", Direction: "inbound", Content: "lower sequence", SentAt: base, ClientSeq: sequence(2), CreatedAt: base.Add(-time.Minute)},
		{ID: 107, TenantID: 71, GroupCode: "qq", AccountID: "41", MsgID: "profile-107", ConversationID: "stable", SenderID: "person", Direction: "inbound", Content: "later hub at same arrival", SentAt: base.Add(-time.Minute), CreatedAt: base},
	}
	if err := database.WithContext(ctx).Create(&messages).Error; err != nil {
		t.Fatal(err)
	}
	rows, err := repository.ListMessagesForEvidence(ctx, &messages[2])
	if err != nil {
		t.Fatalf("读取本人历史失败：%v", err)
	}
	if len(rows) != 3 || rows[0].ID != 101 || rows[1].ID != 106 || rows[2].ID != 103 {
		t.Fatalf("必须同时满足入库和自然顺序截止，实际消息 %+v", rows)
	}
	rows, err = repository.ValidateMessageEvidence(ctx, &messages[2], []uint{106, 103})
	if err != nil || len(rows) != 2 {
		t.Fatalf("截止前的本人证据应通过复核，消息 %+v，错误 %v", rows, err)
	}
	if _, err := repository.ValidateMessageEvidence(ctx, &messages[2], []uint{102, 103}); err == nil {
		t.Fatal("自然顺序晚于触发消息的引用必须被拒绝")
	}
	if _, err := repository.ValidateMessageEvidence(ctx, &messages[2], []uint{103, 107}); err == nil {
		t.Fatal("入库时间相同时不能引用后续 Hub")
	}
}

func TestProfileTagEvidenceRepositoryDetectsChangedAndDeletedSources(t *testing.T) {
	previousMode := tenant.CurrentMode()
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() { tenant.SetMode(previousMode) })
	database := testutil.NewTestDB(t, &model.MessageHub{}, &model.ProfileTagEvidence{})
	repository := NewProfileTagEvidenceRepositoryWithDB(database)
	ctx := tenant.OnlyTenant(context.Background(), 72)
	createdAt := time.Now().UTC().Truncate(time.Second)
	trigger := model.MessageHub{ID: 201, TenantID: 72, GroupCode: "qq", AccountID: "41", MsgID: "profile-201", ConversationID: "stable", SenderID: "person", Direction: "inbound", Content: "source text", SentAt: createdAt, CreatedAt: createdAt}
	if err := database.WithContext(ctx).Create(&trigger).Error; err != nil {
		t.Fatal(err)
	}
	checksum := sha256.Sum256([]byte(trigger.Content))
	evidence := &model.ProfileTagEvidence{TenantID: 72, CustomerID: "customer", Tag: "interest", GroupCode: trigger.GroupCode, AccountID: 41, AgentID: 8, ConversationID: trigger.ConversationID, TriggerHubID: trigger.ID, EvidenceHubID: trigger.ID, PolicyVersion: 3, EvidenceSHA256: fmt.Sprintf("%x", checksum[:]), ProcessedAt: createdAt}
	if err := repository.CreateEvidence(ctx, evidence); err != nil {
		t.Fatal(err)
	}
	valid, err := repository.ValidateStoredEvidence(ctx, []*model.ProfileTagEvidence{evidence})
	if err != nil || !valid[evidence.ID] {
		t.Fatalf("未变化的证据源应可核验，结果 %v，错误 %v", valid, err)
	}
	if err := database.WithContext(ctx).Model(&model.MessageHub{}).Where("tenant_id = ? AND id = ?", 72, trigger.ID).Update("content", "edited source text").Error; err != nil {
		t.Fatal(err)
	}
	valid, err = repository.ValidateStoredEvidence(ctx, []*model.ProfileTagEvidence{evidence})
	if err != nil || valid[evidence.ID] {
		t.Fatalf("原文变化后不得展示为已核验证据，结果 %v，错误 %v", valid, err)
	}
	if err := database.WithContext(ctx).Delete(&model.MessageHub{}, trigger.ID).Error; err != nil {
		t.Fatal(err)
	}
	valid, err = repository.ValidateStoredEvidence(ctx, []*model.ProfileTagEvidence{evidence})
	if err != nil || valid[evidence.ID] {
		t.Fatalf("原文删除后不得展示为已核验证据，结果 %v，错误 %v", valid, err)
	}
}

func TestProfileTagEvidenceRepositoryReturnsAllEvidenceRows(t *testing.T) {
	previousMode := tenant.CurrentMode()
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() { tenant.SetMode(previousMode) })
	database := testutil.NewTestDB(t, &model.ProfileTagEvidence{})
	repository := NewProfileTagEvidenceRepositoryWithDB(database)
	ctx := tenant.OnlyTenant(context.Background(), 74)
	rows := make([]model.ProfileTagEvidence, 501)
	for index := range rows {
		rows[index] = model.ProfileTagEvidence{
			TenantID: 74, CustomerID: "customer-74", Tag: fmt.Sprintf("tag-%d", index), GroupCode: "qq",
			AccountID: 41, AgentID: 8, ConversationID: "stable", TriggerHubID: uint(index + 1),
			EvidenceHubID: uint(index + 1), PolicyVersion: 1, EvidenceSHA256: fmt.Sprintf("%064x", index+1),
			ProcessedAt: time.Now(),
		}
	}
	if err := database.WithContext(ctx).Create(&rows).Error; err != nil {
		t.Fatal(err)
	}
	listed, err := repository.ListEvidenceByCustomer(ctx, "customer-74")
	if err != nil || len(listed) != len(rows) {
		t.Fatalf("完整证据接口不得截断来源，返回 %d/%d，错误 %v", len(listed), len(rows), err)
	}
}

func TestProfileTagSuggestionDecisionPayloadHashCoversEveryDecisionField(t *testing.T) {
	base := profileTagSuggestionDecisionHash("create", "游泳意向", "interest", 3)
	for _, changed := range []string{
		profileTagSuggestionDecisionHash("map", "游泳意向", "interest", 3),
		profileTagSuggestionDecisionHash("create", "游泳课程", "interest", 3),
		profileTagSuggestionDecisionHash("create", "游泳意向", "behavioral", 3),
		profileTagSuggestionDecisionHash("create", "游泳意向", "interest", 4),
	} {
		if changed == base {
			t.Fatal("相同请求 ID 下的不同审核内容必须有不同幂等摘要")
		}
	}
}

func TestProfileTagVocabularyVersionAtUsesInboundArrivalTime(t *testing.T) {
	previousMode := tenant.CurrentMode()
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() { tenant.SetMode(previousMode) })
	database := testutil.NewTestDB(t, &model.ProfileTagVocabulary{})
	repository := NewProfileTagEvidenceRepositoryWithDB(database)
	ctx := tenant.OnlyTenant(context.Background(), 73)
	base := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)
	words := []model.ProfileTagVocabulary{
		{TenantID: 73, GroupCode: "qq", AccountID: 41, Version: 1, Name: "游泳意向", Category: "interest", Synonyms: model.JSONStrings{}, CreatedAt: base},
		{TenantID: 73, GroupCode: "qq", AccountID: 41, Version: 2, Name: "游泳意向", Category: "interest", Synonyms: model.JSONStrings{"游泳兴趣"}, CreatedAt: base.Add(time.Minute)},
	}
	if err := database.WithContext(ctx).Create(&words).Error; err != nil {
		t.Fatal(err)
	}
	version, err := repository.VocabularyVersionAt(ctx, 41, "qq", base.Add(30*time.Second))
	if err != nil || version != 1 {
		t.Fatalf("消息到达时只能读取当时已发布的词表，版本 %d，错误 %v", version, err)
	}
	version, err = repository.VocabularyVersionAt(ctx, 41, "qq", base.Add(2*time.Minute))
	if err != nil || version != 2 {
		t.Fatalf("较晚入站消息应读取新词表，版本 %d，错误 %v", version, err)
	}
}
