package repository

import (
	"context"
	"errors"
	"strings"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/channelgroup"
	_db "hivemtk-user/internal/pkg/db"
	"hivemtk-user/internal/pkg/edition"
	"hivemtk-user/internal/pkg/tenant"

	"gorm.io/gorm"
)

var ErrAmbiguousIdentifyCode = errors.New("识别码命中多条渠道账号，拒绝解析")

var ErrChannelAccountChannelUnavailable = errors.New("渠道账号引用的渠道不存在或不可用")

type ChannelAccountRepository interface {
	Available() bool
	Create(ctx context.Context, acc *model.ChannelAccount) error
	GetByID(ctx context.Context, tenantID, id uint) (*model.ChannelAccount, error)
	List(ctx context.Context, opts ChannelAccountListOptions) ([]model.ChannelAccount, error)
	GetByIDs(ctx context.Context, tenantID uint, ids []uint) ([]model.ChannelAccount, error)
	GetByIdentifyCode(ctx context.Context, code string) (*model.ChannelAccount, error)
	ValidIdentifyCodes(ctx context.Context) ([]string, error)
	Update(ctx context.Context, tenantID, id uint, updates map[string]any) error
	Delete(ctx context.Context, tenantID, id uint) error
	DeleteByChannel(ctx context.Context, tenantID, channelID uint) error
	SetIdentifyCodeByChannel(ctx context.Context, tenantID, channelID uint, code string) error
}

type ChannelAccountListOptions struct {
	TenantID  uint
	ChannelID uint
	GroupCode string
	Status    *int
	Keyword   string
	IDs       []uint
	Limit     int
	Offset    int
}

type channelAccountRepo struct {
	db *gorm.DB
}

func NewChannelAccountRepository() ChannelAccountRepository {
	return &channelAccountRepo{db: _db.GetDB()}
}

func NewChannelAccountRepositoryWithDB(gormDB *gorm.DB) ChannelAccountRepository {
	return &channelAccountRepo{db: gormDB}
}

func (r *channelAccountRepo) Available() bool { return r != nil && r.db != nil }

func NewChatChannelRepositoryForAccounts(accounts ChannelAccountRepository) *ChatChannelRepository {
	accountStore, ok := accounts.(*channelAccountRepo)
	if !ok || !accountStore.Available() {
		return nil
	}
	return NewChatChannelRepositoryWithDB(accountStore.db)
}

func hiddenDomesticGroupCodes() []string {
	seen := make(map[string]struct{})
	codes := make([]string, 0)
	for _, legacyCode := range edition.DomesticChannelCodes() {
		groupCode := channelgroup.LegacyChannelGroupCode(legacyCode)
		if _, ok := seen[groupCode]; ok {
			continue
		}
		seen[groupCode] = struct{}{}
		codes = append(codes, groupCode)
	}
	return codes
}

func applyChannelEditionGate(ctx context.Context, q *gorm.DB) *gorm.DB {
	if edition.AllowsContext(ctx, edition.FeatureDomesticChannels) {
		return q
	}
	return q.Where("(group_code = '' OR group_code NOT IN ?)", hiddenDomesticGroupCodes())
}

func channelGroupCodeByID(ctx context.Context, database *gorm.DB, tenantID, channelID uint) (string, error) {
	if channelID == 0 || database == nil {
		return "", nil
	}
	if !database.WithContext(tenant.WithSystemScope(ctx)).Migrator().HasTable(&model.Channel{}) {
		return "", nil
	}
	var channel model.Channel
	err := database.WithContext(tenant.WithSystemScope(ctx)).
		Where("id = ? AND tenant_id IN ?", channelID, []uint{0, tenantID}).
		Order("tenant_id DESC").Limit(1).Find(&channel).Error
	if err != nil {
		return "", err
	}
	if channel.ID == 0 {
		return "", nil
	}
	return channelgroup.LegacyChannelGroupCode(channel.Code), nil
}

func (r *channelAccountRepo) validateGroupForAccount(ctx context.Context, groupCode string) error {
	groupCode = strings.ToLower(strings.TrimSpace(groupCode))
	if groupCode == "" {
		return ErrChannelAccountChannelUnavailable
	}
	if !edition.AllowsContext(ctx, edition.FeatureDomesticChannels) {
		for _, hidden := range hiddenDomesticGroupCodes() {
			if groupCode == hidden {
				return ErrChannelAccountChannelUnavailable
			}
		}
	}
	if !dbFromCtx(ctx).Migrator().HasTable(&model.ChannelGroup{}) {
		return nil
	}
	var group model.ChannelGroup
	if err := dbFromCtx(ctx).WithContext(tenant.WithSystemScope(ctx)).
		Where("code = ?", groupCode).Limit(1).Find(&group).Error; err != nil {
		return err
	}
	if group.ID == 0 {
		if channelgroup.KnownGroupCode(groupCode) {
			return nil
		}
		return ErrChannelAccountChannelUnavailable
	}
	if !group.Enabled {
		return ErrChannelAccountChannelUnavailable
	}
	return nil
}

func accountChannelIsZero(value any) bool {
	switch id := value.(type) {
	case uint:
		return id == 0
	case uint64:
		return id == 0
	case int:
		return id == 0
	case int64:
		return id == 0
	default:
		return false
	}
}

func accountChannelID(value any) (uint, bool) {
	switch id := value.(type) {
	case uint:
		return id, id > 0
	case uint64:
		return uint(id), id > 0 && uint64(uint(id)) == id
	case int:
		return uint(id), id > 0 && uint64(id) <= uint64(^uint(0))
	case int64:
		return uint(id), id > 0 && uint64(id) <= uint64(^uint(0))
	default:
		return 0, false
	}
}

func (r *channelAccountRepo) Create(ctx context.Context, acc *model.ChannelAccount) error {
	if !r.Available() {
		return ErrChannelStoreUnavailable
	}
	if acc == nil {
		return errors.New("渠道账号为空")
	}
	if strings.TrimSpace(acc.GroupCode) == "" {
		return ErrChannelAccountChannelUnavailable
	}
	if err := r.validateGroupForAccount(ctx, acc.GroupCode); err != nil {
		return err
	}
	return dbFromCtx(ctx).Create(acc).Error
}

func (r *channelAccountRepo) GetByID(ctx context.Context, tenantID, id uint) (*model.ChannelAccount, error) {
	if !r.Available() {
		return nil, ErrChannelStoreUnavailable
	}
	var acc model.ChannelAccount
	err := applyChannelEditionGate(ctx, dbFromCtx(ctx).Model(&model.ChannelAccount{}).
		Where("tenant_id = ? AND id = ?", tenantID, id)).First(&acc).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &acc, nil
}

func (r *channelAccountRepo) List(ctx context.Context, opts ChannelAccountListOptions) ([]model.ChannelAccount, error) {
	if !r.Available() {
		return nil, ErrChannelStoreUnavailable
	}
	q := applyChannelEditionGate(ctx, dbFromCtx(ctx).Model(&model.ChannelAccount{}).
		Where("tenant_id = ?", opts.TenantID))
	if opts.ChannelID > 0 {
		groupCode, err := channelGroupCodeByID(ctx, r.db, opts.TenantID, opts.ChannelID)
		if err != nil {
			return nil, err
		}
		q = q.Where("group_code = ?", groupCode)
	}
	if opts.GroupCode != "" {
		q = q.Where("group_code = ?", opts.GroupCode)
	}
	if opts.Status != nil {
		q = q.Where("status = ?", *opts.Status)
	}
	if opts.Keyword != "" {
		q = q.Where("name ILIKE ? OR identify_code ILIKE ?", "%"+opts.Keyword+"%", "%"+opts.Keyword+"%")
	}
	if len(opts.IDs) > 0 {
		q = q.Where("id IN ?", opts.IDs)
	}
	if opts.Limit > 0 {
		q = q.Limit(opts.Limit)
	}
	if opts.Offset > 0 {
		q = q.Offset(opts.Offset)
	}
	var rows []model.ChannelAccount
	if err := q.Order("id ASC").Find(&rows).Error; err != nil {
		return nil, err
	}
	return rows, nil
}

func (r *channelAccountRepo) GetByIDs(ctx context.Context, tenantID uint, ids []uint) ([]model.ChannelAccount, error) {
	if !r.Available() {
		return nil, ErrChannelStoreUnavailable
	}
	if len(ids) == 0 {
		return nil, nil
	}
	var rows []model.ChannelAccount
	if err := applyChannelEditionGate(ctx, dbFromCtx(ctx).Model(&model.ChannelAccount{}).
		Where("tenant_id = ? AND id IN ?", tenantID, ids)).Find(&rows).Error; err != nil {
		return nil, err
	}
	return rows, nil
}

func (r *channelAccountRepo) GetByIdentifyCode(ctx context.Context, code string) (*model.ChannelAccount, error) {
	if !r.Available() {
		return nil, ErrChannelStoreUnavailable
	}
	if code == "" {
		return nil, nil
	}
	sysCtx := tenant.WithSystemScope(ctx)

	var byCode []model.ChannelAccount
	if err := applyChannelEditionGate(ctx, dbFromCtx(sysCtx).Model(&model.ChannelAccount{}).
		Where("identify_code = ?", code)).Limit(2).Find(&byCode).Error; err != nil {
		return nil, err
	}
	if len(byCode) > 1 {
		return nil, ErrAmbiguousIdentifyCode
	}
	if len(byCode) == 1 {
		return &byCode[0], nil
	}

	var byPrev []model.ChannelAccount
	if err := applyChannelEditionGate(ctx, dbFromCtx(sysCtx).Model(&model.ChannelAccount{}).
		Where("prev_code = ? AND prev_valid_until > ?", code, time.Now())).Limit(2).Find(&byPrev).Error; err != nil {
		return nil, err
	}
	if len(byPrev) > 1 {
		return nil, ErrAmbiguousIdentifyCode
	}
	if len(byPrev) == 1 {
		return &byPrev[0], nil
	}

	return nil, nil
}

func (r *channelAccountRepo) ValidIdentifyCodes(ctx context.Context) ([]string, error) {
	if !r.Available() {
		return nil, ErrChannelStoreUnavailable
	}
	sysCtx := tenant.WithSystemScope(ctx)
	now := time.Now()

	var accounts []model.ChannelAccount
	if err := r.db.WithContext(sysCtx).
		Where("identify_code <> '' OR (prev_code <> '' AND prev_valid_until > ?)", now).
		Find(&accounts).Error; err != nil {
		return nil, err
	}

	seen := make(map[string]bool, len(accounts)*2)
	out := make([]string, 0, len(accounts)*2)
	add := func(code string) {
		code = strings.TrimSpace(code)
		if code == "" || seen[code] {
			return
		}
		seen[code] = true
		out = append(out, code)
	}
	for i := range accounts {
		add(accounts[i].IdentifyCode)
		if accounts[i].PrevValidUntil != nil && now.Before(*accounts[i].PrevValidUntil) {
			add(accounts[i].PrevCode)
		}
	}
	return out, nil
}

func (r *channelAccountRepo) Update(ctx context.Context, tenantID, id uint, updates map[string]any) error {
	if !r.Available() {
		return ErrChannelStoreUnavailable
	}
	if len(updates) == 0 {
		return nil
	}
	if rawChannelID, ok := updates["channel_id"]; ok {
		channelID, valid := accountChannelID(rawChannelID)
		if !valid && !accountChannelIsZero(rawChannelID) {
			return ErrChannelAccountChannelUnavailable
		}
		delete(updates, "channel_id")
		if valid {
			groupCode, err := channelGroupCodeByID(ctx, r.db, tenantID, channelID)
			if err != nil {
				return err
			}
			if groupCode != "" {
				updates["group_code"] = groupCode
			}
		}
	}
	if rawGroupCode, ok := updates["group_code"]; ok {
		groupCode, _ := rawGroupCode.(string)
		if strings.TrimSpace(groupCode) == "" {
			return ErrChannelAccountChannelUnavailable
		}
		if err := r.validateGroupForAccount(ctx, strings.TrimSpace(groupCode)); err != nil {
			return err
		}
	}
	return applyChannelEditionGate(ctx, dbFromCtx(ctx).Model(&model.ChannelAccount{}).
		Where("tenant_id = ? AND id = ?", tenantID, id)).Updates(updates).Error
}

func (r *channelAccountRepo) Delete(ctx context.Context, tenantID, id uint) error {
	if !r.Available() {
		return ErrChannelStoreUnavailable
	}
	return applyChannelEditionGate(ctx, dbFromCtx(ctx).Model(&model.ChannelAccount{}).
		Where("tenant_id = ? AND id = ?", tenantID, id)).Delete(&model.ChannelAccount{}).Error
}

func (r *channelAccountRepo) DeleteByChannel(ctx context.Context, tenantID, channelID uint) error {
	if !r.Available() {
		return ErrChannelStoreUnavailable
	}
	groupCode, err := channelGroupCodeByID(ctx, r.db, tenantID, channelID)
	if err != nil {
		return err
	}
	if groupCode == "" {
		return nil
	}
	return applyChannelEditionGate(ctx, dbFromCtx(ctx).Model(&model.ChannelAccount{}).
		Where("tenant_id = ? AND group_code = ?", tenantID, groupCode)).Delete(&model.ChannelAccount{}).Error
}

func (r *channelAccountRepo) SetIdentifyCodeByChannel(ctx context.Context, tenantID, channelID uint, code string) error {
	if !r.Available() {
		return ErrChannelStoreUnavailable
	}
	groupCode, err := channelGroupCodeByID(ctx, r.db, tenantID, channelID)
	if err != nil {
		return err
	}
	if groupCode == "" {
		return nil
	}
	return applyChannelEditionGate(ctx, dbFromCtx(ctx).Model(&model.ChannelAccount{}).
		Where("tenant_id = ? AND group_code = ?", tenantID, groupCode)).Update("identify_code", code).Error
}
