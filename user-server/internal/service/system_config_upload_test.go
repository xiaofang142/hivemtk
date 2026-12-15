package service

import (
	"context"
	"encoding/json"
	"errors"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/repository"
	"testing"

	"gorm.io/gorm"
)

type stubSystemConfigRepo struct {
	cfg *model.SystemConfig
	err error
}

func (s *stubSystemConfigRepo) GetConfig(context.Context) (*model.SystemConfig, error) {
	return s.cfg, s.err
}

func (s *stubSystemConfigRepo) SaveConfig(_ context.Context, cfg *model.SystemConfig) (*model.SystemConfig, error) {
	return cfg, nil
}

func (s *stubSystemConfigRepo) CountUsers(context.Context) (int64, error) { return 0, nil }
func (s *stubSystemConfigRepo) PingDB(context.Context) bool               { return true }

func svcWithRepo(repo repository.SystemConfigRepository) *SystemConfigService {
	return &SystemConfigService{repo: repo}
}

func TestResolveUploadMaxBytesUsesPersistedValue(t *testing.T) {
	svc := svcWithRepo(&stubSystemConfigRepo{cfg: &model.SystemConfig{MaxUploadSizeMB: 200}})

	if got := svc.ResolveUploadMaxBytes(context.Background()); got != 200*1024*1024 {
		t.Fatalf("want %d, got %d", 200*1024*1024, got)
	}
}

func TestResolveUploadMaxBytesDoesNotInheritGetConfigDefault(t *testing.T) {
	svc := svcWithRepo(&stubSystemConfigRepo{err: gorm.ErrRecordNotFound})

	cfg, err := svc.GetConfig(context.Background())
	if err != nil {
		t.Fatalf("GetConfig 不该返回 error：%v", err)
	}
	if cfg.MaxUploadSizeMB != 50 {
		t.Fatalf("前提变了：GetConfig 的兜底应是 50，实际 %d", cfg.MaxUploadSizeMB)
	}
	if got := svc.ResolveUploadMaxBytes(context.Background()); got != 0 {
		t.Fatalf("读不到配置时应报 0（不是 defaultConfig 的 50MB）：got %d", got)
	}
}

func TestGetConfigReturnsRepositoryFailure(t *testing.T) {
	storeErr := errors.New("store unavailable")
	svc := svcWithRepo(&stubSystemConfigRepo{err: storeErr})

	if _, err := svc.GetConfig(context.Background()); !errors.Is(err, storeErr) {
		t.Fatalf("GetConfig 应返回存储错误 %v，实际 %v", storeErr, err)
	}
}

func TestFillUnsetFromExistingRejectsReadFailure(t *testing.T) {
	storeErr := errors.New("configuration read failed")
	svc := svcWithRepo(&stubSystemConfigRepo{err: storeErr})
	request := &model.SystemConfig{Name: "changed"}
	keys := map[string]json.RawMessage{"site_name": nil}
	if result, err := svc.FillUnsetFromExisting(context.Background(), request, keys); result != nil || !errors.Is(err, storeErr) {
		t.Fatalf("read failure produced configuration %+v and error %v", result, err)
	}
}

func TestFillUnsetFromExistingUsesDefaultsOnlyForMissingRow(t *testing.T) {
	keys := map[string]json.RawMessage{"enable_register": nil}
	svc := svcWithRepo(&stubSystemConfigRepo{err: gorm.ErrRecordNotFound})
	result, err := svc.FillUnsetFromExisting(context.Background(), &model.SystemConfig{}, keys)
	if err != nil || result.EnableRegister || !result.EnableEmailMarketing || !result.EnableRAG || result.MaxUploadSizeMB != 50 {
		t.Fatalf("unexpected first save: %+v, %v", result, err)
	}
	svc = svcWithRepo(&stubSystemConfigRepo{})
	if _, err := svc.FillUnsetFromExisting(context.Background(), &model.SystemConfig{}, keys); !errors.Is(err, gorm.ErrInvalidData) {
		t.Fatalf("unexpected error for nil row: %v", err)
	}
}

func TestFillUnsetFromExistingPreservesOmittedSwitchesAndExplicitFalse(t *testing.T) {
	stored := &model.SystemConfig{EnableRegister: true, EnableEmailMarketing: false, EnableRAG: true, MaintenanceMode: true, MaxUsers: 18, MaxUploadSizeMB: 75}
	svc := svcWithRepo(&stubSystemConfigRepo{cfg: stored})
	request := &model.SystemConfig{Name: "changed", EnableRegister: false}
	keys := map[string]json.RawMessage{"site_name": nil, "enable_register": nil}
	result, err := svc.FillUnsetFromExisting(context.Background(), request, keys)
	if err != nil {
		t.Fatal(err)
	}
	if result.EnableRegister || result.EnableEmailMarketing || !result.EnableRAG || !result.MaintenanceMode || result.MaxUsers != 18 || result.MaxUploadSizeMB != 75 {
		t.Fatalf("unexpected partial save: %+v", result)
	}
}

func TestResolveUploadMaxBytesTreatsNonPositiveAsUnset(t *testing.T) {
	for _, v := range []int{0, -1, -50} {
		svc := svcWithRepo(&stubSystemConfigRepo{cfg: &model.SystemConfig{MaxUploadSizeMB: v}})
		if got := svc.ResolveUploadMaxBytes(context.Background()); got != 0 {
			t.Fatalf("MaxUploadSizeMB=%d 应视为未配置：got %d", v, got)
		}
	}
}

func TestResolveUploadMaxBytesNilSafe(t *testing.T) {
	var nilSvc *SystemConfigService
	if got := nilSvc.ResolveUploadMaxBytes(context.Background()); got != 0 {
		t.Fatalf("nil 服务体应报 0：got %d", got)
	}
	if got := svcWithRepo(nil).ResolveUploadMaxBytes(context.Background()); got != 0 {
		t.Fatalf("nil 仓储应报 0：got %d", got)
	}
}

func TestResolveUploadMaxBytesNilConfigRow(t *testing.T) {
	svc := svcWithRepo(&stubSystemConfigRepo{cfg: nil})
	if got := svc.ResolveUploadMaxBytes(context.Background()); got != 0 {
		t.Fatalf("(nil, nil) 应报 0 而非崩：got %d", got)
	}
}
