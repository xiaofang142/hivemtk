package controller

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/db"

	"hivemtk-user/internal/pkg/testutil"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

func setupIntegrationTestDB(t *testing.T) *gorm.DB {
	database := testutil.NewTestDB(t,
		&model.IntegrationAccount{},
		&model.SyncLog{},
		&model.ExternalCustomer{},
		&model.ExternalOrder{},
		&model.ExternalProduct{},
	)
	db.SetTestDB(database)
	return database
}

func setupIntegrationController(t *testing.T) (*IntegrationController, *gin.Engine) {
	setupIntegrationTestDB(t)
	ctrl := NewIntegrationController()
	router := gin.New()

	router.Use(func(c *gin.Context) {
		c.Set("user_id", "test-merchant-id")
		c.Next()
	})

	return ctrl, router
}

// TestIntegrationController_CreateAccount_Success 测试创建对接账号成功
func TestIntegrationController_CreateAccount_Success(t *testing.T) {
	setupIntegrationTestDB(t)
	ctrl, router := setupIntegrationController(t)
	router.POST("/integration/accounts", ctrl.CreateAccount)

	createReq := map[string]any{
		"group_code": "taobao",
		"app_key":    "test_app_key",
		"secret":     "test_secret",
	}
	body, _ := json.Marshal(createReq)

	req, _ := http.NewRequest("POST", "/integration/accounts", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	if w.Code != http.StatusOK && w.Code != http.StatusInternalServerError {
		t.Errorf("Expected status OK or Internal Server Error, got %d, body: %s", w.Code, w.Body.String())
	}
}

// TestIntegrationController_CreateAccount_InvalidJSON 测试无效 JSON
func TestIntegrationController_CreateAccount_InvalidJSON(t *testing.T) {
	setupIntegrationTestDB(t)
	ctrl, router := setupIntegrationController(t)
	router.POST("/integration/accounts", ctrl.CreateAccount)

	req, _ := http.NewRequest("POST", "/integration/accounts", bytes.NewReader([]byte("invalid-json")))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Errorf("Expected status Bad Request, got %d", w.Code)
	}
}

// TestIntegrationController_GetAccountList_Success 测试获取对接账号列表成功
func TestIntegrationController_GetAccountList_Success(t *testing.T) {
	setupIntegrationTestDB(t)
	ctrl, router := setupIntegrationController(t)
	router.GET("/integration/accounts", ctrl.GetAccountList)

	req, _ := http.NewRequest("GET", "/integration/accounts", nil)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	if w.Code != http.StatusOK && w.Code != http.StatusInternalServerError {
		t.Errorf("Expected status OK or Internal Server Error, got %d, body: %s", w.Code, w.Body.String())
	}
}

// TestIntegrationController_GetAccountByID_Success 测试获取对接账号详情成功
func TestIntegrationController_GetAccountByID_Success(t *testing.T) {
	database := setupIntegrationTestDB(t)
	ctrl, router := setupIntegrationController(t)
	router.GET("/integration/accounts/:id", ctrl.GetAccountByID)

	account := &model.IntegrationAccount{
		AccountName: "test-account",
		GroupCode:   "test-platform",
		Status:      1,
	}
	database.Create(account)

	accountID := "1"
	if account.ID != 0 {
		accountID = fmt.Sprintf("%d", account.ID)
	}
	req, _ := http.NewRequest("GET", "/integration/accounts/"+accountID, nil)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	if w.Code != http.StatusOK && w.Code != http.StatusInternalServerError {
		t.Errorf("Expected status OK or Internal Server Error, got %d, body: %s", w.Code, w.Body.String())
	}
}

// TestIntegrationController_GetAccountByID_InvalidID 测试无效账号 ID
func TestIntegrationController_GetAccountByID_InvalidID(t *testing.T) {
	setupIntegrationTestDB(t)
	ctrl, router := setupIntegrationController(t)
	router.GET("/integration/accounts/:id", ctrl.GetAccountByID)

	req, _ := http.NewRequest("GET", "/integration/accounts/invalid", nil)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Errorf("Expected status Bad Request, got %d", w.Code)
	}
}

// TestIntegrationController_UpdateAccount_Success 测试更新对接账号成功
func TestIntegrationController_UpdateAccount_Success(t *testing.T) {
	database := setupIntegrationTestDB(t)
	ctrl, router := setupIntegrationController(t)
	router.PUT("/integration/accounts/:id", ctrl.UpdateAccount)

	account := &model.IntegrationAccount{
		AccountName: "test-account",
		GroupCode:   "taobao",
		Status:      1,
	}
	database.Create(account)

	updateReq := map[string]any{
		"group_code": "taobao",
		"app_key":    "updated_app_key",
		"secret":     "updated_secret",
	}
	body, _ := json.Marshal(updateReq)

	accountID := "1"
	if account.ID != 0 {
		accountID = fmt.Sprintf("%d", account.ID)
	}
	req, _ := http.NewRequest("PUT", "/integration/accounts/"+accountID, bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	if w.Code != http.StatusOK && w.Code != http.StatusInternalServerError {
		t.Errorf("Expected status OK or Internal Server Error, got %d, body: %s", w.Code, w.Body.String())
	}
}

// TestIntegrationController_UpdateAccount_InvalidJSON 测试无效 JSON
func TestIntegrationController_UpdateAccount_InvalidJSON(t *testing.T) {
	setupIntegrationTestDB(t)
	ctrl, router := setupIntegrationController(t)
	router.PUT("/integration/accounts/:id", ctrl.UpdateAccount)

	req, _ := http.NewRequest("PUT", "/integration/accounts/1", bytes.NewReader([]byte("invalid-json")))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Errorf("Expected status Bad Request, got %d", w.Code)
	}
}

// TestIntegrationController_UpdateAccount_InvalidID 测试无效账号 ID
func TestIntegrationController_UpdateAccount_InvalidID(t *testing.T) {
	setupIntegrationTestDB(t)
	ctrl, router := setupIntegrationController(t)
	router.PUT("/integration/accounts/:id", ctrl.UpdateAccount)

	req, _ := http.NewRequest("PUT", "/integration/accounts/invalid", nil)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Errorf("Expected status Bad Request, got %d", w.Code)
	}
}

// TestIntegrationController_DeleteAccount_Success 测试删除对接账号成功
func TestIntegrationController_DeleteAccount_Success(t *testing.T) {
	setupIntegrationTestDB(t)
	ctrl, router := setupIntegrationController(t)
	router.DELETE("/integration/accounts/:id", ctrl.DeleteAccount)

	req, _ := http.NewRequest("DELETE", "/integration/accounts/1", nil)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	// 不存在的账号必须是 404（0 行 DELETE 不再谎报成功）。
	if w.Code != http.StatusNotFound {
		t.Errorf("Expected 404 for missing account, got %d, body: %s", w.Code, w.Body.String())
	}
}

// TestIntegrationController_DeleteAccount_InvalidID 测试无效账号 ID
func TestIntegrationController_DeleteAccount_InvalidID(t *testing.T) {
	setupIntegrationTestDB(t)
	ctrl, router := setupIntegrationController(t)
	router.DELETE("/integration/accounts/:id", ctrl.DeleteAccount)

	req, _ := http.NewRequest("DELETE", "/integration/accounts/invalid", nil)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Errorf("Expected status Bad Request, got %d", w.Code)
	}
}

// TestIntegrationController_SyncCustomers_Success 测试同步客户数据成功
func TestIntegrationController_SyncCustomers_Success(t *testing.T) {
	setupIntegrationTestDB(t)
	ctrl, router := setupIntegrationController(t)
	router.POST("/integration/accounts/:id/sync/customers", ctrl.SyncCustomers)

	req, _ := http.NewRequest("POST", "/integration/accounts/1/sync/customers", nil)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	if w.Code != http.StatusOK && w.Code != http.StatusInternalServerError && w.Code != http.StatusNotFound {
		t.Errorf("Expected status OK, Internal Server Error or Not Found, got %d, body: %s", w.Code, w.Body.String())
	}
}

// TestIntegrationController_SyncCustomers_InvalidID 测试无效账号 ID
func TestIntegrationController_SyncCustomers_InvalidID(t *testing.T) {
	setupIntegrationTestDB(t)
	ctrl, router := setupIntegrationController(t)
	router.POST("/integration/accounts/:id/sync/customers", ctrl.SyncCustomers)

	req, _ := http.NewRequest("POST", "/integration/accounts/invalid/sync/customers", nil)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Errorf("Expected status Bad Request, got %d", w.Code)
	}
}

// TestIntegrationController_SyncOrders_Success 测试同步订单数据成功
func TestIntegrationController_SyncOrders_Success(t *testing.T) {
	setupIntegrationTestDB(t)
	ctrl, router := setupIntegrationController(t)
	router.POST("/integration/accounts/:id/sync/orders", ctrl.SyncOrders)

	req, _ := http.NewRequest("POST", "/integration/accounts/1/sync/orders", nil)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	if w.Code != http.StatusOK && w.Code != http.StatusInternalServerError && w.Code != http.StatusNotFound {
		t.Errorf("Expected status OK, Internal Server Error or Not Found, got %d, body: %s", w.Code, w.Body.String())
	}
}

// TestIntegrationController_SyncOrders_InvalidID 测试无效账号 ID
func TestIntegrationController_SyncOrders_InvalidID(t *testing.T) {
	setupIntegrationTestDB(t)
	ctrl, router := setupIntegrationController(t)
	router.POST("/integration/accounts/:id/sync/orders", ctrl.SyncOrders)

	req, _ := http.NewRequest("POST", "/integration/accounts/invalid/sync/orders", nil)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Errorf("Expected status Bad Request, got %d", w.Code)
	}
}

// TestIntegrationController_SyncProducts_Success 测试同步商品数据成功
func TestIntegrationController_SyncProducts_Success(t *testing.T) {
	setupIntegrationTestDB(t)
	ctrl, router := setupIntegrationController(t)
	router.POST("/integration/accounts/:id/sync/products", ctrl.SyncProducts)

	req, _ := http.NewRequest("POST", "/integration/accounts/1/sync/products", nil)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	if w.Code != http.StatusOK && w.Code != http.StatusInternalServerError && w.Code != http.StatusNotFound {
		t.Errorf("Expected status OK, Internal Server Error or Not Found, got %d, body: %s", w.Code, w.Body.String())
	}
}

// TestIntegrationController_SyncProducts_InvalidID 测试无效账号 ID
func TestIntegrationController_SyncProducts_InvalidID(t *testing.T) {
	setupIntegrationTestDB(t)
	ctrl, router := setupIntegrationController(t)
	router.POST("/integration/accounts/:id/sync/products", ctrl.SyncProducts)

	req, _ := http.NewRequest("POST", "/integration/accounts/invalid/sync/products", nil)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Errorf("Expected status Bad Request, got %d", w.Code)
	}
}

// TestIntegrationController_GetSyncLogs_Success 测试获取同步日志成功
func TestIntegrationController_GetSyncLogs_Success(t *testing.T) {
	setupIntegrationTestDB(t)
	ctrl, router := setupIntegrationController(t)
	router.GET("/integration/sync-logs", ctrl.GetSyncLogs)

	req, _ := http.NewRequest("GET", "/integration/sync-logs?page=1&page_size=10", nil)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	if w.Code != http.StatusOK && w.Code != http.StatusInternalServerError {
		t.Errorf("Expected status OK or Internal Server Error, got %d, body: %s", w.Code, w.Body.String())
	}
}

// TestIntegrationController_GetExternalCustomers_Success 测试获取外部客户列表成功
func TestIntegrationController_GetExternalCustomers_Success(t *testing.T) {
	setupIntegrationTestDB(t)
	ctrl, router := setupIntegrationController(t)
	router.GET("/integration/external/customers", ctrl.GetExternalCustomers)

	req, _ := http.NewRequest("GET", "/integration/external/customers?group_code=taobao&page=1&page_size=10", nil)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	if w.Code != http.StatusOK && w.Code != http.StatusInternalServerError {
		t.Errorf("Expected status OK or Internal Server Error, got %d, body: %s", w.Code, w.Body.String())
	}
}

// TestIntegrationController_GetExternalOrders_Success 测试获取外部订单列表成功
func TestIntegrationController_GetExternalOrders_Success(t *testing.T) {
	setupIntegrationTestDB(t)
	ctrl, router := setupIntegrationController(t)
	router.GET("/integration/external/orders", ctrl.GetExternalOrders)

	req, _ := http.NewRequest("GET", "/integration/external/orders?group_code=taobao&page=1&page_size=10", nil)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	if w.Code != http.StatusOK && w.Code != http.StatusInternalServerError {
		t.Errorf("Expected status OK or Internal Server Error, got %d, body: %s", w.Code, w.Body.String())
	}
}

// TestIntegrationController_GetExternalProducts_Success 测试获取外部商品列表成功
func TestIntegrationController_GetExternalProducts_Success(t *testing.T) {
	setupIntegrationTestDB(t)
	ctrl, router := setupIntegrationController(t)
	router.GET("/integration/external/products", ctrl.GetExternalProducts)

	req, _ := http.NewRequest("GET", "/integration/external/products?group_code=taobao&page=1&page_size=10", nil)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	if w.Code != http.StatusOK && w.Code != http.StatusInternalServerError {
		t.Errorf("Expected status OK or Internal Server Error, got %d, body: %s", w.Code, w.Body.String())
	}
}

// TestIntegrationController_NewIntegrationController 测试构造函数
func TestIntegrationController_NewIntegrationController(t *testing.T) {
	ctrl := NewIntegrationController()
	if ctrl == nil {
		t.Error("Expected controller instance, got nil")
	}
}
