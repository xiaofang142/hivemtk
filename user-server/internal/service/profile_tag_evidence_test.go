package service

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"gorm.io/gorm"
	"hivemtk-user/internal/aiagent/llm"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/repository"
)

type profileEvidenceDispatcher struct {
	inputs       []string
	output       string
	beforeReturn func()
}

type profileEvidenceMutatingRepository struct {
	repository.ProfileTagEvidenceRepository
	db *gorm.DB
}

func (r *profileEvidenceMutatingRepository) PersistResult(ctx context.Context, customer *model.Customer, assignments []*model.CustomerTagAssignment, evidence []*model.ProfileTagEvidence, suggestions []*model.ProfileTagSuggestion, receipt *model.ProfileTagReceipt, completedAt time.Time) error {
	if err := r.db.Model(&model.MessageHub{}).Where("tenant_id = ? AND id = ?", 7, 103).Update("content", "改写后的原文").Error; err != nil {
		return err
	}
	return r.ProfileTagEvidenceRepository.PersistResult(ctx, customer, assignments, evidence, suggestions, receipt, completedAt)
}

func (d *profileEvidenceDispatcher) DispatchStructured(_ context.Context, req llm.DispatchRequest, output any) (*llm.DispatchResult, error) {
	d.inputs = append(d.inputs, req.Messages[1].Content)
	if d.beforeReturn != nil {
		d.beforeReturn()
	}
	return &llm.DispatchResult{Content: d.output, Model: req.Model}, json.Unmarshal([]byte(d.output), output)
}

func profileEvidenceFixture(t *testing.T, dispatcher *profileEvidenceDispatcher, mode string) (*profileProcessingFixture, *gorm.DB, []model.MessageHub) {
	t.Helper()
	t.Setenv("CUSTOMER_PROFILE_DISABLED", "1")
	fixture := newProfileTaskFixture(t, true, nil)
	fixture.account.PrivateProfileMessageThreshold = 1
	fixture.account.GroupProfileMessageThreshold = 1
	storage := testutil.NewTestDB(t, &model.ProfileEvidencePolicy{}, &model.ProfileTagReceipt{}, &model.ProfileTagEvidence{}, &model.ProfileTagSuggestion{}, &model.ProfileTagVocabulary{}, &model.ChannelAccount{}, &model.AgentWorkFailure{}, &model.AgentQualityReview{}, &model.CustomerProfileTask{}, &model.ProfileSubjectProgress{}, &model.ProfileBatch{}, &model.ProfileBatchMember{}).WithContext(fixture.ctx)
	gate := fixture.service.gate
	fixture.service = NewCustomerProfileService()
	fixture.service.gate = gate
	fixture.service.judge = &dispatcherCustomerProfileJudge{dispatcher: dispatcher}
	fixture.service.evidenceRepo = repository.NewProfileTagEvidenceRepository()
	fixture.service.evidenceJudge = &dispatcherProfileTagEvidenceJudge{dispatcher: dispatcher}
	t.Cleanup(fixture.service.Stop)
	fixture.account.DataScope = "{}"
	start := time.Now().UTC().Truncate(time.Second).Add(-time.Hour)
	policy := model.ProfileEvidencePolicy{TenantID: 7, AccountID: 41, AgentID: *fixture.account.CustomerProfileAgentID, GroupCode: "qq", Module: "profile", IsCurrent: true, Mode: mode, Version: 3, CutoverAt: &start, CreatedAt: start}
	for _, row := range []any{fixture.account, &policy} {
		if err := storage.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	var messages []model.MessageHub
	var receipts []model.ProfileTagReceipt
	for id := uint(101); id <= 184; id++ {
		at := start.Add(time.Duration(id) * time.Second)
		hub := model.MessageHub{ID: id, TenantID: 7, GroupCode: "qq", AccountID: "41", SenderID: "乙", MsgID: fmt.Sprint(id), IsGroup: true, GroupID: "stable", ConversationID: "room", Direction: "inbound", Visibility: model.VisibilityPublic, Content: "后续插话", MsgType: model.MsgTypeText, CreatedAt: at, UpdatedAt: at, SentAt: at, Extra: model.JSONMap{"account_namespace": AccountNamespaceChannel, "group_name": "成都交友群"}}
		switch id {
		case 101:
			hub.SenderID, hub.Content = "甲", "你好"
		case 102:
			hub.Content = "我爱跑步"
		case 103:
			hub.SenderID, hub.Content = "甲", "想学游泳，求推荐课程"
		}
		messages = append(messages, hub)
		receipts = append(receipts, model.ProfileTagReceipt{TenantID: 7, AccountID: 41, GroupCode: "qq", IsGroup: true, AgentID: policy.AgentID, HubID: id, Module: "profile", PolicyVersion: 3, Mode: mode, Eligibility: "eligible", Reason: "", InitialPartition: "fresh", Partition: "fresh", ReceivedAt: at, EffectStatus: "pending", CreatedAt: at})
	}
	if err := storage.Create(&messages).Error; err != nil {
		t.Fatal(err)
	}
	if err := storage.Create(&receipts).Error; err != nil {
		t.Fatal(err)
	}
	return fixture, storage, messages
}

func TestProfileTagEvidence_EnforceFreezesGreetingBeforeBacklog(t *testing.T) {
	dispatcher := &profileEvidenceDispatcher{output: `{"hub_id":101,"outcome":"no_evidence","tags":[]}`}
	fixture, storage, messages := profileEvidenceFixture(t, dispatcher, "enforce")
	other := &model.Customer{TenantID: 7, Name: "乙", UnifiedID: profileTestUnifiedID("乙")}
	if err := storage.Create(other).Error; err != nil {
		t.Fatal(err)
	}
	fixture.service.Enqueue(&messages[0])
	fixture.processQueuedProfile(t, 101)
	if len(dispatcher.inputs) != 1 || !strings.Contains(dispatcher.inputs[0], "你好") || !strings.Contains(dispatcher.inputs[0], "101") || strings.ContainsAny(dispatcher.inputs[0], "泳跑乙") || strings.Contains(dispatcher.inputs[0], "成都交友群") || strings.Contains(dispatcher.inputs[0], "后续插话") || strings.Contains(dispatcher.inputs[0], "103") {
		t.Fatalf("问好只判一次且不可见后续上下文或群名，实际调用 %d，输入 %v", len(dispatcher.inputs), dispatcher.inputs)
	}
	var receipt model.ProfileTagReceipt
	if err := storage.Where("hub_id = ?", 101).Take(&receipt).Error; err != nil || receipt.FirstCompletedAt == nil || receipt.ResultCode != "no_evidence" {
		t.Fatalf("合法空应完成收据：%+v %v", receipt, err)
	}
	if customer, err := fixture.service.custRepo.GetByUnifiedID(fixture.ctx, profileTestUnifiedID("甲")); err != nil || customer != nil {
		t.Fatalf("空结果不应建档，客户 %v 错误 %v", customer, err)
	}
	if tags, err := fixture.service.assignmentRepo.ListByCustomerID(fixture.ctx, other.ID); err != nil || len(tags) != 0 {
		t.Fatalf("不得给旁人写群名标签：%v %v", tags, err)
	}
}

func TestProfileTagEvidence_RejectsOtherSenderCitation(t *testing.T) {
	dispatcher := &profileEvidenceDispatcher{output: `{"hub_id":103,"outcome":"supported","tags":[{"name":"游泳意向","category":"interest","confidence":0.9,"evidence_hub_ids":[102]}]}`}
	fixture, storage, messages := profileEvidenceFixture(t, dispatcher, "enforce")
	fixture.service.Enqueue(&messages[2])
	fixture.processQueuedProfile(t, 103)
	if len(dispatcher.inputs) != 1 || strings.Contains(dispatcher.inputs[0], "跑步") || !strings.Contains(dispatcher.inputs[0], "求推荐课程") {
		t.Fatalf("103 的推理输入只能包含甲本人消息，实际 %v", dispatcher.inputs)
	}
	var receipt model.ProfileTagReceipt
	if err := storage.Where("hub_id = ?", 103).Take(&receipt).Error; err != nil || receipt.FirstCompletedAt != nil || receipt.ResultCode != "invalid_evidence" || receipt.EffectStatus != "review" {
		t.Fatalf("串人引用应进入已结算复核：%+v %v", receipt, err)
	}
	var customerCount int64
	if err := storage.Model(&model.Customer{}).Where("tenant_id = ?", 7).Count(&customerCount).Error; err != nil || customerCount != 0 {
		t.Fatalf("串人引用不能建客户或写标签，客户数 %d，错误 %v", customerCount, err)
	}
}

func TestProfileTagEvidence_PersistsTagWithItsSupportingMessage(t *testing.T) {
	dispatcher := &profileEvidenceDispatcher{output: `{"hub_id":103,"outcome":"supported","tags":[{"name":"游泳意向","category":"interest","confidence":0.9,"evidence_hub_ids":[103]}]}`}
	fixture, storage, messages := profileEvidenceFixture(t, dispatcher, "enforce")
	if err := storage.Create(&model.ProfileTagVocabulary{TenantID: 7, GroupCode: "qq", AccountID: 41, Version: 1, Name: "游泳意向", Category: "interest", Synonyms: model.JSONStrings{}, CreatedAt: messages[0].CreatedAt}).Error; err != nil {
		t.Fatal(err)
	}
	fixture.service.Enqueue(&messages[2])
	fixture.processQueuedProfile(t, 103)
	customer, err := fixture.service.custRepo.GetByUnifiedID(fixture.ctx, profileTestUnifiedID("甲"))
	if err != nil || customer == nil {
		t.Fatalf("合规画像应创建甲的客户档案，档案 %v，错误 %v", customer, err)
	}
	assignments, err := fixture.service.assignmentRepo.ListByCustomerID(fixture.ctx, customer.ID)
	if err != nil || len(assignments) != 1 || assignments[0].Tag != "游泳意向" || assignments[0].Source != customerProfileSource {
		t.Fatalf("只应写入词表中的本人画像标签，标签 %v，错误 %v", assignments, err)
	}
	var evidence []model.ProfileTagEvidence
	if err := storage.Where("tenant_id = ? AND customer_id = ?", 7, customer.ID).Find(&evidence).Error; err != nil || len(evidence) != 1 || evidence[0].TriggerHubID != 103 || evidence[0].EvidenceHubID != 103 || evidence[0].AssignmentID != assignments[0].ID || evidence[0].EvidenceSHA256 == "" {
		t.Fatalf("标签写入必须关联触发原文及其校验摘要，证据 %v，错误 %v", evidence, err)
	}
}

func TestProfileTagEvidence_UnknownTagOnlyCreatesSuggestion(t *testing.T) {
	dispatcher := &profileEvidenceDispatcher{output: `{"hub_id":103,"outcome":"supported","tags":[{"name":"游泳课程意向","category":"interest","confidence":0.9,"evidence_hub_ids":[103]}]}`}
	fixture, storage, messages := profileEvidenceFixture(t, dispatcher, "enforce")
	fixture.service.Enqueue(&messages[2])
	fixture.processQueuedProfile(t, 103)
	customer, err := fixture.service.custRepo.GetByUnifiedID(fixture.ctx, profileTestUnifiedID("甲"))
	if err != nil || customer == nil {
		t.Fatalf("未知词建议需保留客户关联，档案 %v，错误 %v", customer, err)
	}
	assignments, err := fixture.service.assignmentRepo.ListByCustomerID(fixture.ctx, customer.ID)
	if err != nil || len(assignments) != 0 {
		t.Fatalf("未经审核的词不得写入长期画像，标签 %v，错误 %v", assignments, err)
	}
	var suggestion model.ProfileTagSuggestion
	if err := storage.Where("tenant_id = ? AND customer_id = ?", 7, customer.ID).Take(&suggestion).Error; err != nil || suggestion.Name != "游泳课程意向" || suggestion.Status != "pending" || len(suggestion.EvidenceHubIDs) != 1 || suggestion.EvidenceHubIDs[0] != 103 {
		t.Fatalf("未知词应进入带证据的建议队列，建议 %+v，错误 %v", suggestion, err)
	}
}

func TestResolveProfileVocabularyMergesSynonymEvidence(t *testing.T) {
	items := []profileTagEvidenceItem{
		{Name: "游泳课程意向", Category: "interest", Confidence: 0.8, EvidenceHubIDs: []uint{103}},
		{Name: "想学游泳", Category: "interest", Confidence: 0.9, EvidenceHubIDs: []uint{103, 102}},
	}
	words := []model.ProfileTagVocabulary{{Name: "游泳意向", Category: "interest", Synonyms: model.JSONStrings{"游泳课程意向", "想学游泳"}}}
	canonical, suggestions := resolveProfileVocabulary(items, words)
	if len(canonical) != 1 || len(suggestions) != 0 || canonical[0].Name != "游泳意向" || canonical[0].Confidence != 0.9 || len(canonical[0].EvidenceHubIDs) != 2 || canonical[0].EvidenceHubIDs[0] != 103 || canonical[0].EvidenceHubIDs[1] != 102 {
		t.Fatalf("同义词应合并到规范标签并保留所有不同证据，规范标签 %+v，建议 %+v", canonical, suggestions)
	}
}

func TestProfileTagSuggestionVocabularyAppliesOnlyToFutureMessages(t *testing.T) {
	dispatcher := &profileEvidenceDispatcher{output: `{"hub_id":103,"outcome":"supported","tags":[{"name":"游泳课程意向","category":"interest","confidence":0.9,"evidence_hub_ids":[103]}]}`}
	fixture, storage, messages := profileEvidenceFixture(t, dispatcher, "enforce")
	fixture.service.Enqueue(&messages[2])
	fixture.processQueuedProfile(t, 103)
	var suggestion model.ProfileTagSuggestion
	if err := storage.Where("tenant_id = ? AND trigger_hub_id = ?", 7, 103).Take(&suggestion).Error; err != nil {
		t.Fatal(err)
	}
	profileRepository := repository.NewProfileTagEvidenceRepositoryWithDB(storage)
	if _, err := profileRepository.DecideSuggestion(fixture.ctx, suggestion.ID, 9, "create-canonical-v1", "create", "游泳意向", "interest", 0, time.Now()); err != nil {
		t.Fatalf("审核后发布词表版本失败：%v", err)
	}
	customer, err := fixture.service.custRepo.GetByUnifiedID(fixture.ctx, profileTestUnifiedID("甲"))
	if err != nil || customer == nil {
		t.Fatalf("应保留建议所属客户，客户 %v，错误 %v", customer, err)
	}
	assignments, err := fixture.service.assignmentRepo.ListByCustomerID(fixture.ctx, customer.ID)
	if err != nil || len(assignments) != 0 {
		t.Fatalf("审核词表不得追溯写入原建议的历史画像，标签 %v，错误 %v", assignments, err)
	}
	createdAt := time.Now().UTC().Add(time.Second)
	futureMessage := model.MessageHub{ID: 185, TenantID: 7, GroupCode: "qq", AccountID: "41", SenderID: "甲", ConversationID: "room", IsGroup: true, GroupID: "stable", Direction: "inbound", Visibility: model.VisibilityPublic, MsgType: model.MsgTypeText, MsgID: "185", Content: "想学游泳，求推荐课程", CreatedAt: createdAt, UpdatedAt: createdAt, SentAt: createdAt, Extra: model.JSONMap{"account_namespace": AccountNamespaceChannel}}
	if err := storage.Create(&futureMessage).Error; err != nil {
		t.Fatal(err)
	}
	dispatcher.output = `{"hub_id":185,"outcome":"supported","tags":[{"name":"游泳课程意向","category":"interest","confidence":0.9,"evidence_hub_ids":[185]}]}`
	fixture.service.Enqueue(&futureMessage)
	if err := fixture.service.recoverProfileMessages(fixture.ctx, createdAt.Add(31*time.Second), 20); err != nil {
		t.Fatalf("处理未来消息画像批次失败：%v", err)
	}
	assignments, err = fixture.service.assignmentRepo.ListByCustomerID(fixture.ctx, customer.ID)
	if err != nil || len(assignments) != 1 || assignments[0].Tag != "游泳意向" {
		t.Fatalf("新词表应只归一化后续入站标签，实际 %v，错误 %v", assignments, err)
	}
	if err := storage.Where("tenant_id = ? AND id = ? AND status = ? AND vocabulary_version = ?", 7, suggestion.ID, "decided", 1).Take(&suggestion).Error; err != nil {
		t.Fatalf("原建议必须保留审核决定和生效版本：%v", err)
	}
}

func TestProfileTagEvidence_ChangedSourceBeforeCommitDoesNotWriteTag(t *testing.T) {
	dispatcher := &profileEvidenceDispatcher{output: `{"hub_id":103,"outcome":"supported","tags":[{"name":"游泳意向","category":"interest","confidence":0.9,"evidence_hub_ids":[103]}]}`}
	fixture, storage, messages := profileEvidenceFixture(t, dispatcher, "enforce")
	if err := storage.Create(&model.ProfileTagVocabulary{TenantID: 7, GroupCode: "qq", AccountID: 41, Version: 1, Name: "游泳意向", Category: "interest", Synonyms: model.JSONStrings{}, CreatedAt: messages[0].CreatedAt}).Error; err != nil {
		t.Fatal(err)
	}
	fixture.service.beforeProfileBatchCommit = func(context.Context) error {
		return storage.Model(&model.MessageHub{}).Where("tenant_id = ? AND id = ?", 7, 103).Update("content", "改写后的原文").Error
	}
	fixture.service.Enqueue(&messages[2])
	fixture.processQueuedProfile(t, 103)
	var receipt model.ProfileTagReceipt
	if err := storage.Where("hub_id = ?", 103).Take(&receipt).Error; err != nil || receipt.ResultCode != "invalid_evidence" || receipt.EffectStatus != "review" || receipt.FirstCompletedAt != nil {
		t.Fatalf("提交时原文变化应转复核且不记完成，收据 %+v，错误 %v", receipt, err)
	}
	var customerCount int64
	if err := storage.Model(&model.Customer{}).Where("tenant_id = ?", 7).Count(&customerCount).Error; err != nil || customerCount != 0 {
		t.Fatalf("原文校验失败不得写入客户和标签，客户数 %d，错误 %v", customerCount, err)
	}
}

func TestProfileTagEvidence_TranscriptKeepsTriggerWithinHistoryLimit(t *testing.T) {
	start := time.Unix(1800000000, 0)
	messages := make([]model.MessageHub, 81)
	for index := range messages {
		at := start.Add(time.Duration(index) * time.Second)
		messages[index] = model.MessageHub{ID: uint(index + 1), TenantID: 7, GroupCode: "qq", AccountID: "41", SenderID: "甲", ConversationID: "room", IsGroup: true, GroupID: "stable", Direction: "inbound", Visibility: model.VisibilityPublic, MsgType: model.MsgTypeText, Content: strings.Repeat("早", 200), CreatedAt: at, SentAt: at}
	}
	trigger := model.MessageHub{ID: 82, TenantID: 7, GroupCode: "qq", AccountID: "41", SenderID: "甲", ConversationID: "room", IsGroup: true, GroupID: "stable", Direction: "inbound", Visibility: model.VisibilityPublic, MsgType: model.MsgTypeText, Content: "求游泳课", CreatedAt: start.Add(81 * time.Second), SentAt: start.Add(81 * time.Second)}
	messages = append(messages, trigger)
	transcript, selected, err := buildProfileEvidenceTranscript(messages, &trigger)
	if err != nil || len(selected) > 80 || len(selected) < 2 || len([]rune(transcript)) > 12000 || !strings.Contains(transcript, "求游泳课") || strings.Contains(transcript, "hub_id=1 本人：") {
		t.Fatalf("应限制 80 条且保留触发原文，保留数 %d，错误 %v", len(selected), err)
	}
	for index := range messages {
		messages[index].Content = "历史"
	}
	messages[len(messages)-1] = trigger
	_, selected, err = buildProfileEvidenceTranscript(messages, &trigger)
	if err != nil || len(selected) != 80 {
		t.Fatalf("短消息应保留 80 条，实际 %d %v", len(selected), err)
	}
}

func TestProfileTagEvidence_TranscriptRequiresBothArrivalAndNaturalOrder(t *testing.T) {
	createdAt := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)
	naturalAt := createdAt.Add(time.Minute)
	sequence := func(value int64) *int64 { return &value }
	trigger := model.MessageHub{ID: 103, TenantID: 7, GroupCode: "qq", AccountID: "41", SenderID: "甲", ConversationID: "room", Direction: "inbound", IsGroup: true, GroupID: "stable", Visibility: model.VisibilityPublic, Content: "求游泳课", CreatedAt: createdAt, SentAt: naturalAt, ClientSeq: sequence(3)}
	messages := []model.MessageHub{
		trigger,
		{ID: 101, TenantID: 7, GroupCode: "qq", AccountID: "41", SenderID: "甲", ConversationID: "room", Direction: "inbound", IsGroup: true, GroupID: "stable", Visibility: model.VisibilityPublic, Content: "同序号之前", CreatedAt: createdAt.Add(-time.Second), SentAt: naturalAt, ClientSeq: sequence(2)},
		{ID: 102, TenantID: 7, GroupCode: "qq", AccountID: "41", SenderID: "甲", ConversationID: "room", Direction: "inbound", IsGroup: true, GroupID: "stable", Visibility: model.VisibilityPublic, Content: "自然序号之后", CreatedAt: createdAt, SentAt: naturalAt, ClientSeq: sequence(4)},
		{ID: 104, TenantID: 7, GroupCode: "qq", AccountID: "41", SenderID: "甲", ConversationID: "room", Direction: "inbound", IsGroup: true, GroupID: "stable", Visibility: model.VisibilityPublic, Content: "迟到补入", CreatedAt: createdAt.Add(time.Second), SentAt: naturalAt.Add(-time.Minute), ClientSeq: sequence(1)},
		{ID: 105, TenantID: 7, GroupCode: "qq", AccountID: "41", SenderID: "甲", ConversationID: "room", Direction: "inbound", IsGroup: true, GroupID: "stable", Visibility: model.VisibilityPublic, Content: "同一入库时间更晚编号", CreatedAt: createdAt, SentAt: naturalAt.Add(-time.Minute)},
	}
	_, selected, err := buildProfileEvidenceTranscript(messages, &trigger)
	if err != nil || len(selected) != 2 {
		t.Fatalf("应同时限制入库时间和自然顺序，只保留触发消息与之前同序消息，选择 %v，错误 %v", selected, err)
	}
	if _, exists := selected[101]; !exists {
		t.Fatalf("自然序号较早的消息应可见，选择 %v", selected)
	}
	if _, exists := selected[102]; exists {
		t.Fatalf("自然序号较晚的消息不得进入输入，选择 %v", selected)
	}
	if _, exists := selected[104]; exists {
		t.Fatalf("入库晚于触发消息的补入内容不得进入输入，选择 %v", selected)
	}
}
