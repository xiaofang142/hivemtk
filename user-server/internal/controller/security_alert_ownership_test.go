package controller

// S026-01（BOLA）回归：安全告警的 resolve/ignore 必须校验归属。
//
// 两条路由前缀（/api/auth/security-alerts 与 /api/auth/anomaly/alerts）
// 都转发到同一 service，所以两个控制器各测一遍写口；判据是"别人的告警
// 404 且库里的 status/resolved_by 没动"，不是只看状态码。

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/db"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/pkg/utils"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

func setupSecurityAlertTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	database := testutil.NewTestDB(t,
		&model.SystemUser{},
		&model.SecurityAlert{},
		&model.OperationLog{},
	)
	db.SetTestDB(database)
	return database
}

func withIdentity(uid uint, role string) gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Set("user_id", uid)
		c.Set("role", role)
		c.Next()
	}
}

func seedSecurityAlert(t *testing.T, database *gorm.DB, userID uint, title string) *model.SecurityAlert {
	t.Helper()
	alert := &model.SecurityAlert{
		UserID:    userID,
		Username:  "victim",
		AlertType: model.AlertTypeAbnormalLogin,
		RiskLevel: model.RiskLevelHigh,
		Title:     title,
		Status:    model.SecurityAlertStatusOpen,
	}
	if err := database.Create(alert).Error; err != nil {
		t.Fatalf("写入告警失败: %v", err)
	}
	return alert
}

func assertAlertUntouched(t *testing.T, database *gorm.DB, alertID uint) {
	t.Helper()
	var got model.SecurityAlert
	if err := database.First(&got, alertID).Error; err != nil {
		t.Fatalf("读回告警失败: %v", err)
	}
	if got.Status != model.SecurityAlertStatusOpen {
		t.Errorf("越权请求改动了 status: %s", got.Status)
	}
	if got.ResolvedBy != 0 {
		t.Errorf("越权请求写入了 resolved_by=%d", got.ResolvedBy)
	}
	if got.ResolvedAt != nil {
		t.Error("越权请求写入了 resolved_at")
	}
}

// TestSecurityAlertResolveOwner_AnomalyRoute 非管理员处理他人告警 → 404，库不变。
func TestSecurityAlertResolveOwner_AnomalyRoute(t *testing.T) {
	database := setupSecurityAlertTestDB(t)
	alert := seedSecurityAlert(t, database, 1, "victim-alert")

	ctrl := NewAnomalyLoginDetectorController()
	r := setupGinEngine()
	r.POST("/api/auth/anomaly/alerts/:id/resolve", withIdentity(2, "staff"), ctrl.ResolveAlert)

	req := httptest.NewRequest("POST", "/api/auth/anomaly/alerts/"+strconv.FormatUint(uint64(alert.ID), 10)+"/resolve", nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	if w.Code != http.StatusNotFound {
		t.Fatalf("他人告警应 404，实得 %d / %s", w.Code, w.Body.String())
	}
	assertAlertUntouched(t, database, alert.ID)
}

// TestSecurityAlertIgnoreOwner_AnomalyRoute 非管理员忽略他人告警 → 404，库不变。
func TestSecurityAlertIgnoreOwner_AnomalyRoute(t *testing.T) {
	database := setupSecurityAlertTestDB(t)
	alert := seedSecurityAlert(t, database, 1, "victim-alert")

	ctrl := NewAnomalyLoginDetectorController()
	r := setupGinEngine()
	r.POST("/api/auth/anomaly/alerts/:id/ignore", withIdentity(2, "staff"), ctrl.IgnoreAlert)

	req := httptest.NewRequest("POST", "/api/auth/anomaly/alerts/"+strconv.FormatUint(uint64(alert.ID), 10)+"/ignore", nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	if w.Code != http.StatusNotFound {
		t.Fatalf("他人告警应 404，实得 %d / %s", w.Code, w.Body.String())
	}
	assertAlertUntouched(t, database, alert.ID)
}

// TestSecurityAlertResolveOwner_AuthRoute /api/auth/security-alerts 前缀同样收口。
func TestSecurityAlertResolveOwner_AuthRoute(t *testing.T) {
	database := setupSecurityAlertTestDB(t)
	alert := seedSecurityAlert(t, database, 1, "victim-alert")

	ctrl := NewAuthController()
	r := setupGinEngine()
	r.POST("/api/auth/security-alerts/:id/resolve", withIdentity(2, "staff"), ctrl.ResolveSecurityAlert)

	req := httptest.NewRequest("POST", "/api/auth/security-alerts/"+strconv.FormatUint(uint64(alert.ID), 10)+"/resolve", nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	if w.Code != http.StatusNotFound {
		t.Fatalf("他人告警应 404，实得 %d / %s", w.Code, w.Body.String())
	}
	assertAlertUntouched(t, database, alert.ID)
}

// TestSecurityAlertResolveOwner_SelfAndAdmin 正对照：本人与管理员都能处理。
func TestSecurityAlertResolveOwner_SelfAndAdmin(t *testing.T) {
	database := setupSecurityAlertTestDB(t)
	own := seedSecurityAlert(t, database, 1, "own-alert")
	adminAlert := seedSecurityAlert(t, database, 1, "admin-alert")

	ctrl := NewAnomalyLoginDetectorController()

	r := setupGinEngine()
	r.POST("/api/auth/anomaly/alerts/:id/resolve", withIdentity(1, "staff"), ctrl.ResolveAlert)
	req := httptest.NewRequest("POST", "/api/auth/anomaly/alerts/"+strconv.FormatUint(uint64(own.ID), 10)+"/resolve", nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("本人处理自己的告警应 200，实得 %d / %s", w.Code, w.Body.String())
	}
	var resolved model.SecurityAlert
	if err := database.First(&resolved, own.ID).Error; err != nil {
		t.Fatalf("读回告警失败: %v", err)
	}
	if resolved.Status != model.SecurityAlertStatusResolved || resolved.ResolvedBy != 1 {
		t.Errorf("本人处理未落库: status=%s resolved_by=%d", resolved.Status, resolved.ResolvedBy)
	}

	adminRouter := setupGinEngine()
	adminRouter.POST("/api/auth/anomaly/alerts/:id/resolve", withIdentity(99, "admin"), ctrl.ResolveAlert)
	req = httptest.NewRequest("POST", "/api/auth/anomaly/alerts/"+strconv.FormatUint(uint64(adminAlert.ID), 10)+"/resolve", nil)
	w = httptest.NewRecorder()
	adminRouter.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("管理员应可处理任意告警，实得 %d / %s", w.Code, w.Body.String())
	}
	var adminResolved model.SecurityAlert
	if err := database.First(&adminResolved, adminAlert.ID).Error; err != nil {
		t.Fatalf("读回告警失败: %v", err)
	}
	if adminResolved.Status != model.SecurityAlertStatusResolved || adminResolved.ResolvedBy != 99 {
		t.Errorf("管理员处理未落库: status=%s resolved_by=%d", adminResolved.Status, adminResolved.ResolvedBy)
	}
}

// TestSecurityAlertResolveOwner_NotFound 不存在的告警回 404（与越权同一响应）。
func TestSecurityAlertResolveOwner_NotFound(t *testing.T) {
	setupSecurityAlertTestDB(t)
	ctrl := NewAnomalyLoginDetectorController()
	r := setupGinEngine()
	r.POST("/api/auth/anomaly/alerts/:id/resolve", withIdentity(1, "staff"), ctrl.ResolveAlert)

	req := httptest.NewRequest("POST", "/api/auth/anomaly/alerts/999999/resolve", nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusNotFound {
		t.Fatalf("不存在的告警应 404，实得 %d / %s", w.Code, w.Body.String())
	}

	var body map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &body)
	if body["code"] != string(utils.ErrorCodeNotFound) {
		t.Errorf("业务码应为 %s，实得 %v", utils.ErrorCodeNotFound, body["code"])
	}
}
