package service

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"gorm.io/gorm"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/repository"
)

type profileRetryJudge struct {
	retryError error
	attempts   []bool
}

func (judge *profileRetryJudge) Judge(_ context.Context, request customerProfileJudgeRequest) (*customerProfileJudgement, error) {
	judge.attempts = append(judge.attempts, request.Retry)
	if request.Retry {
		return nil, judge.retryError
	}
	return &customerProfileJudgement{Tags: []customerProfileTag{{Tag: "客户"}}}, nil
}

func TestCustomerProfileJudge_RetryErrorIsNotAnEmptyResult(t *testing.T) {
	retryError := errors.New("画像重试超时")
	judge := &profileRetryJudge{retryError: retryError}
	service := &CustomerProfileService{judge: judge}
	_, tags, err := service.judgeWithFallback(t.Context(), &model.AIAgent{ID: 7}, nil, &model.Customer{}, &model.MessageHub{}, "价格是多少？")
	if len(judge.attempts) != 2 || judge.attempts[0] || !judge.attempts[1] {
		t.Fatalf("泛化标签被丢弃后应仅重试一次，实际重试标记 %v", judge.attempts)
	}
	if !errors.Is(err, retryError) || len(tags) != 0 {
		t.Fatalf("重试失败应保留原错误且不产出标签，实际错误 %v，标签 %v", err, tags)
	}
}

func TestCustomerProfileJudge_ValidEmptyResultCompletesWithoutRetry(t *testing.T) {
	judge := &stubCustomerProfileJudge{results: []*customerProfileJudgement{{Tags: []customerProfileTag{}, ValidEmptyTags: true}}}
	service := &CustomerProfileService{judge: judge}
	_, tags, err := service.judgeWithFallback(t.Context(), &model.AIAgent{ID: 7}, nil, &model.Customer{}, &model.MessageHub{}, "你好")
	if err != nil || len(tags) != 0 || judge.calls != 1 {
		t.Fatalf("合法空数组不应重试，实际错误 %v，标签 %v，调用 %d 次", err, tags, judge.calls)
	}
}

func TestCustomerProfileJudge_EmptyWithoutExplicitArrayIsInvalid(t *testing.T) {
	judge := &stubCustomerProfileJudge{results: []*customerProfileJudgement{
		{Tags: []customerProfileTag{{Tag: "客户"}}},
		{Tags: []customerProfileTag{}},
	}}
	service := &CustomerProfileService{judge: judge}
	_, tags, err := service.judgeWithFallback(t.Context(), &model.AIAgent{ID: 7}, nil, &model.Customer{}, &model.MessageHub{}, "你好")
	if err == nil || len(tags) != 0 || judge.calls != 2 {
		t.Fatalf("未明确返回空数组的无标签结果应进入错误状态，错误 %v，标签 %v，调用 %d 次", err, tags, judge.calls)
	}
}

type profileProcessingFixture struct {
	database     *gorm.DB
	ctx          context.Context
	service      *CustomerProfileService
	account      *model.ChannelAccount
	conversation string
	inbound      func(*testing.T, int) []model.MessageHub
}

func newProfileProcessingFixture(t *testing.T, group bool, judge customerProfileJudge) *profileProcessingFixture {
	t.Helper()
	database := testutil.NewTestDB(t, &model.MessageHub{}, &model.AIAgent{}, &model.CustomerProfileRule{},
		&model.Customer{}, &model.CustomerProfileRun{}, &model.CustomerTagAssignment{})
	ctx := tenant.OnlyTenant(t.Context(), 7)
	agent := &model.AIAgent{TenantID: 7, AgentCode: "profile-processing", AgentType: string(model.AgentTypeCustomerProfile), Status: 1}
	agents := repository.NewAIAgentRepositoryWithDB(database)
	if err := agents.Create(ctx, agent); err != nil {
		t.Fatalf("创建画像智能体失败 %v", err)
	}
	account := &model.ChannelAccount{
		ID: 41, TenantID: 7, Status: 1, CustomerProfileAgentID: &agent.ID,
		PrivateProfileEnabled: true, PrivateProfileMessageThreshold: 20,
		GroupProfileEnabled: true, GroupProfileMessageThreshold: 50,
	}
	hubs := repository.NewMessageHubRepositoryWithDB(database)
	service := &CustomerProfileService{
		gate: &AccountMessageGate{resolve: func(context.Context, AccountMessageScope) (*model.ChannelAccount, error) {
			return account, nil
		}},
		hubRepo:        hubs,
		runRepo:        repository.NewCustomerProfileRunRepositoryWithDB(database),
		custRepo:       repository.NewCustomerRepository(),
		agentRepo:      agents,
		ruleRepo:       repository.NewCustomerProfileRuleRepositoryWithDB(database),
		assignmentRepo: repository.NewCustomerTagAssignmentRepositoryWithDB(database),
		history:        NewMessageHistoryReader(hubs, repository.NewSessionMessageRepositoryWithDB(database)),
		judge:          judge,
	}
	conversation := "profile-chat"
	groupID := ""
	if group {
		groupID = "profile-group"
		conversation = groupID
	}
	sequence := 0
	inbound := func(t *testing.T, count int) []model.MessageHub {
		t.Helper()
		messages := make([]model.MessageHub, count)
		for index := range messages {
			sequence++
			messages[index] = model.MessageHub{
				TenantID: 7, GroupCode: "qq", AccountID: "41", SenderID: "profile-buyer",
				ConversationID: "profile-chat", IsGroup: group, GroupID: groupID,
				Direction: "inbound", MsgType: model.MsgTypeText, Content: "价格是多少？",
				MsgID: fmt.Sprintf("profile-message-%d", sequence), SentAt: time.Unix(int64(sequence), 0),
				Extra: model.JSONMap{"account_namespace": AccountNamespaceChannel},
			}
		}
		if err := database.WithContext(ctx).Create(&messages).Error; err != nil {
			t.Fatalf("写入 %d 条测试消息失败 %v", count, err)
		}
		return messages
	}
	return &profileProcessingFixture{database: database, ctx: ctx, service: service, account: account, conversation: conversation, inbound: inbound}
}

func (fixture *profileProcessingFixture) latestRun(t *testing.T) *model.CustomerProfileRun {
	t.Helper()
	run, err := fixture.service.runRepo.GetByConversation(fixture.ctx, fixture.account.ID, fixture.conversation)
	if err != nil {
		t.Fatalf("应能读取画像运行记录，错误 %v", err)
	}
	if run != nil {
		return run
	}
	runs, err := fixture.service.runRepo.ListByConversationPrefix(fixture.ctx, fixture.account.ID, fixture.conversation+":sender:")
	if err != nil || len(runs) == 0 {
		t.Fatalf("应能读取画像运行记录，实际记录 %v，错误 %v", run, err)
	}
	return &runs[len(runs)-1]
}

func TestCustomerProfileProcess_RetryFailurePreservesCursorUntilRecovery(t *testing.T) {
	retryError := errors.New("画像重试超时")
	fixture := newProfileProcessingFixture(t, false, &profileRetryJudge{retryError: retryError})
	fixture.account.PrivateProfileMessageThreshold = 1
	service, ctx := fixture.service, fixture.ctx
	messages := fixture.inbound(t, 2)
	previous := &model.CustomerProfileRun{
		ChannelAccountID: fixture.account.ID, ConversationID: fixture.conversation,
		LastMessageID: messages[0].ID, Status: "completed",
	}
	if err := service.runRepo.Upsert(ctx, previous); err != nil {
		t.Fatalf("写入上次成功游标失败 %v", err)
	}
	complete, _, err := service.processProfileHub(ctx, &messages[1], nil, true)
	failed := fixture.latestRun(t)
	if complete || !errors.Is(err, retryError) || failed.Status != "failed" || !strings.Contains(failed.Error, retryError.Error()) ||
		failed.LastMessageID != previous.LastMessageID || failed.LastRunAt == nil || failed.MessageCount != 1 {
		t.Fatalf("重试失败应记录错误并保留游标 %d，实际错误 %v，状态 %q，记录错误 %q，游标 %d，消息数 %d", previous.LastMessageID, err, failed.Status, failed.Error, failed.LastMessageID, failed.MessageCount)
	}
	assignments, err := service.assignmentRepo.ListByCustomerID(ctx, failed.CustomerID)
	if err != nil || len(assignments) != 0 {
		t.Fatalf("失败时不应写标签，实际 %d 条，错误 %v", len(assignments), err)
	}
	recovered := &stubCustomerProfileJudge{results: []*customerProfileJudgement{{Tags: []customerProfileTag{{Tag: "关注价格"}}}}}
	service.judge = recovered
	if complete, retryAt, err := service.processProfileHub(ctx, &messages[1], nil, true); err != nil || complete || !retryAt.Equal(failed.LastRunAt.Add(customerProfileRetryBackoff)) || recovered.calls != 0 {
		t.Fatalf("退避期内应延后判定，实际完成 %t，重试时间 %v，调用 %d 次，错误 %v", complete, retryAt, recovered.calls, err)
	}
	backoffElapsed := time.Now().Add(-customerProfileRetryBackoff - time.Minute)
	failed.LastRunAt = &backoffElapsed
	failed.ID = 0
	if err := service.runRepo.Upsert(ctx, failed); err != nil {
		t.Fatalf("设置已过退避期的失败记录出错 %v", err)
	}
	if complete, _, err := service.processProfileHub(ctx, &messages[1], nil, true); err != nil || !complete {
		t.Fatalf("恢复后处理同一批消息失败 %v", err)
	}
	completed := fixture.latestRun(t)
	if recovered.calls != 1 || completed.Status != "completed" || completed.Error != "" || completed.LastMessageID != messages[1].ID || completed.CustomerID != failed.CustomerID {
		t.Fatalf("恢复后应仅判定一次并推进同一客户的游标，实际调用 %d 次，记录 %+v", recovered.calls, completed)
	}
	assignments, err = service.assignmentRepo.ListByCustomerID(ctx, completed.CustomerID)
	if err != nil || len(assignments) != 1 || assignments[0].Tag != "关注价格" || assignments[0].Source != "ai_profile" {
		t.Fatalf("恢复后应补齐一条画像标签，实际 %v，错误 %v", assignments, err)
	}
	customer, err := service.custRepo.GetByID(ctx, completed.CustomerID)
	if err != nil || customer == nil {
		t.Fatalf("恢复后客户主表应同步画像标签，实际客户 %v，错误 %v", customer, err)
	}
	if tags := model.GetCustomerTags(customer); len(tags) != 1 || tags[0] != "关注价格" {
		t.Fatalf("恢复后客户主表应仅有关注价格标签，实际 %v", tags)
	}
}

func TestCustomerProfileProcess_StrictThresholdBeforeLLM(t *testing.T) {
	for _, scenario := range []struct {
		name      string
		group     bool
		threshold int
	}{
		{name: "单聊", threshold: 20},
		{name: "群聊", group: true, threshold: 50},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			result := &customerProfileJudgement{Tags: []customerProfileTag{{Tag: "关注价格"}}}
			judge := &stubCustomerProfileJudge{results: []*customerProfileJudgement{result}}
			fixture := newProfileProcessingFixture(t, scenario.group, judge)
			below := fixture.inbound(t, scenario.threshold-1)
			latest := &below[len(below)-1]
			if complete, _, err := fixture.service.processProfileHub(fixture.ctx, latest, nil, true); err != nil || !complete {
				t.Fatalf("阈值前消息应正常消费，错误 %v", err)
			}
			if judge.calls != 0 {
				t.Fatalf("未达阈值 %d 不得调用画像 LLM，实际调用 %d 次", scenario.threshold, judge.calls)
			}
			if run, err := fixture.service.runRepo.GetByConversation(fixture.ctx, fixture.account.ID, fixture.conversation); err != nil || run != nil {
				t.Fatalf("未达阈值不得推进画像游标，实际记录 %+v，错误 %v", run, err)
			}
			reaching := fixture.inbound(t, 1)
			latest = &reaching[0]
			if complete, _, err := fixture.service.processProfileHub(fixture.ctx, latest, nil, true); err != nil || !complete {
				t.Fatalf("达到阈值应完成画像，错误 %v", err)
			}
			if judge.calls != 1 {
				t.Fatalf("达到阈值 %d 应仅调用一次画像 LLM，实际 %d 次", scenario.threshold, judge.calls)
			}
			run := fixture.latestRun(t)
			if run.MessageCount != scenario.threshold || run.LastMessageID != latest.ID || run.Status != "completed" {
				t.Fatalf("应消化 %d 条消息并推进到 %d，实际记录 %+v", scenario.threshold, latest.ID, run)
			}
			if complete, _, err := fixture.service.processProfileHub(fixture.ctx, latest, nil, true); err != nil || !complete || judge.calls != 1 {
				t.Fatalf("没有新增消息时不应重复调用，实际累计 %d 次，错误 %v", judge.calls, err)
			}
		})
	}
}

func TestCustomerProfileProcess_DoesNotShareGroupNameAsMemberProfile(t *testing.T) {
	fixture := newProfileProcessingFixture(t, true, &stubCustomerProfileJudge{results: []*customerProfileJudgement{{Tags: []customerProfileTag{{Tag: "关注价格"}}}}})
	other := &model.Customer{TenantID: 7, Name: "群成员", UnifiedID: "qq:other"}
	if err := fixture.database.WithContext(fixture.ctx).Create(other).Error; err != nil {
		t.Fatal(err)
	}
	otherMessage := model.MessageHub{
		TenantID: 7, GroupCode: "qq", AccountID: "41", SenderID: "other", ConversationID: "profile-chat",
		IsGroup: true, GroupID: "profile-group", Direction: "inbound", MsgType: model.MsgTypeText,
		Content: "在吗", SentAt: time.Now().Add(-time.Second), Extra: model.JSONMap{"account_namespace": AccountNamespaceChannel},
	}
	if err := fixture.database.WithContext(fixture.ctx).Create(&otherMessage).Error; err != nil {
		t.Fatal(err)
	}
	messages := fixture.inbound(t, 1)
	messages[0].Extra["group_name"] = "年末成都催婚交友群"
	if complete, _, err := fixture.service.processProfileHub(fixture.ctx, &messages[0], nil, true); err != nil || !complete {
		t.Fatalf("处理触发者画像失败，完成=%t，错误=%v", complete, err)
	}
	assignments, err := fixture.service.assignmentRepo.ListByCustomerID(fixture.ctx, other.ID)
	if err != nil || len(assignments) != 0 {
		t.Fatalf("群名和群内他人消息不得成为成员个人画像，标签 %v，错误 %v", assignments, err)
	}
}

func TestCustomerProfileProcess_StaleTaskCannotRewindCursor(t *testing.T) {
	result := &customerProfileJudgement{Tags: []customerProfileTag{{Tag: "关注价格"}}}
	judge := &stubCustomerProfileJudge{results: []*customerProfileJudgement{result, result, result}}
	fixture := newProfileProcessingFixture(t, true, judge)
	fixture.account.GroupProfileMessageThreshold = 1
	service, ctx := fixture.service, fixture.ctx
	messages := fixture.inbound(t, 2)
	if complete, _, err := service.processProfileHub(ctx, &messages[1], nil, true); err != nil || !complete {
		t.Fatalf("处理首批消息失败 %v", err)
	}
	newer := fixture.inbound(t, 1)
	for _, stale := range messages {
		if complete, _, err := service.processProfileHub(ctx, &stale, nil, true); err != nil || !complete {
			t.Fatalf("跳过旧任务失败 %v", err)
		}
		run := fixture.latestRun(t)
		if judge.calls != 1 || run.LastMessageID != messages[1].ID {
			t.Fatalf("有更新消息时旧任务仍应跳过，预期累计判定一次且游标保持 %d，实际 %d 次，游标 %d", messages[1].ID, judge.calls, run.LastMessageID)
		}
	}
	if complete, _, err := service.processProfileHub(ctx, &newer[0], nil, true); err != nil || !complete {
		t.Fatalf("旧任务之后处理新消息失败 %v", err)
	}
	run := fixture.latestRun(t)
	if judge.calls != 2 || run.LastMessageID != newer[0].ID || run.MessageCount != 1 {
		t.Fatalf("新任务应只处理增量一条，实际累计调用 %d 次，记录 %+v", judge.calls, run)
	}
}

func TestCustomerProfileEnqueue_RejectsBlankText(t *testing.T) {
	service := &CustomerProfileService{queue: make(chan *model.MessageHub, 2)}
	service.Enqueue(&model.MessageHub{TenantID: 7, ID: 1, Direction: "inbound", MsgType: model.MsgTypeText, Content: " \t\n　"})
	service.Enqueue(&model.MessageHub{TenantID: 7, ID: 2, Direction: "inbound", MsgType: model.MsgTypeText, Content: "价格是多少？"})
	if len(service.queue) != 1 || (<-service.queue).ID != 2 {
		t.Fatal("空白文本应被过滤，仅有效文本可以入队")
	}
}

type profileErrorMessageJudge struct {
	err error
}

func (judge profileErrorMessageJudge) Judge(_ context.Context, _ customerProfileJudgeRequest) (*customerProfileJudgement, error) {
	return nil, judge.err
}

func TestCustomerProfileProcess_ExplicitEmptyTagsPreservesPriorRunTags(t *testing.T) {
	judge := &stubCustomerProfileJudge{results: []*customerProfileJudgement{
		{Tags: []customerProfileTag{{Tag: "关注价格"}}, Summary: "识别到价格关注"},
		{Tags: []customerProfileTag{}, ValidEmptyTags: true, Summary: "本轮未发现新信号"},
	}}
	fixture := newProfileProcessingFixture(t, false, judge)
	fixture.account.PrivateProfileMessageThreshold = 1
	first := fixture.inbound(t, 1)
	if complete, _, err := fixture.service.processProfileHub(fixture.ctx, &first[0], nil, true); err != nil || !complete {
		t.Fatalf("首次画像处理失败，完成=%t，错误=%v", complete, err)
	}
	initial := fixture.latestRun(t)
	if initial.Status != "completed" || !profileRunHasTags(initial.Tags) {
		t.Fatalf("首次画像应保存标签，实际记录 %+v", initial)
	}
	second := fixture.inbound(t, 1)
	if complete, _, err := fixture.service.processProfileHub(fixture.ctx, &second[0], nil, true); err != nil || !complete {
		t.Fatalf("空信号画像处理失败，完成=%t，错误=%v", complete, err)
	}
	latest := fixture.latestRun(t)
	if latest.Status != "completed" || latest.Tags != initial.Tags || latest.LastMessageID != second[0].ID || latest.Summary != "本轮未发现新信号" {
		t.Fatalf("合法空标签不应清空已有运行标签，实际记录 %+v，初始标签 %s", latest, initial.Tags)
	}
	assignments, err := fixture.service.assignmentRepo.ListByCustomerID(fixture.ctx, latest.CustomerID)
	if err != nil || len(assignments) != 1 || assignments[0].Tag != "关注价格" {
		t.Fatalf("已有客户标签应保留，实际 %v，错误 %v", assignments, err)
	}
}

func TestCustomerProfileProcess_ExplicitEmptyTagsWithoutHistoryStaysNoSignal(t *testing.T) {
	judge := &stubCustomerProfileJudge{results: []*customerProfileJudgement{
		{Tags: []customerProfileTag{}, ValidEmptyTags: true, Summary: "暂无可提取信号"},
	}}
	fixture := newProfileProcessingFixture(t, false, judge)
	fixture.account.PrivateProfileMessageThreshold = 1
	messages := fixture.inbound(t, 1)
	if complete, _, err := fixture.service.processProfileHub(fixture.ctx, &messages[0], nil, true); err != nil || !complete {
		t.Fatalf("首次空信号画像处理失败，完成=%t，错误=%v", complete, err)
	}
	run := fixture.latestRun(t)
	if run.Status != "no_signal" || profileRunHasTags(run.Tags) || run.LastMessageID != messages[0].ID {
		t.Fatalf("无历史标签的合法空结果应保持 no_signal，实际记录 %+v", run)
	}
}

func TestCustomerProfileProcess_FailurePreservesPriorRunTagsAndSummary(t *testing.T) {
	judge := &stubCustomerProfileJudge{results: []*customerProfileJudgement{
		{Tags: []customerProfileTag{{Tag: "关注价格"}}, Summary: "识别到价格关注"},
	}}
	fixture := newProfileProcessingFixture(t, false, judge)
	fixture.account.PrivateProfileMessageThreshold = 1
	first := fixture.inbound(t, 1)
	if complete, _, err := fixture.service.processProfileHub(fixture.ctx, &first[0], nil, true); err != nil || !complete {
		t.Fatalf("首次画像处理失败，完成=%t，错误=%v", complete, err)
	}
	initial := fixture.latestRun(t)
	fixture.service.judge = profileErrorMessageJudge{err: errors.New("画像模型超时")}
	second := fixture.inbound(t, 1)
	if complete, _, err := fixture.service.processProfileHub(fixture.ctx, &second[0], nil, true); err == nil || complete {
		t.Fatalf("模型失败应返回错误，完成=%t，错误=%v", complete, err)
	}
	failed := fixture.latestRun(t)
	if failed.Status != "failed" || failed.Tags != initial.Tags || failed.Summary != initial.Summary || failed.LastMessageID != initial.LastMessageID || failed.CustomerID != initial.CustomerID {
		t.Fatalf("失败记录应保留已有标签、摘要、客户与游标，实际 %+v，初始 %+v", failed, initial)
	}
}
