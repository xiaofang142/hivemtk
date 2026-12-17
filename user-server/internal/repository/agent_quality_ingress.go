package repository

import (
	"context"
	"strconv"
	"strings"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type AgentQualityReceiptBuilder func(*model.MessageHub, *model.ChannelAccount, []model.AgentQualityPolicy, bool) []model.AgentQualityReceipt

func NewMessageHubRepositoryWithInboundReceipts(r *MessageHubRepository, build AgentQualityReceiptBuilder, history bool) *MessageHubRepository {
	if r == nil || build == nil {
		return r
	}
	local := *r
	local.afterInboundCreate = func(ctx context.Context, tx *gorm.DB, hub *model.MessageHub) error {
		tenantID, ok := tenant.FromContext(ctx)
		if !ok || tenantID == 0 || tenant.IsSystemScope(ctx) || tenantID != hub.TenantID {
			return ErrAgentQualityReceiptInvalid
		}
		account, err := inboundQualityAccount(tx, hub)
		if err != nil {
			return err
		}
		var policies []model.AgentQualityPolicy
		if account != nil {
			if err := tx.Where("tenant_id = ? AND account_id = ? AND is_current", tenantID, account.ID).Find(&policies).Error; err != nil {
				return err
			}
		}
		receipts := build(hub, account, policies, history)
		return NewAgentQualityReceiptRepository(tx).RecordTx(ctx, tx, hub, receipts)
	}
	return &local
}

func inboundQualityAccount(tx *gorm.DB, hub *model.MessageHub) (*model.ChannelAccount, error) {
	if tx == nil || hub == nil {
		return nil, nil
	}
	namespace, _ := hub.Extra["account_namespace"].(string)
	ref := strings.TrimSpace(hub.AccountID)
	if ref == "" || hub.Platform == "" {
		return nil, nil
	}
	numericID, parseErr := strconv.ParseUint(ref, 10, 63)
	channelContext := tenant.WithSystemScope(tx.Statement.Context)
	channels := tx.WithContext(channelContext).Model(&model.Channel{}).Select("id").Where(
		"(tenant_id = ? OR tenant_id = 0) AND enabled AND (LOWER(code) = LOWER(?) OR LOWER(type) = LOWER(?))",
		hub.TenantID, hub.Platform, hub.Platform,
	)
	findAccounts := func(condition string, args ...any) ([]model.ChannelAccount, error) {
		var matches []model.ChannelAccount
		err := tx.Model(&model.ChannelAccount{}).
			Where("tenant_id = ? AND channel_id IN (?)", hub.TenantID, channels).
			Where(condition, args...).
			Clauses(clause.Locking{Strength: "SHARE"}).
			Order("id ASC").Limit(2).Find(&matches).Error
		return matches, err
	}
	validateAccount := func(matches []model.ChannelAccount) (*model.ChannelAccount, error) {
		if len(matches) != 1 {
			return nil, nil
		}
		account := &matches[0]
		channel, err := loadQualityChannel(tx, tx.Statement.Context, hub.TenantID, account.ChannelID)
		if err != nil {
			return nil, err
		}
		if channel == nil || !channel.Enabled ||
			(!strings.EqualFold(channel.Code, hub.Platform) && !strings.EqualFold(channel.Type, hub.Platform)) {
			return nil, nil
		}
		return account, nil
	}
	switch strings.ToLower(strings.TrimSpace(namespace)) {
	case "platform":
		if parseErr != nil || numericID == 0 {
			return nil, nil
		}
		var mapping model.PlatformChannelAccount
		if err := tx.Where("tenant_id = ? AND platform = ? AND platform_account_id = ?", hub.TenantID, hub.Platform, numericID).Limit(1).Find(&mapping).Error; err != nil || mapping.ChannelAccountID == 0 {
			return nil, err
		}
		matches, err := findAccounts("id = ?", mapping.ChannelAccountID)
		if err != nil {
			return nil, err
		}
		return validateAccount(matches)
	case "channel":
		matches, err := findAccounts("identify_code = ?", ref)
		if err != nil {
			return nil, err
		}
		if len(matches) > 0 {
			return validateAccount(matches)
		}
		matches, err = findAccounts("prev_code = ? AND prev_valid_until > ?", ref, time.Now())
		if err != nil {
			return nil, err
		}
		if len(matches) > 0 {
			return validateAccount(matches)
		}
		if isDecimalAccountReference(ref) {
			if parseErr != nil || numericID == 0 {
				return nil, nil
			}
			matches, err = findAccounts("id = ?", numericID)
			if err != nil {
				return nil, err
			}
			return validateAccount(matches)
		}
		matches, err = findAccounts("LOWER(name) = LOWER(?)", ref)
		if err != nil {
			return nil, err
		}
		return validateAccount(matches)
	default:
		return nil, nil
	}
}

func loadQualityChannel(database *gorm.DB, ctx context.Context, tenantID, channelID uint) (*model.Channel, error) {
	var channel model.Channel
	channelContext := tenant.WithSystemScope(ctx)
	err := database.WithContext(channelContext).Where("id = ? AND (tenant_id = ? OR tenant_id = 0)", channelID, tenantID).
		Order("tenant_id DESC").Limit(1).Find(&channel).Error
	if err != nil {
		return nil, err
	}
	if channel.ID == 0 {
		return nil, nil
	}
	return &channel, nil
}

func isDecimalAccountReference(ref string) bool {
	return ref != "" && strings.Trim(ref, "0123456789") == ""
}
