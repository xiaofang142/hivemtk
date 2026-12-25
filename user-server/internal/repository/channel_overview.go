package repository

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"gorm.io/gorm"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/utils/logger"
)

type ChannelOverviewRepository struct {
	db *gorm.DB
}

func NewChannelOverviewRepository(db *gorm.DB) *ChannelOverviewRepository {
	return &ChannelOverviewRepository{db: db}
}

func (r *ChannelOverviewRepository) countRows(ctx context.Context, table string) (int64, error) {
	if r == nil || r.db == nil {
		return 0, gorm.ErrInvalidDB
	}
	var n int64
	err := r.db.WithContext(ctx).Table(table).Count(&n).Error
	return n, err
}

func (r *ChannelOverviewRepository) countWhere(ctx context.Context, table, query string, args ...any) (int64, error) {
	if r == nil || r.db == nil {
		return 0, gorm.ErrInvalidDB
	}
	var n int64
	err := r.db.WithContext(ctx).Table(table).Where(query, args...).Count(&n).Error
	return n, err
}

func (r *ChannelOverviewRepository) countAdapter(ctx context.Context, groupCode, query string, args ...any) (int64, error) {
	q := "group_code = ?"
	allArgs := []any{groupCode}
	if query != "" {
		q += " AND " + query
		allArgs = append(allArgs, args...)
	}
	return r.countWhere(ctx, model.AdapterAccount{}.TableName(), q, allArgs...)
}

func (r *ChannelOverviewRepository) CountTelegram(ctx context.Context) (int64, error) {
	return r.countAdapter(ctx, "telegram", "")
}

func (r *ChannelOverviewRepository) CountTelegramActive(ctx context.Context) (int64, error) {
	return r.countAdapter(ctx, "telegram", "status = ?", 1)
}

func (r *ChannelOverviewRepository) CountWhatsApp(ctx context.Context) (int64, error) {
	return r.countAdapter(ctx, "whatsapp", "")
}

func (r *ChannelOverviewRepository) CountWhatsAppActive(ctx context.Context) (int64, error) {
	return r.countAdapter(ctx, "whatsapp", "status = ?", 1)
}

func (r *ChannelOverviewRepository) CountFeishu(ctx context.Context) (int64, error) {
	return r.countAdapter(ctx, "feishu", "")
}

func (r *ChannelOverviewRepository) CountFeishuActive(ctx context.Context) (int64, error) {
	return r.countAdapter(ctx, "feishu", "status = ?", 1)
}

func (r *ChannelOverviewRepository) CountWeCom(ctx context.Context) (int64, error) {
	return r.countAdapter(ctx, "wecom", "")
}

func (r *ChannelOverviewRepository) CountWeComOnline(ctx context.Context) (int64, error) {
	return r.countAdapter(ctx, "wecom", "login_state = ?", "online")
}

func (r *ChannelOverviewRepository) CountDingTalk(ctx context.Context) (int64, error) {
	return r.countAdapter(ctx, "dingtalk", "")
}

func (r *ChannelOverviewRepository) CountDingTalkActive(ctx context.Context) (int64, error) {
	return r.countAdapter(ctx, "dingtalk", "status = ?", 1)
}

func (r *ChannelOverviewRepository) CountQQ(ctx context.Context) (int64, error) {
	return r.countAdapter(ctx, "sagex", "")
}

func (r *ChannelOverviewRepository) CountQQActive(ctx context.Context) (int64, error) {
	return r.countAdapter(ctx, "sagex", "status = ?", 1)
}

func (r *ChannelOverviewRepository) CountSMS(ctx context.Context) (int64, error) {
	return r.countRows(ctx, "sms_configs")
}

func (r *ChannelOverviewRepository) CountSMSActive(ctx context.Context) (int64, error) {
	return r.countWhere(ctx, "sms_configs", "default_provider IS NOT NULL AND default_provider != ''")
}

func (r *ChannelOverviewRepository) CountEmail(ctx context.Context) (int64, error) {
	return r.countRows(ctx, "email_accounts")
}

func (r *ChannelOverviewRepository) CountEmailActive(ctx context.Context) (int64, error) {
	return r.countWhere(ctx, "email_accounts", "status = ?", "active")
}

func (r *ChannelOverviewRepository) CountBridge(ctx context.Context, channel string) (int64, error) {
	if r == nil || r.db == nil {
		return 0, gorm.ErrInvalidDB
	}
	var n int64
	err := r.db.WithContext(ctx).Table("bridge_accounts").Scopes(groupCodeScope(channel)).Count(&n).Error
	return n, err
}

func (r *ChannelOverviewRepository) CountBridgeOnline(ctx context.Context, channel string, graceSeconds int) (int64, error) {
	if r == nil || r.db == nil {
		return 0, gorm.ErrInvalidDB
	}
	var n int64
	err := r.db.WithContext(ctx).Table("bridge_accounts").Scopes(groupCodeScope(channel)).
		Where(bridgeOnlineSQLPredicate, bridgeStatusOffline, graceSeconds).Count(&n).Error
	return n, err
}

func (r *ChannelOverviewRepository) CountWechat(ctx context.Context) (int64, error) {
	return r.countAdapter(ctx, "wechat_official", "")
}

func (r *ChannelOverviewRepository) CountWeComCS(ctx context.Context) (int64, error) {
	return r.countAdapter(ctx, "wecomcs", "")
}

func (r *ChannelOverviewRepository) CountOneBot(ctx context.Context) (int64, error) {
	return r.countAdapter(ctx, "onebot", "")
}

func (r *ChannelOverviewRepository) CountSlack(ctx context.Context) (int64, error) {
	return r.countAdapter(ctx, "slack", "")
}

func (r *ChannelOverviewRepository) CountWeCombBot(ctx context.Context) (int64, error) {
	return r.countAdapter(ctx, "wecombot", "")
}

func (r *ChannelOverviewRepository) CountCustom(ctx context.Context) (int64, error) {
	return r.countAdapter(ctx, "custom", "")
}

func (r *ChannelOverviewRepository) CountWechatActive(ctx context.Context) (int64, error) {
	return r.countAdapter(ctx, "wechat_official", "status = ?", 1)
}

func (r *ChannelOverviewRepository) GetCustomerUnifiedID(ctx context.Context, customerID string) (string, error) {
	var cust struct {
		UnifiedID string
	}
	err := r.db.WithContext(ctx).Table("customers").Select("unified_id").Where("id = ?", customerID).Scan(&cust).Error
	if err != nil {
		return "", err
	}
	return cust.UnifiedID, nil
}

func (r *ChannelOverviewRepository) UpsertCustomerChannel(ctx context.Context, cc *model.CustomerChannel) error {
	if cc == nil {
		return nil
	}
	tid := cc.TenantID
	if tid == 0 {
		tid = tenant.WriteTenantID(ctx)
	}
	if tid == 0 {
		tid = tenant.DefaultTenantID
	}
	cc.TenantID = tid
	cc.AccountID = strings.TrimSpace(cc.AccountID)
	cc.ChannelUserID = strings.TrimSpace(cc.ChannelUserID)

	if cc.ChannelUserID != "" {
		var prev model.CustomerChannel
		err := r.db.WithContext(ctx).Unscoped().Scopes(groupCodeScope(cc.GroupCode)).
			Where("tenant_id = ? AND account_id = ? AND channel_user_id = ?",
				cc.TenantID, cc.AccountID, cc.ChannelUserID).
			Order("deleted_at IS NULL DESC, last_seen_at DESC, id DESC").
			First(&prev).Error
		switch {
		case err == nil:
			return r.applyIdentityAnchor(ctx, &prev, cc)
		case errors.Is(err, gorm.ErrRecordNotFound):
		default:
			return err
		}
	}

	var prev model.CustomerChannel
	err := r.db.WithContext(ctx).Scopes(groupCodeScope(cc.GroupCode)).
		Where("tenant_id = ? AND one_id = ? AND account_id = ?",
			cc.TenantID, cc.OneID, cc.AccountID).
		First(&prev).Error
	switch {
	case err == nil:
		return r.updateCustomerChannel(ctx, prev.ID, cc, false)
	case errors.Is(err, gorm.ErrRecordNotFound):
	default:
		return err
	}

	if err := r.db.WithContext(ctx).Create(cc).Error; err != nil {
		if !IsDuplicateKeyErr(err) {
			return err
		}
		return r.upsertAfterConflict(ctx, cc)
	}
	return nil
}

func (r *ChannelOverviewRepository) upsertAfterConflict(ctx context.Context, cc *model.CustomerChannel) error {
	if cc.ChannelUserID != "" {
		var prev model.CustomerChannel
		err := r.db.WithContext(ctx).Unscoped().Scopes(groupCodeScope(cc.GroupCode)).
			Where("tenant_id = ? AND account_id = ? AND channel_user_id = ?",
				cc.TenantID, cc.AccountID, cc.ChannelUserID).
			Order("deleted_at IS NULL DESC, last_seen_at DESC, id DESC").
			First(&prev).Error
		if err == nil {
			return r.applyIdentityAnchor(ctx, &prev, cc)
		}
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
	}
	var prev model.CustomerChannel
	err := r.db.WithContext(ctx).Scopes(groupCodeScope(cc.GroupCode)).
		Where("tenant_id = ? AND one_id = ? AND account_id = ?",
			cc.TenantID, cc.OneID, cc.AccountID).
		First(&prev).Error
	if err == nil {
		return r.updateCustomerChannel(ctx, prev.ID, cc, false)
	}
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return r.db.WithContext(ctx).Create(cc).Error
	}
	return err
}

func (r *ChannelOverviewRepository) applyIdentityAnchor(ctx context.Context, prev *model.CustomerChannel, cc *model.CustomerChannel) error {
	conflict := prev.OneID != "" && cc.OneID != "" && prev.OneID != cc.OneID
	incoming := cc.OneID
	if conflict {
		cc.OneID = prev.OneID
	}
	revive := prev.DeletedAt.Valid
	if err := r.updateCustomerChannel(ctx, prev.ID, cc, revive); err != nil {
		return err
	}
	if conflict {
		r.recordIdentityConflict(ctx, cc.TenantID, prev.OneID, incoming, cc.GroupCode, cc.AccountID, cc.ChannelUserID, prev.ID)
	}
	return nil
}

func (r *ChannelOverviewRepository) updateCustomerChannel(ctx context.Context, id uint, cc *model.CustomerChannel, revive bool) error {
	updates := map[string]any{
		"one_id":          cc.OneID,
		"channel_name":    cc.ChannelName,
		"channel_user_id": cc.ChannelUserID,
		"account_id":      cc.AccountID,
		"is_primary":      cc.IsPrimary,
		"group_id":        cc.GroupID,
		"last_seen_at":    time.Now(),
		"updated_at":      time.Now(),
	}
	if revive {
		updates["deleted_at"] = nil
	}
	q := r.db.WithContext(ctx).Model(&model.CustomerChannel{}).Where("id = ?", id)
	if revive {
		q = q.Unscoped()
	}
	return q.Updates(updates).Error
}

func (r *ChannelOverviewRepository) recordIdentityConflict(ctx context.Context, tenantID uint, keptOneID, incomingOneID, channel, accountID, channelUserID string, rowID uint) {
	log := &model.OperationLog{
		TenantID:   tenantID,
		Username:   "system",
		Action:     "customer_channel.identity_conflict",
		Module:     "channel_overview",
		Resource:   "customer_channel",
		ResourceID: fmt.Sprintf("%d", rowID),
		NewValue: fmt.Sprintf("kept one_id=%s, incoming one_id=%s, channel=%s, account_id=%s, channel_user_id=%s",
			keptOneID, incomingOneID, channel, accountID, channelUserID),
	}
	if err := r.db.WithContext(ctx).Create(log).Error; err != nil {
		logger.Warnf("[CustomerChannel] 身份冲突记账失败 row=%d: %v", rowID, err)
	}
}

func (r *ChannelOverviewRepository) UpdateCustomerChannelField(ctx context.Context, oneID, field, value string) error {
	return r.db.WithContext(ctx).Table("customers").Where("unified_id = ?", oneID).Update(field, value).Error
}

func (r *ChannelOverviewRepository) CountCustomersByID(ctx context.Context, customerID string) (int64, error) {
	var n int64
	err := r.db.WithContext(ctx).Model(&model.Customer{}).Where("id = ?", customerID).Count(&n).Error
	return n, err
}

func (r *ChannelOverviewRepository) GetCustomerIdentity(ctx context.Context, customerID string) (*model.Customer, error) {
	var cust model.Customer
	err := r.db.WithContext(ctx).Model(&model.Customer{}).
		Select("unified_id, phone, email, name").
		Where("id = ?", customerID).
		Scan(&cust).Error
	if err != nil {
		return nil, err
	}
	return &cust, nil
}

func (r *ChannelOverviewRepository) ListCustomerChannelsByOneID(ctx context.Context, oneID string) ([]map[string]any, error) {
	var rows []map[string]any
	err := r.db.WithContext(ctx).Table("customer_channels").
		Where("one_id = ?", oneID).
		Order("is_primary DESC, preferred_rank ASC").
		Find(&rows).Error
	return rows, err
}
