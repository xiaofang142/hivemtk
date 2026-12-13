package controller

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"

	"hivemtk-user/internal/cache"

	"github.com/gin-gonic/gin"
)

type platformReadContract struct {
	name         string
	route        string
	request      string
	upstreamURI  string
	handler      func(*PlatformController, *gin.Context)
	responseJSON string
}

func platformReadContracts() []platformReadContract {
	return []platformReadContract{
		{
			name: "dashboard", route: "/api/platform/dashboard", request: "/api/platform/dashboard",
			upstreamURI: "/platform/dashboard", handler: (*PlatformController).GetDashboard,
			responseJSON: `{"total_merchants":17,"active_merchants":12,"total_revenue":1234.5,"today_new":3}`,
		},
		{
			name: "merchant_list", route: "/api/platform/merchant/list",
			request:      "/api/platform/merchant/list?page=2&page_size=7&status=active",
			upstreamURI:  "/platform/merchants/list?page=2&page_size=7&status=active",
			handler:      (*PlatformController).GetMerchantList,
			responseJSON: `{"list":[{"id":"merchant-17","name":"契约商户","status":"active"}],"total":23}`,
		},
		{
			name: "merchant_stats", route: "/api/platform/merchant/:id/stats",
			request: "/api/platform/merchant/merchant-17/stats", upstreamURI: "/platform/merchants/merchant-17/stats",
			handler:      (*PlatformController).GetMerchantStats,
			responseJSON: `{"total_users":29,"active_users":19,"total_revenue":456.75}`,
		},
		{
			name: "message_list", route: "/api/platform/message/list",
			request:     "/api/platform/message/list?page=3&page_size=9",
			upstreamURI: "/platform/message/list?page=3&page_size=9", handler: (*PlatformController).GetMessageList,
			responseJSON: `{"list":[{"id":"notice-4","title":"契约通知","read":false}],"total":31}`,
		},
		{
			name: "user_list", route: "/api/platform/user/list",
			request:     "/api/platform/user/list?page=4&page_size=11",
			upstreamURI: "/platform/user/list?page=4&page_size=11", handler: (*PlatformController).GetUserList,
			responseJSON: `{"list":[{"id":"user-5","username":"contract-user","role":"viewer"}],"total":47}`,
		},
		{
			name: "system_stats", route: "/api/platform/stats/system", request: "/api/platform/stats/system",
			upstreamURI: "/platform/stats/system", handler: (*PlatformController).GetSystemStats,
			responseJSON: `{"server_time":"2026-12-13T04:00:00Z","uptime":3601.5,"memory_usage":42.25,"cpu_usage":17.5,"disk_usage":38.75}`,
		},
		{
			name: "overview", route: "/api/platform/stats/overview", request: "/api/platform/stats/overview",
			upstreamURI: "/platform/stats/overview", handler: (*PlatformController).GetPlatformStats,
			responseJSON: `{"total_merchants":37,"active_merchants":21,"total_users":123,"total_revenue":7890.25,"today_stats":{"new_merchants":2,"active_users":34,"revenue":567.5}}`,
		},
		{
			name: "merchant_trend", route: "/api/platform/stats/merchant",
			request: "/api/platform/stats/merchant?days=14", upstreamURI: "/platform/stats/merchant?days=14",
			handler:      (*PlatformController).GetPlatformMerchantStats,
			responseJSON: `{"days":14,"stats":[{"date":"2026-12-12","new_merchants":4,"revenue":92.5}]}`,
		},
	}
}

func isolatePlatformReadCache(t *testing.T, upstreamURI string) {
	t.Helper()
	key := http.MethodGet + ":" + upstreamURI
	clearEntry := func() {
		if err := cache.GetGlobalCache().Delete(context.Background(), key); err != nil {
			t.Errorf("清理平台读取缓存失败：%v", err)
		}
	}
	clearEntry()
	t.Cleanup(clearEntry)
}

func servePlatformRead(t *testing.T, controller *PlatformController, contract platformReadContract, status int) map[string]any {
	t.Helper()
	router := gin.New()
	router.GET(contract.route, func(c *gin.Context) { contract.handler(controller, c) })
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, contract.request, nil))
	if recorder.Code != status {
		t.Fatalf("HTTP 状态码为 %d，期望 %d：%s", recorder.Code, status, recorder.Body.String())
	}
	var envelope map[string]any
	if err := json.Unmarshal(recorder.Body.Bytes(), &envelope); err != nil {
		t.Fatalf("解析响应失败：%v：%s", err, recorder.Body.String())
	}
	return envelope
}

func TestPlatformController_ReadEndpointsPreserveNonemptyData(t *testing.T) {
	for _, contract := range platformReadContracts() {
		t.Run(contract.name, func(t *testing.T) {
			for _, envelopeCode := range []int{0, http.StatusOK} {
				t.Run(fmt.Sprintf("platform_code_%d", envelopeCode), func(t *testing.T) {
					t.Setenv("PLATFORM_ENABLED", "true")
					t.Setenv("MERCHANT_STATE_DIR", t.TempDir())
					isolatePlatformReadCache(t, contract.upstreamURI)
					var calls atomic.Int32
					controller, _ := newPlatformProbeController(t, func(w http.ResponseWriter, r *http.Request) {
						calls.Add(1)
						if r.Method != http.MethodGet || r.URL.RequestURI() != contract.upstreamURI {
							t.Errorf("上游请求为 %s %s，期望 GET %s", r.Method, r.URL.RequestURI(), contract.upstreamURI)
						}
						if r.Header.Get("X-Merchant-Key") != "test-key" || r.Header.Get("X-Sign-Version") != "2" ||
							r.Header.Get("X-Timestamp") == "" || r.Header.Get("X-Signature") == "" {
							t.Error("上游请求缺少商户认证头")
						}
						w.Header().Set("Content-Type", "application/json")
						_, _ = fmt.Fprintf(w, `{"code":%d,"msg":"ok","data":%s}`, envelopeCode, contract.responseJSON)
					})
					envelope := servePlatformRead(t, controller, contract, http.StatusOK)
					if calls.Load() != 1 {
						t.Fatalf("上游调用次数为 %d，期望 1", calls.Load())
					}
					if envelope["code"] != float64(0) || envelope["message"] != "获取成功" {
						t.Fatalf("成功响应格式不符合契约：%+v", envelope)
					}
					var expected any
					if err := json.Unmarshal([]byte(contract.responseJSON), &expected); err != nil {
						t.Fatalf("解析预期响应数据失败：%v", err)
					}
					if !reflect.DeepEqual(envelope["data"], expected) {
						t.Fatalf("响应数据为 %#v，期望 %#v", envelope["data"], expected)
					}
				})
			}
		})
	}
}

func TestPlatformController_ReadEndpointsRejectUpstreamFailures(t *testing.T) {
	failures := []struct {
		name           string
		upstreamStatus int
		responseJSON   string
		status         int
		code           string
		reason         string
		calls          int32
	}{
		{"http_refusal", 403, `{"code":403,"msg":"商户已停用"}`, 403, "FORBIDDEN_2002", "商户已停用", 1},
		{"envelope_refusal", 200, `{"code":403,"msg":"商户已停用"}`, 403, "FORBIDDEN_2002", "商户已停用", 1},
		{"merchant_authentication", 401, `{"code":401,"msg":"商户凭据失效"}`, 502, "UPSTREAM_FAILURE_5005", "商户凭据失效", 2},
		{"rate_limit", 429, `{"code":429,"msg":"请求过于频繁"}`, 429, "INSUFFICIENT_QUOTA_5003", "请求过于频繁", 1},
		{"service_unavailable", 503, `{"code":503,"msg":"平台维护中"}`, 503, "SERVICE_UNAVAILABLE_6003", "平台维护中", 1},
		{"invalid_json", 200, `not-json`, 502, "UPSTREAM_FAILURE_5005", "平台不可达", 1},
		{"invalid_data", 200, `{"code":0,"data":[]}`, 502, "UPSTREAM_FAILURE_5005", "平台不可达", 1},
	}
	for _, contract := range platformReadContracts() {
		t.Run(contract.name, func(t *testing.T) {
			for _, failure := range failures {
				t.Run(failure.name, func(t *testing.T) {
					t.Setenv("PLATFORM_ENABLED", "true")
					t.Setenv("MERCHANT_STATE_DIR", t.TempDir())
					isolatePlatformReadCache(t, contract.upstreamURI)
					var calls atomic.Int32
					controller, _ := newPlatformProbeController(t, func(w http.ResponseWriter, r *http.Request) {
						calls.Add(1)
						w.WriteHeader(failure.upstreamStatus)
						_, _ = fmt.Fprint(w, failure.responseJSON)
					})
					envelope := servePlatformRead(t, controller, contract, failure.status)
					if calls.Load() != failure.calls {
						t.Errorf("上游调用次数为 %d，期望 %d", calls.Load(), failure.calls)
					}
					if envelope["code"] != failure.code {
						t.Errorf("错误码为 %v，期望 %s", envelope["code"], failure.code)
					}
					message, _ := envelope["message"].(string)
					if !strings.Contains(message, failure.reason) || strings.Contains(message, "获取成功") {
						t.Errorf("失败原因为 %q，期望包含 %q", message, failure.reason)
					}
					if envelope["data"] != nil {
						t.Errorf("失败响应携带了成功数据：%#v", envelope["data"])
					}
				})
			}
		})
	}
}
