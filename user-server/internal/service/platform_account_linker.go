package service

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/repository"

	"gorm.io/gorm"
)

// PlatformAccountLinker 把「平台专用页建的账号」与「渠道账号 + 识别码」绑成一体。
//
// 为什么要这一层：官方 API 族（飞书/企微/Telegram/WhatsApp/QQ）的凭据只能在自己
// 的专用页填，而运营身份（识别码、智能体绑定、群/私聊阈值、负责人）只认
// channel_accounts。两张表各配一遍的结果就是「配了凭据但没有识别码」，回调
// 一律 401。专用页建账号时一并建出渠道账号与映射，运营在同一个页面就能拿到
// 「回调地址 + 识别码」两行去贴。
//
// 桥接族不走这里：它们的账号直接建在 channel_accounts，本来就是一个对象。
type PlatformAccountLinker struct {
	channels repository.ChannelRepository
	accounts repository.ChannelAccountRepository
	mappings repository.PlatformChannelAccountRepository
	identify ChannelIdentifyService
}

// NewPlatformAccountLinker 生产装配（取全局库）。
func NewPlatformAccountLinker() *PlatformAccountLinker {
	return NewPlatformAccountLinkerWithDeps(
		repository.NewChannelRepository(),
		repository.NewChannelAccountRepository(),
		repository.NewPlatformChannelAccountRepository(),
		NewChannelIdentifyService(),
	)
}

// NewPlatformAccountLinkerWithDeps 显式依赖构造（测试/装配用）。
func NewPlatformAccountLinkerWithDeps(
	channels repository.ChannelRepository,
	accounts repository.ChannelAccountRepository,
	mappings repository.PlatformChannelAccountRepository,
	identify ChannelIdentifyService,
) *PlatformAccountLinker {
	return &PlatformAccountLinker{channels: channels, accounts: accounts, mappings: mappings, identify: identify}
}

// LinkResult 一次关联的结果。识别码与渠道账号 ID 都要回给前端展示。
type LinkResult struct {
	ChannelAccountID  uint
	IdentifyCode      string
	PlatformAccountID uint
}

// ErrPlatformAccountLink 关联失败（渠道不存在、识别码生成失败等），调用方应让建账号整体失败。
var ErrPlatformAccountLink = fmt.Errorf("平台账号与渠道账号关联失败")

// LinkOnCreate 为「刚建好的平台账号」创建渠道账号 + 识别码 + 映射。
//
// platform 必须是渠道码（channels.code），platformAccountID 是平台表自增主键。
// 幂等：同一平台账号已有映射时直接复用那枚渠道账号，不重复建。
//
// 失败语义：返回错误即表示这次建账号不完整 —— 调用方应把平台账号一并回滚/删除，
// 而不是留下一个「有凭据、无识别码、回调必 401」的账号。历史上正是这种半成品
// 让飞书 18 个账号全部无法接入。
func (l *PlatformAccountLinker) LinkOnCreate(ctx context.Context, tenantID uint, platform, accountName string, platformAccountID uint) (*LinkResult, error) {
	if l == nil || l.channels == nil || l.accounts == nil || l.mappings == nil || l.identify == nil {
		return nil, ErrPlatformAccountLink
	}
	platform = strings.ToLower(strings.TrimSpace(platform))
	if tenantID == 0 || platform == "" || platformAccountID == 0 {
		return nil, ErrPlatformAccountLink
	}
	if !IsPlatformAccountChannel(platform) {
		return nil, fmt.Errorf("%w: 渠道 %q 的账号不指向平台表，无需关联", ErrPlatformAccountLink, platform)
	}
	linkCtx := tenant.WithTenantID(ctx, tenantID)

	// 幂等：同一平台账号已关联过渠道账号时直接复用，不重复建。
	if existing, err := l.mappings.ChannelAccountIDFor(linkCtx, platform, platformAccountID); err == nil && existing != 0 {
		account, getErr := l.accounts.GetByID(linkCtx, tenantID, existing)
		if getErr != nil && !errors.Is(getErr, gorm.ErrRecordNotFound) {
			return nil, fmt.Errorf("%w: 读取已关联渠道账号: %v", ErrPlatformAccountLink, getErr)
		}
		if account != nil {
			return &LinkResult{
				ChannelAccountID:  account.ID,
				IdentifyCode:      account.IdentifyCode,
				PlatformAccountID: platformAccountID,
			}, nil
		}
	}

	channel, err := l.channels.GetByCode(linkCtx, platform)
	if err != nil {
		return nil, fmt.Errorf("%w: 查询渠道 %q: %v", ErrPlatformAccountLink, platform, err)
	}
	if channel == nil {
		// 新部署在第一次进「渠道」页之前是空的，缺渠道行会让建账号直接失败。
		// 就地补一行（与预设同名同类型），而不是要求运维先去点一遍别的页面。
		channel, err = l.ensureChannelRow(linkCtx, tenantID, platform)
		if err != nil {
			return nil, err
		}
	}

	name := strings.TrimSpace(accountName)
	if name == "" {
		name = platform + " " + strconv.FormatUint(uint64(platformAccountID), 10)
	}
	account := &model.ChannelAccount{
		TenantID:  tenantID,
		ChannelID: channel.ID,
		Name:      name,
		Type:      platformAccountType(platform),
		DataScope: "{}",
		Status:    1,

		GroupReplyMessageThreshold:   20,
		GroupLeadMessageThreshold:    20,
		PrivateReplyMessageThreshold: 2,
		PrivateLeadMessageThreshold:  2,
	}
	if err := l.accounts.Create(linkCtx, account); err != nil {
		return nil, fmt.Errorf("%w: 创建渠道账号: %v", ErrPlatformAccountLink, err)
	}

	view, err := l.identify.CreateOrRotateForAccount(linkCtx, tenantID, channel.ID, account.ID)
	if err != nil || view == nil || strings.TrimSpace(view.Code) == "" {
		// 识别码是回调的唯一凭证，拿不到就等于账号不可用 —— 把刚建的行删掉，
		// 让调用方看到的是一次干净的失败。
		_ = l.accounts.Delete(linkCtx, tenantID, account.ID)
		return nil, fmt.Errorf("%w: 生成识别码: %v", ErrPlatformAccountLink, err)
	}
	if err := l.accounts.Update(linkCtx, tenantID, account.ID, map[string]any{"identify_code": view.Code}); err != nil {
		_ = l.accounts.Delete(linkCtx, tenantID, account.ID)
		return nil, fmt.Errorf("%w: 回写识别码: %v", ErrPlatformAccountLink, err)
	}

	if err := l.mappings.EnsureMapping(linkCtx, tenantID, platform, platformAccountID, account.ID); err != nil {
		_ = l.accounts.Delete(linkCtx, tenantID, account.ID)
		return nil, fmt.Errorf("%w: 写入平台映射: %v", ErrPlatformAccountLink, err)
	}

	return &LinkResult{
		ChannelAccountID:  account.ID,
		IdentifyCode:      view.Code,
		PlatformAccountID: platformAccountID,
	}, nil
}

// ensureChannelRow 缺渠道行时就地补一行。
//
// 必须在「GetByCode 返回 nil」之后仍然按 code 直查一次：GetByCode 会按版本类型
// 把国内渠道（wecom/qq/feishu/dingtalk…）过滤成 nil，但 channels.code 是**全局唯一**
// （global_uniq_channel_code），行其实还在。直接 Create 会撞唯一键，把「渠道被当前
// 版本隐藏」误报成「建渠道失败」，建账号跟着整体失败。
//
// 不走 ChannelService.EnsurePresets：那是启动期/租户级播种，会按版本类型过滤国内
// 渠道、还要写租户 KV，在建账号这条同步路径上副作用太多。
func (l *PlatformAccountLinker) ensureChannelRow(ctx context.Context, tenantID uint, platform string) (*model.Channel, error) {
	if existing, err := l.findChannelByCodeIgnoringEdition(ctx, platform); err != nil {
		return nil, err
	} else if existing != nil {
		return existing, nil
	}

	channel := &model.Channel{
		TenantID: tenantID,
		Code:     platform,
		Name:     platform,
		Type:     channelTypeForPlatform(platform),
		Enabled:  true,
	}
	if err := l.channels.Create(ctx, channel); err != nil {
		// 并发下另一个请求刚建好，重新读一次；仍读不到才如实报错。
		if again, findErr := l.findChannelByCodeIgnoringEdition(ctx, platform); findErr == nil && again != nil {
			return again, nil
		}
		return nil, fmt.Errorf("%w: 补建渠道 %q: %v", ErrPlatformAccountLink, platform, err)
	}
	return channel, nil
}

// findChannelByCodeIgnoringEdition 绕过版本门按 code 直查渠道行。
//
// 只用于「补建前确认行是否已存在」，不用于业务读取：版本门过滤掉的渠道不应被
// 当成可用渠道对外暴露，但它的物理行确实占着全局唯一的 code。
func (l *PlatformAccountLinker) findChannelByCodeIgnoringEdition(ctx context.Context, platform string) (*model.Channel, error) {
	return l.channels.FindByCodeAnyEdition(ctx, platform)
}

// channelTypeForPlatform 渠道类型的默认值（与预设清单同口径）。
func channelTypeForPlatform(platform string) string {
	switch platform {
	case "feishu", "wecombot", "slack", "dingtalk":
		return "group"
	default:
		return "dm"
	}
}

// IdentityFor 读平台账号对应的渠道账号 ID 与识别码（列表回填用）。
//
// 未关联时返回 (0, "")，不是错误：存量账号可能还没回填，页面显示空即可。
func (l *PlatformAccountLinker) IdentityFor(ctx context.Context, tenantID uint, platform string, platformAccountID uint) (uint, string) {
	if l == nil || l.mappings == nil || l.accounts == nil {
		return 0, ""
	}
	platform = strings.ToLower(strings.TrimSpace(platform))
	if tenantID == 0 || platform == "" || platformAccountID == 0 {
		return 0, ""
	}
	linkCtx := tenant.WithTenantID(ctx, tenantID)
	channelAccountID, err := l.mappings.ChannelAccountIDFor(linkCtx, platform, platformAccountID)
	if err != nil || channelAccountID == 0 {
		return 0, ""
	}
	account, err := l.accounts.GetByID(linkCtx, tenantID, channelAccountID)
	if err != nil || account == nil {
		return 0, ""
	}
	return channelAccountID, account.IdentifyCode
}

// UnlinkOnDelete 平台账号删除时清理映射。
//
// 渠道账号本身保留：它可能已经产生过会话、线索与操作日志，直接删会让历史记录指向
// 不存在的账号。停用即可 —— 回调会因识别码解析到停用账号而被拒绝。
func (l *PlatformAccountLinker) UnlinkOnDelete(ctx context.Context, tenantID uint, platform string, platformAccountID uint) error {
	if l == nil || l.mappings == nil || l.accounts == nil {
		return ErrPlatformAccountLink
	}
	platform = strings.ToLower(strings.TrimSpace(platform))
	if tenantID == 0 || platform == "" || platformAccountID == 0 {
		return ErrPlatformAccountLink
	}
	linkCtx := tenant.WithTenantID(ctx, tenantID)
	channelAccountID, err := l.mappings.ChannelAccountIDFor(linkCtx, platform, platformAccountID)
	if err != nil || channelAccountID == 0 {
		// 没有映射：可能是存量未回填的账号，仍要清一次映射（幂等空操作）。
		return l.mappings.DeleteMapping(linkCtx, tenantID, platform, platformAccountID)
	}
	// 先停用再删映射：删映射后此渠道账号再也无法被回调解析到，若此时停用失败，
	// 它就变成一枚「无法被引用但仍是启用状态」的脏行，运营在列表里看不出问题。
	// 所以停用失败直接返回，让调用方记日志并保留映射，下次删除/重试还能再来一次。
	if err := l.accounts.Update(linkCtx, tenantID, channelAccountID, map[string]any{"status": 0}); err != nil {
		return fmt.Errorf("%w: 停用渠道账号 %d: %v", ErrPlatformAccountLink, channelAccountID, err)
	}
	return l.mappings.DeleteMapping(linkCtx, tenantID, platform, platformAccountID)
}

// platformAccountType 平台账号默认会话形态：群聊渠道建群账号，其余按单聊。
func platformAccountType(platform string) string {
	switch platform {
	case "feishu", "wecombot", "slack", "dingtalk", "telegram":
		return "group"
	default:
		return "dm"
	}
}
