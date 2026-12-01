package service

import (
	"context"
	"strconv"
	"strings"
	"time"

	"hivemtk-user/internal/capregistry"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/repository"

	"gorm.io/gorm"
)

// bridgeAccountLookup / bridgeChannelLookup 只取授权所需的只读方法，便于单测注入。
type bridgeAccountLookup interface {
	GetByID(ctx context.Context, tenantID, id uint) (*model.ChannelAccount, error)
}

type bridgeChannelLookup interface {
	GetByID(ctx context.Context, tenantID, id uint) (*model.Channel, error)
}

// NewBridgeAccountOutboundAuthorizer 校验桥接渠道发消息的租户与账号归属。
//
// 桥接私信发送只要求「本租户的启用账号 + 渠道匹配」，不依赖电商能力矩阵里的
// merchant_connections / capability_evidences；退款、售后、直接调用平台 API 等
// 外部写操作仍走 capregistry 的严格证据门禁。
func NewBridgeAccountOutboundAuthorizer() BridgeCapabilityAuthorizer {
	return newBridgeAccountOutboundAuthorizer(
		repository.NewChannelAccountRepository(),
		repository.NewChannelRepository(),
	)
}

// NewBridgeAccountOutboundAuthorizerForDB 用显式句柄构造，供启动期后台任务使用。
func NewBridgeAccountOutboundAuthorizerForDB(gormDB *gorm.DB) BridgeCapabilityAuthorizer {
	return newBridgeAccountOutboundAuthorizer(
		repository.NewChannelAccountRepositoryWithDB(gormDB),
		repository.NewChannelRepositoryWithDB(gormDB),
	)
}

func newBridgeAccountOutboundAuthorizer(accounts bridgeAccountLookup, channels bridgeChannelLookup) BridgeCapabilityAuthorizer {
	return func(ctx context.Context, channel, accountID, msgType string, _ time.Time) error {
		normalized := NormalizeChannelType(channel)
		if normalized == "" || !isBridgeChannel(normalized) {
			return bridgeAuthDenied("unknown_capability")
		}
		if _, ok := tenant.FromContext(ctx); !ok || tenant.IsSystemScope(ctx) {
			return bridgeAuthDenied("tenant_scope_invalid")
		}
		id, err := strconv.ParseUint(strings.TrimSpace(accountID), 10, 64)
		if err != nil || id == 0 {
			return bridgeAuthDenied("capability_mapping_missing")
		}
		tenantID, _ := tenant.FromContext(ctx)
		acc, err := accounts.GetByID(ctx, tenantID, uint(id))
		if err != nil {
			return bridgeAuthDenied("capability_storage_unavailable")
		}
		if acc == nil {
			return bridgeAuthDenied("capability_mapping_missing")
		}
		if acc.Status != 1 {
			return bridgeAuthDenied("account_disabled")
		}
		ch, err := channels.GetByID(ctx, tenantID, acc.ChannelID)
		if err != nil {
			return bridgeAuthDenied("capability_storage_unavailable")
		}
		if ch == nil || NormalizeChannelType(ch.Code) != normalized {
			return bridgeAuthDenied("account_channel_mismatch")
		}
		return nil
	}
}

func bridgeAuthDenied(reason string) error {
	return &capregistry.SubmissionDeniedError{ReasonCode: reason}
}
