package repository

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/channelgroup"
	_db "hivemtk-user/internal/pkg/db"
	"hivemtk-user/internal/pkg/edition"
	"hivemtk-user/internal/pkg/tenant"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var ErrPlatformAccountIdentity = errors.New("platform account identity is not verified")

// ErrPlatformAccountUnmapped 渠道账号没有对应的平台账号行（未迁移或已解除关联）。
//
// 与 ErrPlatformAccountIdentity 分开：后者是「身份校验失败」，本错是「这份映射不存在」，
// 调用方据此决定是 fallback 还是 fail-closed。
var ErrPlatformAccountUnmapped = errors.New("渠道账号未关联平台账号")

type PlatformChannelAccountRepository interface {
	Resolve(ctx context.Context, platform, accountRef string) (*model.ChannelAccount, error)
	Synchronize(ctx context.Context) error
	// PlatformAccountIDFor 把渠道账号 ID 换算成平台表主键。
	//
	// webhook 回调的 path/query 里那段 account_id 是**平台表主键**（取凭据用它），
	// 而识别码解析出来的是 channel_accounts.id，两者不是同一个数字。
	// 所有「识别码 → 取凭据」的调用方都必须经本方法换算，不能直接用。
	// 未命中返回 ErrPlatformAccountUnmapped，让调用方显式失败而不是猜一个同号账号。
	PlatformAccountIDFor(ctx context.Context, platform string, channelAccountID uint) (uint, error)
	// ChannelAccountIDFor 反向：平台账号 → 渠道账号（删除/重建关联时用）。
	ChannelAccountIDFor(ctx context.Context, platform string, platformAccountID uint) (uint, error)
	// EnsureMapping 幂等写入 (platform, platform_account_id) → channel_account_id。
	// 冲突时以入参 channelAccountID 为准（重新关联），不产生第二行。
	EnsureMapping(ctx context.Context, tenantID uint, platform string, platformAccountID, channelAccountID uint) error
	// DeleteMapping 删除某平台账号的映射行（平台账号删除时级联清理）。
	DeleteMapping(ctx context.Context, tenantID uint, platform string, platformAccountID uint) error
	ListMappings(ctx context.Context, platform string) ([]model.PlatformChannelAccount, error)
	ChannelAccountMapped(ctx context.Context, channelAccountID uint) (bool, error)
}

type platformChannelAccountRepo struct{ db *gorm.DB }

type platformAccountSource struct {
	table      string
	nameColumn string
	groupCode  string
}

var platformAccountSources = map[string]platformAccountSource{
	"qq":       {"adapter_accounts", "account_name", "sagex"},
	"feishu":   {"adapter_accounts", "account_name", "feishu"},
	"telegram": {"adapter_accounts", "account_name", "telegram"},
	"whatsapp": {"adapter_accounts", "account_name", "whatsapp"},
	"wecom":    {"adapter_accounts", "account_name", "wecom"},
	"wechat":   {"adapter_accounts", "account_name", "wechat_official"},
	"dingtalk": {"adapter_accounts", "account_name", "dingtalk"},
	"wecomcs":  {"adapter_accounts", "account_name", "wecomcs"},
	"onebot":   {"adapter_accounts", "account_name", "onebot"},
	"slack":    {"adapter_accounts", "account_name", "slack"},
	"wecombot": {"adapter_accounts", "account_name", "wecombot"},
	"custom":   {"adapter_accounts", "account_name", "custom"},
}

func resolvePlatformAccountSource(platform string) (string, string, platformAccountSource, bool) {
	normalized := strings.ToLower(strings.TrimSpace(platform))
	if source, ok := platformAccountSources[normalized]; ok {
		return normalized, source.groupCode, source, true
	}
	for sourceCode, source := range platformAccountSources {
		if channelgroup.LegacyChannelGroupCode(sourceCode) == normalized {
			return sourceCode, normalized, source, true
		}
	}
	return "", "", platformAccountSource{}, false
}

func platformAccountGroupCode(platform string) string {
	normalized := strings.ToLower(strings.TrimSpace(platform))
	if source, ok := platformAccountSources[normalized]; ok {
		return source.groupCode
	}
	return normalized
}

func parseChannelGroupStateEnabled(value string) bool {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "", "1", "true":
		return true
	case "0", "false":
		return false
	default:
		return false
	}
}

func platformAccountGroupEnabled(ctx context.Context, tx *gorm.DB, tenantID uint, groupCode string) (bool, error) {
	groupCode = channelgroup.Normalize(groupCode)
	if groupCode == "" {
		return false, nil
	}
	scoped := tx.WithContext(tenant.WithSystemScope(ctx))
	globalEnabled := channelgroup.KnownGroupCode(groupCode)
	if scoped.Migrator().HasTable(&model.ChannelGroup{}) {
		var group model.ChannelGroup
		if err := scoped.Where("code = ?", groupCode).Limit(1).Find(&group).Error; err != nil {
			return false, err
		}
		if group.ID != 0 {
			globalEnabled = group.Enabled
		}
	}
	if !globalEnabled {
		return false, nil
	}
	if tenantID == 0 || tenant.IsSystemScope(ctx) {
		return true, nil
	}
	if !scoped.Migrator().HasTable(&model.SystemConfigKV{}) {
		return true, nil
	}
	var state model.SystemConfigKV
	err := scoped.Where("tenant_id = ? AND key = ?", tenantID, ChannelGroupEnabledKey(groupCode)).Take(&state).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return true, nil
	}
	if err != nil {
		return false, err
	}
	return parseChannelGroupStateEnabled(state.Value), nil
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
	sourceCode, groupCode, source, ok := resolvePlatformAccountSource(platform)
	id, parseErr := strconv.ParseUint(strings.TrimSpace(accountRef), 10, 64)
	if !ok || parseErr != nil || id == 0 || uint64(uint(id)) != id {
		return nil, ErrPlatformAccountIdentity
	}
	if r == nil || r.db == nil {
		return nil, ErrChannelStoreUnavailable
	}
	if edition.IsDomesticChannel(sourceCode) && !edition.AllowsContext(ctx, edition.FeatureDomesticChannels) {
		return nil, ErrChannelAccountChannelUnavailable
	}
	var account model.ChannelAccount
	err = r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var external struct {
			ID       uint
			TenantID uint
			Name     string
			Status   int
		}
		nameExpr := "account_name"
		if source.nameColumn != "" && source.nameColumn != "account_name" {
			nameExpr = source.nameColumn
		}
		if err := tx.Table(source.table).Select("id", "tenant_id", "COALESCE(NULLIF("+nameExpr+", ''), config->>'corp_id', config->>'app_id', '') AS name", "status").
			Where("tenant_id = ? AND group_code = ? AND id = ?", tid, source.groupCode, id).
			Clauses(clause.Locking{Strength: "UPDATE"}).Take(&external).Error; err != nil {
			return fmt.Errorf("%w: %v", ErrPlatformAccountIdentity, err)
		}
		if external.ID != uint(id) || external.TenantID != tid {
			return ErrPlatformAccountIdentity
		}
		enabled, err := platformAccountGroupEnabled(ctx, tx, tid, groupCode)
		if err != nil {
			return err
		}
		if !enabled {
			return ErrChannelAccountChannelUnavailable
		}
		var mapping model.PlatformChannelAccount
		mappingErr := tx.Where("tenant_id = ? AND group_code = ? AND platform_account_id = ?", tid, groupCode, id).Take(&mapping).Error
		if mappingErr != nil && !errors.Is(mappingErr, gorm.ErrRecordNotFound) {
			return mappingErr
		}
		if mappingErr == nil {
			accountErr := tx.Where("tenant_id = ? AND id = ? AND group_code = ?", tid, mapping.ChannelAccountID, groupCode).Take(&account).Error
			if accountErr == nil {
				if external.Status != 1 {
					account.Status = 0
				}
				return nil
			}
			if !errors.Is(accountErr, gorm.ErrRecordNotFound) {
				return accountErr
			}
		}
		name := strings.TrimSpace(external.Name)
		if name == "" {
			name = platform + " " + strconv.FormatUint(id, 10)
		}
		account = model.ChannelAccount{
			TenantID: tid, GroupCode: groupCode, Name: name, Status: 1, Type: "dm",
			IdentifyCode: "cid_" + strings.ReplaceAll(uuid.NewString(), "-", ""), DataScope: "{}",
			GroupReplyMessageThreshold: 20, PrivateReplyMessageThreshold: 2,
			GroupLeadMessageThreshold: 20, PrivateLeadMessageThreshold: 2,
		}
		if err := tx.Create(&account).Error; err != nil {
			return err
		}
		mapping = model.PlatformChannelAccount{TenantID: tid, GroupCode: groupCode, PlatformAccountID: uint(id), ChannelAccountID: account.ID}
		if err := tx.Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "tenant_id"}, {Name: "group_code"}, {Name: "platform_account_id"}},
			DoUpdates: clause.AssignmentColumns([]string{"channel_account_id"}),
		}).Create(&mapping).Error; err != nil {
			return err
		}
		if external.Status != 1 {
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
		groupCode := source.groupCode
		enabled, err := platformAccountGroupEnabled(ctx, r.db, tid, groupCode)
		if err != nil {
			return err
		}
		if !enabled {
			continue
		}
		if err := r.db.WithContext(ctx).
			Where("tenant_id = ? AND group_code = ?", tid, groupCode).
			Where("NOT EXISTS (SELECT 1 FROM channel_accounts ca WHERE ca.tenant_id = platform_channel_accounts.tenant_id AND ca.id = platform_channel_accounts.channel_account_id AND ca.group_code = ?)", groupCode).
			Delete(&model.PlatformChannelAccount{}).Error; err != nil {
			return err
		}
		var after uint
		for {
			var ids []uint
			mapped := r.db.WithContext(ctx).Model(&model.PlatformChannelAccount{}).
				Select("platform_account_id").Where("tenant_id = ? AND group_code = ?", tid, groupCode)
			if err := r.db.WithContext(ctx).Table(source.table).Where("tenant_id = ? AND group_code = ? AND id > ?", tid, groupCode, after).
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

// PlatformAccountIDFor 把 channel_accounts.id 换算成平台表主键。
//
// 没有映射行时返回 ErrPlatformAccountUnmapped：这不是「数据暂时不可用」，
// 而是「这份关联从未建立」。调用方必须显式失败，不能拿同号账号顶替 ——
// 历史上 webhook 直接拿 channel_accounts.id 查平台表，ID 恰好相等才跑通，
// 一旦错位就会用 A 的密钥验 B 的回调。
func (r *platformChannelAccountRepo) PlatformAccountIDFor(ctx context.Context, platform string, channelAccountID uint) (uint, error) {
	if r == nil || r.db == nil {
		return 0, ErrChannelStoreUnavailable
	}
	platform = platformAccountGroupCode(platform)
	if platform == "" || channelAccountID == 0 {
		return 0, ErrPlatformAccountUnmapped
	}
	tid, err := platformAccountTenant(ctx)
	if err != nil {
		return 0, err
	}
	if !r.db.WithContext(ctx).Migrator().HasTable(&model.PlatformChannelAccount{}) {
		return 0, ErrPlatformAccountUnmapped
	}
	var mapping model.PlatformChannelAccount
	if err := r.db.WithContext(ctx).
		Where("tenant_id = ? AND group_code = ? AND channel_account_id = ?", tid, platform, channelAccountID).
		Take(&mapping).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return 0, ErrPlatformAccountUnmapped
		}
		return 0, err
	}
	if mapping.PlatformAccountID == 0 {
		return 0, ErrPlatformAccountUnmapped
	}
	return mapping.PlatformAccountID, nil
}

// ChannelAccountIDFor 反向换算：平台表主键 → channel_accounts.id。
//
// 删除平台账号、重建关联、以及「这个平台账号对应哪行运营身份」的展示都走这里。
// 未命中同样返回 ErrPlatformAccountUnmapped，不猜。
func (r *platformChannelAccountRepo) ChannelAccountIDFor(ctx context.Context, platform string, platformAccountID uint) (uint, error) {
	if r == nil || r.db == nil {
		return 0, ErrChannelStoreUnavailable
	}
	platform = platformAccountGroupCode(platform)
	if platform == "" || platformAccountID == 0 {
		return 0, ErrPlatformAccountUnmapped
	}
	tid, err := platformAccountTenant(ctx)
	if err != nil {
		return 0, err
	}
	if !r.db.WithContext(ctx).Migrator().HasTable(&model.PlatformChannelAccount{}) {
		return 0, ErrPlatformAccountUnmapped
	}
	var mapping model.PlatformChannelAccount
	if err := r.db.WithContext(ctx).
		Where("tenant_id = ? AND group_code = ? AND platform_account_id = ?", tid, platform, platformAccountID).
		Take(&mapping).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return 0, ErrPlatformAccountUnmapped
		}
		return 0, err
	}
	if mapping.ChannelAccountID == 0 {
		return 0, ErrPlatformAccountUnmapped
	}
	return mapping.ChannelAccountID, nil
}

// EnsureMapping 幂等写入映射。同一 (platform, platform_account_id) 重新关联到
// 另一个渠道账号时覆盖 channel_account_id，不产生第二行（表上已有唯一索引）。
func (r *platformChannelAccountRepo) EnsureMapping(ctx context.Context, tenantID uint, platform string, platformAccountID, channelAccountID uint) error {
	if r == nil || r.db == nil {
		return ErrChannelStoreUnavailable
	}
	platform = platformAccountGroupCode(platform)
	if tenantID == 0 || platform == "" || platformAccountID == 0 || channelAccountID == 0 {
		return ErrPlatformAccountIdentity
	}
	row := model.PlatformChannelAccount{
		TenantID: tenantID, GroupCode: platform,
		PlatformAccountID: platformAccountID, ChannelAccountID: channelAccountID,
	}
	return r.db.WithContext(ctx).Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "tenant_id"}, {Name: "group_code"}, {Name: "platform_account_id"}},
		DoUpdates: clause.AssignmentColumns([]string{"channel_account_id"}),
	}).Create(&row).Error
}

// DeleteMapping 删除某平台账号的映射行。平台账号被删除后，映射必须一起消失，
// 否则下一次同号新账号会「继承」旧的渠道账号身份（识别码、智能体绑定全错）。
func (r *platformChannelAccountRepo) DeleteMapping(ctx context.Context, tenantID uint, platform string, platformAccountID uint) error {
	if r == nil || r.db == nil {
		return ErrChannelStoreUnavailable
	}
	platform = platformAccountGroupCode(platform)
	if tenantID == 0 || platform == "" || platformAccountID == 0 {
		return ErrPlatformAccountIdentity
	}
	return r.db.WithContext(ctx).
		Where("tenant_id = ? AND group_code = ? AND platform_account_id = ?", tenantID, platform, platformAccountID).
		Delete(&model.PlatformChannelAccount{}).Error
}

func (r *platformChannelAccountRepo) ListMappings(ctx context.Context, platform string) ([]model.PlatformChannelAccount, error) {
	if r == nil || r.db == nil {
		return nil, ErrChannelStoreUnavailable
	}
	platform = platformAccountGroupCode(platform)
	if platform == "" {
		return nil, ErrPlatformAccountIdentity
	}
	tid, err := platformAccountTenant(ctx)
	if err != nil {
		return nil, err
	}
	if !r.db.WithContext(ctx).Migrator().HasTable(&model.PlatformChannelAccount{}) {
		return nil, nil
	}
	var mappings []model.PlatformChannelAccount
	err = r.db.WithContext(ctx).Where("tenant_id = ? AND group_code = ?", tid, platform).Find(&mappings).Error
	return mappings, err
}

func (r *platformChannelAccountRepo) ChannelAccountMapped(ctx context.Context, channelAccountID uint) (bool, error) {
	if r == nil || r.db == nil {
		return false, ErrChannelStoreUnavailable
	}
	if channelAccountID == 0 {
		return false, nil
	}
	tid, err := platformAccountTenant(ctx)
	if err != nil {
		return false, err
	}
	if !r.db.WithContext(ctx).Migrator().HasTable(&model.PlatformChannelAccount{}) {
		return false, nil
	}
	var count int64
	if err := r.db.WithContext(ctx).Model(&model.PlatformChannelAccount{}).
		Where("tenant_id = ? AND channel_account_id = ?", tid, channelAccountID).
		Count(&count).Error; err != nil {
		return false, err
	}
	return count > 0, nil
}
