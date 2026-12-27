package service

import (
	"context"
	"errors"
	"time"

	"hivemtk-user/internal/dto"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/repository"

	"hivemtk-user/internal/capregistry"
)

var (
	ErrOutboundClaimRejected = errors.New("outbound claim rejected")
	ErrOutboundClaimInvalid  = errors.New("outbound claim scope or fence invalid")
)

func validateOutboundClaim(ctx context.Context, platform, accountID string, claim dto.BridgeOutboundClaim) error {
	tid, ok := tenant.FromContext(ctx)
	if !ok || tid == 0 || tenant.IsSystemScope(ctx) || claim.TenantID != tid || platform == "" || accountID == "" || normalizeServiceGroupCode(claim.Platform) != normalizeServiceGroupCode(platform) || claim.AccountID != accountID || claim.MsgID == "" || claim.ConversationID == "" || claim.ClaimedAt.IsZero() || claim.PushAttempts <= 0 {
		return ErrOutboundClaimInvalid
	}
	return nil
}

func outboundClaimModel(claim dto.BridgeOutboundClaim) model.OutboundClaim {
	return model.OutboundClaim{TenantID: claim.TenantID, GroupCode: claim.Platform, AccountID: claim.AccountID, MsgID: claim.MsgID, ConversationID: claim.ConversationID, ClaimedAt: claim.ClaimedAt, PushAttempts: claim.PushAttempts}
}

func (s *InboxIngressService) CommitOutboundClaim(ctx context.Context, platform, accountID string, claim dto.BridgeOutboundClaim) error {
	if err := validateOutboundClaim(ctx, platform, accountID, claim); err != nil {
		return err
	}
	if s == nil || s.hubRepo == nil {
		return repository.ErrDBNotReady
	}
	identity := outboundClaimModel(claim)
	row, err := s.hubRepo.FindOutboundClaim(ctx, identity)
	if err != nil {
		return err
	}
	if row == nil {
		return ErrOutboundClaimRejected
	}
	delivery := NewOutboundDeliveryService(s.hubRepo, s.bridgeCapabilityAuthorizer())
	var granted bool
	_, err = delivery.withCapabilityPage(ctx, repository.OutboundDeliveryPage{ID: uint64(row.ID)}, func(rows []model.MessageHub, reader repository.CapabilityEvidenceRepository) ([]uint, error) {
		if len(rows) != 1 {
			return nil, ErrOutboundClaimRejected
		}
		if err := delivery.authorizeRow(ctx, capregistry.PersistentCapabilityResolver{Reader: reader, Verifier: delivery.verifier}, &rows[0]); err != nil {
			return nil, err
		}
		return []uint{rows[0].ID}, nil
	}, func(repo *repository.MessageHubRepository) error {
		var err error
		granted, err = repo.CommitOutboundClaim(ctx, identity, time.Now().Add(-InboxOutboundClaimTimeout))
		return err
	})
	if err != nil {
		return err
	}
	if !granted {
		return ErrOutboundClaimRejected
	}
	return nil
}

func (s *InboxIngressService) AckOutboundClaims(ctx context.Context, platform, accountID string, items []dto.BridgeOutboundAckItem) (*AckOutboundResult, error) {
	if s == nil || s.hubRepo == nil {
		return nil, repository.ErrDBNotReady
	}
	if len(items) == 0 {
		return nil, ErrOutboundClaimInvalid
	}
	type ackIdentity struct{ MsgID, ConversationID string }
	seen := make(map[ackIdentity]dto.BridgeOutboundAckItem, len(items))
	unique := make([]dto.BridgeOutboundAckItem, 0, len(items))
	for _, item := range items {
		if err := validateOutboundClaim(ctx, platform, accountID, item.BridgeOutboundClaim); err != nil || !model.IsBridgeAckTerminalStatus(item.Status) {
			return nil, ErrOutboundClaimInvalid
		}
		key := ackIdentity{item.MsgID, item.ConversationID}
		if previous, ok := seen[key]; ok {
			if previous != item {
				return nil, ErrOutboundClaimInvalid
			}
			continue
		}
		seen[key] = item
		unique = append(unique, item)
	}
	result := &AckOutboundResult{Items: make([]AckOutboundItem, 0, len(unique))}
	for _, item := range unique {
		row, applied, err := s.hubRepo.AckOutboundClaim(ctx, outboundClaimModel(item.BridgeOutboundClaim), item.Status, InboxOutboundClaimTimeout)
		if err != nil {
			return nil, err
		}
		ack := AckOutboundItem{MsgID: item.MsgID, ConversationID: item.ConversationID, Status: "stale_claim"}
		if row != nil && model.IsBridgeAckTerminalStatus(row.Status) {
			ack.TerminalStatus = row.Status
		}
		switch {
		case applied:
			result.AffectedCount++
			ack.Error = item.Error
			switch item.Status {
			case model.BridgeAckStatusDelivered:
				ack.Status = model.BridgeAckStatusAcked
				result.AckedItemsCount++
			case model.BridgeAckStatusFailed:
				ack.Status = model.BridgeAckStatusFailed
				result.FailedItemsCount++
			case model.BridgeAckStatusUnknown:
				ack.Status = model.BridgeAckStatusUnknown
				result.UnknownItemsCount++
			}
		case row != nil && row.Status == item.Status:
			ack.Status = model.BridgeAckStatusDuplicate
			result.DuplicateCount++
		default:
			result.NotInScopeCount++
		}
		result.Items = append(result.Items, ack)
	}
	return result, nil
}
