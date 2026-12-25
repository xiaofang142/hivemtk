package service

import (
	"context"
	"testing"

	"hivemtk-user/internal/model"
	_db "hivemtk-user/internal/pkg/db"
	"hivemtk-user/internal/pkg/testutil"
)

func TestSystemUserAdminStoresGenericNotifyIdentities(t *testing.T) {
	database := testutil.NewTestDB(t, &model.SystemUser{})
	_db.SetTestDB(database)
	t.Cleanup(func() { _db.SetTestDB(nil) })
	ctx := context.Background()
	admin := &model.SystemUser{TenantID: 1, Username: "notify-admin", Password: "AdminPass123", Role: model.SystemUserRoleAdmin, Status: 1, Enabled: true}
	if err := database.Create(admin).Error; err != nil {
		t.Fatal(err)
	}
	svc := NewSystemUserService()
	created, err := svc.CreateByAdmin(ctx, admin.ID, &CreateUserByAdminRequest{
		Username:         "notify-staff",
		Password:         "ValidPass123",
		Email:            "notify-staff@example.test",
		Role:             "staff",
		NotifyIdentities: map[string]string{"wecom": " zhangsan ", "feishu": "ou_generic", "telegram": " -1001 "},
	})
	if err != nil {
		t.Fatalf("create user: %v", err)
	}
	if model.SystemUserNotifyIdentity(created, "wecom") != "zhangsan" || model.SystemUserNotifyIdentity(created, "feishu") != "ou_generic" || model.SystemUserNotifyIdentity(created, "telegram") != "-1001" {
		t.Fatalf("created identities mismatch: %+v", created.NotifyIdentities)
	}
	var stored model.SystemUser
	if err := database.First(&stored, created.ID).Error; err != nil {
		t.Fatal(err)
	}
	if model.SystemUserNotifyIdentity(&stored, "wecom") != "zhangsan" || model.SystemUserNotifyIdentity(&stored, "feishu") != "ou_generic" || model.SystemUserNotifyIdentity(&stored, "telegram") != "-1001" {
		t.Fatalf("stored identities mismatch: %+v", stored.NotifyIdentities)
	}
	updated, err := svc.UpdateByAdmin(ctx, admin.ID, created.ID, &UpdateUserByAdminRequest{
		NotifyIdentities: map[string]string{"wecom": "", "telegram": ""},
	})
	if err != nil {
		t.Fatalf("update user: %v", err)
	}
	if model.SystemUserNotifyIdentity(updated, "wecom") != "" || model.SystemUserNotifyIdentity(updated, "telegram") != "" || model.SystemUserNotifyIdentity(updated, "feishu") != "ou_generic" {
		t.Fatalf("cleared identities mismatch: %+v", updated.NotifyIdentities)
	}
	if _, err := svc.UpdateByAdmin(ctx, admin.ID, created.ID, &UpdateUserByAdminRequest{
		NotifyIdentities: map[string]string{"wecomcs": "invalid"},
	}); err == nil {
		t.Fatal("unsupported notify group must be rejected")
	}
	if _, err := svc.CreateByAdmin(ctx, admin.ID, &CreateUserByAdminRequest{
		Username:         "notify-staff-bad",
		Password:         "ValidPass123",
		Email:            "notify-staff-bad@example.test",
		Role:             "staff",
		NotifyIdentities: map[string]string{"telegram": "9223372036854775808"},
	}); err == nil {
		t.Fatal("invalid generic telegram identity must be rejected")
	}
}
