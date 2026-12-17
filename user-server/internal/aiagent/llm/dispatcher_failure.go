package llm

import (
	"errors"
	"net/http"
)

type ModelFailureEvidence struct {
	Category   string `json:"category"`
	Source     string `json:"source"`
	Stage      string `json:"stage"`
	HTTPStatus int    `json:"http_status,omitempty"`
}

type modelDispatchError struct {
	evidence ModelFailureEvidence
	failure  string
	cause    error
}

func (err *modelDispatchError) Error() string {
	return "llm dispatch failed: " + err.evidence.Category
}

func (err *modelDispatchError) Unwrap() error {
	return err.cause
}

func modelFailure(category, source, stage, failure string, cause error) error {
	return &modelDispatchError{
		evidence: ModelFailureEvidence{Category: category, Source: source, Stage: stage},
		failure:  failure, cause: cause,
	}
}

func modelOutputFailure(category, source, stage string, cause error) error {
	return modelFailure(category, source, stage, "invalid_response", errors.Join(ErrLLMOutputInvalid, cause))
}

func modelHTTPFailure(status int, cause error) error {
	category, failure := "http_status_error", "call_failed"
	switch status {
	case http.StatusRequestTimeout, http.StatusGatewayTimeout:
		category, failure = "http_timeout", "timeout"
	case http.StatusTooManyRequests:
		category, failure = "rate_limit", "rate_limit"
	case http.StatusUnauthorized, http.StatusForbidden:
		category = "authentication_failed"
	}
	return &modelDispatchError{evidence: ModelFailureEvidence{Category: category, Source: "upstream_http", Stage: "http_response", HTTPStatus: status},
		failure: failure, cause: cause}
}

func DispatchFailureEvidence(err error) ModelFailureEvidence {
	if err == nil {
		return ModelFailureEvidence{}
	}
	var classified *modelDispatchError
	if errors.As(err, &classified) {
		return classified.evidence
	}
	category := ModelDispatchFailure(err)
	if category == "call_failed" || category == "invalid_response" {
		category = "unknown"
	}
	return ModelFailureEvidence{Category: category, Source: "unknown", Stage: "unknown"}
}

func RedactModelDispatchError(err error) error {
	if err == nil {
		return nil
	}
	return &modelDispatchError{evidence: DispatchFailureEvidence(err), failure: ModelDispatchFailure(err), cause: err}
}
