package controller

import (
	"errors"
	"fmt"
	"testing"

	"hivemtk-user/internal/pkg/utils/response"
	"hivemtk-user/internal/service"
)

func TestCRMAssistantActionErrorMessage_MasksServiceDetails(t *testing.T) {
	tests := []struct {
		name string
		err  error
		want string
	}{
		{name: "invalid action", err: service.ErrAssistantActionInvalid, want: response.ErrInvalidParams},
		{name: "missing evidence", err: service.ErrAssistantActionNoEvidence, want: response.ErrInvalidParams},
		{name: "expired action", err: service.ErrAssistantActionExpired, want: response.ErrBusinessError},
		{name: "version conflict", err: service.ErrAssistantVersionConflict, want: response.ErrBusinessError},
		{name: "followup invalid", err: service.ErrFollowupInvalid, want: response.ErrBusinessError},
		{name: "wrapped invalid action", err: fmt.Errorf("内部草稿 draft-123: %w", service.ErrAssistantActionInvalid), want: response.ErrInvalidParams},
		{name: "wrapped version conflict", err: fmt.Errorf("内部版本 987: %w", service.ErrAssistantVersionConflict), want: response.ErrBusinessError},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := crmAssistantActionErrorMessage(tt.err); got != tt.want {
				t.Fatalf("固定错误文案不匹配：期望 %q，实际 %q", tt.want, got)
			}
		})
	}
	if got := crmAssistantActionErrorMessage(errors.New("内部截止时间 draft-123")); got != response.ErrBusinessError {
		t.Fatalf("未知错误应使用业务失败文案，实际 %q", got)
	}
}
