package router

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"hivemtk-user/internal/model"
	dbutil "hivemtk-user/internal/pkg/db"
	"hivemtk-user/internal/pkg/edition"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
)

func TestChannelGroupGovernanceRoutesRequireAdminAndKeepLegacyToggle(t *testing.T) {
	database := testutil.NewTestDB(t, &model.ChannelGroup{}, &model.ChannelAccount{}, &model.SystemConfigKV{})
	previous := dbutil.GetDB()
	dbutil.SetTestDB(database)
	t.Cleanup(func() {
		_ = database.WithContext(tenant.WithSystemScope(context.Background())).
			Where("key LIKE ?", "channel_group_enabled:%").Delete(&model.SystemConfigKV{}).Error
		dbutil.SetTestDB(previous)
	})
	group := model.ChannelGroup{TenantID: 0, Code: "sagex", Name: "SageX", Enabled: true}
	if err := database.WithContext(t.Context()).Create(&group).Error; err != nil {
		t.Fatalf("seed group: %v", err)
	}
	engine := gin.New()
	role := "staff"
	api := engine.Group("/api", func(ctx *gin.Context) {
		ctx.Set("role", role)
		ctx.Set("user_id", uint(9))
		ctx.Next()
	})
	setupChannelRoutes(api)
	call := func(method, path, body string, wantStatus int) string {
		t.Helper()
		request := httptest.NewRequest(method, "/api"+path, strings.NewReader(body))
		request.Header.Set("Content-Type", "application/json")
		ctx := edition.WithContext(tenant.WithTenantID(request.Context(), 7), edition.TypeCustom)
		response := httptest.NewRecorder()
		engine.ServeHTTP(response, request.WithContext(ctx))
		if response.Code != wantStatus {
			t.Fatalf("%s %s status=%d want=%d body=%s", method, path, response.Code, wantStatus, response.Body.String())
		}
		return response.Body.String()
	}
	role = "staff"
	call(http.MethodGet, "/channel-groups", "", http.StatusOK)
	call(http.MethodPut, "/channel-groups/sagex/tenant-enabled", `{"enabled":false}`, http.StatusForbidden)
	call(http.MethodPut, "/channels/"+strconv.FormatUint(uint64(group.ID), 10)+"/tenant-enabled", `{"enabled":false}`, http.StatusForbidden)
	call(http.MethodPost, "/channel-groups", `{"group_code":"shop_custom","name":"自定义"}`, http.StatusForbidden)
	call(http.MethodPut, "/channel-groups/sagex", `{"name":"SageX"}`, http.StatusForbidden)
	call(http.MethodDelete, "/channel-groups/sagex", "", http.StatusForbidden)
	role = "admin"
	call(http.MethodPut, "/channel-groups/sagex/tenant-enabled", `{"enabled":false}`, http.StatusOK)
	var state model.SystemConfigKV
	if err := database.WithContext(t.Context()).Where("tenant_id = ? AND key = ?", 7, "channel_group_enabled:sagex").Take(&state).Error; err != nil || state.Value != "0" {
		t.Fatalf("tenant group state=%+v err=%v", state, err)
	}
	call(http.MethodPut, "/channels/"+strconv.FormatUint(uint64(group.ID), 10)+"/tenant-enabled", `{"enabled":true}`, http.StatusOK)
	if err := database.WithContext(t.Context()).Where("tenant_id = ? AND key = ?", 7, "channel_group_enabled:sagex").Take(&state).Error; err != nil || state.Value != "1" {
		t.Fatalf("legacy toggle state=%+v err=%v", state, err)
	}
	created := call(http.MethodPost, "/channel-groups", `{"group_code":"shop_custom","name":"自定义"}`, http.StatusOK)
	var createResponse struct {
		Data struct {
			GroupCode string `json:"group_code"`
			Name      string `json:"name"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(created), &createResponse); err != nil || createResponse.Data.GroupCode != "shop_custom" {
		t.Fatalf("create response=%s err=%v", created, err)
	}
	call(http.MethodPut, "/channel-groups/shop_custom", `{"name":"自定义二"}`, http.StatusOK)
	call(http.MethodPut, "/channel-groups", `{"group_code":"shop_custom","name":"自定义三"}`, http.StatusOK)
	call(http.MethodDelete, "/channel-groups/shop_custom", "", http.StatusOK)
}
