package service

import (
	"context"
	"encoding/json"
	"testing"

	"hivemtk-user/internal/aiagent/llm"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/repository"
)

func newProfileTaskFixture(t *testing.T, group bool, judge customerProfileJudge) *profileProcessingFixture {
	t.Helper()
	withTenantMode(t, tenant.ModeOn)
	testutil.NewTestDB(t, &model.CustomerProfileTask{}, &model.ProfileSubjectProgress{}, &model.ProfileBatch{}, &model.ProfileBatchMember{})
	fixture := newProfileProcessingFixture(t, group, judge)
	fixture.service.queue = make(chan *model.MessageHub, 1)
	fixture.service.taskRepo = repository.NewCustomerProfileTaskRepository()
	return fixture
}

func (fixture *profileProcessingFixture) processQueuedProfile(t *testing.T, expectedID uint) {
	t.Helper()
	select {
	case queued := <-fixture.service.queue:
		if queued == nil || queued.ID != expectedID || queued.TenantID != fixture.account.TenantID {
			t.Fatalf("应取出当前租户的画像消息 %d，实际任务 %+v", expectedID, queued)
		}
		fixture.service.handleQueued(fixture.ctx, queued)
	default:
		t.Fatalf("应已入队画像消息 %d，实际队列为空", expectedID)
	}
}

type customerProfileDispatchCapture struct {
	requests []llm.DispatchRequest
	contents []string
}

func (capture *customerProfileDispatchCapture) DispatchStructured(_ context.Context, request llm.DispatchRequest, output any) (*llm.DispatchResult, error) {
	capture.requests = append(capture.requests, request)
	content := capture.contents[len(capture.requests)-1]
	if err := json.Unmarshal([]byte(content), output); err != nil {
		return nil, err
	}
	return &llm.DispatchResult{
		RequestedModel:      request.Model,
		Model:               "selected-profile-model",
		ModelFallbackReason: "requested_model_unavailable",
		Content:             content,
	}, nil
}

func TestCustomerProfileJudge_PassesModelPreferenceOnFirstAndRetry(t *testing.T) {
	preferredModel := "preferred-profile-model"
	capture := &customerProfileDispatchCapture{contents: []string{
		`{"tags":[{"tag":"客户"}],"summary":""}`,
		`{"tags":[{"tag":"关注价格","category":"behavioral","confidence":0.9}],"summary":"关注价格"}`,
	}}
	service := &CustomerProfileService{judge: &dispatcherCustomerProfileJudge{dispatcher: capture}}
	judgement, tags, err := service.judgeWithFallback(
		t.Context(),
		&model.AIAgent{ID: 11, LLMModel: preferredModel},
		nil,
		&model.Customer{},
		&model.MessageHub{},
		"预算比较紧，想了解价格。",
	)
	if err != nil {
		t.Fatalf("画像模型判定失败 %v", err)
	}
	if len(capture.requests) != 2 || capture.requests[0].Model != preferredModel || capture.requests[1].Model != preferredModel {
		t.Fatalf("首判与重试都应收到偏好模型 %q，实际请求 %+v", preferredModel, capture.requests)
	}
	for index, request := range capture.requests {
		if request.SystemPrompt != "" || len(request.Messages) != 2 || request.Messages[0].Role != "system" ||
			request.Messages[0].Content == "" || request.Messages[1].Role != "user" {
			t.Errorf("第 %d 次画像请求应仅通过消息列表传递一次系统提示", index+1)
		}
	}
	if judgement == nil || judgement.RequestedModel != preferredModel || judgement.Model != "selected-profile-model" ||
		judgement.ModelFallbackReason != "requested_model_unavailable" || len(tags) != 1 || tags[0].Tag != "关注价格" {
		t.Fatalf("最终判定应保留调度器模型选择，实际判定 %+v，标签 %+v", judgement, tags)
	}
}

func TestCustomerProfileProcess_PersistsModelSelectionOnAcceptedTask(t *testing.T) {
	preferredModel := "preferred-profile-model"
	capture := &customerProfileDispatchCapture{contents: []string{
		`{"tags":[{"tag":"关注价格","category":"behavioral","confidence":0.9}],"summary":"关注价格"}`,
	}}
	fixture := newProfileTaskFixture(t, false, &dispatcherCustomerProfileJudge{dispatcher: capture})
	fixture.account.PrivateProfileMessageThreshold = 1
	agent, err := fixture.service.agentRepo.GetByID(fixture.ctx, *fixture.account.CustomerProfileAgentID)
	if err != nil || agent == nil {
		t.Fatalf("读取画像智能体失败，实际 %+v，错误 %v", agent, err)
	}
	agent.LLMModel = preferredModel
	if err := fixture.service.agentRepo.Update(fixture.ctx, agent); err != nil {
		t.Fatalf("设置画像模型偏好失败 %v", err)
	}
	message := fixture.inbound(t, 1)[0]
	fixture.service.Enqueue(&message)
	fixture.processQueuedProfile(t, message.ID)

	if len(capture.requests) != 1 || capture.requests[0].Model != preferredModel {
		t.Fatalf("持久任务应使用保存的偏好模型判定一次，实际请求 %+v", capture.requests)
	}
	task, err := fixture.service.taskRepo.GetByHub(fixture.ctx, message.ID)
	if err != nil || task == nil || task.Status != model.CustomerProfileTaskCompleted ||
		task.RequestedModel != preferredModel || task.Model != "selected-profile-model" ||
		task.ModelFallbackReason != "requested_model_unavailable" {
		t.Fatalf("画像任务应持久化偏好模型、实际模型和回退原因，实际任务 %+v，错误 %v", task, err)
	}
}
