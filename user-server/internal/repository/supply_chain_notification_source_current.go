package repository

import (
	"context"
	"errors"
	"strconv"
	"strings"

	"hivemtk-user/internal/model"

	"gorm.io/gorm"
)

func SupplyChainNotificationEvidenceCurrent(
	ctx context.Context,
	database *gorm.DB,
	tenantID uint,
	item model.SupplyChainItem,
	revision uint,
	evidence model.SupplyChainItemEvidence,
) (bool, error) {
	if database == nil || tenantID == 0 || strings.TrimSpace(item.ID) == "" || item.TenantID != tenantID ||
		strings.TrimSpace(item.SourceAccountID) == "" || revision == 0 || revision > item.CurrentRevision ||
		strings.TrimSpace(evidence.ID) == "" || evidence.TenantID != tenantID ||
		evidence.ItemID != item.ID || evidence.ItemRevision != revision {
		return false, nil
	}
	sourceType := strings.TrimSpace(evidence.SourceType)
	switch sourceType {
	case "manual":
		channelAccountID := strings.TrimSpace(evidence.ChannelAccountID)
		if evidence.SystemMessageID != 0 || strings.TrimSpace(evidence.ExternalEventID) != "" ||
			strings.TrimSpace(evidence.ConversationID) != "" ||
			strings.TrimSpace(evidence.AuthorID) == "" ||
			strings.TrimSpace(evidence.SupportedField) == "" ||
			strings.TrimSpace(evidence.QuoteReference) == "" ||
			(channelAccountID != "" && channelAccountID != strings.TrimSpace(item.SourceAccountID)) {
			return false, nil
		}
		return true, nil
	case "system_message", "external_event":
		accountID := strings.TrimSpace(evidence.ChannelAccountID)
		sessionID := strings.TrimSpace(evidence.ConversationID)
		authorID := strings.TrimSpace(evidence.AuthorID)
		messageID := ""
		if sourceType == "system_message" {
			if evidence.SystemMessageID > 0 {
				messageID = strconv.FormatUint(evidence.SystemMessageID, 10)
			}
		} else {
			messageID = strings.TrimSpace(evidence.ExternalEventID)
		}
		if accountID == "" || accountID != strings.TrimSpace(item.SourceAccountID) ||
			sessionID == "" || authorID == "" || messageID == "" {
			return false, nil
		}
		store := NewSupplyChainQuerySourceStoreWithDB(database)
		message, err := store.LoadSupplyChainQuerySourceMessage(ctx, tenantID, accountID, sessionID, messageID)
		if err != nil {
			return false, err
		}
		if message == nil || message.TenantID != tenantID || message.ID == 0 || message.RecalledAt != nil ||
			message.Direction != "inbound" || message.AccountID != accountID ||
			message.ConversationID != sessionID || message.SenderID != authorID ||
			strings.TrimSpace(message.GroupCode) == "" || strings.TrimSpace(message.MsgID) == "" {
			return false, nil
		}
		return true, nil
	default:
		return false, nil
	}
}

func CurrentSupplyChainNotificationAccountBinding(
	ctx context.Context,
	database *gorm.DB,
	tenantID uint,
	accountID string,
) (model.SupplyChainAccountBinding, bool, error) {
	accountID = strings.TrimSpace(accountID)
	if database == nil || tenantID == 0 || accountID == "" {
		return model.SupplyChainAccountBinding{}, false, nil
	}
	parsedAccountID, err := strconv.ParseUint(accountID, 10, 32)
	if err != nil || parsedAccountID == 0 {
		return model.SupplyChainAccountBinding{}, false, nil
	}
	var account model.ChannelAccount
	err = database.WithContext(ctx).Where("tenant_id = ? AND id = ?", tenantID, uint(parsedAccountID)).First(&account).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return model.SupplyChainAccountBinding{}, false, nil
	}
	if err != nil {
		return model.SupplyChainAccountBinding{}, false, err
	}
	if account.TenantID != tenantID || account.ID != uint(parsedAccountID) || account.Status != 1 {
		return model.SupplyChainAccountBinding{}, false, nil
	}
	var binding model.SupplyChainAccountBinding
	err = database.WithContext(ctx).
		Where("tenant_id = ? AND channel_account_id = ?", tenantID, accountID).First(&binding).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return model.SupplyChainAccountBinding{}, false, nil
	}
	if err != nil {
		return model.SupplyChainAccountBinding{}, false, err
	}
	if binding.TenantID != tenantID || binding.ChannelAccountID != accountID || !binding.Enabled ||
		binding.Version == 0 || strings.TrimSpace(binding.AccountGroupID) == "" || binding.AccountGroupVersion == 0 || binding.AgentID == 0 {
		return model.SupplyChainAccountBinding{}, false, nil
	}
	var agent model.SupplyChainAgent
	err = database.WithContext(ctx).
		Where("tenant_id = ? AND id = ? AND status = ?", tenantID, binding.AgentID, model.SupplyChainStatusActive).
		First(&agent).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return model.SupplyChainAccountBinding{}, false, nil
	}
	if err != nil {
		return model.SupplyChainAccountBinding{}, false, err
	}
	if agent.TenantID != tenantID || agent.ID != binding.AgentID || agent.Version == 0 || agent.Status != model.SupplyChainStatusActive {
		return model.SupplyChainAccountBinding{}, false, nil
	}
	var group model.SupplyChainAccountNotificationGroup
	err = database.WithContext(ctx).
		Where("tenant_id = ? AND group_id = ?", tenantID, binding.AccountGroupID).First(&group).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return model.SupplyChainAccountBinding{}, false, nil
	}
	if err != nil {
		return model.SupplyChainAccountBinding{}, false, err
	}
	if group.TenantID != tenantID || group.GroupID != binding.AccountGroupID ||
		group.Version == 0 || group.Version != binding.AccountGroupVersion {
		return model.SupplyChainAccountBinding{}, false, nil
	}
	var assignment model.SupplyChainAccountGroupAssignment
	err = database.WithContext(ctx).
		Where("tenant_id = ? AND channel_account_id = ?", tenantID, accountID).First(&assignment).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return model.SupplyChainAccountBinding{}, false, nil
	}
	if err != nil {
		return model.SupplyChainAccountBinding{}, false, err
	}
	if assignment.TenantID != tenantID || assignment.ChannelAccountID != accountID ||
		assignment.GroupID != group.GroupID || assignment.GroupVersion != group.Version {
		return model.SupplyChainAccountBinding{}, false, nil
	}
	return binding, true, nil
}

type SupplyChainNotificationLiveVerifier struct {
	database *gorm.DB
}

func NewSupplyChainNotificationLiveVerifierWithDB(database *gorm.DB) *SupplyChainNotificationLiveVerifier {
	return &SupplyChainNotificationLiveVerifier{database: database}
}

func (verifier *SupplyChainNotificationLiveVerifier) VerifySupplyChainNotificationSourceCurrent(
	ctx context.Context,
	tenantID uint,
	item model.SupplyChainItem,
	revision uint,
	evidence model.SupplyChainItemEvidence,
) (bool, error) {
	if verifier == nil || verifier.database == nil {
		return false, nil
	}
	return SupplyChainNotificationEvidenceCurrent(ctx, verifier.database, tenantID, item, revision, evidence)
}

func (verifier *SupplyChainNotificationLiveVerifier) VerifySupplyChainAccountOwnedByEmployee(
	ctx context.Context,
	tenantID uint,
	accountID string,
	employeeUserID uint,
) (bool, error) {
	if verifier == nil || verifier.database == nil {
		return false, nil
	}
	return SupplyChainAccountOwnedByEmployee(ctx, verifier.database, tenantID, accountID, employeeUserID)
}
