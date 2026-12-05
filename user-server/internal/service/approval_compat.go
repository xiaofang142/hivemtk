package service

import (
	"context"
	"time"

	"hivemtk-user/internal/repository"
	"hivemtk-user/internal/service/approval"
)

type ApprovalRequestService = approval.ApprovalRequestService

type ApprovalSubmitInput = approval.ApprovalSubmitInput

type ApprovalSweepReport = approval.ApprovalSweepReport

type ApprovalSweepWorker = approval.ApprovalSweepWorker

type ApprovalTaskSink = approval.ApprovalTaskSink

type ApprovalVerdict = approval.ApprovalVerdict

type ApprovalWaitNotifier = approval.ApprovalWaitNotifier

type AutoApprovalPolicy = approval.AutoApprovalPolicy

type ApprovalAutoSendBridge = approval.ApprovalAutoSendBridge

const (
	DefaultApprovalSweepInterval = approval.DefaultApprovalSweepInterval

	ApprovalApprove = approval.ApprovalApprove
	ApprovalReject  = approval.ApprovalReject
)

var (
	ErrApprovalAlreadyDecided    = approval.ErrApprovalAlreadyDecided
	ErrApprovalDecideTooLate     = approval.ErrApprovalDecideTooLate
	ErrApprovalIllegalTransition = approval.ErrApprovalIllegalTransition
	ErrApprovalInputInvalid      = approval.ErrApprovalInputInvalid
	ErrApprovalNotFound          = approval.ErrApprovalNotFound
	ErrApprovalResumeNotPending  = approval.ErrApprovalResumeNotPending
	ErrApprovalTTLTooLong        = approval.ErrApprovalTTLTooLong
)

func NewApprovalRequestService(repo repository.ApprovalRequestRepository, policy AutoApprovalPolicy) *ApprovalRequestService {
	return approval.NewApprovalRequestService(repo, policy)
}

func NewApprovalSweepWorker(svc *ApprovalRequestService, interval time.Duration) *ApprovalSweepWorker {
	return approval.NewApprovalSweepWorker(svc, interval)
}

func SetGlobalApprovalRequestService(s *ApprovalRequestService) {
	approval.SetGlobalApprovalRequestService(s)
}

func GlobalApprovalRequestService() *ApprovalRequestService {
	return approval.GlobalApprovalRequestService()
}

type quoteSendAdapter struct {
	inner *QuoteSendService
}

func (a quoteSendAdapter) Available() bool { return a.inner.Available() }

func (a quoteSendAdapter) Send(ctx context.Context, in approval.QuoteSendRequest) (*approval.QuoteSendOutcome, error) {
	res, err := a.inner.Send(ctx, QuoteSendInput{
		QuoteRowID: in.QuoteRowID,
		ApprovalID: in.ApprovalID,
		Operator:   in.Operator,
	})
	if err != nil {
		return nil, err
	}
	if res == nil {
		return &approval.QuoteSendOutcome{}, nil
	}
	return &approval.QuoteSendOutcome{Disposition: res.Disposition, Status: res.Status}, nil
}

func NewApprovalAutoSendBridge(quoteSend func() *QuoteSendService) *ApprovalAutoSendBridge {
	return approval.NewApprovalAutoSendBridge(func() approval.QuoteSendService {
		if quoteSend == nil {
			return nil
		}
		qs := quoteSend()
		if qs == nil {
			return nil
		}
		return quoteSendAdapter{inner: qs}
	})
}
