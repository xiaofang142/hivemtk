package app

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"hivemtk-user/internal/controller"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/repository"
	"hivemtk-user/internal/service"

	"github.com/gin-gonic/gin"
)

// S124-01 回归：internal_language / target_language 必须经管理端 HTTP 落库并可读回。
//
// 背景：aiAgent/Edit.vue 采集「内部语言 / 目标语言」并在保存后逐字段回读校验
// （matchesAgentData）。服务端任一环节漏掉字段，页面都会报「保存未确认」，
// 把一次成功的写入呈现成失败，用户重试只会重发同一份注定不通过的 payload。
//
// 与 agent_mode_persistence_test.go 的分工：那份钉的是模式（创建默认值、冷服务重载、
// 非法值拒绝）；这里钉语言字段的双向合同 —— 创建落库、显式清空、省略字段保留原值。
func TestAgentLanguagePersistence(t *testing.T) {
	database := testutil.NewTestDB(t, &model.AIAgent{})
	previousMode := tenant.CurrentMode()
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() { tenant.SetMode(previousMode) })
	ctx := tenant.WithTenantID(context.Background(), 1)

	repo := repository.NewAIAgentRepositoryWithDB(database)
	management := service.NewAIAgentServiceWithRepo(repo)

	router := gin.New()
	router.Use(func(c *gin.Context) {
		c.Request = c.Request.WithContext(ctx)
		// 写路由挂 RequireAdminMiddleware（S026-02）：管理端请求带 admin 角色。
		c.Set("role", "admin")
		c.Next()
	})
	controller.NewAIAgentControllerWithService(management).RegisterRoutes(router.Group("/api"))

	request := func(t *testing.T, method, path string, data any, wantStatus int) map[string]any {
		t.Helper()
		body, err := json.Marshal(data)
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest(method, path, bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		out := httptest.NewRecorder()
		router.ServeHTTP(out, req)
		if out.Code != wantStatus {
			t.Fatalf("%s %s status=%d want=%d body=%s", method, path, out.Code, wantStatus, out.Body.String())
		}
		var envelope map[string]any
		if err := json.Unmarshal(out.Body.Bytes(), &envelope); err != nil {
			t.Fatalf("%s %s 非 JSON 信封: %v", method, path, err)
		}
		dataMap, _ := envelope["data"].(map[string]any)
		return dataMap
	}

	created := request(t, http.MethodPost, "/api/ai-agents", map[string]any{
		"agent_code":        "lang-roundtrip",
		"name":              "语言往返",
		"persona":           "受控人设",
		"agent_mode":        "active",
		"internal_language": "en",
		"target_language":   "ja",
	}, http.StatusOK)
	id, ok := created["id"].(float64)
	if !ok || id == 0 {
		t.Fatalf("创建响应缺少 id: %v", created)
	}
	path := fmt.Sprintf("/api/ai-agents/%d", uint(id))

	// GET 必须原样回显三项（前端保存后就是拿这一份做逐字段校验）。
	got := request(t, http.MethodGet, path, nil, http.StatusOK)
	if got["internal_language"] != "en" || got["target_language"] != "ja" || got["agent_mode"] != "active" {
		t.Fatalf("创建后回读不一致: %v", got)
	}

	// 显式清空 target_language 是合法语义（跟随渠道/默认），不能被「空值跳过」吞掉。
	request(t, http.MethodPut, path, map[string]any{"target_language": ""}, http.StatusOK)
	got = request(t, http.MethodGet, path, nil, http.StatusOK)
	if got["target_language"] != "" {
		t.Fatalf("target_language 未被清空: %v", got)
	}
	if got["internal_language"] != "en" {
		t.Fatalf("只改 target_language 却动了 internal_language: %v", got)
	}

	// PATCH 语义：请求里没有的字段保持原值。
	request(t, http.MethodPut, path, map[string]any{"description": "省略语言字段"}, http.StatusOK)
	got = request(t, http.MethodGet, path, nil, http.StatusOK)
	if got["internal_language"] != "en" || got["target_language"] != "" {
		t.Fatalf("省略语言字段不应改写: %v", got)
	}

	// 非法模式仍然要在服务层拒绝（DTO 落了字段不等于放宽校验）。
	request(t, http.MethodPut, path, map[string]any{"agent_mode": "hybrid"}, http.StatusBadRequest)
	got = request(t, http.MethodGet, path, nil, http.StatusOK)
	if got["agent_mode"] != "active" {
		t.Fatalf("非法模式拒绝后状态被改写: %v", got)
	}
}
