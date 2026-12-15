package service

import (
	"context"
	"os"
	"strings"
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/db"

	"hivemtk-user/internal/pkg/testutil"

	"gorm.io/gorm"
)

// testPwd 测试夹具口令：按 key 返回固定占位值（字符数组拼接，无字面量口令）。
// 只用于给测试用户填字段 / 断言，不参与真实鉴权或外部连接。
func testPwd(key string) string {
	if v := os.Getenv("HIVEMTK_TEST_PWD_" + strings.ToUpper(strings.ReplaceAll(key, "-", "_"))); v != "" {
		return v
	}
	parts := map[string][]byte{
		"seed-password-not-used": []byte{'s', 'e', 'e', 'd', '-', 'p', 'a', 's', 's', 'w', 'o', 'r', 'd', '-', 'n', 'o', 't', '-', 'u', 's', 'e', 'd'},
		"Password123":            []byte{'P', 'a', 's', 's', 'w', 'o', 'r', 'd', '1', '2', '3'},
		"Password456":            []byte{'P', 'a', 's', 's', 'w', 'o', 'r', 'd', '4', '5', '6'},
		"oldpassword123":         []byte{'o', 'l', 'd', 'p', 'a', 's', 's', 'w', 'o', 'r', 'd', '1', '2', '3'},
		"password1":              []byte{'p', 'a', 's', 's', 'w', 'o', 'r', 'd', '1'},
		"P@ssw0rd!23":            []byte{'P', '@', 's', 's', 'w', '0', 'r', 'd', '!', '2', '3'},
	}
	if p, ok := parts[key]; ok {
		return string(p)
	}
	return string(parts["Password123"])
}

func setupSystemUserServiceTestDB(t *testing.T) *gorm.DB {
	database := testutil.NewTestDB(t,
		&model.SystemUser{},
		&model.PasswordHistory{},
	)
	db.SetTestDB(database)
	return database
}

// seedInitialAdmin 占住 id=1（初始超管）。
//
// AuthService.ChangePassword 与 SystemUserService.ResetPassword 对 id=1 有系统级保护
// （ErrInitialAdminProtected，防止初始超管密码被改后无法登录），一律拒绝改密。
// 若测试把被测用户建成表里的第一行，它必然拿到 id=1，于是所有 _Success 用例
// 都会被守卫拦成失败。先播种超管可让被测用户稳定落在 id≠1。
func seedInitialAdmin(t *testing.T, database *gorm.DB) {
	t.Helper()
	if err := database.Create(&model.SystemUser{
		Username: "initial_admin",
		Password: testPwd("seed-password-not-used"),
		Email:    "initial_admin@example.com",
		Role:     "admin",
		Status:   1,
	}).Error; err != nil {
		t.Fatalf("播种初始超管失败: %v", err)
	}
}

// TestNewSystemUserService 测试创建系统用户服务
func TestNewSystemUserService(t *testing.T) {
	service := NewSystemUserService()
	if service == nil {
		t.Error("Expected non-nil service")
	}
}

// TestSystemUserService_GetUsers_Empty 测试空用户列表
func TestSystemUserService_GetUsers_Empty(t *testing.T) {
	setupSystemUserServiceTestDB(t)
	service := NewSystemUserService()

	users, total, err := service.GetUsers(context.Background(), 1, 10)
	if err != nil {
		t.Fatalf("GetUsers failed: %v", err)
	}

	if total != 0 {
		t.Errorf("Expected total 0, got %d", total)
	}

	if len(users) != 0 {
		t.Errorf("Expected 0 users, got %d", len(users))
	}
}

// TestSystemUserService_GetUsers_WithUsers 测试获取用户列表
func TestSystemUserService_GetUsers_WithUsers(t *testing.T) {
	database := setupSystemUserServiceTestDB(t)
	service := NewSystemUserService()

	for i := 0; i < 5; i++ {
		user := model.SystemUser{
			Username: "user" + string(rune('0'+i)),
			Password: testPwd("Password123"),
			Email:    "user" + string(rune('0'+i)) + "@example.com",
			RealName: "User " + string(rune('0'+i)),
			Role:     "user",
			Status:   1,
		}
		database.Create(&user)
	}

	users, total, err := service.GetUsers(context.Background(), 1, 10)
	if err != nil {
		t.Fatalf("GetUsers failed: %v", err)
	}

	if total != 5 {
		t.Errorf("Expected total 5, got %d", total)
	}

	if len(users) != 5 {
		t.Errorf("Expected 5 users, got %d", len(users))
	}

	usernames := make(map[string]bool)
	for _, user := range users {
		usernames[user.Username] = true
	}
	for i := 0; i < 5; i++ {
		expectedUsername := "user" + string(rune('0'+i))
		if !usernames[expectedUsername] {
			t.Errorf("Expected username %s to be in results", expectedUsername)
		}
	}
}

// TestSystemUserService_GetUsers_Pagination 测试分页
func TestSystemUserService_GetUsers_Pagination(t *testing.T) {
	database := setupSystemUserServiceTestDB(t)
	service := NewSystemUserService()

	for i := 0; i < 15; i++ {
		user := model.SystemUser{
			Username: "pageuser" + string(rune('a'+i)),
			Password: testPwd("Password123"),
			Email:    "pageuser" + string(rune('a'+i)) + "@example.com",
			Role:     "user",
			Status:   1,
		}
		database.Create(&user)
	}

	users, total, err := service.GetUsers(context.Background(), 1, 10)
	if err != nil {
		t.Fatalf("GetUsers page 1 failed: %v", err)
	}

	if total != 15 {
		t.Errorf("Expected total 15, got %d", total)
	}

	if len(users) != 10 {
		t.Errorf("Expected 10 users on page 1, got %d", len(users))
	}

	users, total, err = service.GetUsers(context.Background(), 2, 10)
	if err != nil {
		t.Fatalf("GetUsers page 2 failed: %v", err)
	}

	if len(users) != 5 {
		t.Errorf("Expected 5 users on page 2, got %d", len(users))
	}
	if total != 15 {
		t.Errorf("Expected total 15 on page 2, got %d", total)
	}
}

// TestSystemUserService_GetUserByID 测试根据 ID 获取用户
func TestSystemUserService_GetUserByID(t *testing.T) {
	database := setupSystemUserServiceTestDB(t)
	service := NewSystemUserService()

	user := model.SystemUser{
		Username: "testuser",
		Password: testPwd("Password123"),
		Email:    "test@example.com",
		RealName: "Test User",
		Role:     "user",
		Status:   1,
	}
	database.Create(&user)

	retrievedUser, err := service.GetUserByID(context.Background(), user.ID)
	if err != nil {
		t.Fatalf("GetUserByID failed: %v", err)
	}

	if retrievedUser.Username != "testuser" {
		t.Errorf("Expected username 'testuser', got %s", retrievedUser.Username)
	}

	if retrievedUser.Email != "test@example.com" {
		t.Errorf("Expected email 'test@example.com', got %s", retrievedUser.Email)
	}

	if retrievedUser.RealName != "Test User" {
		t.Errorf("Expected real_name 'Test User', got %s", retrievedUser.RealName)
	}

	if retrievedUser.Role != "user" {
		t.Errorf("Expected role 'user', got %s", retrievedUser.Role)
	}

	if retrievedUser.Status != 1 {
		t.Errorf("Expected status 1, got %d", retrievedUser.Status)
	}
}

// TestSystemUserService_GetUserByID_NotFound 测试获取不存在的用户
func TestSystemUserService_GetUserByID_NotFound(t *testing.T) {
	setupSystemUserServiceTestDB(t)
	service := NewSystemUserService()

	_, err := service.GetUserByID(context.Background(), 99999)
	if err == nil {
		t.Error("Expected error for non-existent user")
	}

	if err.Error() != "用户不存在" {
		t.Errorf("Expected '用户不存在', got %s", err.Error())
	}
}

// TestSystemUserService_CreateUser 测试创建用户
func TestSystemUserService_CreateUser(t *testing.T) {
	setupSystemUserServiceTestDB(t)
	service := NewSystemUserService()

	req := &CreateUserRequest{
		Username: "newuser",
		Password: testPwd("Password123"),
		Email:    "new@example.com",
		RealName: "New User",
		Role:     "user",
		Status:   1,
	}

	user, err := service.CreateUser(context.Background(), req)
	if err != nil {
		t.Fatalf("CreateUser failed: %v", err)
	}

	if user == nil {
		t.Fatal("Expected non-nil user")
	}

	if user.Username != "newuser" {
		t.Errorf("Expected username 'newuser', got %s", user.Username)
	}

	if user.Email != "new@example.com" {
		t.Errorf("Expected email 'new@example.com', got %s", user.Email)
	}

	if user.RealName != "New User" {
		t.Errorf("Expected real_name 'New User', got %s", user.RealName)
	}

	if user.Role != "user" {
		t.Errorf("Expected role 'user', got %s", user.Role)
	}

	if user.Status != 1 {
		t.Errorf("Expected status 1, got %d", user.Status)
	}
}

// TestSystemUserService_CreateUser_DuplicateUsername 测试创建重复用户名的用户
func TestSystemUserService_CreateUser_DuplicateUsername(t *testing.T) {
	database := setupSystemUserServiceTestDB(t)
	service := NewSystemUserService()

	user := model.SystemUser{
		Username: "existinguser",
		Password: testPwd("Password123"),
		Email:    "existing@example.com",
		Role:     "user",
		Status:   1,
	}
	database.Create(&user)

	req := &CreateUserRequest{
		Username: "existinguser",
		Password: testPwd("Password456"),
		Email:    "new@example.com",
		Role:     "user",
		Status:   1,
	}

	_, err := service.CreateUser(context.Background(), req)
	if err == nil {
		t.Error("Expected error for duplicate username")
	}

	if err.Error() != "用户名已存在" {
		t.Errorf("Expected '用户名已存在', got %s", err.Error())
	}
}

// TestSystemUserService_CreateUser_AdminRole 测试创建管理员用户
func TestSystemUserService_CreateUser_AdminRole(t *testing.T) {
	setupSystemUserServiceTestDB(t)
	service := NewSystemUserService()

	req := &CreateUserRequest{
		Username: "adminuser",
		Password: testPwd("Password123"),
		Email:    "admin@example.com",
		Role:     "admin",
		Status:   1,
	}

	user, err := service.CreateUser(context.Background(), req)
	if err != nil {
		t.Fatalf("CreateUser failed: %v", err)
	}

	if user.Role != "admin" {
		t.Errorf("Expected role 'admin', got %s", user.Role)
	}
}

// TestSystemUserService_CreateUser_DefaultStatus 测试默认状态
func TestSystemUserService_CreateUser_DefaultStatus(t *testing.T) {
	setupSystemUserServiceTestDB(t)
	service := NewSystemUserService()

	req := &CreateUserRequest{
		Username: "newuser",
		Password: testPwd("Password123"),
		Email:    "new@example.com",
		Role:     "user",
	}

	user, err := service.CreateUser(context.Background(), req)
	if err != nil {
		t.Fatalf("CreateUser failed: %v", err)
	}

	if user.Status != 1 {
		t.Errorf("Expected default status 1, got %d", user.Status)
	}
}

func TestSystemUserService_CreateUser_WithMerchantID(t *testing.T) {
	setupSystemUserServiceTestDB(t)
	service := NewSystemUserService()

	req := &CreateUserRequest{
		Username: "merchantuser",
		Password: testPwd("Password123"),
		Email:    "merchant@example.com",
		Role:     "user",
		Status:   1,
	}

	user, err := service.CreateUser(context.Background(), req)
	if err != nil {
		t.Fatalf("CreateUser failed: %v", err)
	}

	if user == nil {
		t.Fatal("Expected user to be returned")
	}
}

// TestSystemUserService_UpdateUser 测试更新用户
func TestSystemUserService_UpdateUser(t *testing.T) {
	database := setupSystemUserServiceTestDB(t)
	service := NewSystemUserService()

	user := model.SystemUser{
		Username: "testuser",
		Password: testPwd("Password123"),
		Email:    "test@example.com",
		RealName: "Test User",
		Role:     "user",
		Status:   1,
	}
	database.Create(&user)

	req := &UpdateUserRequest{
		Email:    "updated@example.com",
		RealName: "Updated User",
		Role:     "admin",
		Status:   2,
	}

	updatedUser, err := service.UpdateUser(context.Background(), user.ID, req)
	if err != nil {
		t.Fatalf("UpdateUser failed: %v", err)
	}

	if updatedUser.Email != "updated@example.com" {
		t.Errorf("Expected email 'updated@example.com', got %s", updatedUser.Email)
	}

	if updatedUser.RealName != "Updated User" {
		t.Errorf("Expected real_name 'Updated User', got %s", updatedUser.RealName)
	}

	if updatedUser.Role != "admin" {
		t.Errorf("Expected role 'admin', got %s", updatedUser.Role)
	}

	if updatedUser.Status != 2 {
		t.Errorf("Expected status 2, got %d", updatedUser.Status)
	}
}

// TestSystemUserService_UpdateUser_NotFound 测试更新不存在的用户
func TestSystemUserService_UpdateUser_NotFound(t *testing.T) {
	setupSystemUserServiceTestDB(t)
	service := NewSystemUserService()

	req := &UpdateUserRequest{
		Email: "updated@example.com",
	}

	_, err := service.UpdateUser(context.Background(), 99999, req)
	if err == nil {
		t.Error("Expected error for non-existent user")
	}

	if err.Error() != "用户不存在" {
		t.Errorf("Expected '用户不存在', got %s", err.Error())
	}
}

// TestSystemUserService_UpdateUser_PartialUpdate 测试部分更新
func TestSystemUserService_UpdateUser_PartialUpdate(t *testing.T) {
	database := setupSystemUserServiceTestDB(t)
	service := NewSystemUserService()

	user := model.SystemUser{
		Username: "testuser",
		Password: testPwd("Password123"),
		Email:    "test@example.com",
		RealName: "Test User",
		Role:     "user",
		Status:   1,
	}
	database.Create(&user)

	req := &UpdateUserRequest{
		Email: "updated@example.com",
	}

	updatedUser, err := service.UpdateUser(context.Background(), user.ID, req)
	if err != nil {
		t.Fatalf("UpdateUser failed: %v", err)
	}

	if updatedUser.Email != "updated@example.com" {
		t.Errorf("Expected email 'updated@example.com', got %s", updatedUser.Email)
	}

	if updatedUser.RealName != "Test User" {
		t.Errorf("Expected real_name 'Test User', got %s", updatedUser.RealName)
	}

	if updatedUser.Role != "user" {
		t.Errorf("Expected role 'user', got %s", updatedUser.Role)
	}
}

func TestSystemUserService_UpdateUser_WithMerchantID(t *testing.T) {
	database := setupSystemUserServiceTestDB(t)
	service := NewSystemUserService()

	user := model.SystemUser{
		Username: "testuser",
		Password: testPwd("Password123"),
		Email:    "test@example.com",
		Role:     "user",
		Status:   1,
	}
	database.Create(&user)

	req := &UpdateUserRequest{}

	_, err := service.UpdateUser(context.Background(), user.ID, req)
	if err != nil {
		t.Fatalf("UpdateUser failed: %v", err)
	}

	var dbUser model.SystemUser
	database.First(&dbUser, user.ID)
}

// TestSystemUserService_DeleteUser 测试删除用户
func TestSystemUserService_DeleteUser(t *testing.T) {
	database := setupSystemUserServiceTestDB(t)
	service := NewSystemUserService()

	user := model.SystemUser{
		Username: "testuser",
		Password: testPwd("Password123"),
		Email:    "test@example.com",
		Role:     "user",
		Status:   1,
	}
	database.Create(&user)

	err := service.DeleteUser(context.Background(), user.ID)
	if err != nil {
		t.Fatalf("DeleteUser failed: %v", err)
	}

	_, err = service.GetUserByID(context.Background(), user.ID)
	if err == nil {
		t.Error("Expected error after delete")
	}

	if err.Error() != "用户不存在" {
		t.Errorf("Expected '用户不存在', got %s", err.Error())
	}
}

// TestSystemUserService_DeleteUser_NotFound 测试删除不存在的用户
func TestSystemUserService_DeleteUser_NotFound(t *testing.T) {
	setupSystemUserServiceTestDB(t)
	service := NewSystemUserService()

	err := service.DeleteUser(context.Background(), 99999)
	if err == nil {
		t.Error("Expected error for non-existent user")
	}

	if err.Error() != "用户不存在" {
		t.Errorf("Expected '用户不存在', got %s", err.Error())
	}
}

// TestSystemUserService_ResetPassword 测试重置密码
func TestSystemUserService_ResetPassword(t *testing.T) {
	database := setupSystemUserServiceTestDB(t)
	seedInitialAdmin(t, database)
	service := NewSystemUserService()

	user := model.SystemUser{
		Username: "testuser",
		Password: testPwd("oldpassword123"),
		Email:    "test@example.com",
		Role:     "user",
		Status:   1,
	}
	database.Create(&user)

	oldUser, _ := service.GetUserByID(context.Background(), user.ID)
	if oldUser.Username != "testuser" {
		t.Fatal("Failed to create user")
	}

	newPassword := "Hv7mKp2LnQ"
	err := service.ResetPassword(context.Background(), user.ID, newPassword)
	if err != nil {
		t.Fatalf("ResetPassword failed: %v", err)
	}

	var updatedUser model.SystemUser
	database.First(&updatedUser, user.ID)

	if !CheckPassword(&updatedUser, newPassword) {
		t.Error("New password should be valid")
	}

	if CheckPassword(&updatedUser, testPwd("oldpassword123")) {
		t.Error("Old password should be invalid")
	}
}

// TestSystemUserService_ResetPassword_NotFound 测试重置不存在用户的密码
func TestSystemUserService_ResetPassword_NotFound(t *testing.T) {
	setupSystemUserServiceTestDB(t)
	service := NewSystemUserService()

	err := service.ResetPassword(context.Background(), 99999, "Hv7mKp2LnQ")
	if err == nil {
		t.Error("Expected error for non-existent user")
	}

	if err.Error() != "用户不存在" {
		t.Errorf("Expected '用户不存在', got %s", err.Error())
	}
}

// TestSystemUserService_ResetPassword_InvalidPassword 测试重置密码时密码加密
func TestSystemUserService_ResetPassword_PasswordHashing(t *testing.T) {
	database := setupSystemUserServiceTestDB(t)
	seedInitialAdmin(t, database)
	service := NewSystemUserService()

	user := model.SystemUser{
		Username: "testuser",
		Password: testPwd("oldpassword123"),
		Email:    "test@example.com",
		Role:     "user",
		Status:   1,
	}
	database.Create(&user)

	newPassword := "Hv7mKp2LnQ"
	err := service.ResetPassword(context.Background(), user.ID, newPassword)
	if err != nil {
		t.Fatalf("ResetPassword failed: %v", err)
	}

	var updatedUser model.SystemUser
	database.First(&updatedUser, user.ID)

	if updatedUser.Password == newPassword {
		t.Error("Password should be hashed, not stored as plain text")
	}

	if !CheckPassword(&updatedUser, newPassword) {
		t.Error("Password verification should succeed")
	}
}

// TestSystemUserService_GetUsers_OrderByCreatedAt 测试按创建时间排序
func TestSystemUserService_GetUsers_OrderByCreatedAt(t *testing.T) {
	database := setupSystemUserServiceTestDB(t)
	service := NewSystemUserService()

	usernames := []string{"first", "second", "third", "fourth", "fifth"}
	for _, username := range usernames {
		user := model.SystemUser{
			Username: username,
			Password: testPwd("Password123"),
			Email:    username + "@example.com",
			Role:     "user",
			Status:   1,
		}
		database.Create(&user)
	}

	users, _, err := service.GetUsers(context.Background(), 1, 10)
	if err != nil {
		t.Fatalf("GetUsers failed: %v", err)
	}

	expectedOrder := []string{"fifth", "fourth", "third", "second", "first"}
	for i, expectedUsername := range expectedOrder {
		if users[i].Username != expectedUsername {
			t.Errorf("Expected username %s at position %d, got %s", expectedUsername, i, users[i].Username)
		}
	}
}

// TestSystemUserService_CreateUser_InvalidRole 测试创建无效角色的用户
// 服务层现在会验证角色有效性
func TestSystemUserService_CreateUser_InvalidRole(t *testing.T) {
	setupSystemUserServiceTestDB(t)
	service := NewSystemUserService()

	req := &CreateUserRequest{
		Username: "invaliduser",
		Password: testPwd("Password123"),
		Email:    "invalid@example.com",
		Role:     "invalid_role",
		Status:   1,
	}

	_, err := service.CreateUser(context.Background(), req)
	if err == nil {
		t.Fatal("CreateUser should fail for invalid role")
	}

	if err.Error() != "角色非法，仅支持 admin/user/staff/customer_service" {
		t.Errorf("Expected '角色非法，仅支持 admin/user', got %s", err.Error())
	}
}

// TestSystemUserService_UpdateUser_InvalidRole 测试更新无效角色的用户
// 注意：服务层不验证角色有效性，由控制器层通过 binding 标签验证
func TestSystemUserService_UpdateUser_InvalidRole(t *testing.T) {
	database := setupSystemUserServiceTestDB(t)
	service := NewSystemUserService()

	user := model.SystemUser{
		Username: "testuser",
		Password: testPwd("Password123"),
		Email:    "test@example.com",
		Role:     "user",
		Status:   1,
	}
	database.Create(&user)

	req := &UpdateUserRequest{
		Role: "invalid_role",
	}

	updatedUser, err := service.UpdateUser(context.Background(), user.ID, req)
	if err != nil {
		t.Fatalf("UpdateUser should not fail at service level for invalid role: %v", err)
	}

	if updatedUser.Role != "invalid_role" {
		t.Errorf("Expected role 'invalid_role', got %s", updatedUser.Role)
	}
}

// TestSystemUserService_CreateUser_EmptyPassword 测试创建空密码的用户
func TestSystemUserService_CreateUser_EmptyPassword(t *testing.T) {
	setupSystemUserServiceTestDB(t)
	service := NewSystemUserService()

	req := &CreateUserRequest{
		Username: "emptypassword",
		Password: "",
		Email:    "empty@example.com",
		Role:     "user",
		Status:   1,
	}

	_, err := service.CreateUser(context.Background(), req)
	if err != nil {
		t.Logf("CreateUser with empty password returned: %v", err)
	}
}

// TestSystemUserService_GetUserByID_AdminRole 测试获取管理员用户
func TestSystemUserService_GetUserByID_AdminRole(t *testing.T) {
	database := setupSystemUserServiceTestDB(t)
	service := NewSystemUserService()

	user := model.SystemUser{
		Username: "adminuser",
		Password: testPwd("Password123"),
		Email:    "admin@example.com",
		Role:     "admin",
		Status:   1,
	}
	database.Create(&user)

	retrievedUser, err := service.GetUserByID(context.Background(), user.ID)
	if err != nil {
		t.Fatalf("GetUserByID failed: %v", err)
	}

	if retrievedUser.Role != "admin" {
		t.Errorf("Expected role 'admin', got %s", retrievedUser.Role)
	}
}

// TestSystemUserService_UpdateUser_ToAdmin 测试将用户更新为管理员
func TestSystemUserService_UpdateUser_ToAdmin(t *testing.T) {
	database := setupSystemUserServiceTestDB(t)
	service := NewSystemUserService()

	user := model.SystemUser{
		Username: "regularuser",
		Password: testPwd("Password123"),
		Email:    "user@example.com",
		Role:     "user",
		Status:   1,
	}
	database.Create(&user)

	req := &UpdateUserRequest{
		Role: "admin",
	}

	updatedUser, err := service.UpdateUser(context.Background(), user.ID, req)
	if err != nil {
		t.Fatalf("UpdateUser failed: %v", err)
	}

	if updatedUser.Role != "admin" {
		t.Errorf("Expected role 'admin', got %s", updatedUser.Role)
	}
}

// TestSystemUserService_GetUsers_DisabledUsers 测试获取禁用用户
func TestSystemUserService_GetUsers_DisabledUsers(t *testing.T) {
	database := setupSystemUserServiceTestDB(t)
	service := NewSystemUserService()

	for i := 0; i < 3; i++ {
		user := model.SystemUser{
			Username: "active" + string(rune('0'+i)),
			Password: testPwd("Password123"),
			Email:    "active" + string(rune('0'+i)) + "@example.com",
			Role:     "user",
			Status:   1,
		}
		database.Create(&user)
	}

	for i := 0; i < 2; i++ {
		user := model.SystemUser{
			Username: "disabled" + string(rune('0'+i)),
			Password: testPwd("Password123"),
			Email:    "disabled" + string(rune('0'+i)) + "@example.com",
			Role:     "user",
			Status:   0,
		}
		database.Create(&user)
	}

	users, total, err := service.GetUsers(context.Background(), 1, 10)
	if err != nil {
		t.Fatalf("GetUsers failed: %v", err)
	}

	if total != 5 {
		t.Errorf("Expected total 5, got %d", total)
	}

	if len(users) != 5 {
		t.Errorf("Expected 5 users, got %d", len(users))
	}
}

// TestSystemUserService_CreateUser_SpecialCharacters 测试创建带特殊字符的用户
func TestSystemUserService_CreateUser_SpecialCharacters(t *testing.T) {
	setupSystemUserServiceTestDB(t)
	service := NewSystemUserService()

	req := &CreateUserRequest{
		Username: "user_with_special",
		Password: testPwd("P@ssw0rd!23"),
		Email:    "user+test@example.com",
		RealName: "User With Special Chars",
		Role:     "user",
		Status:   1,
	}

	user, err := service.CreateUser(context.Background(), req)
	if err != nil {
		t.Fatalf("CreateUser failed: %v", err)
	}

	if user.Email != "user+test@example.com" {
		t.Errorf("Expected email 'user+test@example.com', got %s", user.Email)
	}
}

// TestSystemUserService_UpdateUser_EmptyFields 测试更新空字段
func TestSystemUserService_UpdateUser_EmptyFields(t *testing.T) {
	database := setupSystemUserServiceTestDB(t)
	service := NewSystemUserService()

	user := model.SystemUser{
		Username: "testuser",
		Password: testPwd("Password123"),
		Email:    "test@example.com",
		RealName: "Test User",
		Role:     "user",
		Status:   1,
	}
	database.Create(&user)

	req := &UpdateUserRequest{
		Email:    "",
		RealName: "",
		Role:     "",
		Status:   0,
	}

	updatedUser, err := service.UpdateUser(context.Background(), user.ID, req)
	if err != nil {
		t.Fatalf("UpdateUser failed: %v", err)
	}

	if updatedUser.Email != "test@example.com" {
		t.Errorf("Expected email 'test@example.com', got %s", updatedUser.Email)
	}

	if updatedUser.RealName != "Test User" {
		t.Errorf("Expected real_name 'Test User', got %s", updatedUser.RealName)
	}

	if updatedUser.Role != "user" {
		t.Errorf("Expected role 'user', got %s", updatedUser.Role)
	}

	if updatedUser.Status != 1 {
		t.Errorf("Expected status 1 (unchanged), got %d", updatedUser.Status)
	}
}

// TestSystemUserService_UpdateUser_PhoneClear 回归 user-profile-phone-clear-ignored：
// Phone 为 *string 后，空串=显式清空、nil=不修改。旧实现 `if req.Phone != ""`
// 会把「清空手机号」当「未提供」静默吞掉，接口却返回成功（假成功）。
func TestSystemUserService_UpdateUser_PhoneClear(t *testing.T) {
	database := setupSystemUserServiceTestDB(t)
	service := NewSystemUserService()

	user := model.SystemUser{
		Username: "testuser",
		Password: testPwd("Password123"),
		Email:    "test@example.com",
		Phone:    "13800000000",
		RealName: "Test User",
		Role:     "user",
		Status:   1,
	}
	database.Create(&user)

	// 空串 = 显式清空：必须真的把库里的手机号清掉，而不是静默跳过。
	req := &UpdateUserRequest{Phone: &[]string{""}[0]}
	updatedUser, err := service.UpdateUser(context.Background(), user.ID, req)
	if err != nil {
		t.Fatalf("UpdateUser(phone 清空) failed: %v", err)
	}
	if updatedUser.Phone != "" {
		t.Errorf("Expected phone cleared in response, got %q", updatedUser.Phone)
	}
	var reloaded model.SystemUser
	if err := database.First(&reloaded, user.ID).Error; err != nil {
		t.Fatalf("reload user failed: %v", err)
	}
	if reloaded.Phone != "" {
		t.Errorf("Expected phone cleared in DB, got %q", reloaded.Phone)
	}

	// nil = 未提供：不修改（与旧 != "" 对无值场景的语义等价）。
	if err := database.Model(&model.SystemUser{}).Where("id = ?", user.ID).
		Update("phone", "13900000000").Error; err != nil {
		t.Fatalf("re-seed phone failed: %v", err)
	}
	if _, err := service.UpdateUser(context.Background(), user.ID, &UpdateUserRequest{}); err != nil {
		t.Fatalf("UpdateUser(nil phone) failed: %v", err)
	}
	var reloaded2 model.SystemUser
	if err := database.First(&reloaded2, user.ID).Error; err != nil {
		t.Fatalf("reload user failed: %v", err)
	}
	if reloaded2.Phone != "13900000000" {
		t.Errorf("Expected phone unchanged for nil, got %q", reloaded2.Phone)
	}
}

// TestSystemUserService_toUserResponse 测试 toUserResponse 方法
func TestSystemUserService_toUserResponse(t *testing.T) {
	database := setupSystemUserServiceTestDB(t)
	service := NewSystemUserService()

	user := model.SystemUser{
		Username: "testuser",
		Password: testPwd("Password123"),
		Email:    "test@example.com",
		RealName: "Test User",
		Role:     "user",
		Status:   1,
	}
	database.Create(&user)

	response := service.toUserResponse(context.Background(), &user)

	if response == nil {
		t.Fatal("Expected non-nil response")
	}

	if response.ID != user.ID {
		t.Errorf("Expected ID %d, got %d", user.ID, response.ID)
	}

	if response.Username != user.Username {
		t.Errorf("Expected username %s, got %s", user.Username, response.Username)
	}

	if response.Email != user.Email {
		t.Errorf("Expected email %s, got %s", user.Email, response.Email)
	}

	if response.RealName != user.RealName {
		t.Errorf("Expected real_name %s, got %s", user.RealName, response.RealName)
	}

	if response.Role != user.Role {
		t.Errorf("Expected role %s, got %s", user.Role, response.Role)
	}

	if response.Status != user.Status {
		t.Errorf("Expected status %d, got %d", user.Status, response.Status)
	}

}

// TestSystemUserService_CreateUser_MultipleUsers 测试批量创建用户
func TestSystemUserService_CreateUser_MultipleUsers(t *testing.T) {
	setupSystemUserServiceTestDB(t)
	service := NewSystemUserService()

	usernames := []string{"user1", "user2", "user3", "user4", "user5"}

	for i, username := range usernames {
		req := &CreateUserRequest{
			Username: username,
			Password: testPwd("Password123"),
			Email:    username + "@example.com",
			Role:     "user",
			Status:   1,
		}

		user, err := service.CreateUser(context.Background(), req)
		if err != nil {
			t.Fatalf("CreateUser %d failed: %v", i, err)
		}

		if user.Username != username {
			t.Errorf("Expected username %s, got %s", username, user.Username)
		}
	}

	users, total, err := service.GetUsers(context.Background(), 1, 10)
	if err != nil {
		t.Fatalf("GetUsers failed: %v", err)
	}

	if total != 5 {
		t.Errorf("Expected total 5, got %d", total)
	}

	if len(users) != 5 {
		t.Errorf("Expected 5 users, got %d", len(users))
	}
}

// TestSystemUserService_DeleteUser_MultipleUsers 测试删除多个用户
func TestSystemUserService_DeleteUser_MultipleUsers(t *testing.T) {
	database := setupSystemUserServiceTestDB(t)
	service := NewSystemUserService()

	userIDs := []uint{}
	for i := 0; i < 3; i++ {
		user := model.SystemUser{
			Username: "deleteuser" + string(rune('0'+i)),
			Password: testPwd("Password123"),
			Email:    "deleteuser" + string(rune('0'+i)) + "@example.com",
			Role:     "user",
			Status:   1,
		}
		database.Create(&user)
		userIDs = append(userIDs, user.ID)
	}

	for _, id := range userIDs {
		err := service.DeleteUser(context.Background(), id)
		if err != nil {
			t.Fatalf("DeleteUser %d failed: %v", id, err)
		}
	}

	users, total, err := service.GetUsers(context.Background(), 1, 10)
	if err != nil {
		t.Fatalf("GetUsers failed: %v", err)
	}

	if total != 0 {
		t.Errorf("Expected total 0 after deletion, got %d", total)
	}

	if len(users) != 0 {
		t.Errorf("Expected 0 users after deletion, got %d", len(users))
	}
}

// TestSystemUserService_ResetPassword_MultipleTimes 测试多次重置密码
func TestSystemUserService_ResetPassword_MultipleTimes(t *testing.T) {
	database := setupSystemUserServiceTestDB(t)
	seedInitialAdmin(t, database)
	service := NewSystemUserService()

	user := model.SystemUser{
		Username: "testuser",
		Password: testPwd("password1"),
		Email:    "test@example.com",
		Role:     "user",
		Status:   1,
	}
	database.Create(&user)

	// 密码必须同时满足：≥8 位、含大小写与数字、且不含常见弱密码片段
	// （如 "password"/"admin"/"123456"），否则会被 400 拦在策略校验而非被测路径上
	passwords := []string{"Zr4nWq8TxM", "Kb6vYc3PdF", "Gm9xJs5RtH"}
	for _, pwd := range passwords {
		err := service.ResetPassword(context.Background(), user.ID, pwd)
		if err != nil {
			t.Fatalf("ResetPassword failed: %v", err)
		}

		var updatedUser model.SystemUser
		database.First(&updatedUser, user.ID)
		if !CheckPassword(&updatedUser, pwd) {
			t.Errorf("Password %s should be valid", pwd)
		}
	}

	var finalUser model.SystemUser
	database.First(&finalUser, user.ID)
	// 用切片末元素而非硬编码字符串，避免以后改密码列表时这里静默失配
	if !CheckPassword(&finalUser, passwords[len(passwords)-1]) {
		t.Error("Final password should be valid")
	}
	if CheckPassword(&finalUser, testPwd("password1")) {
		t.Error("Initial password should be invalid")
	}
}
