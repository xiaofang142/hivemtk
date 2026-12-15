package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"sort"
	"strconv"
	"strings"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/repository"
)

var (
	ErrAgentQualityReviewNotFound        = repository.ErrAgentQualityReviewNotFound
	ErrAgentQualityReviewInvalid         = repository.ErrAgentQualityReviewInvalid
	ErrAgentQualityReviewConflict        = repository.ErrAgentQualityReviewVersionConflict
	ErrAgentQualityReviewRequestConflict = repository.ErrAgentQualityReviewRequestConflict
	ErrAgentQualityReviewForbidden       = errors.New("无权访问该账号的复核记录")
	ErrAgentQualityReviewEvidence        = errors.New("复核证据引用不属于该样本或不可见")
	ErrAgentQualityReviewSelf            = errors.New("不能复核本人产出或已由本人独立复判的样本")
)

type AgentQualityReviewService struct {
	repository *repository.AgentQualitySampleRepository
	resolve    func(context.Context, uint) (CustomerDataScope, error)
}

func NewAgentQualityReviewService(repository *repository.AgentQualitySampleRepository, resolve func(context.Context, uint) (CustomerDataScope, error)) *AgentQualityReviewService {
	return &AgentQualityReviewService{repository: repository, resolve: resolve}
}

type agentReviewResolution struct {
	Status    string
	Effective *model.AgentReviewVerdict
}

type AgentQualityReviewQuery struct {
	AccountID uint   `json:"account_id"`
	Module    string `json:"module"`
	Layer     string `json:"layer"`
	Kind      string `json:"kind"`
	Status    string `json:"status"`
	Reason    string `json:"reason"`
	Cursor    uint   `json:"cursor"`
	Limit     int    `json:"limit"`
}

type AgentQualityReviewItem struct {
	model.AgentQualitySample
	Kind             string                     `json:"kind"`
	Status           string                     `json:"status"`
	EffectiveVerdict *model.AgentReviewVerdict  `json:"effective_verdict,omitempty"`
	Verdicts         []model.AgentReviewVerdict `json:"verdicts"`
	WorkType         string                     `json:"work_type,omitempty"`
	WorkID           string                     `json:"work_id,omitempty"`
	MemberID         string                     `json:"member_id,omitempty"`
	Stage            string                     `json:"stage,omitempty"`
	ReasonCode       string                     `json:"reason_code,omitempty"`
	Reason           string                     `json:"reason,omitempty"`
	Source           string                     `json:"source,omitempty"`
	FailureID        uint64                     `json:"failure_id,omitempty"`
	InputDigest      string                     `json:"input_digest,omitempty"`
	StructureVersion string                     `json:"structure_version,omitempty"`
	CheckpointJSON   string                     `json:"checkpoint_json,omitempty"`
	UpdatedAt        *time.Time                 `json:"updated_at,omitempty"`
}

type AgentQualityReviewListResult struct {
	List       []AgentQualityReviewItem `json:"list"`
	Total      int64                    `json:"total"`
	NextCursor uint                     `json:"next_cursor"`
	AsOf       time.Time                `json:"as_of"`
}

type AgentQualityVerdictInput struct {
	ReviewID        uint
	AccountID       uint
	Round           int
	ExpectedVersion uint
	Verdict         string
	ReasonCode      string
	Dimensions      map[string]model.AgentReviewDimension
	EvidenceRefs    []string
	LeadDemands     []model.AgentReviewLeadDemand
	RequestID       string
}

type AgentQualityVerdictResult struct {
	Verdict    model.AgentReviewVerdict `json:"verdict"`
	Review     AgentQualityReviewItem   `json:"review"`
	Idempotent bool                     `json:"idempotent"`
}

func validAgentReviewVerdictValue(value string) bool {
	switch value {
	case model.AgentQualityVerdictPass, model.AgentQualityVerdictFail, model.AgentQualityVerdictInsufficient, model.AgentQualityVerdictNotApplicable:
		return true
	default:
		return false
	}
}

func agentReviewRoundResolutions(verdicts []model.AgentReviewVerdict) map[int]agentReviewResolution {
	latest := map[int]map[uint]model.AgentReviewVerdict{}
	for _, verdict := range verdicts {
		round := latest[verdict.Round]
		if round == nil {
			round = map[uint]model.AgentReviewVerdict{}
			latest[verdict.Round] = round
		}
		current, exists := round[verdict.ReviewerID]
		if !exists || verdict.Revision > current.Revision || (verdict.Revision == current.Revision && verdict.ID >= current.ID) {
			round[verdict.ReviewerID] = verdict
		}
	}
	resolutions := map[int]agentReviewResolution{}
	for roundNumber, roundVerdicts := range latest {
		distinct := map[string]bool{}
		var chosen *model.AgentReviewVerdict
		reviewers := make([]uint, 0, len(roundVerdicts))
		for reviewer := range roundVerdicts {
			reviewers = append(reviewers, reviewer)
		}
		sort.Slice(reviewers, func(i, j int) bool { return reviewers[i] < reviewers[j] })
		for _, reviewer := range reviewers {
			verdict := roundVerdicts[reviewer]
			distinct[verdict.Verdict] = true
			copied := verdict
			if chosen == nil || copied.Revision > chosen.Revision || (copied.Revision == chosen.Revision && copied.ID > chosen.ID) {
				chosen = &copied
			}
		}
		if len(distinct) > 1 {
			resolutions[roundNumber] = agentReviewResolution{Status: "conflict"}
		} else {
			resolutions[roundNumber] = agentReviewResolution{Status: "resolved", Effective: chosen}
		}
	}
	return resolutions
}

func resolveAgentReviewState(sample model.AgentQualitySample, verdicts []model.AgentReviewVerdict) agentReviewResolution {
	rounds := agentReviewRoundResolutions(verdicts)
	first, hasFirst := rounds[1]
	second, hasSecond := rounds[2]
	third, hasThird := rounds[3]
	if hasThird {
		if third.Status == "conflict" || third.Effective == nil {
			return agentReviewResolution{Status: "conflict"}
		}
		return agentReviewResolution{Status: "resolved", Effective: third.Effective}
	}
	if hasFirst && first.Status == "conflict" {
		return agentReviewResolution{Status: "conflict"}
	}
	if hasSecond && second.Status == "conflict" {
		return agentReviewResolution{Status: "conflict"}
	}
	if hasFirst && hasSecond {
		if first.Effective == nil || second.Effective == nil {
			return agentReviewResolution{Status: "conflict"}
		}
		if first.Effective.Verdict != second.Effective.Verdict {
			return agentReviewResolution{Status: "conflict"}
		}
		return agentReviewResolution{Status: "resolved", Effective: second.Effective}
	}
	if hasFirst {
		if first.Effective == nil {
			return agentReviewResolution{Status: "pending"}
		}
		if sample.Blind {
			return agentReviewResolution{Status: "awaiting_second"}
		}
		return agentReviewResolution{Status: "resolved", Effective: first.Effective}
	}
	if hasSecond {
		if second.Effective == nil {
			return agentReviewResolution{Status: "pending"}
		}
		return agentReviewResolution{Status: "resolved", Effective: second.Effective}
	}
	return agentReviewResolution{Status: "pending"}
}

func buildAgentQualityReviewItem(sample model.AgentQualitySample, verdicts []model.AgentReviewVerdict) AgentQualityReviewItem {
	resolution := resolveAgentReviewState(sample, verdicts)
	if verdicts == nil {
		verdicts = []model.AgentReviewVerdict{}
	}
	return AgentQualityReviewItem{
		AgentQualitySample: sample, Kind: "sample", Status: resolution.Status,
		EffectiveVerdict: resolution.Effective, Verdicts: verdicts,
	}
}

func buildAgentQualityFailureItem(review model.AgentQualityReview, accountID uint, module string) AgentQualityReviewItem {
	status := review.Status
	if status == "" {
		status = model.AgentQualityReviewStatusPending
	}
	updatedAt := review.UpdatedAt
	item := AgentQualityReviewItem{
		AgentQualitySample: model.AgentQualitySample{
			ID: review.ID, TenantID: review.TenantID, Module: module, AccountID: accountID,
			Scene: review.Stage, CreatedAt: review.CreatedAt,
		},
		Kind: "failure", Status: status, Verdicts: []model.AgentReviewVerdict{},
		WorkType: review.WorkType, WorkID: review.WorkID, MemberID: review.MemberID,
		Stage: review.Stage, ReasonCode: review.ReasonCode, Reason: review.Reason,
		Source: review.Source, FailureID: review.FailureID, InputDigest: review.InputDigest,
		StructureVersion: review.StructureVersion, CheckpointJSON: review.CheckpointJSON,
		UpdatedAt: &updatedAt,
	}
	return item
}

func (s *AgentQualityReviewService) authorize(ctx context.Context, userID uint) (CustomerDataScope, error) {
	scope, err := resolveAgentQualityScope(ctx, userID, s.resolve)
	if err != nil {
		if errors.Is(err, ErrAgentQualityForbidden) {
			return scope, ErrAgentQualityReviewForbidden
		}
		return scope, err
	}
	return scope, nil
}

func (s *AgentQualityReviewService) ListReviews(ctx context.Context, userID uint, query AgentQualityReviewQuery) (AgentQualityReviewListResult, error) {
	result := AgentQualityReviewListResult{List: []AgentQualityReviewItem{}, AsOf: time.Now().UTC()}
	scope, err := s.authorize(ctx, userID)
	if err != nil {
		return result, err
	}
	if s.repository == nil {
		return result, errors.New("quality sample repository unavailable")
	}
	if query.Module != "" && query.Module != model.AgentQualityModuleReply && query.Module != model.AgentQualityModuleLead && query.Module != model.AgentQualityModuleProfile {
		return result, ErrAgentQualityReviewInvalid
	}
	if query.Kind != "" && query.Kind != "sample" && query.Kind != "failure" {
		return result, ErrAgentQualityReviewInvalid
	}
	switch query.Status {
	case "", "pending", "awaiting_second", "conflict", "resolved":
	default:
		return result, ErrAgentQualityReviewInvalid
	}
	if query.AccountID > 0 && !agentQualityAccountAllowed(scope, query.AccountID) {
		return result, ErrAgentQualityReviewForbidden
	}
	filter := repository.AgentQualityReviewFilter{
		AccountID: query.AccountID, Module: query.Module, Layer: query.Layer,
		Kind: query.Kind, Reason: strings.TrimSpace(query.Reason), Cursor: query.Cursor, Limit: query.Limit,
	}
	if !scope.AllAccounts {
		if query.AccountID > 0 {
			filter.AccountIDs = []uint{query.AccountID}
		} else {
			filter.AccountIDs = agentQualityScopedAccountIDs(scope)
			if len(filter.AccountIDs) == 0 {
				return result, nil
			}
		}
	}
	records, total, err := s.repository.ListReviewRecords(ctx, filter)
	if err != nil {
		return result, err
	}
	items := make([]AgentQualityReviewItem, 0, len(records))
	for _, record := range records {
		var item AgentQualityReviewItem
		if record.Failure != nil {
			item = buildAgentQualityFailureItem(*record.Failure, record.AccountID, record.Module)
		} else {
			item = buildAgentQualityReviewItem(record.Sample, record.Verdicts)
		}
		if query.Status != "" && item.Status != query.Status {
			continue
		}
		items = append(items, item)
	}
	result.List = items
	result.Total = total
	if query.Status != "" {
		result.Total = int64(len(items))
	}
	if len(items) > 0 {
		result.NextCursor = items[len(items)-1].ID
	}
	return result, nil
}

func normalizedEvidenceRefs(refs []string) ([]string, error) {
	normalized := make([]string, 0, len(refs))
	seen := map[string]bool{}
	for _, ref := range refs {
		value := strings.TrimSpace(ref)
		if value == "" {
			return nil, ErrAgentQualityReviewInvalid
		}
		if !seen[value] {
			seen[value] = true
			normalized = append(normalized, value)
		}
	}
	return normalized, nil
}

func validateAgentReviewEvidenceRefs(sample model.AgentQualitySample, refs []string) error {
	if len(refs) == 0 {
		return nil
	}
	allowed := map[string]bool{}
	for _, hubID := range sample.EvidenceHubIDs {
		allowed[strconv.FormatUint(uint64(hubID), 10)] = true
	}
	for _, ref := range sample.EvidenceRefs {
		allowed[strings.TrimSpace(ref)] = true
	}
	for _, ref := range refs {
		if !allowed[ref] {
			return ErrAgentQualityReviewEvidence
		}
	}
	return nil
}

func agentReviewPayloadHash(reviewID uint, reviewerID uint, input AgentQualityVerdictInput, refs []string) (string, error) {
	dimensions := input.Dimensions
	if dimensions == nil {
		dimensions = map[string]model.AgentReviewDimension{}
	}
	demands := input.LeadDemands
	if demands == nil {
		demands = []model.AgentReviewLeadDemand{}
	}
	payload := struct {
		ReviewID        uint                                  `json:"review_id"`
		ReviewerID      uint                                  `json:"reviewer_id"`
		AccountID       uint                                  `json:"account_id"`
		Round           int                                   `json:"round"`
		ExpectedVersion uint                                  `json:"expected_version"`
		Verdict         string                                `json:"verdict"`
		ReasonCode      string                                `json:"reason_code"`
		Dimensions      map[string]model.AgentReviewDimension `json:"dimensions"`
		EvidenceRefs    []string                              `json:"evidence_refs"`
		LeadDemands     []model.AgentReviewLeadDemand         `json:"lead_items"`
		RequestID       string                                `json:"request_id"`
	}{
		ReviewID: reviewID, ReviewerID: reviewerID, AccountID: input.AccountID,
		Round: input.Round, ExpectedVersion: input.ExpectedVersion,
		Verdict: input.Verdict, ReasonCode: input.ReasonCode, Dimensions: dimensions,
		EvidenceRefs: refs, LeadDemands: demands, RequestID: strings.TrimSpace(input.RequestID),
	}
	encoded, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}
	digest := sha256.Sum256(encoded)
	return hex.EncodeToString(digest[:]), nil
}

func (s *AgentQualityReviewService) SubmitVerdict(ctx context.Context, userID uint, input AgentQualityVerdictInput) (AgentQualityVerdictResult, error) {
	var result AgentQualityVerdictResult
	scope, err := s.authorize(ctx, userID)
	if err != nil {
		return result, err
	}
	if s.repository == nil {
		return result, errors.New("quality sample repository unavailable")
	}
	input.RequestID = strings.TrimSpace(input.RequestID)
	input.Verdict = strings.ToLower(strings.TrimSpace(input.Verdict))
	input.ReasonCode = strings.TrimSpace(input.ReasonCode)
	if input.ReviewID == 0 || input.Round < 1 || input.Round > 3 || input.ExpectedVersion == 0 || input.RequestID == "" || len(input.RequestID) > 128 || !validAgentReviewVerdictValue(input.Verdict) {
		return result, ErrAgentQualityReviewInvalid
	}
	dimensions := make(map[string]model.AgentReviewDimension, len(input.Dimensions))
	for name, dimension := range input.Dimensions {
		key := strings.TrimSpace(name)
		dimension.Verdict = strings.ToLower(strings.TrimSpace(dimension.Verdict))
		dimension.ReasonCode = strings.TrimSpace(dimension.ReasonCode)
		if key == "" || !validAgentReviewVerdictValue(dimension.Verdict) {
			return result, ErrAgentQualityReviewInvalid
		}
		dimensions[key] = dimension
	}
	input.Dimensions = dimensions
	refs, err := normalizedEvidenceRefs(input.EvidenceRefs)
	if err != nil {
		return result, err
	}
	record, err := s.repository.GetReview(ctx, input.ReviewID)
	if err != nil {
		return result, mapAgentReviewRepositoryError(err)
	}
	if !agentQualityAccountAllowed(scope, record.Sample.AccountID) {
		return result, ErrAgentQualityReviewForbidden
	}
	if input.AccountID > 0 && input.AccountID != record.Sample.AccountID {
		return result, ErrAgentQualityReviewInvalid
	}
	if record.Sample.SourceUserID != 0 && record.Sample.SourceUserID == userID {
		return result, ErrAgentQualityReviewSelf
	}
	if err := validateAgentReviewEvidenceRefs(record.Sample, refs); err != nil {
		return result, err
	}
	for _, demand := range input.LeadDemands {
		if record.Sample.Module != model.AgentQualityModuleLead && (demand.DemandKey != "" || demand.EvidenceHubID != 0) {
			return result, ErrAgentQualityReviewInvalid
		}
		if demand.EvidenceHubID != 0 {
			if err := validateAgentReviewEvidenceRefs(record.Sample, []string{strconv.FormatUint(uint64(demand.EvidenceHubID), 10)}); err != nil {
				return result, ErrAgentQualityReviewEvidence
			}
		}
	}
	if input.Round == 2 {
		existsFirstRound := false
		for _, verdict := range record.Verdicts {
			if verdict.Round == 1 {
				existsFirstRound = true
				if verdict.ReviewerID == userID {
					return result, ErrAgentQualityReviewSelf
				}
			}
		}
		if !existsFirstRound {
			return result, ErrAgentQualityReviewInvalid
		}
	}
	if input.Round == 3 {
		resolutions := agentReviewRoundResolutions(record.Verdicts)
		first, hasFirst := resolutions[1]
		second, hasSecond := resolutions[2]
		if !hasFirst || !hasSecond || first.Status == "conflict" || second.Status == "conflict" || first.Effective == nil || second.Effective == nil || first.Effective.Verdict == second.Effective.Verdict {
			return result, ErrAgentQualityReviewInvalid
		}
	}
	payloadHash, err := agentReviewPayloadHash(input.ReviewID, userID, input, refs)
	if err != nil {
		return result, err
	}
	verdict := model.AgentReviewVerdict{
		Round: input.Round, ReviewerID: userID, RequestID: input.RequestID, PayloadHash: payloadHash,
		Verdict: input.Verdict, ReasonCode: input.ReasonCode, Dimensions: input.Dimensions,
		EvidenceRefs: model.JSONStrings(refs), LeadDemands: input.LeadDemands,
	}
	created, replay, sample, verdicts, idempotent, err := s.repository.AppendVerdict(ctx, input.ReviewID, input.ExpectedVersion, verdict)
	if err != nil {
		return result, mapAgentReviewRepositoryError(err)
	}
	chosen := created
	if idempotent {
		chosen = replay
	}
	result.Verdict = chosen
	result.Review = buildAgentQualityReviewItem(sample, verdicts)
	result.Idempotent = idempotent
	return result, nil
}

func mapAgentReviewRepositoryError(err error) error {
	switch {
	case errors.Is(err, repository.ErrAgentQualityReviewNotFound):
		return ErrAgentQualityReviewNotFound
	case errors.Is(err, repository.ErrAgentQualityReviewVersionConflict):
		return ErrAgentQualityReviewConflict
	case errors.Is(err, repository.ErrAgentQualityReviewRequestConflict):
		return ErrAgentQualityReviewRequestConflict
	case errors.Is(err, repository.ErrAgentQualityReviewInvalid):
		return ErrAgentQualityReviewInvalid
	default:
		return err
	}
}
