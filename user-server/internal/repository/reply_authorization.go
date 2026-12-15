package repository

import (
	"context"
	"errors"
	"fmt"
	"time"

	"hivemtk-user/internal/model"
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
	result := query.Where("tenant_id = ? AND account_id = ? AND platform = ? AND group_id = ? AND agent_id = ? AND revoked_at IS NULL", tid, accountID, platform, groupID, agentID).Order("version DESC").Limit(1).Find(&grant)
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
		versions := tx.Model(&model.ReplyGroupGrant{}).Where("tenant_id = ? AND account_id = ? AND platform = ? AND group_id = ? AND agent_id = ?", tid, grant.AccountID, grant.Platform, grant.GroupID, grant.AgentID).Session(&gorm.Session{})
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
	err = query.Model(&model.ReplyDispatchDecision{}).Where("tenant_id = ? AND clarification_key = ? AND decision IN ('handed_off', 'confirmed')", tid, key).Count(&count).Error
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
		var source model.MessageHub
		if err := tx.Where("tenant_id = ? AND platform = ? AND account_id = ? AND conversation_id = ? AND msg_id = ? AND direction = 'inbound' AND deleted_at IS NULL AND recalled_at IS NULL", tid, outbound.Platform, outbound.AccountID, outbound.ConversationID, outbound.Extra["source_message_id"]).First(&source).Error; err != nil {
			return err
		}
		var scope model.ReplyMessageScope
		if err := tx.Model(&model.ReplyMessageBatch{}).
			Select("reply_message_scopes.*").
			Joins("JOIN reply_message_scopes ON reply_message_scopes.tenant_id = reply_message_batches.tenant_id AND reply_message_scopes.scope_id = reply_message_batches.scope_id").
			Joins("JOIN reply_message_receipts ON reply_message_receipts.tenant_id = reply_message_scopes.tenant_id AND reply_message_receipts.scope_id = reply_message_scopes.scope_id AND reply_message_receipts.hub_id = ? AND reply_message_receipts.state IN ('pending', 'frozen', 'consumed')", source.ID).
			Where("reply_message_batches.tenant_id = ? AND reply_message_batches.batch_id = ? AND reply_message_batches.status = 'completed' AND reply_message_batches.lease_token = '' AND reply_message_batches.consumed_at > 0", tid, outbound.Extra["reply_message_batch_id"]).
			Limit(1).First(&scope).Error; err != nil {
			return err
		}
		accountID := replyMetadataNumber(outbound.Extra, "reply_authorization_account_id")
		agentID := replyMetadataNumber(outbound.Extra, "reply_authorization_agent_id")
		policyVersion := replyMetadataNumber(outbound.Extra, "reply_authorization_policy_version")
		if scope.CanonicalAccountID == 0 || scope.CanonicalAccountID != accountID || scope.Platform != outbound.Platform || scope.AccountID != outbound.AccountID || scope.Namespace != replyMetadataString(outbound.Extra, "account_namespace") || scope.IsGroup != outbound.IsGroup || scope.ConversationID != map[bool]string{true: outbound.GroupID, false: outbound.ConversationID}[outbound.IsGroup] || source.IsGroup != outbound.IsGroup || source.GroupID != outbound.GroupID || source.SenderID != outbound.ReceiverID || agentID == 0 || policyVersion == 0 || outbound.IsGroup && (outbound.GroupID == "" || replyMetadataNumber(outbound.Extra, "reply_authorization_grant_id") == 0 || replyMetadataNumber(outbound.Extra, "reply_authorization_grant_version") == 0) {
			return ErrReplyAuthorizationUnavailable
		}
		decision := model.ReplyDispatchDecision{
			TenantID: tid, OutboundHubID: outbound.ID, SourceHubID: source.ID, AccountID: accountID,
			Platform: outbound.Platform, GroupID: outbound.GroupID, AgentID: agentID,
			PolicyVersion: policyVersion, Decision: "authorized", Reason: "reply_scope_verified", DeliveryStatus: "generated",
		}
		if outbound.IsGroup {
			decision.GrantID = replyMetadataNumber(outbound.Extra, "reply_authorization_grant_id")
			decision.GrantVersion = replyMetadataNumber(outbound.Extra, "reply_authorization_grant_version")
		}
		if key := replyMetadataString(outbound.Extra, "reply_authorization_clarification_key"); key != "" {
			decision.ClarificationKey = &key
		}
		return tx.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "tenant_id"}, {Name: "outbound_hub_id"}}, DoNothing: true}).Create(&decision).Error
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
		Where("tenant_id = ? AND platform = ? AND account_id = ? AND conversation_id = ? AND msg_id = ? AND direction = 'inbound' AND deleted_at IS NULL AND recalled_at IS NULL", outbound.TenantID, outbound.Platform, outbound.AccountID, outbound.ConversationID, outbound.Extra["source_message_id"]).
		First(&source).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &source, nil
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
		if current.Platform != outbound.Platform || current.AccountID != outbound.AccountID || current.GroupID != outbound.GroupID || current.IsGroup != outbound.IsGroup || !replyMetadataTrue(current.Extra, "reply_authorization_checked") {
			return ErrReplyAuthorizationUnavailable
		}
		accountID := replyMetadataNumber(current.Extra, "reply_authorization_account_id")
		agentID := replyMetadataNumber(current.Extra, "reply_authorization_agent_id")
		policyVersion := replyMetadataNumber(current.Extra, "reply_authorization_policy_version")
		if accountID == 0 || agentID == 0 || policyVersion == 0 {
			return ErrReplyAuthorizationUnavailable
		}
		var policy model.AgentQualityPolicy
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("tenant_id = ? AND account_id = ? AND platform = ? AND agent_id = ? AND module = 'reply' AND mode = 'enforce' AND is_current AND version = ?", tid, accountID, current.Platform, agentID, policyVersion).First(&policy).Error; err != nil {
			return err
		}
		var account model.ChannelAccount
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("tenant_id = ? AND id = ? AND status = 1 AND auto_reply_agent_id = ?", tid, accountID, agentID).First(&account).Error; err != nil {
			return err
		}
		if current.IsGroup && !account.GroupReplyEnabled || !current.IsGroup && !account.PrivateReplyEnabled {
			return ErrReplyAuthorizationUnavailable
		}
		var channel model.Channel
		if err := tx.Where("id = ? AND (tenant_id = ? OR tenant_id = 0)", account.ChannelID, tid).Order("tenant_id DESC").First(&channel).Error; err != nil {
			return err
		}
		if channel.Code != current.Platform || !channel.Enabled {
			return ErrReplyAuthorizationUnavailable
		}
		var scope model.ReplyMessageScope
		if err := tx.Model(&model.ReplyMessageBatch{}).
			Select("reply_message_scopes.*").
			Joins("JOIN reply_message_scopes ON reply_message_scopes.tenant_id = reply_message_batches.tenant_id AND reply_message_scopes.scope_id = reply_message_batches.scope_id").
			Joins("JOIN reply_message_receipts ON reply_message_receipts.tenant_id = reply_message_scopes.tenant_id AND reply_message_receipts.scope_id = reply_message_scopes.scope_id AND reply_message_receipts.hub_id = (SELECT id FROM message_hub WHERE tenant_id = ? AND platform = ? AND account_id = ? AND conversation_id = ? AND msg_id = ? AND direction = 'inbound' LIMIT 1)", tid, current.Platform, current.AccountID, current.ConversationID, current.Extra["source_message_id"]).
			Where("reply_message_batches.tenant_id = ? AND reply_message_batches.batch_id = ? AND reply_message_batches.status = 'completed' AND reply_message_batches.lease_token = ''", tid, current.Extra["reply_message_batch_id"]).
			Limit(1).Scan(&scope).Error; err != nil {
			return err
		}
		if scope.CanonicalAccountID != accountID || scope.Platform != current.Platform || scope.AccountID != current.AccountID || scope.IsGroup != current.IsGroup || scope.ConversationID != map[bool]string{true: current.GroupID, false: current.ConversationID}[current.IsGroup] {
			return ErrReplyAuthorizationUnavailable
		}
		var source model.MessageHub
		if err := tx.Where("tenant_id = ? AND platform = ? AND account_id = ? AND conversation_id = ? AND msg_id = ? AND direction = 'inbound' AND is_group = ? AND (NOT is_group OR group_id = ?) AND sender_id = ? AND deleted_at IS NULL AND recalled_at IS NULL", tid, current.Platform, current.AccountID, current.ConversationID, current.Extra["source_message_id"], current.IsGroup, current.GroupID, current.ReceiverID).First(&source).Error; err != nil {
			return err
		}
		var grantID, grantVersion uint
		if current.IsGroup {
			grantID = replyMetadataNumber(current.Extra, "reply_authorization_grant_id")
			grantVersion = replyMetadataNumber(current.Extra, "reply_authorization_grant_version")
			if grantID == 0 || grantVersion == 0 {
				return ErrReplyAuthorizationUnavailable
			}
			var grant model.ReplyGroupGrant
			if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("tenant_id = ? AND id = ? AND account_id = ? AND platform = ? AND agent_id = ? AND group_id = ? AND version = ? AND revoked_at IS NULL", tid, grantID, accountID, current.Platform, agentID, current.GroupID, grantVersion).First(&grant).Error; err != nil {
				return err
			}
		}
		decision := model.ReplyDispatchDecision{TenantID: tid, OutboundHubID: current.ID, SourceHubID: source.ID, AccountID: accountID, Platform: current.Platform, GroupID: current.GroupID, GrantID: grantID, GrantVersion: grantVersion, PolicyVersion: policy.Version, AgentID: agentID, Decision: "authorized", Reason: "reply_scope_verified", DeliveryStatus: "generated"}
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
	return query.Model(&model.ReplyDispatchDecision{}).Where("tenant_id = ? AND outbound_hub_id = ? AND decision = 'handed_off' AND delivery_status <> 'unknown'", tid, outboundHubID).Update("delivery_status", status).Error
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
