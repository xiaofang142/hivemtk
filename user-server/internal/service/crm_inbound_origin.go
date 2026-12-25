package service

import (
	"context"
	"encoding/json"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/sourcechannel"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/repository"
)

type inboundOriginRepository interface {
	FindMergedOrigin(context.Context, string) (*model.Customer, error)
	UpdateInboundOrigin(context.Context, string, func(*model.Customer) error) (*model.Customer, error)
}

func findInboundCustomer(ctx context.Context, customers repository.CustomerRepository, unifiedID string) (*model.Customer, error) {
	row, err := customers.GetByUnifiedID(ctx, unifiedID)
	if err != nil || row != nil {
		return row, err
	}
	if origins, ok := customers.(inboundOriginRepository); ok {
		return origins.FindMergedOrigin(ctx, unifiedID)
	}
	return nil, nil
}

func inboundTouchTime(hub *model.MessageHub) time.Time {
	if hub.OccurredAt != nil && !hub.OccurredAt.IsZero() {
		return *hub.OccurredAt
	}
	if !hub.SentAt.IsZero() {
		return hub.SentAt
	}
	return time.Now()
}

func recordCustomerTouch(row *model.Customer, at time.Time) {
	if row.FirstTouchAt == nil || at.Before(*row.FirstTouchAt) {
		row.FirstTouchAt = &at
	}
	if row.LastTouchAt == nil || at.After(*row.LastTouchAt) {
		row.LastTouchAt = &at
	}
}

func fillInboundOrigin(row, incoming *model.Customer, at time.Time, hub *model.MessageHub) {
	if row.Name == "" {
		row.Name = incoming.Name
	}
	if row.SourceChannel == "" {
		row.SourceChannel = sourcechannel.Normalize(incoming.SourceChannel)
	}
	if row.SourceAccountID == "" {
		row.SourceAccountID = incoming.SourceAccountID
	}
	if row.SourceConversationID == "" || row.SourceMessageID == "" && row.SourceConversationID == incoming.SourceConversationID {
		row.SourceConversationID = incoming.SourceConversationID
		row.SourceMessageID = incoming.SourceMessageID
	}
	if group := inboundGroupContext(hub); group != nil {
		row.CustomAttributes = mergeCustomerCustomAttributes(row.CustomAttributes, group)
	}
	recordCustomerTouch(row, at)
}

func recordInboundOrigin(ctx context.Context, customers repository.CustomerRepository, stored, incoming *model.Customer, hub *model.MessageHub) (*model.Customer, error) {
	if hub.Direction != "inbound" {
		return stored, nil
	}
	tid := tenant.WriteTenantID(ctx)
	if tid == 0 || tenant.IsSystemScope(ctx) || hub.TenantID != 0 && hub.TenantID != tid {
		return nil, ErrChannelTenantUnresolved
	}
	at := inboundTouchTime(hub)
	apply := func(row *model.Customer) error {
		if row.TenantID != tid {
			return ErrChannelTenantUnresolved
		}
		matches := func(origin *model.Customer) bool {
			return origin.UnifiedID == incoming.UnifiedID && (origin.SourceAccountID == "" || origin.SourceAccountID == incoming.SourceAccountID) && (origin.SourceChannel == "" || sourcechannel.Matches(origin.SourceChannel, incoming.SourceChannel) || isWebVisitorPlatform(origin.SourceChannel) && isWebVisitorPlatform(incoming.SourceChannel))
		}
		if (row.CRMOrigins == "" || row.CRMOrigins == "[]") && matches(row) {
			fillInboundOrigin(row, incoming, at, hub)
			return nil
		}
		origins, err := repository.CRMCustomerOrigins(ctx, row)
		if err != nil {
			return err
		}
		matched := false
		for i := range origins {
			if !matches(&origins[i]) {
				continue
			}
			fillInboundOrigin(&origins[i], incoming, at, hub)
			matched = true
			break
		}
		if !matched {
			if incoming.SourceAccountID == "" || incoming.UnifiedID == "" {
				return ErrChannelIdentityInvalid
			}
			added := *incoming
			added.ID, added.TenantID, added.CreatedAt, added.UpdatedAt = row.ID, tid, at, at
			applyLeadMiningIdentity(&added, added.SourceChannel, hub.SenderID)
			fillInboundOrigin(&added, incoming, at, hub)
			origins = append(origins, added)
		}
		encoded, err := json.Marshal(origins)
		if err != nil {
			return err
		}
		row.CRMOrigins = string(encoded)
		recordCustomerTouch(row, at)
		return nil
	}
	if origins, ok := customers.(inboundOriginRepository); ok {
		return origins.UpdateInboundOrigin(ctx, stored.ID, apply)
	}
	if err := apply(stored); err != nil {
		return nil, err
	}
	return stored, customers.Update(ctx, stored)
}
