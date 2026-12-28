package repository

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"hivemtk-user/internal/model"
)

const supplyChainAutoGroupIDPrefix = "auto-tenant-"

func SupplyChainAutoGroupID(tenantID uint) string {
	return fmt.Sprintf("%s%d", supplyChainAutoGroupIDPrefix, tenantID)
}

func SupplyChainAgentAutoGroupID(tenantID uint, agentID uint64) string {
	return fmt.Sprintf("%s%d-agent-%d", supplyChainAutoGroupIDPrefix, tenantID, agentID)
}

func SupplyChainAgentIDFromAutoGroupID(tenantID uint, groupID string) (uint64, bool) {
	if tenantID == 0 {
		return 0, false
	}
	prefix := SupplyChainAutoGroupID(tenantID) + "-agent-"
	trimmed := strings.TrimSpace(groupID)
	if !strings.HasPrefix(trimmed, prefix) {
		return 0, false
	}
	parsed, err := strconv.ParseUint(strings.TrimPrefix(trimmed, prefix), 10, 64)
	if err != nil || parsed == 0 {
		return 0, false
	}
	return parsed, true
}

func IsSupplyChainAutoGroupIDForTenant(tenantID uint, groupID string) bool {
	if tenantID <= 0 {
		return false
	}
	trimmed := strings.TrimSpace(groupID)
	if trimmed == SupplyChainAutoGroupID(tenantID) {
		return true
	}
	_, ok := SupplyChainAgentIDFromAutoGroupID(tenantID, trimmed)
	return ok
}

func SupplyChainMatchScopeMatchesBinding(scope model.SupplyChainMatchScopeAuthorization, binding model.SupplyChainAccountBinding) bool {
	if scope.AgentID == 0 {
		return true
	}
	return scope.AgentID == binding.AgentID &&
		scope.GrantedToGroupID == binding.AccountGroupID &&
		scope.GroupVersion == binding.AccountGroupVersion &&
		scope.GrantedToGroupID == SupplyChainAgentAutoGroupID(scope.TenantID, scope.AgentID)
}

func supplyChainOwnerChannelIdentity(user *model.SystemUser, channel string) string {
	if user == nil {
		return ""
	}
	switch strings.ToLower(strings.TrimSpace(channel)) {
	case model.LeadNotifyChannelInApp:
		return strconv.FormatUint(uint64(user.ID), 10)
	case model.LeadNotifyChannelWeCom:
		identity := strings.TrimSpace(model.SystemUserNotifyIdentity(user, model.LeadNotifyChannelWeCom))
		if !strings.EqualFold(identity, "@all") && !strings.ContainsAny(identity, "|:") {
			return identity
		}
	case model.LeadNotifyChannelFeishu:
		identity := strings.TrimSpace(model.SystemUserNotifyIdentity(user, model.LeadNotifyChannelFeishu))
		if !strings.Contains(identity, ":") && !strings.HasPrefix(identity, "oc_") {
			return identity
		}
	case model.LeadNotifyChannelTelegram:
		identity := strings.TrimSpace(model.SystemUserNotifyIdentity(user, model.LeadNotifyChannelTelegram))
		if chatID, err := strconv.ParseInt(identity, 10, 64); err == nil && chatID != 0 {
			return identity
		}
	}
	return ""
}

func supplyChainOwnerChannels(ctx context.Context, database *gorm.DB, tenantID uint, user *model.SystemUser) ([]string, error) {
	var pref model.EmployeeNotifyPreference
	err := database.WithContext(ctx).
		Where("tenant_id = ? AND user_id = ?", tenantID, user.ID).
		First(&pref).Error
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, err
	}
	selected := make([]string, 0, 4)
	seen := make(map[string]bool)
	add := func(channel string) {
		channel = strings.ToLower(strings.TrimSpace(channel))
		switch channel {
		case model.LeadNotifyChannelInApp, model.LeadNotifyChannelWeCom, model.LeadNotifyChannelFeishu, model.LeadNotifyChannelTelegram:
		default:
			return
		}
		if seen[channel] || supplyChainOwnerChannelIdentity(user, channel) == "" {
			return
		}
		seen[channel] = true
		selected = append(selected, channel)
	}
	if err == nil && len(pref.Channels) > 0 {
		for _, channel := range pref.Channels {
			add(channel)
		}
	} else {
		for _, channel := range []string{
			model.LeadNotifyChannelInApp, model.LeadNotifyChannelWeCom,
			model.LeadNotifyChannelFeishu, model.LeadNotifyChannelTelegram,
		} {
			add(channel)
		}
	}
	return selected, nil
}

func loadSupplyChainOwnerSnapshots(
	ctx context.Context,
	database *gorm.DB,
	tenantID uint,
	accountID string,
	groupID string,
	groupVersion uint,
) ([]model.SupplyChainAccountGroupSnapshot, error) {
	if database == nil || tenantID == 0 || strings.TrimSpace(accountID) == "" || !IsSupplyChainAutoGroupIDForTenant(tenantID, groupID) || groupVersion == 0 {
		return nil, ErrSupplyChainWorkerRuntimeUnavailable
	}
	parsedAccountID, err := strconv.ParseUint(strings.TrimSpace(accountID), 10, 32)
	if err != nil || parsedAccountID == 0 {
		return nil, ErrSupplyChainWorkerRuntimeUnavailable
	}
	var account model.ChannelAccount
	if err := database.WithContext(ctx).
		Where("tenant_id = ? AND id = ? AND status = 1", tenantID, uint(parsedAccountID)).
		First(&account).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, ErrSupplyChainWorkerRuntimeUnavailable
	}
	ownerIDs := make([]uint, 0, len(account.OwnerUserIDs))
	seenOwnerIDs := make(map[uint]bool)
	for _, raw := range account.OwnerUserIDs {
		id, parseErr := strconv.ParseUint(strings.TrimSpace(raw), 10, 32)
		if parseErr != nil || id == 0 || seenOwnerIDs[uint(id)] {
			continue
		}
		seenOwnerIDs[uint(id)] = true
		ownerIDs = append(ownerIDs, uint(id))
	}
	sort.Slice(ownerIDs, func(i, j int) bool { return ownerIDs[i] < ownerIDs[j] })
	snapshots := make([]model.SupplyChainAccountGroupSnapshot, 0)
	for _, ownerID := range ownerIDs {
		var user model.SystemUser
		err := database.WithContext(ctx).
			Where("tenant_id = ? AND id = ? AND status = 1 AND enabled = ?", tenantID, ownerID, true).
			First(&user).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			continue
		}
		if err != nil {
			return nil, ErrSupplyChainWorkerRuntimeUnavailable
		}
		channels, channelErr := supplyChainOwnerChannels(ctx, database, tenantID, &user)
		if channelErr != nil {
			return nil, ErrSupplyChainWorkerRuntimeUnavailable
		}
		for _, channel := range channels {
			identity := supplyChainOwnerChannelIdentity(&user, channel)
			if identity == "" {
				continue
			}
			snapshots = append(snapshots, model.SupplyChainAccountGroupSnapshot{
				TenantID: tenantID, ChannelAccountID: strings.TrimSpace(accountID),
				GroupID: groupID, GroupVersion: groupVersion,
				EmployeeUserID: user.ID, ChannelIdentity: identity, IdentitySource: channel,
			})
		}
	}
	return snapshots, nil
}

func supplyChainOwnerSnapshotContains(
	ctx context.Context,
	database *gorm.DB,
	tenantID uint,
	accountID string,
	groupID string,
	groupVersion uint,
	employeeUserID uint,
	channel string,
	identity string,
) (bool, error) {
	snapshots, err := loadSupplyChainOwnerSnapshots(ctx, database, tenantID, accountID, groupID, groupVersion)
	if err != nil {
		return false, err
	}
	for _, snapshot := range snapshots {
		if snapshot.EmployeeUserID == employeeUserID &&
			strings.EqualFold(strings.TrimSpace(snapshot.IdentitySource), strings.TrimSpace(channel)) &&
			strings.TrimSpace(snapshot.ChannelIdentity) == strings.TrimSpace(identity) {
			return true, nil
		}
	}
	return false, nil
}

func SupplyChainAccountOwnedByEmployee(ctx context.Context, database *gorm.DB, tenantID uint, accountID string, employeeUserID uint) (bool, error) {
	parsedAccountID, err := strconv.ParseUint(strings.TrimSpace(accountID), 10, 32)
	if err != nil || parsedAccountID == 0 || employeeUserID == 0 {
		return false, nil
	}
	var account model.ChannelAccount
	if err := database.WithContext(ctx).
		Where("tenant_id = ? AND id = ? AND status = 1", tenantID, uint(parsedAccountID)).
		First(&account).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return false, nil
		}
		return false, err
	}
	for _, raw := range account.OwnerUserIDs {
		id, parseErr := strconv.ParseUint(strings.TrimSpace(raw), 10, 32)
		if parseErr == nil && uint(id) == employeeUserID {
			return true, nil
		}
	}
	return false, nil
}

func SupplyChainOwnerSnapshotContains(
	ctx context.Context,
	database *gorm.DB,
	tenantID uint,
	accountID string,
	groupID string,
	groupVersion uint,
	employeeUserID uint,
	channel string,
	identity string,
) (bool, error) {
	return supplyChainOwnerSnapshotContains(ctx, database, tenantID, accountID, groupID, groupVersion, employeeUserID, channel, identity)
}

func ensureSupplyChainAgentNotificationGroup(
	ctx context.Context,
	transaction *gorm.DB,
	tenantID uint,
	agentID uint64,
	actorUserID uint,
) (*model.SupplyChainAccountNotificationGroup, error) {
	if transaction == nil || tenantID == 0 || agentID == 0 {
		return nil, ErrSupplyChainConfigUnavailable
	}
	groupID := SupplyChainAgentAutoGroupID(tenantID, agentID)
	var group model.SupplyChainAccountNotificationGroup
	err := transaction.WithContext(ctx).Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("tenant_id = ? AND group_id = ?", tenantID, groupID).First(&group).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		group = model.SupplyChainAccountNotificationGroup{
			TenantID: tenantID, GroupID: groupID, Version: 1, CreatedBy: actorUserID,
		}
		if err := transaction.WithContext(ctx).Create(&group).Error; err != nil {
			return nil, err
		}
		return &group, nil
	}
	if err != nil {
		return nil, err
	}
	if group.Version != 1 {
		if err := transaction.WithContext(ctx).Model(&model.SupplyChainAccountNotificationGroup{}).
			Where("tenant_id = ? AND group_id = ?", tenantID, groupID).
			Updates(map[string]any{"version": 1}).Error; err != nil {
			return nil, err
		}
		group.Version = 1
	}
	return &group, nil
}

func synchronizeSupplyChainAutoOwnerConfiguration(
	ctx context.Context,
	transaction *gorm.DB,
	actorUserID uint,
	tenantID uint,
) error {
	if transaction == nil || tenantID == 0 || actorUserID == 0 {
		return ErrSupplyChainConfigUnavailable
	}
	var bindings []model.SupplyChainAccountBinding
	if err := transaction.WithContext(ctx).Where("tenant_id = ?", tenantID).Order("id ASC").Find(&bindings).Error; err != nil {
		return err
	}
	for index := range bindings {
		binding := &bindings[index]
		accountID, ok := supplyChainConfigChannelAccountID(strings.TrimSpace(binding.ChannelAccountID))
		if !ok || binding.AgentID == 0 {
			continue
		}
		groupID := SupplyChainAgentAutoGroupID(tenantID, binding.AgentID)
		if _, err := ensureSupplyChainAgentNotificationGroup(ctx, transaction, tenantID, binding.AgentID, actorUserID); err != nil {
			return err
		}
		if binding.AccountGroupID != groupID || binding.AccountGroupVersion != 1 {
			if err := transaction.WithContext(ctx).Model(&model.SupplyChainAccountBinding{}).
				Where("tenant_id = ? AND id = ?", tenantID, binding.ID).
				Updates(map[string]any{
					"account_group_id": groupID, "account_group_version": 1, "version": gorm.Expr("version + 1"),
				}).Error; err != nil {
				return err
			}
			binding.AccountGroupID = groupID
			binding.AccountGroupVersion = 1
			binding.Version++
		}
		if binding.Enabled {
			var assignment model.SupplyChainAccountGroupAssignment
			err := transaction.WithContext(ctx).Clauses(clause.Locking{Strength: "UPDATE"}).
				Where("tenant_id = ? AND channel_account_id = ?", tenantID, strconv.FormatUint(uint64(accountID), 10)).First(&assignment).Error
			if errors.Is(err, gorm.ErrRecordNotFound) {
				assignment = model.SupplyChainAccountGroupAssignment{
					TenantID: tenantID, ChannelAccountID: strconv.FormatUint(uint64(accountID), 10), GroupID: groupID, GroupVersion: 1,
				}
				if err := transaction.WithContext(ctx).Create(&assignment).Error; err != nil {
					return err
				}
			} else if err != nil {
				return err
			} else if assignment.GroupID != groupID || assignment.GroupVersion != 1 {
				if err := transaction.WithContext(ctx).Model(&model.SupplyChainAccountGroupAssignment{}).
					Where("tenant_id = ? AND id = ?", tenantID, assignment.ID).
					Updates(map[string]any{"group_id": groupID, "group_version": 1}).Error; err != nil {
					return err
				}
			}
		} else if err := transaction.WithContext(ctx).
			Where("tenant_id = ? AND channel_account_id = ?", tenantID, strconv.FormatUint(uint64(accountID), 10)).
			Delete(&model.SupplyChainAccountGroupAssignment{}).Error; err != nil {
			return err
		}
	}
	return nil
}

func (repository *supplyChainConfigRepository) SaveAccountBinding(
	ctx context.Context,
	actorUserID uint,
	tenantID uint,
	channelAccountID string,
	agentID uint64,
	enabled bool,
	reason string,
	expectedVersion ...uint,
) (*model.SupplyChainAccountBinding, error) {
	if repository == nil || repository.db == nil || !supplyChainScopeTenantAllowed(ctx, tenantID) ||
		actorUserID == 0 || strings.TrimSpace(channelAccountID) == "" || agentID == 0 || strings.TrimSpace(reason) == "" {
		return nil, ErrSupplyChainConfigUnavailable
	}
	accountNumericID, ok := supplyChainConfigChannelAccountID(strings.TrimSpace(channelAccountID))
	if !ok {
		return nil, ErrSupplyChainConfigInvalid
	}
	var result model.SupplyChainAccountBinding
	err := repository.db.WithContext(ctx).Transaction(func(transaction *gorm.DB) error {
		if err := requireSupplyChainConfigTenantAdmin(transaction, ctx, tenantID, actorUserID); err != nil {
			return err
		}
		var account model.ChannelAccount
		if err := transaction.Clauses(clause.Locking{Strength: "UPDATE"}).Where("tenant_id = ? AND id = ?", tenantID, accountNumericID).First(&account).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrSupplyChainConfigNotFound
			}
			return err
		}
		if account.TenantID != tenantID || account.Status != 1 {
			return ErrSupplyChainConfigInvalid
		}
		var agent model.SupplyChainAgent
		if err := transaction.Clauses(clause.Locking{Strength: "SHARE"}).
			Where("tenant_id = ? AND id = ?", tenantID, agentID).First(&agent).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrSupplyChainConfigNotFound
			}
			return err
		}
		if enabled && agent.Status != model.SupplyChainStatusActive {
			return ErrSupplyChainConfigInvalid
		}
		agentGroupID := SupplyChainAgentAutoGroupID(tenantID, agentID)
		var current model.SupplyChainAccountBinding
		err := transaction.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("tenant_id = ? AND channel_account_id = ?", tenantID, strings.TrimSpace(channelAccountID)).
			First(&current).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			if len(expectedVersion) > 0 && expectedVersion[0] != 0 {
				return ErrSupplyChainConfigVersionConflict
			}
			result = model.SupplyChainAccountBinding{
				TenantID: tenantID, ChannelAccountID: strings.TrimSpace(channelAccountID),
				AgentID: agentID, Enabled: enabled, Version: 1,
				AccountGroupID: agentGroupID, AccountGroupVersion: 1,
			}
			if err := transaction.Create(&result).Error; err != nil {
				return err
			}
			if err := createSupplyChainConfigAudit(transaction, tenantID, "binding", result.ChannelAccountID, actorUserID, "create_binding", reason, 0, 1, map[string]any{
				"agent_id": agentID, "enabled": enabled,
			}); err != nil {
				return err
			}
		} else if err != nil {
			return err
		} else {
			if current.AgentID == agentID && current.Enabled == enabled &&
				current.AccountGroupID == agentGroupID && current.AccountGroupVersion == 1 {
				result = current
			} else {
				if len(expectedVersion) > 0 && expectedVersion[0] != current.Version {
					return ErrSupplyChainConfigVersionConflict
				}
				nextVersion := current.Version + 1
				if nextVersion == 0 {
					nextVersion = 1
				}
				if err := transaction.Model(&model.SupplyChainAccountBinding{}).
					Where("tenant_id = ? AND id = ?", tenantID, current.ID).
					Updates(map[string]any{
						"agent_id": agentID, "enabled": enabled,
						"account_group_id": agentGroupID, "account_group_version": 1,
						"version": nextVersion,
					}).Error; err != nil {
					return err
				}
				oldVersion := current.Version
				current.AgentID = agentID
				current.Enabled = enabled
				current.AccountGroupID = agentGroupID
				current.AccountGroupVersion = 1
				current.Version = nextVersion
				result = current
				if err := createSupplyChainConfigAudit(transaction, tenantID, "binding", result.ChannelAccountID, actorUserID, "update_binding", reason, oldVersion, nextVersion, map[string]any{
					"agent_id": agentID, "enabled": enabled,
				}); err != nil {
					return err
				}
			}
		}
		if err := synchronizeSupplyChainAutoOwnerConfiguration(ctx, transaction, actorUserID, tenantID); err != nil {
			return err
		}
		if err := reconcileSupplyChainAgentScopesAfterBindingChange(ctx, transaction, tenantID, actorUserID, reason); err != nil {
			return err
		}
		if err := transaction.Where("tenant_id = ? AND id = ?", tenantID, result.ID).First(&result).Error; err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &result, nil
}
