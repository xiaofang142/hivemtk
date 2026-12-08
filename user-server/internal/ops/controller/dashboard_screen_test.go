package controller

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"hivemtk-user/internal/ops/model"
	"hivemtk-user/internal/pkg/db"

	"hivemtk-user/internal/pkg/testutil"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

func setupDashboardScreenTestDB(t *testing.T) *gorm.DB {
	database := testutil.NewTestDB(t,
		&model.DashboardScreen{},
		&model.DashboardWidget{},
	)
	db.SetTestDB(database)
	return database
}

func setupDashboardScreenController(t *testing.T) (*DashboardScreenController, *gin.Engine) {
	setupDashboardScreenTestDB(t)
	ctrl := NewDashboardScreenController()
	router := gin.New()

	router.Use(func(ctx *gin.Context) {
		ctx.Set("user_id", uint(1))
		ctx.Set("user_id", uint(1))
		ctx.Next()
	})

	return ctrl, router
}

// TestDashboardScreenController_CreateScreen_Success 测试创建大屏成功
func TestDashboardScreenController_CreateScreen_Success(t *testing.T) {
	ctrl, router := setupDashboardScreenController(t)
	router.POST("/screens", ctrl.CreateScreen)

	createReq := map[string]any{
		"name":      "Test Screen",
		"theme":     "dark",
		"is_public": false,
	}
	body, _ := json.Marshal(createReq)

	req, _ := http.NewRequest("POST", "/screens", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("Expected status OK, got %d, body: %s", w.Code, w.Body.String())
	}
}

// TestDashboardScreenController_CreateScreen_InvalidJSON 测试无效 JSON
func TestDashboardScreenController_CreateScreen_InvalidJSON(t *testing.T) {
	ctrl, router := setupDashboardScreenController(t)
	router.POST("/screens", ctrl.CreateScreen)

	req, _ := http.NewRequest("POST", "/screens", bytes.NewReader([]byte("invalid-json")))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Errorf("Expected status Bad Request, got %d", w.Code)
	}
}

// TestDashboardScreenController_CreateScreen_MissingName 测试缺少必填字段
func TestDashboardScreenController_CreateScreen_MissingName(t *testing.T) {
	ctrl, router := setupDashboardScreenController(t)
	router.POST("/screens", ctrl.CreateScreen)

	createReq := map[string]any{
		"theme":     "dark",
		"is_public": false,
	}
	body, _ := json.Marshal(createReq)

	req, _ := http.NewRequest("POST", "/screens", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Errorf("Expected status Bad Request, got %d", w.Code)
	}
}

// TestDashboardScreenController_GetScreenList_Success 测试获取大屏列表成功
func TestDashboardScreenController_GetScreenList_Success(t *testing.T) {
	database := setupDashboardScreenTestDB(t)
	ctrl := NewDashboardScreenController()
	router := gin.New()

	router.Use(func(ctx *gin.Context) {
		ctx.Set("user_id", uint(1))
		ctx.Set("user_id", uint(1))
		ctx.Next()
	})

	screens := []model.DashboardScreen{
		{Name: "Screen 1", Code: "code_1"},
		{Name: "Screen 2", Code: "code_2"},
	}
	for _, screen := range screens {
		database.Create(&screen)
	}

	router.GET("/screens", ctrl.GetScreenList)

	req, _ := http.NewRequest("GET", "/screens?page=1&page_size=10", nil)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("Expected status OK, got %d, body: %s", w.Code, w.Body.String())
	}
}

// TestDashboardScreenController_GetScreenList_EmptyList 测试空列表
func TestDashboardScreenController_GetScreenList_EmptyList(t *testing.T) {
	setupDashboardScreenTestDB(t)
	ctrl, router := setupDashboardScreenController(t)
	router.GET("/screens", ctrl.GetScreenList)

	req, _ := http.NewRequest("GET", "/screens?page=1&page_size=10", nil)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("Expected status OK, got %d", w.Code)
	}
}

// TestDashboardScreenController_GetScreenByID_Success 测试获取大屏详情成功
func TestDashboardScreenController_GetScreenByID_Success(t *testing.T) {
	database := setupDashboardScreenTestDB(t)
	ctrl := NewDashboardScreenController()
	router := gin.New()

	router.Use(func(ctx *gin.Context) {
		ctx.Set("user_id", uint(1))
		ctx.Set("user_id", uint(1))
		ctx.Next()
	})

	screen := model.DashboardScreen{
		Name:  "Test Screen",
		Code:  "test_code",
		Theme: "dark",
	}
	database.Create(&screen)

	router.GET("/screens/:id", ctrl.GetScreenByID)

	req, _ := http.NewRequest("GET", fmt.Sprintf("/screens/%d", screen.ID), nil)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("Expected status OK, got %d, body: %s", w.Code, w.Body.String())
	}
}

// TestDashboardScreenController_GetScreenByID_InvalidID 测试无效 ID
func TestDashboardScreenController_GetScreenByID_InvalidID(t *testing.T) {
	ctrl, router := setupDashboardScreenController(t)
	router.GET("/screens/:id", ctrl.GetScreenByID)

	req, _ := http.NewRequest("GET", "/screens/invalid", nil)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Errorf("Expected status Bad Request, got %d", w.Code)
	}
}

// TestDashboardScreenController_GetScreenByID_NotFound 测试大屏不存在
func TestDashboardScreenController_GetScreenByID_NotFound(t *testing.T) {
	ctrl, router := setupDashboardScreenController(t)
	router.GET("/screens/:id", ctrl.GetScreenByID)

	req, _ := http.NewRequest("GET", "/screens/999999", nil)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	if w.Code != http.StatusNotFound {
		t.Errorf("Expected status Not Found, got %d", w.Code)
	}
}

// TestDashboardScreenController_UpdateScreen_Success 测试更新大屏成功
func TestDashboardScreenController_UpdateScreen_Success(t *testing.T) {
	database := setupDashboardScreenTestDB(t)
	ctrl := NewDashboardScreenController()
	router := gin.New()

	router.Use(func(ctx *gin.Context) {
		ctx.Set("user_id", uint(1))
		ctx.Set("role", "admin")
		ctx.Set("user_id", uint(1))
		ctx.Next()
	})

	screen := model.DashboardScreen{
		Name:  "Test Screen",
		Code:  "test_code",
		Theme: "dark",
	}
	database.Create(&screen)

	router.PUT("/screens/:id", ctrl.UpdateScreen)

	updateReq := map[string]any{
		"name":  "Updated Screen",
		"theme": "light",
	}
	body, _ := json.Marshal(updateReq)

	req, _ := http.NewRequest("PUT", fmt.Sprintf("/screens/%d", screen.ID), bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("Expected status OK, got %d, body: %s", w.Code, w.Body.String())
	}
}

// TestDashboardScreenController_UpdateScreen_InvalidID 测试无效 ID
func TestDashboardScreenController_UpdateScreen_InvalidID(t *testing.T) {
	ctrl, router := setupDashboardScreenController(t)
	router.PUT("/screens/:id", ctrl.UpdateScreen)

	updateReq := map[string]any{
		"name": "Updated Screen",
	}
	body, _ := json.Marshal(updateReq)

	req, _ := http.NewRequest("PUT", "/screens/invalid", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Errorf("Expected status Bad Request, got %d", w.Code)
	}
}

// TestDashboardScreenController_UpdateScreen_InvalidJSON 测试无效 JSON
func TestDashboardScreenController_UpdateScreen_InvalidJSON(t *testing.T) {
	database := setupDashboardScreenTestDB(t)
	ctrl := NewDashboardScreenController()
	router := gin.New()

	router.Use(func(ctx *gin.Context) {
		ctx.Set("user_id", uint(1))
		ctx.Set("role", "admin")
		ctx.Set("user_id", uint(1))
		ctx.Next()
	})

	screen := model.DashboardScreen{
		Name: "Test Screen",
	}
	database.Create(&screen)

	router.PUT("/screens/:id", ctrl.UpdateScreen)

	req, _ := http.NewRequest("PUT", fmt.Sprintf("/screens/%d", screen.ID), bytes.NewReader([]byte("invalid-json")))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Errorf("Expected status Bad Request, got %d", w.Code)
	}
}

// TestDashboardScreenController_DeleteScreen_Success 测试删除大屏成功
func TestDashboardScreenController_DeleteScreen_Success(t *testing.T) {
	database := setupDashboardScreenTestDB(t)
	ctrl := NewDashboardScreenController()
	router := gin.New()

	router.Use(func(ctx *gin.Context) {
		ctx.Set("user_id", uint(1))
		ctx.Set("role", "admin")
		ctx.Set("user_id", uint(1))
		ctx.Next()
	})

	screen := model.DashboardScreen{
		Name: "Test Screen",
		Code: "test_code",
	}
	database.Create(&screen)

	router.DELETE("/screens/:id", ctrl.DeleteScreen)

	req, _ := http.NewRequest("DELETE", fmt.Sprintf("/screens/%d", screen.ID), nil)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("Expected status OK, got %d, body: %s", w.Code, w.Body.String())
	}
}

// TestDashboardScreenController_DeleteScreen_InvalidID 测试无效 ID
func TestDashboardScreenController_DeleteScreen_InvalidID(t *testing.T) {
	ctrl, router := setupDashboardScreenController(t)
	router.DELETE("/screens/:id", ctrl.DeleteScreen)

	req, _ := http.NewRequest("DELETE", "/screens/invalid", nil)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Errorf("Expected status Bad Request, got %d", w.Code)
	}
}

// TestDashboardScreenController_PublicViewScreen_Success 测试公开访问大屏成功
func TestDashboardScreenController_PublicViewScreen_Success(t *testing.T) {
	database := setupDashboardScreenTestDB(t)
	ctrl := NewDashboardScreenController()
	router := gin.New()

	expires := time.Now().Add(time.Hour)
	screen := model.DashboardScreen{
		Name:           "Public Screen",
		Code:           "public_code",
		IsPublic:       true,
		Layout:         `{"grid":"12x8"}`,
		Theme:          "dark",
		CreatedBy:      99,
		ShareExpiresAt: &expires,
	}
	database.Create(&screen)
	database.Create(&model.DashboardWidget{
		ScreenID:   screen.ID,
		WidgetType: "chart",
		Title:      "组件",
		Config:     `{"type":"line"}`,
		DataSource: "orders",
	})

	router.GET("/screens/public/:code", ctrl.PublicViewScreen)

	req, _ := http.NewRequest("GET", "/screens/public/public_code", nil)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("Expected status OK, got %d, body: %s", w.Code, w.Body.String())
	}

	var body struct {
		Data struct {
			Screen  map[string]any   `json:"screen"`
			Widgets []map[string]any `json:"widgets"`
		} `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("响应不是合法 JSON: %v", err)
	}
	assertJSONKeys(t, body.Data.Screen, []string{"id", "name", "layout", "theme", "view_count"})
	if len(body.Data.Widgets) != 1 {
		t.Fatalf("Expected 1 widget, got %d", len(body.Data.Widgets))
	}
	assertJSONKeys(t, body.Data.Widgets[0],
		[]string{"id", "widget_type", "title", "config", "data_source", "x", "y", "width", "height", "sort_order"})
}

func assertJSONKeys(t *testing.T, got map[string]any, want []string) {
	t.Helper()
	if len(got) != len(want) {
		t.Errorf("字段数量不符: got %d (%v), want %d (%v)", len(got), got, len(want), want)
	}
	for _, key := range want {
		if _, ok := got[key]; !ok {
			t.Errorf("缺少字段 %q: %v", key, got)
		}
	}
}

// TestDashboardScreenController_PublicViewScreen_NotFound 测试大屏不存在
func TestDashboardScreenController_PublicViewScreen_NotFound(t *testing.T) {
	setupDashboardScreenTestDB(t)
	ctrl, router := setupDashboardScreenController(t)
	router.GET("/screens/public/:code", ctrl.PublicViewScreen)

	req, _ := http.NewRequest("GET", "/screens/public/nonexistent", nil)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	if w.Code != http.StatusNotFound {
		t.Errorf("Expected status Not Found, got %d", w.Code)
	}
}

// TestDashboardScreenController_NewDashboardScreenController 测试构造函数
func TestDashboardScreenController_NewDashboardScreenController(t *testing.T) {
	ctrl := NewDashboardScreenController()
	if ctrl == nil {
		t.Error("Expected controller instance, got nil")
	}
}

func TestDashboardScreenController_UpdateShareSettings(t *testing.T) {
	ctrl, router := setupDashboardScreenController(t)
	database := db.GetDB()
	screen := model.DashboardScreen{Name: "分享", Code: "share-update", CreatedBy: 1}
	if err := database.Create(&screen).Error; err != nil {
		t.Fatalf("创建大屏失败: %v", err)
	}
	router.PUT("/screens/:id/share", ctrl.UpdateShareSettings)

	expires := time.Now().Add(time.Hour).Format(time.RFC3339)
	body := fmt.Sprintf(`{"is_public":true,"expires_at":%q}`, expires)
	req, _ := http.NewRequest("PUT", fmt.Sprintf("/screens/%d/share", screen.ID), bytes.NewReader([]byte(body)))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("Expected status OK, got %d, body: %s", w.Code, w.Body.String())
	}
	var updated model.DashboardScreen
	if err := database.First(&updated, screen.ID).Error; err != nil {
		t.Fatalf("读取大屏失败: %v", err)
	}
	if !updated.IsPublic || updated.ShareExpiresAt == nil {
		t.Fatalf("分享设置未落库: is_public=%v expires=%v", updated.IsPublic, updated.ShareExpiresAt)
	}
}

func TestDashboardScreenController_UpdateShareSettings_PastExpiry(t *testing.T) {
	ctrl, router := setupDashboardScreenController(t)
	database := db.GetDB()
	screen := model.DashboardScreen{Name: "分享", Code: "share-past", CreatedBy: 1}
	if err := database.Create(&screen).Error; err != nil {
		t.Fatalf("创建大屏失败: %v", err)
	}
	router.PUT("/screens/:id/share", ctrl.UpdateShareSettings)

	expires := time.Now().Add(-time.Hour).Format(time.RFC3339)
	body := fmt.Sprintf(`{"is_public":true,"expires_at":%q}`, expires)
	req, _ := http.NewRequest("PUT", fmt.Sprintf("/screens/%d/share", screen.ID), bytes.NewReader([]byte(body)))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("Expected status Bad Request, got %d, body: %s", w.Code, w.Body.String())
	}
}

func TestDashboardScreenController_RevokeShare(t *testing.T) {
	ctrl, router := setupDashboardScreenController(t)
	database := db.GetDB()
	screen := model.DashboardScreen{Name: "撤销", Code: "share-revoke", IsPublic: true, CreatedBy: 1}
	if err := database.Create(&screen).Error; err != nil {
		t.Fatalf("创建大屏失败: %v", err)
	}
	router.DELETE("/screens/:id/share", ctrl.RevokeShare)

	req, _ := http.NewRequest("DELETE", fmt.Sprintf("/screens/%d/share", screen.ID), nil)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("Expected status OK, got %d, body: %s", w.Code, w.Body.String())
	}
	var revoked model.DashboardScreen
	if err := database.First(&revoked, screen.ID).Error; err != nil {
		t.Fatalf("读取大屏失败: %v", err)
	}
	if revoked.Code == "share-revoke" || revoked.IsPublic {
		t.Fatalf("撤销未生效: code=%s is_public=%v", revoked.Code, revoked.IsPublic)
	}
}
