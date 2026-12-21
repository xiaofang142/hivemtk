package service

import (
	"errors"
	"math"
	"strings"
	"time"
)

var ErrInvalidSupplyChainDeliveryTransition = errors.New("invalid supply-chain delivery transition")

type SupplyChainDeliveryState string

const (
	SupplyChainDeliveryPending   SupplyChainDeliveryState = "pending"
	SupplyChainDeliverySent      SupplyChainDeliveryState = "sent"
	SupplyChainDeliveryDelivered SupplyChainDeliveryState = "delivered"
	SupplyChainDeliveryFailed    SupplyChainDeliveryState = "failed"
	SupplyChainDeliveryUnknown   SupplyChainDeliveryState = "unknown"
)

type SupplyChainDeliveryOutcome string

const (
	SupplyChainDeliveryOutcomeAccepted        SupplyChainDeliveryOutcome = "accepted"
	SupplyChainDeliveryOutcomeConfirmed       SupplyChainDeliveryOutcome = "confirmed"
	SupplyChainDeliveryOutcomeSent            SupplyChainDeliveryOutcome = "sent"
	SupplyChainDeliveryOutcomeDelivered       SupplyChainDeliveryOutcome = "delivered"
	SupplyChainDeliveryOutcomeFailedRetryable SupplyChainDeliveryOutcome = "failed-retryable"
	SupplyChainDeliveryOutcomePermanent       SupplyChainDeliveryOutcome = "permanent"
	SupplyChainDeliveryOutcomeUnknown         SupplyChainDeliveryOutcome = "unknown"
	SupplyChainDeliveryOutcomeTimeout         SupplyChainDeliveryOutcome = "timeout"
)

const (
	SupplyChainDeliveryFailureRetryable            = "delivery_retryable_failure"
	SupplyChainDeliveryFailureRetryExhausted       = "delivery_retry_exhausted"
	SupplyChainDeliveryFailurePermanent            = "delivery_permanent_failure"
	SupplyChainDeliveryFailureUnknown              = "delivery_outcome_unknown"
	SupplyChainDeliveryFailureTimeout              = "delivery_outcome_timeout"
	SupplyChainDeliveryFailureManualReconciliation = "delivery_manual_reconciliation_required"
	SupplyChainDeliveryFailureClaimLeaseExpired    = "delivery_claim_lease_expired"
)

const (
	SupplyChainDeliveryAuditSent                   = "delivery_sent"
	SupplyChainDeliveryAuditConfirmed              = "delivery_confirmed"
	SupplyChainDeliveryAuditRetryScheduled         = "delivery_retry_scheduled"
	SupplyChainDeliveryAuditFailedTerminal         = "delivery_failed_terminal"
	SupplyChainDeliveryAuditManualReconciliation   = "delivery_manual_reconciliation_required"
	SupplyChainDeliveryAuditDuplicateIgnored       = "delivery_duplicate_event_ignored"
	SupplyChainDeliveryAuditTerminalReplayRejected = "delivery_terminal_replay_rejected"
)

type SupplyChainDeliveryBackoff struct {
	BaseDelay  time.Duration
	Multiplier int
	MaxDelay   time.Duration
}

type SupplyChainDeliveryRecord struct {
	State          SupplyChainDeliveryState
	Attempts       int
	LastAttemptKey string
	FailureCode    string
}

type SupplyChainDeliveryTransitionInput struct {
	Current     SupplyChainDeliveryRecord
	Now         time.Time
	Outcome     SupplyChainDeliveryOutcome
	AttemptKey  string
	MaxAttempts int
	Backoff     SupplyChainDeliveryBackoff
}

type SupplyChainDeliveryTransition struct {
	NextState      SupplyChainDeliveryState
	Attempts       int
	LastAttemptKey string
	RetryAllowed   bool
	NextAttemptAt  time.Time
	FailureCode    string
	AuditAction    string
	Duplicate      bool
}

func EvaluateSupplyChainDeliveryTransition(input SupplyChainDeliveryTransitionInput) (SupplyChainDeliveryTransition, error) {
	if !supplyChainDeliveryStateKnown(input.Current.State) || !supplyChainDeliveryOutcomeKnown(input.Outcome) || input.Current.Attempts < 0 {
		return SupplyChainDeliveryTransition{}, ErrInvalidSupplyChainDeliveryTransition
	}
	attemptKey := strings.TrimSpace(input.AttemptKey)
	lastAttemptKey := strings.TrimSpace(input.Current.LastAttemptKey)
	if attemptKey != "" && attemptKey == lastAttemptKey {
		return supplyChainDeliveryDuplicateTransition(input.Current, attemptKey), nil
	}
	switch input.Current.State {
	case SupplyChainDeliveryDelivered:
		return supplyChainDeliveryTerminalTransition(input.Current, SupplyChainDeliveryAuditTerminalReplayRejected, ""), nil
	case SupplyChainDeliveryFailed:
		failureCode := input.Current.FailureCode
		if failureCode == "" {
			failureCode = SupplyChainDeliveryFailurePermanent
		}
		return supplyChainDeliveryTerminalTransition(input.Current, SupplyChainDeliveryAuditTerminalReplayRejected, failureCode), nil
	case SupplyChainDeliveryUnknown:
		return supplyChainDeliveryTerminalTransition(input.Current, SupplyChainDeliveryAuditManualReconciliation, SupplyChainDeliveryFailureManualReconciliation), nil
	case SupplyChainDeliverySent:
		return evaluateSentSupplyChainDelivery(input, lastAttemptKey)
	case SupplyChainDeliveryPending:
		return evaluatePendingSupplyChainDelivery(input, attemptKey, lastAttemptKey)
	default:
		return SupplyChainDeliveryTransition{}, ErrInvalidSupplyChainDeliveryTransition
	}
}

func evaluateSentSupplyChainDelivery(input SupplyChainDeliveryTransitionInput, lastAttemptKey string) (SupplyChainDeliveryTransition, error) {
	result := SupplyChainDeliveryTransition{
		Attempts:       input.Current.Attempts,
		LastAttemptKey: lastAttemptKey,
	}
	switch input.Outcome {
	case SupplyChainDeliveryOutcomeConfirmed, SupplyChainDeliveryOutcomeDelivered:
		result.NextState = SupplyChainDeliveryDelivered
		result.AuditAction = SupplyChainDeliveryAuditConfirmed
	case SupplyChainDeliveryOutcomeUnknown:
		result.NextState = SupplyChainDeliveryUnknown
		result.FailureCode = SupplyChainDeliveryFailureUnknown
		result.AuditAction = SupplyChainDeliveryAuditManualReconciliation
	case SupplyChainDeliveryOutcomeTimeout:
		result.NextState = SupplyChainDeliveryUnknown
		result.FailureCode = SupplyChainDeliveryFailureTimeout
		result.AuditAction = SupplyChainDeliveryAuditManualReconciliation
	case SupplyChainDeliveryOutcomeFailedRetryable:
		result.NextState = SupplyChainDeliveryUnknown
		result.FailureCode = SupplyChainDeliveryFailureUnknown
		result.AuditAction = SupplyChainDeliveryAuditManualReconciliation
	case SupplyChainDeliveryOutcomePermanent:
		result.NextState = SupplyChainDeliveryFailed
		result.FailureCode = SupplyChainDeliveryFailurePermanent
		result.AuditAction = SupplyChainDeliveryAuditFailedTerminal
	case SupplyChainDeliveryOutcomeAccepted, SupplyChainDeliveryOutcomeSent:
		result.NextState = SupplyChainDeliverySent
		result.AuditAction = SupplyChainDeliveryAuditDuplicateIgnored
		result.Duplicate = true
	default:
		return SupplyChainDeliveryTransition{}, ErrInvalidSupplyChainDeliveryTransition
	}
	return result, nil
}

func evaluatePendingSupplyChainDelivery(input SupplyChainDeliveryTransitionInput, attemptKey string, lastAttemptKey string) (SupplyChainDeliveryTransition, error) {
	if attemptKey == "" || input.Now.IsZero() || input.MaxAttempts < 1 || input.Current.Attempts >= input.MaxAttempts ||
		input.Current.Attempts == math.MaxInt || !supplyChainDeliveryBackoffValid(input.Backoff) {
		return SupplyChainDeliveryTransition{}, ErrInvalidSupplyChainDeliveryTransition
	}
	attempts := input.Current.Attempts + 1
	result := SupplyChainDeliveryTransition{
		Attempts:       attempts,
		LastAttemptKey: attemptKey,
	}
	switch input.Outcome {
	case SupplyChainDeliveryOutcomeAccepted, SupplyChainDeliveryOutcomeSent:
		result.NextState = SupplyChainDeliverySent
		result.AuditAction = SupplyChainDeliveryAuditSent
	case SupplyChainDeliveryOutcomeConfirmed, SupplyChainDeliveryOutcomeDelivered:
		result.NextState = SupplyChainDeliveryDelivered
		result.AuditAction = SupplyChainDeliveryAuditConfirmed
	case SupplyChainDeliveryOutcomeFailedRetryable:
		if attempts < input.MaxAttempts {
			delay, err := supplyChainDeliveryBackoffDelay(attempts, input.Backoff)
			if err != nil {
				return SupplyChainDeliveryTransition{}, err
			}
			result.NextState = SupplyChainDeliveryPending
			result.RetryAllowed = true
			result.NextAttemptAt = input.Now.Add(delay)
			result.FailureCode = SupplyChainDeliveryFailureRetryable
			result.AuditAction = SupplyChainDeliveryAuditRetryScheduled
			break
		}
		result.NextState = SupplyChainDeliveryFailed
		result.FailureCode = SupplyChainDeliveryFailureRetryExhausted
		result.AuditAction = SupplyChainDeliveryAuditFailedTerminal
	case SupplyChainDeliveryOutcomePermanent:
		result.NextState = SupplyChainDeliveryFailed
		result.FailureCode = SupplyChainDeliveryFailurePermanent
		result.AuditAction = SupplyChainDeliveryAuditFailedTerminal
	case SupplyChainDeliveryOutcomeUnknown:
		result.NextState = SupplyChainDeliveryUnknown
		result.FailureCode = SupplyChainDeliveryFailureUnknown
		result.AuditAction = SupplyChainDeliveryAuditManualReconciliation
	case SupplyChainDeliveryOutcomeTimeout:
		result.NextState = SupplyChainDeliveryUnknown
		result.FailureCode = SupplyChainDeliveryFailureTimeout
		result.AuditAction = SupplyChainDeliveryAuditManualReconciliation
	default:
		return SupplyChainDeliveryTransition{}, ErrInvalidSupplyChainDeliveryTransition
	}
	return result, nil
}

func supplyChainDeliveryDuplicateTransition(current SupplyChainDeliveryRecord, attemptKey string) SupplyChainDeliveryTransition {
	transition := SupplyChainDeliveryTransition{
		NextState:      current.State,
		Attempts:       current.Attempts,
		LastAttemptKey: attemptKey,
		FailureCode:    current.FailureCode,
		AuditAction:    SupplyChainDeliveryAuditDuplicateIgnored,
		Duplicate:      true,
	}
	if current.State == SupplyChainDeliveryUnknown && transition.FailureCode == "" {
		transition.FailureCode = SupplyChainDeliveryFailureManualReconciliation
	}
	return transition
}

func supplyChainDeliveryTerminalTransition(current SupplyChainDeliveryRecord, auditAction string, failureCode string) SupplyChainDeliveryTransition {
	return SupplyChainDeliveryTransition{
		NextState:      current.State,
		Attempts:       current.Attempts,
		LastAttemptKey: strings.TrimSpace(current.LastAttemptKey),
		FailureCode:    failureCode,
		AuditAction:    auditAction,
	}
}

func supplyChainDeliveryStateKnown(state SupplyChainDeliveryState) bool {
	switch state {
	case SupplyChainDeliveryPending, SupplyChainDeliverySent, SupplyChainDeliveryDelivered, SupplyChainDeliveryFailed, SupplyChainDeliveryUnknown:
		return true
	default:
		return false
	}
}

func supplyChainDeliveryOutcomeKnown(outcome SupplyChainDeliveryOutcome) bool {
	switch outcome {
	case SupplyChainDeliveryOutcomeAccepted, SupplyChainDeliveryOutcomeConfirmed, SupplyChainDeliveryOutcomeSent,
		SupplyChainDeliveryOutcomeDelivered, SupplyChainDeliveryOutcomeFailedRetryable, SupplyChainDeliveryOutcomePermanent,
		SupplyChainDeliveryOutcomeUnknown, SupplyChainDeliveryOutcomeTimeout:
		return true
	default:
		return false
	}
}

func supplyChainDeliveryBackoffValid(policy SupplyChainDeliveryBackoff) bool {
	return policy.BaseDelay > 0 && policy.Multiplier >= 1 && policy.MaxDelay >= policy.BaseDelay
}

func supplyChainDeliveryBackoffDelay(attempt int, policy SupplyChainDeliveryBackoff) (time.Duration, error) {
	if !supplyChainDeliveryBackoffValid(policy) || attempt < 1 {
		return 0, ErrInvalidSupplyChainDeliveryTransition
	}
	delay := policy.BaseDelay
	multiplier := time.Duration(policy.Multiplier)
	for step := 1; step < attempt; step++ {
		if delay >= policy.MaxDelay || delay > math.MaxInt64/multiplier {
			return policy.MaxDelay, nil
		}
		delay *= multiplier
	}
	if delay > policy.MaxDelay {
		delay = policy.MaxDelay
	}
	return delay, nil
}
