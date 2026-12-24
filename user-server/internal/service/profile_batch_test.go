package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"sync"
	"testing"
	"time"

	"gorm.io/gorm"

	"hivemtk-user/internal/aiagent/llm"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/repository"
)

var profileBatchHubPattern = regexp.MustCompile(`hub_id=(\d+)`)

type profileBatchStubDispatcher struct {
	mu         sync.Mutex
	inputs     []string
	calls      map[uint]int
	requestIDs map[uint][]string
	handle     func(ctx context.Context, hubID uint, call int, transcript string) (string, error)
}

func newProfileBatchStubDispatcher(handle func(ctx context.Context, hubID uint, call int, transcript string) (string, error)) *profileBatchStubDispatcher {
	return &profileBatchStubDispatcher{calls: map[uint]int{}, requestIDs: map[uint][]string{}, handle: handle}
}

func profileBatchTranscriptHubID(transcript string) uint {
	matches := profileBatchHubPattern.FindAllStringSubmatch(transcript, -1)
	maxID := uint(0)
	for _, match := range matches {
		parsed, err := strconv.ParseUint(match[1], 10, 64)
		if err == nil && uint(parsed) > maxID {
			maxID = uint(parsed)
		}
	}
	return maxID
}

func (d *profileBatchStubDispatcher) DispatchStructured(ctx context.Context, request llm.DispatchRequest, output any) (*llm.DispatchResult, error) {
	transcript := ""
	if len(request.Messages) > 1 {
		transcript = request.Messages[1].Content
	}
	hubID := profileBatchTranscriptHubID(transcript)
	d.mu.Lock()
	d.inputs = append(d.inputs, transcript)
	d.calls[hubID]++
	call := d.calls[hubID]
	d.requestIDs[hubID] = append(d.requestIDs[hubID], request.RequestIdempotencyKey)
	d.mu.Unlock()
	content, err := d.handle(ctx, hubID, call, transcript)
	if err != nil {
		return &llm.DispatchResult{Model: request.Model}, err
	}
	if unmarshalErr := json.Unmarshal([]byte(content), output); unmarshalErr != nil {
		return &llm.DispatchResult{Content: content, Model: request.Model}, unmarshalErr
	}
	return &llm.DispatchResult{Content: content, Model: request.Model}, nil
}

func (d *profileBatchStubDispatcher) callCount(hubID uint) int {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.calls[hubID]
}

func (d *profileBatchStubDispatcher) requestIDsFor(hubID uint) []string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return append([]string(nil), d.requestIDs[hubID]...)
}

type profileBatchTestFixture struct {
	database   *gorm.DB
	ctx        context.Context
	tenantID   uint
	service    *CustomerProfileService
	account    *model.ChannelAccount
	agent      *model.AIAgent
	policy     *model.ProfileEvidencePolicy
	dispatcher *profileBatchStubDispatcher
	start      time.Time
}

func newProfileBatchTestFixture(t *testing.T, tenantID uint, dispatcher *profileBatchStubDispatcher) *profileBatchTestFixture {
	t.Helper()
	t.Setenv("CUSTOMER_PROFILE_DISABLED", "1")
	withTenantMode(t, tenant.ModeOn)
	database := testutil.NewTestDB(t,
		&model.MessageHub{},
		&model.AIAgent{},
		&model.CustomerProfileRule{},
		&model.Customer{},
		&model.CustomerProfileRun{},
		&model.CustomerProfileTask{},
		&model.CustomerTagAssignment{},
		&model.ChannelAccount{},
		&model.ProfileSubjectProgress{},
		&model.ProfileBatch{},
		&model.ProfileBatchMember{},
		&model.ProfileEvidencePolicy{},
		&model.ProfileTagReceipt{},
		&model.ProfileTagEvidence{},
		&model.ProfileTagSuggestion{},
		&model.ProfileTagVocabulary{},
	)
	ctx := tenant.OnlyTenant(t.Context(), tenantID)
	start := time.Now().UTC().Add(-48 * time.Hour)
	agent := &model.AIAgent{TenantID: tenantID, AgentCode: fmt.Sprintf("profile-batch-%d", tenantID), AgentType: string(model.AgentTypeCustomerProfile), Status: 1, LLMModel: "preferred-batch-model"}
	if err := database.WithContext(ctx).Create(agent).Error; err != nil {
		t.Fatalf("create agent: %v", err)
	}
	account := &model.ChannelAccount{
		ID: 41, TenantID: tenantID, Status: 1, DataScope: "{}",
		CustomerProfileAgentID: &agent.ID,
		PrivateProfileEnabled:  true, PrivateProfileMessageThreshold: 1,
		GroupProfileEnabled: true, GroupProfileMessageThreshold: 1,
	}
	if err := database.WithContext(ctx).Create(account).Error; err != nil {
		t.Fatalf("create account: %v", err)
	}
	policy := &model.ProfileEvidencePolicy{
		TenantID: tenantID, AccountID: 41, AgentID: agent.ID, GroupCode: "qq", Module: "profile",
		IsCurrent: true, Mode: "enforce", Version: 3, CutoverAt: &start, MaxHubID: 0, CreatedAt: start,
	}
	if err := database.WithContext(ctx).Create(policy).Error; err != nil {
		t.Fatalf("create policy: %v", err)
	}
	hubs := repository.NewMessageHubRepositoryWithDB(database)
	service := NewCustomerProfileService()
	service.gate = &AccountMessageGate{resolve: func(context.Context, AccountMessageScope) (*model.ChannelAccount, error) {
		return account, nil
	}}
	service.taskRepo = repository.NewCustomerProfileTaskRepositoryWithDB(database)
	service.hubRepo = hubs
	service.runRepo = repository.NewCustomerProfileRunRepositoryWithDB(database)
	service.custRepo = repository.NewCustomerRepository()
	service.agentRepo = repository.NewAIAgentRepositoryWithDB(database)
	service.ruleRepo = repository.NewCustomerProfileRuleRepositoryWithDB(database)
	service.assignmentRepo = repository.NewCustomerTagAssignmentRepositoryWithDB(database)
	service.evidenceRepo = repository.NewProfileTagEvidenceRepositoryWithDB(database)
	service.batchRepo = repository.NewProfileBatchRepositoryWithDB(database)
	service.evidenceJudge = &dispatcherProfileTagEvidenceJudge{dispatcher: dispatcher}
	service.history = NewMessageHistoryReader(hubs, repository.NewSessionMessageRepositoryWithDB(database))
	t.Cleanup(service.Stop)
	return &profileBatchTestFixture{database: database, ctx: ctx, tenantID: tenantID, service: service, account: account, agent: agent, policy: policy, dispatcher: dispatcher, start: start}
}

func (f *profileBatchTestFixture) addGroupHub(t *testing.T, hubID uint, groupID, sender, content string, createdAt, sentAt time.Time) model.MessageHub {
	t.Helper()
	hub := model.MessageHub{
		ID: hubID, TenantID: f.tenantID, GroupCode: "qq", AccountID: "41",
		MsgID: fmt.Sprintf("batch-%d-%d", f.tenantID, hubID), SenderID: sender, SenderName: sender,
		IsGroup: true, GroupID: groupID, ConversationID: "thread-" + sender,
		Direction: "inbound", Visibility: model.VisibilityPublic, MsgType: model.MsgTypeText,
		Content: content, CreatedAt: createdAt, SentAt: sentAt, UpdatedAt: createdAt,
		Extra: model.JSONMap{"account_namespace": AccountNamespaceChannel},
	}
	if err := f.database.WithContext(f.ctx).Create(&hub).Error; err != nil {
		t.Fatalf("create hub %d: %v", hubID, err)
	}
	return hub
}

func (f *profileBatchTestFixture) addVocabulary(t *testing.T, version uint, name, category string) {
	t.Helper()
	row := model.ProfileTagVocabulary{
		TenantID: f.tenantID, GroupCode: "qq", AccountID: 41, Version: version,
		Name: name, Category: category, Synonyms: model.JSONStrings{}, CreatedAt: f.start,
	}
	if err := f.database.WithContext(f.ctx).Create(&row).Error; err != nil {
		t.Fatalf("create vocabulary: %v", err)
	}
}

func (f *profileBatchTestFixture) enqueue(hubs ...model.MessageHub) {
	for index := range hubs {
		f.service.Enqueue(&hubs[index])
	}
}

func (f *profileBatchTestFixture) recoverNow(t *testing.T) {
	t.Helper()
	if err := f.service.recoverProfileMessages(f.ctx, time.Now(), 20); err != nil {
		t.Fatalf("recover profile batches: %v", err)
	}
}

func (f *profileBatchTestFixture) retryDueNow() {
	due := time.Now().Add(-time.Second)
	f.database.WithContext(f.ctx).Model(&model.ProfileBatch{}).
		Where("tenant_id = ? AND status = ?", f.tenantID, model.ProfileBatchStatusRetry).
		Update("next_attempt_at", due)
	f.database.WithContext(f.ctx).Model(&model.ProfileBatchMember{}).
		Where("tenant_id = ? AND state = ?", f.tenantID, model.ProfileBatchMemberPending).
		Update("next_attempt_at", due)
}

func (f *profileBatchTestFixture) newServiceInstance(dispatcher *profileBatchStubDispatcher) *CustomerProfileService {
	return &CustomerProfileService{
		queue: f.service.queue, gate: f.service.gate, taskRepo: f.service.taskRepo,
		hubRepo: f.service.hubRepo, runRepo: f.service.runRepo, custRepo: f.service.custRepo,
		agentRepo: f.service.agentRepo, ruleRepo: f.service.ruleRepo,
		assignmentRepo: f.service.assignmentRepo, evidenceRepo: f.service.evidenceRepo,
		batchRepo: f.service.batchRepo, history: f.service.history, judge: f.service.judge,
		evidenceJudge: &dispatcherProfileTagEvidenceJudge{dispatcher: dispatcher},
	}
}

func profileBatchSupportedOutput(hubID uint, tag string, category string, confidence float64, evidenceIDs ...uint) string {
	ids, _ := json.Marshal(evidenceIDs)
	return fmt.Sprintf(`{"hub_id":%d,"outcome":"supported","tags":[{"name":%q,"category":%q,"confidence":%v,"evidence_hub_ids":%s}]}`,
		hubID, tag, category, confidence, string(ids))
}

func profileBatchEmptyOutput(hubID uint) string {
	return fmt.Sprintf(`{"hub_id":%d,"outcome":"no_evidence","tags":[]}`, hubID)
}

func profileTestUnifiedID(sender string) string {
	return leadMiningUnifiedIDFor(normalizeServiceGroupCode("qq"), "41", sender)
}

func TestProfileBatchServiceEmitsIndependentRequestsAndCommitsAtomically(t *testing.T) {
	dispatcher := newProfileBatchStubDispatcher(func(_ context.Context, hubID uint, _ int, _ string) (string, error) {
		if hubID == 101 {
			return profileBatchEmptyOutput(101), nil
		}
		return profileBatchSupportedOutput(103, "游泳意向", "interest", 0.9, 103), nil
	})
	fixture := newProfileBatchTestFixture(t, 7, dispatcher)
	fixture.addVocabulary(t, 1, "游泳意向", "interest")
	now := time.Now().UTC()
	hub101 := fixture.addGroupHub(t, 101, "g-atomic", "甲", "你好", now.Add(-2*time.Minute), now.Add(-2*time.Minute))
	hub103 := fixture.addGroupHub(t, 103, "g-atomic", "甲", "想学游泳，求推荐课程", now.Add(-110*time.Second), now.Add(-110*time.Second))
	fixture.enqueue(hub101, hub103)
	fixture.recoverNow(t)

	if dispatcher.callCount(101) != 1 || dispatcher.callCount(103) != 1 {
		t.Fatalf("each member needs one independent request, calls 101=%d 103=%d", dispatcher.callCount(101), dispatcher.callCount(103))
	}
	ids101, ids103 := dispatcher.requestIDsFor(101), dispatcher.requestIDsFor(103)
	if len(ids101) != 1 || len(ids103) != 1 || ids101[0] == "" || ids103[0] == "" || ids101[0] == ids103[0] {
		t.Fatalf("members need distinct non-empty request IDs, 101=%v 103=%v", ids101, ids103)
	}
	var receipts []model.ProfileTagReceipt
	if err := fixture.database.WithContext(fixture.ctx).Where("tenant_id = ? AND hub_id IN ?", 7, []uint{101, 103}).Order("hub_id").Find(&receipts).Error; err != nil {
		t.Fatal(err)
	}
	if len(receipts) != 2 || receipts[0].FirstCompletedAt == nil || receipts[1].FirstCompletedAt == nil ||
		!receipts[0].FirstCompletedAt.Equal(*receipts[1].FirstCompletedAt) ||
		receipts[0].BatchID == nil || receipts[1].BatchID == nil || *receipts[0].BatchID != *receipts[1].BatchID {
		t.Fatalf("both members must settle in one batch commit with same completion time, receipts=%+v", receipts)
	}
	if receipts[0].ResultCode != "no_evidence" || receipts[0].EffectStatus != "none" ||
		receipts[1].ResultCode != "supported" || receipts[1].EffectStatus != "none" {
		t.Fatalf("unexpected receipt outcomes: %+v", receipts)
	}
	var assignments []model.CustomerTagAssignment
	if err := fixture.database.WithContext(fixture.ctx).Where("tenant_id = ?", 7).Find(&assignments).Error; err != nil {
		t.Fatal(err)
	}
	if len(assignments) != 1 || assignments[0].Tag != "游泳意向" || assignments[0].Source != "ai_profile" {
		t.Fatalf("batch must write only one supporting tag, assignments=%+v", assignments)
	}
	var evidence []model.ProfileTagEvidence
	if err := fixture.database.WithContext(fixture.ctx).Where("tenant_id = ?", 7).Find(&evidence).Error; err != nil {
		t.Fatal(err)
	}
	if len(evidence) != 1 || evidence[0].TriggerHubID != 103 || evidence[0].EvidenceHubID != 103 || evidence[0].AssignmentID != assignments[0].ID {
		t.Fatalf("evidence must link trigger and assignment, evidence=%+v", evidence)
	}
	var tasks []model.CustomerProfileTask
	if err := fixture.database.WithContext(fixture.ctx).Where("tenant_id = ? AND hub_id IN ?", 7, []uint{101, 103}).Order("hub_id").Find(&tasks).Error; err != nil {
		t.Fatal(err)
	}
	if len(tasks) != 2 || tasks[0].Status != model.CustomerProfileTaskCompleted || tasks[1].Status != model.CustomerProfileTaskCompleted {
		t.Fatalf("all batch members must finish together, tasks=%+v", tasks)
	}
	var batch model.ProfileBatch
	if err := fixture.database.WithContext(fixture.ctx).Where("tenant_id = ?", 7).First(&batch).Error; err != nil {
		t.Fatal(err)
	}
	if batch.Status != model.ProfileBatchStatusCompleted || batch.MemberCount != 2 || batch.ClaimToken != "" || batch.LeaseUntil != nil {
		t.Fatalf("batch must be completed and release token, batch=%+v", batch)
	}
	streamKey := customerProfileSubjectKey(&hub101)
	var progress model.ProfileSubjectProgress
	if err := fixture.database.WithContext(fixture.ctx).Where("tenant_id = ? AND stream_key = ?", 7, streamKey).First(&progress).Error; err != nil {
		t.Fatal(err)
	}
	if progress.LastSettledHubID != 103 || progress.LastSettledAt == nil {
		t.Fatalf("subject progress must settle through last hub, progress=%+v", progress)
	}
	customer, err := fixture.service.custRepo.GetByUnifiedID(fixture.ctx, profileTestUnifiedID("甲"))
	if err != nil || customer == nil {
		t.Fatalf("customer not created: %+v err=%v", customer, err)
	}
	tags := model.GetCustomerTags(customer)
	if len(tags) != 1 || tags[0] != "游泳意向" {
		t.Fatalf("customer main tags projection must include supported tag only, got %v", tags)
	}
}

func TestProfileBatchServiceReschedulesCommitHookFailure(t *testing.T) {
	dispatcher := newProfileBatchStubDispatcher(func(_ context.Context, hubID uint, _ int, _ string) (string, error) {
		return profileBatchSupportedOutput(101, "游泳意向", "interest", 0.8, 101), nil
	})
	fixture := newProfileBatchTestFixture(t, 20, dispatcher)
	fixture.addVocabulary(t, 1, "游泳意向", "interest")
	now := time.Now().UTC()
	hub := fixture.addGroupHub(t, 101, "g-hook", "甲", "想学游泳", now.Add(-2*time.Minute), now.Add(-2*time.Minute))
	hookCalls := 0
	fixture.service.beforeProfileBatchCommit = func(context.Context) error {
		hookCalls++
		if hookCalls == 1 {
			return errors.New("temporary commit check failure")
		}
		return nil
	}
	fixture.enqueue(hub)
	fixture.recoverNow(t)

	var batch model.ProfileBatch
	if err := fixture.database.WithContext(fixture.ctx).Where("tenant_id = ?", 20).First(&batch).Error; err != nil {
		t.Fatal(err)
	}
	if batch.Status != model.ProfileBatchStatusRetry || batch.ClaimToken != "" || batch.LeaseUntil != nil {
		t.Fatalf("commit hook failure must release batch for retry, batch=%+v", batch)
	}
	var member model.ProfileBatchMember
	if err := fixture.database.WithContext(fixture.ctx).Where("tenant_id = ?", 20).First(&member).Error; err != nil {
		t.Fatal(err)
	}
	if member.State != model.ProfileBatchMemberValidated || member.ResultJSON == "" {
		t.Fatalf("validated member must be retained across commit retry, member=%+v", member)
	}
	var assignmentCount int64
	fixture.database.WithContext(fixture.ctx).Model(&model.CustomerTagAssignment{}).Where("tenant_id = ?", 20).Count(&assignmentCount)
	if assignmentCount != 0 {
		t.Fatalf("failed hook must not write tags, assignments=%d", assignmentCount)
	}

	fixture.retryDueNow()
	fixture.recoverNow(t)
	if dispatcher.callCount(101) != 1 {
		t.Fatalf("retry must reuse validated result without re-inference, calls=%d", dispatcher.callCount(101))
	}
	if err := fixture.database.WithContext(fixture.ctx).Where("tenant_id = ? AND id = ?", 20, batch.ID).First(&batch).Error; err != nil || batch.Status != model.ProfileBatchStatusCompleted {
		t.Fatalf("retry must complete batch, batch=%+v err=%v", batch, err)
	}
	fixture.database.WithContext(fixture.ctx).Model(&model.CustomerTagAssignment{}).Where("tenant_id = ?", 20).Count(&assignmentCount)
	if assignmentCount != 1 {
		t.Fatalf("successful retry must commit one tag, assignments=%d", assignmentCount)
	}
}

func TestProfileBatchServiceRetriesFailedMemberAndReusesValidatedIntermediate(t *testing.T) {
	dispatcher := newProfileBatchStubDispatcher(func(_ context.Context, hubID uint, _ int, _ string) (string, error) {
		if hubID == 101 {
			return profileBatchSupportedOutput(101, "游泳意向", "interest", 0.8, 101), nil
		}
		return "", ErrProfileTagStructure
	})
	fixture := newProfileBatchTestFixture(t, 8, dispatcher)
	fixture.addVocabulary(t, 1, "游泳意向", "interest")
	now := time.Now().UTC()
	hub101 := fixture.addGroupHub(t, 101, "g-retry", "甲", "想学游泳，喜欢课程", now.Add(-2*time.Minute), now.Add(-2*time.Minute))
	hub103 := fixture.addGroupHub(t, 103, "g-retry", "甲", "游泳课怎么报名", now.Add(-110*time.Second), now.Add(-110*time.Second))
	fixture.enqueue(hub101, hub103)
	fixture.recoverNow(t)

	if dispatcher.callCount(101) != 1 || dispatcher.callCount(103) != 1 {
		t.Fatalf("first attempt calls 101=%d 103=%d", dispatcher.callCount(101), dispatcher.callCount(103))
	}
	var members []model.ProfileBatchMember
	if err := fixture.database.WithContext(fixture.ctx).Where("tenant_id = ?", 8).Order("hub_id").Find(&members).Error; err != nil {
		t.Fatal(err)
	}
	if len(members) != 2 || members[0].State != model.ProfileBatchMemberValidated || members[0].ResultJSON == "" ||
		members[1].State != model.ProfileBatchMemberPending || members[1].Attempts != 1 || members[1].NextAttemptAt == nil {
		t.Fatalf("failed member waits only itself while validated result is retained, members=%+v", members)
	}
	var assignmentCount, evidenceCount, completedReceipts int64
	fixture.database.WithContext(fixture.ctx).Model(&model.CustomerTagAssignment{}).Where("tenant_id = ?", 8).Count(&assignmentCount)
	fixture.database.WithContext(fixture.ctx).Model(&model.ProfileTagEvidence{}).Where("tenant_id = ?", 8).Count(&evidenceCount)
	fixture.database.WithContext(fixture.ctx).Model(&model.ProfileTagReceipt{}).Where("tenant_id = ? AND first_completed_at IS NOT NULL", 8).Count(&completedReceipts)
	if assignmentCount != 0 || evidenceCount != 0 || completedReceipts != 0 {
		t.Fatalf("intermediate result must not count as success: assignments=%d evidence=%d completed=%d", assignmentCount, evidenceCount, completedReceipts)
	}
	var batch model.ProfileBatch
	if err := fixture.database.WithContext(fixture.ctx).Where("tenant_id = ?", 8).First(&batch).Error; err != nil {
		t.Fatal(err)
	}
	if batch.Status != model.ProfileBatchStatusRetry || batch.ClaimToken != "" || batch.LeaseUntil != nil {
		t.Fatalf("retry batch must yield compute slots, batch=%+v", batch)
	}

	fixture.retryDueNow()
	fixture.recoverNow(t)
	if dispatcher.callCount(101) != 1 || dispatcher.callCount(103) != 2 {
		t.Fatalf("validated member must not be re-inferred, calls 101=%d 103=%d", dispatcher.callCount(101), dispatcher.callCount(103))
	}

	fixture.retryDueNow()
	fixture.recoverNow(t)
	if dispatcher.callCount(101) != 1 || dispatcher.callCount(103) != 3 {
		t.Fatalf("final attempt calls 101=%d 103=%d", dispatcher.callCount(101), dispatcher.callCount(103))
	}
	var receipts []model.ProfileTagReceipt
	if err := fixture.database.WithContext(fixture.ctx).Where("tenant_id = ? AND hub_id IN ?", 8, []uint{101, 103}).Order("hub_id").Find(&receipts).Error; err != nil {
		t.Fatal(err)
	}
	if len(receipts) != 2 || receipts[0].ResultCode != "supported" || receipts[0].EffectStatus != "none" || receipts[0].FirstCompletedAt == nil ||
		receipts[1].ResultCode != "invalid_structure" || receipts[1].EffectStatus != "review" || receipts[1].FirstCompletedAt != nil {
		t.Fatalf("isolated member must settle as review with validated member completion, receipts=%+v", receipts)
	}
	var tasks []model.CustomerProfileTask
	if err := fixture.database.WithContext(fixture.ctx).Where("tenant_id = ? AND hub_id IN ?", 8, []uint{101, 103}).Order("hub_id").Find(&tasks).Error; err != nil {
		t.Fatal(err)
	}
	if len(tasks) != 2 || tasks[0].Status != model.CustomerProfileTaskCompleted || tasks[1].Status != model.CustomerProfileTaskReview || tasks[1].Disposition != "invalid_structure" {
		t.Fatalf("task states must distinguish completed and review, tasks=%+v", tasks)
	}
	if err := fixture.database.WithContext(fixture.ctx).Model(&model.CustomerTagAssignment{}).Where("tenant_id = ?", 8).Count(&assignmentCount).Error; err != nil || assignmentCount != 1 {
		t.Fatalf("only validated member writes one tag, count=%d err=%v", assignmentCount, err)
	}
	if err := fixture.database.WithContext(fixture.ctx).Model(&model.ProfileTagEvidence{}).Where("tenant_id = ?", 8).Count(&evidenceCount).Error; err != nil || evidenceCount != 1 {
		t.Fatalf("only validated member writes evidence, count=%d err=%v", evidenceCount, err)
	}
	var progress model.ProfileSubjectProgress
	if err := fixture.database.WithContext(fixture.ctx).Where("tenant_id = ? AND stream_key = ?", 8, customerProfileSubjectKey(&hub101)).First(&progress).Error; err != nil || progress.LastSettledHubID != 103 {
		t.Fatalf("review member advances subject progress after settlement, progress=%+v err=%v", progress, err)
	}
	if err := fixture.database.WithContext(fixture.ctx).Where("tenant_id = ? AND id = ?", 8, batch.ID).First(&batch).Error; err != nil || batch.Status != model.ProfileBatchStatusCompleted {
		t.Fatalf("batch must complete after all members have disposition, batch=%+v err=%v", batch, err)
	}
}

func TestProfileBatchServiceRejectsStaleExecutorCommit(t *testing.T) {
	started := make(chan struct{}, 1)
	release := make(chan struct{})
	dispatcher := newProfileBatchStubDispatcher(func(ctx context.Context, hubID uint, _ int, _ string) (string, error) {
		select {
		case started <- struct{}{}:
		default:
		}
		select {
		case <-release:
		case <-ctx.Done():
			return "", ctx.Err()
		}
		return profileBatchSupportedOutput(101, "游泳意向", "interest", 0.9, 101), nil
	})
	fixture := newProfileBatchTestFixture(t, 9, dispatcher)
	fixture.addVocabulary(t, 1, "游泳意向", "interest")
	now := time.Now().UTC()
	hub := fixture.addGroupHub(t, 101, "g-stale", "甲", "想学游泳", now.Add(-2*time.Minute), now.Add(-2*time.Minute))
	fixture.enqueue(hub)
	finished := make(chan error, 1)
	go func() {
		finished <- fixture.service.recoverProfileMessages(fixture.ctx, time.Now(), 20)
	}()
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("judge did not start")
	}
	var batch model.ProfileBatch
	if err := fixture.database.WithContext(fixture.ctx).Where("tenant_id = ?", 9).First(&batch).Error; err != nil {
		t.Fatal(err)
	}
	newLease := time.Now().Add(time.Hour)
	if err := fixture.database.WithContext(fixture.ctx).Model(&model.ProfileBatch{}).
		Where("tenant_id = ? AND id = ?", 9, batch.ID).
		Updates(map[string]any{"claim_token": "stale-new-generation", "generation": gorm.Expr("generation + 1"), "lease_until": newLease}).Error; err != nil {
		t.Fatal(err)
	}
	close(release)
	select {
	case err := <-finished:
		if err != nil {
			t.Fatalf("recover returned %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("recover did not finish")
	}
	var customerCount, assignmentCount, evidenceCount, progressCount, completedReceipts int64
	fixture.database.WithContext(fixture.ctx).Model(&model.Customer{}).Where("tenant_id = ?", 9).Count(&customerCount)
	fixture.database.WithContext(fixture.ctx).Model(&model.CustomerTagAssignment{}).Where("tenant_id = ?", 9).Count(&assignmentCount)
	fixture.database.WithContext(fixture.ctx).Model(&model.ProfileTagEvidence{}).Where("tenant_id = ?", 9).Count(&evidenceCount)
	fixture.database.WithContext(fixture.ctx).Model(&model.ProfileSubjectProgress{}).Where("tenant_id = ?", 9).Count(&progressCount)
	fixture.database.WithContext(fixture.ctx).Model(&model.ProfileTagReceipt{}).Where("tenant_id = ? AND first_completed_at IS NOT NULL", 9).Count(&completedReceipts)
	if customerCount != 0 || assignmentCount != 0 || evidenceCount != 0 || progressCount != 0 || completedReceipts != 0 {
		t.Fatalf("stale executor wrote projections: customer=%d assignment=%d evidence=%d progress=%d completed=%d",
			customerCount, assignmentCount, evidenceCount, progressCount, completedReceipts)
	}
	var task model.CustomerProfileTask
	if err := fixture.database.WithContext(fixture.ctx).Where("tenant_id = ? AND hub_id = ?", 9, 101).First(&task).Error; err != nil || task.Status != model.CustomerProfileTaskProcessing {
		t.Fatalf("stale executor must not settle task, task=%+v err=%v", task, err)
	}
	if err := fixture.database.WithContext(fixture.ctx).Where("tenant_id = ? AND id = ?", 9, batch.ID).First(&batch).Error; err != nil ||
		batch.Status != model.ProfileBatchStatusProcessing || batch.ClaimToken != "stale-new-generation" {
		t.Fatalf("batch must remain owned by new generation, batch=%+v err=%v", batch, err)
	}
}

func TestProfileBatchServiceRecordsCommitTimeForDeadline(t *testing.T) {
	t.Run("late commit", func(t *testing.T) {
		dispatcher := newProfileBatchStubDispatcher(func(_ context.Context, hubID uint, _ int, _ string) (string, error) {
			return profileBatchSupportedOutput(101, "游泳意向", "interest", 0.9, 101), nil
		})
		fixture := newProfileBatchTestFixture(t, 10, dispatcher)
		fixture.addVocabulary(t, 1, "游泳意向", "interest")
		arrival := time.Now().UTC().Add(-1799 * time.Second)
		hub := fixture.addGroupHub(t, 101, "g-late", "甲", "想学游泳", arrival, arrival)
		fixture.service.beforeProfileBatchCommit = func(context.Context) error {
			time.Sleep(1500 * time.Millisecond)
			return nil
		}
		fixture.enqueue(hub)
		fixture.recoverNow(t)
		var receipt model.ProfileTagReceipt
		if err := fixture.database.WithContext(fixture.ctx).Where("tenant_id = ? AND hub_id = ?", 10, 101).First(&receipt).Error; err != nil {
			t.Fatal(err)
		}
		deadline := arrival.Add(1800 * time.Second)
		if receipt.FirstCompletedAt == nil || receipt.EffectStatus != "none" || !receipt.FirstCompletedAt.After(deadline) {
			t.Fatalf("late commit must be completed with commit time after deadline, receipt=%+v deadline=%v", receipt, deadline)
		}
		var task model.CustomerProfileTask
		if err := fixture.database.WithContext(fixture.ctx).Where("tenant_id = ? AND hub_id = ?", 10, 101).First(&task).Error; err != nil || task.Status != model.CustomerProfileTaskCompleted {
			t.Fatalf("late but valid commit still completes task, task=%+v err=%v", task, err)
		}
	})
	t.Run("on time commit", func(t *testing.T) {
		dispatcher := newProfileBatchStubDispatcher(func(_ context.Context, hubID uint, _ int, _ string) (string, error) {
			return profileBatchEmptyOutput(hubID), nil
		})
		fixture := newProfileBatchTestFixture(t, 11, dispatcher)
		arrival := time.Now().UTC().Add(-1700 * time.Second)
		hub := fixture.addGroupHub(t, 101, "g-ontime", "甲", "你好", arrival, arrival)
		fixture.enqueue(hub)
		fixture.recoverNow(t)
		var receipt model.ProfileTagReceipt
		if err := fixture.database.WithContext(fixture.ctx).Where("tenant_id = ? AND hub_id = ?", 11, 101).First(&receipt).Error; err != nil {
			t.Fatal(err)
		}
		deadline := arrival.Add(1800 * time.Second)
		if receipt.FirstCompletedAt == nil || receipt.FirstCompletedAt.After(deadline) {
			t.Fatalf("on-time commit must complete by deadline, receipt=%+v deadline=%v", receipt, deadline)
		}
	})
}

func TestProfileBatchServiceMergesSameCustomerAcrossGroupsWithoutOverwritingNewerFacts(t *testing.T) {
	newStarted := make(chan struct{}, 1)
	oldStarted := make(chan struct{}, 1)
	oldRelease := make(chan struct{})
	dispatcher := newProfileBatchStubDispatcher(func(ctx context.Context, hubID uint, _ int, _ string) (string, error) {
		if hubID == 101 {
			select {
			case oldStarted <- struct{}{}:
			default:
			}
			select {
			case <-oldRelease:
			case <-ctx.Done():
				return "", ctx.Err()
			}
			return profileBatchSupportedOutput(101, "游泳意向", "interest", 0.9, 101), nil
		}
		select {
		case newStarted <- struct{}{}:
		default:
		}
		return profileBatchSupportedOutput(203, "游泳意向", "interest", 0.7, 203), nil
	})
	fixture := newProfileBatchTestFixture(t, 12, dispatcher)
	fixture.addVocabulary(t, 1, "游泳意向", "interest")
	customer := model.Customer{TenantID: 12, ID: "customer-12", Name: "甲", UnifiedID: profileTestUnifiedID("甲"), Tags: `["人工标签"]`}
	if err := fixture.database.WithContext(fixture.ctx).Create(&customer).Error; err != nil {
		t.Fatal(err)
	}
	manual := model.CustomerTagAssignment{
		TenantID: 12, CustomerID: customer.ID, Tag: "人工标签", Category: "behavioral",
		Source: "user", Confidence: 0.95, Sources: map[string]model.CRMTagSource{"user": {Category: "behavioral", Confidence: 0.95}},
	}
	if err := fixture.database.WithContext(fixture.ctx).Create(&manual).Error; err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	hubNew := fixture.addGroupHub(t, 203, "g-new", "甲", "想学游泳新课", now.Add(-2*time.Minute), now.Add(-10*time.Second))
	hubOld := fixture.addGroupHub(t, 101, "g-old", "甲", "想学游泳旧课", now.Add(-3*time.Minute), now.Add(-2*time.Minute))
	fixture.enqueue(hubOld, hubNew)
	finished := make(chan error, 1)
	go func() {
		finished <- fixture.service.recoverProfileMessages(fixture.ctx, time.Now(), 20)
	}()
	for name, channel := range map[string]chan struct{}{"new": newStarted, "old": oldStarted} {
		select {
		case <-channel:
		case <-time.After(5 * time.Second):
			t.Fatalf("%s group inference did not start concurrently", name)
		}
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		var receipt model.ProfileTagReceipt
		err := fixture.database.WithContext(fixture.ctx).Where("tenant_id = ? AND hub_id = ?", 12, 203).First(&receipt).Error
		if err == nil && receipt.FirstCompletedAt != nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("newer group batch did not commit while older group is still inferring, err=%v", err)
		}
		time.Sleep(20 * time.Millisecond)
	}
	close(oldRelease)
	select {
	case err := <-finished:
		if err != nil {
			t.Fatalf("recover returned %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("recover did not finish")
	}
	var assignments []model.CustomerTagAssignment
	if err := fixture.database.WithContext(fixture.ctx).Where("tenant_id = ? AND customer_id = ?", 12, customer.ID).Order("tag").Find(&assignments).Error; err != nil {
		t.Fatal(err)
	}
	byTag := map[string]model.CustomerTagAssignment{}
	for _, assignment := range assignments {
		byTag[assignment.Tag] = assignment
	}
	if manualAfter, exists := byTag["人工标签"]; !exists || manualAfter.Source != "user" || manualAfter.Confidence != 0.95 {
		t.Fatalf("manual fact must remain intact, got %+v", manualAfter)
	}
	swim, exists := byTag["游泳意向"]
	if !exists || swim.Confidence != 0.7 || swim.Source != "ai_profile" {
		t.Fatalf("newer group fact must not be overwritten by late older batch, got %+v", swim)
	}
	var evidenceRows []model.ProfileTagEvidence
	if err := fixture.database.WithContext(fixture.ctx).Where("tenant_id = ? AND customer_id = ? AND tag = ?", 12, customer.ID, "游泳意向").Order("trigger_hub_id").Find(&evidenceRows).Error; err != nil {
		t.Fatal(err)
	}
	if len(evidenceRows) != 2 || evidenceRows[0].TriggerHubID != 101 || evidenceRows[1].TriggerHubID != 203 {
		t.Fatalf("both group sources must remain queryable, evidence=%+v", evidenceRows)
	}
	for _, row := range evidenceRows {
		if row.AssignmentID != swim.ID {
			t.Fatalf("merged sources must link one association, row=%+v assignment=%s", row, swim.ID)
		}
	}
	var refreshed model.Customer
	if err := fixture.database.WithContext(fixture.ctx).Where("tenant_id = ? AND id = ?", 12, customer.ID).First(&refreshed).Error; err != nil {
		t.Fatal(err)
	}
	tags := model.GetCustomerTags(&refreshed)
	foundManual, foundSwim := false, false
	for _, tag := range tags {
		if tag == "人工标签" {
			foundManual = true
		}
		if tag == "游泳意向" {
			foundSwim = true
		}
	}
	if !foundManual || !foundSwim {
		t.Fatalf("customer projection must merge manual and profile tags, got %v", tags)
	}
}

func TestProfileBatchServiceCapsConcurrentBatchesAcrossInstances(t *testing.T) {
	var mu sync.Mutex
	meta := map[uint]struct {
		group  string
		sender string
	}{}
	activeTotal, maxTotal := 0, 0
	activeGroups := map[string]int{}
	maxGroup := 0
	activeSubjects := map[string]int{}
	maxSubject := 0
	started := make(chan uint, 64)
	release := make(chan struct{})
	dispatcher := newProfileBatchStubDispatcher(func(ctx context.Context, hubID uint, _ int, _ string) (string, error) {
		mu.Lock()
		info := meta[hubID]
		activeTotal++
		if activeTotal > maxTotal {
			maxTotal = activeTotal
		}
		activeGroups[info.group]++
		if activeGroups[info.group] > maxGroup {
			maxGroup = activeGroups[info.group]
		}
		subjectKey := info.group + ":" + info.sender
		activeSubjects[subjectKey]++
		if activeSubjects[subjectKey] > maxSubject {
			maxSubject = activeSubjects[subjectKey]
		}
		mu.Unlock()
		select {
		case started <- hubID:
		default:
		}
		defer func() {
			mu.Lock()
			activeTotal--
			activeGroups[info.group]--
			activeSubjects[subjectKey]--
			mu.Unlock()
		}()
		select {
		case <-release:
		case <-ctx.Done():
			return "", ctx.Err()
		}
		return profileBatchEmptyOutput(hubID), nil
	})
	fixture := newProfileBatchTestFixture(t, 13, dispatcher)
	now := time.Now().UTC()
	hubID := uint(1)
	hubs := make([]model.MessageHub, 0, 36)
	for groupIndex := range 12 {
		groupID := fmt.Sprintf("g-conc-%d", groupIndex)
		for senderIndex := range 3 {
			sender := fmt.Sprintf("sender-%d", senderIndex)
			hub := fixture.addGroupHub(t, hubID, groupID, sender, fmt.Sprintf("hello-%d-%d", groupIndex, senderIndex), now.Add(-2*time.Minute), now.Add(-2*time.Minute))
			meta[hubID] = struct {
				group  string
				sender string
			}{group: groupID, sender: sender}
			hubs = append(hubs, hub)
			hubID++
		}
	}
	fixture.enqueue(hubs...)
	ctx, cancel := context.WithCancel(fixture.ctx)
	defer cancel()
	second := fixture.newServiceInstance(dispatcher)
	errs := make(chan error, 2)
	go func() { errs <- fixture.service.recoverProfileMessages(ctx, time.Now(), 20) }()
	go func() { errs <- second.recoverProfileMessages(ctx, time.Now(), 20) }()
	for startedCount := 0; startedCount < 8; {
		select {
		case <-started:
			startedCount++
		case <-time.After(5 * time.Second):
			t.Fatalf("expected 8 concurrent batches, saw %d", startedCount)
		}
	}
	time.Sleep(200 * time.Millisecond)
	mu.Lock()
	if activeTotal != 8 || maxTotal != 8 || maxGroup > 2 || maxSubject > 1 {
		t.Fatalf("slot envelope violated: activeTotal=%d maxTotal=%d maxGroup=%d maxSubject=%d", activeTotal, maxTotal, maxGroup, maxSubject)
	}
	mu.Unlock()
	var activeBatches []model.ProfileBatch
	if err := fixture.database.WithContext(fixture.ctx).Where("tenant_id = ? AND status = ? AND lease_until > ?", 13, model.ProfileBatchStatusProcessing, time.Now()).Find(&activeBatches).Error; err != nil {
		t.Fatal(err)
	}
	if len(activeBatches) != 8 {
		t.Fatalf("database must show exactly 8 active batches, got %d", len(activeBatches))
	}
	batchGroups := map[string]int{}
	subjects := map[string]int{}
	for _, batch := range activeBatches {
		batchGroups[batch.GroupID]++
		subjects[batch.SubjectKey]++
	}
	for group, count := range batchGroups {
		if count > 2 {
			t.Fatalf("group %s exceeded two slots: %d", group, count)
		}
	}
	for subject, count := range subjects {
		if count > 1 {
			t.Fatalf("subject %s exceeded one slot: %d", subject, count)
		}
	}
	cancel()
	for range 2 {
		select {
		case err := <-errs:
			if err != nil && !errors.Is(err, context.Canceled) {
				t.Fatalf("recover returned %v", err)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("recover goroutine did not stop")
		}
	}
}

func TestProfileBatchServiceLegacyCursorDoesNotSkipOtherSpeaker(t *testing.T) {
	result := &customerProfileJudgement{Tags: []customerProfileTag{{Tag: "关注价格"}}}
	judge := &stubCustomerProfileJudge{results: []*customerProfileJudgement{result, result}}
	fixture := newProfileTaskFixture(t, true, judge)
	fixture.account.GroupProfileMessageThreshold = 1
	now := time.Now().UTC()
	old := now.Add(-2 * time.Minute)
	hubLow := &model.MessageHub{
		TenantID: 7, GroupCode: "qq", AccountID: "41", MsgID: "legacy-low",
		SenderID: "乙", SenderName: "乙", ConversationID: fixture.conversation, IsGroup: true, GroupID: fixture.conversation,
		Direction: "inbound", Visibility: model.VisibilityPublic, MsgType: model.MsgTypeText,
		Content: "价格多少", SentAt: old, CreatedAt: old, Extra: model.JSONMap{"account_namespace": AccountNamespaceChannel},
	}
	if err := fixture.service.hubRepo.Create(fixture.ctx, hubLow); err != nil {
		t.Fatal(err)
	}
	hubHigh := &model.MessageHub{
		TenantID: 7, GroupCode: "qq", AccountID: "41", MsgID: "legacy-high",
		SenderID: "甲", SenderName: "甲", ConversationID: fixture.conversation, IsGroup: true, GroupID: fixture.conversation,
		Direction: "inbound", Visibility: model.VisibilityPublic, MsgType: model.MsgTypeText,
		Content: "想了解价格", SentAt: old, CreatedAt: old, Extra: model.JSONMap{"account_namespace": AccountNamespaceChannel},
	}
	if err := fixture.service.hubRepo.Create(fixture.ctx, hubHigh); err != nil {
		t.Fatal(err)
	}
	if hubLow.ID >= hubHigh.ID {
		t.Fatalf("test requires low hub for second speaker, low=%d high=%d", hubLow.ID, hubHigh.ID)
	}
	fixture.service.Enqueue(hubHigh)
	fixture.processQueuedProfile(t, hubHigh.ID)
	run, err := fixture.service.runRepo.GetByConversation(fixture.ctx, fixture.account.ID, fixture.conversation+":sender:甲")
	if err != nil || run == nil || run.LastMessageID != hubHigh.ID || judge.calls != 1 {
		t.Fatalf("high hub speaker should set per-speaker cursor, run=%+v err=%v calls=%d", run, err, judge.calls)
	}
	fixture.service.Enqueue(hubLow)
	fixture.processQueuedProfile(t, hubLow.ID)
	if judge.calls != 2 {
		t.Fatalf("other speaker with lower hub must not be skipped by legacy cursor, calls=%d", judge.calls)
	}
	customerLow, err := fixture.service.custRepo.GetByUnifiedID(fixture.ctx, profileTestUnifiedID("乙"))
	if err != nil || customerLow == nil {
		t.Fatalf("low hub customer missing: %+v err=%v", customerLow, err)
	}
	assignments, err := fixture.service.assignmentRepo.ListByCustomerID(fixture.ctx, customerLow.ID)
	if err != nil || len(assignments) != 1 || assignments[0].Tag != "关注价格" {
		t.Fatalf("low hub speaker must get tag, assignments=%+v err=%v", assignments, err)
	}
	runs, err := fixture.service.runRepo.ListByConversationPrefix(fixture.ctx, fixture.account.ID, fixture.conversation+":sender:")
	if err == nil && len(runs) >= 2 {
		seen := map[string]uint{}
		for _, run := range runs {
			seen[run.ConversationID] = run.LastMessageID
		}
		if seen[fixture.conversation+":sender:甲"] != hubHigh.ID || seen[fixture.conversation+":sender:乙"] != hubLow.ID {
			t.Fatalf("群聊跨发言人应各自维护独立游标，实际 %v", seen)
		}
	}
}
