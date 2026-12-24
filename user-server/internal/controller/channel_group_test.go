package controller

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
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
	database := testutil.NewTestDB(t, &model.ChannelGroup{}, &model.Channel{}, &model.ChannelAccount{})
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
	channelRepo := repository.NewChannelRepositoryWithDB(database)
	accountRepo := repository.NewChannelAccountRepositoryWithDB(database)
	svc := service.NewChannelGroupServiceWithDeps(groupRepo, service.NewChannelMasterServiceWithDeps(channelRepo, accountRepo))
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
