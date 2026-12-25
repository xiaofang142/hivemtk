package controller

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/edition"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/service"

	"github.com/gin-gonic/gin"
)

type channelIDListResponse struct {
	Code int `json:"code"`
	Data struct {
		List []struct {
			ID        uint   `json:"id"`
			ChannelID uint   `json:"channel_id"`
			GroupCode string `json:"group_code"`
			AccountID uint   `json:"account_id"`
		} `json:"list"`
		Total int64 `json:"total"`
	} `json:"data"`
}

type channelIDItemResponse struct {
	Code int `json:"code"`
	Data struct {
		ID        uint   `json:"id"`
		ChannelID uint   `json:"channel_id"`
		GroupCode string `json:"group_code"`
	} `json:"data"`
}

func TestChannelAccountAndIdentifyResponsesExposeChannelGroupID(t *testing.T) {
	gin.SetMode(gin.TestMode)
	database := testutil.NewTestDB(t, &model.ChannelGroup{}, &model.ChannelAccount{}, &model.SystemUser{})
	groups := []model.ChannelGroup{
		{TenantID: 0, Code: "sagex", Name: "SageX", Enabled: true, SortOrder: 1},
		{TenantID: 0, Code: "wechat_official", Name: "微信公众号", Enabled: true, SortOrder: 2},
		{TenantID: 0, Code: "custom", Name: "Custom", Enabled: true, SortOrder: 3},
	}
	for i := range groups {
		if err := database.WithContext(context.Background()).Create(&groups[i]).Error; err != nil {
			t.Fatalf("seed group %d: %v", i, err)
		}
	}
	groupID := map[string]uint{}
	for _, group := range groups {
		groupID[group.Code] = group.ID
	}
	admin := model.SystemUser{
		TenantID: 7, ID: 990001, Username: "p0-channel-admin", Password: "unused",
		Role: model.SystemUserRoleAdmin, DataScope: "all", Status: 1, Enabled: true,
	}
	if err := database.WithContext(context.Background()).Create(&admin).Error; err != nil {
		t.Fatalf("seed admin: %v", err)
	}
	accounts := []model.ChannelAccount{
		{TenantID: 7, GroupCode: "sagex", Name: "账号A", IdentifyCode: "cid_p0_a", Status: 1, DataScope: "{}", OwnerUserIDs: model.JSONStrings{}},
		{TenantID: 7, GroupCode: "wechat_official", Name: "账号B", IdentifyCode: "cid_p0_b", Status: 1, DataScope: "{}", OwnerUserIDs: model.JSONStrings{}},
	}
	for i := range accounts {
		if err := database.WithContext(context.Background()).Create(&accounts[i]).Error; err != nil {
			t.Fatalf("seed account %d: %v", i, err)
		}
	}
	router := gin.New()
	router.Use(func(ctx *gin.Context) {
		requestContext := edition.WithContext(tenant.WithTenantID(ctx.Request.Context(), 7), edition.TypeCustom)
		ctx.Request = ctx.Request.WithContext(requestContext)
		ctx.Set("role", "admin")
		ctx.Set("user_id", uint(990001))
		ctx.Next()
	})
	accountCtl := NewChannelAccountController(service.NewChannelAccountService())
	opsCtl := NewChannelOperationsController()
	identifyCtl := NewChannelIdentifyCodeController(service.NewChannelIdentifyService())
	router.GET("/api/channel-accounts", accountCtl.List)
	router.GET("/api/channel-accounts/options", accountCtl.Options)
	router.GET("/api/channel-accounts/managed", opsCtl.ManagedList)
	router.GET("/api/channel-accounts/:id", accountCtl.Get)
	router.PUT("/api/channel-accounts/:id", accountCtl.Update)
	router.GET("/api/identify-codes", identifyCtl.List)
	router.POST("/api/identify-codes/:channel_id/rotate-for-account", identifyCtl.RotateForAccount)

	get := func(path string) *httptest.ResponseRecorder {
		recorder := httptest.NewRecorder()
		router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, path, nil))
		return recorder
	}
	for _, path := range []string{"/api/channel-accounts", "/api/channel-accounts/options", "/api/channel-accounts/managed"} {
		recorder := get(path)
		var body channelIDListResponse
		if err := json.Unmarshal(recorder.Body.Bytes(), &body); err != nil || recorder.Code != http.StatusOK || body.Code != 0 {
			t.Fatalf("%s response=%s err=%v", path, recorder.Body.String(), err)
		}
		if len(body.Data.List) != 2 || body.Data.Total != 2 {
			t.Fatalf("%s list=%+v total=%d", path, body.Data.List, body.Data.Total)
		}
		for _, row := range body.Data.List {
			if row.ChannelID == 0 || row.ChannelID != groupID[row.GroupCode] {
				t.Fatalf("%s row channel_id=%d want=%d row=%+v", path, row.ChannelID, groupID[row.GroupCode], row)
			}
		}
	}
	recorder := get("/api/channel-accounts/" + strconv.FormatUint(uint64(accounts[1].ID), 10))
	var detail channelIDItemResponse
	if err := json.Unmarshal(recorder.Body.Bytes(), &detail); err != nil || recorder.Code != http.StatusOK || detail.Code != 0 || detail.Data.ChannelID != groupID["wechat_official"] || detail.Data.GroupCode != "wechat_official" {
		t.Fatalf("detail response=%s err=%v", recorder.Body.String(), err)
	}
	identifyRecorder := get("/api/identify-codes")
	var identifyList channelIDListResponse
	if err := json.Unmarshal(identifyRecorder.Body.Bytes(), &identifyList); err != nil || identifyRecorder.Code != http.StatusOK || identifyList.Code != 0 || len(identifyList.Data.List) != 2 {
		t.Fatalf("identify list response=%s err=%v", identifyRecorder.Body.String(), err)
	}
	for _, row := range identifyList.Data.List {
		if row.ChannelID == 0 || row.ChannelID != groupID[row.GroupCode] || row.AccountID == 0 {
			t.Fatalf("identify row=%+v want channel_id=%d", row, groupID[row.GroupCode])
		}
	}
	rotatePath := "/api/identify-codes/" + strconv.FormatUint(uint64(groupID["sagex"]), 10) + "/rotate-for-account?account_id=" + strconv.FormatUint(uint64(accounts[0].ID), 10)
	rotateRecorder := httptest.NewRecorder()
	router.ServeHTTP(rotateRecorder, httptest.NewRequest(http.MethodPost, rotatePath, nil))
	var rotated channelIDItemResponse
	if err := json.Unmarshal(rotateRecorder.Body.Bytes(), &rotated); err != nil || rotateRecorder.Code != http.StatusOK || rotated.Code != 0 || rotated.Data.ChannelID != groupID["sagex"] || rotated.Data.GroupCode != "sagex" {
		t.Fatalf("rotate response=%s err=%v", rotateRecorder.Body.String(), err)
	}
	updateBody := bytes.NewBufferString(`{"group_code":"custom","name":"账号A迁移"}`)
	updateRecorder := httptest.NewRecorder()
	updateRequest := httptest.NewRequest(http.MethodPut, "/api/channel-accounts/"+strconv.FormatUint(uint64(accounts[0].ID), 10), updateBody)
	updateRequest.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(updateRecorder, updateRequest)
	if updateRecorder.Code != http.StatusOK {
		t.Fatalf("update response=%s", updateRecorder.Body.String())
	}
	recorder = get("/api/channel-accounts/" + strconv.FormatUint(uint64(accounts[0].ID), 10))
	if err := json.Unmarshal(recorder.Body.Bytes(), &detail); err != nil || recorder.Code != http.StatusOK || detail.Data.ChannelID != groupID["custom"] || detail.Data.GroupCode != "custom" {
		t.Fatalf("updated detail response=%s err=%v", recorder.Body.String(), err)
	}
}
