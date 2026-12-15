package controller

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"hivemtk-user/internal/dto"
	"hivemtk-user/internal/pkg/edition"
	"hivemtk-user/internal/pkg/tenant"

	"github.com/gin-gonic/gin"
)

func TestChannelEditionControllerPlatformOnly(t *testing.T) {
	controller := ChannelEditionController{}
	router := gin.New()
	router.Use(func(ctx *gin.Context) {
		ctx.Request = ctx.Request.WithContext(tenant.WithTenantID(ctx.Request.Context(), 18))
		ctx.Set("role", "admin")
		ctx.Set("user_id", uint(5))
	})
	const path = "/api/channels/edition"
	router.GET(path, controller.Get)
	router.PUT(path, controller.RejectWrite)
	router.DELETE(path, controller.RejectWrite)
	for _, method := range []string{http.MethodPut, http.MethodDelete} {
		t.Run(method, func(t *testing.T) {
			recorder := httptest.NewRecorder()
			req := httptest.NewRequest(method, path, strings.NewReader(`{"version_type":"custom"}`))
			req.Header.Set("Content-Type", "application/json")
			router.ServeHTTP(recorder, req)
			if recorder.Code != http.StatusForbidden {
				t.Fatalf("租户管理员不能修改版本: %d %s", recorder.Code, recorder.Body.String())
			}
		})
	}
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, path, nil))
	var envelope struct {
		Code   int                      `json:"code"`
		Status dto.ChannelEditionStatus `json:"data"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &envelope); err != nil || envelope.Code != 0 || envelope.Status.Effective != edition.Current() || envelope.Status.HasLocal {
		t.Fatalf("只读版本应跟随平台: %s, %v", recorder.Body.String(), err)
	}
}
