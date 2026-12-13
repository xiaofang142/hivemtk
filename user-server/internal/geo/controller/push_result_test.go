package controller

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"hivemtk-user/internal/geo/model"
	"hivemtk-user/internal/geo/service"

	"github.com/gin-gonic/gin"
)

type mixedPushResults struct{ *service.PushService }

func (mixedPushResults) ValidatePlatforms(context.Context, []string) error { return nil }

func (mixedPushResults) PushManual(_ context.Context, urls, platforms []string) ([]*model.GeoPushRecord, error) {
	return []*model.GeoPushRecord{
		{Platform: platforms[0], URL: urls[0], SuccessCount: 1},
		{Platform: platforms[1], URL: urls[0], FailCount: 1, ErrorMsg: "provider details"},
	}, errors.New("provider details")
}

func TestManualPushReturnsOnlyPublicOutcomesOnPartialFailure(t *testing.T) {
	writer := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(writer)
	ctx.Request = httptest.NewRequest(http.MethodPost, "/api/geo/push/urls", strings.NewReader(`{"urls":["https://news.example.test/"],"platforms":["google","indexnow"]}`))
	ctx.Request.Header.Set("Content-Type", "application/json")
	controller := &PushController{svc: mixedPushResults{}}
	controller.PushURLs(ctx)
	var result struct {
		Data struct {
			Records []model.GeoPushRecord `json:"records"`
		} `json:"data"`
	}
	if err := json.Unmarshal(writer.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	records := result.Data.Records
	if writer.Code != http.StatusServiceUnavailable || len(records) != 2 || records[0].SuccessCount != 1 ||
		records[1].FailCount != 1 || records[1].Platform != "indexnow" || records[1].URL != "https://news.example.test/" ||
		strings.Contains(writer.Body.String(), "provider details") || strings.Contains(writer.Body.String(), "tenant_id") {
		t.Fatalf("推送结果不符 %d %s", writer.Code, writer.Body.String())
	}
}
