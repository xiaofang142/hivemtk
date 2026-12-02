package service

import (
	"context"
	"encoding/hex"
	"errors"
	"strings"
	"testing"
	"time"

	"hivemtk-user/internal/model"
)

type memorySageXInstallationStore struct {
	installationsByID map[uint]*model.SageXInstallation
	nextID            uint
}

func newMemorySageXInstallationStore() *memorySageXInstallationStore {
	return &memorySageXInstallationStore{installationsByID: make(map[uint]*model.SageXInstallation)}
}

func (store *memorySageXInstallationStore) Create(_ context.Context, installation *model.SageXInstallation) error {
	if installation.ID == 0 {
		store.nextID++
		installation.ID = store.nextID
	}
	store.installationsByID[installation.ID] = cloneSageXInstallation(installation)
	return nil
}

func (store *memorySageXInstallationStore) CreateIfAbsent(ctx context.Context, installation *model.SageXInstallation) (bool, error) {
	for _, existingInstallation := range store.installationsByID {
		if installation.InstallationID != "" &&
			existingInstallation.TenantID == installation.TenantID &&
			existingInstallation.InstallationID == installation.InstallationID {
			return false, nil
		}
	}
	if err := store.Create(ctx, installation); err != nil {
		return false, err
	}
	return true, nil
}

func (store *memorySageXInstallationStore) Update(_ context.Context, installation *model.SageXInstallation) error {
	if store.installationsByID[installation.ID] == nil {
		return errors.New("安装记录不存在")
	}
	store.installationsByID[installation.ID] = cloneSageXInstallation(installation)
	return nil
}

func (store *memorySageXInstallationStore) GetByID(_ context.Context, id uint) (*model.SageXInstallation, error) {
	return cloneSageXInstallation(store.installationsByID[id]), nil
}

func (store *memorySageXInstallationStore) GetByInstallationID(_ context.Context, installationID string) (*model.SageXInstallation, error) {
	for _, installation := range store.installationsByID {
		if installation.InstallationID == installationID {
			return cloneSageXInstallation(installation), nil
		}
	}
	return nil, nil
}

func (store *memorySageXInstallationStore) GetByTenantAndInstallationID(_ context.Context, tenantID uint, installationID string) (*model.SageXInstallation, error) {
	for _, installation := range store.installationsByID {
		if installation.TenantID == tenantID && installation.InstallationID == installationID {
			return cloneSageXInstallation(installation), nil
		}
	}
	return nil, nil
}

func (store *memorySageXInstallationStore) TouchLastSeen(_ context.Context, id uint, lastSeenAt time.Time) error {
	installation := store.installationsByID[id]
	if installation == nil {
		return errors.New("安装记录不存在")
	}
	installation.LastSeenAt = &lastSeenAt
	return nil
}

func cloneSageXInstallation(installation *model.SageXInstallation) *model.SageXInstallation {
	if installation == nil {
		return nil
	}
	clonedInstallation := *installation
	if installation.LastSeenAt != nil {
		lastSeenAt := *installation.LastSeenAt
		clonedInstallation.LastSeenAt = &lastSeenAt
	}
	return &clonedInstallation
}

func TestSageXInstallation_CreateGeneratesTokenAndDefaultsStatus(t *testing.T) {
	ctx := context.Background()
	store := newMemorySageXInstallationStore()
	installationService := NewSageXUploadService(store)
	installation := &model.SageXInstallation{TenantID: 51, InstallationID: "install-51"}

	if err := installationService.CreateInstallation(ctx, installation); err != nil {
		t.Fatalf("创建安装记录失败：%v", err)
	}
	if installation.ID == 0 {
		t.Fatal("创建安装记录后没有生成记录 ID")
	}
	if installation.Status != 1 {
		t.Fatalf("安装记录状态为 %d，期望为 1", installation.Status)
	}
	if !strings.HasPrefix(installation.Token, "sx_") {
		t.Fatalf("安装凭证为 %q，期望以 sx_ 开头", installation.Token)
	}
	tokenBytes, err := hex.DecodeString(strings.TrimPrefix(installation.Token, "sx_"))
	if err != nil || len(tokenBytes) != 24 {
		t.Fatalf("安装凭证解码长度为 %d，错误为 %v", len(tokenBytes), err)
	}

	persistedInstallation, err := store.GetByID(ctx, installation.ID)
	if err != nil {
		t.Fatalf("按 ID 查询安装记录失败：%v", err)
	}
	if persistedInstallation == nil || persistedInstallation.Token != installation.Token {
		t.Fatalf("持久化安装记录为 %+v，期望凭证为 %q", persistedInstallation, installation.Token)
	}
}

func TestSageXInstallation_CreatePreservesProvidedToken(t *testing.T) {
	installation := &model.SageXInstallation{
		TenantID:       52,
		InstallationID: "install-52",
		Token:          "configured-token",
		Status:         1,
	}
	installationService := NewSageXUploadService(newMemorySageXInstallationStore())

	if err := installationService.CreateInstallation(context.Background(), installation); err != nil {
		t.Fatalf("创建安装记录失败：%v", err)
	}
	if installation.Token != "configured-token" {
		t.Fatalf("安装凭证为 %q，期望保留预设凭证", installation.Token)
	}
}

func TestSageXInstallation_CreateRejectsNil(t *testing.T) {
	installationService := NewSageXUploadService(newMemorySageXInstallationStore())
	if err := installationService.CreateInstallation(context.Background(), nil); !errors.Is(err, ErrSageXInvalidEnvelope) {
		t.Fatalf("空安装记录错误为 %v，期望为 %v", err, ErrSageXInvalidEnvelope)
	}
}

func TestSageXInstallation_UpdateRejectsMissingIdentity(t *testing.T) {
	installationService := NewSageXUploadService(newMemorySageXInstallationStore())
	for _, installation := range []*model.SageXInstallation{nil, {Name: "missing id"}} {
		if err := installationService.UpdateInstallation(context.Background(), installation); !errors.Is(err, ErrSageXInvalidEnvelope) {
			t.Fatalf("更新安装记录 %+v 的错误为 %v，期望为 %v", installation, err, ErrSageXInvalidEnvelope)
		}
	}
}

func TestSageXInstallation_UpdateAndGettersUseStoredInstallation(t *testing.T) {
	ctx := context.Background()
	store := newMemorySageXInstallationStore()
	installationService := NewSageXUploadService(store)
	installation := &model.SageXInstallation{TenantID: 53, InstallationID: "install-53", Token: "token-53", Status: 1}
	if err := installationService.CreateInstallation(ctx, installation); err != nil {
		t.Fatalf("创建安装记录失败：%v", err)
	}

	installation.Name = "updated installation"
	installation.Status = 0
	if err := installationService.UpdateInstallation(ctx, installation); err != nil {
		t.Fatalf("更新安装记录失败：%v", err)
	}

	installationByID, err := installationService.GetInstallationByID(ctx, installation.ID)
	if err != nil {
		t.Fatalf("按 ID 查询安装记录失败：%v", err)
	}
	if installationByID == nil || installationByID.Name != "updated installation" || installationByID.Status != 0 {
		t.Fatalf("按 ID 查询结果为 %+v，期望得到更新后的安装记录", installationByID)
	}

	installationByInstallationID, err := installationService.GetInstallationByInstallationID(ctx, installation.InstallationID)
	if err != nil {
		t.Fatalf("按安装实例 ID 查询失败：%v", err)
	}
	if installationByInstallationID == nil || installationByInstallationID.ID != installation.ID {
		t.Fatalf("按安装实例 ID 查询结果为 %+v，期望记录 ID 为 %d", installationByInstallationID, installation.ID)
	}
}
