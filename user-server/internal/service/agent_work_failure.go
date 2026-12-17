package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"regexp"
	"strconv"
	"strings"
	"time"

	"hivemtk-user/internal/aiagent/llm"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/utils/logger"
	"hivemtk-user/internal/repository"
)

const (
	agentWorkBlockBudget          = 14 * time.Minute
	agentWorkScanInterval         = 10 * time.Second
	agentWorkParseRetryFirst      = 30 * time.Second
	agentWorkParseRetrySecond     = 120 * time.Second
	agentWorkParseReviewThreshold = 3
	agentWorkLockRetryDelay       = 2 * time.Second
	agentWorkToolRetryFirst       = 30 * time.Second
	agentWorkToolRetrySecond      = 120 * time.Second
	agentWorkToolRetryThird       = 300 * time.Second
	leadAnalysisStructureVersion  = "lead-analysis-v1"
	profileTaskStructureVersion   = "profile-task-v1"
)

var (
	leadAnalysisInferenceTimeout    = 2 * time.Minute
	customerProfileInferenceTimeout = 2 * time.Minute
	agentWorkHTTPRateLimitStatus    = regexp.MustCompile(`(^|[^a-z0-9_])(status([ _]code)?[[:space:]]*[:=][[:space:]]*|http(/[0-9.]+)?[[:space:]]*:?[[:space:]]*)429($|[^a-z0-9_])`)
)

type AgentWorkFailureService interface {
	now() time.Time
	planFailure(ctx context.Context, event repository.AgentWorkFailureEvent, retryHint time.Duration) (agentWorkFailurePlan, error)
	recordFailure(ctx context.Context, event repository.AgentWorkFailureEvent, plan agentWorkFailurePlan) (*model.AgentWorkFailure, error)
	resolveFailure(ctx context.Context, workType, workID, memberID, stage string) error
	resolveWork(ctx context.Context, workType, workID string) error
	directReviewClass(err error, defaultClass, defaultReason string) (string, string)
}

type agentWorkFailureService struct {
	failures repository.AgentWorkFailureRepository
	reviews  repository.AgentQualityReviewRepository
	clock    func() time.Time
}

var _ AgentWorkFailureService = (*agentWorkFailureService)(nil)

func newAgentWorkFailureService() *agentWorkFailureService {
	return &agentWorkFailureService{
		failures: repository.NewAgentWorkFailureRepository(),
		reviews:  repository.NewAgentQualityReviewRepository(),
		clock:    time.Now,
	}
}

func newAgentWorkFailureServiceWithRepositories(failures repository.AgentWorkFailureRepository, reviews repository.AgentQualityReviewRepository, clock func() time.Time) *agentWorkFailureService {
	if clock == nil {
		clock = time.Now
	}
	return &agentWorkFailureService{failures: failures, reviews: reviews, clock: clock}
}

func (w *agentWorkFailureService) now() time.Time {
	if w != nil && w.clock != nil {
		return w.clock()
	}
	return time.Now()
}

type agentWorkFailurePlan struct {
	FirstFailureAt time.Time
	BlockDeadline  time.Time
	NextAttemptAt  time.Time
	ParseFailures  int
	ToolFailures   int
	Isolate        bool
	SkipRecord     bool
	ReasonCode     string
	FailureClass   string
	RetryAfterHint time.Duration
	BoundedJitter  time.Duration
}

func agentWorkBoundedJitter(key string, base time.Duration) time.Duration {
	if base <= 0 {
		return 0
	}
	sum := sha256.Sum256([]byte(key))
	value := int(sum[0])<<8 | int(sum[1])
	fraction := value % 101
	return time.Duration(int64(base) * int64(fraction) / 1000)
}

func agentWorkToolBackoff(attempt int) time.Duration {
	switch {
	case attempt <= 1:
		return agentWorkToolRetryFirst
	case attempt == 2:
		return agentWorkToolRetrySecond
	default:
		return agentWorkToolRetryThird
	}
}

func extractAgentWorkRetryAfter(err error) time.Duration {
	var limited *llm.RateLimitError
	if errors.As(err, &limited) && limited.RetryAfter > 0 {
		return limited.RetryAfter
	}
	var hinted interface{ RetryAfterDuration() time.Duration }
	if errors.As(err, &hinted) {
		if duration := hinted.RetryAfterDuration(); duration > 0 {
			return duration
		}
	}
	return 0
}

func agentWorkStructuredToolFailureClass(err error) string {
	if err == nil {
		return ""
	}
	var limited *llm.RateLimitError
	if errors.As(err, &limited) {
		return model.AgentFailureClassRateLimited
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return model.AgentFailureClassTimeout
	}
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return model.AgentFailureClassTimeout
	}
	return ""
}

func isAgentWorkTimeout(err error) bool {
	if err == nil {
		return false
	}
	if class := agentWorkStructuredToolFailureClass(err); class != "" {
		return class == model.AgentFailureClassTimeout
	}
	lower := strings.ToLower(err.Error())
	return strings.Contains(lower, "timeout") || strings.Contains(lower, "timed out") || strings.Contains(lower, "deadline exceeded")
}

func isAgentWorkRateLimited(err error) bool {
	if err == nil {
		return false
	}
	if class := agentWorkStructuredToolFailureClass(err); class != "" {
		return class == model.AgentFailureClassRateLimited
	}
	lower := strings.ToLower(err.Error())
	return strings.Contains(lower, "rate limit") || strings.Contains(lower, "rate_limit") ||
		strings.Contains(lower, "too many requests") || agentWorkHTTPRateLimitStatus.MatchString(lower)
}

func isAgentWorkToolUnavailable(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, llm.ErrModelNoRoute) || errors.Is(err, llm.ErrModelUnavailable) || errors.Is(err, errLeadAnalysisUpstreamRetryable) {
		return true
	}
	failure := llm.ModelDispatchFailure(err)
	if failure == "no_route" || failure == "call_failed" {
		return true
	}
	lower := strings.ToLower(err.Error())
	for _, marker := range []string{"unavailable", "未初始化", "dispatcher", "connection refused", "no such host",
		"server error", "status=500", "status=502", "status=503", "status=504", "upstream"} {
		if strings.Contains(lower, marker) {
			return true
		}
	}
	return false
}

func classifyAgentToolFailure(err error) string {
	switch {
	case isAgentWorkRateLimited(err):
		return model.AgentFailureClassRateLimited
	case isAgentWorkTimeout(err):
		return model.AgentFailureClassTimeout
	case isAgentWorkToolUnavailable(err):
		return model.AgentFailureClassToolUnavailable
	default:
		return model.AgentFailureClassToolUnavailable
	}
}

func isAgentWorkLockContention(err error) bool {
	if err == nil {
		return false
	}
	lower := strings.ToLower(err.Error())
	for _, marker := range []string{"lock timeout", "could not obtain lock", "deadlock detected", "lock contention", "locknotavailable"} {
		if strings.Contains(lower, marker) {
			return true
		}
	}
	return false
}

func isLeadAnalysisParseFailure(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, llm.ErrLLMOutputInvalid) || errors.Is(err, llm.ErrLLMOutputTruncated) || errors.Is(err, llm.ErrLLMOutputFiltered) {
		return true
	}
	if llm.ModelDispatchFailure(err) == "invalid_response" {
		return true
	}
	lower := strings.ToLower(err.Error())
	for _, marker := range []string{
		"judgement is incomplete or invalid",
		"judgement is incomplete or degraded",
		"missing intent_score",
		"intent_score",
		"json parse",
		"no json content",
	} {
		if strings.Contains(lower, marker) {
			return true
		}
	}
	return false
}

func leadAnalysisDirectReviewClass(err error) (string, string, bool) {
	if err == nil {
		return "", "", false
	}
	if errors.Is(err, repository.ErrLeadAnalysisIdentity) {
		return model.AgentFailureClassIdentityConflict, "identity_conflict", true
	}
	lower := strings.ToLower(err.Error())
	switch {
	case strings.Contains(lower, "policy") && (strings.Contains(lower, "changed") || strings.Contains(lower, "no longer matches")):
		return model.AgentFailureClassPolicyConflict, "policy_conflict", true
	case strings.Contains(lower, "identity") || strings.Contains(lower, "scope conflicts") || strings.Contains(lower, "ownership") ||
		strings.Contains(lower, "canonical session") || strings.Contains(lower, "source evidence is invalid") ||
		strings.Contains(lower, "coverage differs") || strings.Contains(lower, "frozen lead analysis context is incomplete"):
		return model.AgentFailureClassIdentityConflict, "identity_conflict", true
	case strings.Contains(lower, "unauthorized") || strings.Contains(lower, "evidence references") || strings.Contains(lower, "evidence incomplete"):
		return model.AgentFailureClassEvidenceConflict, "evidence_conflict", true
	default:
		return "", "", false
	}
}

func isProfileParseFailure(err error) bool {
	return errors.Is(err, ErrProfileTagStructure) || errors.Is(err, errCustomerProfileInvalidTags)
}

func canonicalAgentWorkJSON(raw string) string {
	var decoded any
	if err := json.Unmarshal([]byte(raw), &decoded); err != nil {
		return raw
	}
	encoded, err := json.Marshal(decoded)
	if err != nil {
		return raw
	}
	return string(encoded)
}

func leadAnalysisCycleDigest(cycle *model.LeadAnalysisCycle) string {
	if cycle == nil {
		return ""
	}
	sum := sha256.Sum256([]byte(canonicalAgentWorkJSON(cycle.SnapshotJSON) + "\x00" + canonicalAgentWorkJSON(cycle.PolicyJSON)))
	return hex.EncodeToString(sum[:])
}

func profileTaskInputDigest(hub *model.MessageHub) string {
	if hub == nil {
		return ""
	}
	payload := strings.Join([]string{
		strconv.FormatUint(uint64(hub.TenantID), 10),
		hub.Platform,
		hub.AccountID,
		hub.SenderID,
		strconv.FormatUint(uint64(hub.ID), 10),
		hub.Content,
	}, "\x00")
	sum := sha256.Sum256([]byte(payload))
	return hex.EncodeToString(sum[:])
}

func (w *agentWorkFailureService) planFailure(ctx context.Context, event repository.AgentWorkFailureEvent, retryHint time.Duration) (agentWorkFailurePlan, error) {
	if w == nil || w.failures == nil {
		return agentWorkFailurePlan{}, errors.New("agent work failure repository unavailable")
	}
	if event.Stage == "" {
		event.Stage = model.AgentWorkStageAnalyse
	}
	if event.BlockBudget <= 0 {
		event.BlockBudget = agentWorkBlockBudget
	}
	existing, err := w.failures.Get(ctx, event.WorkType, event.WorkID, event.MemberID, event.Stage)
	if err != nil {
		return agentWorkFailurePlan{}, err
	}
	plan := agentWorkFailurePlan{FailureClass: event.FailureClass, ReasonCode: event.ReasonCode}
	if existing != nil && existing.Status != model.AgentWorkFailureStatusActive {
		plan.SkipRecord = true
		plan.Isolate = true
		if existing.FirstFailureAt != nil {
			plan.FirstFailureAt = *existing.FirstFailureAt
		}
		if existing.BlockDeadline != nil {
			plan.BlockDeadline = *existing.BlockDeadline
		}
		return plan, nil
	}
	firstFailureAt := event.Now
	parseFailures := 0
	toolFailures := 0
	failureCount := 0
	if existing != nil {
		if existing.FirstFailureAt != nil {
			firstFailureAt = *existing.FirstFailureAt
		}
		if strings.TrimSpace(existing.InputDigest) == event.InputDigest && existing.StructureVersion == event.StructureVersion {
			parseFailures = existing.ParseFailures
			toolFailures = existing.ToolFailures
		}
		failureCount = existing.FailureCount
	}
	blockDeadline := firstFailureAt.Add(event.BlockBudget)
	plan.FirstFailureAt = firstFailureAt
	plan.BlockDeadline = blockDeadline
	switch event.FailureClass {
	case model.AgentFailureClassParse:
		parseFailures++
		plan.ParseFailures = parseFailures
		plan.ToolFailures = toolFailures
		if parseFailures >= agentWorkParseReviewThreshold {
			plan.Isolate = true
			plan.ReasonCode = "parse_failures_exhausted"
			return plan, nil
		}
		delay := agentWorkParseRetryFirst
		if parseFailures >= 2 {
			delay = agentWorkParseRetrySecond
		}
		next := event.Now.Add(delay)
		if !next.Before(blockDeadline) {
			plan.Isolate = true
			plan.ReasonCode = "block_budget_exceeded"
			return plan, nil
		}
		plan.NextAttemptAt = next
		return plan, nil
	case model.AgentFailureClassIdentityConflict, model.AgentFailureClassEvidenceConflict, model.AgentFailureClassPolicyConflict:
		plan.Isolate = true
		if plan.ReasonCode == "" {
			plan.ReasonCode = event.FailureClass
		}
		return plan, nil
	case model.AgentFailureClassEffectFailed:
		toolFailures++
		if failureCount >= 0 && existing == nil {
			toolFailures = 1
		}
		plan.ToolFailures = toolFailures
		plan.ParseFailures = parseFailures
		base := agentWorkToolBackoff(toolFailures)
		jitter := agentWorkBoundedJitter(event.WorkID+"\x00"+event.MemberID+"\x00"+event.Stage+"\x00"+event.SettlementID+"\x00"+strconv.Itoa(toolFailures), base)
		delay := base + jitter
		if retryHint > delay {
			delay = retryHint
		}
		plan.RetryAfterHint = retryHint
		plan.BoundedJitter = jitter
		next := event.Now.Add(delay)
		if !next.Before(blockDeadline) {
			plan.Isolate = true
			plan.ReasonCode = "block_budget_exceeded"
			return plan, nil
		}
		plan.NextAttemptAt = next
		return plan, nil
	case model.AgentFailureClassToolUnavailable, model.AgentFailureClassRateLimited, model.AgentFailureClassTimeout:
		toolFailures++
		plan.ToolFailures = toolFailures
		plan.ParseFailures = parseFailures
		base := agentWorkToolBackoff(toolFailures)
		jitter := agentWorkBoundedJitter(event.WorkID+"\x00"+event.MemberID+"\x00"+event.Stage+"\x00"+event.SettlementID+"\x00"+strconv.Itoa(toolFailures), base)
		delay := base + jitter
		if retryHint > delay {
			delay = retryHint
		}
		plan.RetryAfterHint = retryHint
		plan.BoundedJitter = jitter
		next := event.Now.Add(delay)
		if !next.Before(blockDeadline) {
			plan.Isolate = true
			plan.ReasonCode = "block_budget_exceeded"
			return plan, nil
		}
		plan.NextAttemptAt = next
		return plan, nil
	default:
		if isAgentWorkLockContention(errors.New(event.Reason)) || event.FailureClass == model.AgentFailureClassLockContention {
			plan.Isolate = false
			plan.ReasonCode = model.AgentFailureClassLockContention
			plan.NextAttemptAt = event.Now.Add(agentWorkLockRetryDelay)
			return plan, nil
		}
		plan.Isolate = true
		if plan.ReasonCode == "" {
			plan.ReasonCode = "isolated"
		}
		return plan, nil
	}
}

func (w *agentWorkFailureService) recordFailure(ctx context.Context, event repository.AgentWorkFailureEvent, plan agentWorkFailurePlan) (*model.AgentWorkFailure, error) {
	if w == nil || w.failures == nil || plan.SkipRecord {
		return nil, nil
	}
	if event.Stage == "" {
		event.Stage = model.AgentWorkStageAnalyse
	}
	if event.BlockBudget <= 0 {
		event.BlockBudget = agentWorkBlockBudget
	}
	row, err := w.failures.Record(ctx, event)
	if err != nil {
		return nil, err
	}
	if row == nil || row.Status != model.AgentWorkFailureStatusActive {
		return row, nil
	}
	if !plan.NextAttemptAt.IsZero() {
		next := plan.NextAttemptAt
		if err := w.failures.UpdateSchedule(ctx, event.TenantID, row.ID, &next, event.Now); err != nil {
			return row, err
		}
		row.NextAttemptAt = &next
	}
	return row, nil
}

func (w *agentWorkFailureService) resolveFailure(ctx context.Context, workType, workID, memberID, stage string) error {
	if w == nil || w.failures == nil {
		return nil
	}
	if stage == "" {
		stage = model.AgentWorkStageAnalyse
	}
	return w.failures.Resolve(ctx, workType, workID, memberID, stage, w.now())
}

func (w *agentWorkFailureService) resolveWork(ctx context.Context, workType, workID string) error {
	if w == nil || w.failures == nil {
		return nil
	}
	return w.failures.ResolveWork(ctx, workType, workID, w.now())
}

func (w *agentWorkFailureService) directReviewClass(err error, defaultClass, defaultReason string) (string, string) {
	if errors.Is(err, ErrProfileTagStructure) {
		return model.AgentFailureClassParse, defaultReason
	}
	if errors.Is(err, repository.ErrProfileEvidenceChanged) {
		return model.AgentFailureClassEvidenceConflict, "invalid_evidence"
	}
	if isAgentWorkTimeout(err) {
		return model.AgentFailureClassTimeout, "timeout"
	}
	if isAgentWorkRateLimited(err) {
		return model.AgentFailureClassRateLimited, "rate_limited"
	}
	if isLeadAnalysisParseFailure(err) || isProfileParseFailure(err) {
		return model.AgentFailureClassParse, defaultReason
	}
	if class, reason, ok := leadAnalysisDirectReviewClass(err); ok {
		return class, reason
	}
	if defaultClass != "" {
		return defaultClass, defaultReason
	}
	return classifyAgentToolFailure(err), defaultReason
}

type agentWorkFailureScanResult struct {
	Scanned        int
	Isolated       int
	Overdue        int
	DatabaseErrors int
}

func (s *Service) scanLeadWorkFailures(ctx context.Context, now time.Time, limit int) (agentWorkFailureScanResult, error) {
	var result agentWorkFailureScanResult
	if s == nil || s.workFailures == nil || s.cycleRepo == nil {
		return result, errors.New("lead work failure scanner unavailable")
	}
	if now.IsZero() {
		now = s.workFailures.now()
	}
	system := tenant.WithSystemScope(ctx)
	rows, err := s.workFailures.failures.ListDueForIsolation(system, model.AgentWorkTypeLeadAnalysisCycle, now, agentWorkScanInterval, limit)
	if err != nil {
		result.DatabaseErrors++
		return result, err
	}
	result.Scanned = len(rows)
	var joined error
	for _, row := range rows {
		if row.BlockDeadline == nil {
			continue
		}
		if now.Before(*row.BlockDeadline) {
			continue
		}
		if now.After(*row.BlockDeadline) {
			result.Overdue++
		}
		_, isolateErr := s.cycleRepo.IsolateCycleByID(system, row.TenantID, row.WorkID, "", row.MemberID,
			"block_budget_exceeded", row.Stage, row.CheckpointJSON, nil, now)
		if isolateErr != nil {
			result.DatabaseErrors++
			joined = errors.Join(joined, isolateErr)
			continue
		}
		result.Isolated++
	}
	return result, joined
}

func (s *Service) scanLeadWorkFailuresLoop(ctx context.Context) {
	defer s.wg.Done()
	if s == nil || s.workFailures == nil || s.cycleRepo == nil {
		return
	}
	ticker := time.NewTicker(agentWorkScanInterval)
	defer ticker.Stop()
	for {
		if ctx.Err() != nil {
			return
		}
		if _, err := s.scanLeadWorkFailures(ctx, s.workFailures.now(), 100); err != nil && ctx.Err() == nil {
			logger.Warnf("[lead-mining] 失败隔离扫描失败: %v", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (s *CustomerProfileService) scanProfileWorkFailures(ctx context.Context, now time.Time, limit int) (agentWorkFailureScanResult, error) {
	var result agentWorkFailureScanResult
	if s == nil || s.workFailures == nil || s.taskRepo == nil {
		return result, errors.New("profile work failure scanner unavailable")
	}
	if now.IsZero() {
		now = s.workFailures.now()
	}
	system := tenant.WithSystemScope(ctx)
	rows, err := s.workFailures.failures.ListDueForIsolation(system, model.AgentWorkTypeProfileTask, now, agentWorkScanInterval, limit)
	if err != nil {
		result.DatabaseErrors++
		return result, err
	}
	result.Scanned = len(rows)
	var joined error
	for _, row := range rows {
		if row.BlockDeadline == nil {
			continue
		}
		if now.Before(*row.BlockDeadline) {
			continue
		}
		if now.After(*row.BlockDeadline) {
			result.Overdue++
		}
		hubID, parseErr := strconv.ParseUint(row.WorkID, 10, 64)
		if parseErr != nil || hubID == 0 {
			result.DatabaseErrors++
			joined = errors.Join(joined, fmt.Errorf("invalid profile work id %q", row.WorkID))
			continue
		}
		_, isolateErr := s.taskRepo.IsolateTask(system, row.TenantID, uint(hubID), "", row.MemberID,
			"block_budget_exceeded", row.Stage, row.CheckpointJSON, nil, "", now)
		if isolateErr != nil {
			result.DatabaseErrors++
			joined = errors.Join(joined, isolateErr)
			continue
		}
		result.Isolated++
	}
	return result, joined
}

func (s *CustomerProfileService) scanProfileWorkFailuresLoop(ctx context.Context) {
	defer s.wg.Done()
	if s == nil || s.workFailures == nil || s.taskRepo == nil {
		return
	}
	ticker := time.NewTicker(agentWorkScanInterval)
	defer ticker.Stop()
	for {
		if ctx.Err() != nil {
			return
		}
		if _, err := s.scanProfileWorkFailures(ctx, s.workFailures.now(), 100); err != nil && ctx.Err() == nil {
			logger.Warnf("[customer-profile] 失败隔离扫描失败: %v", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
