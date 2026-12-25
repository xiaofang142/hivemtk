package service

import (
	"context"
	"errors"
	"strings"
	"testing"

	"hivemtk-user/internal/model"
)

func TestSystemUserAdminInput_RejectsInvalidTelegramChatID(t *testing.T) {
	svc := NewSystemUserServiceWithRepo(newFakeRevocationRepo(plainUser(940301, model.SystemUserRoleAdmin)))
	_, err := svc.CreateByAdmin(context.Background(), 940301, &CreateUserByAdminRequest{
		Username:         "audit-member",
		Password:         "ValidPass123",
		Email:            "audit@example.test",
		Role:             "staff",
		NotifyIdentities: map[string]string{"telegram": "9223372036854775808"},
	})
	if err == nil || !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("非法 Telegram chat_id 应返回 ErrInvalidInput，实际为 %v", err)
	}
}

func TestSystemUserAdminInput_RejectsWeakPassword(t *testing.T) {
	svc := NewSystemUserServiceWithRepo(newFakeRevocationRepo(plainUser(940302, model.SystemUserRoleAdmin)))
	_, err := svc.CreateByAdmin(context.Background(), 940302, &CreateUserByAdminRequest{
		Username: "audit-member",
		Password: "password123",
		Email:    "audit@example.test",
		Role:     "staff",
	})
	if err == nil || !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("弱密码应返回 ErrInvalidInput，实际为 %v", err)
	}
}

type passwordResetLookupSpy struct {
	*fakeRevocationRepo
	lookupErr error
	queried   bool
}

func (repo *passwordResetLookupSpy) GetByID(context.Context, uint) (*model.SystemUser, error) {
	repo.queried = true
	return nil, repo.lookupErr
}

func TestAuthorizationService_ResetPasswordRejectsPasswordLongerThan64Bytes(t *testing.T) {
	repo := &passwordResetLookupSpy{fakeRevocationRepo: newFakeRevocationRepo(), lookupErr: errors.New("已查询目标用户")}
	svc := NewAuthorizationServiceWithRepo(repo, nil)
	password := "Aa1" + strings.Repeat("x", 62)

	err := svc.ResetPassword(context.Background(), 940304, 940303, password)
	if !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("超长密码应返回 ErrInvalidInput，实际为 %v", err)
	}
	if repo.queried || repo.password != "" {
		t.Fatal("超长密码应在读取或写入用户前被拒绝")
	}
}

func TestAuthorizationService_ResetPasswordAccepts64BytesBeforeUserLookup(t *testing.T) {
	repo := &passwordResetLookupSpy{fakeRevocationRepo: newFakeRevocationRepo(), lookupErr: errors.New("已查询目标用户")}
	svc := NewAuthorizationServiceWithRepo(repo, nil)
	password := "Aa1" + strings.Repeat("x", 61)

	err := svc.ResetPassword(context.Background(), 940304, 940303, password)
	if !errors.Is(err, repo.lookupErr) {
		t.Fatalf("64 字节密码应通过校验并进入用户查询，实际为 %v", err)
	}
}

func TestTelegramNotificationIdentityValidation(t *testing.T) {
	adapter := telegramNotificationAdapter{}
	for _, value := range []string{"-9223372036854775808", "-100", "+17", "9223372036854775807"} {
		if err := adapter.validateIdentity(value); err != nil {
			t.Errorf("有效 Telegram chat_id %q 被拒绝：%v", value, err)
		}
	}
	for _, value := range []string{"0", "-0", "9223372036854775808", "-9223372036854775809", "chat"} {
		if err := adapter.validateIdentity(value); err == nil {
			t.Errorf("无效 Telegram chat_id %q 未被拒绝", value)
		}
	}
}
