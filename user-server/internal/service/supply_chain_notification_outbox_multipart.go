package service

import (
	"context"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/repository"
)

func (dispatcher *SupplyChainOutboxDispatcher) dispatchMultipartDelivery(
	ctx context.Context,
	tenantID uint,
	dispatchContext *repository.SupplyChainOutboxDispatchContext,
	rendered SupplyChainNotificationRenderedNotification,
	detailLink string,
	now time.Time,
	partStore repository.SupplyChainOutboxPartStore,
	report *SupplyChainOutboxDispatchReport,
) error {
	if dispatchContext == nil || partStore == nil || report == nil || len(rendered.Parts) == 0 {
		return nil
	}
	delivery := dispatchContext.Delivery
	metadata := make([]repository.SupplyChainOutboxPartMetadata, 0, len(rendered.Parts))
	for index, part := range rendered.Parts {
		if part.Index != uint(index+1) || part.Total != uint(len(rendered.Parts)) {
			return dispatcher.denyMultipartPreflight(ctx, delivery, "preflight_multipart_content_invalid", now, report)
		}
		content := strings.TrimSpace(part.Title + "\n" + part.Body)
		metadata = append(metadata, repository.SupplyChainOutboxPartMetadata{
			PartIndex: uint(index + 1), PartCount: uint(len(rendered.Parts)),
			IdempotencyKey:    repository.SupplyChainOutboxPartIdempotencyKey(delivery.IdempotencyKey, uint(index+1)),
			ContentHash:       repository.SupplyChainOutboxPartContentHash(part.Title, part.Body),
			ContentRuneLength: uint(utf8.RuneCountInString(content)),
			ContentByteLength: uint(len(content)),
			TemplateVersion:   dispatchContext.Event.TemplateVersion,
			RenderMode:        SupplyChainNotificationRenderModeMultipart,
		})
	}
	parts, ensureErr := partStore.EnsureSupplyChainOutboxDeliveryParts(ctx, repository.SupplyChainOutboxPartEnsureWrite{
		TenantID: tenantID, DeliveryID: delivery.ID, Parts: metadata,
	})
	if ensureErr != nil {
		if errors.Is(ensureErr, repository.ErrSupplyChainOutboxConflict) || errors.Is(ensureErr, repository.ErrSupplyChainOutboxInvalid) || errors.Is(ensureErr, repository.ErrSupplyChainOutboxNotFound) {
			return dispatcher.denyMultipartPreflight(ctx, delivery, "preflight_multipart_content_conflict", now, report)
		}
		return ensureErr
	}
	if len(parts) != len(rendered.Parts) {
		return dispatcher.denyMultipartPreflight(ctx, delivery, "preflight_multipart_content_conflict", now, report)
	}
	channel := SupplyChainNotificationTemplateChannel(dispatchContext.Event.Channel)
	attemptedAny := false
	blockedAny := false
	conflictAny := false
	for _, part := range parts {
		switch part.Status {
		case "sent", "delivered":
			continue
		case "pending":
		default:
			break
		}
		if part.Status != "pending" {
			break
		}
		if part.NextAttemptAt != nil && part.NextAttemptAt.After(now) {
			break
		}
		attemptKey := supplyChainOutboxAttemptKey(part.IdempotencyKey, part.AttemptCount)
		if part.LastAttemptKey == attemptKey {
			break
		}
		claimToken, tokenErr := supplyChainOutboxNewClaimToken()
		if tokenErr != nil {
			return tokenErr
		}
		claimed, claimErr := partStore.ClaimSupplyChainOutboxDeliveryPart(ctx, repository.SupplyChainOutboxPartClaimWrite{
			TenantID: tenantID, DeliveryID: delivery.ID, PartIndex: part.PartIndex,
			ClaimToken: claimToken, ExpectedAttempts: int(part.AttemptCount),
			ExpectedLastAttemptKey: part.LastAttemptKey, Now: now,
			LeaseUntil: now.Add(dispatcher.config.ClaimLease),
		})
		if claimErr != nil {
			return claimErr
		}
		if !claimed {
			conflictAny = true
			report.Conflicts++
			break
		}
		renderedPart := rendered.Parts[part.PartIndex-1]
		request := SupplyChainOutboxSendRequest{
			TenantID: tenantID, DeliveryID: delivery.ID,
			IdempotencyKey: part.IdempotencyKey, AttemptKey: attemptKey,
			NotificationID: dispatchContext.Event.ID, EventID: dispatchContext.Event.ID,
			PairID: dispatchContext.Event.PairID, RecipientID: dispatchContext.Recipient.ID,
			EmployeeUserID: dispatchContext.Recipient.EmployeeUserID,
			Channel:        channel, ChannelAccountID: dispatchContext.Event.ChannelAccountID,
			ChannelIdentity: dispatchContext.Recipient.ChannelIdentity,
			TemplateVersion: uint32(dispatchContext.Event.TemplateVersion),
			Title:           renderedPart.Title, Body: renderedPart.Body, DetailLink: detailLink,
			PartIndex: part.PartIndex, PartCount: part.PartCount,
		}
		sendResult, sendErr := dispatcher.config.Sender.Send(ctx, request)
		attemptedAny = true
		if sendResult.NotSendable {
			reason := strings.TrimSpace(sendResult.Reason)
			if reason == "" {
				reason = "not_sendable"
			}
			_, applyErr := dispatcher.applyPartOutcome(ctx, part, SupplyChainDeliveryOutcomePermanent, attemptKey, claimToken, "blocked_"+reason, now, partStore)
			if applyErr != nil {
				if errors.Is(applyErr, repository.ErrSupplyChainOutboxConflict) {
					conflictAny = true
					report.Conflicts++
					break
				}
				return applyErr
			}
			blockedAny = true
			break
		}
		outcome := sendResult.Outcome
		reason := strings.TrimSpace(sendResult.Reason)
		if sendErr != nil {
			outcome = SupplyChainDeliveryOutcomeUnknown
			reason = "sender_error_outcome_unknown"
		}
		if outcome == "" || !supplyChainDeliveryOutcomeKnown(outcome) {
			outcome = SupplyChainDeliveryOutcomeUnknown
			reason = "sender_outcome_invalid"
		}
		if reason == "" {
			reason = string(outcome)
		}
		updated, applyErr := dispatcher.applyPartOutcome(ctx, part, outcome, attemptKey, claimToken, reason, now, partStore)
		if applyErr != nil {
			if errors.Is(applyErr, repository.ErrSupplyChainOutboxConflict) {
				conflictAny = true
				report.Conflicts++
				break
			}
			return applyErr
		}
		if updated == nil || updated.Status == "sent" || updated.Status == "delivered" {
			continue
		}
		break
	}
	parent, parentErr := dispatcher.config.Store.GetSupplyChainOutboxDelivery(ctx, tenantID, delivery.ID)
	if parentErr != nil {
		return parentErr
	}
	if blockedAny {
		report.Blocked++
	}
	if parent != nil {
		switch SupplyChainDeliveryState(parent.Status) {
		case SupplyChainDeliverySent:
			report.Sent++
		case SupplyChainDeliveryDelivered:
			report.Delivered++
		case SupplyChainDeliveryFailed:
			report.Failed++
		case SupplyChainDeliveryUnknown:
			report.Unknown++
		case SupplyChainDeliveryPending:
			if attemptedAny && !blockedAny && !conflictAny {
				report.Retried++
			} else if !attemptedAny && !blockedAny && !conflictAny {
				report.Skipped++
			}
		default:
			report.Skipped++
		}
	}
	return nil
}

func (dispatcher *SupplyChainOutboxDispatcher) denyMultipartPreflight(
	ctx context.Context,
	delivery model.SupplyChainOutboxDelivery,
	reason string,
	now time.Time,
	report *SupplyChainOutboxDispatchReport,
) error {
	attemptKey := supplyChainOutboxAttemptKey(delivery.IdempotencyKey, delivery.AttemptCount)
	if _, _, applyErr := dispatcher.applyOutcome(ctx, delivery, SupplyChainDeliveryOutcomePermanent, attemptKey, "", reason, now); applyErr != nil {
		if errors.Is(applyErr, repository.ErrSupplyChainOutboxConflict) {
			report.Conflicts++
			return nil
		}
		return applyErr
	}
	report.Denied++
	return nil
}

func (dispatcher *SupplyChainOutboxDispatcher) applyPartOutcome(
	ctx context.Context,
	part model.SupplyChainOutboxDeliveryPart,
	outcome SupplyChainDeliveryOutcome,
	attemptKey string,
	claimToken string,
	reason string,
	now time.Time,
	partStore repository.SupplyChainOutboxPartStore,
) (*model.SupplyChainOutboxDeliveryPart, error) {
	state := SupplyChainDeliveryState(part.Status)
	if !supplyChainDeliveryStateKnown(state) || part.TenantID == 0 || part.DeliveryID == 0 || part.PartIndex == 0 || strings.TrimSpace(attemptKey) == "" {
		return nil, ErrInvalidSupplyChainDeliveryTransition
	}
	transition, err := EvaluateSupplyChainDeliveryTransition(SupplyChainDeliveryTransitionInput{
		Current: SupplyChainDeliveryRecord{
			State: state, Attempts: int(part.AttemptCount),
			LastAttemptKey: part.LastAttemptKey, FailureCode: part.FailureCode,
		},
		Now: now, Outcome: outcome, AttemptKey: attemptKey,
		MaxAttempts: dispatcher.config.MaxAttempts, Backoff: dispatcher.config.Backoff,
	})
	if err != nil {
		return nil, err
	}
	write := repository.SupplyChainOutboxPartTransitionWrite{
		TenantID: part.TenantID, DeliveryID: part.DeliveryID, PartIndex: part.PartIndex,
		ExpectedStatus: part.Status, ExpectedAttempts: int(part.AttemptCount),
		ExpectedLastAttemptKey: part.LastAttemptKey, ExpectedClaimToken: claimToken,
		NextStatus: string(transition.NextState), Attempts: transition.Attempts,
		LastAttemptKey: transition.LastAttemptKey, FailureCode: transition.FailureCode,
		Outcome: string(outcome), AuditAction: transition.AuditAction,
		Reason: reason, OccurredAt: now,
	}
	if !transition.NextAttemptAt.IsZero() {
		nextAttemptAt := transition.NextAttemptAt.UTC()
		write.NextAttemptAt = &nextAttemptAt
	}
	if transition.Attempts > int(part.AttemptCount) {
		write.LastAttemptAt = &now
	} else {
		write.LastAttemptAt = part.LastAttemptAt
	}
	updated, _, applyErr := partStore.ApplySupplyChainOutboxDeliveryPartTransition(ctx, write)
	return updated, applyErr
}
