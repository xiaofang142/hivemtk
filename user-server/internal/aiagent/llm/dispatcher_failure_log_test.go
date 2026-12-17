package llm

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
)

func TestDispatcherFailureLog_StructuredHTTPFailuresRetainClass(t *testing.T) {
	database := testutil.NewTestDB(t, &model.LLMRoutingLog{})
	previousAudit := getAuditDB()
	setAuditDB(database)
	t.Cleanup(func() { setAuditDB(previousAudit) })
	for _, scenario := range []struct {
		status int
		class  string
	}{{401, "auth"}, {403, "auth"}, {429, "rate_limit"}, {408, "timeout"}, {502, "upstream"}, {503, "upstream"}, {504, "timeout"}, {400, "unknown"}} {
		t.Run(fmt.Sprint(scenario.status), func(t *testing.T) {
			dispatcher := newEvidenceDispatcher(t, func(*http.Request) (int, string) { return scenario.status, "synthetic-private-http-body" })
			dispatcher.testMode.Store(false)
			provider := evidenceProvider(fmt.Sprintf("failure-log-%d", scenario.status), "target")
			dispatcher.AddProvider(provider)
			dispatcher.SetRoute(ScenarioRoute{Scenario: ScenarioLowCost, Provider: provider.Name})
			ctx := tenant.WithTenantID(t.Context(), 7)
			_, failure := dispatcher.Dispatch(ctx, DispatchRequest{Scenario: ScenarioLowCost, Model: "target", Prompt: "synthetic-private-prompt", Trace: &ModelDispatchTrace{}})
			if failure == nil || strings.Contains(failure.Error(), "synthetic-private") || DispatchFailureEvidence(failure).HTTPStatus != scenario.status {
				t.Fatalf("失败需保留结构化状态并脱敏，err=%v", failure)
			}
			wrapped := RedactModelDispatchError(fmt.Errorf("wrapped: %w", failure))
			if strings.Contains(wrapped.Error(), "synthetic-private") || DispatchFailureEvidence(wrapped).HTTPStatus != scenario.status {
				t.Fatalf("wrapped脱敏后状态不得丢失，err=%v", wrapped)
			}
			var rows []model.LLMRoutingLog
			if err := database.WithContext(ctx).Where("tenant_id = ? AND provider = ?", 7, provider.Name).Find(&rows).Error; err != nil {
				t.Fatal(err)
			}
			if len(rows) != 1 || rows[0].ErrorClass != scenario.class || strings.Contains(rows[0].ErrorMsg, "synthetic-private") {
				t.Fatalf("新失败日志必须保存固定分类并排除原文，want=%s rows=%+v", scenario.class, rows)
			}
		})
	}
}
