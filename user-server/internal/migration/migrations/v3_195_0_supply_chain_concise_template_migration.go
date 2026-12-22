package migrations

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"hivemtk-user/internal/migration"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

type SupplyChainConciseTemplateMigration struct {
	db *gorm.DB
}

func NewSupplyChainConciseTemplateMigration(db *gorm.DB) *SupplyChainConciseTemplateMigration {
	return &SupplyChainConciseTemplateMigration{db: db}
}

var _ migration.Migration = (*SupplyChainConciseTemplateMigration)(nil)

func (*SupplyChainConciseTemplateMigration) Version() string { return "v3.195.0" }

func (*SupplyChainConciseTemplateMigration) Name() string {
	return "供应链通知模板精简"
}

func (*SupplyChainConciseTemplateMigration) Description() string {
	return "发布精简后的供应链通知模板版本，移除需求方与服务方证据及会话链接"
}

var supplyChainConciseTemplateRetiredVariables = []string{
	"buyer_evidence_url",
	"seller_evidence_url",
	"buyer_conversation_url",
	"seller_conversation_url",
}

func (migration *SupplyChainConciseTemplateMigration) Up(ctx context.Context) error {
	if migration == nil || migration.db == nil || ctx == nil {
		return errors.New("supply chain concise template migration unavailable")
	}
	systemCtx := tenant.WithSystemScope(ctx)
	return migration.db.WithContext(systemCtx).Transaction(func(transaction *gorm.DB) error {
		var states []model.SupplyChainNotificationTemplateState
		if err := transaction.Where("disabled = ? AND active_version > 0", false).
			Order("tenant_id ASC, template_key ASC").Find(&states).Error; err != nil {
			return err
		}
		for _, state := range states {
			var active model.SupplyChainNotificationTemplateRevision
			err := transaction.Where("tenant_id = ? AND template_key = ? AND version = ?", state.TenantID, state.TemplateKey, state.ActiveVersion).
				First(&active).Error
			if errors.Is(err, gorm.ErrRecordNotFound) {
				continue
			}
			if err != nil {
				return err
			}
			body, changed := stripSupplyChainConciseTemplateBody(active.Body)
			schema, schemaChanged, err := stripSupplyChainConciseTemplateSchema(active.VariableSchemaJSON)
			if err != nil {
				return fmt.Errorf("parse supply chain template schema tenant %d channel %s version %d: %w", state.TenantID, state.TemplateKey, active.Version, err)
			}
			if !changed && !schemaChanged {
				continue
			}
			var maxVersion uint
			if err := transaction.Model(&model.SupplyChainNotificationTemplateRevision{}).
				Where("tenant_id = ? AND template_key = ?", state.TenantID, state.TemplateKey).
				Select("COALESCE(MAX(version), 0)").Scan(&maxVersion).Error; err != nil {
				return err
			}
			nextVersion := maxVersion + 1
			if nextVersion <= state.ActiveVersion {
				nextVersion = state.ActiveVersion + 1
			}
			revision := model.SupplyChainNotificationTemplateRevision{
				ID: uuid.NewString(), TenantID: state.TenantID, TemplateKey: state.TemplateKey,
				Version: nextVersion, Title: active.Title, Body: body, VariableSchemaJSON: schema,
				SensitivityPolicy: active.SensitivityPolicy, RenderMode: active.RenderMode,
				Status: "active", CreatedBy: 0,
			}
			if err := transaction.Create(&revision).Error; err != nil {
				return fmt.Errorf("create concise template revision tenant %d channel %s: %w", state.TenantID, state.TemplateKey, err)
			}
			if err := transaction.Model(&model.SupplyChainNotificationTemplateState{}).
				Where("id = ?", state.ID).
				Updates(map[string]any{
					"active_version": nextVersion,
					"version":        state.Version + 1,
					"updated_by":     0,
				}).Error; err != nil {
				return fmt.Errorf("activate concise template revision tenant %d channel %s: %w", state.TenantID, state.TemplateKey, err)
			}
			release := model.SupplyChainNotificationTemplateRelease{
				ID: uuid.NewString(), TenantID: state.TenantID, TemplateKey: state.TemplateKey,
				Action: "publish", FromVersion: state.ActiveVersion, ToVersion: nextVersion,
				ActorUserID: 0, Reason: "系统发布精简供应链通知模板",
			}
			if err := transaction.Create(&release).Error; err != nil {
				return fmt.Errorf("record concise template release tenant %d channel %s: %w", state.TenantID, state.TemplateKey, err)
			}
		}
		return nil
	})
}

func (migration *SupplyChainConciseTemplateMigration) Down(context.Context) error {
	return nil
}

func stripSupplyChainConciseTemplateBody(body string) (string, bool) {
	lines := strings.Split(body, "\n")
	kept := make([]string, 0, len(lines))
	changed := false
	for _, line := range lines {
		remove := false
		for _, name := range supplyChainConciseTemplateRetiredVariables {
			if strings.Contains(line, "{{") && strings.Contains(line, name) {
				remove = true
				break
			}
		}
		if remove {
			changed = true
			continue
		}
		kept = append(kept, strings.TrimRight(line, " \t\r"))
	}
	if !changed {
		return body, false
	}
	result := strings.TrimSpace(strings.Join(kept, "\n"))
	for strings.Contains(result, "\n\n\n") {
		result = strings.ReplaceAll(result, "\n\n\n", "\n\n")
	}
	return result, true
}

func stripSupplyChainConciseTemplateSchema(raw string) (string, bool, error) {
	var entries []map[string]json.RawMessage
	if err := json.Unmarshal([]byte(raw), &entries); err != nil {
		return "", false, err
	}
	retired := make(map[string]bool, len(supplyChainConciseTemplateRetiredVariables))
	for _, name := range supplyChainConciseTemplateRetiredVariables {
		retired[name] = true
	}
	kept := make([]map[string]json.RawMessage, 0, len(entries))
	changed := false
	for _, entry := range entries {
		name := ""
		for _, key := range []string{"name", "Name"} {
			if value, exists := entry[key]; exists {
				if json.Unmarshal(value, &name) == nil {
					break
				}
			}
		}
		if retired[strings.TrimSpace(name)] {
			changed = true
			continue
		}
		kept = append(kept, entry)
	}
	if !changed {
		return raw, false, nil
	}
	encoded, err := json.Marshal(kept)
	if err != nil {
		return "", false, err
	}
	return string(encoded), true, nil
}
