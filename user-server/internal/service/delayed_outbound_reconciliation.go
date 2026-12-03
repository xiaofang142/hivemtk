package service

import (
	"context"
	"strings"
	"time"
	"unicode/utf8"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/utils"
	"hivemtk-user/internal/repository"
)

type DelayedOutboundUnknownList struct {
	Total int64                                  `json:"total"`
	Rows  []repository.DelayedOutboundUnknownRow `json:"rows"`
}

func (s *InboxIngressService) ListDelayedOutboundUnknown(ctx context.Context, limit, offset int) (*DelayedOutboundUnknownList, error) {
	rows, total, err := s.pendingOutbound.ListUnknownForReconciliation(ctx, limit, offset)
	if err != nil {
		return nil, err
	}
	return &DelayedOutboundUnknownList{Total: total, Rows: rows}, nil
}

func (s *InboxIngressService) ReconcileDelayedOutboundUnknown(ctx context.Context, id uint, target, evidence string, operatorID uint, operator string) (int64, error) {
	operator = strings.TrimSpace(operator)
	if operatorID == 0 || operator == "" {
		return 0, utils.ErrForbidden
	}
	evidence = strings.TrimSpace(evidence)
	if id == 0 || evidence == "" || utf8.RuneCountInString(evidence) > 512 {
		return 0, utils.ErrInvalidInput
	}
	switch target {
	case model.DelayedStatusPending, model.DelayedStatusSent, model.DelayedStatusSuperseded:
	default:
		return 0, utils.ErrInvalidInput
	}
	return s.pendingOutbound.ReconcileUnknownWithEvidence(ctx, id, target, time.Now().UTC(), operatorID, operator, evidence)
}
