package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"hivemtk-user/internal/aiagent/llm"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/utils/logger"
	"hivemtk-user/internal/repository"
)

var ErrProfileTagStructure = errors.New("画像标签输出结构无效")

type profileReviewRequiredError struct {
	class             string
	reasonCode        string
	receiptResultCode string
	message           string
}

func (e *profileReviewRequiredError) Error() string {
	if e == nil {
		return "profile review required"
	}
	if strings.TrimSpace(e.message) != "" {
		return e.message
	}
	return "profile review required: " + e.reasonCode
}

func (s *CustomerProfileService) validateProfileTaskClaim(ctx context.Context, task *model.CustomerProfileTask) error {
	if task == nil || s == nil || s.taskRepo == nil || s.workFailures == nil {
		return nil
	}
	return s.taskRepo.CheckClaim(ctx, task, s.workFailures.now())
}

func (s *CustomerProfileService) directProfileReview(ctx context.Context, task *model.CustomerProfileTask, receipt *model.ProfileTagReceipt,
	resultCode, failureClass, reasonCode string) (bool, time.Time, error) {
	if err := s.validateProfileTaskClaim(ctx, task); err != nil {
		return false, time.Time{}, err
	}
	if complete, retryAt, err := s.completeProfileEvidence(ctx, receipt, resultCode, "review", time.Time{}); err != nil {
		return complete, retryAt, err
	}
	if s.workFailures != nil && task != nil {
		return false, time.Time{}, &profileReviewRequiredError{class: failureClass, reasonCode: reasonCode,
			receiptResultCode: resultCode, message: resultCode}
	}
	return true, time.Time{}, nil
}

type profileTagEvidenceOutput struct {
	HubID               uint                     `json:"hub_id"`
	Outcome             string                   `json:"outcome"`
	Tags                []profileTagEvidenceItem `json:"tags"`
	RequestedModel      string                   `json:"-"`
	Model               string                   `json:"-"`
	ModelFallbackReason string                   `json:"-"`
}

func (output *profileTagEvidenceOutput) UnmarshalJSON(data []byte) error {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		return fmt.Errorf("%w: %v", ErrProfileTagStructure, err)
	}
	for _, key := range []string{"hub_id", "outcome", "tags"} {
		if len(fields[key]) == 0 || string(fields[key]) == "null" {
			return fmt.Errorf("%w: 缺少 %s", ErrProfileTagStructure, key)
		}
	}
	if err := json.Unmarshal(data, (*profileTagEvidenceOutputFields)(output)); err != nil {
		return fmt.Errorf("%w: %v", ErrProfileTagStructure, err)
	}
	return nil
}

type profileTagEvidenceOutputFields profileTagEvidenceOutput

type profileTagEvidenceItem struct {
	Name           string  `json:"name"`
	Category       string  `json:"category"`
	Confidence     float64 `json:"confidence"`
	EvidenceHubIDs []uint  `json:"evidence_hub_ids"`
}

func (item *profileTagEvidenceItem) UnmarshalJSON(data []byte) error {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		return fmt.Errorf("%w: %v", ErrProfileTagStructure, err)
	}
	for _, key := range []string{"name", "category", "confidence", "evidence_hub_ids"} {
		if len(fields[key]) == 0 || string(fields[key]) == "null" {
			return fmt.Errorf("%w: 标签缺少 %s", ErrProfileTagStructure, key)
		}
	}
	if err := json.Unmarshal(data, (*profileTagEvidenceItemFields)(item)); err != nil {
		return fmt.Errorf("%w: %v", ErrProfileTagStructure, err)
	}
	if item.EvidenceHubIDs == nil {
		return fmt.Errorf("%w: 证据编号不能为空", ErrProfileTagStructure)
	}
	return nil
}

type profileTagEvidenceItemFields profileTagEvidenceItem

type profileTagEvidenceJudge interface {
	JudgeEvidence(context.Context, customerProfileJudgeRequest) (*profileTagEvidenceOutput, error)
}

type dispatcherProfileTagEvidenceJudge struct {
	dispatcher customerProfileDispatchClient
}

func (s *CustomerProfileService) judgeProfileEvidence(ctx context.Context, policy *model.ProfileEvidencePolicy, agent *model.AIAgent, hub *model.MessageHub, task *model.CustomerProfileTask, request customerProfileJudgeRequest) (*profileTagEvidenceOutput, error) {
	if s == nil || s.evidenceJudge == nil {
		return nil, errors.New("画像证据判定器未装配")
	}
	judge, ok := s.evidenceJudge.(*dispatcherProfileTagEvidenceJudge)
	if !ok || s.outcomeService == nil || s.outcomeService.repo == nil || !s.outcomeService.repo.Ready(ctx) || policy == nil || policy.Version == 0 {
		return s.evidenceJudge.JudgeEvidence(ctx, request)
	}
	var dispatcher customerProfileDispatchClient = judge.dispatcher
	if dispatcher == nil {
		global := llm.GetGlobalDispatcher()
		if global == nil {
			return s.evidenceJudge.JudgeEvidence(ctx, request)
		}
		dispatcher = global
	}
	taskID := fmt.Sprintf("profile-hub-%d", hub.ID)
	if task != nil && task.ID != 0 {
		taskID = fmt.Sprintf("profile-task-%d", task.ID)
	} else if hub.MsgID != "" {
		taskID = fmt.Sprintf("profile-hub-%d-%s", hub.ID, hub.MsgID)
	}
	meta := ModelDispatchMeta{
		AccountID: policy.AccountID, AgentID: agent.ID, Module: "profile",
		TaskID: taskID, Stage: "profile_evidence", PolicyVersion: uint64(policy.Version),
	}
	var output profileTagEvidenceOutput
	dispatchRequest := request.dispatchRequest()
	result, err := s.outcomeService.Dispatch(ctx, meta, dispatchRequest, func(callCtx context.Context, req llm.DispatchRequest) (*llm.DispatchResult, error) {
		return dispatcher.DispatchStructured(callCtx, req, &output)
	}, func(result *llm.DispatchResult) error {
		if result == nil || strings.TrimSpace(result.Content) == "" {
			return ErrProfileTagStructure
		}
		return nil
	})
	if result != nil {
		output.RequestedModel = result.RequestedModel
		output.Model = result.Model
		output.ModelFallbackReason = result.ModelFallbackReason
	}
	if output.RequestedModel == "" {
		output.RequestedModel = request.Model
	}
	if err != nil {
		return &output, err
	}
	if result == nil {
		return nil, errors.New("画像模型未返回判定结果")
	}
	return &output, nil
}

func (judge *dispatcherProfileTagEvidenceJudge) JudgeEvidence(ctx context.Context, request customerProfileJudgeRequest) (*profileTagEvidenceOutput, error) {
	dispatcher := judge.dispatcher
	if dispatcher == nil {
		dispatcher = llm.GetGlobalDispatcher()
	}
	if dispatcher == nil {
		return nil, errors.New("画像模型调度器未初始化")
	}
	var output profileTagEvidenceOutput
	result, err := dispatcher.DispatchStructured(ctx, request.dispatchRequest(), &output)
	if result != nil {
		output.RequestedModel = result.RequestedModel
		output.Model = result.Model
		output.ModelFallbackReason = result.ModelFallbackReason
	}
	if output.RequestedModel == "" {
		output.RequestedModel = request.Model
	}
	if err != nil {
		return &output, err
	}
	if result == nil {
		return nil, errors.New("画像模型未返回判定结果")
	}
	return &output, nil
}

func (s *CustomerProfileService) enforceProfileEvidence(ctx context.Context, policy *model.ProfileEvidencePolicy, agent *model.AIAgent, rule *model.CustomerProfileRule, hub *model.MessageHub, task *model.CustomerProfileTask) (bool, time.Time, error) {
	receipt, err := s.evidenceRepo.GetReceipt(ctx, hub.ID)
	if err != nil {
		return false, time.Time{}, err
	}
	if receipt != nil && receipt.FirstCompletedAt != nil {
		return true, time.Time{}, nil
	}
	if policy.Mode == "paused" {
		if receipt == nil {
			receipt = profileTagReceiptFor(policy, hub, "eligible", "paused", "blocked")
		}
		return s.completeProfileEvidence(ctx, receipt, "paused", "blocked", time.Time{})
	}
	if agent == nil || agent.ID != policy.AgentID || !strings.EqualFold(agent.AgentType, string(model.AgentTypeCustomerProfile)) || agent.Status != 1 {
		if receipt == nil {
			receipt = profileTagReceiptFor(policy, hub, "eligible", "fresh", "review")
		}
		return s.directProfileReview(ctx, task, receipt, "agent_binding_changed", model.AgentFailureClassPolicyConflict, "policy_conflict")
	}
	if rule != nil && !rule.Enabled {
		if receipt == nil {
			receipt = profileTagReceiptFor(policy, hub, "eligible", "fresh", "review")
		}
		return s.directProfileReview(ctx, task, receipt, "profile_rule_disabled", model.AgentFailureClassPolicyConflict, "policy_conflict")
	}
	if receipt == nil {
		receipt = profileTagReceiptFor(policy, hub, "unknown", "history", "review")
	}
	if receipt.AccountID != policy.AccountID || receipt.AgentID != policy.AgentID || receipt.PolicyVersion != policy.Version || receipt.Eligibility != "eligible" || receipt.Partition != "fresh" || hub.ID <= policy.MaxHubID || !profileMessageAfterCutover(hub, policy) {
		return s.directProfileReview(ctx, task, receipt, "historical_or_missing_receipt", model.AgentFailureClassEvidenceConflict, "historical_or_missing_receipt")
	}
	if err := s.validateProfileTaskClaim(ctx, task); err != nil {
		return false, time.Time{}, err
	}
	if err := s.ensureProfileTaskModel(ctx, task, agent, "", ""); err != nil {
		return false, time.Time{}, err
	}
	messages, err := s.evidenceRepo.ListMessagesForEvidence(ctx, hub)
	if err != nil {
		return s.directProfileReview(ctx, task, receipt, "source_not_preserved", model.AgentFailureClassEvidenceConflict, "source_not_preserved")
	}
	input, selected, err := buildProfileEvidenceTranscript(messages, hub)
	if err != nil {
		return s.directProfileReview(ctx, task, receipt, "source_not_preserved", model.AgentFailureClassEvidenceConflict, "source_not_preserved")
	}
	if s.evidenceJudge == nil {
		return false, time.Time{}, errors.New("画像证据判定器未装配")
	}
	request := customerProfileJudgeRequest{
		AgentID:      agent.ID,
		Model:        strings.TrimSpace(agent.LLMModel),
		SystemPrompt: buildProfileEvidencePrompt(agent, rule),
		Transcript:   input,
	}
	judgeCtx, cancelJudge := context.WithTimeout(ctx, customerProfileInferenceTimeout)
	output, err := s.judgeProfileEvidence(judgeCtx, policy, agent, hub, task, request)
	cancelJudge()
	if err != nil {
		if output != nil {
			if modelErr := s.ensureProfileTaskModel(ctx, task, agent, output.RequestedModel, output.Model); modelErr != nil {
				return false, time.Time{}, modelErr
			}
			if task != nil {
				task.ModelFallbackReason = output.ModelFallbackReason
				if modelErr := s.taskRepo.RecordModelSelectionAndRenewClaim(ctx, task, s.currentProfileTime(), customerProfileTaskClaimLease); modelErr != nil {
					return false, time.Time{}, modelErr
				}
			}
		}
		if errors.Is(err, ErrProfileTagStructure) && s.workFailures == nil {
			return s.completeProfileEvidence(ctx, receipt, "invalid_structure", "review", time.Time{})
		}
		return false, time.Time{}, err
	}
	if output == nil {
		if s.workFailures == nil {
			return s.completeProfileEvidence(ctx, receipt, "invalid_structure", "review", time.Time{})
		}
		return false, time.Time{}, ErrProfileTagStructure
	}
	if err := s.validateProfileTaskClaim(ctx, task); err != nil {
		return false, time.Time{}, err
	}
	if err := s.ensureProfileTaskModel(ctx, task, agent, output.RequestedModel, output.Model); err != nil {
		return false, time.Time{}, err
	}
	if task != nil {
		task.ModelFallbackReason = output.ModelFallbackReason
		if err := s.taskRepo.RecordModelSelectionAndRenewClaim(ctx, task, s.currentProfileTime(), customerProfileTaskClaimLease); err != nil {
			return false, time.Time{}, err
		}
	}
	if output.HubID != hub.ID {
		return s.directProfileReview(ctx, task, receipt, "invalid_structure", model.AgentFailureClassIdentityConflict, "identity_conflict")
	}
	if !validProfileEvidenceOutcome(output) {
		if s.workFailures == nil {
			return s.completeProfileEvidence(ctx, receipt, "invalid_structure", "review", time.Time{})
		}
		return false, time.Time{}, ErrProfileTagStructure
	}
	if output.Outcome == "no_evidence" {
		if err := s.validateProfileTaskClaim(ctx, task); err != nil {
			return false, time.Time{}, err
		}
		messages, validationErr := s.evidenceRepo.ValidateMessageEvidence(ctx, hub, []uint{hub.ID})
		if validationErr != nil || len(messages) != 1 || messages[0].Content != selected[hub.ID].Content {
			return s.directProfileReview(ctx, task, receipt, "source_not_preserved", model.AgentFailureClassEvidenceConflict, "source_not_preserved")
		}
		return s.completeProfileEvidence(ctx, receipt, "no_evidence", "none", s.currentProfileTime())
	}
	if err := s.validateProfileTaskClaim(ctx, task); err != nil {
		return false, time.Time{}, err
	}
	validated, err := validateProfileEvidenceItems(output.Tags, hub, selected)
	if err != nil {
		return s.directProfileReview(ctx, task, receipt, "invalid_evidence", model.AgentFailureClassEvidenceConflict, "invalid_evidence")
	}
	validatedMessages := make(map[uint]model.MessageHub, len(selected))
	for _, tag := range validated {
		messages, validationErr := s.evidenceRepo.ValidateMessageEvidence(ctx, hub, tag.EvidenceHubIDs)
		if validationErr != nil {
			return s.directProfileReview(ctx, task, receipt, "invalid_evidence", model.AgentFailureClassEvidenceConflict, "invalid_evidence")
		}
		for _, message := range messages {
			original, exists := selected[message.ID]
			if !exists || original.Content != message.Content {
				return s.directProfileReview(ctx, task, receipt, "invalid_evidence", model.AgentFailureClassEvidenceConflict, "invalid_evidence")
			}
			validatedMessages[message.ID] = message
		}
	}
	vocabularyVersion, err := s.evidenceRepo.VocabularyVersionAt(ctx, policy.AccountID, hub.Platform, hub.CreatedAt)
	if err != nil {
		return false, time.Time{}, err
	}
	words, err := s.evidenceRepo.ListVocabulary(ctx, policy.AccountID, vocabularyVersion)
	if err != nil {
		return false, time.Time{}, err
	}
	canonical, suggestions := resolveProfileVocabulary(validated, words)
	tid, ok := tenant.FromContext(ctx)
	if !ok || tid == 0 {
		return false, time.Time{}, repository.ErrProfileTagTenantRequired
	}
	customer := profileEvidenceCustomerCandidate(tid, hub)
	if customer == nil {
		return s.directProfileReview(ctx, task, receipt, "identity_conflict", model.AgentFailureClassIdentityConflict, "identity_conflict")
	}
	assignments := make([]*model.CustomerTagAssignment, 0, len(canonical))
	evidence := make([]*model.ProfileTagEvidence, 0)
	for _, tag := range canonical {
		assignments = append(assignments, &model.CustomerTagAssignment{
			TenantID: customer.TenantID, CustomerID: customer.ID, Tag: tag.Name,
			Category: tag.Category, Source: customerProfileSource, Confidence: tag.Confidence,
		})
		for _, evidenceHubID := range tag.EvidenceHubIDs {
			message, found := validatedMessages[evidenceHubID]
			if !found || strings.TrimSpace(message.Content) == "" {
				return s.directProfileReview(ctx, task, receipt, "invalid_evidence", model.AgentFailureClassEvidenceConflict, "invalid_evidence")
			}
			checksum := sha256.Sum256([]byte(message.Content))
			assignmentID := ""
			for _, assignment := range assignments {
				if assignment.Tag == tag.Name {
					assignmentID = assignment.ID
					break
				}
			}
			evidence = append(evidence, &model.ProfileTagEvidence{
				CustomerID: customer.ID, Tag: tag.Name, Platform: hub.Platform,
				AssignmentID: assignmentID,
				AccountID:    policy.AccountID, AgentID: policy.AgentID, ConversationID: profileEvidenceConversation(hub),
				TriggerHubID: hub.ID, EvidenceHubID: evidenceHubID, PolicyVersion: policy.Version,
				EvidenceSHA256: hex.EncodeToString(checksum[:]), ProcessedAt: time.Now(),
			})
		}
	}
	suggestionRows := make([]*model.ProfileTagSuggestion, 0, len(suggestions))
	for _, suggestion := range suggestions {
		row := profileTagSuggestionFor(hub, policy, suggestion)
		row.CustomerID = customer.ID
		row.EvidenceHashes = make(model.JSONMap, len(suggestion.EvidenceHubIDs))
		for _, evidenceHubID := range suggestion.EvidenceHubIDs {
			message, exists := validatedMessages[evidenceHubID]
			if !exists {
				return s.directProfileReview(ctx, task, receipt, "invalid_evidence", model.AgentFailureClassEvidenceConflict, "invalid_evidence")
			}
			checksum := sha256.Sum256([]byte(message.Content))
			row.EvidenceHashes[strconv.FormatUint(uint64(evidenceHubID), 10)] = hex.EncodeToString(checksum[:])
		}
		suggestionRows = append(suggestionRows, row)
	}
	resultCode := "supported"
	if len(canonical) == 0 {
		resultCode = "suggestion"
	}
	receipt.ResultCode = resultCode
	receipt.EffectStatus = "none"
	if err := s.validateProfileTaskClaim(ctx, task); err != nil {
		return false, time.Time{}, err
	}
	if len(assignments)+len(evidence)+len(suggestionRows) == 0 {
		return s.completeProfileEvidence(ctx, receipt, resultCode, "none", s.currentProfileTime())
	}
	if err := s.evidenceRepo.PersistResult(ctx, customer, assignments, evidence, suggestionRows, receipt, s.currentProfileTime()); err != nil {
		if errors.Is(err, repository.ErrProfileEvidenceChanged) {
			return s.directProfileReview(ctx, task, receipt, "invalid_evidence", model.AgentFailureClassEvidenceConflict, "invalid_evidence")
		}
		return false, time.Time{}, err
	}
	return true, time.Time{}, nil
}

func profileEvidenceCustomerCandidate(tenantID uint, hub *model.MessageHub) *model.Customer {
	if hub == nil || tenantID == 0 {
		return nil
	}
	name := strings.TrimSpace(hub.SenderName)
	if name == "" {
		name = strings.TrimSpace(hub.SenderID)
	}
	unifiedID := leadMiningUnifiedIDFor(hub.Platform, hub.AccountID, hub.SenderID)
	if name == "" || unifiedID == "" {
		return nil
	}
	candidate := &model.Customer{
		TenantID:             tenantID,
		Name:                 name,
		UnifiedID:            unifiedID,
		SourceChannel:        hub.Platform,
		SourceAccountID:      hub.AccountID,
		SourceConversationID: hub.ConversationID,
		SourceMessageID:      hub.MsgID,
	}
	if !isWebVisitorPlatform(hub.Platform) {
		applyLeadMiningIdentity(candidate, hub.Platform, hub.SenderID)
	}
	return candidate
}

func (s *CustomerProfileService) ensureProfileTaskModel(ctx context.Context, task *model.CustomerProfileTask, agent *model.AIAgent, requestedModel, selectedModel string) error {
	if task == nil || s.taskRepo == nil {
		return nil
	}
	task.RequestedModel = strings.TrimSpace(requestedModel)
	if task.RequestedModel == "" && agent != nil {
		task.RequestedModel = strings.TrimSpace(agent.LLMModel)
	}
	task.Model = strings.TrimSpace(selectedModel)
	return s.taskRepo.RecordModelSelectionAndRenewClaim(ctx, task, s.currentProfileTime(), customerProfileTaskClaimLease)
}

func (s *CustomerProfileService) completeProfileEvidence(ctx context.Context, receipt *model.ProfileTagReceipt, resultCode, effectStatus string, completedAt time.Time) (bool, time.Time, error) {
	receipt.ResultCode = resultCode
	receipt.EffectStatus = effectStatus
	if err := s.evidenceRepo.SaveReceipt(ctx, receipt, completedAt); err != nil {
		return false, time.Time{}, err
	}
	return true, time.Time{}, nil
}

func validProfileEvidenceOutcome(output *profileTagEvidenceOutput) bool {
	if output == nil {
		return false
	}
	switch output.Outcome {
	case "no_evidence":
		return len(output.Tags) == 0
	case "supported":
		return len(output.Tags) > 0
	default:
		return false
	}
}

func buildProfileEvidencePrompt(agent *model.AIAgent, rule *model.CustomerProfileRule) string {
	var prompt strings.Builder
	if agent != nil {
		if value := strings.TrimSpace(agent.Persona); value != "" {
			prompt.WriteString("\n人设：\n" + value)
		}
		if value := strings.TrimSpace(agent.SystemPrompt); value != "" {
			prompt.WriteString("\n系统提示词：\n" + value)
		}
	}
	if rule != nil {
		if len(rule.TagPool) > 0 {
			prompt.WriteString("\n候选标签：" + strings.Join(rule.TagPool, "、"))
		}
		if value := strings.TrimSpace(rule.SystemDescription); value != "" {
			prompt.WriteString("\n规则：" + value)
		}
	}
	prompt.WriteString("\n按输入中的本人原文判断画像。输入只包含该客户触发消息及当时之前的本人消息。不得从群名、他人消息、客户摘要、人设或规则自行推断。没有直接支持的标签时，outcome 输出 no_evidence 且 tags 为空数组。每个标签必须包含本人直接支持证据编号，并包含触发消息编号。只输出 JSON，字段为 hub_id（触发消息编号）、outcome（no_evidence 或 supported）、tags（标签数组）；标签字段为 name、category、confidence、evidence_hub_ids。")
	return prompt.String()
}

func buildProfileEvidenceTranscript(messages []model.MessageHub, trigger *model.MessageHub) (string, map[uint]model.MessageHub, error) {
	if trigger == nil || trigger.ID == 0 || strings.TrimSpace(trigger.Content) == "" || utf8.RuneCountInString(trigger.Content) > customerProfileMessageRunes {
		return "", nil, ErrProfileTagStructure
	}
	candidates := make([]model.MessageHub, 0, len(messages))
	for _, message := range messages {
		if message.TenantID != trigger.TenantID || message.Platform != trigger.Platform || message.AccountID != trigger.AccountID || message.SenderID != trigger.SenderID || message.Direction != "inbound" || message.IsAIReply || message.RecalledAt != nil || strings.TrimSpace(message.Content) == "" {
			continue
		}
		if message.CreatedAt.After(trigger.CreatedAt) || (message.CreatedAt.Equal(trigger.CreatedAt) && message.ID > trigger.ID) || naturalProfileEvidenceMessageAfter(&message, trigger) {
			continue
		}
		if trigger.IsGroup {
			if message.Visibility != model.VisibilityPublic {
				continue
			}
			if strings.TrimSpace(trigger.GroupID) == "" || message.GroupID != trigger.GroupID {
				continue
			}
		} else if message.ConversationID != trigger.ConversationID {
			continue
		}
		candidates = append(candidates, message)
	}
	triggerFound := false
	for _, message := range candidates {
		if message.ID == trigger.ID {
			triggerFound = true
			break
		}
	}
	if !triggerFound {
		return "", nil, ErrProfileTagStructure
	}
	sort.SliceStable(candidates, func(left, right int) bool {
		leftTime, rightTime := profileEvidenceNaturalTime(&candidates[left]), profileEvidenceNaturalTime(&candidates[right])
		if !leftTime.Equal(rightTime) {
			return leftTime.Before(rightTime)
		}
		leftSequence, rightSequence := profileEvidenceClientSequence(&candidates[left]), profileEvidenceClientSequence(&candidates[right])
		if leftSequence != rightSequence {
			return leftSequence < rightSequence
		}
		return candidates[left].ID < candidates[right].ID
	})
	selected := make([]model.MessageHub, 0, min(len(candidates), customerProfileHistoryLimit))
	for _, message := range candidates {
		if message.ID == trigger.ID {
			selected = append(selected, message)
		}
	}
	if len(selected) == 0 {
		return "", nil, ErrProfileTagStructure
	}
	for index := len(candidates) - 1; index >= 0 && len(selected) < customerProfileHistoryLimit; index-- {
		message := candidates[index]
		if message.ID == trigger.ID {
			continue
		}
		selected = append(selected, message)
	}
	sort.SliceStable(selected, func(left, right int) bool {
		leftTime, rightTime := profileEvidenceNaturalTime(&selected[left]), profileEvidenceNaturalTime(&selected[right])
		if !leftTime.Equal(rightTime) {
			return leftTime.Before(rightTime)
		}
		leftSequence, rightSequence := profileEvidenceClientSequence(&selected[left]), profileEvidenceClientSequence(&selected[right])
		if leftSequence != rightSequence {
			return leftSequence < rightSequence
		}
		return selected[left].ID < selected[right].ID
	})
	selectedByID := make(map[uint]model.MessageHub, len(selected))
	triggerLine := fmt.Sprintf("hub_id=%d 本人：%s", trigger.ID, trigger.Content)
	transcriptPrefix := "对话记录：\n"
	lineBudget := customerProfileTotalRunes - utf8.RuneCountInString(transcriptPrefix)
	if utf8.RuneCountInString(triggerLine)+1 > lineBudget {
		return "", nil, ErrProfileTagStructure
	}
	lines := make([]string, 0, len(selected))
	for _, message := range selected {
		content := message.Content
		if message.ID != trigger.ID && utf8.RuneCountInString(content) > customerProfileMessageRunes {
			content = clipProfileRunes(content, customerProfileMessageRunes)
		}
		line := fmt.Sprintf("hub_id=%d 本人：%s", message.ID, content)
		if message.ID != trigger.ID && runeCountLines(lines)+utf8.RuneCountInString(line)+1 > lineBudget-utf8.RuneCountInString(triggerLine)-1 {
			continue
		}
		lines = append(lines, line)
		selectedByID[message.ID] = message
	}
	if _, exists := selectedByID[trigger.ID]; !exists {
		return "", nil, ErrProfileTagStructure
	}
	transcript := transcriptPrefix + strings.Join(lines, "\n")
	if utf8.RuneCountInString(transcript) > customerProfileTotalRunes {
		return "", nil, ErrProfileTagStructure
	}
	return transcript, selectedByID, nil
}

func runeCountLines(lines []string) int {
	total := 0
	for _, line := range lines {
		total += utf8.RuneCountInString(line) + 1
	}
	return total
}

func profileEvidenceNaturalTime(hub *model.MessageHub) time.Time {
	if hub.OccurredAt != nil && !hub.OccurredAt.IsZero() {
		return *hub.OccurredAt
	}
	if !hub.SentAt.IsZero() {
		return hub.SentAt
	}
	return hub.CreatedAt
}

func profileEvidenceClientSequence(hub *model.MessageHub) int64 {
	if hub.ClientSeq == nil {
		return 0
	}
	return *hub.ClientSeq
}

func naturalProfileEvidenceMessageAfter(candidate, trigger *model.MessageHub) bool {
	left, right := profileEvidenceNaturalTime(candidate), profileEvidenceNaturalTime(trigger)
	if left.After(right) {
		return true
	}
	if !left.Equal(right) {
		return false
	}
	leftSeq, rightSeq := profileEvidenceClientSequence(candidate), profileEvidenceClientSequence(trigger)
	if leftSeq != rightSeq {
		return leftSeq > rightSeq
	}
	return candidate.ID > trigger.ID
}

func validateProfileEvidenceItems(items []profileTagEvidenceItem, trigger *model.MessageHub, selected map[uint]model.MessageHub) ([]profileTagEvidenceItem, error) {
	validated := make([]profileTagEvidenceItem, 0, len(items))
	seen := make(map[string]struct{}, len(items))
	for _, item := range items {
		item.Name = cleanProfileTag(item.Name)
		item.Category = strings.ToLower(strings.TrimSpace(item.Category))
		if item.Name == "" || item.Category == "" || item.Confidence <= 0 || item.Confidence > 1 || len(item.EvidenceHubIDs) == 0 {
			return nil, ErrProfileTagStructure
		}
		if _, generic := genericProfileTags[item.Name]; generic {
			return nil, ErrProfileTagStructure
		}
		if item.Category != "interest" && item.Category != "demographic" && item.Category != "behavioral" && item.Category != "transactional" && item.Category != "psychographic" {
			return nil, ErrProfileTagStructure
		}
		if _, duplicate := seen[strings.ToLower(item.Name)]; duplicate {
			return nil, ErrProfileTagStructure
		}
		seen[strings.ToLower(item.Name)] = struct{}{}
		if _, err := validateEvidenceIDs(selected, trigger.ID, item.EvidenceHubIDs); err != nil {
			return nil, err
		}
		validated = append(validated, item)
	}
	return validated, nil
}

func validateEvidenceIDs(selected map[uint]model.MessageHub, triggerID uint, evidenceIDs []uint) ([]uint, error) {
	seen := make(map[uint]struct{}, len(evidenceIDs))
	triggerIncluded := false
	for _, id := range evidenceIDs {
		if _, exists := selected[id]; !exists {
			return nil, ErrProfileTagStructure
		}
		if _, duplicate := seen[id]; duplicate {
			return nil, ErrProfileTagStructure
		}
		seen[id] = struct{}{}
		if id == triggerID {
			triggerIncluded = true
		}
	}
	if !triggerIncluded {
		return nil, ErrProfileTagStructure
	}
	return evidenceIDs, nil
}

func resolveProfileVocabulary(items []profileTagEvidenceItem, words []model.ProfileTagVocabulary) ([]profileTagEvidenceItem, []profileTagEvidenceItem) {
	byName := make(map[string]model.ProfileTagVocabulary, len(words)*2)
	for _, word := range words {
		byName[strings.ToLower(strings.TrimSpace(word.Name))] = word
		for _, synonym := range word.Synonyms {
			byName[strings.ToLower(strings.TrimSpace(synonym))] = word
		}
	}
	canonical := make([]profileTagEvidenceItem, 0, len(items))
	canonicalIndexes := make(map[string]int, len(items))
	suggestions := make([]profileTagEvidenceItem, 0, len(items))
	for _, item := range items {
		if word, found := byName[strings.ToLower(item.Name)]; found {
			item.Name = word.Name
			item.Category = word.Category
			key := strings.ToLower(strings.TrimSpace(word.Name))
			if index, exists := canonicalIndexes[key]; exists {
				merged := &canonical[index]
				if item.Confidence > merged.Confidence {
					merged.Confidence = item.Confidence
				}
				for _, evidenceID := range item.EvidenceHubIDs {
					if !containsProfileEvidenceID(merged.EvidenceHubIDs, evidenceID) {
						merged.EvidenceHubIDs = append(merged.EvidenceHubIDs, evidenceID)
					}
				}
			} else {
				canonicalIndexes[key] = len(canonical)
				canonical = append(canonical, item)
			}
			continue
		}
		suggestions = append(suggestions, item)
	}
	return canonical, suggestions
}

func containsProfileEvidenceID(evidenceIDs []uint, candidate uint) bool {
	for _, evidenceID := range evidenceIDs {
		if evidenceID == candidate {
			return true
		}
	}
	return false
}

func profileTagSuggestionFor(hub *model.MessageHub, policy *model.ProfileEvidencePolicy, item profileTagEvidenceItem) *model.ProfileTagSuggestion {
	ids, _ := json.Marshal(item.EvidenceHubIDs)
	key := fmt.Sprintf("%d:%d:%s:%s", hub.TenantID, hub.ID, item.Name, string(ids))
	hash := sha256.Sum256([]byte(key))
	return &model.ProfileTagSuggestion{
		RequestID: hex.EncodeToString(hash[:]), Platform: hub.Platform, AccountID: policy.AccountID,
		AgentID: policy.AgentID, ConversationID: profileEvidenceConversation(hub), TriggerHubID: hub.ID,
		Name: item.Name, Category: item.Category, Confidence: item.Confidence,
		EvidenceHubIDs: model.JSONInts(item.EvidenceHubIDs), PolicyVersion: policy.Version, Status: "pending",
	}
}

func profileEvidenceConversation(hub *model.MessageHub) string {
	if hub.IsGroup {
		return strings.TrimSpace(hub.GroupID)
	}
	return strings.TrimSpace(hub.ConversationID)
}

func (s *CustomerProfileService) recordEnforcedProfileReceipt(ctx context.Context, hub *model.MessageHub) (string, bool, error) {
	if s.evidenceRepo == nil || s.gate == nil {
		return "", true, nil
	}
	scope := messagePolicyScope(hub.Platform, hub.AccountID, hub.IsGroup, hub.Extra)
	decision, err := s.gate.Decide(ctx, scope, AccountMessageProfile)
	if err != nil {
		return "", false, err
	}
	if decision.Account == nil || decision.AgentID == 0 || !decision.Enabled {
		return "", false, nil
	}
	policy, err := s.evidenceRepo.CurrentPolicy(ctx, hub.Platform, decision.Account.ID, decision.AgentID)
	if err != nil || policy == nil {
		return "", err == nil, err
	}
	if policy.Mode == "observe" {
		return policy.Mode, true, nil
	}
	partition := "fresh"
	if hub.ID <= policy.MaxHubID || !profileMessageAfterCutover(hub, policy) {
		partition = "history"
	}
	eligibility := "eligible"
	if !decision.Enabled || !customerProfileMessageEligible(hub) {
		eligibility = "excluded"
	}
	effectStatus := "pending"
	if partition == "history" || eligibility != "eligible" {
		effectStatus = "review"
	}
	receipt := profileTagReceiptFor(policy, hub, eligibility, partition, effectStatus)
	if policy.Mode != "paused" && eligibility != "eligible" {
		receipt.ResultCode = "excluded"
		receipt.FirstCompletedAt = timePointer(time.Now())
	}
	if policy.Mode == "paused" {
		receipt.Partition = "paused"
		receipt.EffectStatus = "blocked"
		receipt.Reason = "paused"
	}
	if err := s.evidenceRepo.RegisterReceipt(ctx, receipt); err != nil {
		return policy.Mode, false, err
	}
	if eligibility != "eligible" {
		return policy.Mode, false, nil
	}
	return policy.Mode, policy.Mode != "paused" && partition == "fresh" && eligibility == "eligible", nil
}

func profileTagReceiptFor(policy *model.ProfileEvidencePolicy, hub *model.MessageHub, eligibility, partition, effectStatus string) *model.ProfileTagReceipt {
	if hub == nil || policy == nil {
		return nil
	}
	now := time.Now()
	return &model.ProfileTagReceipt{
		HubID: hub.ID, AccountID: policy.AccountID, Platform: hub.Platform, IsGroup: hub.IsGroup,
		AgentID: policy.AgentID, PolicyVersion: policy.Version, Mode: policy.Mode,
		Eligibility: eligibility, Reason: "", InitialPartition: partition, Partition: partition,
		ReceivedAt: hub.CreatedAt, EffectStatus: effectStatus, CreatedAt: now,
	}
}

func profileMessageAfterCutover(hub *model.MessageHub, policy *model.ProfileEvidencePolicy) bool {
	return hub != nil && policy != nil && policy.CutoverAt != nil && !hub.CreatedAt.Before(*policy.CutoverAt)
}

func timePointer(value time.Time) *time.Time { return &value }

func (s *CustomerProfileService) processProfileEvidencePolicy(ctx context.Context, accountID, agentID uint, threshold int, hub *model.MessageHub, agent *model.AIAgent, rule *model.CustomerProfileRule, task *model.CustomerProfileTask) (bool, time.Time, bool, error) {
	if s == nil || s.evidenceRepo == nil {
		return false, time.Time{}, false, nil
	}
	receipt, err := s.evidenceRepo.GetReceipt(ctx, hub.ID)
	if err != nil {
		return false, time.Time{}, true, err
	}
	if receipt != nil && agentID == 0 {
		agentID = receipt.AgentID
	}
	policy, err := s.evidenceRepo.CurrentPolicy(ctx, hub.Platform, accountID, agentID)
	if err != nil || policy == nil {
		if err != nil {
			return false, time.Time{}, true, err
		}
		if receipt != nil && (receipt.Mode == "enforce" || receipt.Mode == "paused") {
			complete, retryAt, completeErr := s.completeProfileEvidence(ctx, receipt, "policy_unavailable", "review", time.Time{})
			return complete, retryAt, true, completeErr
		}
		return false, time.Time{}, false, nil
	}
	if receipt != nil && receipt.Mode == "paused" {
		complete, retryAt, completeErr := s.completeProfileEvidence(ctx, receipt, "paused", "blocked", time.Time{})
		return complete, retryAt, true, completeErr
	}
	if receipt != nil && receipt.Mode == "enforce" {
		complete, retryAt, enforceErr := s.enforceProfileEvidence(ctx, policy, agent, rule, hub, task)
		return complete, retryAt, true, enforceErr
	}
	switch policy.Mode {
	case "observe":
		return false, time.Time{}, false, nil
	case "paused":
		complete, retryAt, enforceErr := s.enforceProfileEvidence(ctx, policy, agent, rule, hub, task)
		return complete, retryAt, true, enforceErr
	case "enforce":
		if threshold > 1 {
			progress, progressErr := repository.NewProfileSubjectProgressRepositoryForBatch(s.profileBatchRepository()).Get(ctx, customerProfileSubjectKey(hub))
			if progressErr != nil {
				return false, time.Time{}, true, progressErr
			}
			afterID := uint(0)
			if progress != nil {
				afterID = progress.LastSettledHubID
			}
			if !s.profileThresholdReached(ctx, hub, threshold, afterID) {
				return true, time.Time{}, true, nil
			}
		}
		complete, retryAt, enforceErr := s.enforceProfileEvidence(ctx, policy, agent, rule, hub, task)
		return complete, retryAt, true, enforceErr
	default:
		return false, time.Time{}, true, fmt.Errorf("画像策略模式无效")
	}
}

func logProfileEvidenceFailure(hubID uint, err error) {
	logger.Warnf("[customer-profile] 画像证据处理失败 hub=%d: %v", hubID, err)
}
