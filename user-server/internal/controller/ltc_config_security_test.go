package controller

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/db"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/service"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

func TestLTCConfigResponses_KeepStatusWithoutStorageDetails(t *testing.T) {
	for _, tc := range []struct {
		name         string
		method       string
		queryFailure bool
		auditFailure bool
	}{
		{name: "degraded_read", method: http.MethodGet, queryFailure: true},
		{name: "audit_failure", method: http.MethodPut, auditFailure: true},
		{name: "healthy_save", method: http.MethodPut},
	} {
		t.Run(tc.name, func(t *testing.T) {
			oldMode := tenant.CurrentMode()
			tenant.SetMode(tenant.ModeOff)
			t.Cleanup(func() { tenant.SetMode(oldMode) })
			oldDB := db.GetDB()
			database := testutil.NewTestDB(t, &model.SystemConfigKV{}, &model.OperationLog{})
			db.SetTestDB(database)
			t.Cleanup(func() { db.SetTestDB(oldDB) })
			const privateDetail = "ltc-private-storage-detail password=private-value SQLSTATE 08006"
			if tc.queryFailure {
				if err := database.Callback().Query().Before("gorm:query").Register("ltc_read_failure", func(tx *gorm.DB) {
					if tx.Statement.Table == "system_config_kv" {
						tx.AddError(errors.New(privateDetail))
					}
				}); err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { database.Callback().Query().Remove("ltc_read_failure") })
			}
			if tc.auditFailure {
				if err := database.Callback().Create().Before("gorm:create").Register("ltc_audit_failure", func(tx *gorm.DB) {
					if tx.Statement.Table == "operation_logs" {
						tx.AddError(errors.New(privateDetail))
					}
				}); err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { database.Callback().Create().Remove("ltc_audit_failure") })
			}
			oldService := service.GlobalLTCConfig()
			service.SetGlobalLTCConfig(service.NewLTCConfigService())
			t.Cleanup(func() { service.SetGlobalLTCConfig(oldService) })
			gin.SetMode(gin.TestMode)
			engine := gin.New()
			controller := NewLTCConfigController()
			engine.GET("/config", controller.Get)
			engine.PUT("/config", controller.Put)
			payload := `{"enabled":true,"stages_enabled":{"quote":true},"thresholds":{"lead_score":75,"confidence":0.7,"discount_percent":20,"win_probability":0.4}}`
			req := httptest.NewRequest(tc.method, "/config", strings.NewReader(payload))
			req = req.WithContext(tenant.ContextWithDefault(context.Background()))
			recorder := httptest.NewRecorder()
			engine.ServeHTTP(recorder, req)
			if recorder.Code != http.StatusOK {
				t.Fatalf("status=%d body=%s", recorder.Code, recorder.Body.String())
			}
			if strings.Contains(recorder.Body.String(), "private-value") || strings.Contains(recorder.Body.String(), "SQLSTATE") {
				t.Errorf("响应泄露存储错误: %s", recorder.Body.String())
			}
			var envelope struct {
				Data map[string]any `json:"data"`
			}
			if err := json.Unmarshal(recorder.Body.Bytes(), &envelope); err != nil {
				t.Fatal(err)
			}
			data := envelope.Data
			if tc.queryFailure {
				if data["degraded"] != true || data["enabled"] != false || !strings.Contains(data["degrade_reason"].(string), "服务日志") {
					t.Errorf("读取降级状态不完整: %+v", data)
				}
				return
			}
			if data["persisted"] != true || data["audit_written"] != !tc.auditFailure {
				t.Errorf("配置写入和审计状态失真: %+v", data)
			}
			if tc.auditFailure && !strings.Contains(data["audit_error"].(string), "服务日志") {
				t.Errorf("缺少审计失败提示: %+v", data)
			}
			if !tc.auditFailure && data["audit_error"] != nil {
				t.Errorf("正常写入不应出现审计错误: %+v", data)
			}
		})
	}
}
