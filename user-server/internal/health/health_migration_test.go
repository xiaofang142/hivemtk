package health_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"hivemtk-user/internal/health"
)

func okDBProbe() health.DBProbe {
	return func(ctx context.Context) (bool, error) { return true, nil }
}

func newHealthRouter() (*gin.Engine, *health.Handler) {
	gin.SetMode(gin.TestMode)
	h := health.New(nil, okDBProbe())
	r := gin.New()
	r.GET("/health", h.Check)
	r.GET("/readyz", h.Ready)
	return r, h
}

func serve(r *gin.Engine, path string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, path, nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

// F-S025-06：启动期迁移失败/超时后，补跑完成前 /health 与 /readyz 必须 503，
// 不能以「健康」姿态服务半迁移 schema。
func TestMigrationProblemFailsHealthAndReadiness(t *testing.T) {
	r, _ := newHealthRouter()
	t.Cleanup(health.ClearMigrationProblem)

	// 未上报时保持基线：两个探针均 200。
	if w := serve(r, "/health"); w.Code != http.StatusOK {
		t.Fatalf("基线 /health 应为 200，实际 %d: %s", w.Code, w.Body.String())
	}
	if w := serve(r, "/readyz"); w.Code != http.StatusOK {
		t.Fatalf("基线 /readyz 应为 200，实际 %d: %s", w.Code, w.Body.String())
	}

	// 错误原文带内网地址：既验证 fail-closed，也验证原文不外泄。
	health.ReportMigrationProblem(errors.New(
		"dial tcp 10.9.9.9:5432: connect: connection refused (migration v3.83.0 failed)"))
	if _, ok := health.MigrationProblem(); !ok {
		t.Fatal("ReportMigrationProblem 之后 MigrationProblem 应返回未完成状态")
	}

	w := serve(r, "/readyz")
	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("迁移未完成时 /readyz 必须 503，实际 %d: %s", w.Code, w.Body.String())
	}
	body := w.Body.String()
	if !strings.Contains(body, "migration incomplete") {
		t.Errorf("/readyz 应给出固定迁移降级类别，实际: %s", body)
	}
	if strings.Contains(body, "10.9.9.9") || strings.Contains(body, "connection refused") {
		t.Errorf("/readyz 泄露了内部错误原文: %s", body)
	}

	w = serve(r, "/health")
	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("迁移未完成时 /health 必须 503，实际 %d: %s", w.Code, w.Body.String())
	}
	body = w.Body.String()
	if !strings.Contains(body, `"migration"`) || !strings.Contains(body, `"incomplete"`) {
		t.Errorf("/health checks 应包含 migration=incomplete，实际: %s", body)
	}
	if strings.Contains(body, "10.9.9.9") || strings.Contains(body, "connection refused") {
		t.Errorf("/health 泄露了内部错误原文: %s", body)
	}

	// 后台补跑确认完成后解除降级。
	health.ClearMigrationProblem()
	if w := serve(r, "/health"); w.Code != http.StatusOK {
		t.Fatalf("清除迁移降级后 /health 应恢复 200，实际 %d: %s", w.Code, w.Body.String())
	}
	if w := serve(r, "/readyz"); w.Code != http.StatusOK {
		t.Fatalf("清除迁移降级后 /readyz 应恢复 200，实际 %d: %s", w.Code, w.Body.String())
	}
}
