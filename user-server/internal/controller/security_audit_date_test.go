package controller

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/pkg/utils/response"
	"hivemtk-user/internal/repository"
	"hivemtk-user/internal/service"

	"github.com/gin-gonic/gin"
)

func TestSecurityAuditDates_RejectInvalidQueries(t *testing.T) {
	for _, pagination := range []string{"", "&mode=keyset"} {
		for _, query := range []string{
			"start_date=2026-02-30",
			"end_date=2026-13-01",
			"start_date=2026-12-02&end_date=2026-12-01",
			"start_date=2026-2-01",
			"end_date=2026-12-01T00:00:00Z",
			"start_date=0000-01-01",
		} {
			t.Run(query+pagination, func(t *testing.T) {
				controller := NewSecurityAuditController(service.NewSecurityAuditService(nil))
				router := gin.New()
				router.Use(gin.Recovery())
				router.GET("/audits", controller.ListSecurityAudits)
				recorder := httptest.NewRecorder()
				router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/audits?"+query+pagination, nil))
				if recorder.Code != http.StatusBadRequest {
					t.Fatalf("非法日期应在读取仓储前返回 400，实际 %d", recorder.Code)
				}
				var body struct {
					Message string `json:"message"`
				}
				if err := json.Unmarshal(recorder.Body.Bytes(), &body); err != nil {
					t.Fatalf("解析参数错误响应失败: %v", err)
				}
				if body.Message != response.ErrInvalidParams {
					t.Fatalf("参数错误文案应为 %q，实际 %q", response.ErrInvalidParams, body.Message)
				}
			})
		}
	}
}

func TestSecurityAuditDates_ListBoundaryAndPagination(t *testing.T) {
	previousMode := tenant.CurrentMode()
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() { tenant.SetMode(previousMode) })
	database := testutil.NewTestDB(t, &model.SecurityAudit{})
	ctx := tenant.WithTenantID(context.Background(), 741)
	start, err := time.Parse(time.RFC3339, "2026-12-01T00:00:00+08:00")
	if err != nil {
		t.Fatal(err)
	}
	for index, startedAt := range []time.Time{
		start.Add(-time.Microsecond), start, start.Add(7 * time.Hour), start.AddDate(0, 0, 1).Add(-time.Microsecond), start.AddDate(0, 0, 1),
	} {
		audit := model.SecurityAudit{AuditName: "日期边界", StartedAt: startedAt, CreatedAt: start.AddDate(0, 0, 10).Add(time.Duration(index) * time.Minute)}
		if err := database.WithContext(ctx).Create(&audit).Error; err != nil {
			t.Fatalf("写入边界记录失败: %v", err)
		}
	}
	if err := database.WithContext(tenant.WithTenantID(context.Background(), 742)).Create(&model.SecurityAudit{AuditName: "其他租户", StartedAt: start, CreatedAt: start}).Error; err != nil {
		t.Fatalf("写入其他租户记录失败: %v", err)
	}
	repo := repository.NewSecurityAuditRepository()
	repo.SetDB(ctx, database)
	controller := NewSecurityAuditController(service.NewSecurityAuditService(repo))
	router := gin.New()
	router.GET("/audits", controller.ListSecurityAudits)
	readPage := func(query string) ([]uint, int64, string) {
		t.Helper()
		request := httptest.NewRequest(http.MethodGet, "/audits?"+query, nil).WithContext(ctx)
		recorder := httptest.NewRecorder()
		router.ServeHTTP(recorder, request)
		var body struct {
			Code int `json:"code"`
			Data struct {
				List       []model.SecurityAudit `json:"list"`
				Total      int64                 `json:"total"`
				NextCursor string                `json:"next_cursor"`
			} `json:"data"`
		}
		if err := json.Unmarshal(recorder.Body.Bytes(), &body); err != nil {
			t.Fatalf("解析列表失败: %v", err)
		}
		if recorder.Code != http.StatusOK || body.Code != 0 {
			t.Fatalf("合法日期查询应成功，实际 HTTP=%d code=%d", recorder.Code, body.Code)
		}
		ids := make([]uint, len(body.Data.List))
		for index, audit := range body.Data.List {
			if audit.TenantID != 741 || audit.StartedAt.Before(start) || !audit.StartedAt.Before(start.AddDate(0, 0, 1)) {
				t.Fatalf("日期或租户范围外记录泄漏: id=%d", audit.ID)
			}
			ids[index] = audit.ID
		}
		return ids, body.Data.Total, body.Data.NextCursor
	}
	dateQuery := "start_date=2026-12-01&end_date=2026-12-01&page_size=2"
	first, total, _ := readPage(dateQuery + "&page=1")
	second, secondTotal, _ := readPage(dateQuery + "&page=2")
	if total != 3 || secondTotal != 3 || !reflect.DeepEqual(append(first, second...), []uint{4, 3, 2}) {
		t.Fatalf("offset 应共 3 条且跨页覆盖 [4 3 2]，实际 %v/%v total=%d/%d", first, second, total, secondTotal)
	}
	first, total, cursor := readPage(dateQuery + "&mode=keyset")
	if cursor == "" {
		t.Fatal("keyset 首页应给出下一页游标")
	}
	second, secondTotal, cursor = readPage(dateQuery + "&cursor=" + url.QueryEscape(cursor))
	if total != 3 || secondTotal != 3 || cursor != "" || !reflect.DeepEqual(append(first, second...), []uint{4, 3, 2}) {
		t.Fatalf("keyset 应共 3 条且跨页覆盖 [4 3 2]，实际 %v/%v total=%d/%d", first, second, total, secondTotal)
	}
}
