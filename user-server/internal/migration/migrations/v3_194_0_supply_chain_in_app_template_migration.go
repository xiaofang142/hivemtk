package migrations

import (
	"context"
	"errors"
	"fmt"
	"sort"

	"hivemtk-user/internal/migration"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

type SupplyChainInAppTemplateMigration struct {
	db *gorm.DB
}

func NewSupplyChainInAppTemplateMigration(db *gorm.DB) *SupplyChainInAppTemplateMigration {
	return &SupplyChainInAppTemplateMigration{db: db}
}

var _ migration.Migration = (*SupplyChainInAppTemplateMigration)(nil)

func (*SupplyChainInAppTemplateMigration) Version() string { return "v3.194.0" }

func (*SupplyChainInAppTemplateMigration) Name() string {
	return "供应链默认站内通知模板"
}

func (*SupplyChainInAppTemplateMigration) Description() string {
	return "为已配置供应链外部通知模板且缺少站内模板的租户补建默认 in_app 模板并发布版本"
}

func (migration *SupplyChainInAppTemplateMigration) Up(ctx context.Context) error {
	if migration == nil || migration.db == nil || ctx == nil {
		return errors.New("supply chain in-app template migration unavailable")
	}
	systemCtx := tenant.WithSystemScope(ctx)
	return migration.db.WithContext(systemCtx).Transaction(func(transaction *gorm.DB) error {
		var sourceStates []model.SupplyChainNotificationTemplateState
		if err := transaction.Where("template_key IN ?", []string{"feishu", "wecom"}).
			Order("tenant_id ASC, template_key ASC").Find(&sourceStates).Error; err != nil {
			return err
		}
		sourceByTenant := make(map[uint]model.SupplyChainNotificationTemplateState)
		tenantIDs := make([]uint, 0)
		for _, state := range sourceStates {
			if state.Disabled || state.ActiveVersion == 0 {
				continue
			}
			if _, exists := sourceByTenant[state.TenantID]; exists {
				continue
			}
			sourceByTenant[state.TenantID] = state
			tenantIDs = append(tenantIDs, state.TenantID)
		}
		sort.Slice(tenantIDs, func(left, right int) bool { return tenantIDs[left] < tenantIDs[right] })
		for _, tenantID := range tenantIDs {
			var existing model.SupplyChainNotificationTemplateState
			err := transaction.Where("tenant_id = ? AND template_key = ?", tenantID, "in_app").First(&existing).Error
			if err == nil {
				continue
			}
			if !errors.Is(err, gorm.ErrRecordNotFound) {
				return err
			}
			sourceState := sourceByTenant[tenantID]
			var sourceRevision model.SupplyChainNotificationTemplateRevision
			err = transaction.Where("tenant_id = ? AND template_key = ? AND version = ?", tenantID, sourceState.TemplateKey, sourceState.ActiveVersion).
				First(&sourceRevision).Error
			if errors.Is(err, gorm.ErrRecordNotFound) {
				continue
			}
			if err != nil {
				return err
			}
			revision := model.SupplyChainNotificationTemplateRevision{
				ID: uuid.NewString(), TenantID: tenantID, TemplateKey: "in_app", Version: 1,
				Title: sourceRevision.Title, Body: sourceRevision.Body,
				VariableSchemaJSON: sourceRevision.VariableSchemaJSON,
				SensitivityPolicy:  sourceRevision.SensitivityPolicy, RenderMode: sourceRevision.RenderMode,
				Status: "active", CreatedBy: 0,
			}
			if err := transaction.Create(&revision).Error; err != nil {
				return fmt.Errorf("seed in-app template revision tenant %d: %w", tenantID, err)
			}
			state := model.SupplyChainNotificationTemplateState{
				TenantID: tenantID, TemplateKey: "in_app", ActiveVersion: 1,
				Disabled: false, Version: 1, UpdatedBy: 0,
			}
			if err := transaction.Create(&state).Error; err != nil {
				return fmt.Errorf("seed in-app template state tenant %d: %w", tenantID, err)
			}
			release := model.SupplyChainNotificationTemplateRelease{
				ID: uuid.NewString(), TenantID: tenantID, TemplateKey: "in_app",
				Action: "publish", FromVersion: 0, ToVersion: 1, ActorUserID: 0,
				Reason: "系统初始化默认站内通知模板",
			}
			if err := transaction.Create(&release).Error; err != nil {
				return fmt.Errorf("seed in-app template release tenant %d: %w", tenantID, err)
			}
		}
		return nil
	})
}

func (*SupplyChainInAppTemplateMigration) Down(context.Context) error {
	return nil
}
