package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"runtime/debug"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"

	"hivemtk-user/internal/aiagent/llm"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/utils"
	"hivemtk-user/internal/pkg/utils/logger"
	"hivemtk-user/internal/repository"
)

const (
	customerProfileWorkers      = 2
	customerProfileQueueSize    = 1024
	customerProfileHistoryLimit = 80
	customerProfileRetryBackoff = 5 * time.Minute
	customerProfileSource       = "ai_profile"
	customerProfileMaxTagRunes  = 20
	customerProfileMinTagRunes  = 2
	customerProfileDefaultConf  = 0.6
	customerProfileMessageRunes = 300
	customerProfileTotalRunes   = 12000
)

var errCustomerProfileInvalidTags = errors.New("画像模型未返回合法标签或明确空数组")

type customerProfileTag struct {
	Tag        string  `json:"tag"`
	Category   string  `json:"category"`
	Confidence float64 `json:"confidence"`
}

type customerProfileJudgement struct {
	Tags                []customerProfileTag `json:"tags"`
	Summary             string               `json:"summary"`
	RequestedModel      string               `json:"-"`
	Model               string               `json:"-"`
	ModelFallbackReason string               `json:"-"`
	ValidEmptyTags      bool                 `json:"-"`
}

func (j *customerProfileJudgement) UnmarshalJSON(data []byte) error {
	trimmed := strings.TrimSpace(string(data))
	if strings.HasPrefix(trimmed, "[") {
		j.Summary = ""
		j.Tags = profileTagsFromRaw(json.RawMessage(trimmed))
		j.ValidEmptyTags = strings.TrimSpace(trimmed) == "[]"
		return nil
	}
	var raw struct {
		Tags    json.RawMessage `json:"tags"`
		TagCN   json.RawMessage `json:"标签"`
		Summary string          `json:"summary"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	j.Summary = raw.Summary
	tagRaw := raw.Tags
	if len(tagRaw) == 0 {
		tagRaw = raw.TagCN
	}
	j.Tags = profileTagsFromRaw(tagRaw)
	var emptyTags []json.RawMessage
	if strings.HasPrefix(strings.TrimSpace(string(tagRaw)), "[") && json.Unmarshal(tagRaw, &emptyTags) == nil && len(emptyTags) == 0 {
		j.ValidEmptyTags = true
	}
	return nil
}

func profileTagsFromRaw(raw json.RawMessage) []customerProfileTag {
	if len(raw) == 0 {
		return nil
	}
	var text string
	if json.Unmarshal(raw, &text) == nil {
		return profileTagsFromText(text)
	}
	var mapping map[string]float64
	if json.Unmarshal(raw, &mapping) == nil {
		keys := make([]string, 0, len(mapping))
		for tag := range mapping {
			keys = append(keys, tag)
		}
		sort.Strings(keys)
		tags := make([]customerProfileTag, 0, len(keys))
		for _, tag := range keys {
			if strings.TrimSpace(tag) != "" {
				tags = append(tags, customerProfileTag{Tag: tag, Confidence: mapping[tag]})
			}
		}
		return tags
	}
	var items []json.RawMessage
	if json.Unmarshal(raw, &items) != nil {
		return nil
	}
	tags := make([]customerProfileTag, 0, len(items))
	for _, item := range items {
		var text string
		if json.Unmarshal(item, &text) == nil {
			tags = append(tags, profileTagsFromText(text)...)
			continue
		}
		var obj map[string]json.RawMessage
		if json.Unmarshal(item, &obj) != nil {
			continue
		}
		tag := profileFirstNonEmpty(
			profileRawString(obj["tag"]), profileRawString(obj["name"]),
			profileRawString(obj["label"]), profileRawString(obj["value"]),
			profileRawString(obj["标签"]),
		)
		if tag == "" {
			continue
		}
		confidence := profileFirstPositive(
			profileRawFloat(obj["confidence"]), profileRawFloat(obj["score"]),
			profileRawFloat(obj["置信度"]),
		)
		category := profileFirstNonEmpty(
			profileRawString(obj["category"]), profileRawString(obj["type"]),
			profileRawString(obj["类别"]),
		)
		tags = append(tags, customerProfileTag{Tag: tag, Category: category, Confidence: confidence})
	}
	return tags
}

func profileRawString(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var text string
	if json.Unmarshal(raw, &text) == nil {
		return text
	}
	return ""
}

func profileRawFloat(raw json.RawMessage) float64 {
	if len(raw) == 0 {
		return 0
	}
	var number float64
	if json.Unmarshal(raw, &number) == nil {
		return number
	}
	var text string
	if json.Unmarshal(raw, &text) == nil {
		if parsed, err := strconv.ParseFloat(strings.TrimSpace(text), 64); err == nil {
			return parsed
		}
	}
	return 0
}

func profileFirstPositive(values ...float64) float64 {
	for _, value := range values {
		if value > 0 {
			return value
		}
	}
	return 0
}

func profileTagsFromText(text string) []customerProfileTag {
	parts := strings.FieldsFunc(text, func(r rune) bool {
		switch r {
		case ',', '，', '、', ';', '；', '\n':
			return true
		}
		return false
	})
	tags := make([]customerProfileTag, 0, len(parts))
	for _, part := range parts {
		if trimmed := strings.TrimSpace(part); trimmed != "" {
			tags = append(tags, customerProfileTag{Tag: trimmed})
		}
	}
	return tags
}

func profileFirstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

type customerProfileJudgeRequest struct {
	AgentID      uint
	Model        string
	SystemPrompt string
	Transcript   string
	Retry        bool
	RequestID    string
}

type customerProfileJudge interface {
	Judge(ctx context.Context, req customerProfileJudgeRequest) (*customerProfileJudgement, error)
}

type customerProfileDispatchClient interface {
	DispatchStructured(context.Context, llm.DispatchRequest, any) (*llm.DispatchResult, error)
}

type dispatcherCustomerProfileJudge struct {
	dispatcher customerProfileDispatchClient
}

func (req customerProfileJudgeRequest) dispatchRequest() llm.DispatchRequest {
	return llm.DispatchRequest{
		Scenario: llm.ScenarioLowCost,
		Model:    strings.TrimSpace(req.Model),
		Messages: []llm.ChatMessage{
			{Role: "system", Content: req.SystemPrompt},
			{Role: "user", Content: req.Transcript},
		},
		MaxTokens:             1024,
		Temperature:           0.3,
		AgentID:               strconv.FormatUint(uint64(req.AgentID), 10),
		RequestIdempotencyKey: req.RequestID,
		JSONMode:              true,
		StrictOutput:          true,
		DisableThinking:       true,
	}
}

func (j *dispatcherCustomerProfileJudge) Judge(ctx context.Context, req customerProfileJudgeRequest) (*customerProfileJudgement, error) {
	dispatcher := j.dispatcher
	if dispatcher == nil {
		global := llm.GetGlobalDispatcher()
		if global == nil {
			return nil, errors.New("llm dispatcher 未初始化")
		}
		dispatcher = global
	}
	var out customerProfileJudgement
	dispatchReq := req.dispatchRequest()
	result, err := dispatcher.DispatchStructured(ctx, dispatchReq, &out)
	if result != nil {
		out.RequestedModel = result.RequestedModel
		out.Model = result.Model
		out.ModelFallbackReason = result.ModelFallbackReason
	}
	if out.RequestedModel == "" {
		out.RequestedModel = dispatchReq.Model
	}
	if err != nil {
		return &out, err
	}
	if len(out.Tags) == 0 && result != nil {
		logger.Warnf("[customer-profile] 判定未解析出标签 agent=%d content=%s", req.AgentID, clipProfileRunes(result.Content, 400))
	}
	return &out, nil
}

type CustomerProfileService struct {
	queue                    chan *model.MessageHub
	workers                  int
	taskRepo                 *repository.CustomerProfileTaskRepository
	gate                     *AccountMessageGate
	hubRepo                  *repository.MessageHubRepository
	runRepo                  repository.CustomerProfileRunRepository
	custRepo                 repository.CustomerRepository
	agentRepo                *repository.AIAgentRepository
	ruleRepo                 repository.CustomerProfileRuleRepository
	assignmentRepo           repository.CustomerTagAssignmentRepository
	evidenceRepo             repository.ProfileTagEvidenceRepository
	history                  *MessageHistoryReader
	judge                    customerProfileJudge
	evidenceJudge            profileTagEvidenceJudge
	outcomeService           *ModelDispatchOutcomeService
	workFailures             *agentWorkFailureService
	batchRepo                *repository.ProfileBatchRepository
	beforeProfileBatchCommit func(context.Context) error
	locks                    sync.Map
	cancel                   context.CancelFunc
	wg                       sync.WaitGroup
}

var customerProfileSingleton atomic.Pointer[CustomerProfileService]

func EnqueueCustomerProfile(hub *model.MessageHub) {
	if svc := customerProfileSingleton.Load(); svc != nil {
		svc.Enqueue(hub)
	}
}

func NewCustomerProfileService() *CustomerProfileService {
	ctx, cancel := context.WithCancel(context.Background())
	s := &CustomerProfileService{
		queue:          make(chan *model.MessageHub, customerProfileQueueSize),
		workers:        customerProfileWorkers,
		taskRepo:       repository.NewCustomerProfileTaskRepository(),
		gate:           NewAccountMessageGate(),
		hubRepo:        repository.NewMessageHubRepository(),
		runRepo:        repository.NewCustomerProfileRunRepository(),
		custRepo:       repository.NewCustomerRepository(),
		agentRepo:      repository.NewAIAgentRepository(),
		ruleRepo:       repository.NewCustomerProfileRuleRepository(),
		assignmentRepo: repository.NewCustomerTagAssignmentRepository(),
		evidenceRepo:   repository.NewProfileTagEvidenceRepository(),
		history:        NewMessageHistoryReader(repository.NewMessageHubRepository(), repository.NewSessionMessageRepository()),
		judge:          &dispatcherCustomerProfileJudge{},
		evidenceJudge:  &dispatcherProfileTagEvidenceJudge{},
		outcomeService: NewModelDispatchOutcomeService(repository.NewModelDispatchOutcomeRepository()),
		workFailures:   newAgentWorkFailureService(),
		batchRepo:      repository.NewProfileBatchRepository(),
		cancel:         cancel,
	}
	if os.Getenv("CUSTOMER_PROFILE_DISABLED") == "1" {
		logger.Warnf("[customer-profile] CUSTOMER_PROFILE_DISABLED 已设置，画像 worker 不启动")
		return s
	}
	customerProfileSingleton.Store(s)
	for i := 0; i < s.workers; i++ {
		s.wg.Add(1)
		utils.SafeGo(ctx, "customer-profile.worker", s.worker)
	}
	s.wg.Add(1)
	utils.SafeGo(ctx, "customer-profile.recovery", s.recoveryWorker)
	s.wg.Add(1)
	utils.SafeGo(ctx, "customer-profile.failure-scan", s.scanProfileWorkFailuresLoop)
	logger.Infof("[customer-profile] 服务已启动，worker=%d queue=%d", s.workers, customerProfileQueueSize)
	return s
}

func (s *CustomerProfileService) Stop() {
	if s == nil {
		return
	}
	if s.cancel != nil {
		s.cancel()
	}
	s.wg.Wait()
}

func customerProfileMessageEligible(hub *model.MessageHub) bool {
	return hub != nil && hub.Direction == "inbound" && !hub.IsAIReply &&
		strings.TrimSpace(hub.Content) != "" && !leadMiningSkipHub(hub)
}

func (s *CustomerProfileService) Enqueue(hub *model.MessageHub) {
	if s == nil || !customerProfileMessageEligible(hub) || hub.ID == 0 || hub.TenantID == 0 {
		return
	}
	tenantContext := tenant.OnlyTenant(context.Background(), hub.TenantID)
	mode, shouldQueue, err := s.recordEnforcedProfileReceipt(tenantContext, hub)
	if err != nil {
		logger.Warnf("[customer-profile] 登记画像策略收据失败 id=%d tenant=%d: %v", hub.ID, hub.TenantID, err)
		return
	}
	if mode == "paused" || !shouldQueue {
		return
	}
	if s.gate != nil {
		decision, gateErr := s.gate.Decide(tenantContext, messagePolicyScope(hub.Platform, hub.AccountID, hub.IsGroup, hub.Extra), AccountMessageProfile)
		if gateErr != nil {
			logger.Warnf("[customer-profile] 画像账号策略解析失败 id=%d tenant=%d: %v", hub.ID, hub.TenantID, gateErr)
			return
		}
		if decision.Account == nil || !decision.Enabled || decision.AgentID == 0 {
			return
		}
		conversationID := profileConversationIdentity(hub)
		var afterID uint
		if s.runRepo != nil {
			run, runErr := s.runRepo.GetByConversation(tenantContext, decision.Account.ID, conversationID)
			if runErr != nil {
				logger.Warnf("[customer-profile] 读取画像游标失败 id=%d tenant=%d: %v", hub.ID, hub.TenantID, runErr)
				return
			}
			if run != nil {
				afterID = run.LastMessageID
				if hub.ID <= afterID {
					return
				}
			}
		}
		if !s.profileThresholdReached(tenantContext, hub, decision.Threshold, afterID) {
			return
		}
		if hub.IsGroup && decision.Threshold > 1 && s.taskRepo != nil {
			active, activeErr := s.taskRepo.HasActiveTaskForSubject(tenantContext, customerProfileSubjectKey(hub), customerProfileSessionKey(hub))
			if activeErr != nil {
				logger.Warnf("[customer-profile] 查询在途画像任务失败 id=%d tenant=%d: %v", hub.ID, hub.TenantID, activeErr)
				return
			}
			if active {
				return
			}
		}
	}
	if s.taskRepo != nil {
		partition := "fresh"
		policyVersion := uint(0)
		if s.evidenceRepo != nil {
			receipt, receiptErr := s.evidenceRepo.GetReceipt(tenantContext, hub.ID)
			if receiptErr != nil {
				logger.Warnf("[customer-profile] 读取画像收据失败 id=%d tenant=%d: %v", hub.ID, hub.TenantID, receiptErr)
				return
			}
			if receipt != nil {
				if receipt.Partition != "" {
					partition = receipt.Partition
				}
				policyVersion = receipt.PolicyVersion
			}
		}
		if err := s.taskRepo.AcceptProfileHub(tenantContext, hub, customerProfileSessionKey(hub), customerProfileSubjectKey(hub), partition, policyVersion, time.Now()); err != nil {
			logger.Warnf("[customer-profile] 持久化受理任务失败 id=%d tenant=%d: %v", hub.ID, hub.TenantID, err)
			return
		}
	}
	select {
	case s.queue <- &model.MessageHub{ID: hub.ID, TenantID: hub.TenantID}:
	default:
		logger.Warnf("[customer-profile] 队列已满，持久任务等待恢复 id=%d tenant=%d", hub.ID, hub.TenantID)
	}
}

func profileConversationIdentity(hub *model.MessageHub) string {
	historyConversationID := hub.ConversationID
	if hub.IsGroup {
		historyConversationID = hub.GroupID
		if historyConversationID == "" {
			historyConversationID = hub.ConversationID
		}
	}
	conversationID := historyConversationID
	if hub.IsGroup {
		conversationID = historyConversationID + ":sender:" + strings.TrimSpace(hub.SenderID)
	}
	if conversationID == "" {
		conversationID = "sender:" + hub.SenderID
	}
	return conversationID
}

func (s *CustomerProfileService) worker(ctx context.Context) {
	defer s.wg.Done()
	for {
		select {
		case <-ctx.Done():
			return
		case queued := <-s.queue:
			if queued == nil {
				continue
			}
			s.handleQueued(ctx, queued)
		}
	}
}

func (s *CustomerProfileService) handleQueued(ctx context.Context, queued *model.MessageHub) {
	defer func() {
		if r := recover(); r != nil {
			logger.Errorf("[customer-profile] worker panic: %v\n%s", r, debug.Stack())
		}
	}()
	if s.taskRepo == nil || queued == nil || queued.TenantID == 0 || queued.ID == 0 {
		return
	}
	tenantContext := tenant.OnlyTenant(ctx, queued.TenantID)
	claim, err := s.profileBatchRepository().ClaimBatchHub(tenantContext, queued.ID, time.Now(), customerProfileTaskClaimLease, profileBatchLimits())
	if err != nil {
		logger.Warnf("[customer-profile] 领取持久任务失败 id=%d tenant=%d: %v", queued.ID, queued.TenantID, err)
		return
	}
	if claim == nil {
		return
	}
	s.processProfileBatch(tenantContext, claim)
}

func (s *CustomerProfileService) currentProfileTime() time.Time {
	if s != nil && s.workFailures != nil {
		return s.workFailures.now()
	}
	return time.Now()
}

func (s *CustomerProfileService) conversationLock(key string) (func(), bool) {
	value, _ := s.locks.LoadOrStore(key, &sync.Mutex{})
	mu := value.(*sync.Mutex)
	if !mu.TryLock() {
		return nil, false
	}
	return mu.Unlock, true
}

func profileHistoryWindow(hub *model.MessageHub, conversationID string) repository.MessageHubHistoryWindow {
	if hub != nil && !hub.IsGroup && strings.TrimSpace(hub.ConversationID) == "" {
		return repository.MessageHubHistoryWindow{StablePeerID: hub.SenderID}
	}
	return repository.MessageHubHistoryWindow{ConversationID: conversationID}
}

func (s *CustomerProfileService) processWithDisposition(ctx context.Context, hub *model.MessageHub, task *model.CustomerProfileTask) (bool, time.Time, error) {
	return s.processProfileHub(ctx, hub, task, true)
}

func (s *CustomerProfileService) processProfileHub(ctx context.Context, hub *model.MessageHub, task *model.CustomerProfileTask, useRunCursor bool) (bool, time.Time, error) {
	if s == nil || !customerProfileMessageEligible(hub) {
		return true, time.Time{}, nil
	}
	if err := s.validateProfileTaskClaim(ctx, task); err != nil {
		return false, time.Time{}, err
	}
	scope := messagePolicyScope(hub.Platform, hub.AccountID, hub.IsGroup, hub.Extra)
	decision, err := s.gate.Decide(ctx, scope, AccountMessageProfile)
	if err != nil {
		return false, time.Time{}, err
	}
	if decision.Account == nil || !decision.Enabled {
		if s.evidenceRepo != nil {
			receipt, receiptErr := s.evidenceRepo.GetReceipt(ctx, hub.ID)
			if receiptErr != nil {
				return false, time.Time{}, receiptErr
			}
			if receipt != nil && receipt.Mode == "paused" {
				return s.completeProfileEvidence(ctx, receipt, "paused", "blocked", time.Time{})
			}
			if receipt != nil && receipt.Mode == "enforce" {
				resultCode := "account_unavailable"
				if decision.Account != nil {
					resultCode = "account_disabled"
				}
				return s.completeProfileEvidence(ctx, receipt, resultCode, "review", time.Time{})
			}
		}
		return true, time.Time{}, nil
	}
	historyConversationID := hub.ConversationID
	if hub.IsGroup {
		historyConversationID = hub.GroupID
		if historyConversationID == "" {
			historyConversationID = hub.ConversationID
		}
	}
	conversationID := historyConversationID
	if hub.IsGroup {
		conversationID = historyConversationID + ":sender:" + strings.TrimSpace(hub.SenderID)
	}
	if conversationID == "" {
		conversationID = "sender:" + hub.SenderID
	}
	if useRunCursor {
		unlock, ok := s.conversationLock(fmt.Sprintf("%d:%s", decision.Account.ID, conversationID))
		if !ok {
			return false, s.currentProfileTime().Add(customerProfileLockRetryDelay), nil
		}
		defer unlock()
	}
	agent, err := s.agentRepo.GetByID(ctx, decision.AgentID)
	if err != nil {
		return false, time.Time{}, err
	}
	if agent == nil || !strings.EqualFold(agent.AgentType, string(model.AgentTypeCustomerProfile)) || agent.Status != 1 {
		if complete, retryAt, handled, policyErr := s.processProfileEvidencePolicy(ctx, decision.Account.ID, decision.AgentID, decision.Threshold, hub, agent, nil, task); handled || policyErr != nil {
			return complete, retryAt, policyErr
		}
		return true, time.Time{}, nil
	}
	rule, err := s.ruleRepo.GetByScope(ctx, "agent", agent.ID)
	if err != nil {
		return false, time.Time{}, err
	}
	if rule != nil && !rule.Enabled {
		if complete, retryAt, handled, policyErr := s.processProfileEvidencePolicy(ctx, decision.Account.ID, decision.AgentID, decision.Threshold, hub, agent, rule, task); handled || policyErr != nil {
			return complete, retryAt, policyErr
		}
		return true, time.Time{}, nil
	}
	if complete, retryAt, handled, policyErr := s.processProfileEvidencePolicy(ctx, decision.Account.ID, decision.AgentID, decision.Threshold, hub, agent, rule, task); handled || policyErr != nil {
		return complete, retryAt, policyErr
	}

	afterID := uint(0)
	cursorOnFailure := uint(0)
	var existingRun *model.CustomerProfileRun
	if useRunCursor {
		run, runErr := s.runRepo.GetByConversation(ctx, decision.Account.ID, conversationID)
		if runErr != nil {
			return false, time.Time{}, runErr
		}
		if task == nil && run != nil && run.Status == "failed" && run.LastRunAt != nil && time.Since(*run.LastRunAt) < customerProfileRetryBackoff {
			return false, run.LastRunAt.Add(customerProfileRetryBackoff), nil
		}
		if run != nil {
			afterID = run.LastMessageID
			cursorOnFailure = afterID
			if hub.ID <= afterID {
				return true, time.Time{}, nil
			}
		}
	} else {
		run, runErr := s.runRepo.GetByConversation(ctx, decision.Account.ID, conversationID)
		if runErr != nil {
			return false, time.Time{}, runErr
		}
		existingRun = run
		if run != nil {
			cursorOnFailure = run.LastMessageID
		}
	}
	historyScope := repository.MessageHubHistoryScope{Platform: hub.Platform, AccountIDs: []string{hub.AccountID}, IsGroup: hub.IsGroup}
	window := profileHistoryWindow(hub, historyConversationID)
	count, err := s.hubRepo.CountSince(ctx, historyScope, window, afterID)
	if err != nil {
		logger.Warnf("[customer-profile] 统计窗口消息数失败 account=%d conversation=%s: %v", decision.Account.ID, conversationID, err)
		return false, time.Time{}, err
	}
	logger.Infof("[customer-profile] 画像触发 count=%d account=%d conversation=%s is_group=%t",
		count, decision.Account.ID, conversationID, hub.IsGroup)
	if count == 0 || int(count) < decision.Threshold {
		return true, time.Time{}, nil
	}

	if err := s.validateProfileTaskClaim(ctx, task); err != nil {
		return false, time.Time{}, err
	}
	tid, _ := tenant.FromContext(ctx)
	customer, err := s.resolveProfileCustomer(ctx, tid, hub, decision.Account.ID)
	if err != nil {
		return false, time.Time{}, err
	}
	transcript, err := s.profileTranscript(ctx, tid, hub)
	if err != nil {
		return false, time.Time{}, err
	}
	if strings.TrimSpace(transcript) == "" {
		return true, time.Time{}, nil
	}
	if err := s.validateProfileTaskClaim(ctx, task); err != nil {
		return false, time.Time{}, err
	}

	judgement, tags, err := s.judgeWithFallback(ctx, agent, rule, customer, hub, transcript)
	if task != nil {
		task.RequestedModel = strings.TrimSpace(agent.LLMModel)
		task.Model = ""
		task.ModelFallbackReason = ""
		if judgement != nil {
			if judgement.RequestedModel != "" {
				task.RequestedModel = judgement.RequestedModel
			}
			task.Model = judgement.Model
			task.ModelFallbackReason = judgement.ModelFallbackReason
		}
		if err := s.taskRepo.RecordModelSelectionAndRenewClaim(ctx, task, s.currentProfileTime(), customerProfileTaskClaimLease); err != nil {
			return false, time.Time{}, err
		}
	}
	if err != nil {
		if !errors.Is(err, repository.ErrCustomerProfileTaskClaimLost) {
			s.recordRunFailure(ctx, decision.Account.ID, conversationID, hub, customer, agent, cursorOnFailure, int(count), err)
		}
		return false, time.Time{}, err
	}
	if err := s.validateProfileTaskClaim(ctx, task); err != nil {
		return false, time.Time{}, err
	}
	if err := s.persistTags(ctx, customer, tags); err != nil {
		if !errors.Is(err, repository.ErrCustomerProfileTaskClaimLost) {
			s.recordRunFailure(ctx, decision.Account.ID, conversationID, hub, customer, agent, cursorOnFailure, int(count), err)
		}
		return false, time.Time{}, err
	}
	if err := s.validateProfileTaskClaim(ctx, task); err != nil {
		return false, time.Time{}, err
	}
	now := s.currentProfileTime()
	tagsJSON := "[]"
	if len(tags) > 0 {
		if encoded, encodeErr := json.Marshal(tags); encodeErr == nil {
			tagsJSON = string(encoded)
		}
	}
	summary := ""
	status := "completed"
	if judgement != nil {
		summary = strings.TrimSpace(judgement.Summary)
		if len(tags) == 0 && judgement.ValidEmptyTags {
			status = "no_signal"
		}
	}
	runRecord := &model.CustomerProfileRun{
		ChannelAccountID: decision.Account.ID,
		ConversationID:   conversationID,
		Platform:         hub.Platform,
		IsGroup:          hub.IsGroup,
		CustomerID:       customer.ID,
		AgentID:          agent.ID,
		LastMessageID:    hub.ID,
		MessageCount:     int(count),
		Status:           status,
		Tags:             tagsJSON,
		Summary:          summary,
		LastRunAt:        &now,
	}
	if !useRunCursor && existingRun != nil && existingRun.LastMessageID > hub.ID {
		runRecord.LastMessageID = existingRun.LastMessageID
		runRecord.MessageCount = existingRun.MessageCount
	}
	if err := s.runRepo.Upsert(ctx, runRecord); err != nil {
		return false, time.Time{}, err
	}
	return true, time.Time{}, nil
}

func (s *CustomerProfileService) recordRunFailure(ctx context.Context, accountID uint, conversationID string, hub *model.MessageHub, customer *model.Customer, agent *model.AIAgent, lastMessageID uint, count int, cause error) {
	if s.runRepo == nil || hub == nil {
		return
	}
	now := time.Now()
	run := &model.CustomerProfileRun{
		ChannelAccountID: accountID,
		ConversationID:   conversationID,
		Platform:         hub.Platform,
		IsGroup:          hub.IsGroup,
		AgentID:          agent.ID,
		LastMessageID:    lastMessageID,
		MessageCount:     count,
		Status:           "failed",
		Error:            cause.Error(),
		LastRunAt:        &now,
	}
	if customer != nil {
		run.CustomerID = customer.ID
	}
	if err := s.runRepo.Upsert(ctx, run); err != nil {
		logger.Warnf("[customer-profile] 记录失败状态失败: %v", err)
	}
}

func (s *CustomerProfileService) resolveProfileCustomer(ctx context.Context, tid uint, hub *model.MessageHub, canonicalAccountID uint) (*model.Customer, error) {
	name := strings.TrimSpace(hub.SenderName)
	if name == "" {
		name = hub.SenderID
	}
	customer := &model.Customer{
		TenantID:             tid,
		Name:                 name,
		SourceChannel:        hub.Platform,
		SourceAccountID:      hub.AccountID,
		SourceConversationID: hub.ConversationID,
		SourceMessageID:      hub.MsgID,
	}
	if isPersonalWechatPlatform(hub.Platform) {
		if tid != hub.TenantID {
			return nil, ErrChannelTenantUnresolved
		}
		resolved, created, err := resolvePersonalWechatCustomer(ctx, s.custRepo, customer, hub.SenderID)
		if err == nil && !created && resolved != nil {
			customer.UnifiedID = resolved.UnifiedID
			return recordInboundOrigin(ctx, s.custRepo, resolved, customer, hub)
		}
		return resolved, err
	}
	customer.UnifiedID = leadMiningUnifiedIDFor(hub.Platform, hub.AccountID, hub.SenderID)
	if customer.UnifiedID == "" {
		return nil, errors.New("客户身份不可识别")
	}
	if hub.Direction == "inbound" {
		recordCustomerTouch(customer, inboundTouchTime(hub))
	}
	if isWebVisitorPlatform(hub.Platform) {
		if tid == 0 || (hub.TenantID != 0 && hub.TenantID != tid) {
			return nil, ErrChannelTenantUnresolved
		}
		resolved, created, err := resolveWebVisitorCustomer(ctx, s.custRepo, customer, hub.SenderID, canonicalAccountID)
		if err == nil && !created {
			return recordInboundOrigin(ctx, s.custRepo, resolved, customer, hub)
		}
		return resolved, err
	}
	if existing, err := findInboundCustomer(ctx, s.custRepo, customer.UnifiedID); err != nil || existing != nil {
		if err != nil {
			return nil, err
		}
		return recordInboundOrigin(ctx, s.custRepo, existing, customer, hub)
	}
	applyLeadMiningIdentity(customer, hub.Platform, hub.SenderID)
	if err := s.custRepo.Create(ctx, customer); err != nil {
		return nil, err
	}
	return customer, nil
}

func (s *CustomerProfileService) profileTranscript(ctx context.Context, tid uint, hub *model.MessageHub) (string, error) {
	q := MessageHistoryQuery{
		TenantID:   tid,
		Platform:   hub.Platform,
		AccountIDs: []string{hub.AccountID},
		IsGroup:    hub.IsGroup,
		Limit:      customerProfileHistoryLimit,
	}
	switch {
	case hub.IsGroup:
		q.GroupID = hub.GroupID
	case hub.ConversationID != "":
		q.ConversationID = hub.ConversationID
	default:
		q.StablePeerID = hub.SenderID
	}
	messages, err := s.history.List(ctx, q)
	if err != nil {
		return "", err
	}
	return buildProfileTranscript(messages, hub), nil
}

func buildProfileTranscript(messages []HistoryMessage, hub *model.MessageHub) string {
	header := ""
	if hub != nil && hub.IsGroup {
		if name := strings.TrimSpace(profileExtraString(hub.Extra, "group_name")); name != "" {
			header = "群聊名称：" + name
		}
	}
	lines := make([]string, 0, len(messages))
	for _, m := range messages {
		content := strings.TrimSpace(m.Content)
		if content == "" {
			continue
		}
		speaker := strings.TrimSpace(m.SenderName)
		if speaker == "" {
			speaker = strings.TrimSpace(m.SenderID)
		}
		if speaker == "" {
			speaker = roleLabel(m.Role)
		}
		if m.Direction != "" && m.Direction != "inbound" {
			speaker += "（我方）"
		}
		lines = append(lines, speaker+"："+clipProfileRunes(content, customerProfileMessageRunes))
	}
	if len(lines) == 0 && hub != nil {
		speaker := strings.TrimSpace(hub.SenderName)
		if speaker == "" {
			speaker = hub.SenderID
		}
		lines = append(lines, speaker+"："+strings.TrimSpace(hub.Content))
	}
	lines = trimProfileLines(lines, customerProfileTotalRunes)
	parts := make([]string, 0, 3)
	if header != "" {
		parts = append(parts, header)
	}
	parts = append(parts, "对话记录：")
	parts = append(parts, strings.Join(lines, "\n"))
	return strings.TrimSpace(strings.Join(parts, "\n"))
}

func clipProfileRunes(text string, limit int) string {
	runes := []rune(text)
	if len(runes) <= limit {
		return text
	}
	return string(runes[:limit]) + "…"
}

func trimProfileLines(lines []string, limit int) []string {
	total := 0
	start := 0
	for i := len(lines) - 1; i >= 0; i-- {
		total += len([]rune(lines[i])) + 1
		if total > limit {
			start = i + 1
			break
		}
	}
	return lines[start:]
}

func roleLabel(role string) string {
	switch strings.ToLower(strings.TrimSpace(role)) {
	case "assistant":
		return "我方"
	case "user":
		return "客户"
	default:
		return "参与者"
	}
}

func (s *CustomerProfileService) judgeWithFallback(ctx context.Context, agent *model.AIAgent, rule *model.CustomerProfileRule, customer *model.Customer, hub *model.MessageHub, transcript string) (*customerProfileJudgement, []customerProfileTag, error) {
	systemPrompt := buildProfileSystemPrompt(agent, rule, customer, hub)
	keywords, semantic := profileTranscriptSignals(transcript, rule)
	systemPrompt = profilePromptWithSignals(systemPrompt, keywords, semantic)
	judgeRequest := customerProfileJudgeRequest{
		AgentID: agent.ID, Model: strings.TrimSpace(agent.LLMModel),
		SystemPrompt: systemPrompt, Transcript: transcript,
	}
	judgement, err := s.judgeProfileWithOutcome(ctx, agent, hub, judgeRequest)
	if err != nil {
		logger.Warnf("[customer-profile] LLM 判定失败，仅保留关键词/语义候选: %v", err)
		return judgement, nil, err
	}
	if judgement == nil {
		judgement = &customerProfileJudgement{}
	}
	sanitizeCustomerProfileJudgement(judgement)
	if judgement.RequestedModel == "" {
		judgement.RequestedModel = judgeRequest.Model
	}
	tags := sanitizeProfileTags(judgement.Tags, customer, hub)
	if len(tags) == 0 && profileTagsOnlySensitive(judgement.Tags) {
		judgement.Tags = nil
		judgement.ValidEmptyTags = true
		return judgement, nil, nil
	}
	if judgement.ValidEmptyTags && len(judgement.Tags) == 0 {
		return judgement, nil, nil
	}
	if len(tags) == 0 {
		retryPrompt := systemPrompt + "\n上一次输出未提供可用标签。禁止输出 reply/response；仅在原话明确支持时输出标签，没有充分依据时允许返回空数组。"
		retryRequest := judgeRequest
		retryRequest.SystemPrompt = retryPrompt
		retryRequest.Retry = true
		retried, retryErr := s.judgeProfileWithOutcome(ctx, agent, hub, retryRequest)
		if retryErr != nil {
			if retried != nil {
				if retried.RequestedModel == "" {
					retried.RequestedModel = retryRequest.Model
				}
				judgement.RequestedModel = retried.RequestedModel
				judgement.Model = retried.Model
				judgement.ModelFallbackReason = retried.ModelFallbackReason
			}
			return judgement, nil, retryErr
		}
		if retried != nil {
			if retried.RequestedModel == "" {
				retried.RequestedModel = retryRequest.Model
			}
			judgement = retried
			sanitizeCustomerProfileJudgement(judgement)
			tags = sanitizeProfileTags(retried.Tags, customer, hub)
		}
	}
	if len(tags) == 0 && profileTagsOnlySensitive(judgement.Tags) {
		judgement.Tags = nil
		judgement.ValidEmptyTags = true
		return judgement, nil, nil
	}
	if judgement.ValidEmptyTags && len(judgement.Tags) == 0 {
		return judgement, nil, nil
	}
	if len(tags) == 0 {
		return judgement, nil, errCustomerProfileInvalidTags
	}
	judgement.Tags = tags
	return judgement, tags, nil
}

func (s *CustomerProfileService) judgeProfileWithOutcome(ctx context.Context, agent *model.AIAgent, hub *model.MessageHub, request customerProfileJudgeRequest) (*customerProfileJudgement, error) {
	judge, ok := s.judge.(*dispatcherCustomerProfileJudge)
	if !ok || s.outcomeService == nil || s.outcomeService.repo == nil || !s.outcomeService.repo.Ready(ctx) || agent == nil || hub == nil {
		return s.judgeProfile(ctx, request)
	}
	dispatcher := judge.dispatcher
	if dispatcher == nil {
		global := llm.GetGlobalDispatcher()
		if global == nil {
			return s.judgeProfile(ctx, request)
		}
		dispatcher = global
	}
	var accountID uint
	if parsed, err := strconv.ParseUint(strings.TrimSpace(hub.AccountID), 10, 64); err == nil {
		accountID = uint(parsed)
	}
	if accountID == 0 || agent.ID == 0 {
		return s.judgeProfile(ctx, request)
	}
	taskID := fmt.Sprintf("profile-hub-%d", hub.ID)
	if hub.MsgID != "" {
		taskID = fmt.Sprintf("profile-hub-%d-%s", hub.ID, hub.MsgID)
	}
	meta := ModelDispatchMeta{AccountID: accountID, AgentID: agent.ID, Module: "profile", TaskID: taskID, Stage: "profile_legacy"}
	var out customerProfileJudgement
	dispatchReq := request.dispatchRequest()
	judgeCtx, cancel := context.WithTimeout(ctx, customerProfileInferenceTimeout)
	defer cancel()
	result, err := s.outcomeService.Dispatch(judgeCtx, meta, dispatchReq, func(callCtx context.Context, req llm.DispatchRequest) (*llm.DispatchResult, error) {
		return dispatcher.DispatchStructured(callCtx, req, &out)
	}, func(result *llm.DispatchResult) error {
		if result == nil || strings.TrimSpace(result.Content) == "" {
			return errCustomerProfileInvalidTags
		}
		return nil
	})
	if result != nil {
		out.RequestedModel = result.RequestedModel
		out.Model = result.Model
		out.ModelFallbackReason = result.ModelFallbackReason
	}
	if out.RequestedModel == "" {
		out.RequestedModel = dispatchReq.Model
	}
	if err != nil {
		return &out, err
	}
	if len(out.Tags) == 0 && result != nil {
		logger.Warnf("[customer-profile] 判定未解析出标签 agent=%d content=%s", request.AgentID, clipProfileRunes(result.Content, 400))
	}
	return &out, nil
}

func (s *CustomerProfileService) judgeProfile(ctx context.Context, request customerProfileJudgeRequest) (*customerProfileJudgement, error) {
	judgeCtx, cancel := context.WithTimeout(ctx, customerProfileInferenceTimeout)
	defer cancel()
	return s.judge.Judge(judgeCtx, request)
}

func profilePromptWithSignals(systemPrompt string, keywords, semantic []string) string {
	if len(keywords) == 0 && len(semantic) == 0 {
		return systemPrompt
	}
	var b strings.Builder
	b.WriteString(systemPrompt)
	b.WriteString("\n下面是从本轮对话里整理出的候选线索，供你判断时参考：\n")
	if len(keywords) > 0 {
		b.WriteString("关键词命中：" + strings.Join(keywords, "、") + "\n")
	}
	if len(semantic) > 0 {
		b.WriteString("语义相近：" + strings.Join(semantic, "、") + "\n")
	}
	b.WriteString("候选只是提示，不是结论：请结合对话原话判断客户真实情况，输出有原话支撑的标签；与候选无关的标签照常输出，照抄无据的候选会被丢弃。\n")
	return b.String()
}

func buildProfileSystemPrompt(agent *model.AIAgent, rule *model.CustomerProfileRule, customer *model.Customer, hub *model.MessageHub) string {
	var b strings.Builder
	name := "客户画像智能体"
	if agent != nil && strings.TrimSpace(agent.Name) != "" {
		name = strings.TrimSpace(agent.Name)
	}
	b.WriteString("你是「" + name + "」，负责从双方对话中提取客户画像标签。\n")
	b.WriteString("你的唯一任务是输出画像 JSON，不是回复对话；禁止以客服身份作答，禁止输出 reply、response、message 等字段。\n")
	if agent != nil {
		if p := strings.TrimSpace(agent.Persona); p != "" {
			b.WriteString("人设：\n" + p + "\n")
		}
		if p := strings.TrimSpace(agent.SystemPrompt); p != "" {
			b.WriteString("系统提示词：\n" + p + "\n")
		}
	}
	if rule != nil {
		if d := strings.TrimSpace(rule.SystemDescription); d != "" {
			b.WriteString("规则说明：\n" + d + "\n")
		}
		if len(rule.TagPool) > 0 {
			b.WriteString("画像标签池（优先复用，也允许基于原话新增更具体的标签）：\n- " + strings.Join(rule.TagPool, "\n- ") + "\n")
		}
		if len(rule.Keywords) > 0 {
			b.WriteString("重点关注关键词：" + strings.Join(rule.Keywords, "、") + "\n")
		}
		if len(rule.SemanticKeywords) > 0 {
			b.WriteString("语义关注方向：" + strings.Join(rule.SemanticKeywords, "、") + "\n")
		}
	}
	if hub != nil && hub.IsGroup {
		b.WriteString("当前是群聊场景，画像对象是发言人")
		if customer != nil && strings.TrimSpace(customer.Name) != "" {
			b.WriteString("「" + customer.Name + "」")
		}
		b.WriteString("；只依据该发言人自己的表达与可观察行为打标，不要把他人的特征算到他头上。\n")
	}
	b.WriteString("判定要求：\n")
	b.WriteString("1. 只依据对话原话与可观察行为，不臆测收入、健康、宗教、政治倾向等敏感属性。\n")
	b.WriteString("2. 标签必须是 2-20 字的短词，具体、可复用；禁止「客户」「用户」「活跃」「普通」「未知」这类泛词或垃圾词。\n")
	b.WriteString("3. 只有原话有明确依据时才输出标签；没有直接证据时返回空标签数组，不得臆测。\n")
	b.WriteString("4. category 只能是 demographic、behavioral、transactional、psychographic 之一，confidence 为 0-1。\n")
	b.WriteString("5. 只输出 JSON，不要 markdown。格式：{\"tags\":[{\"tag\":\"关注价格\",\"category\":\"behavioral\",\"confidence\":0.8}],\"summary\":\"一句话概括\"}\n")
	return b.String()
}

var genericProfileTags = map[string]struct{}{
	"客户": {}, "用户": {}, "普通用户": {}, "活跃用户": {}, "新用户": {}, "老用户": {},
	"潜在客户": {}, "意向客户": {}, "普通客户": {}, "新客户": {}, "老客户": {},
	"未知": {}, "其他": {}, "无": {}, "暂无": {}, "一般": {}, "正常": {}, "活跃": {},
	"沉默": {}, "人类": {}, "访客": {}, "会员": {}, "陌生人": {},
}

var sensitiveProfileTagTerms = []string{
	"疾病", "病", "诊断", "治疗", "疗法", "用药", "服药", "药品", "药物", "中药", "医药", "药方", "减药", "停药", "戒断", "针灸", "医院", "医生", "医疗", "手术", "抑郁", "焦虑", "精神", "心理", "残疾", "癌", "症状", "体检", "怀孕",
	"宗教", "信仰", "佛教", "基督教", "伊斯兰", "政治", "党派",
	"收入", "工资", "薪资", "月薪", "年薪", "负债", "欠款", "贷款", "存款", "资产", "经济基础",
}

func sensitiveProfileTag(tag string) bool {
	for _, term := range sensitiveProfileTagTerms {
		if strings.Contains(tag, term) {
			return true
		}
	}
	return false
}

func sanitizeCustomerProfileJudgement(judgement *customerProfileJudgement) {
	if judgement == nil {
		return
	}
	for _, term := range sensitiveProfileTagTerms {
		if strings.Contains(judgement.Summary, term) {
			judgement.Summary = "对话包含敏感属性内容，已过滤"
			return
		}
	}
}

func profileTagsOnlySensitive(raw []customerProfileTag) bool {
	checked := false
	for _, item := range raw {
		tag := cleanProfileTag(item.Tag)
		if tag == "" {
			continue
		}
		checked = true
		if !sensitiveProfileTag(tag) {
			return false
		}
	}
	return checked
}

func sanitizeProfileTags(raw []customerProfileTag, customer *model.Customer, hub *model.MessageHub) []customerProfileTag {
	out := make([]customerProfileTag, 0, len(raw))
	seen := make(map[string]struct{}, len(raw))
	customerName := ""
	if customer != nil {
		customerName = strings.TrimSpace(customer.Name)
	}
	speakerName := ""
	if hub != nil {
		speakerName = strings.TrimSpace(hub.SenderName)
	}
	for _, item := range raw {
		tag := cleanProfileTag(item.Tag)
		if tag == "" {
			continue
		}
		if _, ok := genericProfileTags[tag]; ok {
			continue
		}
		if sensitiveProfileTag(tag) {
			continue
		}
		if tag == customerName || tag == speakerName {
			continue
		}
		key := strings.ToLower(tag)
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, customerProfileTag{Tag: tag, Category: normalizeProfileCategory(item.Category), Confidence: normalizeProfileConfidence(item.Confidence)})
	}
	return out
}

func cleanProfileTag(raw string) string {
	tag := strings.TrimSpace(raw)
	tag = strings.TrimLeft(tag, "#＃-—：: ")
	tag = strings.TrimSpace(tag)
	if tag == "" {
		return ""
	}
	if strings.ContainsAny(tag, "\r\n\t") {
		return ""
	}
	runes := []rune(tag)
	if len(runes) < customerProfileMinTagRunes || len(runes) > customerProfileMaxTagRunes {
		return ""
	}
	hasLetter := false
	for _, r := range runes {
		if unicode.IsLetter(r) {
			hasLetter = true
			continue
		}
		if unicode.IsDigit(r) || unicode.IsPunct(r) || unicode.IsSpace(r) {
			continue
		}
		return ""
	}
	if !hasLetter {
		return ""
	}
	return tag
}

func normalizeProfileCategory(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "demographic", "behavioral", "transactional", "psychographic":
		return strings.ToLower(strings.TrimSpace(raw))
	default:
		return "behavioral"
	}
}

func normalizeProfileConfidence(v float64) float64 {
	if v <= 0 {
		return customerProfileDefaultConf
	}
	if v > 1 {
		return 1
	}
	return v
}

func profileExtraString(extra model.JSONMap, key string) string {
	if extra == nil {
		return ""
	}
	value, _ := extra[key].(string)
	return value
}

func (s *CustomerProfileService) findGroupMemberCustomer(ctx context.Context, tid uint, hub *model.MessageHub, senderID string) (*model.Customer, error) {
	if isPersonalWechatPlatform(hub.Platform) {
		if tid != hub.TenantID {
			return nil, ErrChannelTenantUnresolved
		}
		identity, err := newPersonalWechatIdentity(ctx, tid, hub.Platform, hub.AccountID, senderID)
		if err != nil {
			return nil, err
		}
		return identity.find(ctx, s.custRepo)
	}
	unifiedID := leadMiningUnifiedIDFor(hub.Platform, hub.AccountID, senderID)
	if unifiedID == "" {
		return nil, ErrChannelIdentityInvalid
	}
	return s.custRepo.GetByUnifiedID(ctx, unifiedID)
}

func (s *CustomerProfileService) persistGroupMemberTags(ctx context.Context, tid uint, hub *model.MessageHub, ownerCustomerID string) {
	if s == nil || hub == nil || !hub.IsGroup || s.assignmentRepo == nil {
		return
	}
	groupName := ""
	if hub.Extra != nil {
		groupName, _ = hub.Extra["group_name"].(string)
	}
	groupName = strings.TrimSpace(groupName)
	if groupName == "" {
		return
	}
	groupTags := inboundGroupContextTags(groupName)
	if len(groupTags) == 0 {
		return
	}
	groupID := strings.TrimSpace(hub.GroupID)
	if groupID == "" {
		groupID = strings.TrimSpace(hub.ConversationID)
	}
	if groupID == "" {
		return
	}
	memberIDs, err := s.hubRepo.DistinctInboundSenders(ctx, hub.Platform, hub.AccountID, groupID, hub.SenderID)
	if err != nil {
		logger.Warnf("[customer-profile] 读取群成员失败 group=%s: %v", groupID, err)
		return
	}
	profileTags := make([]customerProfileTag, 0, len(groupTags))
	for _, tag := range groupTags {
		profileTags = append(profileTags, customerProfileTag{Tag: tag, Category: "group", Confidence: 0.6})
	}
	for _, senderID := range memberIDs {
		member, gerr := s.findGroupMemberCustomer(ctx, tid, hub, senderID)
		if gerr != nil || member == nil || member.ID == ownerCustomerID {
			continue
		}
		if err := s.persistTags(ctx, member, profileTags); err != nil {
			logger.Warnf("[customer-profile] 群语境标签合并失败 customer=%s: %v", member.ID, err)
		}
	}
}

func (s *CustomerProfileService) persistTags(ctx context.Context, customer *model.Customer, tags []customerProfileTag) error {
	if customer == nil || len(tags) == 0 {
		return nil
	}
	_, err := (crmTagChange{source: customerProfileSource, add: tags}).save(ctx, customer)
	return err
}
