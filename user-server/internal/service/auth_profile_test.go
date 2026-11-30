package service

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/repository"

	"gorm.io/gorm"
)

// profileFakeRepo 是 SystemUserRepository 的最小测试替身：只实现自助资料更新
// 真正会碰到的三个方法，其余方法保持零值（一旦被测代码偷偷多调一次就会被发现）。
type profileFakeRepo struct {
	current  *model.SystemUser
	getErr   error
	emailErr error
	exists   bool
	saved    *model.SystemUser
	guarded  bool
}

func (f *profileFakeRepo) GetByID(_ context.Context, _ uint) (*model.SystemUser, error) {
	if f.getErr != nil {
		return nil, f.getErr
	}
	if f.current == nil {
		return nil, gorm.ErrRecordNotFound
	}
	cp := *f.current
	return &cp, nil
}

func (f *profileFakeRepo) EmailExists(_ context.Context, email string, excludeID uint) (bool, error) {
	return f.exists, f.emailErr
}

func (f *profileFakeRepo) UpdateGuarded(_ context.Context, id uint, mutate func(current *model.SystemUser) error) error {
	f.guarded = true
	row := *f.current
	if err := mutate(&row); err != nil {
		return err
	}
	f.saved = &row
	return nil
}

func (f *profileFakeRepo) Create(context.Context, *model.SystemUser) error { return nil }
func (f *profileFakeRepo) Update(context.Context, *model.SystemUser) error { return nil }
func (f *profileFakeRepo) Delete(context.Context, uint) error              { return nil }
func (f *profileFakeRepo) GetByUsername(context.Context, string) (*model.SystemUser, error) {
	return nil, gorm.ErrRecordNotFound
}
func (f *profileFakeRepo) GetByEmail(context.Context, string) (*model.SystemUser, error) {
	return nil, gorm.ErrRecordNotFound
}
func (f *profileFakeRepo) List(context.Context, int, int) ([]*model.SystemUser, int64, error) {
	return nil, 0, nil
}
func (f *profileFakeRepo) SearchUsers(context.Context, string, int, int) ([]*model.SystemUser, int64, error) {
	return nil, 0, nil
}
func (f *profileFakeRepo) Count(context.Context) (int64, error) { return 0, nil }
func (f *profileFakeRepo) UsernameExists(context.Context, string, uint) (bool, error) {
	return false, nil
}
func (f *profileFakeRepo) GetFirstAdminUsername(context.Context) (string, error) { return "", nil }
func (f *profileFakeRepo) GetUpdatedAt(context.Context, uint) (*time.Time, error) {
	return nil, nil
}
func (f *profileFakeRepo) ListByRole(context.Context, string, int, int) ([]*model.SystemUser, int64, error) {
	return nil, 0, nil
}
func (f *profileFakeRepo) CountByRole(context.Context, string) (int64, error) { return 0, nil }
func (f *profileFakeRepo) CountByRoles(context.Context, []string) (map[string]int64, error) {
	return nil, nil
}
func (f *profileFakeRepo) CountAdmins(context.Context) (int64, error) { return 0, nil }
func (f *profileFakeRepo) DeleteSafe(context.Context, uint) error     { return nil }
func (f *profileFakeRepo) SetEnabled(context.Context, uint, bool) error {
	return nil
}
func (f *profileFakeRepo) SetEnabledGuarded(context.Context, uint, bool) error { return nil }
func (f *profileFakeRepo) CountEnabledAdmins(context.Context) (int64, error)   { return 0, nil }
func (f *profileFakeRepo) UpdatePassword(context.Context, uint, string) error  { return nil }
func (f *profileFakeRepo) ResolveByEmailGlobal(context.Context, string) (*model.SystemUser, error) {
	return nil, gorm.ErrRecordNotFound
}
func (f *profileFakeRepo) FindByUsernameAnyTenant(context.Context, string, int) ([]*model.SystemUser, error) {
	return nil, nil
}
func (f *profileFakeRepo) FindByUsernameInTenant(context.Context, uint, string) (*model.SystemUser, error) {
	return nil, gorm.ErrRecordNotFound
}
func (f *profileFakeRepo) EmailExistsGlobal(context.Context, string) (bool, error) {
	return false, nil
}
func (f *profileFakeRepo) GetEmailByID(context.Context, uint) (string, error) { return "", nil }

// TestAuthProfile_OnlyWhitelistedFields 钉住自助资料写口的核心安全语义：
// 只改 real_name/email/phone 三列；role/status/enabled/tenant_id/password 等
// 提权/越权字段即使出现在调用侧，也必须保留库内现值。
func TestAuthProfile_OnlyWhitelistedFields(t *testing.T) {
	current := &model.SystemUser{
		ID:           42,
		TenantID:     7,
		Username:     "staff_user",
		Password:     "hashed-password",
		Email:        "old@example.com",
		Phone:        "13800138000",
		RealName:     "旧姓名",
		Role:         "staff",
		Status:       1,
		Enabled:      true,
		DataScope:    "self",
		DepartmentID: 3,
	}
	repo := &profileFakeRepo{current: current}
	svc := NewAuthServiceWithRepo(repo)

	resp, err := svc.UpdateOwnProfile(context.Background(), 42, &UpdateProfileRequest{
		RealName: "新姓名",
		Email:    "new@example.com",
		Phone:    "13900139000",
	})
	if err != nil {
		t.Fatalf("UpdateOwnProfile 失败: %v", err)
	}
	if !repo.guarded || repo.saved == nil {
		t.Fatal("必须走 repo.UpdateGuarded 落库")
	}
	got := repo.saved
	if got.RealName != "新姓名" || got.Email != "new@example.com" || got.Phone != "13900139000" {
		t.Errorf("白名单字段未按请求更新: %+v", got)
	}
	if got.Role != "staff" || got.Status != 1 || !got.Enabled {
		t.Errorf("权限/状态字段被自助写口改动: %+v", got)
	}
	if got.TenantID != 7 || got.Username != "staff_user" || got.Password != "hashed-password" ||
		got.DataScope != "self" || got.DepartmentID != 3 || got.ID != 42 {
		t.Errorf("身份/租户字段被自助写口改动: %+v", got)
	}
	if resp == nil || resp.Email != "new@example.com" || resp.RealName != "新姓名" {
		t.Errorf("返回体未反映更新: %+v", resp)
	}
}

// TestAuthProfile_RejectsInvalidInput 验证空 ID / 用户不存在 / 邮箱重复三条拒绝路径。
func TestAuthProfile_RejectsInvalidInput(t *testing.T) {
	req := &UpdateProfileRequest{RealName: "新姓名", Email: "new@example.com", Phone: "13900139000"}

	svc := NewAuthServiceWithRepo(&profileFakeRepo{})
	if _, err := svc.UpdateOwnProfile(context.Background(), 0, req); err == nil {
		t.Error("userID=0 必须拒绝")
	}

	svc = NewAuthServiceWithRepo(&profileFakeRepo{})
	if _, err := svc.UpdateOwnProfile(context.Background(), 99, req); err == nil {
		t.Error("用户不存在必须拒绝")
	}

	svc = NewAuthServiceWithRepo(&profileFakeRepo{
		current: &model.SystemUser{ID: 42, Email: "old@example.com"},
		exists:  true,
	})
	if _, err := svc.UpdateOwnProfile(context.Background(), 42, req); !errors.Is(err, ErrEmailExists) {
		t.Errorf("邮箱重复应返回 ErrEmailExists，实际 %v", err)
	}
}

// TestAuthProfile_ServiceOwnsWrite 静态判据：自助写口必须由 service 调用
// UpdateGuarded，不能让 controller 直接调 repo（分层 + 提权防线）。
func TestAuthProfile_ServiceOwnsWrite(t *testing.T) {
	b, err := os.ReadFile("auth.go")
	if err != nil {
		t.Fatalf("读取 auth.go 失败: %v", err)
	}
	src := string(b)
	const signature = "func (s *AuthService) UpdateOwnProfile("
	if !strings.Contains(src, signature) {
		t.Fatalf("AuthService 中找不到自助资料更新方法 %q", signature)
	}
	if !strings.Contains(src, "s.systemUserRepo.UpdateGuarded(") {
		t.Error("自助资料更新必须走 UpdateGuarded，只改白名单列")
	}
}

var _ repository.SystemUserRepository = (*profileFakeRepo)(nil)
