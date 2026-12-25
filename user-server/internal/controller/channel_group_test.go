package controller

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/repository"
	"hivemtk-user/internal/service"

	"github.com/gin-gonic/gin"
)

func TestChannelGroupControllerListsOptionsAndReadsGroup(t *testing.T) {
	gin.SetMode(gin.TestMode)
	database := testutil.NewTestDB(t, &model.ChannelGroup{}, &model.ChannelAccount{})
	groups := []model.ChannelGroup{
		{TenantID: 0, Code: "sagex", Name: "SageX", Enabled: true, SortOrder: 2},
		{TenantID: 0, Code: "telegram", Name: "Telegram", Enabled: true, SortOrder: 1},
	}
	for i := range groups {
		if err := database.WithContext(t.Context()).Create(&groups[i]).Error; err != nil {
			t.Fatalf("seed group %d: %v", i, err)
		}
	}
	groupRepo := repository.NewChannelGroupRepositoryWithDB(database)
	svc := service.NewChannelGroupServiceWithDeps(groupRepo, repository.NewChannelGroupStateRepositoryWithDB(database))
	controller := NewChannelGroupController(svc)
	router := gin.New()
	router.Use(func(ctx *gin.Context) {
		ctx.Request = ctx.Request.WithContext(tenant.WithTenantID(ctx.Request.Context(), 7))
		ctx.Next()
	})
	router.GET("/api/channel-groups", controller.List)
	router.GET("/api/channel-groups/options", controller.Options)
	router.GET("/api/channel-groups/:group_code", controller.Get)

	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/api/channel-groups/options", nil))
	var listResponse struct {
		Code int `json:"code"`
		Data struct {
			List []struct {
				GroupCode string `json:"group_code"`
			} `json:"list"`
			Total int64 `json:"total"`
		} `json:"data"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &listResponse); err != nil || recorder.Code != http.StatusOK || listResponse.Code != 0 || listResponse.Data.Total != 2 || listResponse.Data.List[0].GroupCode != "telegram" {
		t.Fatalf("options response=%s err=%v", recorder.Body.String(), err)
	}
	recorder = httptest.NewRecorder()
	router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/api/channel-groups/sagex", nil))
	var detailResponse struct {
		Code int `json:"code"`
		Data struct {
			GroupCode string `json:"group_code"`
			Name      string `json:"name"`
		} `json:"data"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &detailResponse); err != nil || recorder.Code != http.StatusOK || detailResponse.Data.GroupCode != "sagex" || detailResponse.Data.Name != "SageX" {
		t.Fatalf("detail response=%s err=%v", recorder.Body.String(), err)
	}
	recorder = httptest.NewRecorder()
	router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/api/channel-groups/missing", nil))
	if recorder.Code != http.StatusNotFound {
		t.Fatalf("missing group status=%d body=%s", recorder.Code, recorder.Body.String())
	}
}

func TestChannelGroupControllerGovernanceEndpoints(t *testing.T) {
	gin.SetMode(gin.TestMode)
	database := testutil.NewTestDB(t, &model.ChannelGroup{}, &model.ChannelAccount{}, &model.SystemConfigKV{})
	t.Cleanup(func() {
		_ = database.WithContext(tenant.WithSystemScope(context.Background())).
			Where("key LIKE ?", "channel_group_enabled:%").Delete(&model.SystemConfigKV{}).Error
	})
	group := model.ChannelGroup{TenantID: 0, Code: "sagex", Name: "SageX", Enabled: true, SortOrder: 1}
	if err := database.WithContext(t.Context()).Create(&group).Error; err != nil {
		t.Fatalf("seed group: %v", err)
	}
	groupRepo := repository.NewChannelGroupRepositoryWithDB(database)
	svc := service.NewChannelGroupServiceWithDeps(groupRepo, repository.NewChannelGroupStateRepositoryWithDB(database))
	controller := NewChannelGroupController(svc)
	router := gin.New()
	router.Use(func(ctx *gin.Context) {
		ctx.Request = ctx.Request.WithContext(tenant.WithTenantID(ctx.Request.Context(), 7))
		ctx.Next()
	})
	router.GET("/api/channel-groups", controller.List)
	router.GET("/api/channel-groups/options", controller.Options)
	router.GET("/api/channel-groups/:group_code", controller.Get)
	router.PUT("/api/channel-groups/:group_code/tenant-enabled", controller.SetTenantEnabled)
	router.POST("/api/channel-groups", controller.Create)
	router.PUT("/api/channel-groups/:group_code", controller.Update)
	router.DELETE("/api/channel-groups/:group_code", controller.Delete)

	call := func(method, path, body string, wantStatus int) string {
		t.Helper()
		request := httptest.NewRequest(method, path, strings.NewReader(body))
		request.Header.Set("Content-Type", "application/json")
		recorder := httptest.NewRecorder()
		router.ServeHTTP(recorder, request)
		if recorder.Code != wantStatus {
			t.Fatalf("%s %s status=%d want=%d body=%s", method, path, recorder.Code, wantStatus, recorder.Body.String())
		}
		return recorder.Body.String()
	}
	call(http.MethodPut, "/api/channel-groups/sagex/tenant-enabled", `{"enabled":false}`, http.StatusOK)
	var detail struct {
		Code int `json:"code"`
		Data struct {
			Enabled bool `json:"enabled"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(call(http.MethodGet, "/api/channel-groups/sagex", "", http.StatusOK)), &detail); err != nil || detail.Data.Enabled {
		t.Fatalf("tenant disabled detail=%+v err=%v", detail, err)
	}
	call(http.MethodPut, "/api/channel-groups/sagex/tenant-enabled", `{"enabled":true}`, http.StatusOK)
	created := call(http.MethodPost, "/api/channel-groups", `{"group_code":"shop_custom","name":"自定义","capabilities":{"custom_cap":true}}`, http.StatusOK)
	if !strings.Contains(created, `"group_code":"shop_custom"`) {
		t.Fatalf("create response=%s", created)
	}
	call(http.MethodPost, "/api/channel-groups", `{"group_code":"shop_custom","name":"重复"}`, http.StatusConflict)
	call(http.MethodPost, "/api/channel-groups", `{}`, http.StatusBadRequest)
	call(http.MethodPut, "/api/channel-groups/shop_custom", `{"name":"自定义二","capabilities":{"custom_cap":false}}`, http.StatusOK)
	call(http.MethodPut, "/api/channel-groups/missing", `{"name":"不存在"}`, http.StatusNotFound)
	if err := database.WithContext(t.Context()).Create(&model.ChannelAccount{
		TenantID: 7, GroupCode: "shop_custom", Name: "custom account", IdentifyCode: "cid_custom_ctrl", Status: 1, DataScope: "{}",
	}).Error; err != nil {
		t.Fatalf("seed custom account: %v", err)
	}
	call(http.MethodDelete, "/api/channel-groups/shop_custom", "", http.StatusConflict)
	call(http.MethodDelete, "/api/channel-groups/sagex", "", http.StatusBadRequest)
	call(http.MethodPost, "/api/channel-groups", `{"group_code":"unused_custom","name":"未使用"}`, http.StatusOK)
	call(http.MethodDelete, "/api/channel-groups/unused_custom", "", http.StatusOK)
	call(http.MethodDelete, "/api/channel-groups/missing", "", http.StatusNotFound)
}
