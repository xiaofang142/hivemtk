package controller

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"hivemtk-user/internal/service"
)

func TestWriteAgentQualityPolicyErrorOnlyExposesReviewedBlockerDetails(t *testing.T) {
	gin.SetMode(gin.TestMode)
	cases := []struct {
		name     string
		err      error
		status   int
		contains string
		excludes string
	}{
		{
			name:     "reviewed blockers",
			err:      &service.AgentQualityPolicyBlockedError{Blockers: []string{"lead_active_cycles=2", "reply_active_batches=1"}},
			status:   http.StatusConflict,
			contains: "lead_active_cycles=2, reply_active_batches=1",
		},
		{
			name:     "internal cutover lookup failure",
			err:      errors.Join(service.ErrAgentQualityNotReady, errors.New("pq: relation secret_table does not exist")),
			status:   http.StatusConflict,
			contains: service.AgentQualityNotReadyMessage,
			excludes: "secret_table",
		},
		{
			name:     "unknown internal failure",
			err:      errors.New("pq: relation secret_table does not exist"),
			status:   http.StatusInternalServerError,
			contains: "获取或更新质量策略失败",
			excludes: "secret_table",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			recorder := httptest.NewRecorder()
			ctx, _ := gin.CreateTestContext(recorder)
			ctx.Request = httptest.NewRequest(http.MethodPut, "/api/agent-quality/policy", nil)
			writeAgentQualityPolicyError(ctx, tc.err)
			body := recorder.Body.String()
			if recorder.Code != tc.status {
				t.Fatalf("status=%d body=%s", recorder.Code, body)
			}
			decoded := map[string]any{}
			if err := json.Unmarshal(recorder.Body.Bytes(), &decoded); err != nil {
				t.Fatalf("decode response: %v body=%s", err, body)
			}
			message, _ := decoded["message"].(string)
			if !strings.Contains(message, tc.contains) {
				t.Fatalf("message %q must contain %q", message, tc.contains)
			}
			if tc.excludes != "" && strings.Contains(body, tc.excludes) {
				t.Fatalf("response leaked internal detail %q: %s", tc.excludes, body)
			}
		})
	}
}
