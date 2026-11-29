package bridge

import (
	"context"
	"errors"
	"strconv"
	"strings"
)

// validateHTTPIngestAccountRefs 在把批次字段收敛成识别码账号之前，核对客户端
// 自报的账号引用（顶层 + 每条消息）。
//
// 规则（与 bridgeAccountRefConflicts 同口径）：
//   - 等于 canonical / 等于客户端在传输层自报的同一个值 → 一致；
//   - 能解析到同租户另一个账号行 → 越权声明，整批拒绝；
//   - 解析不到账号行（第三方平台 ID/QQ 号/SageX 账号）→ 仅作提示放行，
//     后续统一收敛为 canonical，不改变落库账号；
//   - 无账号级身份（off 模式）时退回严格相等，避免旧路径混入其他账号。
func validateHTTPIngestAccountRefs(ctx context.Context, tenantID uint, canonical, asserted string, req *HTTPIngestRequest) error {
	if req == nil {
		return nil
	}
	if err := validateHTTPIngestAccountRef(ctx, tenantID, canonical, asserted, req.AccountID); err != nil {
		return err
	}
	for _, message := range req.Messages {
		if message == nil {
			continue
		}
		if err := validateHTTPIngestAccountRef(ctx, tenantID, canonical, asserted, message.AccountID); err != nil {
			return err
		}
	}
	return nil
}

func validateHTTPIngestAccountRef(ctx context.Context, tenantID uint, canonical, asserted, ref string) error {
	ref = strings.TrimSpace(ref)
	if ref == "" || ref == canonical {
		return nil
	}
	if asserted != "" && ref == strings.TrimSpace(asserted) {
		return nil
	}
	if tenantID != 0 {
		if accountID, err := strconv.ParseUint(canonical, 10, 64); err == nil {
			same, conflict := bridgeAccountRefConflicts(ctx, tenantID, uint(accountID), ref)
			if same {
				return nil
			}
			if conflict {
				return errors.New("ingest account scope mismatch")
			}
		}
	}
	// 无显式传输层声明时，未命中的标识只能当平台提示；有显式声明时，
	// 同一批次里出现另一个自报值属于 scope 冲突。
	if asserted == "" {
		return nil
	}
	return errors.New("ingest account scope mismatch")
}

// validateHTTPIngestScope 核对整批后才补齐字段，冲突批次不会先处理合法项。
// 空顶层会话保留同账号多会话批次；历史沿用其父消息的有效范围。
func validateHTTPIngestScope(req *HTTPIngestRequest, channel, accountID, conversationID string) error {
	if req == nil || channel == "" || accountID == "" {
		return errors.New("ingest scope required")
	}
	channel = NormalizeBridgeChannel(channel)
	if req.Channel != "" && NormalizeBridgeChannel(req.Channel) != channel {
		return errors.New("ingest channel scope mismatch")
	}
	if req.AccountID != "" && req.AccountID != accountID {
		return errors.New("ingest account scope mismatch")
	}
	if conversationID != "" && req.ConversationID != "" && req.ConversationID != conversationID {
		return errors.New("ingest conversation scope mismatch")
	}
	for _, message := range req.Messages {
		if message == nil {
			continue
		}
		if message.Channel != "" && NormalizeBridgeChannel(message.Channel) != channel {
			return errors.New("ingest message channel scope mismatch")
		}
		if message.AccountID != "" && message.AccountID != accountID {
			return errors.New("ingest message account scope mismatch")
		}
		if conversationID != "" && message.ConversationID != "" && message.ConversationID != conversationID {
			return errors.New("ingest message conversation scope mismatch")
		}
	}
	req.Channel, req.AccountID, req.ConversationID = channel, accountID, conversationID
	for _, message := range req.Messages {
		if message == nil {
			continue
		}
		message.Channel, message.AccountID = channel, accountID
		if message.ConversationID == "" {
			message.ConversationID = conversationID
		}
	}
	return nil
}
