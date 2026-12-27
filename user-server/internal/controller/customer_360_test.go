package controller

import (
	"bytes"
	"encoding/json"
	"fmt"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/db"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/service"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"hivemtk-user/internal/pkg/testutil"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"gorm.io/gorm"

	"hivemtk-user/internal/repository"
)

// TestCustomerListControllerIntegration HTTP 契约：keyword 生效且 total 是唯一客户匹配数。
func TestCustomerListControllerIntegration(t *testing.T) {
	database := setupCustomer360TestDB(t)
	router := setupCustomer360Router(t, database)
	// 列表接口按 customers 表分页（会话表只承载对话），因此夹具直接造客户记录。
	for i := 0; i < 25; i++ {
		if err := database.Create(&model.Customer{ID: fmt.Sprintf("cust-repeat-%d", i), UnifiedID: fmt.Sprintf("a:%d", i), Name: "重复客户"}).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := database.Create(&model.Customer{ID: "cust-target", UnifiedID: "z", Name: "唯一目标", Phone: "13900001111", Email: "Target@Example.test"}).Error; err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		keyword    string
		page, size int
		total      int64
		id         string
	}{
		// 列表已改为按 customers 表分页：26 个客户就是 26 条记录，
		// 不再像旧实现那样按 session.user_id 去重成 2 条。
		// 排序为 created_at DESC：最后创建的 cust-target 在第 1 页首位。
		{"", 1, 1, 26, "cust-target"}, {"", 2, 1, 26, "cust-repeat-24"}, {" 唯一目标 ", 1, 20, 1, "cust-target"},
		{"1390000", 1, 20, 1, "cust-target"}, {"target@example.TEST", 1, 20, 1, "cust-target"},
		{"不存在", 1, 20, 0, ""}, {"唯一目标", 2, 20, 1, ""},
	} {
		t.Run(fmt.Sprintf("%s-%d", tc.keyword, tc.page), func(t *testing.T) {
			request := httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/customer/list?page=%d&page_size=%d&keyword=%s", tc.page, tc.size, url.QueryEscape(tc.keyword)), nil)
			w := httptest.NewRecorder()
			router.ServeHTTP(w, request)
			var body struct {
				Code int `json:"code"`
				Data struct {
					List     map[string]*service.Customer360DTO `json:"list"`
					Total    int64                              `json:"total"`
					Page     int                                `json:"page"`
					PageSize int                                `json:"page_size"`
				} `json:"data"`
			}
			if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
				t.Fatal(err)
			}
			if w.Code != 200 || body.Code != 0 || body.Data.Total != tc.total || body.Data.Page != tc.page || body.Data.PageSize != tc.size {
				t.Fatalf("分页信封不符：HTTP=%d body=%s", w.Code, w.Body.String())
			}
			if tc.id == "" {
				if len(body.Data.List) != 0 {
					t.Fatalf("应无匹配：%s", w.Body.String())
				}
			} else if len(body.Data.List) != 1 || body.Data.List[tc.id] == nil {
				t.Fatalf("应仅命中客户%s：%s", tc.id, w.Body.String())
			}
		})
	}
}

func setupCustomer360TestDB(t *testing.T) *gorm.DB {
	database := testutil.NewTestDB(t,
		&model.Customer{},
		&model.CustomerSession{},
		&model.SessionMessage{},
		&model.Clue{},
		&model.Order{},
		&model.UserTag{},
		&model.SystemUser{},
	)
	if err := database.Create(&model.SystemUser{
		ID: 1, TenantID: 1, Username: "customer360-admin", Password: "test-password",
		Role: model.SystemUserRoleAdmin, DataScope: model.DataScopeAll, Status: 1,
	}).Error; err != nil {
		t.Fatalf("写入管理员夹具失败: %v", err)
	}
	db.SetTestDB(database)
	return database
}

func setupCustomer360Router(t *testing.T, db *gorm.DB) *gin.Engine {
	gin.SetMode(gin.TestMode)

	customer360Service := service.NewCustomer360Service(repository.NewClueRepositoryWithDB(db))

	controller := &Customer360Controller{
		customer360Service: customer360Service,
		userTagSvc:         service.NewUserTagService(),
		userProfileSvc:     service.NewUserProfileService(),
		tagRuleSvc:         service.NewTagRuleService(),
	}

	router := gin.New()

	router.Use(func(c *gin.Context) {
		// 列表/360 已接数据权限：模拟已登录管理员，否则 userID=0 fail-closed 返回空。
		c.Request = c.Request.WithContext(tenant.WithTenantID(c.Request.Context(), 1))
		c.Set("user_id", uint(1))
		c.Set("role", model.SystemUserRoleAdmin)
		c.Next()
	})

	router.GET("/api/customer/360", controller.GetCustomer360)
	router.GET("/api/customer/list", controller.GetCustomerList)
	router.GET("/api/customer/basic", controller.GetCustomerBasicInfo)
	router.GET("/api/customer/stats", controller.GetCustomerStats)
	router.GET("/api/customer/sessions", controller.GetCustomerSessions)
	router.GET("/api/customer/messages", controller.GetCustomerMessages)
	router.POST("/api/customer/tags", controller.UpdateCustomerTags)
	router.GET("/api/customer/tags", controller.GetCustomerTags)

	return router
}

// TestCustomer360Controller_GetCustomer360 测试获取客户 360 视图
func TestCustomer360Controller_GetCustomer360(t *testing.T) {
	db := setupCustomer360TestDB(t)
	router := setupCustomer360Router(t, db)

	tests := []struct {
		name           string
		url            string
		expectedStatus int
		expectSuccess  bool
	}{
		{
			name:           "success",
			url:            "/api/customer/360?user_id=user-test",
			expectedStatus: 404,
			expectSuccess:  false,
		},
		{
			name:           "missing_user_id",
			url:            "/api/customer/360",
			expectedStatus: 400,
			expectSuccess:  false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := httptest.NewRecorder()
			req := httptest.NewRequest("GET", tt.url, nil)
			router.ServeHTTP(w, req)

			assert.Equal(t, tt.expectedStatus, w.Code)

			var response map[string]any
			err := json.Unmarshal(w.Body.Bytes(), &response)
			assert.NoError(t, err)

			if tt.expectSuccess {
				assert.Equal(t, float64(0), response["code"])
			} else {
				assert.NotEqual(t, float64(0), response["code"])
			}
		})
	}
}

// TestCustomer360Controller_GetCustomerList 测试获取客户列表
func TestCustomer360Controller_GetCustomerList(t *testing.T) {
	db := setupCustomer360TestDB(t)
	router := setupCustomer360Router(t, db)

	tests := []struct {
		name           string
		url            string
		expectedStatus int
		expectSuccess  bool
	}{
		{
			name:           "default_pagination",
			url:            "/api/customer/list",
			expectedStatus: 200,
			expectSuccess:  true,
		},
		{
			name:           "custom_page_size",
			url:            "/api/customer/list?page=1&page_size=10",
			expectedStatus: 200,
			expectSuccess:  true,
		},
		{
			name:           "with_filters",
			url:            "/api/customer/list?group_code=douyin&activity_level=high",
			expectedStatus: 200,
			expectSuccess:  true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := httptest.NewRecorder()
			req := httptest.NewRequest("GET", tt.url, nil)
			router.ServeHTTP(w, req)

			assert.Equal(t, tt.expectedStatus, w.Code)

			var response map[string]any
			err := json.Unmarshal(w.Body.Bytes(), &response)
			assert.NoError(t, err)

			if tt.expectSuccess {
				assert.Equal(t, float64(0), response["code"])
				assert.NotNil(t, response["data"])
			} else {
				assert.NotEqual(t, float64(0), response["code"])
			}
		})
	}
}

// TestCustomer360Controller_GetCustomerBasicInfo 测试获取客户基本信息
func TestCustomer360Controller_GetCustomerBasicInfo(t *testing.T) {
	db := setupCustomer360TestDB(t)
	router := setupCustomer360Router(t, db)

	tests := []struct {
		name           string
		url            string
		expectedStatus int
		expectSuccess  bool
	}{
		{
			name:           "success",
			url:            "/api/customer/basic?user_id=user-test",
			expectedStatus: 404,
			expectSuccess:  false,
		},
		{
			name:           "missing_user_id",
			url:            "/api/customer/basic",
			expectedStatus: 400,
			expectSuccess:  false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := httptest.NewRecorder()
			req := httptest.NewRequest("GET", tt.url, nil)
			router.ServeHTTP(w, req)

			assert.Equal(t, tt.expectedStatus, w.Code)

			var response map[string]any
			err := json.Unmarshal(w.Body.Bytes(), &response)
			assert.NoError(t, err)

			if tt.expectSuccess {
				assert.Equal(t, float64(0), response["code"])
			} else {
				assert.NotEqual(t, float64(0), response["code"])
			}
		})
	}
}

// TestCustomer360Controller_GetCustomerStats 测试获取客户统计信息
func TestCustomer360Controller_GetCustomerStats(t *testing.T) {
	db := setupCustomer360TestDB(t)
	router := setupCustomer360Router(t, db)

	tests := []struct {
		name           string
		url            string
		expectedStatus int
		expectSuccess  bool
	}{
		{
			name:           "success",
			url:            "/api/customer/stats?user_id=user-test",
			expectedStatus: 404,
			expectSuccess:  false,
		},
		{
			name:           "missing_user_id",
			url:            "/api/customer/stats",
			expectedStatus: 400,
			expectSuccess:  false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := httptest.NewRecorder()
			req := httptest.NewRequest("GET", tt.url, nil)
			router.ServeHTTP(w, req)

			assert.Equal(t, tt.expectedStatus, w.Code)

			var response map[string]any
			err := json.Unmarshal(w.Body.Bytes(), &response)
			assert.NoError(t, err)

			if tt.expectSuccess {
				assert.Equal(t, float64(0), response["code"])
			} else {
				assert.NotEqual(t, float64(0), response["code"])
			}
		})
	}
}

// TestCustomer360Controller_GetCustomerSessions 测试获取客户会话历史
func TestCustomer360Controller_GetCustomerSessions(t *testing.T) {
	db := setupCustomer360TestDB(t)
	router := setupCustomer360Router(t, db)

	tests := []struct {
		name           string
		url            string
		expectedStatus int
		expectSuccess  bool
	}{
		{
			name:           "success",
			url:            "/api/customer/sessions?user_id=user-test",
			expectedStatus: 404,
			expectSuccess:  false,
		},
		{
			name:           "missing_user_id",
			url:            "/api/customer/sessions",
			expectedStatus: 400,
			expectSuccess:  false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := httptest.NewRecorder()
			req := httptest.NewRequest("GET", tt.url, nil)
			router.ServeHTTP(w, req)

			assert.Equal(t, tt.expectedStatus, w.Code)

			var response map[string]any
			err := json.Unmarshal(w.Body.Bytes(), &response)
			assert.NoError(t, err)

			if tt.expectSuccess {
				assert.Equal(t, float64(0), response["code"])
			} else {
				assert.NotEqual(t, float64(0), response["code"])
			}
		})
	}
}

// TestCustomer360Controller_GetCustomerMessages 测试获取客户消息记录
func TestCustomer360Controller_GetCustomerMessages(t *testing.T) {
	db := setupCustomer360TestDB(t)
	router := setupCustomer360Router(t, db)

	tests := []struct {
		name           string
		url            string
		expectedStatus int
		expectSuccess  bool
	}{
		{
			name:           "success",
			url:            "/api/customer/messages?user_id=user-test",
			expectedStatus: 404,
			expectSuccess:  false,
		},
		{
			name:           "missing_user_id",
			url:            "/api/customer/messages",
			expectedStatus: 400,
			expectSuccess:  false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := httptest.NewRecorder()
			req := httptest.NewRequest("GET", tt.url, nil)
			router.ServeHTTP(w, req)

			assert.Equal(t, tt.expectedStatus, w.Code)

			var response map[string]any
			err := json.Unmarshal(w.Body.Bytes(), &response)
			assert.NoError(t, err)

			if tt.expectSuccess {
				assert.Equal(t, float64(0), response["code"])
			} else {
				assert.NotEqual(t, float64(0), response["code"])
			}
		})
	}
}

// TestCustomer360Controller_UpdateCustomerTags 测试更新客户标签
func TestCustomer360Controller_UpdateCustomerTags(t *testing.T) {
	db := setupCustomer360TestDB(t)
	router := setupCustomer360Router(t, db)

	tests := []struct {
		name           string
		url            string
		requestBody    any
		expectedStatus int
		expectSuccess  bool
	}{
		{
			name: "success",
			url:  "/api/customer/tags?user_id=user-test",
			requestBody: map[string]any{
				"tags": []string{"vip", "high-value"},
			},
			expectedStatus: 200,
			expectSuccess:  true,
		},
		{
			name:           "missing_user_id",
			url:            "/api/customer/tags",
			requestBody:    map[string]any{"tags": []string{"vip"}},
			expectedStatus: 400,
			expectSuccess:  false,
		},
		{
			name:           "missing_tags",
			url:            "/api/customer/tags?user_id=user-test",
			requestBody:    map[string]any{},
			expectedStatus: 400,
			expectSuccess:  false,
		},
		{
			// "tags": [] 是合法请求：表示清空全部标签（区别于缺 tags 字段的 400）。
			name:           "empty_tags_clears",
			url:            "/api/customer/tags?user_id=user-test",
			requestBody:    map[string]any{"tags": []string{}},
			expectedStatus: 200,
			expectSuccess:  true,
		},
		{
			name:           "invalid_json",
			url:            "/api/customer/tags?user_id=user-test",
			requestBody:    "invalid",
			expectedStatus: 400,
			expectSuccess:  false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var w *httptest.ResponseRecorder
			var req *http.Request

			if tt.requestBody == "invalid" {
				w = httptest.NewRecorder()
				req = httptest.NewRequest("POST", tt.url, bytes.NewReader([]byte("invalid-json")))
				req.Header.Set("Content-Type", "application/json")
			} else {
				jsonData, _ := json.Marshal(tt.requestBody)
				w = httptest.NewRecorder()
				req = httptest.NewRequest("POST", tt.url, bytes.NewBuffer(jsonData))
				req.Header.Set("Content-Type", "application/json")
			}

			router.ServeHTTP(w, req)

			assert.Equal(t, tt.expectedStatus, w.Code)

			var response map[string]any
			err := json.Unmarshal(w.Body.Bytes(), &response)
			assert.NoError(t, err)

			if tt.expectSuccess {
				assert.Equal(t, float64(0), response["code"])
			} else {
				assert.NotEqual(t, float64(0), response["code"])
			}
		})
	}
}

// TestCustomer360Controller_GetCustomerTags 测试获取客户标签
func TestCustomer360Controller_GetCustomerTags(t *testing.T) {
	db := setupCustomer360TestDB(t)
	router := setupCustomer360Router(t, db)

	tests := []struct {
		name           string
		url            string
		expectedStatus int
		expectSuccess  bool
	}{
		{
			name:           "success",
			url:            "/api/customer/tags?user_id=user-test",
			expectedStatus: 200,
			expectSuccess:  true,
		},
		{
			name:           "missing_user_id",
			url:            "/api/customer/tags",
			expectedStatus: 400,
			expectSuccess:  false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := httptest.NewRecorder()
			req := httptest.NewRequest("GET", tt.url, nil)
			router.ServeHTTP(w, req)

			assert.Equal(t, tt.expectedStatus, w.Code)

			var response map[string]any
			err := json.Unmarshal(w.Body.Bytes(), &response)
			assert.NoError(t, err)

			if tt.expectSuccess {
				assert.Equal(t, float64(0), response["code"])
			} else {
				assert.NotEqual(t, float64(0), response["code"])
			}
		})
	}
}
