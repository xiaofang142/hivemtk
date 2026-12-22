package app

import (
	"errors"
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/service"
)

func TestSupplyChainMatchTaskStateOutcome(t *testing.T) {
	tests := []struct {
		name     string
		result   *service.SupplyChainMatchWorkerResult
		err      error
		status   string
		failCode string
	}{
		{name: "matched", result: &service.SupplyChainMatchWorkerResult{Status: service.SupplyChainMatchRunStatusMatched}, status: model.SupplyChainMatchTaskStateCompleted},
		{name: "no match", result: &service.SupplyChainMatchWorkerResult{Status: service.SupplyChainMatchRunStatusNoMatch}, status: model.SupplyChainMatchTaskStateCompleted},
		{name: "permission denied visible", result: &service.SupplyChainMatchWorkerResult{Status: service.SupplyChainMatchRunStatusPermissionDenied, FailureCode: service.SupplyChainMatchRunFailureScopeDenied}, status: model.SupplyChainMatchTaskStateRetryable, failCode: service.SupplyChainMatchRunFailureScopeDenied},
		{name: "technical failure", result: &service.SupplyChainMatchWorkerResult{Status: service.SupplyChainMatchRunStatusTechnicalFailure, FailureCode: "recall_failed"}, status: model.SupplyChainMatchTaskStateRetryable, failCode: "recall_failed"},
		{name: "worker error", err: errors.New("boom"), status: model.SupplyChainMatchTaskStateRetryable, failCode: "match_worker_error"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			status, code := supplyChainMatchTaskStateOutcome(tt.result, tt.err)
			if status != tt.status || code != tt.failCode {
				t.Fatalf("outcome mismatch: got (%q,%q) want (%q,%q)", status, code, tt.status, tt.failCode)
			}
		})
	}
}
