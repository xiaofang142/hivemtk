package controller

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/repository"
	"hivemtk-user/internal/service"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

// profileRepo 是 controller 层测试用的 SystemUserRepository 替身，
// 只实现 UpdateOwnProfile 会调用的方法；其余保持零值以放大误调用。
type profileRepo struct {
	current *model.SystemUser
	saved   *model.SystemUser
}

func (r *profileRepo) GetByID(context.Context, uint) (*model.SystemUser, error) {
	cp := *r.current
	return &cp, nil
}
func (r *profileRepo) EmailExists(context.Context, string, uint) (bool, error) {
	return false, nil
}
func (r *profileRepo) UpdateGuarded(_ context.Context, _ uint, mutate func(current *model.SystemUser) error) error {
	row := *r.current
	if err := mutate(&row); err != nil {
		return err
	}
	r.saved = &row
	return nil
}
func (r *profileRepo) Create(context.Context, *model.SystemUser) error { return nil }
func (r *profileRepo) Update(context.Context, *model.SystemUser) error { return nil }
func (r *profileRepo) Delete(context.Context, uint) error              { return nil }
func (r *profileRepo) GetByUsername(context.Context, string) (*model.SystemUser, error) {
	return nil, gorm.ErrRecordNotFound
}
func (r *profileRepo) GetByEmail(context.Context, string) (*model.SystemUser, error) {
	return nil, gorm.ErrRecordNotFound
}
func (r *profileRepo) List(context.Context, int, int) ([]*model.SystemUser, int64, error) {
	return nil, 0, nil
}
func (r *profileRepo) ListFiltered(context.Context, string, string, int, int) ([]*model.SystemUser, int64, error) {
	return nil, 0, nil
}
func (r *profileRepo) SearchUsers(context.Context, string, int, int) ([]*model.SystemUser, int64, error) {
	return nil, 0, nil
}
func (r *profileRepo) Count(context.Context) (int64, error) { return 0, nil }
func (r *profileRepo) UsernameExists(context.Context, string, uint) (bool, error) {
	return false, nil
}
func (r *profileRepo) GetFirstAdminUsername(context.Context) (string, error) { return "", nil }
func (r *profileRepo) GetUpdatedAt(context.Context, uint) (*time.Time, error) {
	return nil, nil
}
func (r *profileRepo) ListByRole(context.Context, string, int, int) ([]*model.SystemUser, int64, error) {
	return nil, 0, nil
}
func (r *profileRepo) CountByRole(context.Context, string) (int64, error) { return 0, nil }
func (r *profileRepo) CountByRoles(context.Context, []string) (map[string]int64, error) {
	return nil, nil
}
func (r *profileRepo) CountAdmins(context.Context) (int64, error) { return 0, nil }
func (r *profileRepo) DeleteSafe(context.Context, uint) error     { return nil }
func (r *profileRepo) SetEnabled(context.Context, uint, bool) error {
	return nil
}
func (r *profileRepo) SetEnabledGuarded(context.Context, uint, bool) error { return nil }
func (r *profileRepo) CountEnabledAdmins(context.Context) (int64, error)   { return 0, nil }
func (r *profileRepo) UpdatePassword(context.Context, uint, string) error  { return nil }
func (r *profileRepo) ResolveByEmailGlobal(context.Context, string) (*model.SystemUser, error) {
	return nil, gorm.ErrRecordNotFound
}
func (r *profileRepo) FindByUsernameAnyTenant(context.Context, string, int) ([]*model.SystemUser, error) {
	return nil, nil
}
func (r *profileRepo) FindByUsernameInTenant(context.Context, uint, string) (*model.SystemUser, error) {
	return nil, gorm.ErrRecordNotFound
}
func (r *profileRepo) EmailExistsGlobal(context.Context, string) (bool, error) {
	return false, nil
}
func (r *profileRepo) GetEmailByID(context.Context, uint) (string, error) { return "", nil }
func (r *profileRepo) Stats(context.Context) (*repository.SystemUserStats, error) {
	return &repository.SystemUserStats{}, nil
}

// TestAuthProfileController_UsesTokenUserAndWhitelist 验证 controller：
//   - user_id 只从 gin.Context（JWT 注入）取，body 里的 id/role 等字段被忽略；
//   - 请求体里夹带的提权字段不会写进库。
func TestAuthProfileController_UsesTokenUserAndWhitelist(t *testing.T) {
	gin.SetMode(gin.TestMode)
	repo := &profileRepo{current: &model.SystemUser{
		ID: 42, TenantID: 7, Username: "staff", Password: "hashed",
		Role: "staff", Status: 1, Enabled: true,
	}}
	ctrl := &AuthController{authService: service.NewAuthServiceWithRepo(repo)}

	r := gin.New()
	r.PUT("/profile", func(c *gin.Context) {
		c.Set("user_id", uint(42)) // 模拟 JWTAuthMiddleware 的可信注入
		ctrl.UpdateProfile(c)
	})

	// body 故意夹带提权字段：struct 白名单应把它们全部丢弃。
	payload := map[string]any{
		"real_name": "新姓名", "email": "new@example.com", "phone": "13900139000",
		"id": 999, "user_id": 999, "role": "admin", "status": 0,
		"tenant_id": 99, "username": "hacked", "password": "pwned",
	}
	body, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPut, "/profile", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("期望 200，实际 %d（body=%s）", w.Code, w.Body.String())
	}
	if repo.saved == nil {
		t.Fatal("未落库")
	}
	if repo.saved.Role != "staff" || repo.saved.Status != 1 || !repo.saved.Enabled ||
		repo.saved.TenantID != 7 || repo.saved.Username != "staff" || repo.saved.Password != "hashed" {
		t.Fatalf("body 夹带的提权字段被写入: %+v", repo.saved)
	}
	if repo.saved.ID != 42 {
		t.Errorf("user_id 应来自 token(42)，实际 %d", repo.saved.ID)
	}
}

// TestAuthProfileController_MissingUserID 缺少登录态时必须 401。
func TestAuthProfileController_MissingUserID(t *testing.T) {
	gin.SetMode(gin.TestMode)
	ctrl := &AuthController{authService: service.NewAuthServiceWithRepo(&profileRepo{})}
	r := gin.New()
	r.PUT("/profile", ctrl.UpdateProfile)
	req := httptest.NewRequest(http.MethodPut, "/profile", strings.NewReader("{}"))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusUnauthorized {
		t.Errorf("缺少 user_id 期望 401，实际 %d", w.Code)
	}
}

// TestAuthProfileController_Source 静态判据：handler 不得读取 body 里的 user_id/id。
func TestAuthProfileController_Source(t *testing.T) {
	b, err := os.ReadFile("auth.go")
	if err != nil {
		t.Fatal(err)
	}
	src := string(b)
	const signature = "func (c *AuthController) UpdateProfile("
	start := strings.Index(src, signature)
	if start < 0 {
		t.Fatal("找不到 UpdateProfile handler")
	}
	body := src[start:]
	if end := strings.Index(body, "\nfunc "); end > 0 {
		body = body[:end]
	}
	if !strings.Contains(body, `ctx.Get("user_id")`) {
		t.Error("UpdateProfile 必须从 gin.Context 取可信 user_id")
	}
	if !strings.Contains(body, "service.UpdateProfileRequest") {
		t.Error("UpdateProfile 必须绑到只含三字段的 UpdateProfileRequest 白名单")
	}
}
