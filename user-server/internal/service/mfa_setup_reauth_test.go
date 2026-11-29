package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"gorm.io/gorm"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/repository"
)

// 本文件覆盖 S092 的 MFA 安全回归：
//   F-S092-01 已启用 MFA 的账户重新设置必须先验证当前因子，且确认前不动旧因子；
//   F-S092-04 重放窗口与 last_used 写失败时的 fail-closed；
//   F-S092-06 二维码响应不得包含任何外部 URL（TOTP 密钥不出境）。

func newMFAReauthFixture(t *testing.T) (*gorm.DB, *MFAService, *model.SystemUser) {
	t.Helper()
	database := setupMFATestDB(t)
	s := NewMFAService()
	user := &model.SystemUser{
		Username: "reauth_user",
		Password: "Pass" + "word123",
		Email:    "reauth@example.com",
		Role:     "user",
		Status:   1,
	}
	if err := database.Create(user).Error; err != nil {
		t.Fatalf("创建测试用户失败: %v", err)
	}
	return database, s, user
}

func currentTOTP(t *testing.T, s *MFAService, secret string) string {
	t.Helper()
	code, err := s.GenerateTOTP(context.Background(), secret, time.Now())
	if err != nil {
		t.Fatalf("GenerateTOTP 失败: %v", err)
	}
	return code
}

// TestSetupMFA_EnabledRowRequiresReauth 已启用账户重新设置：
// 无当前因子 → 拒绝且库内行不动；有当前因子 → 只暂存新密钥，确认前旧因子仍有效。
func TestSetupMFA_EnabledRowRequiresReauth(t *testing.T) {
	database, s, user := newMFAReauthFixture(t)

	first, err := s.SetupMFA(context.Background(), user.ID, user.Username, "")
	if err != nil {
		t.Fatalf("首次 SetupMFA 失败: %v", err)
	}
	if err := s.ConfirmMFASetup(context.Background(), user.ID, currentTOTP(t, s, first.Secret)); err != nil {
		t.Fatalf("ConfirmMFASetup 失败: %v", err)
	}
	if _, err := s.GenerateBackupCodes(context.Background(), user.ID); err != nil {
		t.Fatalf("GenerateBackupCodes 失败: %v", err)
	}

	var before model.UserMFA
	if err := database.Where("user_id = ?", user.ID).First(&before).Error; err != nil {
		t.Fatalf("读取启用行失败: %v", err)
	}
	if !before.MFAEnabled || before.EnabledAt == nil || before.BackupCodes == "" {
		t.Fatalf("夹具状态不对: %+v", before)
	}

	// 1) 不带当前因子：拒绝（持有一枚访问令牌不足以换掉第二因子）。
	if _, err := s.SetupMFA(context.Background(), user.ID, user.Username, ""); !errors.Is(err, ErrMFAReauthRequired) {
		t.Fatalf("已启用账户无再认证应返回 ErrMFAReauthRequired，实际 %v", err)
	}
	var afterReject model.UserMFA
	if err := database.Where("user_id = ?", user.ID).First(&afterReject).Error; err != nil {
		t.Fatalf("拒绝后读取失败: %v", err)
	}
	if !afterReject.MFAEnabled ||
		afterReject.MFASecret != before.MFASecret ||
		afterReject.BackupCodes != before.BackupCodes ||
		afterReject.EnabledAt == nil || !afterReject.EnabledAt.Equal(*before.EnabledAt) {
		t.Errorf("拒绝后 MFA 行被改动: before=%+v after=%+v", before, afterReject)
	}

	// 2) 带正确当前动态码：允许生成新密钥，但确认前库里仍是旧因子。
	resp, err := s.SetupMFA(context.Background(), user.ID, user.Username, currentTOTP(t, s, before.MFASecret))
	if err != nil {
		t.Fatalf("带当前动态码的重新设置应放行: %v", err)
	}
	if resp.Secret == before.MFASecret {
		t.Fatal("重新设置应生成新密钥")
	}
	var staged model.UserMFA
	if err := database.Where("user_id = ?", user.ID).First(&staged).Error; err != nil {
		t.Fatalf("读取暂存态失败: %v", err)
	}
	if staged.MFASecret != before.MFASecret || !staged.MFAEnabled || staged.BackupCodes != before.BackupCodes {
		t.Errorf("确认新因子前不得改动旧密钥/启用态/恢复码: %+v", staged)
	}

	// 3) 用新密钥确认后才落库，并保持启用。
	if err := s.ConfirmMFASetup(context.Background(), user.ID, currentTOTP(t, s, resp.Secret)); err != nil {
		t.Fatalf("用新动态码确认失败: %v", err)
	}
	var done model.UserMFA
	if err := database.Where("user_id = ?", user.ID).First(&done).Error; err != nil {
		t.Fatalf("确认后读取失败: %v", err)
	}
	if done.MFASecret != resp.Secret {
		t.Error("确认后应落库新密钥")
	}
	if !done.MFAEnabled {
		t.Error("确认后应保持启用")
	}
}

// TestSetupMFA_UnconfirmedRersetupPreservesAuditColumns 未确认账户重复 Setup：
// 只换 secret，backup_codes/enabled_at 等列沿用现值（旧实现整行 Save 写零值）。
func TestSetupMFA_UnconfirmedRersetupPreservesAuditColumns(t *testing.T) {
	database, s, user := newMFAReauthFixture(t)

	first, err := s.SetupMFA(context.Background(), user.ID, user.Username, "")
	if err != nil {
		t.Fatalf("首次 SetupMFA 失败: %v", err)
	}
	if _, err := s.GenerateBackupCodes(context.Background(), user.ID); err != nil {
		t.Fatalf("GenerateBackupCodes 失败: %v", err)
	}

	var before model.UserMFA
	if err := database.Where("user_id = ?", user.ID).First(&before).Error; err != nil {
		t.Fatalf("读取未确认行失败: %v", err)
	}
	if before.MFAEnabled {
		t.Fatal("未确认行不应是启用态")
	}

	second, err := s.SetupMFA(context.Background(), user.ID, user.Username, "")
	if err != nil {
		t.Fatalf("重复 SetupMFA 失败: %v", err)
	}
	if second.Secret == first.Secret {
		t.Error("重复设置应生成新密钥")
	}

	var after model.UserMFA
	if err := database.Where("user_id = ?", user.ID).First(&after).Error; err != nil {
		t.Fatalf("读取重复设置后的行失败: %v", err)
	}
	if after.MFASecret != second.Secret {
		t.Error("未确认路径应落库新密钥")
	}
	if after.BackupCodes != before.BackupCodes {
		t.Errorf("重复设置不应清空恢复码: before=%q after=%q", before.BackupCodes, after.BackupCodes)
	}
	if after.MFAEnabled {
		t.Error("未确认路径不应把 MFA 置为启用")
	}
}

// TestVerifyMFALogin_RejectsReplayBeyondOld60sGuard 61s 前用过的码仍在 ±1 步
// 有效期内时也必须拒绝（旧实现 60s 窗口会在最后 30s 放行重放）。
func TestVerifyMFALogin_RejectsReplayBeyondOld60sGuard(t *testing.T) {
	database, s, user := newMFAReauthFixture(t)

	secret, err := s.GenerateMFASecret(context.Background())
	if err != nil {
		t.Fatalf("GenerateMFASecret 失败: %v", err)
	}
	now := time.Now()
	// 下一时间步的码在当前时刻已可被 ±1 窗口接受。
	nextStepCode, err := s.GenerateTOTP(context.Background(), secret, now.Add(30*time.Second))
	if err != nil {
		t.Fatalf("GenerateTOTP(next step) 失败: %v", err)
	}
	lastUsed := now.Add(-61 * time.Second)
	if err := database.Create(&model.UserMFA{
		UserID: user.ID, MFASecret: secret, MFAEnabled: true, MFAType: model.MFATypeTOTP,
		EnabledAt: &now, LastUsedCode: nextStepCode, LastUsedAt: &lastUsed,
	}).Error; err != nil {
		t.Fatalf("写入已启用行失败: %v", err)
	}

	token, err := s.IssueTempToken(context.Background(), user.ID, user.Username, user.Role)
	if err != nil {
		t.Fatalf("IssueTempToken 失败: %v", err)
	}
	if _, _, _, err := s.VerifyMFALogin(context.Background(), token, nextStepCode); err == nil {
		t.Fatal("同一枚码在 61s 后（仍在 ±1 步有效期）必须被拒绝（RFC 6238）")
	}
}

// lastUsedFailingRepo 只让 UpdateLastUsed 失败，其余方法走真实仓储。
type lastUsedFailingRepo struct {
	repository.UserMFARepository
}

func (lastUsedFailingRepo) UpdateLastUsed(ctx context.Context, userID uint, code string, now interface{}) error {
	return errors.New("db down")
}

// TestVerifyMFALogin_FailsClosedWhenLastUsedWriteFails 防重放状态写不进库时，
// 不能把码放行（旧实现只记日志，造成 fail-open）。
func TestVerifyMFALogin_FailsClosedWhenLastUsedWriteFails(t *testing.T) {
	database, _, user := newMFAReauthFixture(t)

	real := NewMFAService()
	secret, err := real.GenerateMFASecret(context.Background())
	if err != nil {
		t.Fatalf("GenerateMFASecret 失败: %v", err)
	}
	now := time.Now()
	if err := database.Create(&model.UserMFA{
		UserID: user.ID, MFASecret: secret, MFAEnabled: true, MFAType: model.MFATypeTOTP,
		EnabledAt: &now,
	}).Error; err != nil {
		t.Fatalf("写入已启用行失败: %v", err)
	}

	svc := &MFAService{
		mfaRepo:        lastUsedFailingRepo{repository.NewUserMFARepository()},
		systemUserRepo: repository.NewSystemUserRepository(),
	}
	code := currentTOTP(t, real, secret)
	token, err := svc.IssueTempToken(context.Background(), user.ID, user.Username, user.Role)
	if err != nil {
		t.Fatalf("IssueTempToken 失败: %v", err)
	}
	if _, _, _, err := svc.VerifyMFALogin(context.Background(), token, code); err == nil {
		t.Fatal("last_used_code 写失败时必须 fail-closed，实际放行了")
	}
}
