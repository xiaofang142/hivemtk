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

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/utils/logger"
	"hivemtk-user/internal/repository"
)

const (
	profileBatchTotalSlots        = 8
	profileBatchGroupSlots        = 2
	profileBatchIsolationFailures = 3
)

var profileBatchRetryDelays = []time.Duration{
	30 * time.Second,
	120 * time.Second,
	300 * time.Second,
}

func profileBatchLimits() model.ProfileBatchLimits {
	return model.ProfileBatchLimits{Total: profileBatchTotalSlots, PerGroup: profileBatchGroupSlots}
}

func (s *CustomerProfileService) profileBatchRepository() *repository.ProfileBatchRepository {
	if s != nil && s.batchRepo != nil {
		return s.batchRepo
	}
	return repository.NewProfileBatchRepository()
}

func customerProfileSubjectKey(hub *model.MessageHub) string {
	if hub == nil {
		return ""
	}
	platform := strings.ToLower(strings.TrimSpace(hub.GroupCode))
	account := strings.TrimSpace(hub.AccountID)
	sender := strings.TrimSpace(hub.SenderID)
	kind := "private"
	scope := sender
	if strings.TrimSpace(hub.ConversationID) != "" && sender == "" {
		scope = "conversation:" + strings.TrimSpace(hub.ConversationID)
	}
	if hub.IsGroup {
		kind = "group"
		scope = strings.TrimSpace(hub.GroupID)
		if scope == "" {
			scope = strings.TrimSpace(hub.ConversationID)
		}
	}
	raw := strings.Join([]string{fmt.Sprint(hub.TenantID), platform, account, kind, scope, sender}, "\x00")
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}

func profileBatchRequestID(tenantID, hubID uint) string {
	sum := sha256.Sum256([]byte(fmt.Sprintf("profile-member:%d:%d", tenantID, hubID)))
	return hex.EncodeToString(sum[:])
}

func profileBatchInputDigest(accountID, agentID, policyVersion uint, modelName, systemPrompt, transcript string, selected map[uint]model.MessageHub) string {
	ids := make([]uint, 0, len(selected))
	for id := range selected {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(left, right int) bool { return ids[left] < ids[right] })
	var builder strings.Builder
	fmt.Fprintf(&builder, "%d\x00%d\x00%d\x00%s\x00%s\x00%s\x00", accountID, agentID, policyVersion, modelName, systemPrompt, transcript)
	for _, id := range ids {
		fmt.Fprintf(&builder, "%d:%s\x00", id, selected[id].Content)
	}
	sum := sha256.Sum256([]byte(builder.String()))
	return hex.EncodeToString(sum[:])
}

func profileBatchRetryDelay(attempt int) time.Duration {
	if attempt <= 1 {
		return profileBatchRetryDelays[0]
	}
	index := attempt - 1
	if index >= len(profileBatchRetryDelays) {
		index = len(profileBatchRetryDelays) - 1
	}
	return profileBatchRetryDelays[index]
}

func profileBatchFailureResultCode(err error) string {
	if errors.Is(err, ErrProfileTagStructure) {
		return "invalid_structure"
	}
	if errors.Is(err, errCustomerProfileInvalidTags) {
		return "invalid_response"
	}
	return "model_failed"
}

func (s *CustomerProfileService) processProfileBatch(ctx context.Context, claim *model.ProfileBatchClaim) {
	if s == nil || claim == nil || claim.Batch == nil || len(claim.Tasks) == 0 || len(claim.Members) == 0 {
		return
	}
	tenantID, ok := tenant.FromContext(ctx)
	if !ok || tenant.IsSystemScope(ctx) || tenantID != claim.Batch.TenantID {
		return
	}
	hubs := make(map[uint]*model.MessageHub, len(claim.Members))
	for _, member := range claim.Members {
		hub, err := s.hubRepo.GetByID(ctx, member.HubID)
		if err != nil {
			if repository.IsRecordNotFound(err) {
				hubs[member.HubID] = nil
				continue
			}
			logger.Warnf("[customer-profile] 读取批内消息失败 hub=%d batch=%d: %v", member.HubID, claim.Batch.ID, err)
			s.scheduleProfileBatchRetry(ctx, claim, claim.Members, time.Now().Add(profileBatchRetryDelay(1)), err.Error())
			return
		}
		if hub == nil || hub.TenantID != tenantID {
			hubs[member.HubID] = nil
			continue
		}
		hubs[member.HubID] = hub
	}
	firstHub := s.profileBatchFirstHub(claim, hubs)
	if firstHub == nil {
		members := append([]model.ProfileBatchMember(nil), claim.Members...)
		now := time.Now()
		for index := range members {
			if members[index].State == model.ProfileBatchMemberPending || members[index].State == model.ProfileBatchMemberValidated {
				members[index].State = model.ProfileBatchMemberReview
				members[index].ResultCode = "source_not_preserved"
				members[index].EffectStatus = "review"
				members[index].ProcessedAt = &now
			}
		}
		if err := s.profileBatchRepository().CompleteLegacyBatch(ctx, claim.Batch, members, now); err != nil {
			logger.Warnf("[customer-profile] 结算缺失源消息批次失败 batch=%d: %v", claim.Batch.ID, err)
		}
		return
	}
	info, err := s.resolveProfileBatchContext(ctx, firstHub)
	if err != nil {
		logger.Warnf("[customer-profile] 解析画像批次策略失败 batch=%d: %v", claim.Batch.ID, err)
		nextAt := time.Now().Add(profileBatchRetryDelay(1))
		members := append([]model.ProfileBatchMember(nil), claim.Members...)
		for index := range members {
			if members[index].State == model.ProfileBatchMemberPending && members[index].NextAttemptAt == nil {
				attempt := members[index].Attempts + 1
				members[index].Attempts = attempt
				members[index].LastError = err.Error()
				members[index].NextAttemptAt = &nextAt
			}
		}
		s.scheduleProfileBatchRetry(ctx, claim, members, nextAt, err.Error())
		return
	}
	if s.profileBatchUsesEvidence(ctx, claim, hubs, info) {
		s.processEvidenceProfileBatch(ctx, claim, hubs, info)
		return
	}
	s.processLegacyProfileBatch(ctx, claim, hubs)
}

func (s *CustomerProfileService) profileBatchFirstHub(claim *model.ProfileBatchClaim, hubs map[uint]*model.MessageHub) *model.MessageHub {
	for _, member := range claim.Members {
		if hub := hubs[member.HubID]; hub != nil {
			return hub
		}
	}
	return nil
}

type profileBatchExecutionContext struct {
	accountID uint
	agentID   uint
	threshold int
	account   *model.ChannelAccount
	agent     *model.AIAgent
	rule      *model.CustomerProfileRule
	policy    *model.ProfileEvidencePolicy
	enabled   bool
}

func (s *CustomerProfileService) resolveProfileBatchContext(ctx context.Context, hub *model.MessageHub) (*profileBatchExecutionContext, error) {
	if s == nil || s.gate == nil || hub == nil {
		return nil, ErrChannelIdentityUnresolved
	}
	scope := messagePolicyScope(hub.GroupCode, hub.AccountID, hub.IsGroup, hub.Extra)
	decision, err := s.gate.Decide(ctx, scope, AccountMessageProfile)
	if err != nil {
		return nil, err
	}
	info := &profileBatchExecutionContext{account: decision.Account, enabled: decision.Enabled, agentID: decision.AgentID, threshold: decision.Threshold}
	if decision.Account != nil {
		info.accountID = decision.Account.ID
	}
	if decision.AgentID != 0 && s.agentRepo != nil {
		agent, err := s.agentRepo.GetByID(ctx, decision.AgentID)
		if err != nil {
			return nil, err
		}
		info.agent = agent
		if agent != nil && s.ruleRepo != nil {
			rule, err := s.ruleRepo.GetByScope(ctx, "agent", agent.ID)
			if err != nil {
				return nil, err
			}
			info.rule = rule
		}
	}
	if s.evidenceRepo != nil && info.account != nil && decision.AgentID != 0 {
		policy, err := s.evidenceRepo.CurrentPolicy(ctx, hub.GroupCode, info.account.ID, decision.AgentID)
		if err != nil {
			return nil, err
		}
		info.policy = policy
	}
	return info, nil
}

func (s *CustomerProfileService) profileBatchUsesEvidence(ctx context.Context, claim *model.ProfileBatchClaim, hubs map[uint]*model.MessageHub, info *profileBatchExecutionContext) bool {
	if s.evidenceRepo == nil || info == nil {
		return false
	}
	if info.policy != nil && (info.policy.Mode == "enforce" || info.policy.Mode == "paused") {
		return true
	}
	for _, member := range claim.Members {
		receipt, err := s.evidenceRepo.GetReceipt(ctx, member.HubID)
		if err == nil && receipt != nil && (receipt.Mode == "enforce" || receipt.Mode == "paused") {
			return true
		}
	}
	return false
}

func (s *CustomerProfileService) scheduleProfileBatchRetry(ctx context.Context, claim *model.ProfileBatchClaim, members []model.ProfileBatchMember, nextAttemptAt time.Time, reason string) {
	if claim == nil || claim.Batch == nil {
		return
	}
	finishCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), customerProfileSettleTimeout)
	defer cancel()
	if err := s.profileBatchRepository().SaveBatchRetry(finishCtx, claim.Batch, members, nextAttemptAt, time.Now()); err != nil {
		if errors.Is(err, repository.ErrProfileBatchClaimLost) {
			logger.Warnf("[customer-profile] 画像批次租约已失效 batch=%d: %s", claim.Batch.ID, reason)
			return
		}
		logger.Errorf("[customer-profile] 安排画像批次重试失败 batch=%d: %v", claim.Batch.ID, err)
	}
}

func (s *CustomerProfileService) processLegacyProfileBatch(ctx context.Context, claim *model.ProfileBatchClaim, hubs map[uint]*model.MessageHub) {
	members := append([]model.ProfileBatchMember(nil), claim.Members...)
	taskByHub := make(map[uint]*model.CustomerProfileTask, len(claim.Tasks))
	for index := range claim.Tasks {
		taskByHub[claim.Tasks[index].HubID] = &claim.Tasks[index]
	}
	now := time.Now()
	for index := range members {
		member := &members[index]
		if member.State == model.ProfileBatchMemberReview || member.State == model.ProfileBatchMemberCommitted {
			continue
		}
		hub := hubs[member.HubID]
		if hub == nil {
			member.State = model.ProfileBatchMemberCommitted
			member.ResultCode = "source_missing"
			member.EffectStatus = "none"
			member.ProcessedAt = &now
			continue
		}
		if !customerProfileMessageEligible(hub) {
			member.State = model.ProfileBatchMemberCommitted
			member.ResultCode = "ineligible"
			member.EffectStatus = "none"
			member.ProcessedAt = &now
			continue
		}
		task := taskByHub[member.HubID]
		journal, err := loadCustomerProfileInferenceJournal(member)
		if err != nil {
			profileBatchMarkReview(member, "invalid_checkpoint", now, nil)
			continue
		}
		memberCtx := context.WithValue(ctx, customerProfileInferenceJournalKey{}, journal)
		completed, retryAt, err := s.processProfileHub(memberCtx, hub, task, true)
		journal.checkpoint(member)
		if err != nil {
			if errors.Is(err, repository.ErrCustomerProfileTaskClaimLost) || errors.Is(err, repository.ErrProfileBatchClaimLost) {
				return
			}
			member.Attempts++
			member.LastError = err.Error()
			member.ProcessedAt = &now
			if member.Attempts >= profileBatchIsolationFailures {
				member.State = model.ProfileBatchMemberReview
				member.ResultCode = profileBatchFailureResultCode(err)
				member.EffectStatus = "review"
				member.NextAttemptAt = nil
				continue
			}
			nextAt := now.Add(profileBatchRetryDelay(member.Attempts))
			member.State = model.ProfileBatchMemberPending
			member.NextAttemptAt = &nextAt
			member.ResultCode = ""
			member.EffectStatus = ""
			continue
		}
		if !completed {
			if retryAt.IsZero() || retryAt.Before(now) {
				retryAt = now.Add(profileBatchRetryDelay(1))
			}
			member.Attempts++
			member.LastError = "画像会话暂不可处理"
			member.ProcessedAt = &now
			if member.Attempts >= profileBatchIsolationFailures {
				member.State = model.ProfileBatchMemberReview
				member.ResultCode = "model_failed"
				member.EffectStatus = "review"
				member.NextAttemptAt = nil
				continue
			}
			member.State = model.ProfileBatchMemberPending
			member.NextAttemptAt = &retryAt
			member.ResultCode = ""
			member.EffectStatus = ""
			continue
		}
		member.State = model.ProfileBatchMemberCommitted
		member.ResultCode = "completed"
		member.EffectStatus = "none"
		member.NextAttemptAt = nil
		member.Attempts = 0
		member.LastError = ""
		member.ProcessedAt = &now
	}
	pending := profileBatchPendingMembers(members)
	if len(pending) > 0 {
		nextAt := profileBatchNextAttempt(pending, now)
		s.scheduleProfileBatchRetry(ctx, claim, members, nextAt, "画像成员等待重试")
		return
	}
	if err := s.profileBatchRepository().CompleteLegacyBatch(ctx, claim.Batch, members, time.Now()); err != nil {
		if errors.Is(err, repository.ErrProfileBatchClaimLost) {
			logger.Warnf("[customer-profile] 画像批次租约已失效 batch=%d", claim.Batch.ID)
			return
		}
		logger.Errorf("[customer-profile] 完成画像批次失败 batch=%d: %v", claim.Batch.ID, err)
	}
}

func profileBatchPendingMembers(members []model.ProfileBatchMember) []model.ProfileBatchMember {
	pending := make([]model.ProfileBatchMember, 0, len(members))
	for _, member := range members {
		if member.State == model.ProfileBatchMemberPending {
			pending = append(pending, member)
		}
	}
	return pending
}

func profileBatchNextAttempt(pending []model.ProfileBatchMember, now time.Time) time.Time {
	var next time.Time
	for _, member := range pending {
		if member.NextAttemptAt == nil {
			candidate := now.Add(profileBatchRetryDelay(1))
			if next.IsZero() || candidate.Before(next) {
				next = candidate
			}
			continue
		}
		if next.IsZero() || member.NextAttemptAt.Before(next) {
			next = *member.NextAttemptAt
		}
	}
	if next.IsZero() {
		next = now.Add(profileBatchRetryDelay(1))
	}
	return next
}

func (s *CustomerProfileService) processEvidenceProfileBatch(ctx context.Context, claim *model.ProfileBatchClaim, hubs map[uint]*model.MessageHub, info *profileBatchExecutionContext) {
	members := append([]model.ProfileBatchMember(nil), claim.Members...)
	taskByHub := make(map[uint]*model.CustomerProfileTask, len(claim.Tasks))
	for index := range claim.Tasks {
		taskByHub[claim.Tasks[index].HubID] = &claim.Tasks[index]
	}
	membersByHub := make(map[uint]*model.ProfileBatchMember, len(members))
	for index := range members {
		membersByHub[members[index].HubID] = &members[index]
	}
	now := time.Now()
	progress, err := repository.NewProfileSubjectProgressRepositoryForBatch(s.profileBatchRepository()).Get(ctx, claim.Batch.SubjectKey)
	if err != nil {
		logger.Errorf("[customer-profile] 读取画像主体进度失败 batch=%d: %v", claim.Batch.ID, err)
		s.scheduleProfileBatchRetry(ctx, claim, claim.Members, now.Add(profileBatchRetryDelay(1)), "画像主体进度不可读")
		return
	}
	var latestHub *model.MessageHub
	for _, member := range members {
		hub := hubs[member.HubID]
		if hub == nil {
			continue
		}
		if latestHub == nil || hub.ID > latestHub.ID {
			latestHub = hub
		}
	}
	var batchMessages []model.MessageHub
	if latestHub != nil && s.evidenceRepo != nil {
		limit := customerProfileHistoryLimit + len(members)*2 + 16
		batchMessages, err = s.evidenceRepo.ListMessagesForBatchEvidence(ctx, latestHub, limit)
		if err != nil {
			logger.Warnf("[customer-profile] 读取画像批次证据历史失败 batch=%d: %v", claim.Batch.ID, err)
		}
	}
	for index := range members {
		member := &members[index]
		hub := hubs[member.HubID]
		if hub == nil {
			member.State = model.ProfileBatchMemberReview
			member.ResultCode = "source_not_preserved"
			member.EffectStatus = "review"
			member.NextAttemptAt = nil
			member.ProcessedAt = &now
			continue
		}
		if member.State == model.ProfileBatchMemberReview || member.State == model.ProfileBatchMemberCommitted {
			continue
		}
		if member.State == model.ProfileBatchMemberValidated {
			if s.profileBatchValidatedReusable(ctx, member, hub, batchMessages, info, claim.Batch) {
				continue
			}
			member.State = model.ProfileBatchMemberPending
			member.ResultJSON = ""
			member.InputDigest = ""
			member.ResultCode = ""
			member.EffectStatus = ""
			member.NextAttemptAt = nil
		}
		if member.NextAttemptAt != nil && member.NextAttemptAt.After(now) {
			continue
		}
		if progress != nil && hub.ID <= progress.LastSettledHubID {
			profileBatchMarkReview(member, "late_after_progress", now, nil)
			continue
		}
		afterID := uint(0)
		if progress != nil {
			afterID = progress.LastSettledHubID
		}
		if info.threshold > 1 && !s.profileThresholdReached(ctx, hub, info.threshold, afterID) {
			member.State = model.ProfileBatchMemberCommitted
			member.ResultCode = "threshold_pending"
			member.EffectStatus = "none"
			member.ResultJSON = ""
			member.ProcessedAt = &now
			member.NextAttemptAt = nil
			continue
		}
		task := taskByHub[member.HubID]
		if err := s.processEvidenceProfileMember(ctx, member, hub, batchMessages, info, task, now); err != nil {
			membersByHub[member.HubID] = member
			logger.Warnf("[customer-profile] 画像成员处理异常 hub=%d batch=%d: %v", hub.ID, claim.Batch.ID, err)
			nextAt := now.Add(profileBatchRetryDelay(1))
			member.State = model.ProfileBatchMemberPending
			member.LastError = err.Error()
			member.ProcessedAt = &now
			member.NextAttemptAt = &nextAt
			continue
		}
	}
	pending := profileBatchPendingMembers(members)
	if len(pending) > 0 {
		nextAt := profileBatchNextAttempt(pending, now)
		s.scheduleProfileBatchRetry(ctx, claim, members, nextAt, "画像成员等待重试")
		return
	}
	customers := make(map[uint]*model.Customer, len(members))
	tenantID, _ := tenant.FromContext(ctx)
	for _, member := range members {
		if member.State != model.ProfileBatchMemberValidated {
			continue
		}
		hub := hubs[member.HubID]
		if hub == nil {
			continue
		}
		customer := profileEvidenceCustomerCandidate(tenantID, hub)
		if customer != nil {
			customers[member.HubID] = customer
		}
	}
	if s.beforeProfileBatchCommit != nil {
		if hookErr := s.beforeProfileBatchCommit(ctx); hookErr != nil {
			logger.Warnf("[customer-profile] 画像批次提交前检查失败 batch=%d: %v", claim.Batch.ID, hookErr)
			s.scheduleProfileBatchRetry(ctx, claim, members, time.Now().Add(profileBatchRetryDelay(1)), "画像批次提交前检查失败")
			return
		}
	}
	commitNow := time.Now()
	err = s.profileBatchRepository().CommitProfileBatch(ctx, repository.ProfileBatchCommitInput{
		Batch: claim.Batch, AccountID: info.accountID, AgentID: info.agentID,
		EnforcePolicy: true, Members: members, Customers: customers,
	}, commitNow)
	if err != nil {
		if errors.Is(err, repository.ErrProfileBatchClaimLost) {
			logger.Warnf("[customer-profile] 画像批次租约已失效 batch=%d", claim.Batch.ID)
			return
		}
		logger.Errorf("[customer-profile] 提交画像批次失败 batch=%d: %v", claim.Batch.ID, err)
		s.scheduleProfileBatchRetry(ctx, claim, members, time.Now().Add(profileBatchRetryDelay(1)), "画像批次提交失败")
	}
}

func profileBatchMarkReview(member *model.ProfileBatchMember, resultCode string, now time.Time, result *model.ProfileBatchMemberResult) {
	member.State = model.ProfileBatchMemberReview
	member.ResultCode = resultCode
	member.EffectStatus = "review"
	member.NextAttemptAt = nil
	member.ProcessedAt = &now
	member.LastError = ""
	if result != nil {
		encoded, _ := json.Marshal(result)
		member.ResultJSON = string(encoded)
		member.InputDigest = result.InputDigest
	}
}

func (s *CustomerProfileService) profileBatchValidatedReusable(ctx context.Context, member *model.ProfileBatchMember, hub *model.MessageHub, batchMessages []model.MessageHub, info *profileBatchExecutionContext, batch *model.ProfileBatch) bool {
	if member == nil || hub == nil || info == nil || info.policy == nil || info.agent == nil || info.account == nil {
		return false
	}
	if member.ResultJSON == "" || member.InputDigest == "" {
		return false
	}
	var result model.ProfileBatchMemberResult
	if json.Unmarshal([]byte(member.ResultJSON), &result) != nil || result.InputDigest != member.InputDigest {
		return false
	}
	if !info.enabled || info.account.Status != 1 || info.agent.ID != info.policy.AgentID ||
		!strings.EqualFold(info.agent.AgentType, string(model.AgentTypeCustomerProfile)) || info.agent.Status != 1 ||
		(info.rule != nil && !info.rule.Enabled) {
		return false
	}
	if info.policy.Version != batch.PolicyVersion || (info.policy.Mode != "enforce" && info.policy.Mode != "paused") {
		return false
	}
	if result.Outcome != "no_evidence" && result.Outcome != "supported" {
		return false
	}
	transcript, selected, err := buildProfileEvidenceTranscript(batchMessages, hub)
	if err != nil {
		return false
	}
	systemPrompt := buildProfileEvidencePrompt(info.agent, info.rule)
	digest := profileBatchInputDigest(info.accountID, info.agentID, info.policy.Version, strings.TrimSpace(info.agent.LLMModel), systemPrompt, transcript, selected)
	if digest != result.InputDigest {
		return false
	}
	if result.Outcome == "no_evidence" {
		messages, err := s.evidenceRepo.ValidateMessageEvidence(ctx, hub, []uint{hub.ID})
		if err != nil || len(messages) != 1 {
			return false
		}
		original, exists := selected[hub.ID]
		if !exists || original.Content != messages[0].Content {
			return false
		}
		checksum := sha256.Sum256([]byte(messages[0].Content))
		return result.EvidenceHashes[strconv.FormatUint(uint64(hub.ID), 10)] == hex.EncodeToString(checksum[:])
	}
	ids := make(map[uint]struct{})
	for _, item := range result.Items {
		if len(item.EvidenceHubIDs) == 0 {
			return false
		}
		for _, id := range item.EvidenceHubIDs {
			ids[id] = struct{}{}
		}
	}
	if _, exists := ids[hub.ID]; !exists {
		return false
	}
	ordered := make([]uint, 0, len(ids))
	for id := range ids {
		ordered = append(ordered, id)
	}
	messages, err := s.evidenceRepo.ValidateMessageEvidence(ctx, hub, ordered)
	if err != nil || len(messages) != len(ids) {
		return false
	}
	for _, message := range messages {
		original, exists := selected[message.ID]
		if !exists || original.Content != message.Content {
			return false
		}
		checksum := sha256.Sum256([]byte(message.Content))
		if result.EvidenceHashes[strconv.FormatUint(uint64(message.ID), 10)] != hex.EncodeToString(checksum[:]) {
			return false
		}
	}
	return true
}

func (s *CustomerProfileService) profileThresholdReached(ctx context.Context, hub *model.MessageHub, threshold int, afterID uint) bool {
	if s == nil || s.hubRepo == nil || hub == nil || threshold <= 1 {
		return true
	}
	historyConversationID := hub.ConversationID
	if hub.IsGroup {
		historyConversationID = strings.TrimSpace(hub.GroupID)
		if historyConversationID == "" {
			historyConversationID = hub.ConversationID
		}
	}
	window := profileHistoryWindow(hub, historyConversationID)
	scope := repository.MessageHubHistoryScope{GroupCode: hub.GroupCode, AccountIDs: []string{hub.AccountID}, IsGroup: hub.IsGroup}
	count, err := s.hubRepo.CountInboundSinceSender(ctx, scope, window, afterID, hub.SenderID)
	if err != nil {
		logger.Warnf("[customer-profile] 阈值计数失败 hub=%d: %v", hub.ID, err)
		return true
	}
	return int(count) >= threshold
}

func (s *CustomerProfileService) processEvidenceProfileMember(ctx context.Context, member *model.ProfileBatchMember, hub *model.MessageHub, batchMessages []model.MessageHub, info *profileBatchExecutionContext, task *model.CustomerProfileTask, now time.Time) error {
	if s.evidenceRepo == nil || s.evidenceJudge == nil {
		return errors.New("画像证据判定器未装配")
	}
	receipt, err := s.evidenceRepo.GetReceipt(ctx, hub.ID)
	if err != nil {
		return err
	}
	if receipt != nil && receipt.FirstCompletedAt != nil {
		member.State = model.ProfileBatchMemberReview
		member.ResultCode = receipt.ResultCode
		member.EffectStatus = "none"
		member.NextAttemptAt = nil
		member.ProcessedAt = &now
		return nil
	}
	if receipt != nil && receipt.Mode == "paused" {
		profileBatchMarkReview(member, "paused", now, nil)
		member.EffectStatus = "blocked"
		return nil
	}
	if info.account == nil || !info.enabled || info.account.Status != 1 {
		resultCode := "account_unavailable"
		if info.account != nil {
			resultCode = "account_disabled"
		}
		if receipt != nil && receipt.Mode != "enforce" && receipt.Mode != "paused" {
			resultCode = "account_unavailable"
		}
		profileBatchMarkReview(member, resultCode, now, nil)
		return nil
	}
	if info.policy == nil {
		profileBatchMarkReview(member, "policy_unavailable", now, nil)
		return nil
	}
	if info.policy.Mode == "paused" {
		profileBatchMarkReview(member, "paused", now, nil)
		member.EffectStatus = "blocked"
		return nil
	}
	if info.agent == nil || info.agent.ID != info.policy.AgentID || !strings.EqualFold(info.agent.AgentType, string(model.AgentTypeCustomerProfile)) || info.agent.Status != 1 {
		profileBatchMarkReview(member, "agent_binding_changed", now, nil)
		return nil
	}
	if info.rule != nil && !info.rule.Enabled {
		profileBatchMarkReview(member, "profile_rule_disabled", now, nil)
		return nil
	}
	if receipt == nil {
		profileBatchMarkReview(member, "historical_or_missing_receipt", now, nil)
		return nil
	}
	if receipt.AccountID != info.accountID || receipt.AgentID != info.agent.ID || receipt.PolicyVersion != info.policy.Version ||
		receipt.Eligibility != "eligible" || receipt.Partition != "fresh" || hub.ID <= info.policy.MaxHubID || !profileMessageAfterCutover(hub, info.policy) {
		profileBatchMarkReview(member, "historical_or_missing_receipt", now, nil)
		return nil
	}
	transcript, selected, err := buildProfileEvidenceTranscript(batchMessages, hub)
	if err != nil {
		profileBatchMarkReview(member, "source_not_preserved", now, nil)
		return nil
	}
	systemPrompt := buildProfileEvidencePrompt(info.agent, info.rule)
	digest := profileBatchInputDigest(info.accountID, info.agentID, info.policy.Version, strings.TrimSpace(info.agent.LLMModel), systemPrompt, transcript, selected)
	request := customerProfileJudgeRequest{
		AgentID: info.agent.ID, Model: strings.TrimSpace(info.agent.LLMModel),
		SystemPrompt: systemPrompt, Transcript: transcript,
		RequestID: profileBatchRequestID(hub.TenantID, hub.ID),
	}
	judgeCtx, cancelJudge := context.WithTimeout(ctx, customerProfileInferenceTimeout)
	output, err := s.judgeProfileEvidence(judgeCtx, info.policy, info.agent, hub, task, request)
	cancelJudge()
	modelResult := model.ProfileBatchMemberResult{InputDigest: digest, RequestedModel: request.Model}
	if output != nil {
		if output.RequestedModel != "" {
			modelResult.RequestedModel = output.RequestedModel
		}
		modelResult.Model = output.Model
		modelResult.ModelFallbackReason = output.ModelFallbackReason
	}
	if err != nil {
		member.Attempts++
		member.LastError = err.Error()
		member.ProcessedAt = &now
		member.InputDigest = digest
		member.NextAttemptAt = nil
		if member.Attempts >= profileBatchIsolationFailures {
			resultCode := profileBatchFailureResultCode(err)
			modelResult.Outcome = "review"
			modelResult.ResultCode = resultCode
			modelResult.EffectStatus = "review"
			profileBatchMarkReview(member, resultCode, now, &modelResult)
			member.Attempts = profileBatchIsolationFailures
			member.LastError = err.Error()
			return nil
		}
		nextAt := now.Add(profileBatchRetryDelay(member.Attempts))
		member.State = model.ProfileBatchMemberPending
		member.ResultCode = ""
		member.EffectStatus = ""
		member.NextAttemptAt = &nextAt
		return nil
	}
	if output == nil || output.HubID != hub.ID || !validProfileEvidenceOutcome(output) {
		modelResult.Outcome = "review"
		modelResult.ResultCode = "invalid_structure"
		modelResult.EffectStatus = "review"
		profileBatchMarkReview(member, "invalid_structure", now, &modelResult)
		return nil
	}
	if output.Outcome == "no_evidence" {
		messages, validationErr := s.evidenceRepo.ValidateMessageEvidence(ctx, hub, []uint{hub.ID})
		original, exists := selected[hub.ID]
		if validationErr != nil || len(messages) != 1 || !exists || messages[0].Content != original.Content {
			modelResult.Outcome = "review"
			modelResult.ResultCode = "source_not_preserved"
			modelResult.EffectStatus = "review"
			profileBatchMarkReview(member, "source_not_preserved", now, &modelResult)
			return nil
		}
		checksum := sha256.Sum256([]byte(messages[0].Content))
		result := modelResult
		result.Outcome = "no_evidence"
		result.ResultCode = "no_evidence"
		result.EffectStatus = "none"
		result.Items = []model.ProfileBatchTagItem{}
		result.EvidenceHashes = map[string]string{strconv.FormatUint(uint64(hub.ID), 10): hex.EncodeToString(checksum[:])}
		encoded, _ := json.Marshal(result)
		member.State = model.ProfileBatchMemberValidated
		member.ResultCode = "no_evidence"
		member.EffectStatus = "none"
		member.ResultJSON = string(encoded)
		member.InputDigest = digest
		member.Attempts = 0
		member.LastError = ""
		member.NextAttemptAt = nil
		member.ProcessedAt = &now
		return nil
	}
	validated, validationErr := validateProfileEvidenceItems(output.Tags, hub, selected)
	if validationErr != nil {
		modelResult.Outcome = "review"
		modelResult.ResultCode = "invalid_evidence"
		modelResult.EffectStatus = "review"
		profileBatchMarkReview(member, "invalid_evidence", now, &modelResult)
		return nil
	}
	evidenceHashes := make(map[string]string)
	items := make([]model.ProfileBatchTagItem, 0, len(validated))
	for _, item := range validated {
		messages, messageErr := s.evidenceRepo.ValidateMessageEvidence(ctx, hub, item.EvidenceHubIDs)
		if messageErr != nil {
			modelResult.Outcome = "review"
			modelResult.ResultCode = "invalid_evidence"
			modelResult.EffectStatus = "review"
			profileBatchMarkReview(member, "invalid_evidence", now, &modelResult)
			return nil
		}
		for _, message := range messages {
			original, exists := selected[message.ID]
			if !exists || original.Content != message.Content {
				modelResult.Outcome = "review"
				modelResult.ResultCode = "invalid_evidence"
				modelResult.EffectStatus = "review"
				profileBatchMarkReview(member, "invalid_evidence", now, &modelResult)
				return nil
			}
			checksum := sha256.Sum256([]byte(message.Content))
			evidenceHashes[strconv.FormatUint(uint64(message.ID), 10)] = hex.EncodeToString(checksum[:])
		}
		items = append(items, model.ProfileBatchTagItem{
			Name: item.Name, Category: item.Category, Confidence: item.Confidence, EvidenceHubIDs: item.EvidenceHubIDs,
		})
	}
	if _, exists := evidenceHashes[strconv.FormatUint(uint64(hub.ID), 10)]; !exists {
		modelResult.Outcome = "review"
		modelResult.ResultCode = "invalid_evidence"
		modelResult.EffectStatus = "review"
		profileBatchMarkReview(member, "invalid_evidence", now, &modelResult)
		return nil
	}
	vocabularyVersion, err := s.evidenceRepo.VocabularyVersionAt(ctx, info.accountID, hub.GroupCode, hub.CreatedAt)
	if err != nil {
		return err
	}
	result := modelResult
	result.Outcome = "supported"
	result.ResultCode = "supported"
	result.EffectStatus = "none"
	result.Items = items
	result.EvidenceHashes = evidenceHashes
	result.VocabularyVersion = vocabularyVersion
	encoded, _ := json.Marshal(result)
	member.State = model.ProfileBatchMemberValidated
	member.ResultCode = "supported"
	member.EffectStatus = "none"
	member.ResultJSON = string(encoded)
	member.InputDigest = digest
	member.Attempts = 0
	member.LastError = ""
	member.NextAttemptAt = nil
	member.ProcessedAt = &now
	return nil
}
