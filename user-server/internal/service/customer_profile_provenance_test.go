package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	agentcontext "hivemtk-user/internal/aiagent/context"
	"hivemtk-user/internal/aiagent/llm"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/repository"
)

func TestCustomerProfileProvenance_RecordsOnlyTranscriptSources(t *testing.T) {
	messages := make([]HistoryMessage, 0, 82)
	for index := 0; index < 81; index++ {
		messages = append(messages, HistoryMessage{ContextMessage: agentcontext.ContextMessage{
			MessageID: fmt.Sprintf("hub:%d", index+1), SenderName: "合成客户", Content: strings.Repeat("价格", 150),
		}})
	}
	messages = append(messages, HistoryMessage{ContextMessage: agentcontext.ContextMessage{MessageID: "hub:82", Content: " "}})
	transcript, sources := buildProfileTranscriptWithSources(messages, nil)
	if len(sources) == 0 || len(sources) >= len(messages)-1 || sources[len(sources)-1].MessageID != "hub:81" {
		t.Fatalf("应只保留实际输入来源，实际来源数 %d，来源 %+v", len(sources), sources)
	}
	if len(strings.Split(transcript, "\n"))-1 != len(sources) || sources[0].MessageID == "hub:1" {
		t.Fatalf("来源必须与裁剪后的输入行逐项对应，实际来源数 %d", len(sources))
	}
	for _, source := range sources {
		if len(source.ContentSHA256) != 64 || len(source.InputLineSHA256) != 64 || source.MessageID == "hub:82" {
			t.Fatalf("来源仅应包含有效编号与摘要，实际 %+v", source)
		}
	}
	fallback, fallbackSources := buildProfileTranscriptWithSources(nil, &model.MessageHub{ID: 91, SenderID: "合成客户", Content: "合成回退文本"})
	if !strings.Contains(fallback, "合成回退文本") || len(fallbackSources) != 1 || fallbackSources[0].MessageID != "hub:91" {
		t.Fatalf("空历史应关联实际触发消息，实际来源 %+v", fallbackSources)
	}
}

func TestCustomerProfileProvenance_ChangesHashesWhenInputsChange(t *testing.T) {
	request := customerProfileJudgeRequest{AgentID: 7, Model: "preferred", SystemPrompt: "合成提示", Transcript: "合成输入"}
	first := customerProfileRequestSHA256(request)
	request.RequestID = "another-request"
	if customerProfileRequestSHA256(request) != first {
		t.Fatal("关联编号变化不应改变请求内容摘要")
	}
	request.Transcript += "变化"
	if customerProfileRequestSHA256(request) == first {
		t.Fatal("输入变化必须改变请求摘要")
	}
	rule := &model.CustomerProfileRule{ID: 3, Enabled: true, TagPool: model.JSONStrings{"关注价格"}}
	ruleDigest := customerProfileValueSHA256(rule)
	rule.TagPool[0] = "关注售后"
	if customerProfileValueSHA256(rule) == ruleDigest {
		t.Fatal("相同规则编号的内容变化必须改变规则摘要")
	}
	message := HistoryMessage{ContextMessage: agentcontext.ContextMessage{MessageID: "hub:1", Content: "合成来源"}}
	_, before := buildProfileTranscriptWithSources([]HistoryMessage{message}, nil)
	message.Content += "变化"
	_, after := buildProfileTranscriptWithSources([]HistoryMessage{message}, nil)
	if before[0].ContentSHA256 == after[0].ContentSHA256 || before[0].InputLineSHA256 == after[0].InputLineSHA256 {
		t.Fatal("相同来源编号的内容变化必须改变原内容与输入行摘要")
	}
}

func TestCustomerProfileProvenance_RedactsErrorsAndPreservesCauses(t *testing.T) {
	for _, scenario := range []struct {
		cause error
		class string
	}{
		{cause: llm.ErrLLMOutputTruncated, class: "output_truncated"},
		{cause: llm.ErrLLMOutputFiltered, class: "output_filtered"},
		{cause: llm.ErrLLMOutputInvalid, class: "invalid_response"},
		{cause: context.DeadlineExceeded, class: "timeout"},
	} {
		err := redactCustomerProfileDispatchError(fmt.Errorf("合成原文不可持久化: %w", scenario.cause))
		if strings.Contains(err.Error(), "合成原文") || !errors.Is(err, scenario.cause) || customerProfileDispatchFailure(err) != scenario.class {
			t.Fatalf("错误应保留原因并只显示固定类别 %q，实际 %v", scenario.class, err)
		}
	}
	var decoded map[string]string
	parseErr := json.Unmarshal([]byte(`{"tags":42}`), &decoded)
	redacted := redactCustomerProfileDispatchError(parseErr)
	var typeErr *json.UnmarshalTypeError
	if !errors.As(redacted, &typeErr) || customerProfileDispatchFailure(redacted) != "schema_decode_failed" {
		t.Fatalf("结构解析类别及原始错误类型必须保留，实际 %v", redacted)
	}
}

func TestCustomerProfileProvenance_CheckpointRejectsWrongIdentity(t *testing.T) {
	member := &model.ProfileBatchMember{TenantID: 7, HubID: 11, TaskID: 22}
	journal, err := loadCustomerProfileInferenceJournal(member)
	if err != nil {
		t.Fatal(err)
	}
	journal.Attempts = append(journal.Attempts, customerProfileInferenceAttempt{RequestID: "fixture", InputSHA256: strings.Repeat("a", 64)})
	journal.checkpoint(member)
	member.InputDigest = strings.Repeat("b", 64)
	if _, err := loadCustomerProfileInferenceJournal(member); err == nil {
		t.Fatal("输入摘要与检查点内容不一致必须被拒绝")
	}
	member.InputDigest = strings.Repeat("a", 64)
	member.HubID++
	if _, err := loadCustomerProfileInferenceJournal(member); err == nil {
		t.Fatal("不能把另一触发消息的检查点当作本次来源")
	}
	for _, invalid := range []string{"null", "{}", `{"schema_version":"future"}`} {
		member.ResultJSON = invalid
		if _, err := loadCustomerProfileInferenceJournal(member); err == nil {
			t.Fatalf("未知或缺失身份的检查点必须被拒绝，实际接受 %q", invalid)
		}
	}
}

func TestCustomerProfileProvenance_PersistsRequestsAndOutcomeCorrelation(t *testing.T) {
	capture := &customerProfileDispatchCapture{contents: []string{
		`{"tags":[{"tag":"客户"}]}`,
		`{"tags":[{"tag":"关注价格"}]}`,
	}}
	fixture := newProfileTaskFixture(t, false, &dispatcherCustomerProfileJudge{dispatcher: capture})
	fixture.account.PrivateProfileMessageThreshold = 1
	if err := fixture.database.WithContext(fixture.ctx).AutoMigrate(&model.ModelDispatchOutcome{}, &model.ModelDispatchAttempt{}); err != nil {
		t.Fatal(err)
	}
	fixture.service.outcomeService = NewModelDispatchOutcomeService(repository.NewModelDispatchOutcomeRepositoryWithDB(fixture.database))
	message := fixture.inbound(t, 1)[0]
	fixture.service.Enqueue(&message)
	fixture.processQueuedProfile(t, message.ID)
	var member model.ProfileBatchMember
	if err := fixture.database.WithContext(fixture.ctx).Where("tenant_id = ? AND hub_id = ?", 7, message.ID).Take(&member).Error; err != nil {
		t.Fatal(err)
	}
	journal, err := loadCustomerProfileInferenceJournal(&member)
	if err != nil || len(journal.Attempts) != 2 || member.InputDigest == "" || member.State != model.ProfileBatchMemberCommitted {
		t.Fatalf("legacy 批次必须保存两次推理检查点，实际成员 %+v，错误 %v", member, err)
	}
	for index, attempt := range journal.Attempts {
		if attempt.Retry != (index == 1) || attempt.RequestID == "" || attempt.SubjectKey != customerProfileSubjectKey(&message) ||
			len(attempt.Sources) != 1 || attempt.Sources[0].MessageID != fmt.Sprintf("hub:%d", message.ID) || attempt.RoutingEvidence != "not_captured_at_selection" {
			t.Fatalf("第 %d 次输入关联不完整，实际 %+v", index+1, attempt)
		}
		var outcome model.ModelDispatchOutcome
		if err := fixture.database.WithContext(fixture.ctx).Where("tenant_id = ? AND request_id = ?", 7, attempt.RequestID).Take(&outcome).Error; err != nil {
			t.Fatalf("应能按 journal request_id 查到 outcome，错误 %v", err)
		}
		if !outcome.Effective || outcome.RequestedSuccess || outcome.ActualModel != "selected-profile-model" {
			t.Fatalf("有效 fallback 的模型结果口径不应改变，实际 %+v", outcome)
		}
	}
	if journal.Attempts[0].RequestID == journal.Attempts[1].RequestID || strings.Contains(member.ResultJSON, message.Content) || strings.Contains(member.ResultJSON, "关注价格") {
		t.Fatal("每次请求编号必须独立，且推理 journal 不得保存输入或输出原文")
	}
}

type customerProfileFailThenSucceedDispatch struct {
	calls int
}

func (dispatcher *customerProfileFailThenSucceedDispatch) DispatchStructured(_ context.Context, request llm.DispatchRequest, output any) (*llm.DispatchResult, error) {
	dispatcher.calls++
	if dispatcher.calls == 1 {
		return nil, fmt.Errorf("合成模型原文不得保存: %w", llm.ErrLLMOutputTruncated)
	}
	content := `{"tags":[{"tag":"关注价格"}]}`
	if err := json.Unmarshal([]byte(content), output); err != nil {
		return nil, err
	}
	return &llm.DispatchResult{Model: request.Model, Content: content}, nil
}

func TestCustomerProfileProvenance_RetryRetainsPreviousInference(t *testing.T) {
	dispatcher := &customerProfileFailThenSucceedDispatch{}
	fixture := newProfileTaskFixture(t, false, &dispatcherCustomerProfileJudge{dispatcher: dispatcher})
	fixture.account.PrivateProfileMessageThreshold = 1
	message := fixture.inbound(t, 1)[0]
	fixture.service.Enqueue(&message)
	fixture.processQueuedProfile(t, message.ID)
	var member model.ProfileBatchMember
	if err := fixture.database.WithContext(fixture.ctx).Where("tenant_id = ? AND hub_id = ?", 7, message.ID).Take(&member).Error; err != nil {
		t.Fatal(err)
	}
	if member.State != model.ProfileBatchMemberPending || strings.Contains(member.LastError, "合成模型原文") || strings.Contains(member.ResultJSON, "合成模型原文") {
		t.Fatalf("失败应等待重试且不保存原文，实际成员 %+v", member)
	}
	claim, err := fixture.service.profileBatchRepository().ClaimBatchHub(fixture.ctx, message.ID, time.Now().Add(2*time.Minute), customerProfileTaskClaimLease, profileBatchLimits())
	if err != nil || claim == nil {
		t.Fatalf("应可领取到期批次，实际 %+v，错误 %v", claim, err)
	}
	for index := range claim.Members {
		claim.Members[index].NextAttemptAt = nil
	}
	fixture.service.processProfileBatch(fixture.ctx, claim)
	member = model.ProfileBatchMember{}
	if err := fixture.database.WithContext(fixture.ctx).Where("tenant_id = ? AND hub_id = ?", 7, message.ID).Take(&member).Error; err != nil {
		t.Fatal(err)
	}
	journal, err := loadCustomerProfileInferenceJournal(&member)
	if err != nil || len(journal.Attempts) != 2 || journal.Attempts[0].Failure != "output_truncated" || journal.Attempts[1].Failure != "" || member.State != model.ProfileBatchMemberCommitted {
		t.Fatalf("重试成功后必须保留前次失败摘要，实际 journal %+v，成员状态 %q，错误 %v", journal, member.State, err)
	}
}
