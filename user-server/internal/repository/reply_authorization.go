package repository

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/channelgroup"
	"hivemtk-user/internal/pkg/db"
	"hivemtk-user/internal/pkg/tenant"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var (
	ErrReplyAuthorizationUnavailable = errors.New("reply authorization unavailable")
	ErrReplyGroupGrantNotFound       = errors.New("reply group grant not found")
)

type ReplyAuthorizationRepository struct{ db *gorm.DB }

func NewReplyAuthorizationRepository() *ReplyAuthorizationRepository {
	return NewReplyAuthorizationRepositoryWithDB(db.GetDB())
}

func NewReplyAuthorizationRepositoryWithDB(database *gorm.DB) *ReplyAuthorizationRepository {
	return &ReplyAuthorizationRepository{db: database}
}

func (r *ReplyAuthorizationRepository) FindInboundReplySource(ctx context.Context, outbound *model.MessageHub) (*model.MessageHub, error) {
	return (&MessageHubRepository{db: r.db}).FindInboundReplySource(ctx, outbound)
}

func (r *ReplyAuthorizationRepository) RecordReplyDispatch(ctx context.Context, outbound *model.MessageHub) error {
	return (&MessageHubRepository{db: r.db}).RecordReplyDispatch(ctx, outbound)
}

func (r *ReplyAuthorizationRepository) scoped(ctx context.Context) (*gorm.DB, uint, error) {
	tid, ok := tenant.FromContext(ctx)
	if !ok || tid == 0 || tenant.IsSystemScope(ctx) || r == nil || r.db == nil {
		return nil, 0, ErrReplyAuthorizationUnavailable
	}
	return r.db.WithContext(ctx), tid, nil
}

func (r *ReplyAuthorizationRepository) CurrentPolicy(ctx context.Context, accountID uint) (*model.AgentQualityPolicy, error) {
	query, tid, err := r.scoped(ctx)
	if err != nil {
		return nil, err
	}
	var policy model.AgentQualityPolicy
	result := query.Where("tenant_id = ? AND account_id = ? AND module = 'reply' AND is_current", tid, accountID).Limit(1).Find(&policy)
	if result.Error != nil || result.RowsAffected == 0 {
		return nil, result.Error
	}
	return &policy, nil
}

func (r *ReplyAuthorizationRepository) FindActiveGrant(ctx context.Context, platform string, accountID uint, groupID string, agentID uint) (*model.ReplyGroupGrant, error) {
	query, tid, err := r.scoped(ctx)
	if err != nil {
		return nil, err
	}
	var grant model.ReplyGroupGrant
	result := query.Scopes(messageHubGroupScope(platform)).Where("tenant_id = ? AND account_id = ? AND group_id = ? AND agent_id = ? AND revoked_at IS NULL", tid, accountID, groupID, agentID).Order("version DESC").Limit(1).Find(&grant)
	if result.Error != nil || result.RowsAffected == 0 {
		return nil, result.Error
	}
	return &grant, nil
}

func (r *ReplyAuthorizationRepository) ListGroupGrants(ctx context.Context, accountID uint) ([]model.ReplyGroupGrant, error) {
	query, tid, err := r.scoped(ctx)
	if err != nil {
		return nil, err
	}
	var grants []model.ReplyGroupGrant
	err = query.Where("tenant_id = ? AND account_id = ?", tid, accountID).Order("group_id, version DESC").Find(&grants).Error
	return grants, err
}

func (r *ReplyAuthorizationRepository) SaveGroupGrant(ctx context.Context, grant *model.ReplyGroupGrant) error {
	query, tid, err := r.scoped(ctx)
	if err != nil {
		return err
	}
	if grant == nil || grant.ID != 0 || grant.AccountID == 0 || grant.AgentID == 0 || grant.GroupID == "" {
		return ErrReplyAuthorizationUnavailable
	}
	return query.Transaction(func(tx *gorm.DB) error {
		var account model.ChannelAccount
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("tenant_id = ? AND id = ? AND auto_reply_agent_id = ? AND status = 1 AND group_reply_enabled", tid, grant.AccountID, grant.AgentID).First(&account).Error; err != nil {
			return err
		}
		var currentPolicy model.AgentQualityPolicy
		policyResult := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("tenant_id = ? AND account_id = ? AND module = 'reply' AND is_current", tid, grant.AccountID).Limit(1).Find(&currentPolicy)
		if policyResult.Error != nil {
			return policyResult.Error
		}
		if policyResult.RowsAffected == 0 || currentPolicy.Mode == "observe" || currentPolicy.AgentID != grant.AgentID || currentPolicy.Platform != grant.Platform {
			version := uint(1)
			if policyResult.RowsAffected != 0 {
				version = currentPolicy.Version + 1
				if err := tx.Model(&model.AgentQualityPolicy{}).Where("tenant_id = ? AND id = ? AND is_current", tid, currentPolicy.ID).Update("is_current", false).Error; err != nil {
					return err
				}
			}
			policy := model.AgentQualityPolicy{TenantID: tid, Platform: grant.Platform, AccountID: grant.AccountID, Module: "reply", AgentID: grant.AgentID, Version: version, Mode: "enforce", IsCurrent: true, MinScore: 0, ValiditySeconds: 0, BatchWindowSeconds: 0, AllowFallback: false, MaxHubID: 0, ChangedBy: 0, CreatedAt: time.Now().UTC()}
			if err := tx.Create(&policy).Error; err != nil {
				return err
			}
		}
		versions := tx.Model(&model.ReplyGroupGrant{}).Scopes(messageHubGroupScope(grant.Platform)).Where("tenant_id = ? AND account_id = ? AND group_id = ? AND agent_id = ?", tid, grant.AccountID, grant.GroupID, grant.AgentID).Session(&gorm.Session{})
		var latest uint
		if err := versions.Select("COALESCE(MAX(version), 0)").Scan(&latest).Error; err != nil {
			return err
		}
		if err := versions.Where("revoked_at IS NULL").Update("revoked_at", time.Now().UTC()).Error; err != nil {
			return err
		}
		grant.TenantID, grant.Version, grant.RevokedAt = tid, latest+1, nil
		return tx.Create(grant).Error
	})
}

func (r *ReplyAuthorizationRepository) RevokeGroupGrant(ctx context.Context, accountID, grantID uint) error {
	query, tid, err := r.scoped(ctx)
	if err != nil {
		return err
	}
	result := query.Model(&model.ReplyGroupGrant{}).Where("tenant_id = ? AND account_id = ? AND id = ? AND revoked_at IS NULL", tid, accountID, grantID).Update("revoked_at", time.Now().UTC())
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return ErrReplyGroupGrantNotFound
	}
	return nil
}

func (r *ReplyAuthorizationRepository) ClarificationPending(ctx context.Context, key string) (bool, error) {
	query, tid, err := r.scoped(ctx)
	if err != nil {
		return false, err
	}
	var count int64
	since := time.Now().Add(-30 * time.Minute)
	err = query.Model(&model.ReplyDispatchDecision{}).
		Where("tenant_id = ? AND clarification_key = ? AND decision IN ('handed_off', 'confirmed') AND COALESCE(confirmed_at, handoff_at, created_at) >= ?", tid, key, since).
		Count(&count).Error
	return count != 0, err
}

func (r *MessageHubRepository) RecordReplyDispatch(ctx context.Context, outbound *model.MessageHub) error {
	if r == nil || r.db == nil || outbound == nil || outbound.ID == 0 || !outbound.IsAIReply || !replyMetadataTrue(outbound.Extra, "reply_authorization_checked") {
		return nil
	}
	tid, ok := tenant.FromContext(ctx)
	if !ok || tid == 0 || tenant.IsSystemScope(ctx) || outbound.TenantID != tid {
		return ErrReplyAuthorizationUnavailable
	}
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		source, accountID, agentID, policyVersion, grantID, grantVersion, err := validateReplyDispatchScope(tx, tid, outbound)
		if err != nil {
			return err
		}
		decision := model.ReplyDispatchDecision{
			TenantID: tid, OutboundHubID: outbound.ID, SourceHubID: source.ID, AccountID: accountID,
			Platform: outbound.Platform, GroupID: outbound.GroupID, AgentID: agentID,
			PolicyVersion: policyVersion, Decision: "authorized", Reason: "reply_scope_verified", DeliveryStatus: "generated",
		}
		if outbound.IsGroup {
			decision.GrantID = grantID
			decision.GrantVersion = grantVersion
		}
		if key := replyMetadataString(outbound.Extra, "reply_authorization_clarification_key"); key != "" && replyMetadataTrue(outbound.Extra, "reply_authorization_clarification") {
			if err := tx.Model(&model.ReplyDispatchDecision{}).
				Where("tenant_id = ? AND clarification_key = ? AND outbound_hub_id <> ?", tid, key, outbound.ID).
				Update("clarification_key", nil).Error; err != nil {
				return err
			}
			decision.ClarificationKey = &key
		}
		if err := tx.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "tenant_id"}, {Name: "outbound_hub_id"}}, DoNothing: true}).Create(&decision).Error; err != nil {
			return err
		}
		if key := replyMetadataString(outbound.Extra, "reply_authorization_clarification_key"); key != "" && !replyMetadataTrue(outbound.Extra, "reply_authorization_clarification") {
			return tx.Model(&model.ReplyDispatchDecision{}).Where("tenant_id = ? AND clarification_key = ? AND outbound_hub_id <> ?", tid, key, outbound.ID).Update("clarification_key", nil).Error
		}
		return nil
	})
}

func (r *MessageHubRepository) FindInboundReplySource(ctx context.Context, outbound *model.MessageHub) (*model.MessageHub, error) {
	if r == nil || r.db == nil || outbound == nil || outbound.TenantID == 0 || outbound.Platform == "" || outbound.AccountID == "" || outbound.ConversationID == "" {
		return nil, ErrReplyAuthorizationUnavailable
	}
	tid, ok := tenant.FromContext(ctx)
	if !ok || tid == 0 || tenant.IsSystemScope(ctx) || outbound.TenantID != tid {
		return nil, ErrReplyAuthorizationUnavailable
	}
	var source model.MessageHub
	err := r.db.WithContext(ctx).Model(&model.MessageHub{}).
		Scopes(messageHubGroupScope(outbound.Platform)).Where("tenant_id = ? AND account_id = ? AND conversation_id = ? AND msg_id = ? AND direction = 'inbound' AND deleted_at IS NULL AND recalled_at IS NULL", outbound.TenantID, outbound.AccountID, outbound.ConversationID, outbound.Extra["source_message_id"]).
		First(&source).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &source, nil
}

func validateReplyDispatchScope(tx *gorm.DB, tenantID uint, outbound *model.MessageHub) (*model.MessageHub, uint, uint, uint, uint, uint, error) {
	accountID := replyMetadataNumber(outbound.Extra, "reply_authorization_account_id")
	agentID := replyMetadataNumber(outbound.Extra, "reply_authorization_agent_id")
	policyVersion := replyMetadataNumber(outbound.Extra, "reply_authorization_policy_version")
	batchID := replyMetadataString(outbound.Extra, "reply_message_batch_id")
	sourceMessageID := replyMetadataString(outbound.Extra, "source_message_id")
	if accountID == 0 || agentID == 0 || policyVersion == 0 || batchID == "" || sourceMessageID == "" || outbound.TenantID != tenantID || !outbound.IsAIReply {
		return nil, 0, 0, 0, 0, 0, ErrReplyAuthorizationUnavailable
	}
	var source model.MessageHub
	if err := tx.Scopes(messageHubGroupScope(outbound.Platform)).Where("tenant_id = ? AND account_id = ? AND conversation_id = ? AND msg_id = ? AND direction = 'inbound' AND status = 'received' AND NOT is_ai_reply AND is_group = ? AND (NOT is_group OR group_id = ?) AND sender_id = ? AND deleted_at IS NULL AND recalled_at IS NULL", tenantID, outbound.AccountID, outbound.ConversationID, sourceMessageID, outbound.IsGroup, outbound.GroupID, outbound.ReceiverID).First(&source).Error; err != nil {
		return nil, 0, 0, 0, 0, 0, err
	}
	if replyMetadataString(source.Extra, "account_namespace") != replyMetadataString(outbound.Extra, "account_namespace") {
		return nil, 0, 0, 0, 0, 0, ErrReplyAuthorizationUnavailable
	}
	if sourceHubID := replyMetadataNumber(outbound.Extra, "source_hub_id"); sourceHubID != 0 && sourceHubID != source.ID {
		return nil, 0, 0, 0, 0, 0, ErrReplyAuthorizationUnavailable
	}
	var account model.ChannelAccount
	if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("tenant_id = ? AND id = ? AND status = 1 AND auto_reply_agent_id = ?", tenantID, accountID, agentID).First(&account).Error; err != nil {
		return nil, 0, 0, 0, 0, 0, err
	}
	if outbound.IsGroup && !account.GroupReplyEnabled || !outbound.IsGroup && !account.PrivateReplyEnabled {
		return nil, 0, 0, 0, 0, 0, ErrReplyAuthorizationUnavailable
	}
	if account.ChannelID != 0 {
		var channel model.Channel
		if err := tx.Where("id = ? AND (tenant_id = ? OR tenant_id = 0)", account.ChannelID, tenantID).Order("tenant_id DESC").First(&channel).Error; err != nil {
			return nil, 0, 0, 0, 0, 0, err
		}
		if !channel.Enabled || channel.Code != outbound.Platform {
			return nil, 0, 0, 0, 0, 0, ErrReplyAuthorizationUnavailable
		}
	} else {
		groupCode := strings.ToLower(strings.TrimSpace(account.GroupCode))
		normalizedPlatform := strings.ToLower(strings.TrimSpace(outbound.Platform))
		legacyGroup, legacyMatched := channelgroup.ResolveLegacyChannelGroupCode(normalizedPlatform)
		if groupCode == "" || (normalizedPlatform != groupCode && !(legacyMatched && legacyGroup == groupCode)) {
			return nil, 0, 0, 0, 0, 0, ErrReplyAuthorizationUnavailable
		}
	}
	var policy model.AgentQualityPolicy
	if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Scopes(messageHubGroupScope(outbound.Platform)).Where("tenant_id = ? AND account_id = ? AND agent_id = ? AND module = 'reply' AND mode = 'enforce' AND is_current AND version = ?", tenantID, accountID, agentID, policyVersion).First(&policy).Error; err != nil {
		return nil, 0, 0, 0, 0, 0, err
	}
	var grantID, grantVersion uint
	if outbound.IsGroup {
		grantID = replyMetadataNumber(outbound.Extra, "reply_authorization_grant_id")
		grantVersion = replyMetadataNumber(outbound.Extra, "reply_authorization_grant_version")
		if grantID == 0 || grantVersion == 0 {
			return nil, 0, 0, 0, 0, 0, ErrReplyAuthorizationUnavailable
		}
		var grant model.ReplyGroupGrant
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Scopes(messageHubGroupScope(outbound.Platform)).Where("tenant_id = ? AND id = ? AND account_id = ? AND agent_id = ? AND group_id = ? AND version = ? AND revoked_at IS NULL", tenantID, grantID, accountID, agentID, outbound.GroupID, grantVersion).First(&grant).Error; err != nil {
			return nil, 0, 0, 0, 0, 0, err
		}
	}
	var scope model.ReplyMessageScope
	if err := tx.Model(&model.ReplyMessageBatch{}).
		Select("reply_message_scopes.*").
		Joins("JOIN reply_message_scopes ON reply_message_scopes.tenant_id = reply_message_batches.tenant_id AND reply_message_scopes.scope_id = reply_message_batches.scope_id").
		Joins("JOIN reply_message_receipts AS trigger_receipt ON trigger_receipt.tenant_id = reply_message_scopes.tenant_id AND trigger_receipt.scope_id = reply_message_scopes.scope_id AND trigger_receipt.hub_id = ? AND trigger_receipt.state IN ('pending','frozen','consumed')", source.ID).
		Where("reply_message_batches.tenant_id = ? AND reply_message_batches.batch_id = ? AND reply_message_batches.status = 'completed' AND reply_message_batches.lease_token = '' AND reply_message_batches.consumed_at > 0", tenantID, batchID).
		Limit(1).First(&scope).Error; err != nil {
		return nil, 0, 0, 0, 0, 0, err
	}
	if scope.CanonicalAccountID != accountID || scope.Platform != outbound.Platform || scope.AccountID != outbound.AccountID || scope.Namespace != replyMetadataString(outbound.Extra, "account_namespace") || scope.IsGroup != outbound.IsGroup || scope.ConversationID != map[bool]string{true: outbound.GroupID, false: outbound.ConversationID}[outbound.IsGroup] {
		return nil, 0, 0, 0, 0, 0, ErrReplyAuthorizationUnavailable
	}
	var batch model.ReplyMessageBatch
	if err := tx.Where("tenant_id = ? AND batch_id = ?", tenantID, batchID).Take(&batch).Error; err != nil {
		return nil, 0, 0, 0, 0, 0, err
	}
	var complete bool
	if err := tx.Model(&model.ReplyMessageReceipt{}).
		Select("count(*) = jsonb_array_length(?::jsonb) AND jsonb_agg(hub_id::text) <@ ?::jsonb", batch.MessageIDs, batch.MessageIDs).
		Where("tenant_id = ? AND scope_id = ? AND batch_id = ? AND state = ?", tenantID, batch.ScopeID, batchID, "consumed").
		Scan(&complete).Error; err != nil {
		return nil, 0, 0, 0, 0, 0, err
	}
	if !complete || len(batch.MessageIDs) == 0 {
		return nil, 0, 0, 0, 0, 0, ErrReplyAuthorizationUnavailable
	}
	for _, messageID := range batch.MessageIDs {
		if _, err := strconv.ParseInt(messageID, 10, 64); err != nil {
			return nil, 0, 0, 0, 0, 0, ErrReplyAuthorizationUnavailable
		}
	}
	return &source, accountID, agentID, policyVersion, grantID, grantVersion, nil
}

func (r *ReplyAuthorizationRepository) AuthorizeDispatchHandoff(ctx context.Context, outbound *model.MessageHub, handedOffAt time.Time) error {
	query, tid, err := r.scoped(ctx)
	if err != nil {
		return err
	}
	if outbound == nil || outbound.ID == 0 || outbound.TenantID != tid || !outbound.IsAIReply || handedOffAt.IsZero() {
		return ErrReplyAuthorizationUnavailable
	}
	if !replyMetadataTrue(outbound.Extra, "reply_authorization_checked") {
		return nil
	}
	return query.Transaction(func(tx *gorm.DB) error {
		var current model.MessageHub
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("tenant_id = ? AND id = ?", tid, outbound.ID).First(&current).Error; err != nil {
			return err
		}
		if current.Platform != outbound.Platform || current.AccountID != outbound.AccountID || current.ConversationID != outbound.ConversationID || current.GroupID != outbound.GroupID || current.IsGroup != outbound.IsGroup || current.Direction != "outbound" || !replyMetadataTrue(current.Extra, "reply_authorization_checked") {
			return ErrReplyAuthorizationUnavailable
		}
		source, accountID, agentID, policyVersion, grantID, grantVersion, err := validateReplyDispatchScope(tx, tid, &current)
		if err != nil {
			return err
		}
		decision := model.ReplyDispatchDecision{TenantID: tid, OutboundHubID: current.ID, SourceHubID: source.ID, AccountID: accountID, Platform: current.Platform, GroupID: current.GroupID, GrantID: grantID, GrantVersion: grantVersion, PolicyVersion: policyVersion, AgentID: agentID, Decision: "authorized", Reason: "reply_scope_verified", DeliveryStatus: "generated"}
		if clarification := replyMetadataString(current.Extra, "reply_authorization_clarification_key"); clarification != "" {
			decision.ClarificationKey = &clarification
		}
		if err := tx.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "tenant_id"}, {Name: "outbound_hub_id"}}, DoNothing: true}).Create(&decision).Error; err != nil {
			return err
		}
		result := tx.Model(&model.ReplyDispatchDecision{}).Where("tenant_id = ? AND outbound_hub_id = ? AND decision IN ('authorized','handed_off') AND delivery_status IN ('generated','failed','accepted')", tid, current.ID).Updates(map[string]any{"decision": "handed_off", "handoff_at": gorm.Expr("COALESCE(handoff_at, ?)", handedOffAt.UTC()), "delivery_status": "handed_off"})
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return ErrReplyAuthorizationUnavailable
		}
		return nil
	})
}

func (r *ReplyAuthorizationRepository) SettleDispatch(ctx context.Context, outboundHubID uint, status string) error {
	query, tid, err := r.scoped(ctx)
	if err != nil {
		return err
	}
	if outboundHubID == 0 || (status != "failed" && status != "unknown" && status != "accepted" && status != "sent") {
		return ErrReplyAuthorizationUnavailable
	}
	result := query.Model(&model.ReplyDispatchDecision{}).Where("tenant_id = ? AND outbound_hub_id = ? AND decision = 'handed_off' AND delivery_status <> 'unknown'", tid, outboundHubID).Update("delivery_status", status)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		var exists int64
		if err := query.Model(&model.ReplyDispatchDecision{}).Where("tenant_id = ? AND outbound_hub_id = ? AND delivery_status = 'unknown'", tid, outboundHubID).Count(&exists).Error; err != nil {
			return err
		}
		if exists == 0 {
			return ErrReplyAuthorizationUnavailable
		}
	}
	return nil
}

func (r *ReplyAuthorizationRepository) ConfirmDispatch(ctx context.Context, outboundHubID, tenantID uint, confirmedAt time.Time) error {
	query, tid, err := r.scoped(ctx)
	if err != nil {
		return err
	}
	if tenantID != tid || outboundHubID == 0 || confirmedAt.IsZero() {
		return ErrReplyAuthorizationUnavailable
	}
	result := query.Model(&model.ReplyDispatchDecision{}).Where("tenant_id = ? AND outbound_hub_id = ? AND decision IN ('handed_off','confirmed')", tid, outboundHubID).Updates(map[string]any{"decision": "confirmed", "confirmed_at": gorm.Expr("COALESCE(confirmed_at, ?)", confirmedAt.UTC()), "delivery_status": "confirmed"})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return ErrReplyAuthorizationUnavailable
	}
	return nil
}

func replyMetadataTrue(extra model.JSONMap, key string) bool {
	value, ok := extra[key].(bool)
	return ok && value
}

func replyMetadataString(extra model.JSONMap, key string) string {
	value, _ := extra[key].(string)
	return value
}

func replyMetadataNumber(extra model.JSONMap, key string) uint {
	if extra == nil {
		return 0
	}
	switch value := extra[key].(type) {
	case uint:
		return value
	case uint64:
		return uint(value)
	case int:
		if value > 0 {
			return uint(value)
		}
	case float64:
		if value > 0 {
			return uint(value)
		}
	case string:
		var parsed uint
		if _, err := fmt.Sscan(value, &parsed); err == nil {
			return parsed
		}
	}
	return 0
}
