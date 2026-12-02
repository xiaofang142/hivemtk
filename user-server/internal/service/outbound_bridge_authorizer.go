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
)

type bridgeAccountLookup interface {
	GetByID(ctx context.Context, tenantID, id uint) (*model.ChannelAccount, error)
}

type bridgeChannelLookup interface {
	GetByID(ctx context.Context, tenantID, id uint) (*model.Channel, error)
}

func NewBridgeAccountOutboundAuthorizer() BridgeCapabilityAuthorizer {
	return NewBridgeAccountOutboundAuthorizerWithRepositories(
		repository.NewChannelAccountRepository(),
		repository.NewChannelRepository(),
	)
}

func NewBridgeAccountOutboundAuthorizerWithRepositories(
	accounts repository.ChannelAccountRepository,
	channels repository.ChannelRepository,
) BridgeCapabilityAuthorizer {
	return newBridgeAccountOutboundAuthorizer(
		accounts,
		channels,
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
		if ch == nil {
			if globals, ok := channels.(interface {
				GetGlobalByID(context.Context, uint) (*model.Channel, error)
			}); ok {
				ch, err = globals.GetGlobalByID(ctx, acc.ChannelID)
				if err != nil {
					return bridgeAuthDenied("capability_storage_unavailable")
				}
				if ch != nil && (ch.TenantID != repository.ChannelGlobalTenantID || ch.ID != acc.ChannelID) {
					return bridgeAuthDenied("account_channel_mismatch")
				}
			}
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
