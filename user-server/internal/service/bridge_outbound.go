package service

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/dbstate"
	"hivemtk-user/internal/pkg/sourcechannel"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/utils/logger"

	"gorm.io/gorm"
)

var bridgeChannels = map[string]struct{}{}

// SetBridgeChannels 用 channelgw.Default 的渠道名集合重建白名单（B-5 运行时单一来源）。
// 由 bridge 包初始化时调用一次；names 为空时忽略（防止误清空白名单）。
func SetBridgeChannels(names []string) {
	if len(names) == 0 {
		logger.Errorf("[B-5] SetBridgeChannels called with empty names; keep previous whitelist")
		return
	}
	m := make(map[string]struct{}, len(names))
	for _, n := range names {
		if n == "" {
			continue
		}
		m[n] = struct{}{}
	}
	if len(m) == 0 {
		return
	}
	bridgeChannels = m
}

var errBridgeOutboundNotReady = errors.New("bridge outbound not ready: InboxIngressService not registered")

var globalInboxIngressService *InboxIngressService

// 出站统一走 GET /api/channelbus/outbox 轮询认领。

// SetGlobalInboxIngressService 由 router.Setup 在装配完成后调用一次。
func SetGlobalInboxIngressService(s *InboxIngressService) { globalInboxIngressService = s }

// GlobalInboxIngressService 读取桥接入站服务（装配前为 nil）
func GlobalInboxIngressService() *InboxIngressService { return globalInboxIngressService }

// DeliverBridgeOutbound 出站入队（旧签名，等价于 DeliverBridgeOutboundWithReceipt 丢回执）。
func DeliverBridgeOutbound(ctx context.Context, channel, accountID, conversationID, msgType, content, eventID string) error {
	_, _, err := DeliverBridgeOutboundWithReceipt(ctx, channel, accountID, conversationID, msgType, content, eventID)
	return err
}

// DeliverBridgeOutboundWithReceipt 出站入队 + 回执。
// 返回：hubID = message_hub 行号；msgID = hub 行 MsgID（bridge 渠道的回执键，
// 发送时是占位内容哈希，平台号回写后由 UpdateMsgID 覆盖）。调用方应把这对值
// 透给上层响应（ProactiveReachResponse.HubID / MessageID），操作者才有可反查的凭据——
// Recall（IntegrationReachAdapter.Recall）正是按 msg_id 反查 hub 行的。
func DeliverBridgeOutboundWithReceipt(ctx context.Context, channel, accountID, conversationID, msgType, content, eventID string) (hubID uint64, msgID string, err error) {
	return DeliverBridgeOutboundMedia(ctx, channel, accountID, conversationID, msgType, content, "", eventID)
}

// DeliverBridgeOutboundMedia 带媒体出站入队。
//
// 下行媒体协议由 OutboxMessage.MediaURL 与扩展 sendOutbound 的 msgType/mediaUrl
// 分派共同承载：
//   - msgType 非 text 且 mediaURL 非空时，msg_id 用 typed 口径（ContentHashMsgIDTyped，
//     与扩展 typedContentHash 同构）：outbound 行的 content 也可能是「[图片]」占位符，
//     旧口径会让同会话两张图的 pending 行 msg_id 碰撞（ack 误翻、去重互吞）；
//   - 文本消息（msgType 空/text 或 mediaURL 空）与旧口径逐字节一致；
//   - mediaURL 统一 TruncateMediaURL（F2 列宽收口）。
func DeliverBridgeOutboundMedia(ctx context.Context, channel, accountID, conversationID, msgType, content, mediaURL, eventID string) (hubID uint64, msgID string, err error) {
	if channel == "" || conversationID == "" {
		return 0, "", fmt.Errorf("bridge outbound: channel/conversation_id required")
	}
	if !isBridgeChannel(channel) {
		return 0, "", fmt.Errorf("bridge: 不支持的桥接渠道 %q", channel)
	}
	if accountID == "" {
		tid, _ := tenant.FromContext(ctx)
		pick, perr := NewChannelDispatchService().PickAccount(ctx, DispatchPickInput{TenantID: tid, Channel: channel, ConversationID: conversationID})
		if perr != nil || pick == nil || pick.AccountID == 0 {
			return 0, "", fmt.Errorf("bridge outbound: account_id required: %v", perr)
		}
		accountID = strconv.FormatUint(uint64(pick.AccountID), 10)
	}
	if accountID == "" {
		return 0, "", fmt.Errorf("bridge outbound: channel/account_id/conversation_id required")
	}
	if undeliverable, reason := bridgeOutboundUndeliverable(accountID, conversationID); undeliverable {
		logger.Ctx(ctx).Warn().
			Str("module", "bridge").
			Str("channel", channel).
			Str("account_id", accountID).
			Str("conversation_id", conversationID).
			Str("reason", reason).
			Msg("bridge outbound target undeliverable; rejected before enqueue")
		return 0, "", fmt.Errorf("bridge outbound undeliverable: %s", reason)
	}
	// 网页私聊渠道（抖音/小红书等）输入框是纯文本：LLM 回复自带的 Markdown
	// 语法符号在入队前剥成纯文本，覆盖 AI 回复/SOP/触达/主动私信全部出站路径。
	if stripMarkdownForBridgeChannel(channel, msgType) {
		content = StripMarkdownForDM(content)
	}
	// 租户收口（2026-11-14 生产事故修复）：本函数的调用者遍布人工代发/主动触达/
	// 离线重放/CSAT/lead 私信等链路，部分后台 worker 的 ctx 不带租户——行会经
	// gorm default:1 落进 tenant 1，成为"认领查不到、管理台看不见"的双盲孤儿
	// （douyin 4610 实证）。ctx 无租户时按 (channel, account_id) 反查
	// bridge_accounts 归属租户并以 OnlyTenant 钉死（与入站 bindBridgeTenant 的
	// 自证口径同源）；反查不到则维持原样，由 DeliverOutbound 的 fail-closed 门
	// 显式拒绝——任何路径要么带对租户、要么出声失败，不再静默写孤儿。
	if tid, ok := tenant.FromContext(ctx); !ok || tid == 0 {
		if resolved, rerr := tenant.SingleTenantByKey(ctx, dbstate.Get(), "bridge_accounts",
			"group_code = ? AND account_id = ?", normalizeServiceGroupCode(channel), accountID); rerr == nil && resolved != 0 {
			ctx = tenant.OnlyTenant(ctx, resolved)
		}
	}
	if err := authorizeBridgeOutboundSubmit(ctx, channel, accountID, msgType); err != nil {
		return 0, "", err
	}
	if globalInboxIngressService == nil {
		return 0, "", errBridgeOutboundNotReady
	}
	mediaURL = model.TruncateMediaURL(strings.TrimSpace(mediaURL))
	if msgType == "" || strings.EqualFold(strings.TrimSpace(msgType), "text") {
		mediaURL = ""
	}
	// msgID 是命名返回值（回执键），此处用 = 赋值而非 :=。
	msgID = ContentHashMsgIDTyped(channel, conversationID, msgType, mediaURL, content)
	h := &model.MessageHub{
		// 显式写租户：不写就会落 gorm default:1，一律变成租户 1 的孤儿行
		// （上一段只对「ctx 无租户」做了反查，有租户时反而没落到行上）。
		TenantID:       tenant.WriteTenantID(ctx),
		MsgID:          msgID,
		GroupCode:      normalizeServiceGroupCode(channel),
		AccountID:      accountID,
		Direction:      "outbound",
		Status:         "pending",
		MsgType:        msgType,
		SenderID:       accountID,
		ReceiverID:     conversationID,
		Content:        content,
		MediaURL:       mediaURL,
		ConversationID: conversationID,
		IsAIReply:      false,
		IsRead:         true,
		SentAt:         time.Now(),
	}
	if globalInboxIngressService != nil && globalInboxIngressService.hubRepo != nil {
		if inboundRow, lookupErr := globalInboxIngressService.hubRepo.GetLastInboundInScope(ctx, channel, accountID, conversationID); lookupErr == nil && inboundRow != nil {
			h.IsGroup = inboundRow.IsGroup
			h.GroupID = inboundRow.GroupID
			targetExtra := model.JSONMap{}
			applyBridgeTargetExtra(targetExtra, inboundRow)
			if len(targetExtra) > 0 {
				h.Extra = targetExtra
			}
		} else if lookupErr != nil && !errors.Is(lookupErr, gorm.ErrRecordNotFound) {
			logger.Ctx(ctx).Debug().Err(lookupErr).
				Str("channel", channel).Str("account_id", accountID).Str("conversation_id", conversationID).
				Msg("bridge outbound target extra lookup skipped")
		}
	}
	if rawChannel := sourcechannel.Normalize(channel); rawChannel != "" && rawChannel != h.GroupCode {
		if existing, ok := h.Extra["source_channel"].(string); !ok || strings.TrimSpace(existing) == "" {
			if h.Extra == nil {
				h.Extra = model.JSONMap{}
			}
			h.Extra["source_channel"] = rawChannel
		}
	}
	if eventID != "" {
		logger.Ctx(ctx).Debug().
			Str("module", "bridge").
			Str("event_id", eventID).
			Str("msg_id", h.MsgID).
			Msg("bridge outbound enqueue with upstream event_id (for tracing only)")
	}
	if err := globalInboxIngressService.DeliverOutbound(ctx, h); err != nil {
		logger.Ctx(ctx).Error().Err(err).
			Str("module", "bridge").
			Str("channel", channel).
			Str("account_id", accountID).
			Str("conversation_id", conversationID).
			Msg("bridge outbound DeliverOutbound failed")
		return 0, "", err
	}

	return uint64(h.ID), h.MsgID, nil
}

func bridgeOutboundUndeliverable(accountID, conversationID string) (bool, string) {
	if accountID != "" && strings.HasSuffix(accountID, "-unknown") {
		return true, "placeholder-account"
	}
	return false, ""
}

func isBridgeChannel(channel string) bool {
	normalized := strings.ToLower(strings.TrimSpace(channel))
	if _, ok := bridgeChannels[normalized]; ok {
		return true
	}
	canonical := normalizeServiceGroupCode(normalized)
	if canonical == "" || len(bridgeChannels) == 0 {
		return false
	}
	for name := range bridgeChannels {
		if normalizeServiceGroupCode(name) == canonical {
			return true
		}
	}
	return false
}
