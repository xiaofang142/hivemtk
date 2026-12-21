package repository

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var (
	ErrSupplyChainNotificationTemplateUnavailable = errors.New("supply-chain notification template unavailable")
	ErrSupplyChainNotificationTemplateInvalid     = errors.New("supply-chain notification template invalid")
	ErrSupplyChainNotificationTemplateNotFound    = errors.New("supply-chain notification template not found")
	ErrSupplyChainNotificationTemplateConflict    = errors.New("supply-chain notification template conflict")
	ErrSupplyChainNotificationTemplateDisabled    = errors.New("supply-chain notification template disabled")
)

type SupplyChainNotificationTemplateRepository interface {
	CreateRevision(ctx context.Context, actorUserID uint, revision model.SupplyChainNotificationTemplateRevision, reason string) (*model.SupplyChainNotificationTemplateRevision, error)
	GetRevision(ctx context.Context, tenantID uint, templateKey string, version uint) (*model.SupplyChainNotificationTemplateRevision, error)
	ListRevisions(ctx context.Context, tenantID uint, templateKey string) ([]model.SupplyChainNotificationTemplateRevision, error)
	PublishRevision(ctx context.Context, tenantID uint, actorUserID uint, templateKey string, version uint, reason string) (*model.SupplyChainNotificationTemplateRelease, error)
	RollbackRevision(ctx context.Context, tenantID uint, actorUserID uint, templateKey string, version uint, reason string) (*model.SupplyChainNotificationTemplateRelease, error)
	DisableTemplate(ctx context.Context, tenantID uint, actorUserID uint, templateKey string, reason string) (*model.SupplyChainNotificationTemplateRelease, error)
	FindActiveRevision(ctx context.Context, tenantID uint, templateKey string) (*model.SupplyChainNotificationTemplateRevision, error)
	ListReleases(ctx context.Context, tenantID uint, templateKey string) ([]model.SupplyChainNotificationTemplateRelease, error)
}

type supplyChainNotificationTemplateRepository struct {
	db *gorm.DB
}

func NewSupplyChainNotificationTemplateRepository() *supplyChainNotificationTemplateRepository {
	return &supplyChainNotificationTemplateRepository{db: GetDB()}
}

func NewSupplyChainNotificationTemplateRepositoryWithDB(database *gorm.DB) *supplyChainNotificationTemplateRepository {
	return &supplyChainNotificationTemplateRepository{db: database}
}

var _ SupplyChainNotificationTemplateRepository = (*supplyChainNotificationTemplateRepository)(nil)

func (repository *supplyChainNotificationTemplateRepository) CreateRevision(ctx context.Context, actorUserID uint, revision model.SupplyChainNotificationTemplateRevision, reason string) (*model.SupplyChainNotificationTemplateRevision, error) {
	if repository == nil || repository.db == nil || !supplyChainNotificationTemplateTenantAllowed(ctx, revision.TenantID) {
		return nil, ErrSupplyChainNotificationTemplateUnavailable
	}
	if actorUserID == 0 || !validSupplyChainNotificationTemplateKey(revision.TemplateKey) || revision.Version == 0 ||
		strings.TrimSpace(revision.Title) == "" || strings.TrimSpace(revision.Body) == "" ||
		strings.TrimSpace(revision.SensitivityPolicy) == "" || !json.Valid([]byte(revision.VariableSchemaJSON)) || strings.TrimSpace(revision.VariableSchemaJSON) == "" ||
		!validSupplyChainNotificationTemplateReason(reason) {
		return nil, ErrSupplyChainNotificationTemplateInvalid
	}
	if strings.TrimSpace(revision.RenderMode) == "" {
		revision.RenderMode = supplyChainNotificationRenderModeSingle
	}
	if !validSupplyChainNotificationTemplateRenderMode(revision.RenderMode) {
		return nil, ErrSupplyChainNotificationTemplateInvalid
	}
	revision.ID = newSupplyChainNotificationTemplateID()
	revision.Status = "draft"
	revision.CreatedBy = actorUserID
	err := repository.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var existing model.SupplyChainNotificationTemplateRevision
		err := tx.Where("tenant_id = ? AND template_key = ? AND version = ?", revision.TenantID, revision.TemplateKey, revision.Version).First(&existing).Error
		if err == nil {
			return ErrSupplyChainNotificationTemplateConflict
		}
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		if err := tx.Create(&revision).Error; err != nil {
			if isDuplicateKeyErr(err) || strings.Contains(err.Error(), "23505") {
				return ErrSupplyChainNotificationTemplateConflict
			}
			return err
		}
		if _, err := recordSupplyChainNotificationTemplateRelease(tx, revision.TenantID, actorUserID, revision.TemplateKey, "create", 0, revision.Version, strings.TrimSpace(reason)); err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		if errors.Is(err, ErrSupplyChainNotificationTemplateConflict) {
			return nil, ErrSupplyChainNotificationTemplateConflict
		}
		return nil, fmt.Errorf("%w: %v", ErrSupplyChainNotificationTemplateUnavailable, err)
	}
	return &revision, nil
}

func (repository *supplyChainNotificationTemplateRepository) GetRevision(ctx context.Context, tenantID uint, templateKey string, version uint) (*model.SupplyChainNotificationTemplateRevision, error) {
	if repository == nil || repository.db == nil || !supplyChainNotificationTemplateTenantAllowed(ctx, tenantID) {
		return nil, ErrSupplyChainNotificationTemplateUnavailable
	}
	if !validSupplyChainNotificationTemplateKey(templateKey) || version == 0 {
		return nil, ErrSupplyChainNotificationTemplateInvalid
	}
	var revision model.SupplyChainNotificationTemplateRevision
	err := repository.db.WithContext(ctx).
		Where("tenant_id = ? AND template_key = ? AND version = ?", tenantID, templateKey, version).
		First(&revision).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrSupplyChainNotificationTemplateNotFound
	}
	if err != nil {
		return nil, ErrSupplyChainNotificationTemplateUnavailable
	}
	return &revision, nil
}

func (repository *supplyChainNotificationTemplateRepository) ListRevisions(ctx context.Context, tenantID uint, templateKey string) ([]model.SupplyChainNotificationTemplateRevision, error) {
	if repository == nil || repository.db == nil || !supplyChainNotificationTemplateTenantAllowed(ctx, tenantID) {
		return nil, ErrSupplyChainNotificationTemplateUnavailable
	}
	if !validSupplyChainNotificationTemplateKey(templateKey) {
		return nil, ErrSupplyChainNotificationTemplateInvalid
	}
	var revisions []model.SupplyChainNotificationTemplateRevision
	if err := repository.db.WithContext(ctx).Where("tenant_id = ? AND template_key = ?", tenantID, templateKey).Order("version ASC").Find(&revisions).Error; err != nil {
		return nil, ErrSupplyChainNotificationTemplateUnavailable
	}
	return revisions, nil
}

func (repository *supplyChainNotificationTemplateRepository) PublishRevision(ctx context.Context, tenantID uint, actorUserID uint, templateKey string, version uint, reason string) (*model.SupplyChainNotificationTemplateRelease, error) {
	if repository == nil || repository.db == nil || !supplyChainNotificationTemplateTenantAllowed(ctx, tenantID) || actorUserID == 0 ||
		!validSupplyChainNotificationTemplateKey(templateKey) || version == 0 || !validSupplyChainNotificationTemplateReason(reason) {
		return nil, ErrSupplyChainNotificationTemplateInvalid
	}
	var release *model.SupplyChainNotificationTemplateRelease
	err := repository.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var revision model.SupplyChainNotificationTemplateRevision
		if err := tx.Where("tenant_id = ? AND template_key = ? AND version = ?", tenantID, templateKey, version).First(&revision).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrSupplyChainNotificationTemplateNotFound
			}
			return err
		}
		state, err := lockSupplyChainNotificationTemplateState(tx, tenantID, templateKey, actorUserID)
		if err != nil {
			return err
		}
		if state.Disabled {
			return ErrSupplyChainNotificationTemplateDisabled
		}
		if state.ActiveVersion != 0 {
			if err := tx.Model(&model.SupplyChainNotificationTemplateRevision{}).
				Where("tenant_id = ? AND template_key = ? AND version = ?", tenantID, templateKey, state.ActiveVersion).
				Update("status", "archived").Error; err != nil {
				return err
			}
		}
		if err := tx.Model(&model.SupplyChainNotificationTemplateRevision{}).
			Where("tenant_id = ? AND template_key = ? AND version = ?", tenantID, templateKey, version).
			Update("status", "active").Error; err != nil {
			return err
		}
		release, err = recordSupplyChainNotificationTemplateRelease(tx, tenantID, actorUserID, templateKey, "publish", state.ActiveVersion, version, strings.TrimSpace(reason))
		if err != nil {
			return err
		}
		state.ActiveVersion = version
		state.Version++
		state.UpdatedBy = actorUserID
		return tx.Save(state).Error
	})
	if err != nil {
		return nil, supplyChainNotificationTemplateWriteError(err)
	}
	return release, nil
}

func (repository *supplyChainNotificationTemplateRepository) RollbackRevision(ctx context.Context, tenantID uint, actorUserID uint, templateKey string, version uint, reason string) (*model.SupplyChainNotificationTemplateRelease, error) {
	if repository == nil || repository.db == nil || !supplyChainNotificationTemplateTenantAllowed(ctx, tenantID) || actorUserID == 0 ||
		!validSupplyChainNotificationTemplateKey(templateKey) || version == 0 || !validSupplyChainNotificationTemplateReason(reason) {
		return nil, ErrSupplyChainNotificationTemplateInvalid
	}
	var release *model.SupplyChainNotificationTemplateRelease
	err := repository.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var revision model.SupplyChainNotificationTemplateRevision
		if err := tx.Where("tenant_id = ? AND template_key = ? AND version = ?", tenantID, templateKey, version).First(&revision).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrSupplyChainNotificationTemplateNotFound
			}
			return err
		}
		if revision.Status == "draft" {
			return ErrSupplyChainNotificationTemplateNotFound
		}
		state, err := lockSupplyChainNotificationTemplateState(tx, tenantID, templateKey, actorUserID)
		if err != nil {
			return err
		}
		if state.Disabled {
			return ErrSupplyChainNotificationTemplateDisabled
		}
		if state.ActiveVersion == 0 {
			return ErrSupplyChainNotificationTemplateNotFound
		}
		if state.ActiveVersion != version {
			if err := tx.Model(&model.SupplyChainNotificationTemplateRevision{}).
				Where("tenant_id = ? AND template_key = ? AND version = ?", tenantID, templateKey, state.ActiveVersion).
				Update("status", "archived").Error; err != nil {
				return err
			}
			if err := tx.Model(&model.SupplyChainNotificationTemplateRevision{}).
				Where("tenant_id = ? AND template_key = ? AND version = ?", tenantID, templateKey, version).
				Update("status", "active").Error; err != nil {
				return err
			}
		}
		release, err = recordSupplyChainNotificationTemplateRelease(tx, tenantID, actorUserID, templateKey, "rollback", state.ActiveVersion, version, strings.TrimSpace(reason))
		if err != nil {
			return err
		}
		state.ActiveVersion = version
		state.Version++
		state.UpdatedBy = actorUserID
		return tx.Save(state).Error
	})
	if err != nil {
		return nil, supplyChainNotificationTemplateWriteError(err)
	}
	return release, nil
}

func (repository *supplyChainNotificationTemplateRepository) DisableTemplate(ctx context.Context, tenantID uint, actorUserID uint, templateKey string, reason string) (*model.SupplyChainNotificationTemplateRelease, error) {
	if repository == nil || repository.db == nil || !supplyChainNotificationTemplateTenantAllowed(ctx, tenantID) || actorUserID == 0 || !validSupplyChainNotificationTemplateKey(templateKey) || !validSupplyChainNotificationTemplateReason(reason) {
		return nil, ErrSupplyChainNotificationTemplateInvalid
	}
	var release *model.SupplyChainNotificationTemplateRelease
	err := repository.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		state, err := lockSupplyChainNotificationTemplateState(tx, tenantID, templateKey, actorUserID)
		if err != nil {
			return err
		}
		if state.Disabled {
			return ErrSupplyChainNotificationTemplateDisabled
		}
		previousVersion := state.ActiveVersion
		if previousVersion != 0 {
			if err := tx.Model(&model.SupplyChainNotificationTemplateRevision{}).
				Where("tenant_id = ? AND template_key = ? AND version = ?", tenantID, templateKey, previousVersion).
				Update("status", "archived").Error; err != nil {
				return err
			}
		}
		release, err = recordSupplyChainNotificationTemplateRelease(tx, tenantID, actorUserID, templateKey, "disable", previousVersion, 0, strings.TrimSpace(reason))
		if err != nil {
			return err
		}
		state.ActiveVersion = 0
		state.Disabled = true
		state.Version++
		state.UpdatedBy = actorUserID
		return tx.Save(state).Error
	})
	if err != nil {
		return nil, supplyChainNotificationTemplateWriteError(err)
	}
	return release, nil
}

func (repository *supplyChainNotificationTemplateRepository) FindActiveRevision(ctx context.Context, tenantID uint, templateKey string) (*model.SupplyChainNotificationTemplateRevision, error) {
	if repository == nil || repository.db == nil || !supplyChainNotificationTemplateTenantAllowed(ctx, tenantID) || !validSupplyChainNotificationTemplateKey(templateKey) {
		return nil, ErrSupplyChainNotificationTemplateUnavailable
	}
	var state model.SupplyChainNotificationTemplateState
	err := repository.db.WithContext(ctx).Where("tenant_id = ? AND template_key = ?", tenantID, templateKey).First(&state).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrSupplyChainNotificationTemplateNotFound
	}
	if err != nil {
		return nil, ErrSupplyChainNotificationTemplateUnavailable
	}
	if state.Disabled {
		return nil, ErrSupplyChainNotificationTemplateDisabled
	}
	if state.ActiveVersion == 0 {
		return nil, ErrSupplyChainNotificationTemplateNotFound
	}
	var revision model.SupplyChainNotificationTemplateRevision
	err = repository.db.WithContext(ctx).Where("tenant_id = ? AND template_key = ? AND version = ?", tenantID, templateKey, state.ActiveVersion).First(&revision).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrSupplyChainNotificationTemplateNotFound
	}
	if err != nil {
		return nil, ErrSupplyChainNotificationTemplateUnavailable
	}
	return &revision, nil
}

func (repository *supplyChainNotificationTemplateRepository) ListReleases(ctx context.Context, tenantID uint, templateKey string) ([]model.SupplyChainNotificationTemplateRelease, error) {
	if repository == nil || repository.db == nil || !supplyChainNotificationTemplateTenantAllowed(ctx, tenantID) || !validSupplyChainNotificationTemplateKey(templateKey) {
		return nil, ErrSupplyChainNotificationTemplateUnavailable
	}
	var releases []model.SupplyChainNotificationTemplateRelease
	if err := repository.db.WithContext(ctx).Where("tenant_id = ? AND template_key = ?", tenantID, templateKey).Order("created_at ASC, id ASC").Find(&releases).Error; err != nil {
		return nil, ErrSupplyChainNotificationTemplateUnavailable
	}
	return releases, nil
}

func lockSupplyChainNotificationTemplateState(tx *gorm.DB, tenantID uint, templateKey string, actorUserID uint) (*model.SupplyChainNotificationTemplateState, error) {
	state := model.SupplyChainNotificationTemplateState{
		TenantID: tenantID, TemplateKey: templateKey, Version: 1, UpdatedBy: actorUserID,
	}
	if err := tx.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "tenant_id"}, {Name: "template_key"}}, DoNothing: true}).Create(&state).Error; err != nil {
		return nil, err
	}
	var locked model.SupplyChainNotificationTemplateState
	if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("tenant_id = ? AND template_key = ?", tenantID, templateKey).First(&locked).Error; err != nil {
		return nil, err
	}
	return &locked, nil
}

func recordSupplyChainNotificationTemplateRelease(tx *gorm.DB, tenantID uint, actorUserID uint, templateKey string, action string, fromVersion uint, toVersion uint, reason string) (*model.SupplyChainNotificationTemplateRelease, error) {
	release := model.SupplyChainNotificationTemplateRelease{
		ID: newSupplyChainNotificationTemplateID(), TenantID: tenantID, TemplateKey: templateKey,
		Action: action, FromVersion: fromVersion, ToVersion: toVersion, ActorUserID: actorUserID, Reason: reason,
	}
	if err := tx.Create(&release).Error; err != nil {
		return nil, err
	}
	return &release, nil
}

func newSupplyChainNotificationTemplateID() string {
	return uuid.NewString()
}

func validSupplyChainNotificationTemplateReason(reason string) bool {
	trimmed := strings.TrimSpace(reason)
	return trimmed != "" && len(trimmed) <= 500
}

const (
	supplyChainNotificationRenderModeSingle    = "single"
	supplyChainNotificationRenderModeMultipart = "multipart"
)

func validSupplyChainNotificationTemplateRenderMode(renderMode string) bool {
	switch strings.TrimSpace(renderMode) {
	case supplyChainNotificationRenderModeSingle, supplyChainNotificationRenderModeMultipart:
		return true
	default:
		return false
	}
}

func validSupplyChainNotificationTemplateKey(templateKey string) bool {
	switch templateKey {
	case "in_app", "feishu", "wecom", "telegram":
		return true
	default:
		return false
	}
}

func supplyChainNotificationTemplateTenantAllowed(ctx context.Context, tenantID uint) bool {
	if ctx == nil || tenant.IsSystemScope(ctx) {
		return false
	}
	contextTenantID, ok := tenant.FromContext(ctx)
	return ok && contextTenantID == tenantID && tenantID != 0
}

func supplyChainNotificationTemplateWriteError(err error) error {
	switch {
	case errors.Is(err, ErrSupplyChainNotificationTemplateNotFound):
		return ErrSupplyChainNotificationTemplateNotFound
	case errors.Is(err, ErrSupplyChainNotificationTemplateDisabled):
		return ErrSupplyChainNotificationTemplateDisabled
	case errors.Is(err, ErrSupplyChainNotificationTemplateConflict):
		return ErrSupplyChainNotificationTemplateConflict
	case errors.Is(err, ErrSupplyChainNotificationTemplateInvalid):
		return ErrSupplyChainNotificationTemplateInvalid
	default:
		return ErrSupplyChainNotificationTemplateUnavailable
	}
}
