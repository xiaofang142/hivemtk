package service

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
)

const SupplyChainNotificationDispatchVariableDetailURL = "detail_url"

type SupplyChainNotificationDispatchStatus string

const (
	SupplyChainNotificationDispatchStatusPlanned              SupplyChainNotificationDispatchStatus = "planned"
	SupplyChainNotificationDispatchStatusRejected             SupplyChainNotificationDispatchStatus = "rejected"
	SupplyChainNotificationDispatchStatusSkipped              SupplyChainNotificationDispatchStatus = "skipped"
	SupplyChainNotificationDispatchStatusManualReconciliation SupplyChainNotificationDispatchStatus = "manual_reconciliation_required"
)

type SupplyChainNotificationDispatchRejectionReason string

const (
	SupplyChainNotificationDispatchReasonInvalidRequest                SupplyChainNotificationDispatchRejectionReason = "invalid_request"
	SupplyChainNotificationDispatchReasonEmptyRecipientSet             SupplyChainNotificationDispatchRejectionReason = "empty_recipient_set"
	SupplyChainNotificationDispatchReasonDuplicateRecipient            SupplyChainNotificationDispatchRejectionReason = "duplicate_recipient"
	SupplyChainNotificationDispatchReasonChannelConfigurationMissing   SupplyChainNotificationDispatchRejectionReason = "channel_configuration_missing"
	SupplyChainNotificationDispatchReasonDuplicateChannelConfiguration SupplyChainNotificationDispatchRejectionReason = "duplicate_channel_configuration"
	SupplyChainNotificationDispatchReasonTenantMismatch                SupplyChainNotificationDispatchRejectionReason = "tenant_mismatch"
	SupplyChainNotificationDispatchReasonGroupVersionChanged           SupplyChainNotificationDispatchRejectionReason = "group_version_changed"
	SupplyChainNotificationDispatchReasonGroupMembershipNotCurrent     SupplyChainNotificationDispatchRejectionReason = "group_membership_not_current"
	SupplyChainNotificationDispatchReasonGroupMembershipUnproven       SupplyChainNotificationDispatchRejectionReason = "group_membership_unproven"
	SupplyChainNotificationDispatchReasonVisibilityProofUnproven       SupplyChainNotificationDispatchRejectionReason = "visibility_proof_unproven"
	SupplyChainNotificationDispatchReasonAuthorizationUnproven         SupplyChainNotificationDispatchRejectionReason = "authorization_unproven"
	SupplyChainNotificationDispatchReasonChannelIdentityMissing        SupplyChainNotificationDispatchRejectionReason = "channel_identity_missing"
	SupplyChainNotificationDispatchReasonChannelIdentityNotCurrent     SupplyChainNotificationDispatchRejectionReason = "channel_identity_not_current"
	SupplyChainNotificationDispatchReasonChannelIdentityDuplicate      SupplyChainNotificationDispatchRejectionReason = "channel_identity_duplicate"
	SupplyChainNotificationDispatchReasonTemplateUnavailable           SupplyChainNotificationDispatchRejectionReason = "template_unavailable"
	SupplyChainNotificationDispatchReasonTemplateDisabled              SupplyChainNotificationDispatchRejectionReason = "template_disabled"
	SupplyChainNotificationDispatchReasonTemplateRenderFailed          SupplyChainNotificationDispatchRejectionReason = "template_render_failed"
	SupplyChainNotificationDispatchReasonDeliveryAlreadySent           SupplyChainNotificationDispatchRejectionReason = "delivery_already_sent"
	SupplyChainNotificationDispatchReasonDeliveryAlreadyDelivered      SupplyChainNotificationDispatchRejectionReason = "delivery_already_delivered"
	SupplyChainNotificationDispatchReasonDeliveryOutcomeUnknown        SupplyChainNotificationDispatchRejectionReason = "delivery_outcome_unknown"
	SupplyChainNotificationDispatchReasonDeliveryFailedTerminal        SupplyChainNotificationDispatchRejectionReason = "delivery_failed_terminal"
	SupplyChainNotificationDispatchReasonDeliveryStateInvalid          SupplyChainNotificationDispatchRejectionReason = "delivery_state_invalid"
	SupplyChainNotificationDispatchReasonDeliveryRecordAmbiguous       SupplyChainNotificationDispatchRejectionReason = "delivery_record_ambiguous"
	SupplyChainNotificationDispatchReasonDeliveryRecordMismatch        SupplyChainNotificationDispatchRejectionReason = "delivery_record_mismatch"
)

type SupplyChainNotificationOutboxStatus string

const SupplyChainNotificationOutboxStatusPending SupplyChainNotificationOutboxStatus = "pending"

type SupplyChainNotificationDispatchRecipientChannelIdentity struct {
	Channel         SupplyChainNotificationTemplateChannel
	ChannelIdentity string
	IdentityVersion uint64
	Current         bool
}

type SupplyChainNotificationDispatchRecipient struct {
	Proof             SupplyChainNotificationRecipientProof
	ChannelIdentities []SupplyChainNotificationDispatchRecipientChannelIdentity
}

type SupplyChainNotificationDispatchChannel struct {
	Channel         SupplyChainNotificationTemplateChannel
	TemplateVersion uint32
	DetailLink      string
}

type SupplyChainNotificationDispatchExistingDelivery struct {
	TenantID       uint
	RecipientID    string
	Channel        SupplyChainNotificationTemplateChannel
	IdempotencyKey string
	Delivery       SupplyChainDeliveryRecord
}

type SupplyChainNotificationDispatchInput struct {
	NotificationID     string
	Baseline           SupplyChainNotificationBaseline
	Buyer              SupplyChainNotificationSideSummary
	Seller             SupplyChainNotificationSideSummary
	Recipients         []SupplyChainNotificationDispatchRecipient
	Channels           []SupplyChainNotificationDispatchChannel
	Templates          *SupplyChainNotificationTemplateRegistry
	ExistingDeliveries []SupplyChainNotificationDispatchExistingDelivery
}

type SupplyChainNotificationOutboxRecord struct {
	TenantID        uint
	NotificationID  string
	EventID         string
	RecipientID     string
	Channel         SupplyChainNotificationTemplateChannel
	ChannelIdentity string
	ViewKind        string
	TemplateVersion uint32
	IdempotencyKey  string
	Status          SupplyChainNotificationOutboxStatus
	Notification    SupplyChainNotificationRenderedNotification
}

type SupplyChainNotificationDispatchRejection struct {
	TenantID    uint
	RecipientID string
	Channel     SupplyChainNotificationTemplateChannel
	Reason      SupplyChainNotificationDispatchRejectionReason
}

type SupplyChainNotificationChannelDispatchResult struct {
	Channel         SupplyChainNotificationTemplateChannel
	ChannelIdentity string
	TemplateVersion uint32
	IdempotencyKey  string
	Status          SupplyChainNotificationDispatchStatus
	Reason          SupplyChainNotificationDispatchRejectionReason
	DeliveryState   SupplyChainDeliveryState
	Outbox          *SupplyChainNotificationOutboxRecord
}

type SupplyChainNotificationRecipientDispatchResult struct {
	TenantID              uint
	RecipientID           string
	ViewKind              string
	View                  *SupplyChainNotificationView
	AuthorizationRejected bool
	RejectionReason       SupplyChainNotificationDispatchRejectionReason
	Channels              []SupplyChainNotificationChannelDispatchResult
}

type SupplyChainNotificationDispatchResult struct {
	TenantID       uint
	EventID        string
	NotificationID string
	Outbox         []SupplyChainNotificationOutboxRecord
	Recipients     []SupplyChainNotificationRecipientDispatchResult
	Rejections     []SupplyChainNotificationDispatchRejection
}

func SupplyChainNotificationIdempotencyKey(
	tenantID uint,
	eventID string,
	recipientID string,
	channel SupplyChainNotificationTemplateChannel,
) string {
	material := fmt.Sprintf(
		"%d:%d:%s:%d:%s:%d:%s",
		tenantID,
		len(eventID),
		eventID,
		len(recipientID),
		recipientID,
		len(channel),
		channel,
	)
	sum := sha256.Sum256([]byte(material))
	return "scn-" + hex.EncodeToString(sum[:])
}

type supplyChainNotificationDispatchPlanner struct {
	input        SupplyChainNotificationDispatchInput
	baseline     SupplyChainNotificationBaseline
	channelPlans map[SupplyChainNotificationTemplateChannel]SupplyChainNotificationDispatchChannel
	deliveries   map[string][]SupplyChainNotificationDispatchExistingDelivery
	result       SupplyChainNotificationDispatchResult
}

func PlanSupplyChainNotificationDispatch(input SupplyChainNotificationDispatchInput) SupplyChainNotificationDispatchResult {
	planner := supplyChainNotificationDispatchPlanner{
		input:    input,
		baseline: input.Baseline,
		result: SupplyChainNotificationDispatchResult{
			TenantID:       input.Baseline.TenantID,
			EventID:        input.Baseline.EventID,
			NotificationID: strings.TrimSpace(input.NotificationID),
		},
	}
	if reason, rejected := supplyChainNotificationDispatchInputRejection(input); rejected {
		planner.recordRejection("", "", reason)
		return planner.result
	}
	planner.channelPlans = make(map[SupplyChainNotificationTemplateChannel]SupplyChainNotificationDispatchChannel, len(input.Channels))
	for _, channelPlan := range input.Channels {
		planner.channelPlans[channelPlan.Channel] = channelPlan
	}
	planner.deliveries = make(map[string][]SupplyChainNotificationDispatchExistingDelivery, len(input.ExistingDeliveries))
	for _, existing := range input.ExistingDeliveries {
		key := strings.TrimSpace(existing.IdempotencyKey)
		planner.deliveries[key] = append(planner.deliveries[key], existing)
	}
	recipientCounts := make(map[string]int, len(input.Recipients))
	for _, recipient := range input.Recipients {
		recipientCounts[strings.TrimSpace(recipient.Proof.RecipientID)]++
	}
	for _, recipient := range input.Recipients {
		recipientResult := planner.planRecipient(recipient, recipientCounts)
		planner.result.Recipients = append(planner.result.Recipients, recipientResult)
	}
	return planner.result
}

func supplyChainNotificationDispatchInputRejection(input SupplyChainNotificationDispatchInput) (SupplyChainNotificationDispatchRejectionReason, bool) {
	baseline := input.Baseline
	if input.Templates == nil || strings.TrimSpace(input.NotificationID) == "" {
		return SupplyChainNotificationDispatchReasonInvalidRequest, true
	}
	if baseline.TenantID == 0 || strings.TrimSpace(baseline.EventID) == "" ||
		strings.TrimSpace(baseline.BuyerGroupID) == "" || strings.TrimSpace(baseline.SellerGroupID) == "" ||
		baseline.BuyerGroupVersion == 0 || baseline.SellerGroupVersion == 0 ||
		baseline.BuyerGroupID == baseline.SellerGroupID && baseline.BuyerGroupVersion != baseline.SellerGroupVersion {
		return SupplyChainNotificationDispatchReasonInvalidRequest, true
	}
	if !validSupplyChainNotificationSide(input.Buyer, baseline.TenantID, "buyer") ||
		!validSupplyChainNotificationSide(input.Seller, baseline.TenantID, "seller") {
		return SupplyChainNotificationDispatchReasonInvalidRequest, true
	}
	if len(input.Channels) == 0 {
		return SupplyChainNotificationDispatchReasonChannelConfigurationMissing, true
	}
	seenChannels := make(map[SupplyChainNotificationTemplateChannel]bool, len(input.Channels))
	for _, channelPlan := range input.Channels {
		if !validSupplyChainNotificationTemplateChannel(channelPlan.Channel) {
			return SupplyChainNotificationDispatchReasonInvalidRequest, true
		}
		if seenChannels[channelPlan.Channel] {
			return SupplyChainNotificationDispatchReasonDuplicateChannelConfiguration, true
		}
		seenChannels[channelPlan.Channel] = true
	}
	if len(input.Recipients) == 0 {
		return SupplyChainNotificationDispatchReasonEmptyRecipientSet, true
	}
	for _, existing := range input.ExistingDeliveries {
		if strings.TrimSpace(existing.IdempotencyKey) == "" {
			return SupplyChainNotificationDispatchReasonInvalidRequest, true
		}
	}
	return "", false
}

func (planner *supplyChainNotificationDispatchPlanner) recordRejection(
	recipientID string,
	channel SupplyChainNotificationTemplateChannel,
	reason SupplyChainNotificationDispatchRejectionReason,
) {
	planner.result.Rejections = append(planner.result.Rejections, SupplyChainNotificationDispatchRejection{
		TenantID:    planner.baseline.TenantID,
		RecipientID: recipientID,
		Channel:     channel,
		Reason:      reason,
	})
}

func (planner *supplyChainNotificationDispatchPlanner) planRecipient(
	recipient SupplyChainNotificationDispatchRecipient,
	recipientCounts map[string]int,
) SupplyChainNotificationRecipientDispatchResult {
	proof := recipient.Proof
	proof.RecipientID = strings.TrimSpace(proof.RecipientID)
	if proof.RecipientID == "" {
		planner.recordRejection("", "", SupplyChainNotificationDispatchReasonInvalidRequest)
		return SupplyChainNotificationRecipientDispatchResult{
			TenantID:              planner.baseline.TenantID,
			AuthorizationRejected: true,
			RejectionReason:       SupplyChainNotificationDispatchReasonInvalidRequest,
		}
	}
	if recipientCounts[proof.RecipientID] > 1 {
		planner.recordRejection(proof.RecipientID, "", SupplyChainNotificationDispatchReasonDuplicateRecipient)
		return SupplyChainNotificationRecipientDispatchResult{
			TenantID:              planner.baseline.TenantID,
			RecipientID:           proof.RecipientID,
			AuthorizationRejected: true,
			RejectionReason:       SupplyChainNotificationDispatchReasonDuplicateRecipient,
		}
	}
	if reason, rejected := supplyChainNotificationDispatchRecipientProofRejection(
		planner.baseline,
		proof,
		planner.input.Buyer,
		planner.input.Seller,
	); rejected {
		planner.recordRejection(proof.RecipientID, "", reason)
		return SupplyChainNotificationRecipientDispatchResult{
			TenantID:              planner.baseline.TenantID,
			RecipientID:           proof.RecipientID,
			AuthorizationRejected: true,
			RejectionReason:       reason,
		}
	}
	views, err := ProjectSupplyChainNotification(SupplyChainNotificationProjectionInput{
		Baseline:   planner.baseline,
		Recipients: []SupplyChainNotificationRecipientProof{proof},
		Buyer:      planner.input.Buyer,
		Seller:     planner.input.Seller,
	})
	if err != nil || len(views) != 1 {
		reason := SupplyChainNotificationDispatchReasonAuthorizationUnproven
		planner.recordRejection(proof.RecipientID, "", reason)
		return SupplyChainNotificationRecipientDispatchResult{
			TenantID:              planner.baseline.TenantID,
			RecipientID:           proof.RecipientID,
			AuthorizationRejected: true,
			RejectionReason:       reason,
		}
	}
	view := views[0]
	recipientResult := SupplyChainNotificationRecipientDispatchResult{
		TenantID:    planner.baseline.TenantID,
		RecipientID: proof.RecipientID,
		ViewKind:    view.Kind,
		View:        &view,
	}
	identityCounts := make(map[SupplyChainNotificationTemplateChannel]int, len(recipient.ChannelIdentities))
	identities := make(map[SupplyChainNotificationTemplateChannel]SupplyChainNotificationDispatchRecipientChannelIdentity, len(recipient.ChannelIdentities))
	identityOrder := make([]SupplyChainNotificationTemplateChannel, 0, len(recipient.ChannelIdentities))
	for _, identity := range recipient.ChannelIdentities {
		if identityCounts[identity.Channel] == 0 {
			identityOrder = append(identityOrder, identity.Channel)
		}
		identityCounts[identity.Channel]++
		identities[identity.Channel] = identity
	}
	targetChannels := make([]SupplyChainNotificationTemplateChannel, 0, len(planner.input.Channels)+len(identityOrder))
	seenTargets := make(map[SupplyChainNotificationTemplateChannel]bool, len(planner.input.Channels)+len(identityOrder))
	for _, channelPlan := range planner.input.Channels {
		if !seenTargets[channelPlan.Channel] {
			seenTargets[channelPlan.Channel] = true
			targetChannels = append(targetChannels, channelPlan.Channel)
		}
	}
	for _, channel := range identityOrder {
		if !seenTargets[channel] {
			seenTargets[channel] = true
			targetChannels = append(targetChannels, channel)
		}
	}
	for _, channel := range targetChannels {
		channelPlan, hasPlan := planner.channelPlans[channel]
		channelResult := planner.planChannel(
			proof,
			view,
			channel,
			channelPlan,
			hasPlan,
			identityCounts[channel],
			identities[channel],
		)
		if channelResult.Status == SupplyChainNotificationDispatchStatusRejected ||
			channelResult.Status == SupplyChainNotificationDispatchStatusManualReconciliation {
			planner.recordRejection(proof.RecipientID, channel, channelResult.Reason)
		}
		if channelResult.Outbox != nil {
			planner.result.Outbox = append(planner.result.Outbox, *channelResult.Outbox)
			outboxCopy := *channelResult.Outbox
			channelResult.Outbox = &outboxCopy
		}
		recipientResult.Channels = append(recipientResult.Channels, channelResult)
	}
	return recipientResult
}

func supplyChainNotificationDispatchRecipientProofRejection(
	baseline SupplyChainNotificationBaseline,
	proof SupplyChainNotificationRecipientProof,
	buyer SupplyChainNotificationSideSummary,
	seller SupplyChainNotificationSideSummary,
) (SupplyChainNotificationDispatchRejectionReason, bool) {
	if proof.TenantID != baseline.TenantID || proof.Buyer.TenantID != baseline.TenantID || proof.Seller.TenantID != baseline.TenantID {
		return SupplyChainNotificationDispatchReasonTenantMismatch, true
	}
	if !proof.Buyer.Proven || !proof.Seller.Proven {
		return SupplyChainNotificationDispatchReasonVisibilityProofUnproven, true
	}
	if len(proof.Buyer.Sources) != len(buyer.Sources) || len(proof.Seller.Sources) != len(seller.Sources) {
		return SupplyChainNotificationDispatchReasonAuthorizationUnproven, true
	}
	buyerMember, sellerMember, reason, rejected := supplyChainNotificationDispatchMembership(baseline, proof.GroupMemberships)
	if rejected {
		return reason, true
	}
	if !buyerMember && !sellerMember {
		return SupplyChainNotificationDispatchReasonGroupMembershipUnproven, true
	}
	return "", false
}

func supplyChainNotificationDispatchMembership(
	baseline SupplyChainNotificationBaseline,
	memberships []SupplyChainNotificationGroupMembershipProof,
) (bool, bool, SupplyChainNotificationDispatchRejectionReason, bool) {
	buyerMember := false
	sellerMember := false
	for _, membership := range memberships {
		switch {
		case membership.GroupID == baseline.BuyerGroupID && membership.GroupID == baseline.SellerGroupID:
			if membership.Version != baseline.BuyerGroupVersion {
				return false, false, SupplyChainNotificationDispatchReasonGroupVersionChanged, true
			}
			if !membership.Current {
				return false, false, SupplyChainNotificationDispatchReasonGroupMembershipNotCurrent, true
			}
			buyerMember = true
			sellerMember = true
		case membership.GroupID == baseline.BuyerGroupID:
			if membership.Version != baseline.BuyerGroupVersion {
				return false, false, SupplyChainNotificationDispatchReasonGroupVersionChanged, true
			}
			if !membership.Current {
				return false, false, SupplyChainNotificationDispatchReasonGroupMembershipNotCurrent, true
			}
			buyerMember = true
		case membership.GroupID == baseline.SellerGroupID:
			if membership.Version != baseline.SellerGroupVersion {
				return false, false, SupplyChainNotificationDispatchReasonGroupVersionChanged, true
			}
			if !membership.Current {
				return false, false, SupplyChainNotificationDispatchReasonGroupMembershipNotCurrent, true
			}
			sellerMember = true
		}
	}
	return buyerMember, sellerMember, "", false
}

func (planner *supplyChainNotificationDispatchPlanner) planChannel(
	proof SupplyChainNotificationRecipientProof,
	view SupplyChainNotificationView,
	channel SupplyChainNotificationTemplateChannel,
	channelPlan SupplyChainNotificationDispatchChannel,
	hasPlan bool,
	identityCount int,
	identity SupplyChainNotificationDispatchRecipientChannelIdentity,
) SupplyChainNotificationChannelDispatchResult {
	channelResult := SupplyChainNotificationChannelDispatchResult{
		Channel:         channel,
		TemplateVersion: channelPlan.TemplateVersion,
		IdempotencyKey:  SupplyChainNotificationIdempotencyKey(planner.baseline.TenantID, planner.baseline.EventID, proof.RecipientID, channel),
	}
	if !hasPlan {
		channelResult.Status = SupplyChainNotificationDispatchStatusRejected
		channelResult.Reason = SupplyChainNotificationDispatchReasonTemplateUnavailable
		return channelResult
	}
	if identityCount == 0 {
		channelResult.Status = SupplyChainNotificationDispatchStatusRejected
		channelResult.Reason = SupplyChainNotificationDispatchReasonChannelIdentityMissing
		return channelResult
	}
	if identityCount > 1 {
		channelResult.Status = SupplyChainNotificationDispatchStatusRejected
		channelResult.Reason = SupplyChainNotificationDispatchReasonChannelIdentityDuplicate
		return channelResult
	}
	channelResult.ChannelIdentity = strings.TrimSpace(identity.ChannelIdentity)
	if !identity.Current {
		channelResult.Status = SupplyChainNotificationDispatchStatusRejected
		channelResult.Reason = SupplyChainNotificationDispatchReasonChannelIdentityNotCurrent
		return channelResult
	}
	if !validSupplyChainNotificationTemplateChannel(identity.Channel) ||
		channelResult.ChannelIdentity == "" || identity.IdentityVersion == 0 {
		channelResult.Status = SupplyChainNotificationDispatchStatusRejected
		channelResult.Reason = SupplyChainNotificationDispatchReasonChannelIdentityMissing
		return channelResult
	}
	existingDeliveries := planner.deliveries[channelResult.IdempotencyKey]
	if len(existingDeliveries) > 1 {
		channelResult.Status = SupplyChainNotificationDispatchStatusRejected
		channelResult.Reason = SupplyChainNotificationDispatchReasonDeliveryRecordAmbiguous
		return channelResult
	}
	if len(existingDeliveries) == 1 {
		existing := existingDeliveries[0]
		if existing.TenantID != planner.baseline.TenantID ||
			strings.TrimSpace(existing.RecipientID) != proof.RecipientID ||
			existing.Channel != channel {
			channelResult.Status = SupplyChainNotificationDispatchStatusRejected
			channelResult.Reason = SupplyChainNotificationDispatchReasonDeliveryRecordMismatch
			return channelResult
		}
		if !supplyChainDeliveryStateKnown(existing.Delivery.State) || existing.Delivery.Attempts < 0 {
			channelResult.Status = SupplyChainNotificationDispatchStatusRejected
			channelResult.Reason = SupplyChainNotificationDispatchReasonDeliveryStateInvalid
			return channelResult
		}
		channelResult.DeliveryState = existing.Delivery.State
		switch existing.Delivery.State {
		case SupplyChainDeliverySent:
			channelResult.Status = SupplyChainNotificationDispatchStatusSkipped
			channelResult.Reason = SupplyChainNotificationDispatchReasonDeliveryAlreadySent
			return channelResult
		case SupplyChainDeliveryDelivered:
			channelResult.Status = SupplyChainNotificationDispatchStatusSkipped
			channelResult.Reason = SupplyChainNotificationDispatchReasonDeliveryAlreadyDelivered
			return channelResult
		case SupplyChainDeliveryFailed:
			channelResult.Status = SupplyChainNotificationDispatchStatusSkipped
			channelResult.Reason = SupplyChainNotificationDispatchReasonDeliveryFailedTerminal
			return channelResult
		case SupplyChainDeliveryUnknown:
			channelResult.Status = SupplyChainNotificationDispatchStatusManualReconciliation
			channelResult.Reason = SupplyChainNotificationDispatchReasonDeliveryOutcomeUnknown
			return channelResult
		}
	}
	rendered, reason := planner.render(channelPlan)
	if reason != "" {
		channelResult.Status = SupplyChainNotificationDispatchStatusRejected
		channelResult.Reason = reason
		return channelResult
	}
	outbox := SupplyChainNotificationOutboxRecord{
		TenantID:        planner.baseline.TenantID,
		NotificationID:  planner.result.NotificationID,
		EventID:         planner.baseline.EventID,
		RecipientID:     proof.RecipientID,
		Channel:         channel,
		ChannelIdentity: channelResult.ChannelIdentity,
		ViewKind:        view.Kind,
		TemplateVersion: channelPlan.TemplateVersion,
		IdempotencyKey:  channelResult.IdempotencyKey,
		Status:          SupplyChainNotificationOutboxStatusPending,
		Notification:    rendered,
	}
	channelResult.Status = SupplyChainNotificationDispatchStatusPlanned
	channelResult.Outbox = &outbox
	return channelResult
}

func (planner *supplyChainNotificationDispatchPlanner) render(
	channelPlan SupplyChainNotificationDispatchChannel,
) (SupplyChainNotificationRenderedNotification, SupplyChainNotificationDispatchRejectionReason) {
	registry := planner.input.Templates
	if registry == nil || channelPlan.TemplateVersion == 0 {
		return SupplyChainNotificationRenderedNotification{}, SupplyChainNotificationDispatchReasonTemplateUnavailable
	}
	versionKey := supplyChainNotificationTemplateVersionKey{
		tenantID: planner.baseline.TenantID,
		channel:  channelPlan.Channel,
		version:  channelPlan.TemplateVersion,
	}
	if !registry.published[versionKey] {
		return SupplyChainNotificationRenderedNotification{}, SupplyChainNotificationDispatchReasonTemplateUnavailable
	}
	snapshot, err := registry.SnapshotVersion(planner.baseline.TenantID, channelPlan.Channel, channelPlan.TemplateVersion)
	if err != nil {
		if errors.Is(err, ErrSupplyChainNotificationTemplateDisabled) {
			return SupplyChainNotificationRenderedNotification{}, SupplyChainNotificationDispatchReasonTemplateDisabled
		}
		return SupplyChainNotificationRenderedNotification{}, SupplyChainNotificationDispatchReasonTemplateUnavailable
	}
	fields := make([]SupplyChainNotificationFieldValue, 0, len(snapshot.Variables))
	for _, variable := range snapshot.Variables {
		if variable.Name == SupplyChainNotificationDispatchVariableDetailURL {
			fields = append(fields, SupplyChainNotificationFieldValue{
				Name:        variable.Name,
				Value:       channelPlan.DetailLink,
				Sensitivity: variable.Sensitivity,
				Authorized:  true,
			})
		}
	}
	viewModel := SupplyChainNotificationSafeViewModel{
		TenantID:       planner.baseline.TenantID,
		NotificationID: planner.result.NotificationID,
		EventID:        planner.baseline.EventID,
		Fields:         fields,
	}
	rendered, err := registry.RenderNotification(snapshot, viewModel)
	if err != nil {
		if errors.Is(err, ErrSupplyChainNotificationTemplateDisabled) {
			return SupplyChainNotificationRenderedNotification{}, SupplyChainNotificationDispatchReasonTemplateDisabled
		}
		return SupplyChainNotificationRenderedNotification{}, SupplyChainNotificationDispatchReasonTemplateRenderFailed
	}
	return rendered, ""
}
