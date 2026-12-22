package repository

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"hivemtk-user/internal/model"
	_db "hivemtk-user/internal/pkg/db"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/utils/logger"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var ErrSupplyChainConfigUnavailable = errors.New("supply-chain config repository unavailable")
var ErrSupplyChainConfigNotFound = errors.New("supply-chain config target not found")
var ErrSupplyChainConfigVersionConflict = errors.New("supply-chain config version conflict")
var ErrSupplyChainConfigAdminForbidden = errors.New("supply-chain config administrator forbidden")
var ErrSupplyChainConfigInvalid = errors.New("supply-chain config invalid")

type SupplyChainConfigRepository interface {
	IsTenantAdmin(ctx context.Context, tenantID, userID uint) (bool, error)
	ListAgents(ctx context.Context, tenantID uint) ([]model.SupplyChainAgent, error)
	ListBindings(ctx context.Context, tenantID uint) ([]model.SupplyChainAccountBinding, error)
	FindBinding(ctx context.Context, tenantID uint, accountID string) (*model.SupplyChainAccountBinding, error)
	CreateAgent(ctx context.Context, actorUserID uint, agent model.SupplyChainAgent, reason string) (*model.SupplyChainAgent, error)
	UpdateAgent(ctx context.Context, actorUserID uint, agent model.SupplyChainAgent, expectedVersion uint, reason string) (*model.SupplyChainAgent, error)
	DeleteAgent(ctx context.Context, actorUserID uint, tenantID uint, agentID uint, expectedVersion uint, reason string) error
	UpsertBinding(ctx context.Context, actorUserID uint, binding model.SupplyChainAccountBinding, enabled bool, expectedVersion uint, reason string) (*model.SupplyChainAccountBinding, error)
	SaveAccountBinding(ctx context.Context, actorUserID uint, tenantID uint, channelAccountID string, agentID uint64, enabled bool, reason string) (*model.SupplyChainAccountBinding, error)
}

type supplyChainConfigRepository struct {
	db *gorm.DB
}

func NewSupplyChainConfigRepository() SupplyChainConfigRepository {
	return NewSupplyChainConfigRepositoryWithDB(_db.GetDB())
}

func NewSupplyChainConfigRepositoryWithDB(database *gorm.DB) SupplyChainConfigRepository {
	return &supplyChainConfigRepository{db: database}
}

func (repository *supplyChainConfigRepository) IsTenantAdmin(ctx context.Context, tenantID, userID uint) (bool, error) {
	if repository == nil || repository.db == nil || !supplyChainScopeTenantAllowed(ctx, tenantID) || userID == 0 {
		return false, ErrSupplyChainConfigUnavailable
	}
	var count int64
	err := repository.db.WithContext(ctx).Model(&model.SystemUser{}).
		Where("tenant_id = ? AND id = ? AND role = ? AND status = ? AND enabled = ?", tenantID, userID, model.SystemUserRoleAdmin, 1, true).
		Count(&count).Error
	return count == 1, err
}

func (repository *supplyChainConfigRepository) FindBinding(ctx context.Context, tenantID uint, accountID string) (*model.SupplyChainAccountBinding, error) {
	if repository == nil || repository.db == nil || !supplyChainScopeTenantAllowed(ctx, tenantID) || strings.TrimSpace(accountID) == "" {
		return nil, ErrSupplyChainConfigUnavailable
	}
	var binding model.SupplyChainAccountBinding
	err := repository.db.WithContext(ctx).Where("tenant_id = ? AND channel_account_id = ?", tenantID, accountID).First(&binding).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &binding, nil
}

func (repository *supplyChainConfigRepository) ListAgents(ctx context.Context, tenantID uint) ([]model.SupplyChainAgent, error) {
	if repository == nil || repository.db == nil || !supplyChainScopeTenantAllowed(ctx, tenantID) {
		return nil, ErrSupplyChainConfigUnavailable
	}
	var agents []model.SupplyChainAgent
	if err := repository.db.WithContext(ctx).Where("tenant_id = ?", tenantID).Order("id ASC").Find(&agents).Error; err != nil {
		return nil, err
	}
	if len(agents) == 0 || !repository.db.Migrator().HasTable(&model.SupplyChainAgentRevision{}) {
		return agents, nil
	}
	var revisions []model.SupplyChainAgentRevision
	if err := repository.db.WithContext(ctx).Where("tenant_id = ?", tenantID).Order("agent_id ASC, version DESC").Find(&revisions).Error; err != nil {
		return nil, err
	}
	latestRevisionByAgentID := make(map[uint64]model.SupplyChainAgentRevision, len(agents))
	for _, revision := range revisions {
		if _, exists := latestRevisionByAgentID[revision.AgentID]; !exists {
			latestRevisionByAgentID[revision.AgentID] = revision
		}
	}
	for index := range agents {
		if revision, exists := latestRevisionByAgentID[agents[index].ID]; exists {
			agents[index].Description = strings.TrimSpace(revision.Description)
			agents[index].ExtractionModel = strings.TrimSpace(revision.ExtractionModel)
			agents[index].MatchingModel = strings.TrimSpace(revision.MatchingModel)
			agents[index].MatchingPrompt = strings.TrimSpace(revision.MatchingPrompt)
		}
	}
	return agents, nil
}

type supplyChainBindingAccountRow struct {
	ID                  uint64    `gorm:"column:id"`
	TenantID            uint      `gorm:"column:tenant_id"`
	ChannelAccountID    string    `gorm:"column:channel_account_id"`
	AgentID             uint64    `gorm:"column:agent_id"`
	AccountGroupID      string    `gorm:"column:account_group_id"`
	AccountGroupVersion uint      `gorm:"column:account_group_version"`
	Enabled             bool      `gorm:"column:enabled"`
	Version             uint      `gorm:"column:version"`
	CreatedAt           time.Time `gorm:"column:created_at"`
	UpdatedAt           time.Time `gorm:"column:updated_at"`
	AccountName         string    `gorm:"column:account_name"`
	AccountStatus       int       `gorm:"column:account_status"`
	ChannelID           uint      `gorm:"column:channel_id"`
	ChannelCode         string    `gorm:"-"`
}

func (repository *supplyChainConfigRepository) ListBindings(ctx context.Context, tenantID uint) ([]model.SupplyChainAccountBinding, error) {
	if repository == nil || repository.db == nil || !supplyChainScopeTenantAllowed(ctx, tenantID) {
		return nil, ErrSupplyChainConfigUnavailable
	}
	var rows []supplyChainBindingAccountRow
	err := repository.db.WithContext(ctx).
		Table("supply_chain_account_bindings AS binding").
		Select(`binding.id, binding.tenant_id, binding.channel_account_id, binding.agent_id,
			binding.account_group_id, binding.account_group_version, binding.enabled, binding.version,
			binding.created_at, binding.updated_at,
			COALESCE(account.name, '') AS account_name,
			COALESCE(account.status, 0) AS account_status,
			COALESCE(account.channel_id, 0) AS channel_id`).
		Joins("LEFT JOIN channel_accounts AS account ON account.tenant_id = binding.tenant_id AND account.id::text = binding.channel_account_id").
		Where("binding.tenant_id = ?", tenantID).
		Order("binding.channel_account_id ASC").
		Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	channelIDs := make([]uint, 0, len(rows))
	seenChannelIDs := make(map[uint]bool, len(rows))
	for _, row := range rows {
		if row.ChannelID > 0 && !seenChannelIDs[row.ChannelID] {
			seenChannelIDs[row.ChannelID] = true
			channelIDs = append(channelIDs, row.ChannelID)
		}
	}
	channelCodes := make(map[uint]string, len(channelIDs))
	if len(channelIDs) > 0 {
		var channels []model.Channel
		if err := repository.db.WithContext(tenant.WithSystemScope(ctx)).
			Where("id IN ? AND tenant_id IN ?", channelIDs, []uint{0, tenantID}).
			Find(&channels).Error; err != nil {
			return nil, err
		}
		for _, channel := range channels {
			channelCodes[channel.ID] = strings.TrimSpace(channel.Code)
		}
	}
	bindings := make([]model.SupplyChainAccountBinding, 0, len(rows))
	for _, row := range rows {
		bindings = append(bindings, model.SupplyChainAccountBinding{
			ID: row.ID, TenantID: row.TenantID, ChannelAccountID: row.ChannelAccountID, AgentID: row.AgentID,
			AccountGroupID: row.AccountGroupID, AccountGroupVersion: row.AccountGroupVersion,
			Enabled: row.Enabled, Version: row.Version,
			AccountName: row.AccountName, AccountStatus: row.AccountStatus, ChannelCode: channelCodes[row.ChannelID],
			CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt,
		})
	}
	return bindings, nil
}

func (repository *supplyChainConfigRepository) CreateAgent(ctx context.Context, actorUserID uint, agent model.SupplyChainAgent, reason string) (*model.SupplyChainAgent, error) {
	if repository == nil || repository.db == nil || !supplyChainScopeTenantAllowed(ctx, agent.TenantID) || actorUserID == 0 || strings.TrimSpace(agent.Name) == "" {
		return nil, ErrSupplyChainConfigUnavailable
	}
	var created model.SupplyChainAgent
	err := repository.db.WithContext(ctx).Transaction(func(transaction *gorm.DB) error {
		if err := requireSupplyChainConfigTenantAdmin(transaction, ctx, agent.TenantID, actorUserID); err != nil {
			return err
		}
		agent.Name = strings.TrimSpace(agent.Name)
		agent.SystemPrompt = strings.TrimSpace(agent.SystemPrompt)
		agent.MatchingPrompt = strings.TrimSpace(agent.MatchingPrompt)
		agent.Description = strings.TrimSpace(agent.Description)
		agent.ExtractionModel = strings.TrimSpace(agent.ExtractionModel)
		agent.MatchingModel = strings.TrimSpace(agent.MatchingModel)
		agent.Status = model.SupplyChainStatusDisabled
		agent.Version = 1
		agent.CreatedBy = actorUserID
		var count int64
		if err := transaction.Model(&model.SupplyChainAgent{}).Where("tenant_id = ? AND name = ?", agent.TenantID, agent.Name).Count(&count).Error; err != nil {
			return err
		}
		if count != 0 {
			return ErrSupplyChainConfigVersionConflict
		}
		if err := transaction.Create(&agent).Error; err != nil {
			return err
		}
		if err := createSupplyChainAgentRevision(transaction, agent, agent.Version, actorUserID); err != nil {
			return err
		}
		detail, err := json.Marshal(map[string]any{"name": agent.Name, "status": agent.Status, "matching_model": agent.MatchingModel, "matching_prompt": agent.MatchingPrompt})
		if err != nil {
			return err
		}
		audit := model.SupplyChainConfigAudit{
			TenantID: agent.TenantID, EntityType: "agent", EntityID: supplyChainAgentID(agent.ID),
			ActorUserID: actorUserID, Action: "create_agent", Reason: supplyChainAgentOperationReason(reason, "create"),
			OldVersion: 0, NewVersion: 1, DetailJSON: string(detail),
		}
		if err := transaction.Create(&audit).Error; err != nil {
			return err
		}
		created = agent
		return nil
	})
	if err != nil {
		if errors.Is(err, ErrSupplyChainConfigAdminForbidden) {
			_ = recordSupplyChainRejectedAction(repository.db, ctx, agent.TenantID, "agent", supplyChainAgentID(agent.ID), actorUserID, "create_agent", "forbidden")
		}
		return nil, err
	}
	return &created, nil
}

func (repository *supplyChainConfigRepository) UpdateAgent(ctx context.Context, actorUserID uint, agent model.SupplyChainAgent, expectedVersion uint, reason string) (*model.SupplyChainAgent, error) {
	if repository == nil || repository.db == nil || !supplyChainScopeTenantAllowed(ctx, agent.TenantID) || actorUserID == 0 || agent.ID == 0 || expectedVersion == 0 {
		return nil, ErrSupplyChainConfigUnavailable
	}
	if agent.Status != model.SupplyChainStatusDisabled && agent.Status != model.SupplyChainStatusActive {
		return nil, ErrSupplyChainConfigInvalid
	}
	if strings.TrimSpace(agent.Name) == "" {
		return nil, ErrSupplyChainConfigInvalid
	}
	var updated model.SupplyChainAgent
	err := repository.db.WithContext(ctx).Transaction(func(transaction *gorm.DB) error {
		if err := requireSupplyChainConfigTenantAdmin(transaction, ctx, agent.TenantID, actorUserID); err != nil {
			return err
		}
		if err := transaction.Clauses(clause.Locking{Strength: "UPDATE"}).Where("tenant_id = ? AND id = ?", agent.TenantID, agent.ID).First(&updated).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrSupplyChainConfigNotFound
			}
			return err
		}
		if updated.Status == model.SupplyChainStatusRevoked {
			return ErrSupplyChainConfigNotFound
		}
		if updated.Version != expectedVersion {
			return ErrSupplyChainConfigVersionConflict
		}
		name := strings.TrimSpace(agent.Name)
		if name != updated.Name {
			var count int64
			if err := transaction.Model(&model.SupplyChainAgent{}).Where("tenant_id = ? AND name = ? AND id <> ?", agent.TenantID, name, agent.ID).Count(&count).Error; err != nil {
				return err
			}
			if count != 0 {
				return ErrSupplyChainConfigVersionConflict
			}
		}
		previousRevision, err := loadLatestSupplyChainAgentRevision(transaction, agent.TenantID, agent.ID)
		if err != nil {
			return err
		}
		previousDescription, previousExtractionModel, previousMatchingModel := "", "", ""
		previousMatchingPrompt := strings.TrimSpace(updated.MatchingPrompt)
		if previousRevision != nil {
			previousDescription = strings.TrimSpace(previousRevision.Description)
			previousExtractionModel = strings.TrimSpace(previousRevision.ExtractionModel)
			previousMatchingModel = strings.TrimSpace(previousRevision.MatchingModel)
			previousMatchingPrompt = strings.TrimSpace(previousRevision.MatchingPrompt)
		}
		previousStatus, previousName := updated.Status, updated.Name
		previousPrompt := updated.SystemPrompt
		nextPrompt := agent.SystemPrompt
		if agent.PreserveSystemPrompt {
			nextPrompt = previousPrompt
		}
		nextDescription := strings.TrimSpace(agent.Description)
		if agent.PreserveDescription {
			nextDescription = previousDescription
		}
		nextExtractionModel := strings.TrimSpace(agent.ExtractionModel)
		if agent.PreserveExtractionModel {
			nextExtractionModel = previousExtractionModel
		}
		nextMatchingModel := strings.TrimSpace(agent.MatchingModel)
		if agent.PreserveMatchingModel {
			nextMatchingModel = previousMatchingModel
		}
		nextMatchingPrompt := previousMatchingPrompt
		if !agent.PreserveMatchingPrompt {
			nextMatchingPrompt = strings.TrimSpace(agent.MatchingPrompt)
		}
		nextVersion := updated.Version + 1
		result := transaction.Model(&model.SupplyChainAgent{}).
			Where("tenant_id = ? AND id = ? AND version = ?", agent.TenantID, agent.ID, expectedVersion).
			Updates(map[string]any{"name": name, "status": agent.Status, "system_prompt": nextPrompt, "matching_prompt": nextMatchingPrompt, "version": nextVersion})
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return ErrSupplyChainConfigVersionConflict
		}
		updated.Name = name
		updated.Status = agent.Status
		updated.SystemPrompt = nextPrompt
		updated.MatchingPrompt = nextMatchingPrompt
		updated.Description = nextDescription
		updated.ExtractionModel = nextExtractionModel
		updated.MatchingModel = nextMatchingModel
		updated.Version = nextVersion
		if err := createSupplyChainAgentRevision(transaction, updated, nextVersion, actorUserID); err != nil {
			return err
		}
		detail, err := json.Marshal(map[string]any{
			"old_name": previousName, "new_name": name, "old_status": previousStatus, "new_status": agent.Status,
			"prompt_changed": previousPrompt != nextPrompt, "description_changed": previousDescription != nextDescription,
			"extraction_model_changed": previousExtractionModel != nextExtractionModel,
			"matching_model_changed":   previousMatchingModel != nextMatchingModel,
			"matching_prompt_changed":  previousMatchingPrompt != nextMatchingPrompt,
		})
		if err != nil {
			return err
		}
		audit := model.SupplyChainConfigAudit{
			TenantID: agent.TenantID, EntityType: "agent", EntityID: supplyChainAgentID(agent.ID),
			ActorUserID: actorUserID, Action: "update_agent", Reason: supplyChainAgentOperationReason(reason, "update"),
			OldVersion: expectedVersion, NewVersion: nextVersion, DetailJSON: string(detail),
		}
		if err := transaction.Create(&audit).Error; err != nil {
			return err
		}
		updated.Name = name
		updated.Status = agent.Status
		updated.Version = nextVersion
		return nil
	})
	if err != nil {
		if errors.Is(err, ErrSupplyChainConfigAdminForbidden) {
			_ = recordSupplyChainRejectedAction(repository.db, ctx, agent.TenantID, "agent", supplyChainAgentID(agent.ID), actorUserID, "update_agent", "forbidden")
		}
		return nil, err
	}
	return &updated, nil
}

func (repository *supplyChainConfigRepository) DeleteAgent(ctx context.Context, actorUserID uint, tenantID uint, agentID uint, expectedVersion uint, reason string) error {
	if repository == nil || repository.db == nil || !supplyChainScopeTenantAllowed(ctx, tenantID) || tenantID == 0 || agentID == 0 || actorUserID == 0 {
		return ErrSupplyChainConfigUnavailable
	}
	err := repository.db.WithContext(ctx).Transaction(func(transaction *gorm.DB) error {
		if err := requireSupplyChainConfigTenantAdmin(transaction, ctx, tenantID, actorUserID); err != nil {
			return err
		}
		var agent model.SupplyChainAgent
		if err := transaction.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("tenant_id = ? AND id = ?", tenantID, agentID).First(&agent).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrSupplyChainConfigNotFound
			}
			return err
		}
		if agent.Status == model.SupplyChainStatusRevoked {
			return ErrSupplyChainConfigNotFound
		}
		if expectedVersion == 0 || agent.Version != expectedVersion {
			return ErrSupplyChainConfigVersionConflict
		}
		var bindings []model.SupplyChainAccountBinding
		if err := transaction.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("tenant_id = ? AND agent_id = ?", tenantID, agentID).Find(&bindings).Error; err != nil {
			return err
		}
		for _, binding := range bindings {
			if binding.Enabled {
				return ErrSupplyChainConfigInvalid
			}
		}
		nextVersion := agent.Version + 1
		result := transaction.Model(&model.SupplyChainAgent{}).
			Where("tenant_id = ? AND id = ? AND version = ?", tenantID, agentID, agent.Version).
			Updates(map[string]any{
				"status":  model.SupplyChainStatusRevoked,
				"version": nextVersion,
			})
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return ErrSupplyChainConfigVersionConflict
		}
		previousStatus := agent.Status
		agent.Status = model.SupplyChainStatusRevoked
		agent.Version = nextVersion
		latestRevision, err := loadLatestSupplyChainAgentRevision(transaction, tenantID, uint64(agentID))
		if err != nil {
			return err
		}
		if latestRevision != nil {
			agent.Description = strings.TrimSpace(latestRevision.Description)
			agent.ExtractionModel = strings.TrimSpace(latestRevision.ExtractionModel)
			agent.MatchingModel = strings.TrimSpace(latestRevision.MatchingModel)
			agent.MatchingPrompt = strings.TrimSpace(latestRevision.MatchingPrompt)
		}
		if err := createSupplyChainAgentRevision(transaction, agent, agent.Version, actorUserID); err != nil {
			return err
		}
		return createSupplyChainConfigAudit(transaction, tenantID, "agent", supplyChainAgentID(uint64(agentID)), actorUserID, "delete_agent", supplyChainAgentOperationReason(reason, "delete"), expectedVersion, nextVersion, map[string]any{
			"name": agent.Name, "previous_status": previousStatus, "new_status": agent.Status,
		})
	})
	if err != nil {
		if errors.Is(err, ErrSupplyChainConfigAdminForbidden) {
			_ = recordSupplyChainRejectedAction(repository.db, ctx, tenantID, "agent", supplyChainAgentID(uint64(agentID)), actorUserID, "delete_agent", "forbidden")
		}
		return err
	}
	return nil
}

func (repository *supplyChainConfigRepository) UpsertBinding(ctx context.Context, actorUserID uint, binding model.SupplyChainAccountBinding, enabled bool, expectedVersion uint, reason string) (*model.SupplyChainAccountBinding, error) {
	if repository == nil || repository.db == nil || !supplyChainScopeTenantAllowed(ctx, binding.TenantID) || actorUserID == 0 || strings.TrimSpace(binding.ChannelAccountID) == "" || binding.AgentID == 0 || strings.TrimSpace(reason) == "" {
		return nil, ErrSupplyChainConfigUnavailable
	}
	var result model.SupplyChainAccountBinding
	err := repository.db.WithContext(ctx).Transaction(func(transaction *gorm.DB) error {
		if err := requireSupplyChainConfigTenantAdmin(transaction, ctx, binding.TenantID, actorUserID); err != nil {
			return err
		}
		accountID, ok := supplyChainConfigChannelAccountID(binding.ChannelAccountID)
		if !ok {
			return ErrSupplyChainConfigNotFound
		}
		var account model.ChannelAccount
		if err := transaction.Where("tenant_id = ? AND id = ?", binding.TenantID, accountID).First(&account).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrSupplyChainConfigNotFound
			}
			return err
		}
		if account.TenantID != binding.TenantID || account.Status != 1 {
			return ErrSupplyChainConfigInvalid
		}
		var agent model.SupplyChainAgent
		if err := transaction.Clauses(clause.Locking{Strength: "SHARE"}).
			Where("tenant_id = ? AND id = ?", binding.TenantID, binding.AgentID).First(&agent).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrSupplyChainConfigNotFound
			}
			return err
		}
		if enabled && agent.Status != model.SupplyChainStatusActive {
			return ErrSupplyChainConfigInvalid
		}
		agentGroupID := SupplyChainAgentAutoGroupID(binding.TenantID, binding.AgentID)
		var current model.SupplyChainAccountBinding
		err := transaction.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("tenant_id = ? AND channel_account_id = ?", binding.TenantID, binding.ChannelAccountID).
			First(&current).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			if expectedVersion != 0 || enabled {
				return ErrSupplyChainConfigVersionConflict
			}
			result = model.SupplyChainAccountBinding{
				TenantID: binding.TenantID, ChannelAccountID: binding.ChannelAccountID,
				AgentID: binding.AgentID, AccountGroupID: agentGroupID, AccountGroupVersion: 1,
				Enabled: false, Version: 1,
			}
			if err := transaction.Create(&result).Error; err != nil {
				return err
			}
			if err := createSupplyChainConfigAudit(transaction, binding.TenantID, "binding", binding.ChannelAccountID, actorUserID, "create_binding", reason, 0, 1, map[string]any{
				"agent_id": binding.AgentID, "enabled": false,
			}); err != nil {
				return err
			}
			if err := synchronizeSupplyChainAutoOwnerConfiguration(ctx, transaction, actorUserID, binding.TenantID); err != nil {
				return err
			}
			if err := reconcileSupplyChainAgentScopesAfterBindingChange(ctx, transaction, binding.TenantID, actorUserID, reason); err != nil {
				return err
			}
			if err := transaction.Where("tenant_id = ? AND id = ?", binding.TenantID, result.ID).First(&result).Error; err != nil {
				return err
			}
			return nil
		}
		if err != nil {
			return err
		}
		if expectedVersion == 0 || current.Version != expectedVersion {
			return ErrSupplyChainConfigVersionConflict
		}
		nextVersion := current.Version + 1
		update := transaction.Model(&model.SupplyChainAccountBinding{}).
			Where("tenant_id = ? AND id = ? AND version = ?", binding.TenantID, current.ID, expectedVersion).
			Updates(map[string]any{
				"agent_id": binding.AgentID, "enabled": enabled,
				"account_group_id": agentGroupID, "account_group_version": 1,
				"version": nextVersion,
			})
		if update.Error != nil {
			return update.Error
		}
		if update.RowsAffected != 1 {
			return ErrSupplyChainConfigVersionConflict
		}
		if err := createSupplyChainConfigAudit(transaction, binding.TenantID, "binding", binding.ChannelAccountID, actorUserID, "update_binding", reason, expectedVersion, nextVersion, map[string]any{
			"old_agent_id": current.AgentID, "new_agent_id": binding.AgentID,
			"old_enabled": current.Enabled, "new_enabled": enabled,
		}); err != nil {
			return err
		}
		current.AgentID = binding.AgentID
		current.Enabled = enabled
		current.AccountGroupID = agentGroupID
		current.AccountGroupVersion = 1
		current.Version = nextVersion
		if err := synchronizeSupplyChainAutoOwnerConfiguration(ctx, transaction, actorUserID, binding.TenantID); err != nil {
			return err
		}
		if err := reconcileSupplyChainAgentScopesAfterBindingChange(ctx, transaction, binding.TenantID, actorUserID, reason); err != nil {
			return err
		}
		if err := transaction.Where("tenant_id = ? AND id = ?", binding.TenantID, current.ID).First(&current).Error; err != nil {
			return err
		}
		result = current
		return nil
	})
	if err != nil {
		if errors.Is(err, ErrSupplyChainConfigAdminForbidden) {
			_ = recordSupplyChainRejectedAction(repository.db, ctx, binding.TenantID, "binding", binding.ChannelAccountID, actorUserID, "update_binding", "forbidden")
		}
		return nil, err
	}
	return &result, nil
}

func createSupplyChainAgentRevision(transaction *gorm.DB, agent model.SupplyChainAgent, version uint, actorUserID uint) error {
	revision := model.SupplyChainAgentRevision{
		TenantID: agent.TenantID, AgentID: agent.ID, Version: version,
		Name: agent.Name, Status: agent.Status, CreatedBy: actorUserID,
		Description:            strings.TrimSpace(agent.Description),
		ExtractionModel:        strings.TrimSpace(agent.ExtractionModel),
		MatchingModel:          strings.TrimSpace(agent.MatchingModel),
		BusinessPrompt:         agent.SystemPrompt,
		MatchingPrompt:         strings.TrimSpace(agent.MatchingPrompt),
		MatchingConditionsJSON: "{}", RecallRankingJSON: "{}", ReviewPolicyJSON: "{}",
	}
	return transaction.Create(&revision).Error
}

func loadLatestSupplyChainAgentRevision(transaction *gorm.DB, tenantID uint, agentID uint64) (*model.SupplyChainAgentRevision, error) {
	if transaction == nil || !transaction.Migrator().HasTable(&model.SupplyChainAgentRevision{}) {
		return nil, nil
	}
	var revision model.SupplyChainAgentRevision
	err := transaction.Where("tenant_id = ? AND agent_id = ?", tenantID, agentID).Order("version DESC").Take(&revision).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &revision, nil
}

func supplyChainAgentOperationReason(rawReason, operation string) string {
	if trimmed := strings.TrimSpace(rawReason); trimmed != "" {
		return trimmed
	}
	return "ui_operation:" + operation
}

func (repository *supplyChainConfigRepository) RecordRejectedAction(ctx context.Context, tenantID uint, entityType, entityID string, actorUserID uint, action, code string) error {
	if repository == nil || repository.db == nil {
		return ErrSupplyChainConfigUnavailable
	}
	return recordSupplyChainRejectedAction(repository.db, ctx, tenantID, entityType, entityID, actorUserID, action, code)
}

func recordSupplyChainRejectedAction(database *gorm.DB, ctx context.Context, tenantID uint, entityType, entityID string, actorUserID uint, action, code string) error {
	if database == nil || ctx == nil || tenantID == 0 || !supplyChainScopeTenantAllowed(ctx, tenantID) {
		return nil
	}
	switch entityType {
	case "agent", "binding", "scope", "group":
	default:
		entityType = "binding"
	}
	entityID = strings.TrimSpace(entityID)
	if len(entityID) > 128 {
		entityID = entityID[:128]
	}
	action = strings.TrimSpace(action)
	if len(action) > 24 {
		action = action[:24]
	}
	code = strings.TrimSpace(code)
	if len(code) > 64 {
		code = code[:64]
	}
	detail, err := json.Marshal(map[string]any{"outcome": "rejected", "code": code})
	if err != nil {
		return err
	}
	audit := model.SupplyChainConfigAudit{
		TenantID: tenantID, EntityType: entityType, EntityID: entityID,
		ActorUserID: actorUserID, Action: action, Reason: code,
		OldVersion: 0, NewVersion: 0, DetailJSON: string(detail),
	}
	if err := database.WithContext(ctx).Create(&audit).Error; err != nil {
		logger.Warnf("[SupplyChain] rejected action audit record failed: %v", err)
		return err
	}
	return nil
}

func createSupplyChainConfigAudit(transaction *gorm.DB, tenantID uint, entityType, entityID string, actorUserID uint, action, reason string, oldVersion, newVersion uint, detailValues map[string]any) error {
	detail, err := json.Marshal(detailValues)
	if err != nil {
		return err
	}
	return transaction.Create(&model.SupplyChainConfigAudit{
		TenantID: tenantID, EntityType: entityType, EntityID: entityID,
		ActorUserID: actorUserID, Action: action, Reason: strings.TrimSpace(reason),
		OldVersion: oldVersion, NewVersion: newVersion, DetailJSON: string(detail),
	}).Error
}

func verifySupplyChainConfigBindingGroup(transaction *gorm.DB, binding model.SupplyChainAccountBinding) error {
	if transaction == nil || binding.TenantID == 0 || binding.AccountGroupID == "" || binding.AccountGroupVersion == 0 {
		return ErrSupplyChainConfigInvalid
	}
	var group model.SupplyChainAccountNotificationGroup
	if err := transaction.Where("tenant_id = ? AND group_id = ?", binding.TenantID, binding.AccountGroupID).First(&group).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return ErrSupplyChainConfigInvalid
		}
		return err
	}
	if group.Version != binding.AccountGroupVersion {
		return ErrSupplyChainConfigInvalid
	}
	var assignment model.SupplyChainAccountGroupAssignment
	if err := transaction.Where("tenant_id = ? AND channel_account_id = ? AND group_id = ? AND group_version = ?", binding.TenantID, binding.ChannelAccountID, binding.AccountGroupID, binding.AccountGroupVersion).First(&assignment).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return ErrSupplyChainConfigInvalid
		}
		return err
	}
	return nil
}

func requireSupplyChainConfigTenantAdmin(transaction *gorm.DB, ctx context.Context, tenantID, userID uint) error {
	if transaction == nil || userID == 0 || !supplyChainScopeTenantAllowed(ctx, tenantID) {
		return ErrSupplyChainConfigUnavailable
	}
	var administrator model.SystemUser
	result := transaction.WithContext(ctx).Clauses(clause.Locking{Strength: "SHARE"}).
		Where("tenant_id = ? AND id = ? AND role = ? AND status = ? AND enabled = ?", tenantID, userID, model.SystemUserRoleAdmin, 1, true).
		First(&administrator)
	if errors.Is(result.Error, gorm.ErrRecordNotFound) {
		return ErrSupplyChainConfigAdminForbidden
	}
	return result.Error
}

func supplyChainConfigChannelAccountID(value string) (uint, bool) {
	if strings.TrimSpace(value) == "" || value != strings.TrimSpace(value) {
		return 0, false
	}
	var parsed uint64
	for _, character := range value {
		if character < '0' || character > '9' {
			return 0, false
		}
		parsed = parsed*10 + uint64(character-'0')
		if parsed == 0 || parsed > uint64(^uint32(0)) {
			return 0, false
		}
	}
	if parsed == 0 {
		return 0, false
	}
	return uint(parsed), true
}

func supplyChainAgentID(id uint64) string {
	return supplyChainUintString(id)
}

func supplyChainUintString(value uint64) string {
	if value == 0 {
		return "0"
	}
	var digits [20]byte
	position := len(digits)
	for value > 0 {
		position--
		digits[position] = byte('0' + value%10)
		value /= 10
	}
	return string(digits[position:])
}
