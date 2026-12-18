package repository

import (
	"context"
	"encoding/json"
	"errors"
	"sort"
	"strconv"

	"hivemtk-user/internal/model"
	_db "hivemtk-user/internal/pkg/db"
	"hivemtk-user/internal/pkg/supplychain"
	"hivemtk-user/internal/pkg/tenant"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var (
	ErrSupplyChainAccountGroupUnavailable    = supplychain.ErrAccountGroupUnavailable
	ErrSupplyChainAccountGroupNotFound       = supplychain.ErrAccountGroupNotFound
	ErrSupplyChainAccountGroupConflict       = supplychain.ErrAccountGroupConflict
	ErrSupplyChainAccountGroupAdminForbidden = supplychain.ErrAccountGroupAdminForbidden
)

type SupplyChainAccountGroupRepository interface {
	IsTenantAdmin(ctx context.Context, tenantID, userID uint) (bool, error)
	FindGroup(ctx context.Context, tenantID uint, groupID string) (*model.SupplyChainAccountNotificationGroup, error)
	ReplaceMembers(ctx context.Context, actorUserID uint, group model.SupplyChainAccountNotificationGroup, accountIDs []string, members []uint, reason string) (*model.SupplyChainAccountNotificationGroup, error)
}

type supplyChainAccountGroupRepository struct {
	db *gorm.DB
}

func NewSupplyChainAccountGroupRepository() SupplyChainAccountGroupRepository {
	return NewSupplyChainAccountGroupRepositoryWithDB(_db.GetDB())
}

func NewSupplyChainAccountGroupRepositoryWithDB(database *gorm.DB) SupplyChainAccountGroupRepository {
	return &supplyChainAccountGroupRepository{db: database}
}

func (repository *supplyChainAccountGroupRepository) IsTenantAdmin(ctx context.Context, tenantID, userID uint) (bool, error) {
	if repository == nil || repository.db == nil || !supplyChainAccountGroupTenantAllowed(ctx, tenantID) || userID == 0 {
		return false, ErrSupplyChainAccountGroupUnavailable
	}
	var count int64
	err := repository.db.WithContext(ctx).Model(&model.SystemUser{}).
		Where("tenant_id = ? AND id = ? AND role = ? AND status = ? AND enabled = ?", tenantID, userID, model.SystemUserRoleAdmin, 1, true).
		Count(&count).Error
	return count == 1, err
}

func (repository *supplyChainAccountGroupRepository) FindGroup(ctx context.Context, tenantID uint, groupID string) (*model.SupplyChainAccountNotificationGroup, error) {
	if repository == nil || repository.db == nil || !supplyChainAccountGroupTenantAllowed(ctx, tenantID) || groupID == "" {
		return nil, ErrSupplyChainAccountGroupUnavailable
	}
	var group model.SupplyChainAccountNotificationGroup
	err := repository.db.WithContext(ctx).Where("tenant_id = ? AND group_id = ?", tenantID, groupID).First(&group).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	return &group, err
}

func (repository *supplyChainAccountGroupRepository) ReplaceMembers(ctx context.Context, actorUserID uint, group model.SupplyChainAccountNotificationGroup, accountIDs []string, members []uint, reason string) (*model.SupplyChainAccountNotificationGroup, error) {
	if repository == nil || repository.db == nil || !supplyChainAccountGroupTenantAllowed(ctx, group.TenantID) || len(accountIDs) == 0 || len(members) == 0 || actorUserID == 0 || reason == "" {
		return nil, ErrSupplyChainAccountGroupUnavailable
	}
	var result model.SupplyChainAccountNotificationGroup
	var affectedAccountIDs []string
	var oldMembers []uint
	var oldAccountIDs []string
	err := repository.db.WithContext(ctx).Transaction(func(transaction *gorm.DB) error {
		if err := requireSupplyChainAccountGroupTenantAdmin(transaction, ctx, group.TenantID, actorUserID); err != nil {
			return err
		}
		var accounts []model.ChannelAccount
		if err := transaction.Clauses(clause.Locking{Strength: "UPDATE"}).Where("tenant_id = ? AND id IN ?", group.TenantID, accountIDs).Find(&accounts).Error; err != nil {
			return err
		}
		if len(accounts) != len(accountIDs) {
			return ErrSupplyChainAccountGroupNotFound
		}
		channelAccounts := make(map[string]model.ChannelAccount, len(accounts))
		channelIDs := make([]uint, 0, len(accounts))
		for _, account := range accounts {
			channelAccounts[accountIDString(account.ID)] = account
			channelIDs = append(channelIDs, account.ChannelID)
		}
		var channels []model.Channel
		if err := transaction.Where("id IN ?", channelIDs).Find(&channels).Error; err != nil {
			return err
		}
		channelCodes := make(map[uint]string, len(channels))
		for _, channel := range channels {
			channelCodes[channel.ID] = channel.Code
		}
		var employeeUsers []model.SystemUser
		if err := transaction.Where("tenant_id = ? AND id IN ? AND status = ? AND enabled = ?", group.TenantID, members, 1, true).Find(&employeeUsers).Error; err != nil {
			return err
		}
		if len(employeeUsers) != len(members) {
			return ErrSupplyChainAccountGroupNotFound
		}
		oldVersion := uint(0)
		if group.GroupID == "" {
			if group.Version != 1 {
				return ErrSupplyChainAccountGroupConflict
			}
			group.GroupID = uuid.NewString()
			group.Version = 1
			if err := transaction.Create(&group).Error; err != nil {
				return err
			}
			result = group
		} else {
			if err := transaction.Clauses(clause.Locking{Strength: "UPDATE"}).Where("tenant_id = ? AND group_id = ?", group.TenantID, group.GroupID).First(&result).Error; err != nil {
				if errors.Is(err, gorm.ErrRecordNotFound) {
					return ErrSupplyChainAccountGroupNotFound
				}
				return err
			}
			oldVersion = result.Version
			var oldAssignments []model.SupplyChainAccountGroupAssignment
			if err := transaction.Where("tenant_id = ? AND group_id = ?", group.TenantID, group.GroupID).Find(&oldAssignments).Error; err != nil {
				return err
			}
			for _, assignment := range oldAssignments {
				oldAccountIDs = append(oldAccountIDs, assignment.ChannelAccountID)
			}
			var previousSnapshots []model.SupplyChainAccountGroupSnapshot
			if err := transaction.Where("tenant_id = ? AND group_id = ? AND group_version = ?", group.TenantID, group.GroupID, oldVersion).Find(&previousSnapshots).Error; err != nil {
				return err
			}
			seenMembers := make(map[uint]struct{})
			for _, snapshot := range previousSnapshots {
				if _, exists := seenMembers[snapshot.EmployeeUserID]; !exists {
					seenMembers[snapshot.EmployeeUserID] = struct{}{}
					oldMembers = append(oldMembers, snapshot.EmployeeUserID)
				}
			}
			if result.Version+1 != group.Version {
				return ErrSupplyChainAccountGroupConflict
			}
			if err := transaction.Model(&model.SupplyChainAccountNotificationGroup{}).
				Where("tenant_id = ? AND group_id = ? AND version = ?", group.TenantID, group.GroupID, result.Version).
				Update("version", group.Version).Error; err != nil {
				return err
			}
			result.Version = group.Version
		}
		affectedAccountIDs = append(oldAccountIDs, accountIDs...)
		sort.Strings(affectedAccountIDs)
		affectedAccountIDs = uniqueSupplyChainGroupStrings(affectedAccountIDs)
		selectedAccounts := make(map[string]struct{}, len(accountIDs))
		for _, accountID := range accountIDs {
			selectedAccounts[accountID] = struct{}{}
		}
		for _, accountID := range oldAccountIDs {
			if _, remainsAssigned := selectedAccounts[accountID]; remainsAssigned {
				continue
			}
			if err := transaction.Where("tenant_id = ? AND channel_account_id = ? AND group_id = ?", group.TenantID, accountID, group.GroupID).
				Delete(&model.SupplyChainAccountGroupAssignment{}).Error; err != nil {
				return err
			}
			bindingUpdate := transaction.Model(&model.SupplyChainAccountBinding{}).
				Where("tenant_id = ? AND channel_account_id = ? AND account_group_id = ?", group.TenantID, accountID, group.GroupID).
				Updates(map[string]any{"account_group_id": "", "account_group_version": 0, "version": gorm.Expr("version + 1")})
			if bindingUpdate.Error != nil {
				return bindingUpdate.Error
			}
			if bindingUpdate.RowsAffected != 1 {
				return ErrSupplyChainAccountGroupNotFound
			}
		}
		for _, accountID := range accountIDs {
			account := channelAccounts[accountID]
			channelCode := channelCodes[account.ChannelID]
			if len(employeeUsers) != 0 && supplyChainChannelIdentitySource(channelCode) == "" {
				return ErrSupplyChainAccountGroupUnavailable
			}
			assignment := model.SupplyChainAccountGroupAssignment{TenantID: group.TenantID, ChannelAccountID: accountID, GroupID: group.GroupID, GroupVersion: result.Version}
			if err := transaction.Where("tenant_id = ? AND channel_account_id = ? AND group_id <> ?", group.TenantID, accountID, group.GroupID).
				First(&model.SupplyChainAccountGroupAssignment{}).Error; err == nil {
				return ErrSupplyChainAccountGroupConflict
			} else if !errors.Is(err, gorm.ErrRecordNotFound) {
				return err
			}
			if err := transaction.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "tenant_id"}, {Name: "channel_account_id"}}, DoUpdates: clause.AssignmentColumns([]string{"group_id", "group_version", "updated_at"})}).Create(&assignment).Error; err != nil {
				return err
			}
			for _, employee := range employeeUsers {
				identity, source := supplyChainEmployeeIdentity(employee, channelCode)
				if identity == "" {
					return ErrSupplyChainAccountGroupNotFound
				}
				snapshot := model.SupplyChainAccountGroupSnapshot{TenantID: group.TenantID, ChannelAccountID: accountID, GroupID: group.GroupID, GroupVersion: result.Version, EmployeeUserID: employee.ID, ChannelIdentity: identity, IdentitySource: source}
				if err := transaction.Create(&snapshot).Error; err != nil {
					return err
				}
			}
			bindingUpdate := transaction.Model(&model.SupplyChainAccountBinding{}).
				Where("tenant_id = ? AND channel_account_id = ?", group.TenantID, accountID).
				Updates(map[string]any{"account_group_id": group.GroupID, "account_group_version": result.Version, "version": gorm.Expr("version + 1")})
			if bindingUpdate.Error != nil {
				return bindingUpdate.Error
			}
			if bindingUpdate.RowsAffected != 1 {
				return ErrSupplyChainAccountGroupNotFound
			}
		}
		memberIDsJSON, err := json.Marshal(members)
		if err != nil {
			return err
		}
		oldMemberIDsJSON, err := json.Marshal(oldMembers)
		if err != nil {
			return err
		}
		affectedAccountIDsJSON, err := json.Marshal(affectedAccountIDs)
		if err != nil {
			return err
		}
		audit := model.SupplyChainAccountGroupAudit{TenantID: group.TenantID, GroupID: group.GroupID, ActorUserID: actorUserID, Action: "members_replace", Reason: reason, AccountIDsJSON: string(affectedAccountIDsJSON), OldMemberIDsJSON: string(oldMemberIDsJSON), NewMemberIDsJSON: string(memberIDsJSON), OldGroupVersion: oldVersion, NewGroupVersion: result.Version}
		if err := transaction.Create(&audit).Error; err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &result, nil
}

func accountIDString(accountID uint) string {
	return strconv.FormatUint(uint64(accountID), 10)
}

func uniqueSupplyChainGroupStrings(values []string) []string {
	if len(values) == 0 {
		return values
	}
	unique := values[:1]
	for _, value := range values[1:] {
		if value != unique[len(unique)-1] {
			unique = append(unique, value)
		}
	}
	return unique
}

func requireSupplyChainAccountGroupTenantAdmin(transaction *gorm.DB, ctx context.Context, tenantID, userID uint) error {
	if transaction == nil || userID == 0 || !supplyChainAccountGroupTenantAllowed(ctx, tenantID) {
		return ErrSupplyChainAccountGroupUnavailable
	}
	var administrator model.SystemUser
	result := transaction.WithContext(ctx).Clauses(clause.Locking{Strength: "SHARE"}).
		Where("tenant_id = ? AND id = ? AND role = ? AND status = ? AND enabled = ?", tenantID, userID, model.SystemUserRoleAdmin, 1, true).
		First(&administrator)
	if errors.Is(result.Error, gorm.ErrRecordNotFound) {
		return ErrSupplyChainAccountGroupAdminForbidden
	}
	return result.Error
}

func supplyChainAccountGroupTenantAllowed(ctx context.Context, tenantID uint) bool {
	if ctx == nil || tenant.IsSystemScope(ctx) || tenantID == 0 {
		return false
	}
	contextTenantID, ok := tenant.FromContext(ctx)
	return ok && contextTenantID == tenantID
}

func supplyChainChannelIdentitySource(channelCode string) string {
	switch channelCode {
	case "wecom":
		return "wecom"
	case "feishu":
		return "feishu"
	case "telegram":
		return "telegram"
	default:
		return ""
	}
}

func supplyChainEmployeeIdentity(user model.SystemUser, channelCode string) (string, string) {
	source := supplyChainChannelIdentitySource(channelCode)
	switch source {
	case "wecom":
		return user.WeComUserID, source
	case "feishu":
		return user.FeishuOpenID, source
	case "telegram":
		return user.TelegramChatID, source
	default:
		return "", ""
	}
}
