package bridge

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"

	"hivemtk-user/internal/channelgw"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/service"
)

// 渠道网关身份收紧（F-S055-01 / F-S055-02 / F-S056-02）。
//
// identify_code 是**账号级**凭据。只证明"某个租户"就放行，等于把账号级凭据升级成
// 租户级万能凭据：持有任一账号识别码即可读/ack/注入同租户其它账号的消息。
// 本文件把身份收紧到账号行，并只输出一个规范键（内部 channel_accounts.id），
// 供 WS register 与 HTTP outbox/ack/SSE/ingest 共用。
//
// 判据：
//  1. identify_code → 唯一账号行（resolveBridgeIdentity 已证明租户/账号归属；
//     tenant_binding.go 的账号引用映射负责把平台标识显式解析成行 ID，歧义拒绝）；
//  2. 请求自报的 channel（别名归一后）必须等于账号行所属渠道；
//  3. 返回 AccountID = 内部账号行 ID 的十进制串：入站落库、出站认领、ack 回写
//     共用同一个键，平台标识原文绝不进入该位置（否则 ClaimOutbound 永远匹配不到
//     用内部 ID 写入的 message_hub.account_id，表现为"连接健康但零下发"）。
//
// 没有识别码时：多租户一律拒绝（fail-closed）；off 模式（单机、无识别码部署）
// 返回 nil identity，由调用方保持改造前的自证行为。
//
// 本文件刻意与 tenant_binding.go 分开：后者是并发改动区，WS/HTTP 的身份收紧
// 不改写它的租户判定主体。

// 身份解析的失败形态。这些消息会原样回给渠道端，所以只用稳定短句说明「该改什么」，
// 不拼接 DB/内部包原文。
var (
	// ErrBridgeIdentityUnavailable 请求没有可用的账号级凭据，无法确认账号归属。
	ErrBridgeIdentityUnavailable = errors.New("缺少有效的账号识别码，无法确认账号归属")
	// ErrBridgeIdentityMismatch 请求自报的渠道/账号与识别码解析结果不一致。
	ErrBridgeIdentityMismatch = errors.New("请求的渠道/账号与识别码不一致")
)

// bridgeIdentityError 把 resolver 的内部错误收敛成对客户端稳定的两类拒绝原因。
func bridgeIdentityError(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, service.ErrChannelIdentityAmbiguous),
		errors.Is(err, service.ErrChannelIdentityUnresolved),
		errors.Is(err, service.ErrChannelIdentityInvalid),
		errors.Is(err, service.ErrChannelIdentityLegacyUnmatched),
		errors.Is(err, service.ErrChannelTenantUnresolved):
		return ErrBridgeIdentityMismatch
	default:
		return err
	}
}

// bridgeAccountRefConflicts 判断请求自报的账号引用是否指向"另一个"账号行。
//
// 为什么需要它：桥接扩展上报的 account_id 常见是第三方平台标识（小红书用户 ID、
// QQ 号、SageX 账号），纯数字也可能是 QQ 号而不是本系统 channel_accounts.id。
// 因此**不能按格式判冲突**，只能在识别码证明的租户内显式映射回账号行：
//
//	命中同一行        → same=true（数值平台 ID/别名/识别码都收敛到同一账号）
//	命中另一行        → conflict=true（真正的越权声明，调用方必须拒绝）
//	一行都没命中      → 两者皆 false（只是客户端提示，保留识别码解析出的内部账号）
//
// 返回 conflict 的解析故障（仓储不可用/主数据不一致）按 fail-closed 处理。
func bridgeAccountRefConflicts(ctx context.Context, tenantID, accountID uint, ref string) (same bool, conflict bool) {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return false, false
	}
	if ref == strconv.FormatUint(uint64(accountID), 10) {
		return true, false
	}
	other, err := service.NewChannelResolver().ResolveByAccountRef(tenant.WithTenantID(ctx, tenantID), "", ref)
	switch {
	case err == nil && other != nil:
		if other.AccountID == accountID {
			return true, false
		}
		return false, true
	case errors.Is(err, service.ErrChannelIdentityAmbiguous):
		return false, true
	case errors.Is(err, service.ErrChannelIdentityUnresolved),
		errors.Is(err, service.ErrChannelIdentityLegacyUnmatched):
		// 未命中任何账号行：平台标识提示，不构成冲突，也不能覆盖内部账号。
		return false, false
	default:
		return false, true
	}
}

// BridgeRequestIdentity 把请求自报的 (channel, account_id) 收紧到 identify_code
// 证明的账号行。返回值 ctx 携带租户（on 模式），identity 为 nil 表示该部署没有
// 账号级凭据（off 模式），error 非 nil 时调用方必须拒绝请求。
func BridgeRequestIdentity(r *http.Request, channel, accountID string) (context.Context, *channelgw.BoundIdentity, error) {
	rctx := context.Background()
	if r != nil {
		rctx = r.Context()
	}
	normChannel := NormalizeBridgeChannel(channel)
	assertedAccount := strings.TrimSpace(accountID)

	identifyCode := bridgeIdentifyHintFromRequest(r)
	if identifyCode == "" {
		if tenant.IsMultiTenant() {
			return rctx, nil, ErrBridgeIdentityUnavailable
		}
		// off 模式无识别码：保持旧语义（不产生账号级身份）。
		return rctx, nil, nil
	}

	// resolveBridgeIdentity 是唯一的识别码 → 账号行解析点（HTTP 与 WS 共用）：
	// 它负责租户自证、渠道别名归一，以及 tenant_binding.go 里平台标识 → 行 ID 的
	// 显式映射（映射到另一行即 ErrBridgeTenantAmbiguous）。
	ctx2, _, identity, err := resolveBridgeIdentity(rctx, normChannel, assertedAccount, "", identifyCode)
	if err != nil {
		return rctx, nil, bridgeIdentityError(err)
	}
	if identity == nil || identity.TenantID == 0 {
		return rctx, nil, ErrBridgeIdentityUnavailable
	}
	canonicalChannel := NormalizeBridgeChannel(identity.Channel)
	if canonicalChannel == "" {
		return rctx, nil, ErrBridgeIdentityUnavailable
	}
	// 识别码只在它自己的渠道内授权；渠道不一致不再当作"客户端提示"。
	if normChannel != "" && canonicalChannel != normChannel {
		return rctx, nil, ErrBridgeIdentityMismatch
	}
	// 规范键必须是内部账号行 ID 的十进制串：识别码解析不出账号行时宁可不放行，
	// 也不能把平台标识当认领键（那正是"连接健康但零下发"的成因）。
	if _, perr := strconv.ParseUint(identity.AccountID, 10, 64); perr != nil {
		return rctx, nil, ErrBridgeIdentityUnavailable
	}
	return ctx2, &channelgw.BoundIdentity{
		TenantID:   identity.TenantID,
		Channel:    canonicalChannel,
		AccountID:  identity.AccountID,
		AccountRef: assertedAccount,
	}, nil
}

// BridgeWSIdentityForRequest 是渠道网关 WS 传输的身份绑定入口（由 router 注入，
// 契约见 channelgw.WSTransport.TenantBinder）。
//
// WS 的 register 帧必须同时给出 channel 与 account_id；缺一不可（与 HTTP 的
// "识别码可补全"不同：WS 的连接身份要在建连时一次钉死）。
func BridgeWSIdentityForRequest(r *http.Request, channel, accountID string) (context.Context, *channelgw.BoundIdentity, error) {
	if strings.TrimSpace(channel) == "" || strings.TrimSpace(accountID) == "" {
		ctx := context.Background()
		if r != nil {
			ctx = r.Context()
		}
		if bridgeIdentifyHintFromRequest(r) == "" && !tenant.IsMultiTenant() {
			return ctx, nil, nil
		}
		return ctx, nil, ErrBridgeIdentityMismatch
	}
	return BridgeRequestIdentity(r, channel, accountID)
}

// BindBridgeRequestIdentity 是 HTTP 入口的统一身份收紧步骤（gin 版）：
//  1. 自报 (channel, account_id) → identify_code 证明的账号行；
//  2. 明显不一致 → 返回 error，调用方写 4xx，不落任何写；
//  3. 一致/仅为平台别名 → 返回规范 (channel, account_id)，并把租户与身份写回请求上下文。
//
// 没有识别码时退回既有租户自证（off 模式/内网逃生阀），不产生账号级身份。
func BindBridgeRequestIdentity(c *gin.Context, channel, accountID string) (string, string, error) {
	if c == nil || c.Request == nil {
		return channel, accountID, ErrBridgeIdentityUnavailable
	}
	ctx, identity, err := BridgeRequestIdentity(c.Request, channel, accountID)
	if err != nil {
		return channel, accountID, err
	}
	if identity == nil {
		if _, terr := bindBridgeTenant(c, channel, accountID); terr != nil {
			return channel, accountID, terr
		}
		return channel, accountID, nil
	}
	setBridgeIdentity(c, &BridgeResolvedIdentity{
		TenantID:     identity.TenantID,
		Channel:      identity.Channel,
		AccountID:    identity.AccountID,
		IdentifyCode: strings.TrimSpace(bridgeIdentifyHintFromRequest(c.Request)),
	})
	c.Request = c.Request.WithContext(ctx)
	return identity.Channel, identity.AccountID, nil
}
