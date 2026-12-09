package controller

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"hivemtk-user/internal/dto"
	"hivemtk-user/internal/middleware"
	"hivemtk-user/internal/pkg/edition"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/service"

	"github.com/gin-gonic/gin"
)

type fakeTenantEditionService struct {
	local       string
	hasLocal    bool
	localErr    error
	savedValue  string
	savedTenant uint
	resetCalls  int
}

func (f *fakeTenantEditionService) Resolve(context.Context) (string, bool) {
	return f.local, f.hasLocal
}

func (f *fakeTenantEditionService) Local(context.Context, uint) (string, bool, error) {
	return f.local, f.hasLocal, f.localErr
}

func (f *fakeTenantEditionService) Save(_ context.Context, tenantID uint, versionType string, _ uint) error {
	f.savedTenant = tenantID
	f.savedValue = versionType
	return nil
}

func (f *fakeTenantEditionService) Reset(context.Context, uint) error {
	f.resetCalls++
	return nil
}

func (f *fakeTenantEditionService) Invalidate(uint) {}

func channelEditionEngine(role string, withTenant bool, svc service.TenantEditionService) *gin.Engine {
	gin.SetMode(gin.TestMode)
	ctrl := NewChannelEditionController(svc)
	r := gin.New()
	api := r.Group("/api", func(c *gin.Context) {
		if role != "" {
			c.Set("role", role)
		}
		if withTenant {
			c.Request = c.Request.WithContext(tenant.WithTenantID(c.Request.Context(), 5))
		}
		c.Next()
	})
	api.GET("/channels/edition", ctrl.Get)
	admin := api.Group("/channels", middleware.AdminAuthMiddleware())
	admin.PUT("/edition", ctrl.Update)
	admin.DELETE("/edition", ctrl.Reset)
	return r
}

func doChannelEditionRequest(engine *gin.Engine, method, path, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	engine.ServeHTTP(rec, req)
	return rec
}

func decodeChannelEditionStatus(t *testing.T, rec *httptest.ResponseRecorder) dto.ChannelEditionStatus {
	t.Helper()
	var envelope struct {
		Data dto.ChannelEditionStatus `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &envelope); err != nil {
		t.Fatalf("解析响应失败: %v body=%s", err, rec.Body.String())
	}
	return envelope.Data
}

func restoreEditionForControllerTest(t *testing.T) {
	t.Helper()
	previous := edition.Current()
	previousConfirmed := edition.Confirmed()
	t.Cleanup(func() {
		edition.ResetForTest(previous)
		if !previousConfirmed {
			edition.ResetUnconfirmedForTest()
		}
	})
}

func TestChannelEditionControllerGetRequiresTenant(t *testing.T) {
	svc := &fakeTenantEditionService{}
	rec := doChannelEditionRequest(channelEditionEngine("admin", false, svc), http.MethodGet, "/api/channels/edition", "")
	if rec.Code != http.StatusForbidden {
		t.Fatalf("缺租户应 403，实际 %d body=%s", rec.Code, rec.Body.String())
	}
}

func TestChannelEditionControllerGetReportsEffectiveAndSource(t *testing.T) {
	restoreEditionForControllerTest(t)
	edition.SetCurrent(edition.TypeCustom)
	svc := &fakeTenantEditionService{local: edition.TypeOpensource, hasLocal: true}

	rec := doChannelEditionRequest(channelEditionEngine("agent", true, svc), http.MethodGet, "/api/channels/edition", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("读版本类型应 200，实际 %d", rec.Code)
	}
	status := decodeChannelEditionStatus(t, rec)
	if status.Effective != edition.TypeOpensource || status.Source != edition.SourceLocal {
		t.Fatalf("本地设置应生效: %+v", status)
	}
	if status.Heartbeat != edition.TypeCustom || !status.HeartbeatConfirmed {
		t.Fatalf("应同时返回心跳默认值: %+v", status)
	}
	if len(status.Options) != 2 {
		t.Fatalf("应返回两个可选项: %+v", status.Options)
	}
}

func TestChannelEditionControllerGetFallsBackToHeartbeat(t *testing.T) {
	restoreEditionForControllerTest(t)
	edition.SetCurrent(edition.TypeCustom)
	svc := &fakeTenantEditionService{}

	status := decodeChannelEditionStatus(t, doChannelEditionRequest(channelEditionEngine("agent", true, svc), http.MethodGet, "/api/channels/edition", ""))
	if status.Effective != edition.TypeCustom || status.Source != edition.SourceHeartbeat || status.HasLocal {
		t.Fatalf("无本地设置应显示心跳默认: %+v", status)
	}
}

func TestChannelEditionControllerUpdateRequiresAdmin(t *testing.T) {
	for _, tc := range []struct {
		name string
		role string
		want int
	}{
		{name: "匿名", role: "", want: http.StatusUnauthorized},
		{name: "非管理员", role: "agent", want: http.StatusForbidden},
	} {
		t.Run(tc.name, func(t *testing.T) {
			svc := &fakeTenantEditionService{}
			rec := doChannelEditionRequest(channelEditionEngine(tc.role, true, svc), http.MethodPut, "/api/channels/edition", `{"version_type":"custom"}`)
			if rec.Code != tc.want {
				t.Fatalf("%s 应 %d，实际 %d", tc.name, tc.want, rec.Code)
			}
			if svc.savedValue != "" {
				t.Fatalf("%s 不得落库写入", tc.name)
			}
		})
	}
}

func TestChannelEditionControllerUpdateAdmin(t *testing.T) {
	restoreEditionForControllerTest(t)
	edition.SetCurrent(edition.TypeOpensource)
	svc := &fakeTenantEditionService{}

	rec := doChannelEditionRequest(channelEditionEngine("admin", true, svc), http.MethodPut, "/api/channels/edition", `{"version_type":"custom"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("管理员保存应 200，实际 %d body=%s", rec.Code, rec.Body.String())
	}
	if svc.savedTenant != 5 || svc.savedValue != edition.TypeCustom {
		t.Fatalf("保存参数错误: tenant=%d value=%s", svc.savedTenant, svc.savedValue)
	}
}

func TestChannelEditionControllerUpdateRejectsBadBody(t *testing.T) {
	svc := &fakeTenantEditionService{}
	rec := doChannelEditionRequest(channelEditionEngine("admin", true, svc), http.MethodPut, "/api/channels/edition", `{}`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("缺 version_type 应 400，实际 %d", rec.Code)
	}
	if svc.savedValue != "" {
		t.Fatal("非法入参不得落库")
	}
}

func TestChannelEditionControllerResetAdmin(t *testing.T) {
	restoreEditionForControllerTest(t)
	edition.SetCurrent(edition.TypeCustom)
	svc := &fakeTenantEditionService{}

	rec := doChannelEditionRequest(channelEditionEngine("admin", true, svc), http.MethodDelete, "/api/channels/edition", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("管理员重置应 200，实际 %d body=%s", rec.Code, rec.Body.String())
	}
	if svc.resetCalls != 1 {
		t.Fatalf("应调用一次重置，实际 %d", svc.resetCalls)
	}
}
