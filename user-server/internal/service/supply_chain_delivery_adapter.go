package service

import (
	"context"
	"strings"
)

type SupplyChainProductionChannelTransport interface {
	SendSupplyChainNotification(context.Context, SupplyChainOutboxSendRequest) (SupplyChainOutboxSendResult, error)
}

type SupplyChainConfiguredChannelSenderConfig struct {
	Enabled   bool
	Channels  map[SupplyChainNotificationTemplateChannel]bool
	Transport SupplyChainProductionChannelTransport
}

type SupplyChainConfiguredChannelSender struct {
	config SupplyChainConfiguredChannelSenderConfig
}

func NewSupplyChainConfiguredChannelSender(config SupplyChainConfiguredChannelSenderConfig) *SupplyChainConfiguredChannelSender {
	return &SupplyChainConfiguredChannelSender{config: config}
}

func (sender *SupplyChainConfiguredChannelSender) Send(ctx context.Context, request SupplyChainOutboxSendRequest) (SupplyChainOutboxSendResult, error) {
	if sender == nil || !sender.config.Enabled {
		return SupplyChainOutboxSendResult{NotSendable: true, Reason: "production_channel_disabled"}, nil
	}
	if !sender.config.Channels[request.Channel] {
		return SupplyChainOutboxSendResult{NotSendable: true, Reason: "channel_not_enabled"}, nil
	}
	if sender.config.Transport == nil {
		return SupplyChainOutboxSendResult{NotSendable: true, Reason: "channel_transport_unavailable"}, nil
	}
	result, err := sender.config.Transport.SendSupplyChainNotification(ctx, request)
	if result.NotSendable {
		if strings.TrimSpace(result.Reason) == "" {
			result.Reason = "channel_not_sendable"
		}
		return result, err
	}
	if result.Outcome == "" || !supplyChainDeliveryOutcomeKnown(result.Outcome) {
		if err != nil {
			return SupplyChainOutboxSendResult{Outcome: SupplyChainDeliveryOutcomeUnknown, Reason: "transport_error_outcome_unknown"}, err
		}
		return SupplyChainOutboxSendResult{Outcome: SupplyChainDeliveryOutcomeUnknown, Reason: "transport_outcome_invalid"}, nil
	}
	return result, err
}
