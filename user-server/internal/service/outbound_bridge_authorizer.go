package service

import (
	"context"
	"strconv"
	"strings"
	"time"

	"hivemtk-user/internal/capregistry"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/sourcechannel"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/repository"
)

type bridgeAccountLookup interface {
	GetByID(ctx context.Context, tenantID, id uint) (*model.ChannelAccount, error)
}

func NewBridgeAccountOutboundAuthorizer() BridgeCapabilityAuthorizer {
	return NewBridgeAccountOutboundAuthorizerWithRepositories(repository.NewChannelAccountRepository())
}

func NewBridgeAccountOutboundAuthorizerWithRepositories(accounts bridgeAccountLookup) BridgeCapabilityAuthorizer {
	return newBridgeAccountOutboundAuthorizer(accounts)
}

func newBridgeAccountOutboundAuthorizer(accounts bridgeAccountLookup) BridgeCapabilityAuthorizer {
	return func(ctx context.Context, channel, accountID, msgType string, _ time.Time) error {
		normalized := sourcechannel.Normalize(channel)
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
		accountGroup := normalizeServiceGroupCode(acc.GroupCode)
		requestedGroup := normalizeServiceGroupCode(normalized)
		if accountGroup == "" || accountGroup != requestedGroup {
			return bridgeAuthDenied("account_channel_mismatch")
		}
		return nil
	}
}

func bridgeAuthDenied(reason string) error {
	return &capregistry.SubmissionDeniedError{ReasonCode: reason}
}
