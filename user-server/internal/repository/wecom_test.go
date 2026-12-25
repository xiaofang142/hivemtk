package repository

import (
	"context"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/db"
	"testing"

	"hivemtk-user/internal/pkg/testutil"

	"gorm.io/gorm"
)

func setupWeComTestDB(t *testing.T) *gorm.DB {
	database := testutil.NewTestDB(t, &model.AdapterAccount{})
	db.SetTestDB(database)
	return database
}

func setupWeComRepositories(t *testing.T) *AdapterAccountRepository {
	setupWeComTestDB(t)
	return NewAdapterAccountRepository("wecom")
}

// TestAdapterAccountRepository_Create 测试创建企业微信账号
func TestAdapterAccountRepository_Create(t *testing.T) {
	accountRepo := setupWeComRepositories(t)
	ctx := context.Background()

	tests := []struct {
		name    string
		account *model.AdapterAccount
		wantErr bool
	}{
		{
			name: "create account success",
			account: &model.AdapterAccount{
				CorpID:      "ww123456",
				CorpSecret:  "secret123",
				AgentID:     1000001,
				AccessToken: "token123",
				Status:      1,
			},
			wantErr: false,
		},
		{
			name: "create account with minimal fields",
			account: &model.AdapterAccount{
				CorpID: "ww789012",
			},
			wantErr: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := accountRepo.Create(ctx, tt.account)

			if (err != nil) != tt.wantErr {
				t.Errorf("Create() error = %v, wantErr %v", err, tt.wantErr)
			}

			if !tt.wantErr && tt.account.ID == 0 {
				t.Error("Expected account ID to be set after creation")
			}
		})
	}
}

// TestAdapterAccountRepository_GetByID 测试根据 ID 获取账号
func TestAdapterAccountRepository_GetByID(t *testing.T) {
	accountRepo := setupWeComRepositories(t)
	ctx := context.Background()

	account := &model.AdapterAccount{
		CorpID: "ww123456",
		Status: 1,
	}
	accountRepo.Create(ctx, account)

	tests := []struct {
		name    string
		id      uint
		wantErr bool
	}{
		{
			name:    "get existing account",
			id:      account.ID,
			wantErr: false,
		},
		{
			name:    "get non-existing account",
			id:      99999,
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result, err := accountRepo.GetByID(ctx, tt.id)

			if (err != nil) != tt.wantErr {
				t.Errorf("GetByID() error = %v, wantErr %v", err, tt.wantErr)
			}

			if !tt.wantErr {
				if result.CorpID != "ww123456" {
					t.Errorf("Expected CorpID 'ww123456', got '%s'", result.CorpID)
				}
			}
		})
	}
}

// TestAdapterAccountRepository_Update 测试更新账号
func TestAdapterAccountRepository_Update(t *testing.T) {
	accountRepo := setupWeComRepositories(t)
	ctx := context.Background()

	account := &model.AdapterAccount{
		CorpID: "ww123456",
		Status: 1,
	}
	accountRepo.Create(ctx, account)

	account.CorpSecret = "updated_secret"

	err := accountRepo.Update(ctx, account)
	if err != nil {
		t.Errorf("Update() error = %v", err)
	}

	updated, _ := accountRepo.GetByID(ctx, account.ID)
	if updated.CorpSecret != "updated_secret" {
		t.Errorf("Expected CorpSecret 'updated_secret', got '%s'", updated.CorpSecret)
	}
}

// TestAdapterAccountRepository_UpdateToken 测试更新访问令牌
func TestAdapterAccountRepository_UpdateToken(t *testing.T) {
	accountRepo := setupWeComRepositories(t)
	ctx := context.Background()

	account := &model.AdapterAccount{
		CorpID: "ww123456",
	}
	accountRepo.Create(ctx, account)

	expires := account.CreatedAt.AddDate(0, 0, 7)
	err := accountRepo.UpdateToken(context.Background(), account.ID, "new_token_123", &expires)
	if err != nil {
		t.Errorf("UpdateToken() error = %v", err)
	}

	updated, _ := accountRepo.GetByID(ctx, account.ID)
	if updated.AccessToken != "new_token_123" {
		t.Errorf("Expected AccessToken 'new_token_123', got '%s'", updated.AccessToken)
	}
}

// TestAdapterAccountRepository_Delete 测试删除账号
func TestAdapterAccountRepository_Delete(t *testing.T) {
	accountRepo := setupWeComRepositories(t)
	ctx := context.Background()

	account := &model.AdapterAccount{
		CorpID: "ww123456",
	}
	accountRepo.Create(ctx, account)

	err := accountRepo.Delete(ctx, account.ID)
	if err != nil {
		t.Errorf("Delete() error = %v", err)
	}

	_, err = accountRepo.GetByID(ctx, account.ID)
	if err == nil {
		t.Error("Expected account to be deleted")
	}
}

// TestAdapterAccountRepository_UpdateSyncTime 测试更新同步时间
func TestAdapterAccountRepository_UpdateSyncTime(t *testing.T) {
	accountRepo := setupWeComRepositories(t)
	ctx := context.Background()

	account := &model.AdapterAccount{
		CorpID: "ww123456",
	}
	if err := accountRepo.Create(ctx, account); err != nil {
		t.Fatalf("Create() error = %v", err)
	}

	if err := accountRepo.UpdateSyncTime(context.Background(), account.ID); err != nil {
		t.Errorf("UpdateSyncTime() error = %v", err)
	}
	updated, err := accountRepo.GetByID(ctx, account.ID)
	if err != nil {
		t.Fatalf("GetByID() error = %v", err)
	}
	if updated.LastSyncAt.IsZero() {
		t.Error("Expected LastSyncAt to be updated, got zero value")
	}
}
