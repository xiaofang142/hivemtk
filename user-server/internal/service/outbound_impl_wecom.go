package service

import (
	"context"
	"errors"
	"os"
	"strconv"
	"strings"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
)

func validWeComMember(member string) bool {
	return member != "" && strings.TrimSpace(member) == member && !strings.EqualFold(member, "@all") && !strings.ContainsAny(member, "|\r\n\x00")
}

func weComOutboundDisabled() bool {
	return os.Getenv("WECOM_DISABLE_OUTBOUND") == "1" || os.Getenv("IS_TEST_MODE") == "1" && os.Getenv("WECOM_ALLOW_OUTBOUND") != "1"
}

func weComSettlementContext(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
}

func (s *WebhookService) outboundWeCom(ctx context.Context, req *OutboundRequest) *OutboundResult {
	fail := func(err error) *OutboundResult {
		req.Fail(err)
		return &OutboundResult{Unknown: errors.Is(err, errWeComReceiptUnknown)}
	}
	accountID, err := strconv.ParseUint(req.AccountID, 10, 64)
	if err != nil || accountID == 0 || s.integration == nil || s.integration.wecom == nil || weComOutboundDisabled() {
		return fail(preSendFailure(ChannelWeCom, CategoryBadRequest, "企业微信应用未配置或已禁止下发"))
	}
	row := req.Hub
	if row == nil || row.ID == 0 || row.Platform != model.ChannelWeCom || row.AccountID != req.AccountID || row.TenantID == 0 || row.TenantID != tenant.WriteTenantID(ctx) || row.Direction != "outbound" || row.Status != OutboundStatusPending || row.Content != req.Content || strings.TrimSpace(req.Content) == "" || len(req.Content) > 2048 {
		return fail(preSendFailure(ChannelWeCom, CategoryBadRequest, "企业微信需要匹配的待发记录和 2048 字节以内的正文"))
	}
	member, _ := row.Extra["wecom_member_id"].(string)
	if row.IsGroup {
		if strings.TrimSpace(row.GroupID) == "" || row.ConversationID != "wecom-group-"+req.AccountID+"-"+row.GroupID {
			return fail(preSendFailure(ChannelWeCom, CategoryBadRequest, "企业微信应用群回复缺少匹配的群会话"))
		}
	} else if !validWeComMember(member) || member != row.ReceiverID || row.ConversationID != "wecom-"+req.AccountID+"-"+member {
		return fail(preSendFailure(ChannelWeCom, CategoryBadRequest, "企业微信应用回复只能发送给原会话成员"))
	}
	account, err := s.integration.repo.GetByID(ctx, uint(accountID))
	if err != nil || account == nil || account.TenantID != row.TenantID || account.Status != 1 || account.LoginState == WeComLoginBanned || account.AgentID <= 0 || account.CorpID == "" || account.AgentSecret == "" && account.CorpSecret == "" {
		return fail(preSendFailure(ChannelWeCom, CategoryAuth, "企业微信应用不可用或凭据不完整"))
	}
	if row.IsAIReply && (!account.WebhookEnabled || !account.AIAgentEnabled) {
		return fail(preSendFailure(ChannelWeCom, CategoryBadRequest, "企业微信应用已关闭回调或自动回复"))
	}
	if row.IsAIReply && s.ingressSvc != nil {
		lockTarget := member
		if row.IsGroup {
			lockTarget = row.GroupID
		}
		if locked, _ := s.ingressSvc.IsSessionHumanLocked(ctx, inboxAISessionID(row.Platform, row.AccountID, lockTarget)); locked {
			return fail(preSendFailure(ChannelWeCom, CategoryBadRequest, "企业微信会话已由人工接管"))
		}
	}
	reserved, err := s.integration.repo.ConsumeQuotaAtomic(ctx, account.ID, 1)
	if err != nil {
		return fail(err)
	}
	if !reserved {
		return fail(preSendFailure(ChannelWeCom, CategoryQuotaExhausted, "企业微信账号配额不足或已停用"))
	}
	var msgID string
	if row.IsGroup {
		msgID, err = s.integration.wecom.SendAppChatMessage(ctx, account, row.GroupID, req.Content)
	} else if isWeComExternalRecipient(row, member) {
		msgID, err = s.integration.wecom.SendMessage(ctx, account, &WeComSendMessageRequest{ToUser: member, MsgType: "text", Content: req.Content})
	} else {
		msgID, err = s.integration.wecom.SendAppMessage(ctx, account, &WeComSendMessageRequest{ToUser: member, MsgType: "text", Content: req.Content})
		if err != nil && !errors.Is(err, errWeComReceiptUnknown) {
			if externalMsgID, externalErr := s.integration.wecom.SendMessage(ctx, account, &WeComSendMessageRequest{ToUser: member, MsgType: "text", Content: req.Content}); externalErr == nil {
				msgID, err = externalMsgID, nil
			}
		}
	}
	if err != nil {
		if errors.Is(err, errWeComReceiptUnknown) {
			req.Fail(unknownDeliveryFailure(ChannelWeCom, err.Error()))
			return &OutboundResult{Unknown: true}
		}
		settlementCtx, cancel := weComSettlementContext(ctx)
		defer cancel()
		if releaseErr := s.integration.repo.ReleaseApplicationQuota(settlementCtx, account.ID); releaseErr != nil {
			return fail(errors.Join(err, releaseErr))
		}
		return fail(err)
	}
	return sentOutboundResult("text", msgID)
}

func isWeComExternalRecipient(row *model.MessageHub, member string) bool {
	if row != nil && row.Extra != nil {
		if external, ok := row.Extra["wecom_external_contact"].(bool); ok && external {
			return true
		}
	}
	return strings.HasPrefix(member, "wm") || strings.HasPrefix(member, "wo")
}
