package service

// system_user_admin_revoke_test.go F-S101-02 回归：
// 管理员侧 UpdateByAdmin 改角色/启停状态时，必须像 UpdateUser / DeleteByAdmin
// 一样作废目标用户此前签发的全部 JWT（role/scope 写在令牌里，旧令牌最长 24h
// 仍带着旧权限）。动态用例用纯内存假仓储 + 水位线断言，全程不连库；静态用例
// 钉住"权限判据基于变更前原值 + 吊销在成功保存之后"的形状。

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"hivemtk-user/internal/model"

	"gorm.io/gorm"
)

// adminRevokeRepo 在 fakeRevocationRepo 之上补 UpdateGuarded 的两阶段语义：
// 守卫回调拿到库内现值副本，服务层把 target 整行拷进去。
type adminRevokeRepo struct {
	*fakeRevocationRepo
	guardedCalls int
}

func (f *adminRevokeRepo) UpdateGuarded(_ context.Context, id uint, mutate func(current *model.SystemUser) error) error {
	u, ok := f.users[id]
	if !ok {
		return gorm.ErrRecordNotFound
	}
	current := *u
	if err := mutate(&current); err != nil {
		return err
	}
	f.users[id] = &current
	f.guardedCalls++
	return nil
}

func newAdminRevokeRepo(users ...*model.SystemUser) *adminRevokeRepo {
	return &adminRevokeRepo{fakeRevocationRepo: newFakeRevocationRepo(users...)}
}

// TestSystemUserAdminRevoke_RoleChange 管理员把普通用户提升为超管 ⇒ 吊销。
func TestSystemUserAdminRevoke_RoleChange(t *testing.T) {
	const uid = uint(940201)
	const actor = uint(940299)
	start := time.Now().Unix()
	svc := NewSystemUserServiceWithRepo(newAdminRevokeRepo(
		plainUser(actor, model.SystemUserRoleAdmin),
		plainUser(uid, model.SystemUserRoleUser),
	))
	seedStaleWatermark(t, uid)

	role := model.SystemUserRoleAdmin
	if _, err := svc.UpdateByAdmin(context.Background(), actor, uid, &UpdateUserByAdminRequest{Role: &role}); err != nil {
		t.Fatalf("UpdateByAdmin(改角色) 失败: %v", err)
	}
	assertWatermarkAdvanced(t, uid, start)
}

// TestSystemUserAdminRevoke_StatusChange 管理员禁用账号 ⇒ 吊销。
func TestSystemUserAdminRevoke_StatusChange(t *testing.T) {
	const uid = uint(940202)
	const actor = uint(940298)
	start := time.Now().Unix()
	svc := NewSystemUserServiceWithRepo(newAdminRevokeRepo(
		plainUser(actor, model.SystemUserRoleAdmin),
		plainUser(uid, model.SystemUserRoleUser),
	))
	seedStaleWatermark(t, uid)

	status := 0
	if _, err := svc.UpdateByAdmin(context.Background(), actor, uid, &UpdateUserByAdminRequest{Status: &status}); err != nil {
		t.Fatalf("UpdateByAdmin(禁用) 失败: %v", err)
	}
	assertWatermarkAdvanced(t, uid, start)
}

// TestSystemUserAdminRevoke_PhoneOnlyNoRevoke 只改手机号不该把人踢下线。
func TestSystemUserAdminRevoke_PhoneOnlyNoRevoke(t *testing.T) {
	const uid = uint(940203)
	const actor = uint(940297)
	svc := NewSystemUserServiceWithRepo(newAdminRevokeRepo(
		plainUser(actor, model.SystemUserRoleAdmin),
		plainUser(uid, model.SystemUserRoleUser),
	))
	seedStaleWatermark(t, uid)

	phone := "13800000000"
	if _, err := svc.UpdateByAdmin(context.Background(), actor, uid, &UpdateUserByAdminRequest{Phone: &phone}); err != nil {
		t.Fatalf("UpdateByAdmin(仅改手机号) 失败: %v", err)
	}
	assertNoRevocation(t, uid)
}

// TestSystemUserAdminRevoke_Static 静态判据：有人把吊销删掉、改成无条件吊销，
// 或把判据改成"拿已被改写的 target 比较"时，即使动态替身未覆盖也会红。
func TestSystemUserAdminRevoke_Static(t *testing.T) {
	const path = "system_user.go"
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("读 %s 失败: %v", path, err)
	}
	code := goCodeOnly(t, path, raw)
	const signature = "func (s *SystemUserService) UpdateByAdmin("
	start := strings.Index(code, signature)
	if start < 0 {
		t.Fatalf("%s 中找不到 UpdateByAdmin（签名变更需同步本判据）", path)
	}
	rest := code[start:]
	end := strings.Index(rest, "\n}")
	if end < 0 {
		t.Fatal("找不到 UpdateByAdmin 函数结尾")
	}
	body := rest[:end]

	const revoke = "utils.RevokeUserTokens(ctx, targetID)"
	if !strings.Contains(body, revoke) {
		t.Fatal("UpdateByAdmin 权限变更后必须吊销目标用户的令牌")
	}
	if !strings.Contains(body, "originalRole, originalStatus := target.Role, target.Status") {
		t.Error("必须在改动 target 前保存原角色/状态，否则判据恒假")
	}
	if !strings.Contains(body, "req.Role != nil && *req.Role != originalRole") ||
		!strings.Contains(body, "req.Status != nil && *req.Status != originalStatus") {
		t.Error("privilegeChanged 必须同时覆盖 role/status 的真实变化")
	}
	if !strings.Contains(body, "if privilegeChanged") {
		t.Error("吊销必须只在权限字段真实变化时发生（只改资料不得踢人）")
	}
	guarded := strings.Index(body, "if err := s.repo.UpdateGuarded(")
	privilege := strings.Index(body, "privilegeChanged :=")
	revokePos := strings.Index(body, revoke)
	if guarded < 0 || privilege < 0 || revokePos < 0 || !(privilege < guarded && guarded < revokePos) {
		t.Error("判据须基于原值计算，且吊销必须发生在 UpdateGuarded 成功之后")
	}
}
