package repository

import (
	"context"
	"errors"
	"strings"
	"time"

	"hivemtk-user/internal/model"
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

func applyChannelEditionGate(ctx context.Context, q *gorm.DB) *gorm.DB {
	if edition.AllowsContext(ctx, edition.FeatureDomesticChannels) {
		return q
	}
	sub := q.Session(&gorm.Session{NewDB: true, Context: tenant.WithSystemScope(ctx)}).
		Model(&model.Channel{}).
		Select("id").
		Where("code NOT IN ?", edition.DomesticChannelCodes())
	return q.Where("(channel_id = 0 OR channel_id IN (?))", sub)
}

func (r *channelAccountRepo) validateGroupForAccount(ctx context.Context, groupCode string) error {
	if groupCode == "" {
		return ErrChannelAccountChannelUnavailable
	}
	if !dbFromCtx(ctx).Migrator().HasTable(&model.ChannelGroup{}) {
		return nil
	}
	var count int64
	if err := dbFromCtx(ctx).WithContext(tenant.WithSystemScope(ctx)).Model(&model.ChannelGroup{}).
		Where("code = ? AND enabled = ?", groupCode, true).Count(&count).Error; err != nil {
		return err
	}
	if count == 0 {
		return ErrChannelAccountChannelUnavailable
	}
	return nil
}

func (r *channelAccountRepo) validateChannelForAccount(ctx context.Context, channelID uint) error {
	if channelID == 0 {
		return ErrChannelAccountChannelUnavailable
	}
	q := dbFromCtx(ctx).WithContext(tenant.WithSystemScope(ctx)).Model(&model.Channel{}).Where("id = ?", channelID)
	if !edition.AllowsContext(ctx, edition.FeatureDomesticChannels) {
		q = q.Where("code NOT IN ?", edition.DomesticChannelCodes())
	}
	var count int64
	if err := q.Count(&count).Error; err != nil {
		return err
	}
	if count == 0 {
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
	if acc.ChannelID != 0 {
		if err := r.validateChannelForAccount(ctx, acc.ChannelID); err != nil {
			return err
		}
	} else if acc.GroupCode != "" {
		if err := r.validateGroupForAccount(ctx, acc.GroupCode); err != nil {
			return err
		}
	} else {
		return ErrChannelAccountChannelUnavailable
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
		q = q.Where("channel_id = ?", opts.ChannelID)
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
	validatedChannel := false
	if rawChannelID, ok := updates["channel_id"]; ok {
		channelID, valid := accountChannelID(rawChannelID)
		if !valid && !accountChannelIsZero(rawChannelID) {
			return ErrChannelAccountChannelUnavailable
		}
		if valid {
			if err := r.validateChannelForAccount(ctx, channelID); err != nil {
				return err
			}
			validatedChannel = true
		}
	}
	if rawGroupCode, ok := updates["group_code"]; ok && !validatedChannel {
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
	return applyChannelEditionGate(ctx, dbFromCtx(ctx).Model(&model.ChannelAccount{}).
		Where("tenant_id = ? AND channel_id = ?", tenantID, channelID)).Delete(&model.ChannelAccount{}).Error
}

func (r *channelAccountRepo) SetIdentifyCodeByChannel(ctx context.Context, tenantID, channelID uint, code string) error {
	if !r.Available() {
		return ErrChannelStoreUnavailable
	}
	return applyChannelEditionGate(ctx, dbFromCtx(ctx).Model(&model.ChannelAccount{}).
		Where("tenant_id = ? AND channel_id = ?", tenantID, channelID)).Update("identify_code", code).Error
}
