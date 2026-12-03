package repository

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"hivemtk-user/internal/model"
	_db "hivemtk-user/internal/pkg/db"
	"hivemtk-user/internal/pkg/edition"
	"hivemtk-user/internal/pkg/tenant"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var ErrPlatformAccountIdentity = errors.New("platform account identity is not verified")

type PlatformChannelAccountRepository interface {
	Resolve(ctx context.Context, platform, accountRef string) (*model.ChannelAccount, error)
	Synchronize(ctx context.Context) error
}

type platformChannelAccountRepo struct{ db *gorm.DB }

type platformAccountSource struct {
	table      string
	nameColumn string
}

var platformAccountSources = map[string]platformAccountSource{
	"qq":       {"qq_accounts", "account_name"},
	"feishu":   {"feishu_accounts", "account_name"},
	"telegram": {"telegram_accounts", "account_name"},
	"whatsapp": {"whatsapp_cloud_accounts", "account_name"},
	"wecom":    {"wecom_accounts", "corp_id"},
	"wechat":   {"wechat_accounts", "app_id"},
	"dingtalk": {"dingtalk_app_accounts", "account_name"},
	"wecomcs":  {"wecom_cs_accounts", "account_name"},
	"onebot":   {"onebot_accounts", "account_name"},
	"slack":    {"slack_accounts", "account_name"},
	"wecombot": {"wecombot_accounts", "account_name"},
	"custom":   {"custom_accounts", "account_name"},
}

func NewPlatformChannelAccountRepository() PlatformChannelAccountRepository {
	return NewPlatformChannelAccountRepositoryWithDB(_db.GetDB())
}

func NewPlatformChannelAccountRepositoryWithDB(db *gorm.DB) PlatformChannelAccountRepository {
	return &platformChannelAccountRepo{db: db}
}

func platformAccountTenant(ctx context.Context) (uint, error) {
	tid, ok := tenant.FromContext(ctx)
	if !ok || tid == 0 || tenant.IsSystemScope(ctx) {
		return 0, ErrPlatformAccountIdentity
	}
	return tid, nil
}

func (r *platformChannelAccountRepo) Resolve(ctx context.Context, platform, accountRef string) (*model.ChannelAccount, error) {
	tid, err := platformAccountTenant(ctx)
	if err != nil {
		return nil, err
	}
	platform = strings.ToLower(strings.TrimSpace(platform))
	source, ok := platformAccountSources[platform]
	id, parseErr := strconv.ParseUint(strings.TrimSpace(accountRef), 10, 64)
	if !ok || parseErr != nil || id == 0 || uint64(uint(id)) != id {
		return nil, ErrPlatformAccountIdentity
	}
	if r == nil || r.db == nil {
		return nil, ErrChannelStoreUnavailable
	}
	if edition.IsDomesticChannel(platform) && !edition.AllowsContext(ctx, edition.FeatureDomesticChannels) {
		return nil, ErrChannelAccountChannelUnavailable
	}
	var account model.ChannelAccount
	err = r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var external struct {
			ID       uint
			TenantID uint
			Name     string
			Status   string
		}
		if err := tx.Table(source.table).Select("id", "tenant_id", source.nameColumn+" AS name", "status").
			Where("tenant_id = ? AND id = ?", tid, id).
			Clauses(clause.Locking{Strength: "UPDATE"}).Take(&external).Error; err != nil {
			return fmt.Errorf("%w: %v", ErrPlatformAccountIdentity, err)
		}
		if external.ID != uint(id) || external.TenantID != tid {
			return ErrPlatformAccountIdentity
		}
		var ch model.Channel
		system := tenant.WithSystemScope(ctx)
		if err := tx.WithContext(system).Where("code = ? AND tenant_id IN ?", platform, []uint{0, tid}).Take(&ch).Error; err != nil {
			return err
		}
		if !ch.Enabled {
			return ErrChannelAccountChannelUnavailable
		}
		var mapping model.PlatformChannelAccount
		err := tx.Where("tenant_id = ? AND platform = ? AND platform_account_id = ?", tid, platform, id).Take(&mapping).Error
		if err == nil {
			if err := tx.Where("tenant_id = ? AND id = ? AND channel_id = ?", tid, mapping.ChannelAccountID, ch.ID).Take(&account).Error; err != nil {
				return fmt.Errorf("%w: %v", ErrPlatformAccountIdentity, err)
			}
		} else if errors.Is(err, gorm.ErrRecordNotFound) {
			name := strings.TrimSpace(external.Name)
			if name == "" {
				name = platform + " " + strconv.FormatUint(id, 10)
			}
			account = model.ChannelAccount{
				TenantID: tid, ChannelID: ch.ID, Name: name, Status: 1, Type: "dm",
				IdentifyCode: "cid_" + strings.ReplaceAll(uuid.NewString(), "-", ""), DataScope: "{}",
				GroupReplyMessageThreshold: 20, PrivateReplyMessageThreshold: 2,
				GroupLeadMessageThreshold: 20, PrivateLeadMessageThreshold: 2,
			}
			if err := tx.Create(&account).Error; err != nil {
				return err
			}
			mapping = model.PlatformChannelAccount{TenantID: tid, Platform: platform, PlatformAccountID: uint(id), ChannelAccountID: account.ID}
			if err := tx.Create(&mapping).Error; err != nil {
				return err
			}
		} else {
			return err
		}
		if external.Status != "1" && external.Status != "active" {
			account.Status = 0
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &account, nil
}

func (r *platformChannelAccountRepo) Synchronize(ctx context.Context) error {
	tid, err := platformAccountTenant(ctx)
	if err != nil {
		return err
	}
	if r == nil || r.db == nil {
		return ErrChannelStoreUnavailable
	}
	for platform, source := range platformAccountSources {
		if edition.IsDomesticChannel(platform) && !edition.AllowsContext(ctx, edition.FeatureDomesticChannels) {
			continue
		}
		if !r.db.WithContext(ctx).Migrator().HasTable(source.table) {
			continue
		}
		var channelCount int64
		if err := r.db.WithContext(tenant.WithSystemScope(ctx)).Model(&model.Channel{}).
			Where("code = ? AND tenant_id IN ? AND enabled = ?", platform, []uint{0, tid}, true).Count(&channelCount).Error; err != nil {
			return err
		}
		if channelCount != 1 {
			continue
		}
		var after uint
		for {
			var ids []uint
			mapped := r.db.WithContext(ctx).Model(&model.PlatformChannelAccount{}).
				Select("platform_account_id").Where("tenant_id = ? AND platform = ?", tid, platform)
			if err := r.db.WithContext(ctx).Table(source.table).Where("tenant_id = ? AND id > ?", tid, after).
				Where("id NOT IN (?)", mapped).Order("id ASC").Limit(100).Pluck("id", &ids).Error; err != nil {
				return err
			}
			for _, id := range ids {
				if _, err := r.Resolve(ctx, platform, strconv.FormatUint(uint64(id), 10)); err != nil {
					return err
				}
				after = id
			}
			if len(ids) < 100 {
				break
			}
		}
	}
	return nil
}
