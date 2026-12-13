package controller

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"hivemtk-user/internal/dto"
	"hivemtk-user/internal/middleware"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/edition"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/repository"
	"hivemtk-user/internal/service"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

const editionControllerTenant = uint(95)

func buildEditionControllerRouter(database *gorm.DB, role string) *gin.Engine {
	svc := service.NewTenantEditionServiceWithRepo(repository.NewTenantEditionRepositoryWithDB(database))
	ctrl := NewChannelEditionController(svc)
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(func(c *gin.Context) {
		c.Request = c.Request.WithContext(tenant.WithTenantID(c.Request.Context(), editionControllerTenant))
		c.Set("role", role)
		c.Set("user_id", uint(5))
		c.Next()
	})
	r.GET("/api/channels/edition", ctrl.Get)
	r.PUT("/api/channels/edition", middleware.RequireAdminMiddleware(), ctrl.Set)
	r.DELETE("/api/channels/edition", middleware.RequireAdminMiddleware(), ctrl.Reset)
	return r
}

func doEditionJSON(r *gin.Engine, method, path string, body any) *httptest.ResponseRecorder {
	var buf bytes.Buffer
	if body != nil {
		_ = json.NewEncoder(&buf).Encode(body)
	}
	req, _ := http.NewRequest(method, path, &buf)
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

// decodeEditionStatus GET/PUT 统一回显三态：生效值、本地设置、心跳值。
func decodeEditionStatus(t *testing.T, w *httptest.ResponseRecorder) dto.ChannelEditionStatus {
	t.Helper()
	var env struct {
		Code int                      `json:"code"`
		Data dto.ChannelEditionStatus `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &env); err != nil {
		t.Fatalf("解析响应失败: %v body=%s", err, w.Body.String())
	}
	if env.Code != 0 {
		t.Fatalf("响应失败: %s", w.Body.String())
	}
	return env.Data
}

func TestChannelEditionController_AdminOnlyControl(t *testing.T) {
	t.Setenv("EDITION", "")
	t.Setenv("VERSION_TYPE", "")
	previousTestMode := middleware.IsTestMode
	middleware.IsTestMode = false
	previousEdition := edition.Current()
	edition.ResetForTest(edition.TypeOpensource)
	t.Cleanup(func() {
		middleware.IsTestMode = previousTestMode
		edition.ResetForTest(previousEdition)
	})

	database := testutil.NewTestDB(t, &model.TenantEditionSetting{})
	if database == nil {
		t.Fatal("测试库不可达：版本类型接口无法验证")
	}
	admin := buildEditionControllerRouter(database, "admin")
	member := buildEditionControllerRouter(database, "member")

	initial := decodeEditionStatus(t, doEditionJSON(admin, http.MethodGet, "/api/channels/edition", nil))
	if initial.Effective != edition.TypeOpensource {
		t.Fatalf("初始应为开源版：%+v", initial)
	}
	// 未设置本地值时不应有本地标记
	if initial.HasLocal {
		t.Fatalf("初始不应有本地设置：%+v", initial)
	}

	if w := doEditionJSON(member, http.MethodPut, "/api/channels/edition", map[string]string{"version_type": "custom"}); w.Code != http.StatusForbidden {
		t.Fatalf("非管理员设置版本类型应 403，实际 %d：%s", w.Code, w.Body.String())
	}
	if w := doEditionJSON(admin, http.MethodPut, "/api/channels/edition", map[string]string{"version_type": "enterprise-plus"}); w.Code != http.StatusBadRequest {
		t.Fatalf("非法版本类型应 400，实际 %d：%s", w.Code, w.Body.String())
	}

	if w := doEditionJSON(admin, http.MethodPut, "/api/channels/edition", map[string]string{"version_type": "custom"}); w.Code != http.StatusOK {
		t.Fatalf("管理员设置定制版应 200，实际 %d：%s", w.Code, w.Body.String())
	}
	updated := decodeEditionStatus(t, doEditionJSON(admin, http.MethodGet, "/api/channels/edition", nil))
	if updated.Effective != edition.TypeCustom || !updated.HasLocal {
		t.Fatalf("设置后应为本地定制版：%+v", updated)
	}
	// 保存后 source 明确为 local
	if updated.Source != edition.SourceLocal {
		t.Fatalf("设置后来源应为 local：%+v", updated)
	}

	if w := doEditionJSON(admin, http.MethodPut, "/api/channels/edition", map[string]string{"version_type": "opensource"}); w.Code != http.StatusOK {
		t.Fatalf("管理员改回开源版应 200，实际 %d：%s", w.Code, w.Body.String())
	}
	reverted := decodeEditionStatus(t, doEditionJSON(member, http.MethodGet, "/api/channels/edition", nil))
	if reverted.Effective != edition.TypeOpensource || !reverted.HasLocal {
		t.Fatalf("改回后应为本地开源版：%+v", reverted)
	}
}

// TestChannelEditionController_ResetToPlatformDefault 验证「恢复跟随平台」：
// 清除本地设置后 has_local 变 false，生效值回落进程状态。
func TestChannelEditionController_ResetToPlatformDefault(t *testing.T) {
	t.Setenv("EDITION", "")
	t.Setenv("VERSION_TYPE", "")
	previousTestMode := middleware.IsTestMode
	middleware.IsTestMode = false
	previousEdition := edition.Current()
	edition.ResetForTest(edition.TypeOpensource)
	t.Cleanup(func() {
		middleware.IsTestMode = previousTestMode
		edition.ResetForTest(previousEdition)
	})

	database := testutil.NewTestDB(t, &model.TenantEditionSetting{})
	if database == nil {
		t.Fatal("测试库不可达：版本类型接口无法验证")
	}
	admin := buildEditionControllerRouter(database, "admin")
	member := buildEditionControllerRouter(database, "member")

	if w := doEditionJSON(admin, http.MethodPut, "/api/channels/edition", map[string]string{"version_type": "custom"}); w.Code != http.StatusOK {
		t.Fatalf("设置定制版应 200，实际 %d：%s", w.Code, w.Body.String())
	}
	afterSet := decodeEditionStatus(t, doEditionJSON(member, http.MethodGet, "/api/channels/edition", nil))
	if !afterSet.HasLocal || afterSet.Effective != edition.TypeCustom {
		t.Fatalf("设置后应有本地值 custom：%+v", afterSet)
	}

	if w := doEditionJSON(member, http.MethodDelete, "/api/channels/edition", nil); w.Code != http.StatusForbidden {
		t.Fatalf("非管理员重置应 403，实际 %d", w.Code)
	}
	if w := doEditionJSON(admin, http.MethodDelete, "/api/channels/edition", nil); w.Code != http.StatusOK {
		t.Fatalf("管理员重置应 200，实际 %d：%s", w.Code, w.Body.String())
	}
	afterReset := decodeEditionStatus(t, doEditionJSON(member, http.MethodGet, "/api/channels/edition", nil))
	if afterReset.HasLocal {
		t.Fatalf("重置后不应有本地值：%+v", afterReset)
	}
	if afterReset.Effective != edition.Current() {
		t.Fatalf("重置后应回落进程状态 %s，实际 %s", edition.Current(), afterReset.Effective)
	}
}
