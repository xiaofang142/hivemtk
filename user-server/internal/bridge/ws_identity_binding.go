package bridge

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"hivemtk-user/internal/channelgw"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/service"
)

// 渠道网关 WS 的身份绑定（F-S055-01 / F-S055-02）。
//
// 与 HTTP 入口的 BridgeTenantForRequest 的关键差别：WS 连接的 (channel, account_id)
// 来自 register 帧（客户端自报），而 identify_code 是**账号级**凭据。只证明"某个租户"
// 就把连接放行，等于把账号级凭据升级成租户级万能凭据——持有任一账号识别码即可订阅、
// ack、注入同租户其它账号的消息。本文件把身份收紧到账号行，并且只输出一个规范键。
//
// 判据顺序：
//  1. 识别码 → 唯一账号行（ResolveTrusted 同时校验租户、渠道、账号引用、启停态）；
//     数值引用必须等于行 ID；平台标识（非数值）在该账号租户内显式解析回行 ID，
//     歧义/未命中一律拒绝。
//  2. register 帧自报的 channel（别名归一后）必须等于账号行所属渠道。
//  3. 返回 AccountID = 内部 channel_accounts.id 的十进制串：这是入站落库、出站认领、
//     ack 回写共用的唯一键，平台标识原文绝不进入该位置。
//
// 没有识别码时：多租户一律拒绝（fail-closed）；off 模式（单机、无识别码部署）
// 返回 nil identity，由传输层保持改造前的"帧自证"行为。
//
// 本文件刻意与 tenant_binding.go 分开：后者是并发改动区，WS 的身份收紧不改写它。

// WS 连接身份解析的失败形态。register_reject 的 reason 会原样回给渠道端，
// 因此只用稳定短句说明「该改什么」，不拼接 DB/内部包原文。
var (
	// ErrBridgeWSIdentityUnavailable 连接没有账号级凭据，无法确认账号归属。
	ErrBridgeWSIdentityUnavailable = errors.New("WS 连接缺少有效的账号识别码，无法确认账号归属")
	// ErrBridgeWSIdentityMismatch register 帧自报的渠道/账号与识别码解析结果不一致。
	ErrBridgeWSIdentityMismatch = errors.New("WS register 帧的渠道/账号与识别码不一致")
)

// wsIdentityError 把 resolver 的内部错误收敛成对客户端稳定的两类拒绝原因。
func wsIdentityError(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, service.ErrChannelIdentityAmbiguous),
		errors.Is(err, service.ErrChannelIdentityUnresolved),
		errors.Is(err, service.ErrChannelIdentityInvalid),
		errors.Is(err, service.ErrChannelIdentityLegacyUnmatched),
		errors.Is(err, service.ErrChannelTenantUnresolved):
		return ErrBridgeWSIdentityMismatch
	default:
		return err
	}
}

// BridgeWSIdentityForRequest 是渠道网关 WS 传输的身份绑定入口（由 router 注入，
// 契约见 channelgw.WSTransport.TenantBinder）。
func BridgeWSIdentityForRequest(r *http.Request, channel, accountID string) (context.Context, *channelgw.BoundIdentity, error) {
	rctx := context.Background()
	if r != nil {
		rctx = r.Context()
	}
	normChannel := NormalizeBridgeChannel(channel)
	assertedAccount := strings.TrimSpace(accountID)

	identifyCode := bridgeIdentifyHintFromRequest(r)
	if identifyCode == "" {
		if tenant.IsMultiTenant() {
			return rctx, nil, ErrBridgeWSIdentityUnavailable
		}
		// off 模式无识别码：保持旧语义（不产生账号级身份），由传输层沿用帧自报值。
		return rctx, nil, nil
	}
	if assertedAccount == "" {
		// register 帧必须给出账号（传输层已拦空值；这里防御直接调用）。
		return rctx, nil, ErrBridgeWSIdentityMismatch
	}

	// ResolveTrusted 一并完成：识别码 → 唯一账号行、ctx 租户与识别码租户冲突拒绝、
	// 账号引用（数值行 ID 或平台标识）必须指向同一行、渠道/账号启停态校验。
	resolved, err := service.NewChannelResolver().ResolveTrusted(rctx, identifyCode, "", assertedAccount)
	if err != nil {
		return rctx, nil, wsIdentityError(err)
	}
	if resolved == nil || resolved.TenantID == 0 || resolved.AccountID == 0 {
		return rctx, nil, ErrBridgeWSIdentityUnavailable
	}

	resolvedChannel := NormalizeBridgeChannel(resolved.ChannelCode)
	switch {
	case resolvedChannel == "sagex" || resolvedChannel == fmt.Sprintf("sagex-t%d", resolved.TenantID):
		// 历史 SageX 绑定只证明租户和账号，同一服务会上报 QQ、个人微信；
		// 渠道必须取连接自报的真实平台（与 resolveBridgeIdentity 同规则）。
		switch normChannel {
		case model.ChannelQQ, model.ChannelPersonalWX:
			resolvedChannel = normChannel
		default:
			return rctx, nil, ErrBridgeWSIdentityMismatch
		}
	case normChannel == "":
		return rctx, nil, ErrBridgeWSIdentityMismatch
	case normChannel != resolvedChannel:
		// 识别码只在它自己的渠道内授权；渠道不一致不再是"客户端提示"。
		return rctx, nil, ErrBridgeWSIdentityMismatch
	}

	identity := &channelgw.BoundIdentity{
		TenantID:   resolved.TenantID,
		Channel:    resolvedChannel,
		AccountID:  strconv.FormatUint(uint64(resolved.AccountID), 10),
		AccountRef: assertedAccount,
	}
	if !tenant.IsMultiTenant() {
		return rctx, identity, nil
	}
	// 已绑定且与识别码一致时沿用原 ctx；否则按识别码证明的租户派生内部读取 ctx。
	if tid, bound := tenant.FromContext(rctx); bound && tid == resolved.TenantID && !tenant.IsSystemScope(rctx) {
		return rctx, identity, nil
	}
	return bridgeResolvedTenantCtx(rctx, resolved.TenantID), identity, nil
}
