package service

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/repository"
)

var (
	ErrSupplyChainOutboxDispatcherDisabled    = errors.New("supply-chain outbox dispatcher disabled")
	ErrSupplyChainOutboxDispatcherUnavailable = errors.New("supply-chain outbox dispatcher unavailable")
)

type SupplyChainOutboxSendRequest struct {
	TenantID         uint
	DeliveryID       uint64
	IdempotencyKey   string
	AttemptKey       string
	NotificationID   string
	EventID          string
	PairID           string
	RecipientID      uint64
	EmployeeUserID   uint
	Channel          SupplyChainNotificationTemplateChannel
	ChannelAccountID string
	ChannelIdentity  string
	TemplateVersion  uint32
	Title            string
	Body             string
	DetailLink       string
	PartIndex        uint
	PartCount        uint
}

type SupplyChainOutboxSendResult struct {
	Outcome     SupplyChainDeliveryOutcome
	NotSendable bool
	Reason      string
}

type SupplyChainOutboxSender interface {
	Send(context.Context, SupplyChainOutboxSendRequest) (SupplyChainOutboxSendResult, error)
}

type SupplyChainOutboxDispatchStore interface {
	ListDueSupplyChainOutboxDeliveries(context.Context, uint, time.Time, int) ([]model.SupplyChainOutboxDelivery, error)
	LoadSupplyChainOutboxDispatchContext(context.Context, uint, uint64) (*repository.SupplyChainOutboxDispatchContext, error)
	GetSupplyChainOutboxDelivery(context.Context, uint, uint64) (*model.SupplyChainOutboxDelivery, error)
	ApplySupplyChainDeliveryTransition(context.Context, repository.SupplyChainOutboxTransitionWrite) (*model.SupplyChainOutboxDelivery, *model.SupplyChainOutboxDeliveryHistory, error)
	ClaimSupplyChainOutboxDelivery(context.Context, repository.SupplyChainOutboxClaimWrite) (bool, error)
	ListExpiredSupplyChainOutboxClaims(context.Context, uint, time.Time, int) ([]model.SupplyChainOutboxDelivery, error)
}

type SupplyChainOutboxDispatcherConfig struct {
	Enabled              bool
	Store                SupplyChainOutboxDispatchStore
	Sender               SupplyChainOutboxSender
	VisibilityAuthorizer SupplyChainNotificationVisibilityAuthorizer
	LiveVerifier         SupplyChainNotificationLiveVerifier
	Now                  func() time.Time
	MaxAttempts          int
	Backoff              SupplyChainDeliveryBackoff
	BatchSize            int
	ClaimLease           time.Duration
}

type SupplyChainOutboxDispatchReport struct {
	TenantID  uint
	Listed    int
	Sent      int
	Delivered int
	Retried   int
	Failed    int
	Unknown   int
	Blocked   int
	Skipped   int
	Denied    int
	Conflicts int
	Recovered int
}

type SupplyChainOutboxDispatcher struct {
	config SupplyChainOutboxDispatcherConfig
}

func NewSupplyChainOutboxDispatcher(config SupplyChainOutboxDispatcherConfig) *SupplyChainOutboxDispatcher {
	if config.Now == nil {
		config.Now = time.Now
	}
	if config.MaxAttempts <= 0 {
		config.MaxAttempts = 3
	}
	if !supplyChainDeliveryBackoffValid(config.Backoff) {
		config.Backoff = SupplyChainDeliveryBackoff{BaseDelay: time.Minute, Multiplier: 2, MaxDelay: 10 * time.Minute}
	}
	if config.BatchSize <= 0 {
		config.BatchSize = 100
	}
	if config.ClaimLease <= 0 {
		config.ClaimLease = 5 * time.Minute
	}
	return &SupplyChainOutboxDispatcher{config: config}
}

func (dispatcher *SupplyChainOutboxDispatcher) RunOnce(ctx context.Context, tenantID uint) (SupplyChainOutboxDispatchReport, error) {
	report := SupplyChainOutboxDispatchReport{TenantID: tenantID}
	if dispatcher == nil || !dispatcher.config.Enabled {
		return report, ErrSupplyChainOutboxDispatcherDisabled
	}
	if dispatcher.config.Store == nil || dispatcher.config.Sender == nil || dispatcher.config.VisibilityAuthorizer == nil ||
		dispatcher.config.Now == nil {
		return report, ErrSupplyChainOutboxDispatcherUnavailable
	}
	if !supplyChainMatchRunTenantContext(ctx, tenantID) {
		return report, ErrSupplyChainOutboxDispatcherUnavailable
	}
	now := dispatcher.config.Now().UTC()
	expiredClaims, expiredErr := dispatcher.config.Store.ListExpiredSupplyChainOutboxClaims(ctx, tenantID, now, dispatcher.config.BatchSize)
	if expiredErr != nil {
		return report, expiredErr
	}
	for _, stale := range expiredClaims {
		if stale.TenantID != tenantID || stale.ID == 0 || stale.Status != "pending" || stale.ClaimToken == "" {
			report.Skipped++
			continue
		}
		_, _, recoverErr := dispatcher.config.Store.ApplySupplyChainDeliveryTransition(ctx, repository.SupplyChainOutboxTransitionWrite{
			TenantID: tenantID, DeliveryID: stale.ID,
			ExpectedStatus: stale.Status, ExpectedAttempts: int(stale.AttemptCount),
			ExpectedLastAttemptKey: stale.LastAttemptKey, ExpectedClaimToken: stale.ClaimToken,
			NextStatus: string(SupplyChainDeliveryUnknown), Attempts: int(stale.AttemptCount) + 1,
			LastAttemptKey: supplyChainOutboxAttemptKey(stale.IdempotencyKey, stale.AttemptCount),
			FailureCode:    SupplyChainDeliveryFailureClaimLeaseExpired,
			Outcome:        string(SupplyChainDeliveryOutcomeTimeout),
			AuditAction:    SupplyChainDeliveryAuditManualReconciliation,
			Reason:         "dispatch_claim_lease_expired_outcome_unknown",
			LastAttemptAt:  &now, OccurredAt: now,
		})
		if recoverErr != nil {
			if errors.Is(recoverErr, repository.ErrSupplyChainOutboxConflict) {
				report.Conflicts++
				continue
			}
			return report, recoverErr
		}
		report.Recovered++
	}
	partStore, hasPartStore := dispatcher.config.Store.(repository.SupplyChainOutboxPartStore)
	if hasPartStore {
		expiredParts, expiredPartErr := partStore.ListExpiredSupplyChainOutboxDeliveryPartClaims(ctx, tenantID, now, dispatcher.config.BatchSize)
		if expiredPartErr != nil {
			return report, expiredPartErr
		}
		for _, stale := range expiredParts {
			if stale.TenantID != tenantID || stale.DeliveryID == 0 || stale.PartIndex == 0 || stale.Status != "pending" || stale.ClaimToken == "" {
				report.Skipped++
				continue
			}
			attemptKey := supplyChainOutboxAttemptKey(stale.IdempotencyKey, stale.AttemptCount)
			_, _, recoverErr := partStore.ApplySupplyChainOutboxDeliveryPartTransition(ctx, repository.SupplyChainOutboxPartTransitionWrite{
				TenantID: tenantID, DeliveryID: stale.DeliveryID, PartIndex: stale.PartIndex,
				ExpectedStatus: stale.Status, ExpectedAttempts: int(stale.AttemptCount),
				ExpectedLastAttemptKey: stale.LastAttemptKey, ExpectedClaimToken: stale.ClaimToken,
				NextStatus: string(SupplyChainDeliveryUnknown), Attempts: int(stale.AttemptCount) + 1,
				LastAttemptKey: attemptKey, FailureCode: SupplyChainDeliveryFailureClaimLeaseExpired,
				Outcome: string(SupplyChainDeliveryOutcomeTimeout), AuditAction: SupplyChainDeliveryAuditManualReconciliation,
				Reason: "dispatch_claim_lease_expired_outcome_unknown", LastAttemptAt: &now, OccurredAt: now,
			})
			if recoverErr != nil {
				if errors.Is(recoverErr, repository.ErrSupplyChainOutboxConflict) {
					report.Conflicts++
					continue
				}
				return report, recoverErr
			}
			report.Recovered++
		}
	}
	deliveries, err := dispatcher.config.Store.ListDueSupplyChainOutboxDeliveries(ctx, tenantID, now, dispatcher.config.BatchSize)
	if err != nil {
		return report, err
	}
	report.Listed = len(deliveries)
	for _, listed := range deliveries {
		dispatchContext, loadErr := dispatcher.config.Store.LoadSupplyChainOutboxDispatchContext(ctx, tenantID, listed.ID)
		if loadErr != nil {
			report.Skipped++
			continue
		}
		if dispatchContext == nil || dispatchContext.Delivery.TenantID != tenantID || dispatchContext.Delivery.ID != listed.ID ||
			dispatchContext.Delivery.Status != string(SupplyChainDeliveryPending) {
			report.Skipped++
			continue
		}
		if dispatchContext.Delivery.NextAttemptAt != nil && dispatchContext.Delivery.NextAttemptAt.After(now) {
			report.Skipped++
			continue
		}
		attemptKey := supplyChainOutboxAttemptKey(dispatchContext.Delivery.IdempotencyKey, dispatchContext.Delivery.AttemptCount)
		if supplyChainOutboxDeliveryTerminal(SupplyChainDeliveryState(dispatchContext.Delivery.Status)) ||
			dispatchContext.Delivery.LastAttemptKey == attemptKey {
			report.Skipped++
			continue
		}
		rendered, detailLink, denial, preflightErr := dispatcher.preflight(ctx, tenantID, dispatchContext, now)
		if preflightErr != nil {
			return report, preflightErr
		}
		if denial != "" {
			if _, _, applyErr := dispatcher.applyOutcome(ctx, dispatchContext.Delivery, SupplyChainDeliveryOutcomePermanent, attemptKey, "", "preflight_"+denial, now); applyErr != nil {
				if errors.Is(applyErr, repository.ErrSupplyChainOutboxConflict) {
					report.Conflicts++
					continue
				}
				return report, applyErr
			}
			report.Denied++
			continue
		}
		if rendered.RenderMode == SupplyChainNotificationRenderModeMultipart || len(rendered.Parts) > 0 {
			if !hasPartStore {
				if _, _, applyErr := dispatcher.applyOutcome(ctx, dispatchContext.Delivery, SupplyChainDeliveryOutcomePermanent, attemptKey, "", "preflight_multipart_store_unavailable", now); applyErr != nil {
					if errors.Is(applyErr, repository.ErrSupplyChainOutboxConflict) {
						report.Conflicts++
						continue
					}
					return report, applyErr
				}
				report.Denied++
				continue
			}
			if dispatchErr := dispatcher.dispatchMultipartDelivery(ctx, tenantID, dispatchContext, rendered, detailLink, now, partStore, &report); dispatchErr != nil {
				return report, dispatchErr
			}
			continue
		}
		channel := SupplyChainNotificationTemplateChannel(dispatchContext.Event.GroupCode)
		request := SupplyChainOutboxSendRequest{
			TenantID: tenantID, DeliveryID: dispatchContext.Delivery.ID,
			IdempotencyKey: dispatchContext.Delivery.IdempotencyKey, AttemptKey: attemptKey,
			NotificationID: dispatchContext.Event.ID, EventID: dispatchContext.Event.ID,
			PairID: dispatchContext.Event.PairID, RecipientID: dispatchContext.Recipient.ID,
			EmployeeUserID: dispatchContext.Recipient.EmployeeUserID,
			Channel:        channel, ChannelAccountID: dispatchContext.Event.ChannelAccountID,
			ChannelIdentity: dispatchContext.Recipient.ChannelIdentity,
			TemplateVersion: uint32(dispatchContext.Event.TemplateVersion),
			Title:           rendered.Title, Body: rendered.Body, DetailLink: detailLink,
		}
		claimToken, claimTokenErr := supplyChainOutboxNewClaimToken()
		if claimTokenErr != nil {
			return report, claimTokenErr
		}
		claimed, claimErr := dispatcher.config.Store.ClaimSupplyChainOutboxDelivery(ctx, repository.SupplyChainOutboxClaimWrite{
			TenantID: tenantID, DeliveryID: dispatchContext.Delivery.ID, ClaimToken: claimToken,
			ExpectedAttempts:       int(dispatchContext.Delivery.AttemptCount),
			ExpectedLastAttemptKey: dispatchContext.Delivery.LastAttemptKey,
			Now:                    now, LeaseUntil: now.Add(dispatcher.config.ClaimLease),
		})
		if claimErr != nil {
			return report, claimErr
		}
		if !claimed {
			report.Conflicts++
			continue
		}
		sendResult, sendErr := dispatcher.config.Sender.Send(ctx, request)
		if sendResult.NotSendable {
			reason := strings.TrimSpace(sendResult.Reason)
			if reason == "" {
				reason = "not_sendable"
			}
			updated, _, applyErr := dispatcher.applyOutcome(ctx, dispatchContext.Delivery, SupplyChainDeliveryOutcomePermanent, attemptKey, claimToken, "blocked_"+reason, now)
			if applyErr != nil {
				if errors.Is(applyErr, repository.ErrSupplyChainOutboxConflict) {
					report.Conflicts++
					continue
				}
				return report, applyErr
			}
			report.Blocked++
			if updated != nil && updated.Status == string(SupplyChainDeliveryFailed) {
				report.Failed++
			}
			continue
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
		updated, _, applyErr := dispatcher.applyOutcome(ctx, dispatchContext.Delivery, outcome, attemptKey, claimToken, reason, now)
		if applyErr != nil {
			if errors.Is(applyErr, repository.ErrSupplyChainOutboxConflict) {
				report.Conflicts++
				continue
			}
			return report, applyErr
		}
		switch SupplyChainDeliveryState(updated.Status) {
		case SupplyChainDeliverySent:
			report.Sent++
		case SupplyChainDeliveryDelivered:
			report.Delivered++
		case SupplyChainDeliveryFailed:
			report.Failed++
		case SupplyChainDeliveryUnknown:
			report.Unknown++
		case SupplyChainDeliveryPending:
			report.Retried++
		default:
			report.Skipped++
		}
	}
	return report, nil
}

func (dispatcher *SupplyChainOutboxDispatcher) applyOutcome(ctx context.Context, delivery model.SupplyChainOutboxDelivery, outcome SupplyChainDeliveryOutcome, attemptKey, claimToken, reason string, now time.Time) (*model.SupplyChainOutboxDelivery, *model.SupplyChainOutboxDeliveryHistory, error) {
	state := SupplyChainDeliveryState(delivery.Status)
	if !supplyChainDeliveryStateKnown(state) || delivery.TenantID == 0 || delivery.ID == 0 || strings.TrimSpace(attemptKey) == "" {
		return nil, nil, ErrInvalidSupplyChainDeliveryTransition
	}
	transition, err := EvaluateSupplyChainDeliveryTransition(SupplyChainDeliveryTransitionInput{
		Current: SupplyChainDeliveryRecord{
			State: state, Attempts: int(delivery.AttemptCount),
			LastAttemptKey: delivery.LastAttemptKey, FailureCode: delivery.FailureCode,
		},
		Now: now, Outcome: outcome, AttemptKey: attemptKey,
		MaxAttempts: dispatcher.config.MaxAttempts, Backoff: dispatcher.config.Backoff,
	})
	if err != nil {
		return nil, nil, err
	}
	write := repository.SupplyChainOutboxTransitionWrite{
		TenantID: delivery.TenantID, DeliveryID: delivery.ID,
		ExpectedStatus: delivery.Status, ExpectedAttempts: int(delivery.AttemptCount),
		ExpectedLastAttemptKey: delivery.LastAttemptKey, ExpectedClaimToken: claimToken,
		NextStatus: string(transition.NextState), Attempts: transition.Attempts,
		LastAttemptKey: transition.LastAttemptKey, FailureCode: transition.FailureCode,
		Outcome: string(outcome), AuditAction: transition.AuditAction,
		Reason: reason, OccurredAt: now,
	}
	if !transition.NextAttemptAt.IsZero() {
		nextAttemptAt := transition.NextAttemptAt.UTC()
		write.NextAttemptAt = &nextAttemptAt
	}
	if transition.Attempts > int(delivery.AttemptCount) {
		write.LastAttemptAt = &now
	} else {
		write.LastAttemptAt = delivery.LastAttemptAt
	}
	return dispatcher.config.Store.ApplySupplyChainDeliveryTransition(ctx, write)
}

func (dispatcher *SupplyChainOutboxDispatcher) preflight(ctx context.Context, tenantID uint, dispatchContext *repository.SupplyChainOutboxDispatchContext, now time.Time) (SupplyChainNotificationRenderedNotification, string, string, error) {
	if dispatchContext.Delivery.TenantID != tenantID || dispatchContext.Recipient.TenantID != tenantID ||
		dispatchContext.Event.TenantID != tenantID || dispatchContext.Pair.TenantID != tenantID ||
		dispatchContext.BuyerItem.TenantID != tenantID || dispatchContext.SellerItem.TenantID != tenantID {
		return SupplyChainNotificationRenderedNotification{}, "", "tenant_mismatch", nil
	}
	if dispatchContext.Recipient.NotificationID != dispatchContext.Event.ID || dispatchContext.Recipient.EmployeeUserID == 0 ||
		strings.TrimSpace(dispatchContext.Recipient.ChannelIdentity) == "" || dispatchContext.Recipient.IdentityVersion == 0 ||
		dispatchContext.Employee.TenantID != tenantID || dispatchContext.Employee.ID != dispatchContext.Recipient.EmployeeUserID ||
		dispatchContext.Employee.Status != 1 || !dispatchContext.Employee.Enabled {
		return SupplyChainNotificationRenderedNotification{}, "", "recipient_not_current", nil
	}
	if dispatchContext.Event.PairID == "" || dispatchContext.Event.ChannelAccountID == "" ||
		!supplyChainOutboxNotificationChannelValid(dispatchContext.Event.GroupCode) ||
		dispatchContext.Event.GroupVersion == 0 || dispatchContext.Event.TemplateVersion == 0 ||
		dispatchContext.Event.ViewLevel != SupplyChainNotificationSafeTaskView ||
		dispatchContext.Event.Status != "pending" {
		return SupplyChainNotificationRenderedNotification{}, "", "event_not_current", nil
	}
	pair := dispatchContext.Pair
	if pair.Status != "pending" && pair.Status != "notified" && pair.Status != "accepted" {
		return SupplyChainNotificationRenderedNotification{}, "", "pair_not_current", nil
	}
	if pair.InvalidatedAt != nil || pair.BuyerItemID == "" || pair.SellerItemID == "" || pair.BuyerItemID == pair.SellerItemID ||
		pair.BuyerRevision == 0 || pair.SellerRevision == 0 || pair.MatchScopeID == nil || pair.MatchScopeVersion == nil ||
		strings.TrimSpace(*pair.MatchScopeID) == "" || *pair.MatchScopeVersion == 0 {
		return SupplyChainNotificationRenderedNotification{}, "", "pair_not_current", nil
	}
	if denial := supplyChainOutboxItemDenial(tenantID, dispatchContext.BuyerItem, dispatchContext.BuyerRevision, dispatchContext.BuyerEvidence, model.SupplyChainRoleBuyer, pair.BuyerItemID, pair.BuyerRevision, now); denial != "" {
		return SupplyChainNotificationRenderedNotification{}, "", denial, nil
	}
	if denial := supplyChainOutboxItemDenial(tenantID, dispatchContext.SellerItem, dispatchContext.SellerRevision, dispatchContext.SellerEvidence, model.SupplyChainRoleSeller, pair.SellerItemID, pair.SellerRevision, now); denial != "" {
		return SupplyChainNotificationRenderedNotification{}, "", denial, nil
	}
	buyerContext := dispatchContext.BuyerAccount
	sellerContext := dispatchContext.SellerAccount
	if buyerContext == nil || sellerContext == nil {
		return SupplyChainNotificationRenderedNotification{}, "", "account_not_current", nil
	}
	if denial := supplyChainOutboxAccountDenial(tenantID, dispatchContext.BuyerItem.SourceAccountID, buyerContext); denial != "" {
		return SupplyChainNotificationRenderedNotification{}, "", denial, nil
	}
	if denial := supplyChainOutboxAccountDenial(tenantID, dispatchContext.SellerItem.SourceAccountID, sellerContext); denial != "" {
		return SupplyChainNotificationRenderedNotification{}, "", denial, nil
	}
	var eventAccount *repository.SupplyChainNotificationAccountContext
	if buyerContext.Binding.ChannelAccountID == dispatchContext.Event.ChannelAccountID {
		eventAccount = buyerContext
	} else if sellerContext.Binding.ChannelAccountID == dispatchContext.Event.ChannelAccountID {
		eventAccount = sellerContext
	} else {
		return SupplyChainNotificationRenderedNotification{}, "", "event_not_current", nil
	}
	if eventAccount.Group.Version != dispatchContext.Event.GroupVersion {
		return SupplyChainNotificationRenderedNotification{}, "", "group_version_changed", nil
	}
	memberCurrent := false
	for _, snapshot := range eventAccount.Snapshots {
		if snapshot.TenantID == tenantID && snapshot.ChannelAccountID == dispatchContext.Event.ChannelAccountID &&
			snapshot.GroupID == eventAccount.Group.GroupID && snapshot.GroupVersion == eventAccount.Group.Version &&
			snapshot.EmployeeUserID == dispatchContext.Recipient.EmployeeUserID &&
			snapshot.ChannelIdentity == dispatchContext.Recipient.ChannelIdentity &&
			strings.EqualFold(strings.TrimSpace(snapshot.IdentitySource), dispatchContext.Event.GroupCode) {
			memberCurrent = true
			break
		}
	}
	if !memberCurrent {
		return SupplyChainNotificationRenderedNotification{}, "", "group_membership_not_current", nil
	}
	if denial := supplyChainOutboxScopeDenial(tenantID, dispatchContext, buyerContext, sellerContext, now); denial != "" {
		return SupplyChainNotificationRenderedNotification{}, "", denial, nil
	}
	if dispatchContext.TemplateState != nil && dispatchContext.TemplateState.Disabled {
		return SupplyChainNotificationRenderedNotification{}, "", "template_disabled", nil
	}
	if dispatchContext.Template == nil || dispatchContext.Template.TenantID != tenantID ||
		dispatchContext.Template.TemplateKey != dispatchContext.Event.GroupCode ||
		dispatchContext.Template.Version != uint(dispatchContext.Event.TemplateVersion) ||
		dispatchContext.Template.Status == "draft" {
		return SupplyChainNotificationRenderedNotification{}, "", "template_unavailable", nil
	}
	variables, policy, renderMode, templateErr := supplyChainOutboxTemplateDetails(dispatchContext.Template)
	if templateErr != nil {
		return SupplyChainNotificationRenderedNotification{}, "", "template_schema_invalid", nil
	}
	template := SupplyChainNotificationTemplate{
		TenantID: dispatchContext.Template.TenantID, Channel: SupplyChainNotificationTemplateChannel(dispatchContext.Template.TemplateKey),
		Version: uint32(dispatchContext.Template.Version), Title: dispatchContext.Template.Title,
		Body: dispatchContext.Template.Body, Variables: variables,
		SensitivityPolicy: policy, RenderMode: renderMode,
	}
	if templateErr := supplyChainOutboxValidateTemplate(template, policy); templateErr != nil {
		return SupplyChainNotificationRenderedNotification{}, "", "template_schema_invalid", nil
	}
	fullContent := policy == SupplyChainNotificationSensitivityPolicyFullLead || supplyChainOutboxVariablesUseFullContent(variables)
	usesConciseVariables := supplyChainOutboxVariablesUseConcise(variables)
	legacyFullContent := (fullContent && !usesConciseVariables) || supplyChainOutboxVariablesUseLegacyFullContent(variables)
	buyerTarget := supplyChainVisibilitySideForStored(&repository.SupplyChainMatchStoredItem{
		Item: dispatchContext.BuyerItem, Revision: dispatchContext.BuyerRevision, Evidence: dispatchContext.BuyerEvidence,
	})
	sellerTarget := supplyChainVisibilitySideForStored(&repository.SupplyChainMatchStoredItem{
		Item: dispatchContext.SellerItem, Revision: dispatchContext.SellerRevision, Evidence: dispatchContext.SellerEvidence,
	})
	var summariesAuthorized bool
	autoOwnerPath := false
	if repository.IsSupplyChainAutoGroupIDForTenant(tenantID, eventAccount.Group.GroupID) {
		autoOwnerPath = true
		authorized, authorizeErr := dispatcher.autoOwnerSummariesAuthorized(ctx, tenantID, dispatchContext)
		if authorizeErr != nil || !authorized {
			summariesAuthorized = false
		} else {
			summariesAuthorized = true
		}
	} else {
		visibility, err := dispatcher.config.VisibilityAuthorizer.AuthorizeSupplyChainNotificationVisibility(ctx, SupplyChainNotificationVisibilityRequest{
			TenantID: tenantID, EmployeeUserID: dispatchContext.Recipient.EmployeeUserID,
			GroupID: eventAccount.Group.GroupID, GroupVersion: eventAccount.Group.Version,
			Buyer: buyerTarget, Seller: sellerTarget,
		})
		if err != nil {
			return SupplyChainNotificationRenderedNotification{}, "", "acl_unverified", nil
		}
		summariesAuthorized = supplyChainOutboxVisibilityComplete(visibility, len(buyerTarget.Sources), len(sellerTarget.Sources))
	}
	detailLink := supplyChainNotificationDetailLink(ctx, dispatchContext.Event.ID, dispatchContext.Recipient.ID)
	if fullContent {
		fullLink, ok := supplyChainNotificationFullDetailLink(ctx, dispatchContext.Event.ID, dispatchContext.Recipient.ID)
		if !ok {
			return SupplyChainNotificationRenderedNotification{}, "", "detail_url_unavailable", nil
		}
		detailLink = fullLink
	}
	buyerSummary := ""
	sellerSummary := ""
	if summariesAuthorized {
		buyerSummary = supplyChainOutboxItemSummary(dispatchContext.BuyerItem, dispatchContext.BuyerRevision)
		sellerSummary = supplyChainOutboxItemSummary(dispatchContext.SellerItem, dispatchContext.SellerRevision)
	} else if fullContent || supplyChainOutboxTemplateDeclaresSummaries(dispatchContext.Template) {
		return SupplyChainNotificationRenderedNotification{}, "", "acl_unverified", nil
	}
	runtimeValues := map[string]string{
		SupplyChainNotificationDispatchVariableDetailURL: detailLink,
		SupplyChainNotificationVariableBuyerSummary:      buyerSummary,
		SupplyChainNotificationVariableSellerSummary:     sellerSummary,
	}
	if legacyFullContent {
		fullValues, denial := dispatcher.supplyChainFullContentRuntimeValues(ctx, tenantID, dispatchContext, autoOwnerPath, now)
		if denial != "" {
			return SupplyChainNotificationRenderedNotification{}, "", denial, nil
		}
		for name, value := range fullValues {
			runtimeValues[name] = value
		}
	}
	if usesConciseVariables {
		conciseValues, denial := dispatcher.supplyChainConciseRuntimeValues(ctx, tenantID, dispatchContext, autoOwnerPath, detailLink, now)
		if denial != "" {
			return SupplyChainNotificationRenderedNotification{}, "", denial, nil
		}
		for name, value := range conciseValues {
			runtimeValues[name] = value
		}
	}
	rendered, err := supplyChainOutboxRenderTemplate(tenantID, SupplyChainNotificationTemplateChannel(dispatchContext.Event.GroupCode), dispatchContext.Template, dispatchContext.Event.ID, runtimeValues)
	if err != nil {
		return SupplyChainNotificationRenderedNotification{}, "", "template_render_failed", nil
	}
	return rendered, detailLink, "", nil
}

func supplyChainNotificationDetailLink(ctx context.Context, eventID string, recipientID uint64) string {
	path := "/supply-chain/notifications/" + eventID + "/recipients/" + strconv.FormatUint(recipientID, 10)
	base := supplyChainNotificationFrontendBaseURL(ctx)
	if base == "" {
		return path
	}
	return base + "/#/" + strings.TrimPrefix(path, "/")
}

func supplyChainNotificationFrontendBaseURL(ctx context.Context) string {
	candidates := []string{
		strings.TrimSpace(GlobalConfigParam().GetString(ctx, "urls", "frontend_url", "")),
		strings.TrimSpace(os.Getenv("FRONTEND_URL")),
	}
	for _, candidate := range candidates {
		base := strings.TrimRight(candidate, "/")
		parsed, err := url.Parse(base)
		if err != nil || !strings.EqualFold(parsed.Scheme, "https") || parsed.Host == "" || parsed.User != nil || len(parsed.Query()) > 0 || parsed.Fragment != "" {
			continue
		}
		return base
	}
	return ""
}

func (dispatcher *SupplyChainOutboxDispatcher) autoOwnerSummariesAuthorized(
	ctx context.Context,
	tenantID uint,
	dispatchContext *repository.SupplyChainOutboxDispatchContext,
) (bool, error) {
	if dispatcher == nil || dispatcher.config.LiveVerifier == nil || dispatchContext == nil {
		return false, nil
	}
	employeeUserID := dispatchContext.Recipient.EmployeeUserID
	buyerOwned, err := dispatcher.config.LiveVerifier.VerifySupplyChainAccountOwnedByEmployee(
		ctx, tenantID, dispatchContext.BuyerItem.SourceAccountID, employeeUserID,
	)
	if err != nil {
		return false, err
	}
	sellerOwned, err := dispatcher.config.LiveVerifier.VerifySupplyChainAccountOwnedByEmployee(
		ctx, tenantID, dispatchContext.SellerItem.SourceAccountID, employeeUserID,
	)
	if err != nil || (!buyerOwned && !sellerOwned) {
		return false, err
	}
	if len(dispatchContext.BuyerEvidence) == 0 || len(dispatchContext.SellerEvidence) == 0 {
		return false, nil
	}
	for _, evidence := range dispatchContext.BuyerEvidence {
		current, currentErr := dispatcher.config.LiveVerifier.VerifySupplyChainNotificationSourceCurrent(
			ctx, tenantID, dispatchContext.BuyerItem, dispatchContext.BuyerRevision.Revision, evidence,
		)
		if currentErr != nil || !current {
			return false, currentErr
		}
	}
	for _, evidence := range dispatchContext.SellerEvidence {
		current, currentErr := dispatcher.config.LiveVerifier.VerifySupplyChainNotificationSourceCurrent(
			ctx, tenantID, dispatchContext.SellerItem, dispatchContext.SellerRevision.Revision, evidence,
		)
		if currentErr != nil || !current {
			return false, currentErr
		}
	}
	return true, nil
}

func supplyChainOutboxItemDenial(tenantID uint, item model.SupplyChainItem, revision model.SupplyChainItemRevision, evidence []model.SupplyChainItemEvidence, role, expectedItemID string, expectedRevision uint, now time.Time) string {
	if item.TenantID != tenantID || item.ID == "" || item.ID != expectedItemID || item.Role != role ||
		item.Status != model.SupplyChainStatusActive || repository.SupplyChainItemVisibleRevision(item) != expectedRevision ||
		strings.TrimSpace(item.CustomerID) == "" || strings.TrimSpace(item.SourceAccountID) == "" ||
		revision.TenantID != tenantID || revision.ItemID != item.ID || revision.Revision != expectedRevision {
		return "item_not_current"
	}
	if supplyChainMatchRuntimeStoredItemStateReason(&repository.SupplyChainMatchStoredItem{
		Item: item, Revision: revision, Evidence: evidence,
	}, tenantID, now) != "" {
		return "item_not_current"
	}
	if len(evidence) == 0 {
		return "item_evidence_missing"
	}
	for _, row := range evidence {
		if row.TenantID != tenantID || row.ItemID != item.ID || row.ItemRevision != expectedRevision ||
			strings.TrimSpace(row.SourceType) == "" {
			return "item_evidence_not_current"
		}
	}
	return ""
}

func supplyChainOutboxAccountDenial(tenantID uint, expectedAccountID string, accountContext *repository.SupplyChainNotificationAccountContext) string {
	if accountContext == nil {
		return "account_not_current"
	}
	binding := accountContext.Binding
	group := accountContext.Group
	assignment := accountContext.Assignment
	if binding.TenantID != tenantID || binding.ChannelAccountID != expectedAccountID || !binding.Enabled ||
		binding.Version == 0 || strings.TrimSpace(binding.AccountGroupID) == "" || binding.AccountGroupVersion == 0 {
		return "binding_not_current"
	}
	if accountContext.Agent.TenantID != tenantID || accountContext.Agent.ID != binding.AgentID ||
		accountContext.Agent.Status != model.SupplyChainStatusActive || accountContext.Agent.Version == 0 {
		return "agent_not_active"
	}
	if group.TenantID != tenantID || group.GroupID != binding.AccountGroupID || group.Version == 0 || group.Version != binding.AccountGroupVersion {
		return "group_version_changed"
	}
	if assignment.TenantID != tenantID || assignment.ChannelAccountID != expectedAccountID ||
		assignment.GroupID != group.GroupID || assignment.GroupVersion != group.Version {
		return "group_assignment_not_current"
	}
	parsed, err := strconv.ParseUint(expectedAccountID, 10, 32)
	if err != nil || parsed == 0 || accountContext.Account.TenantID != tenantID || uint64(accountContext.Account.ID) != parsed {
		return "account_not_current"
	}
	if len(accountContext.Snapshots) == 0 {
		return "group_membership_not_current"
	}
	for _, snapshot := range accountContext.Snapshots {
		if snapshot.TenantID != tenantID || snapshot.ChannelAccountID != expectedAccountID ||
			snapshot.GroupID != group.GroupID || snapshot.GroupVersion != group.Version ||
			strings.TrimSpace(snapshot.ChannelIdentity) == "" ||
			!supplyChainOutboxNotificationChannelValid(snapshot.IdentitySource) {
			return "group_membership_not_current"
		}
	}
	return ""
}

func supplyChainOutboxNotificationChannelValid(channel string) bool {
	switch SupplyChainNotificationTemplateChannel(strings.ToLower(strings.TrimSpace(channel))) {
	case SupplyChainNotificationChannelInApp, SupplyChainNotificationChannelWeCom, SupplyChainNotificationChannelFeishu, SupplyChainNotificationChannelTelegram:
		return true
	default:
		return false
	}
}

func supplyChainOutboxScopeDenial(tenantID uint, dispatchContext *repository.SupplyChainOutboxDispatchContext, buyerContext, sellerContext *repository.SupplyChainNotificationAccountContext, now time.Time) string {
	scope := dispatchContext.Scope
	pair := dispatchContext.Pair
	if scope == nil || scope.TenantID != tenantID || scope.ID != strings.TrimSpace(*pair.MatchScopeID) ||
		scope.Version != *pair.MatchScopeVersion || scope.Status != model.SupplyChainStatusActive ||
		scope.GrantedToGroupID == "" || scope.GroupVersion == 0 ||
		(scope.EffectiveAt != nil && now.Before(*scope.EffectiveAt)) ||
		(scope.ExpiresAt != nil && !now.Before(*scope.ExpiresAt)) {
		return "scope_not_current"
	}
	if scope.AgentID > 0 && scope.GrantedToGroupID != repository.SupplyChainAgentAutoGroupID(tenantID, scope.AgentID) {
		return "scope_not_current"
	}
	var rawAccounts []string
	if err := json.Unmarshal([]byte(scope.AccountIDsJSON), &rawAccounts); err != nil || len(rawAccounts) == 0 {
		return "scope_not_current"
	}
	accounts := make(map[string]bool, len(rawAccounts))
	for _, accountID := range rawAccounts {
		accountID = strings.TrimSpace(accountID)
		if accountID == "" {
			return "scope_not_current"
		}
		accounts[accountID] = true
	}
	if !accounts[dispatchContext.BuyerItem.SourceAccountID] || !accounts[dispatchContext.SellerItem.SourceAccountID] {
		return "scope_not_current"
	}
	if scope.AgentID > 0 {
		for _, accountContext := range []*repository.SupplyChainNotificationAccountContext{buyerContext, sellerContext} {
			if scope.GrantedToGroupID != accountContext.Group.GroupID ||
				scope.GroupVersion != accountContext.Group.Version ||
				accountContext.Binding.AgentID != scope.AgentID {
				return "scope_not_current"
			}
		}
	}
	return ""
}

func supplyChainOutboxVisibilityComplete(result SupplyChainNotificationVisibilityResult, buyerSources, sellerSources int) bool {
	sideComplete := func(side SupplyChainNotificationVisibilitySideResult, expectedSources int) bool {
		if !side.Proven || !side.Customer || !side.Item || expectedSources <= 0 || len(side.Sources) != expectedSources {
			return false
		}
		for _, visible := range side.Sources {
			if !visible {
				return false
			}
		}
		return true
	}
	return sideComplete(result.Buyer, buyerSources) && sideComplete(result.Seller, sellerSources)
}

func supplyChainOutboxTemplateDeclaresSummaries(revision *model.SupplyChainNotificationTemplateRevision) bool {
	if revision == nil {
		return false
	}
	var variables []SupplyChainNotificationVariableSchema
	if err := json.Unmarshal([]byte(revision.VariableSchemaJSON), &variables); err != nil {
		return true
	}
	for _, variable := range variables {
		if variable.Name == supplyChainNotificationVariableBuyerSummary || variable.Name == supplyChainNotificationVariableSellerSummary {
			return true
		}
	}
	return false
}

func supplyChainOutboxItemSummary(item model.SupplyChainItem, revision model.SupplyChainItemRevision) string {
	parts := []string{}
	add := func(v string) {
		v = strings.TrimSpace(v)
		if v != "" {
			parts = append(parts, v)
		}
	}
	add(revision.Title)
	add(revision.ProductServiceType)
	add(revision.Description)
	var price map[string]any
	if err := json.Unmarshal([]byte(revision.PriceJSON), &price); err == nil {
		if raw, _ := price["raw"].(string); strings.TrimSpace(raw) != "" {
			add("价格:" + raw)
		}
	}
	var tw map[string]any
	if err := json.Unmarshal([]byte(revision.TimeWindowJSON), &tw); err == nil {
		if raw, _ := tw["raw"].(string); strings.TrimSpace(raw) != "" {
			add("时间:" + raw)
		}
	}
	var loc map[string]any
	if err := json.Unmarshal([]byte(revision.LocationRemoteJSON), &loc); err == nil {
		if l, _ := loc["location"].(string); strings.TrimSpace(l) != "" {
			add("地点:" + l)
		}
	}
	if len(parts) == 0 {
		return item.ID
	}
	return strings.Join(parts, " | ")
}

func supplyChainOutboxTemplateDetails(revision *model.SupplyChainNotificationTemplateRevision) ([]SupplyChainNotificationVariableSchema, string, string, error) {
	if revision == nil || revision.TenantID == 0 || revision.Version == 0 {
		return nil, "", "", ErrSupplyChainNotificationTemplateInvalidSnapshot
	}
	var variables []SupplyChainNotificationVariableSchema
	if err := json.Unmarshal([]byte(revision.VariableSchemaJSON), &variables); err != nil {
		return nil, "", "", ErrSupplyChainNotificationTemplateInvalidSchema
	}
	policy := strings.TrimSpace(revision.SensitivityPolicy)
	renderMode := strings.TrimSpace(revision.RenderMode)
	if renderMode == "" {
		renderMode = SupplyChainNotificationRenderModeSingle
	}
	if !supplyChainNotificationRenderModeValid(renderMode) {
		return nil, "", "", ErrSupplyChainNotificationTemplateInvalidSchema
	}
	return variables, policy, renderMode, nil
}

func supplyChainOutboxVariablesUseFullContent(variables []SupplyChainNotificationVariableSchema) bool {
	for _, variable := range variables {
		if supplyChainNotificationVariableIsFullContent(variable.Name) {
			return true
		}
	}
	return false
}

func supplyChainOutboxVariablesUseConcise(variables []SupplyChainNotificationVariableSchema) bool {
	for _, variable := range variables {
		switch variable.Name {
		case SupplyChainNotificationVariableBuyerLead, SupplyChainNotificationVariableSellerLead,
			SupplyChainNotificationVariableBuyerEvidenceURL, SupplyChainNotificationVariableSellerEvidenceURL,
			SupplyChainNotificationVariableBuyerConversationURL, SupplyChainNotificationVariableSellerConversationURL:
			return true
		}
	}
	return false
}

func supplyChainOutboxVariablesUseLegacyFullContent(variables []SupplyChainNotificationVariableSchema) bool {
	for _, variable := range variables {
		switch variable.Name {
		case SupplyChainNotificationVariableBuyerProfile, SupplyChainNotificationVariableBuyerItems,
			SupplyChainNotificationVariableSellerProfile, SupplyChainNotificationVariableSellerItems,
			SupplyChainNotificationVariableMatchSummary:
			return true
		}
	}
	return false
}

func supplyChainOutboxValidateTemplate(template SupplyChainNotificationTemplate, policy string) error {
	if policy == SupplyChainNotificationSensitivityPolicySafeTask || policy == SupplyChainNotificationSensitivityPolicyFullLead {
		return validateSupplyChainNotificationRuntimeTemplate(template, policy)
	}
	if policy != "internal" {
		return supplyChainNotificationTemplateError(ErrSupplyChainNotificationTemplateInvalidSchema, template.TenantID, template.Channel, template.Version, "sensitivity_policy")
	}
	template.SensitivityPolicy = policy
	if err := validateSupplyChainNotificationTemplate(template); err != nil {
		return err
	}
	for _, variable := range template.Variables {
		if !supplyChainNotificationRuntimeVariableTypeAllowed(variable.Name, variable.Type) || supplyChainNotificationVariableIsFullContent(variable.Name) {
			return supplyChainNotificationTemplateError(ErrSupplyChainNotificationTemplateInvalidSchema, template.TenantID, template.Channel, template.Version, variable.Name)
		}
	}
	return nil
}

func supplyChainOutboxRenderTemplate(tenantID uint, channel SupplyChainNotificationTemplateChannel, revision *model.SupplyChainNotificationTemplateRevision, eventID string, runtimeValues map[string]string) (SupplyChainNotificationRenderedNotification, error) {
	if revision == nil || revision.TenantID != tenantID || revision.TemplateKey != string(channel) || revision.Version == 0 {
		return SupplyChainNotificationRenderedNotification{}, ErrSupplyChainNotificationTemplateInvalidSnapshot
	}
	variables, policy, renderMode, err := supplyChainOutboxTemplateDetails(revision)
	if err != nil {
		return SupplyChainNotificationRenderedNotification{}, err
	}
	registry := NewSupplyChainNotificationTemplateRegistry()
	if err := registry.CreateVersion(SupplyChainNotificationTemplate{
		TenantID: tenantID, Channel: channel, Version: uint32(revision.Version),
		Title: revision.Title, Body: revision.Body, Variables: variables,
		SensitivityPolicy: policy, RenderMode: renderMode,
	}); err != nil {
		return SupplyChainNotificationRenderedNotification{}, err
	}
	if err := registry.PublishVersion(tenantID, channel, uint32(revision.Version)); err != nil {
		return SupplyChainNotificationRenderedNotification{}, err
	}
	snapshot, err := registry.SnapshotVersion(tenantID, channel, uint32(revision.Version))
	if err != nil {
		return SupplyChainNotificationRenderedNotification{}, err
	}
	fields := supplyChainNotificationRuntimeFieldValuesAll(runtimeValues, snapshot.Variables)
	return RenderSupplyChainNotificationTemplate(snapshot, SupplyChainNotificationSafeViewModel{
		TenantID: tenantID, NotificationID: eventID, EventID: eventID, Fields: fields,
	})
}

func supplyChainOutboxAttemptKey(idempotencyKey string, attemptCount uint) string {
	sum := sha256.Sum256([]byte(fmt.Sprintf("%s|%d", strings.TrimSpace(idempotencyKey), attemptCount+1)))
	return "scd-" + hex.EncodeToString(sum[:])
}

func supplyChainOutboxNewClaimToken() (string, error) {
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}
	return "scd-claim-" + hex.EncodeToString(raw[:]), nil
}

func supplyChainOutboxDeliveryTerminal(state SupplyChainDeliveryState) bool {
	switch state {
	case SupplyChainDeliverySent, SupplyChainDeliveryDelivered, SupplyChainDeliveryFailed, SupplyChainDeliveryUnknown:
		return true
	default:
		return false
	}
}
