package repository

import (
	"context"
	"errors"
	"strconv"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var ErrAgentQualityAccount = errors.New("账号或渠道不可用")

type AgentQualityPolicyRepository struct {
	db *gorm.DB
}

func NewAgentQualityPolicyRepository(db *gorm.DB) *AgentQualityPolicyRepository {
	return &AgentQualityPolicyRepository{db: db}
}

type AgentQualityPolicyScope struct {
	Account model.ChannelAccount
	Channel model.Channel
	Current model.AgentQualityPolicy
}

func qualityAccount(tx *gorm.DB, tenantID, accountID uint, lock string) (model.ChannelAccount, error) {
	var account model.ChannelAccount
	if lock != "" {
		tx = tx.Clauses(clause.Locking{Strength: lock})
	}
	result := tx.Where("tenant_id = ? AND id = ?", tenantID, accountID).Limit(1).Find(&account)
	if result.Error != nil {
		return account, result.Error
	}
	if result.RowsAffected != 1 {
		return account, ErrAgentQualityAccount
	}
	return account, nil
}

func (r *AgentQualityPolicyRepository) load(ctx context.Context, accountID uint, module, lock string) (AgentQualityPolicyScope, error) {
	var scope AgentQualityPolicyScope
	tenantID, ok := tenant.FromContext(ctx)
	if !ok || tenantID == 0 || tenant.IsSystemScope(ctx) || accountID == 0 || r == nil || r.db == nil {
		return scope, ErrAgentQualityAccount
	}
	tx := r.db.WithContext(ctx)
	account, err := qualityAccount(tx, tenantID, accountID, lock)
	if err != nil {
		return scope, err
	}
	channel, err := loadQualityChannel(tx, ctx, tenantID, account.ChannelID)
	if err != nil {
		return scope, err
	}
	if channel == nil || !channel.Enabled || channel.Code == "" {
		return scope, ErrAgentQualityAccount
	}
	scope.Account, scope.Channel = account, *channel
	err = tx.Where("tenant_id = ? AND account_id = ? AND module = ? AND is_current", tenantID, accountID, module).Limit(1).Find(&scope.Current).Error
	return scope, err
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

func (r *AgentQualityPolicyRepository) Get(ctx context.Context, accountID uint, module string) (AgentQualityPolicyScope, error) {
	return r.load(ctx, accountID, module, "")
}

func (r *AgentQualityPolicyRepository) CutoverBlockers(ctx context.Context, accountID uint, module string) ([]string, error) {
	scope, err := r.load(ctx, accountID, module, "")
	if err != nil {
		return nil, err
	}
	tid := scope.Account.TenantID
	now := time.Now()
	var blockers []string
	switch module {
	case "lead":
		var activeScopes int64
		if err := r.db.WithContext(ctx).Model(&model.LeadAnalysisScope{}).
			Where("tenant_id = ? AND canonical_account_id = ? AND module = ? AND active_cycle_id <> ''", tid, accountID, "lead").
			Count(&activeScopes).Error; err != nil {
			return nil, err
		}
		if activeScopes > 0 {
			blockers = append(blockers, "lead_active_cycles="+strconv.FormatInt(activeScopes, 10))
		}
	case "profile":
		refs := []string{strconv.FormatUint(uint64(accountID), 10)}
		if value := scope.Account.IdentifyCode; value != "" {
			refs = append(refs, value)
		}
		if value := scope.Account.Name; value != "" {
			refs = append(refs, value)
		}
		var processing int64
		if err := r.db.WithContext(ctx).Model(&model.ProfileBatch{}).
			Where("tenant_id = ? AND platform = ? AND account_ref IN ? AND status = ? AND lease_until IS NOT NULL AND lease_until > ?",
				tid, scope.Channel.Code, refs, model.ProfileBatchStatusProcessing, now).
			Count(&processing).Error; err != nil {
			return nil, err
		}
		if processing > 0 {
			blockers = append(blockers, "profile_processing_batches="+strconv.FormatInt(processing, 10))
		}
	case "reply":
		var active int64
		if err := r.db.WithContext(ctx).Model(&model.ReplyMessageScope{}).
			Where("tenant_id = ? AND canonical_account_id = ? AND active_batch_id <> ''", tid, accountID).
			Count(&active).Error; err != nil {
			return nil, err
		}
		if active > 0 {
			blockers = append(blockers, "reply_active_batches="+strconv.FormatInt(active, 10))
		}
	}
	return blockers, nil
}

func (r *AgentQualityPolicyRepository) Revise(ctx context.Context, accountID uint, module string, revise func(AgentQualityPolicyScope) (model.AgentQualityPolicy, bool, error)) (model.AgentQualityPolicy, error) {
	var saved model.AgentQualityPolicy
	if r == nil || r.db == nil || revise == nil {
		return saved, ErrAgentQualityAccount
	}
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		scope, err := NewAgentQualityPolicyRepository(tx).load(ctx, accountID, module, "UPDATE")
		if err != nil {
			return err
		}
		next, watermark, err := revise(scope)
		if err != nil {
			return err
		}
		if next.TenantID != scope.Account.TenantID || next.AccountID != accountID || next.Module != module || next.Version != scope.Current.Version+1 {
			return ErrAgentQualityAccount
		}
		if watermark {
			var boundary struct {
				CutoverAt time.Time
				MaxHubID  uint
			}
			if err := tx.Model(&model.MessageHub{}).Select("clock_timestamp() AS cutover_at, COALESCE(MAX(id), 0) AS max_hub_id").Where("tenant_id = ?", next.TenantID).Scan(&boundary).Error; err != nil {
				return err
			}
			next.CutoverAt, next.MaxHubID = &boundary.CutoverAt, boundary.MaxHubID
		}
		if scope.Current.ID != 0 {
			retire := tx.Model(&model.AgentQualityPolicy{}).Where("tenant_id = ? AND id = ? AND is_current", next.TenantID, scope.Current.ID).Update("is_current", false)
			if retire.Error != nil {
				return retire.Error
			}
			if retire.RowsAffected != 1 {
				return ErrAgentQualityAccount
			}
		}
		if err := tx.Create(&next).Error; err != nil {
			return err
		}
		saved = next
		return nil
	})
	return saved, err
}
