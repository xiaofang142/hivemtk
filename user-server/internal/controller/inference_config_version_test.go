package controller

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"hivemtk-user/internal/aiagent/llm"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/service"

	"github.com/gin-gonic/gin"
)

func TestTenantInferenceVersionAndMasking(t *testing.T) {
	previousMode := tenant.CurrentMode()
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() { tenant.SetMode(previousMode) })
	for _, tc := range []struct {
		group    string
		get, put gin.HandlerFunc
		writer   func(func(context.Context, uint, string, uint, string) error)
	}{
		{"embedding", GetTenantEmbeddingConfig, UpdateTenantEmbeddingConfig, llm.SetEmbeddingTenantOverrideGuardedWriter},
		{"rerank", GetTenantRerankConfig, UpdateTenantRerankConfig, llm.SetRerankTenantOverrideGuardedWriter},
	} {
		t.Run(tc.group, func(t *testing.T) {
			database := testutil.NewTestDB(t, &model.ConfigParam{}, &model.TenantConfigParam{}, &model.TenantConfigParamAuditLog{})
			if err := database.Create(&model.ConfigParam{Group: tc.group, Key: "tenant_override", ValueType: "json", Value: `{"enabled":false,"model":"platform"}`}).Error; err != nil {
				t.Fatal(err)
			}
			svc := service.NewConfigParamService()
			service.SetGlobalForTest(svc)
			t.Cleanup(func() { service.SetGlobalForTest(nil); tc.writer(nil) })
			ctx := tenant.OnlyTenant(context.Background(), tenant.DefaultTenantID)
			raced := false
			tc.writer(func(ctx context.Context, tenantID uint, raw string, actorID uint, version string) error {
				if tenantID != tenant.DefaultTenantID {
					t.Fatal("wrong tenant")
				}
				if raced {
					if err := svc.UpdateValueIfVersion(ctx, tc.group, "tenant_override", `{"model":"winner"}`, version, 7); err != nil {
						t.Fatal(err)
					}
				}
				return svc.UpdateValueIfVersion(ctx, tc.group, "tenant_override", raw, version, actorID)
			})
			router := gin.New()
			router.GET("/config", tc.get)
			router.PUT("/config", tc.put)
			request := func(method, body string, want int) map[string]any {
				t.Helper()
				req := httptest.NewRequest(method, "/config?include_api_key=1", strings.NewReader(body)).WithContext(ctx)
				req.Header.Set("Content-Type", "application/json")
				recorder := httptest.NewRecorder()
				router.ServeHTTP(recorder, req)
				if recorder.Code != want {
					t.Fatalf("%s status=%d want=%d body=%s", method, recorder.Code, want, recorder.Body.String())
				}
				if strings.Contains(recorder.Body.String(), `"api_key"`) || strings.Contains(recorder.Body.String(), "test-secret") {
					t.Fatal("tenant response exposed key")
				}
				var result struct {
					Data map[string]any `json:"data"`
				}
				if err := json.Unmarshal(recorder.Body.Bytes(), &result); err != nil {
					t.Fatal(err)
				}
				return result.Data
			}
			initial := request(http.MethodGet, "", 200)
			if initial["version"] != "" || initial["model"] != "" {
				t.Fatal("missing tenant override must have empty version and no platform values")
			}
			request(http.MethodPut, `{}`, 409)
			request(http.MethodPut, `{"expected_version":null}`, 409)
			config := func(version, key string) string {
				return `{"expected_version":"` + version + `","base_url":"https://provider.example","model":"m","api_key":"` + key + `","accounts":[{"base_url":"https://provider.example","model":"m","api_key":"account-test-secret"}]}`
			}
			request(http.MethodPut, config("", "test-secret-1"), 200)
			current := request(http.MethodGet, "", 200)
			first, _ := current["version"].(string)
			accounts, _ := current["accounts"].([]any)
			if len(first) != 64 || current["api_key_set"] != true || len(accounts) != 1 || accounts[0].(map[string]any)["api_key_set"] != true {
				t.Fatal("missing version or masked key flags")
			}
			request(http.MethodPut, config(first, "test-secret-2"), 200)
			next := request(http.MethodGet, "", 200)
			second, _ := next["version"].(string)
			if len(second) != 64 || second == first {
				t.Fatal("key-only rotation did not advance version")
			}
			request(http.MethodPut, config(first, "obsolete-test-secret"), 409)
			request(http.MethodPut, config("", "obsolete-test-secret"), 409)
			if request(http.MethodGet, "", 200)["version"] != second {
				t.Fatal("stale edit changed version")
			}
			request(http.MethodPut, `{"expected_version":"`+second+`","base_url":"https://provider.example","model":"m"}`, 200)
			kept := request(http.MethodGet, "", 200)
			if kept["api_key_set"] != true || len(kept["accounts"].([]any)) != 1 {
				t.Fatal("lost existing keys")
			}
			raced = true
			request(http.MethodPut, config(kept["version"].(string), "test-secret-3"), 409)
			if request(http.MethodGet, "", 200)["model"] != "winner" {
				t.Fatal("concurrent edit overwritten")
			}
		})
	}
}
