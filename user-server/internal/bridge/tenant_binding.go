package bridge

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"

	"hivemtk-user/internal/channelgw"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/channelgroup"
	"hivemtk-user/internal/pkg/edition"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/utils/logger"
	"hivemtk-user/internal/repository"
	"hivemtk-user/internal/service"
)

// 桥接扩展只带一枚实例级凭证（X-Channel-Identify-Code，判据见 middleware.BridgeIngressGuard）：
// 它证明"这台机器允许上报"，不证明"这一条会话属于哪个租户"。on 模式下归属只能由
// 上报的 (channel, account_id) 自证（specs/001-saas-multi-tenant T023）：
//
//	① bridge_accounts 里该账号行只属于一个租户 ⇒ 绑它（日常流量的唯一形态）；
//	② 账号还没注册过（首次上报）或同一 (channel, account_id) 在两个租户各有一行
//	   ⇒ 只认显式 tenant_code(query) / X-Tenant-Code，由短码解析；
//	③ 两条线索都没有 ⇒ 拒绝。
//
// 判不清就拒绝，而不是"不绑定继续跑"：bridge_accounts、message_hub、conversations
// 全是租户表，无绑定时写入被隔离 callback 判错，而账号注册那条是异步的、错误只记
// 一行 "non-fatal" 日志，ingest 照样回 200 —— 扩展看见成功，客户消息一条都没落库。
// 在入口一次判清，换来一条能照着改的 4xx。
//
// off 模式整段跳过并保持"不绑定"：隔离 callback 在 off 下直通，既有行为逐字节等价。

// 桥接入口的租户判定失败形态，各自对应一条可扩展的处置动作。
var (
	// ErrBridgeTenantUnresolved 账号还没注册过且没带 tenant_code ⇒ 首次注册缺归属
	ErrBridgeTenantUnresolved = errors.New("该渠道账号尚未归属任何租户，首次上报请携带 tenant_code")
	// ErrBridgeTenantAmbiguous 同一 (channel, account_id) 在多个租户各有一行
	ErrBridgeTenantAmbiguous = errors.New("该渠道账号同时存在于多个租户，请携带 tenant_code 或合法 identify_code 指明归属")
	// ErrBridgeAccountMismatch 识别码有效，但调用方自报的纯数字 account_id 指向同租户另一个账号。
	ErrBridgeAccountMismatch = errors.New("account_id 与识别码解析出的账号不一致：请使用识别码对应的内部账号 ID")
	// ErrBridgeTenantCodeInvalid 带了 tenant_code 但解析不到有效租户
	ErrBridgeTenantCodeInvalid = errors.New("tenant_code 无效")
)

// BridgeResolvedIdentityKey gin context key：identify_code 解析出的统一身份。
const BridgeResolvedIdentityKey = "bridge_resolved_identity"

// BridgeResolvedIdentity 统一 identify_code 身份（路由 1 只保留 identify_code）。
type BridgeResolvedIdentity struct {
	TenantID     uint
	Channel      string
	AccountID    string
	GroupCode    string
	IdentifyCode string
	// ClientSource 仅由已验证账号所属渠道派生，不接受请求中的来源声明。
	ClientSource string
}

// bridgeResolvedTenantCtx 在已由识别码证明租户后派生内部读取 ctx。OnlyTenant 会剥离
// 其它 value，因此显式保留 edition override，避免国内渠道在 repo gate 中被误判不存在。
func bridgeResolvedTenantCtx(rctx context.Context, tenantID uint) context.Context {
	ctx := tenant.OnlyTenant(rctx, tenantID)
	if version, ok := edition.FromContext(rctx); ok {
		ctx = edition.WithContext(ctx, version)
	}
	return ctx
}

func bridgeIdentifyHintFromRequest(r *http.Request) string {
	if r == nil {
		return ""
	}
	code := strings.TrimSpace(r.Header.Get("X-Channel-Identify-Code"))
	if code == "" {
		code = strings.TrimSpace(r.URL.Query().Get("identify_code"))
	}
	return code
}

func setBridgeIdentity(c *gin.Context, id *BridgeResolvedIdentity) {
	if c != nil && id != nil {
		c.Set(BridgeResolvedIdentityKey, id)
	}
}

// BridgeIdentityFromContext 读取 identify_code 解析出的身份。
func BridgeIdentityFromContext(c *gin.Context) (*BridgeResolvedIdentity, bool) {
	if c == nil {
		return nil, false
	}
	v, ok := c.Get(BridgeResolvedIdentityKey)
	if !ok || v == nil {
		return nil, false
	}
	id, ok := v.(*BridgeResolvedIdentity)
	return id, ok && id != nil
}

// bridgeTenantHintFromRequest 读显式租户短码（query 优先，其次请求头）。
//
// 只从 *http.Request 读：gin 与 channelgw 的 WS 握手都拿得到它，
// 短码的两个存放位置因此只有一处定义。
func bridgeTenantHintFromRequest(r *http.Request) string {
	if r == nil {
		return ""
	}
	code := strings.TrimSpace(r.URL.Query().Get("tenant_code"))
	if code == "" {
		code = strings.TrimSpace(r.Header.Get("X-Tenant-Code"))
	}
	return code
}

// resolveBridgeTenant 纯解析：只吃 ctx，不写 ResponseWriter、不改 Request，
// HTTP 入口与 WS 传输共用同一份判定。
//
// changed=false 表示"没有新绑定"（off 模式直通、或上游中间件已经绑好），
// 此时调用方保留原 ctx 即可，不该去改写 Request。
// resolveBridgeIdentity 仅接受 identify_code（决策1：只保留 identify_code）。
func resolveBridgeIdentity(rctx context.Context, channel, accountID, _codeHint, identifyCode string) (context.Context, bool, *BridgeResolvedIdentity, error) {
	identifyCode = strings.TrimSpace(identifyCode)
	if identifyCode == "" {
		// 上游（bridge 入站中间件 / WS 握手）已显式钉死租户时直通：
		// 这是与识别码、租户短码并列的合法归属来源（旧 resolveBridgeTenant 即如此）。
		// 仅认非零的真实租户；system-scope / 未绑定仍 fail-closed。
		if tid, bound := tenant.FromContext(rctx); bound && tid != 0 && !tenant.IsSystemScope(rctx) {
			return rctx, false, nil, nil
		}
		return rctx, false, nil, ErrBridgeTenantUnresolved
	}

	resolved, err := service.NewChannelResolver().ResolveByIdentifyCode(rctx, identifyCode)
	if err != nil && !errors.Is(err, service.ErrChannelIdentityUnresolved) {
		if errors.Is(err, service.ErrChannelIdentityAmbiguous) {
			return rctx, false, nil, ErrBridgeTenantAmbiguous
		}
		if errors.Is(err, service.ErrChannelIdentityInvalid) {
			return rctx, false, nil, ErrBridgeTenantUnresolved
		}
		return rctx, false, nil, err
	}
	if err != nil || resolved == nil || resolved.TenantID == 0 {
		// 渠道级识别码已退出鉴权链：账号级解析失败即拒绝，不回落旧表。
		return rctx, false, nil, ErrBridgeTenantUnresolved
	}
	// ChannelResolver 的 channel-level fallback 可能在未绑定 rctx 下读不到 ChannelCode。
	// 身份记录已证明 tenant；这里只用内部 child ctx 补读，不改写原 rctx/request。
	if resolved.ChannelCode == "" && resolved.ChannelID > 0 {
		ch, chErr := repository.NewChannelRepository().GetByID(
			bridgeResolvedTenantCtx(rctx, resolved.TenantID), resolved.TenantID, resolved.ChannelID,
		)
		if chErr != nil {
			return rctx, false, nil, chErr
		}
		if ch != nil {
			resolved.ChannelCode = ch.Code
		}
	}

	resolvedGroup := strings.ToLower(strings.TrimSpace(resolved.GroupCode))
	if resolvedGroup == "" && resolved.ChannelCode != "" {
		resolvedGroup = channelgroup.LegacyChannelGroupCode(resolved.ChannelCode)
	}
	groupOnly := resolved.ChannelCode == "" && resolved.ChannelID == 0 && resolvedGroup != ""
	resolvedChannel := NormalizeBridgeChannel(resolved.ChannelCode)
	resolvedAccountID := ""
	if resolved.AccountID > 0 {
		resolvedAccountID = strconv.FormatUint(uint64(resolved.AccountID), 10)
	}
	if resolvedChannel == "" && resolved.ChannelID > 0 {
		resolvedChannel = NormalizeBridgeChannel(fmt.Sprintf("channel-%d", resolved.ChannelID))
	}
	if groupOnly {
		resolvedChannel = NormalizeBridgeChannel(resolvedGroup)
	}
	clientSource := ""
	if groupOnly && resolvedGroup == channelgroup.CodeSageX {
		requestedChannel := NormalizeBridgeChannel(channel)
		if requestedChannel == "" || strings.HasPrefix(requestedChannel, "sagex-") {
			return rctx, false, nil, ErrBridgeTenantUnresolved
		}
		switch requestedChannel {
		case model.ChannelQQ, model.ChannelPersonalWX, model.ChannelWeComListener:
			resolvedChannel = requestedChannel
			clientSource = "sagex"
		}
	}
	if !groupOnly && (resolvedChannel == "sagex" || resolvedChannel == fmt.Sprintf("sagex-t%d", resolved.TenantID)) {
		clientSource = "sagex"
		// 历史 SageX 绑定只证明租户和账号；同一服务会上报 QQ、个人微信。
		// 必须使用每条消息的真实平台，不能把服务编码写成渠道。
		switch NormalizeBridgeChannel(channel) {
		case model.ChannelQQ:
			resolvedChannel = model.ChannelQQ
		case model.ChannelPersonalWX:
			resolvedChannel = model.ChannelPersonalWX
		default:
			return rctx, false, nil, ErrBridgeTenantUnresolved
		}
	} else if channel != "" && !groupOnly {
		normReq := NormalizeBridgeChannel(channel)
		if normReq != resolvedChannel && channel != strconv.FormatUint(uint64(resolved.ChannelID), 10) {
			// identify_code is authoritative; request channel may be a client hint (e.g. wechat/qq).
			// Keep resolved channel to avoid misrouting, but don't reject a valid identify_code.
			if resolvedChannel == "" {
				resolvedChannel = normReq
			}
		}
	}
	if accountID != "" {
		// 桥接扩展上报的 account_id 是第三方平台账号/会话标识（如小红书用户 ID、QQ 号），
		// 不是本系统 channel_accounts 行 ID。identify_code 已解析出内部账号时，
		// 外部标识只作为客户端提示，不能覆盖内部账号，也不能因格式不同判歧义。
		//
		// 纯数字**同样不等于**内部行 ID（QQ 号/SageX 账号都是数字）：以前 ParseUint
		// 成功就判 ErrBridgeTenantAmbiguous，QQ/SageX 的真实流量被误拒。现在统一显式
		// 映射回该租户的账号行——命中同一行=一致、命中另一行=冲突、一行都没命中=
		// 平台提示（保留识别码解析出的内部账号）。
		switch {
		case resolvedAccountID == "":
			resolvedAccountID = accountID
		case strings.TrimSpace(accountID) != resolvedAccountID:
			same, conflict := bridgeAccountRefConflicts(rctx, resolved.TenantID, resolved.AccountID, accountID)
			switch {
			case same:
				// 平台标识/别名收敛到同一账号行，保留内部行 ID。
			case conflict:
				return rctx, false, nil, ErrBridgeAccountMismatch
			}
		}
	}
	id := &BridgeResolvedIdentity{TenantID: resolved.TenantID, Channel: resolvedChannel, AccountID: resolvedAccountID, GroupCode: resolvedGroup, IdentifyCode: resolved.IdentifyCode, ClientSource: clientSource}
	if !tenant.IsMultiTenant() {
		return rctx, false, id, nil
	}
	if tid, bound := tenant.FromContext(rctx); bound && tid != 0 {
		if tid != resolved.TenantID {
			return rctx, false, nil, ErrBridgeTenantAmbiguous
		}
		return rctx, false, id, nil
	}
	return bridgeResolvedTenantCtx(rctx, resolved.TenantID), true, id, nil
}

// bindBridgeOutboundTenant 只给 outbox/ack 这类出站入口补 off 模式默认租户。
// 身份解析本身（bindBridgeTenant）保持“off 模式不绑定”的既有语义，避免改写入站/WS；
// 但出站认领与能力证据仓储要求显式租户，off 模式单租户回落是安全的。
func bindBridgeOutboundTenant(ctx context.Context) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	if _, ok := tenant.FromContext(ctx); ok {
		return ctx
	}
	if tenant.IsMultiTenant() {
		return ctx
	}
	return tenant.WithTenantID(ctx, tenant.DefaultTenantID)
}

// bindBridgeTenant 解析 (channel, accountID) 的归属租户并绑定进请求上下文。
//
// 返回的 ctx 与就地改写后的 c.Request 携带同一个租户：handler 里既有“用返回值”的
// 链路，也有直接取 c.Request.Context() 的链路，两处必须看到同一个租户，
// 否则会出现“消息落进 A、在线位刷到 B”。
//
// channel 必须是 NormalizeBridgeChannel 之后的规范名：bridge_accounts 只存规范渠道，
// 别名（douyin_web）会让自证查不到行，把已注册的账号误判成首次注册。
func bindBridgeTenant(c *gin.Context, channel, accountID string) (context.Context, error) {
	rctx := c.Request.Context()
	identifyCode := bridgeIdentifyHintFromRequest(c.Request)
	if identifyCode != "" && !edition.AllowsContext(rctx, edition.FeatureDomesticChannels) {
		rctx = edition.WithContext(rctx, edition.TypeCustom)
		c.Request = c.Request.WithContext(rctx)
	}
	bound, changed, identity, err := resolveBridgeIdentity(rctx, channel, accountID, bridgeTenantHintFromRequest(c.Request), identifyCode)
	if err != nil {
		return rctx, err
	}
	if changed {
		c.Request = c.Request.WithContext(bound)
	}
	if identity != nil {
		setBridgeIdentity(c, identity)
	}
	return bound, nil
}

// BridgeTenantForRequest 按识别码解析渠道/账号归属，供桥接健康检查等入口使用。
//
// 返回的 BoundIdentity 是识别码证明的权威身份：AccountID 为内部账号行 ID，
// AccountRef 为请求自报原文。无识别码时返回 nil 身份，由调用方按 on/off 模式处理。
func BridgeTenantForRequest(r *http.Request, channel, accountID string) (context.Context, *channelgw.BoundIdentity, error) {
	rctx := r.Context()
	identifyCode := bridgeIdentifyHintFromRequest(r)
	if identifyCode != "" && !edition.AllowsContext(rctx, edition.FeatureDomesticChannels) {
		rctx = edition.WithContext(rctx, edition.TypeCustom)
	}
	ctx2, _, identity, err := resolveBridgeIdentity(rctx, channel, accountID, bridgeTenantHintFromRequest(r), identifyCode)
	if err != nil {
		return rctx, nil, err
	}
	if identity == nil || identity.TenantID == 0 {
		return ctx2, nil, nil
	}
	accountRef := strings.TrimSpace(accountID)
	if accountRef == "" {
		accountRef = identity.AccountID
	}
	return ctx2, &channelgw.BoundIdentity{
		TenantID:   identity.TenantID,
		Channel:    identity.Channel,
		GroupCode:  identity.GroupCode,
		AccountID:  identity.AccountID,
		AccountRef: accountRef,
	}, nil
}

// bridgeTenantHTTPStatus 租户/身份判定失败 → 状态码：403 是"声明的账号/渠道与凭据不符"，
// 404 是"照着提示补 tenant_code/识别码就能重试"，500 是反查自身故障（重试帮不上忙，
// 需要人看日志）。
func bridgeTenantHTTPStatus(err error) int {
	switch {
	case errors.Is(err, ErrBridgeAccountMismatch),
		errors.Is(err, ErrBridgeIdentityMismatch),
		errors.Is(err, ErrBridgeIdentityUnavailable):
		return http.StatusForbidden
	case errors.Is(err, ErrBridgeTenantUnresolved),
		errors.Is(err, ErrBridgeTenantAmbiguous),
		errors.Is(err, ErrBridgeTenantCodeInvalid):
		return http.StatusNotFound
	default:
		return http.StatusInternalServerError
	}
}

// bridgeTenantErrorCode 稳定错误分类：客户端按 code 分支，不解析文案。
func bridgeTenantErrorCode(err error) string {
	switch {
	case errors.Is(err, ErrBridgeAccountMismatch):
		return "account_mismatch"
	case errors.Is(err, ErrBridgeIdentityMismatch):
		return "identity_mismatch"
	case errors.Is(err, ErrBridgeIdentityUnavailable):
		return "identity_unavailable"
	case errors.Is(err, ErrBridgeTenantUnresolved),
		errors.Is(err, ErrBridgeTenantAmbiguous),
		errors.Is(err, ErrBridgeTenantCodeInvalid):
		return "tenant_unresolved"
	default:
		return "tenant_lookup_failed"
	}
}

// writeBridgeTenantError 统一出口（outbox / ack / sse / ingest 共用同一份错误体形状）。
//
// 500 类（反查自身故障）只回稳定分类 + 通用文案：内部包名、SQL/约束原文只进日志，
// 不再原样回给渠道端。4xx 类保留手写的可自救提示（补 tenant_code / 换识别码），
// 这些文案本身不含内部细节。
func writeBridgeTenantError(c *gin.Context, err error) {
	status := bridgeTenantHTTPStatus(err)
	code := bridgeTenantErrorCode(err)
	message := err.Error()
	if status >= http.StatusInternalServerError {
		if c != nil && c.Request != nil {
			logger.Ctx(c.Request.Context()).Error().Err(err).
				Str("module", "bridge").
				Str("event", "bridge_identity_lookup_failed").
				Msg("[Bridge] 租户/账号归属反查失败")
		}
		message = "租户/账号归属解析失败，请稍后重试"
	}
	c.JSON(status, gin.H{"status": "error", "code": code, "message": message})
}
