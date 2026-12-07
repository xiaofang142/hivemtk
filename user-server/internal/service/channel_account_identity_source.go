package service

import (
	"context"
	"strconv"
	"strings"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/repository"
)

// ChannelAccountIdentitySource 从 channel_accounts 取本账号在平台上的身份标记。
//
// 只返回「自己是谁」这一客观事实（展示名 + 头像），不参与方向判定本身：
// 判定逻辑集中在 ResolveInboundDirection，便于单独测试与复用。
//
// 账号自身头像当前无独立字段，退而使用 self_identify_name 作名称锚点；
// 头像锚点由扩展在阶段二补报后，通过 Extra 的 self_avatar 传入，无需改本函数签名之外的结构。
type ChannelAccountIdentitySource struct {
	accounts repository.ChannelAccountRepository
}

// NewChannelAccountIdentitySource 创建账号身份来源。
func NewChannelAccountIdentitySource(accounts repository.ChannelAccountRepository) *ChannelAccountIdentitySource {
	return &ChannelAccountIdentitySource{accounts: accounts}
}

// Resolve 按事件上的账号引用定位 channel_accounts 行，返回展示名与头像。
//
// account_id 在桥接族就是 channel_accounts.id（十进制字符串），解析失败时
// 返回空值而不是报错：方向裁决允许降级为 unknown，不该让身份读取失败阻断入库。
func (s *ChannelAccountIdentitySource) Resolve(ctx context.Context, event *model.MessageEvent) (string, string) {
	if s == nil || s.accounts == nil || event == nil {
		return "", ""
	}
	if event.Extra != nil {
		if v, ok := event.Extra["self_avatar"].(string); ok && strings.TrimSpace(v) != "" {
			// 扩展已显式上报账号自身头像：直接采用（阶段二能力）。
			name := ""
			if n, ok := event.Extra["self_name"].(string); ok {
				name = strings.TrimSpace(n)
			}
			return name, strings.TrimSpace(v)
		}
	}
	rawID := strings.TrimSpace(resolveAccountID(event))
	if rawID == "" {
		return "", ""
	}
	id, err := strconv.ParseUint(rawID, 10, 64)
	if err != nil || id == 0 {
		return "", ""
	}
	tenantID, ok := tenant.FromContext(ctx)
	if !ok {
		return "", ""
	}
	account, err := s.accounts.GetByID(ctx, tenantID, uint(id))
	if err != nil || account == nil {
		return "", ""
	}
	return strings.TrimSpace(account.SelfIdentifyName), strings.TrimSpace(account.SelfAvatar)
}

// WireServerDirection 把服务端自他裁决所需的身份来源装入入库服务。
func (s *InboxIngressService) WireServerDirection(source *ChannelAccountIdentitySource) {
	if s == nil || source == nil {
		return
	}
	s.identitySource = source.Resolve
}
