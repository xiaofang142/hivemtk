package controller

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"

	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/repository"
	"hivemtk-user/internal/service/translation"
)

func TestGlossaryList_FilteredPagination(t *testing.T) {
	previousMode := tenant.CurrentMode()
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() { tenant.SetMode(previousMode) })
	database, err := gorm.Open(postgres.Open("user=contract dbname=contract sslmode=disable"), &gorm.Config{DryRun: true, DisableAutomaticPing: true})
	if err != nil {
		t.Fatal(err)
	}
	var queries []string
	if err := database.Callback().Query().After("gorm:query").Register("test:glossary_list", func(query *gorm.DB) {
		queries = append(queries, query.Dialector.Explain(query.Statement.SQL.String(), query.Statement.Vars...))
	}); err != nil {
		t.Fatal(err)
	}
	service := translation.NewGlossaryService(repository.NewGlossaryRepositoryWithDB(database), nil)
	router := gin.New()
	NewGlossaryController(service).RegisterRoutes(router.Group("/api"))
	for _, scenario := range []struct {
		name    string
		filters string
	}{
		{"仅分类包含所有状态", ""},
		{"分类与禁用状态及译文取交集", "&status=disabled&keyword=" + url.QueryEscape(" 云%_ ")},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			queries = nil
			request := httptest.NewRequest(http.MethodGet, "/api/glossaries?category=brand&page=2&page_size=3"+scenario.filters, nil)
			recorder := httptest.NewRecorder()
			router.ServeHTTP(recorder, request.WithContext(tenant.WithTenantID(request.Context(), 71)))
			var result struct {
				Code int `json:"code"`
				Page struct {
					Number int    `json:"page"`
					Size   int    `json:"page_size"`
					Total  *int64 `json:"total"`
					List   []any  `json:"list"`
				} `json:"data"`
			}
			if err := json.Unmarshal(recorder.Body.Bytes(), &result); err != nil {
				t.Fatal(err)
			}
			if recorder.Code != http.StatusOK || result.Code != 0 || result.Page.Number != 2 || result.Page.Size != 3 || result.Page.Total == nil || result.Page.List == nil {
				t.Fatalf("应返回第 2 页、每页 3 条及总数和列表，实际 %s", recorder.Body)
			}
			if len(queries) != 2 || !strings.Contains(queries[0], "count(*)") || strings.Contains(queries[0], "LIMIT") || !strings.Contains(queries[1], "ORDER BY created_at DESC, id DESC LIMIT 3 OFFSET 3") {
				t.Fatalf("总数应按全部匹配项计算，列表应稳定分页，实际 %v", queries)
			}
			for _, query := range queries {
				if !strings.Contains(query, "tenant_id = 71") || !strings.Contains(query, "category = 'brand'") || !strings.Contains(query, `"deleted_at" IS NULL`) {
					t.Fatalf("计数和列表均须限定租户、分类和未删除记录，实际 %s", query)
				}
				if scenario.filters == "" {
					if strings.Contains(query, "status =") || strings.Contains(query, "jsonb_each_text") {
						t.Fatalf("仅选分类不应限定状态或译文，实际 %s", query)
					}
				} else if !strings.Contains(query, "status = 'disabled'") || !strings.Contains(query, "term_id") || !strings.Contains(query, "jsonb_each_text") || !strings.Contains(query, "'云%_'") {
					t.Fatalf("组合查询须按状态过滤并搜索术语 ID 或译文，实际 %s", query)
				}
			}
		})
	}
}
