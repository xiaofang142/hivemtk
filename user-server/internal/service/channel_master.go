package service

import (
	"context"
	"fmt"
	"strings"

	"hivemtk-user/internal/dto"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/edition"
	"hivemtk-user/internal/repository"
)

// ChannelMasterService 渠道主数据 CRUD（T012 Controller 的依赖）。
//
// 刻意不与 US4 的 channel_service.go（预设渠道表驱动启停，T055）同名：
// 本服务只负责渠道主数据的增删改查与下拉。
type ChannelMasterService interface {
	List(ctx context.Context, tenantID uint, q dto.ChannelListQuery) ([]dto.ChannelOption, error)
	Get(ctx context.Context, tenantID, id uint) (*dto.ChannelOption, error)
	Create(ctx context.Context, tenantID uint, in *dto.ChannelSave) (*dto.ChannelOption, error)
	Update(ctx context.Context, tenantID, id uint, in *dto.ChannelSave) error
	Delete(ctx context.Context, tenantID, id uint) error
}

type channelMasterService struct {
	repo        repository.ChannelRepository
	accountRepo repository.ChannelAccountRepository
	presetRepo  repository.ChannelPresetStateRepository
}

// NewChannelMasterService 创建渠道主数据服务。
func NewChannelMasterService() ChannelMasterService {
	return &channelMasterService{
		repo:        repository.NewChannelRepository(),
		accountRepo: repository.NewChannelAccountRepository(),
		presetRepo:  repository.NewChannelPresetStateRepository(),
	}
}

// NewChannelMasterServiceWithRepo 用显式渠道仓储构造（兼容既有调用，其余依赖内部装配）。
func NewChannelMasterServiceWithRepo(repo repository.ChannelRepository) ChannelMasterService {
	return &channelMasterService{
		repo:        repo,
		accountRepo: repository.NewChannelAccountRepository(),
		presetRepo:  repository.NewChannelPresetStateRepository(),
	}
}

// NewChannelMasterServiceWithDeps 注入全部仓储依赖（测试用）。
func NewChannelMasterServiceWithDeps(
	repo repository.ChannelRepository,
	accountRepo repository.ChannelAccountRepository,
) ChannelMasterService {
	return &channelMasterService{
		repo: repo, accountRepo: accountRepo,
		presetRepo: repository.NewChannelPresetStateRepository(),
	}
}

func toChannelOption(ch *model.Channel) dto.ChannelOption {
	return dto.ChannelOption{ID: ch.ID, Name: ch.Name, Code: ch.Code, Type: ch.Type, Enabled: ch.Enabled, Remark: ch.Remark}
}

func (s *channelMasterService) List(ctx context.Context, tenantID uint, q dto.ChannelListQuery) ([]dto.ChannelOption, error) {
	if tenantID == 0 {
		return nil, ErrChannelAccountInvalid
	}
	rows, err := s.repo.List(ctx, repository.ChannelListOptions{
		TenantID:      tenantID,
		IncludeGlobal: true,
		Keyword:       q.Keyword,
	})
	if err != nil {
		return nil, err
	}
	out := make([]dto.ChannelOption, 0, len(rows))
	for i := range rows {
		if edition.IsDomesticChannel(rows[i].Code) && !edition.AllowsContext(ctx, edition.FeatureDomesticChannels) {
			continue
		}
		opt := toChannelOption(&rows[i])
		if opt.Enabled && usesTenantPresetState(&rows[i]) && s.presetRepo != nil && s.presetRepo.Available() {
			value, err := s.presetRepo.Get(ctx, tenantID, opt.Code)
			if err != nil {
				return nil, err
			}
			opt.Enabled, _ = ParseEnabledValue(value)
		}
		if q.Enabled != nil && opt.Enabled != *q.Enabled {
			continue
		}
		out = append(out, opt)
	}
	if q.Offset > 0 {
		out = out[min(q.Offset, len(out)):]
	}
	if q.Limit > 0 && q.Limit < len(out) {
		out = out[:q.Limit]
	}
	return out, nil
}

func (s *channelMasterService) Get(ctx context.Context, tenantID, id uint) (*dto.ChannelOption, error) {
	if tenantID == 0 || id == 0 {
		return nil, ErrChannelAccountInvalid
	}
	ch, err := s.repo.GetByID(ctx, tenantID, id)
	if err != nil {
		return nil, err
	}
	if ch == nil {
		// 管理面用全局预设渠道的 ID 调开关/详情时必须能取到模板行；
		// 只用租户 ID 查会把所有预设渠道判成“渠道不存在”（深审计 D-18）。
		if g, ok := s.repo.(interface {
			GetGlobalByID(context.Context, uint) (*model.Channel, error)
		}); ok {
			ch, err = g.GetGlobalByID(ctx, id)
			if err != nil {
				return nil, err
			}
		}
	}
	if ch == nil {
		return nil, ErrChannelNotFound
	}
	opt := toChannelOption(ch)
	return &opt, nil
}

var errWeComManagedIdentity = fmt.Errorf("%w：请在对应的企业微信自建应用或企业微信客服配置中添加或停用账号，保留原私聊渠道及关联", ErrChannelAccountInvalid)

func IsWeComManagedChannel(code string) bool {
	code = strings.ToLower(strings.TrimSpace(code))
	return code == model.ChannelWeCom || code == model.ChannelWeComCS
}

func (s *channelMasterService) Create(ctx context.Context, tenantID uint, in *dto.ChannelSave) (*dto.ChannelOption, error) {
	if in == nil || tenantID == 0 || in.Name == "" || in.Code == "" {
		return nil, ErrChannelAccountInvalid
	}
	if IsWeComManagedChannel(in.Code) {
		return nil, errWeComManagedIdentity
	}
	// 版本类型控制：开源版下禁止创建国内渠道（fail-closed）。
	if edition.IsDomesticChannel(in.Code) && !edition.AllowsContext(ctx, edition.FeatureDomesticChannels) {
		return nil, ErrChannelCodeDisabled
	}
	enabled := true
	if in.Enabled != nil {
		enabled = *in.Enabled
	}
	typ := in.Type
	if typ == "" {
		typ = "dm"
	}
	ch := &model.Channel{TenantID: tenantID, Name: in.Name, Code: in.Code, Type: typ, Enabled: enabled, Remark: in.Remark}
	if err := s.repo.Create(ctx, ch); err != nil {
		return nil, err
	}
	opt := toChannelOption(ch)
	return &opt, nil
}

func (s *channelMasterService) Update(ctx context.Context, tenantID, id uint, in *dto.ChannelSave) error {
	if in == nil || tenantID == 0 || id == 0 {
		return ErrChannelAccountInvalid
	}
	ch, err := s.repo.GetByID(ctx, tenantID, id)
	if err != nil {
		return err
	}
	if ch == nil {
		return ErrChannelNotFound
	}
	if IsWeComManagedChannel(ch.Code) || IsWeComManagedChannel(in.Code) {
		return errWeComManagedIdentity
	}
	// 版本类型控制：开源版下禁止把渠道改为国内渠道或操作国内渠道。
	if edition.IsDomesticChannel(in.Code) && !edition.AllowsContext(ctx, edition.FeatureDomesticChannels) {
		return ErrChannelCodeDisabled
	}
	if edition.IsDomesticChannel(ch.Code) && !edition.AllowsContext(ctx, edition.FeatureDomesticChannels) {
		return ErrChannelCodeDisabled
	}
	updates := map[string]any{"name": in.Name, "code": in.Code, "remark": in.Remark}
	if in.Type != "" {
		updates["type"] = in.Type
	}
	if in.Enabled != nil {
		updates["enabled"] = *in.Enabled
	}
	return s.repo.Update(ctx, tenantID, id, updates)
}

func (s *channelMasterService) Delete(ctx context.Context, tenantID, id uint) error {
	channel, err := s.Get(ctx, tenantID, id)
	if err != nil {
		return err
	}
	if IsWeComManagedChannel(channel.Code) {
		return errWeComManagedIdentity
	}
	// 先删渠道，再级联清掉该渠道下的账号行：账号识别码就存在账号行上，
	// 漏删账号会让已删渠道的旧码继续通过凭证闸门（fail-open）。
	//
	// 渠道级码表（channel_identify_codes）已废弃，不再有需要级联清理的行。
	if err := s.repo.Delete(ctx, tenantID, id); err != nil {
		return err
	}
	return s.accountRepo.DeleteByChannel(ctx, tenantID, id)
}
