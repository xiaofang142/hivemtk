package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"time"

	"github.com/google/uuid"
	"hivemtk-user/internal/aiagent/llm"
	"hivemtk-user/internal/model"
)

const customerProfileInferenceSchema = "customer_profile_legacy_v1"

type customerProfileInputSource struct {
	MessageID       string `json:"message_id"`
	ContentSHA256   string `json:"content_sha256"`
	InputLineSHA256 string `json:"input_line_sha256"`
}

type customerProfileInferenceAttempt struct {
	RequestID           string                       `json:"request_id"`
	StartedAt           time.Time                    `json:"started_at"`
	FinishedAt          time.Time                    `json:"finished_at"`
	AccountID           uint                         `json:"account_id"`
	AgentID             uint                         `json:"agent_id"`
	SubjectKey          string                       `json:"subject_key"`
	RuleID              int64                        `json:"rule_id"`
	RuleSHA256          string                       `json:"rule_sha256"`
	InputSHA256         string                       `json:"input_sha256"`
	Sources             []customerProfileInputSource `json:"sources"`
	Retry               bool                         `json:"retry"`
	RequestedModel      string                       `json:"requested_model"`
	Model               string                       `json:"model"`
	ModelFallbackReason string                       `json:"model_fallback_reason"`
	Failure             string                       `json:"failure"`
	RoutingEvidence     string                       `json:"routing_evidence"`
}

type customerProfileInferenceJournal struct {
	SchemaVersion string                            `json:"schema_version"`
	TenantID      uint                              `json:"tenant_id"`
	TaskID        uint64                            `json:"task_id"`
	HubID         uint                              `json:"hub_id"`
	Attempts      []customerProfileInferenceAttempt `json:"attempts"`
	accountID     uint
	sources       []customerProfileInputSource
}

type customerProfileInferenceJournalKey struct{}

func loadCustomerProfileInferenceJournal(member *model.ProfileBatchMember) (*customerProfileInferenceJournal, error) {
	journal := &customerProfileInferenceJournal{
		SchemaVersion: customerProfileInferenceSchema,
		TenantID:      member.TenantID, TaskID: member.TaskID, HubID: member.HubID,
	}
	if member.ResultJSON == "" {
		return journal, nil
	}
	journal = &customerProfileInferenceJournal{}
	if json.Unmarshal([]byte(member.ResultJSON), journal) != nil || journal.SchemaVersion != customerProfileInferenceSchema ||
		journal.TenantID != member.TenantID || journal.TaskID != member.TaskID || journal.HubID != member.HubID {
		return nil, errors.New("画像推理检查点身份或版本无效")
	}
	if len(journal.Attempts) == 0 || member.InputDigest != journal.Attempts[len(journal.Attempts)-1].InputSHA256 {
		return nil, errors.New("画像推理检查点输入摘要不匹配")
	}
	return journal, nil
}

func customerProfileJournalFromContext(ctx context.Context) *customerProfileInferenceJournal {
	journal, _ := ctx.Value(customerProfileInferenceJournalKey{}).(*customerProfileInferenceJournal)
	return journal
}

func (journal *customerProfileInferenceJournal) checkpoint(member *model.ProfileBatchMember) {
	if len(journal.Attempts) == 0 {
		return
	}
	encoded, err := json.Marshal(journal)
	if err != nil {
		return
	}
	member.ResultJSON = string(encoded)
	member.InputDigest = journal.Attempts[len(journal.Attempts)-1].InputSHA256
}

func (journal *customerProfileInferenceJournal) start(request customerProfileJudgeRequest, hub *model.MessageHub) int {
	journal.Attempts = append(journal.Attempts, customerProfileInferenceAttempt{
		RequestID: request.RequestID, StartedAt: time.Now().UTC(),
		AccountID: journal.accountID, AgentID: request.AgentID, SubjectKey: customerProfileSubjectKey(hub),
		RuleID: request.RuleID, RuleSHA256: request.RuleSHA256, InputSHA256: customerProfileRequestSHA256(request),
		Sources: append([]customerProfileInputSource{}, journal.sources...), Retry: request.Retry,
		RequestedModel: request.Model, RoutingEvidence: "not_captured_at_selection",
	})
	return len(journal.Attempts) - 1
}

func (journal *customerProfileInferenceJournal) finish(index int, judgement *customerProfileJudgement, err error) {
	attempt := &journal.Attempts[index]
	attempt.FinishedAt = time.Now().UTC()
	attempt.Failure = customerProfileDispatchFailure(err)
	if judgement != nil {
		if judgement.RequestedModel != "" {
			attempt.RequestedModel = judgement.RequestedModel
		}
		attempt.Model = judgement.Model
		attempt.ModelFallbackReason = judgement.ModelFallbackReason
	}
}

func customerProfileRequestID() string {
	return uuid.NewString()
}

func customerProfileRequestSHA256(request customerProfileJudgeRequest) string {
	dispatch := request.dispatchRequest()
	dispatch.RequestIdempotencyKey = ""
	return customerProfileValueSHA256(dispatch)
}

func customerProfileValueSHA256(value any) string {
	encoded, err := json.Marshal(value)
	if err != nil {
		return ""
	}
	return customerProfileTextSHA256(string(encoded))
}

func customerProfileTextSHA256(text string) string {
	checksum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(checksum[:])
}

type customerProfileDispatchError struct {
	failure string
	cause   error
}

func (err *customerProfileDispatchError) Error() string {
	return "画像模型调度失败: " + err.failure
}

func (err *customerProfileDispatchError) Unwrap() error {
	return err.cause
}

func redactCustomerProfileDispatchError(err error) error {
	if err == nil {
		return nil
	}
	return &customerProfileDispatchError{failure: customerProfileDispatchFailure(err), cause: err}
}

func customerProfileDispatchFailure(err error) string {
	if err == nil {
		return ""
	}
	var redacted *customerProfileDispatchError
	var syntaxError *json.SyntaxError
	var typeError *json.UnmarshalTypeError
	switch {
	case errors.As(err, &redacted):
		return redacted.failure
	case errors.Is(err, llm.ErrLLMOutputTruncated):
		return "output_truncated"
	case errors.Is(err, llm.ErrLLMOutputFiltered):
		return "output_filtered"
	case errors.As(err, &syntaxError):
		return "json_syntax_invalid"
	case errors.As(err, &typeError):
		return "schema_decode_failed"
	default:
		return llm.ModelDispatchFailure(err)
	}
}
