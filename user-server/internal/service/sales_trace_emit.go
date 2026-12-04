package service

import (
	"context"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/utils/logger"
)

type salesTraceWriter interface {
	Create(ctx context.Context, ev *model.SalesEvent) error
}

func emitSalesTrace(ctx context.Context, w salesTraceWriter, ev *model.SalesEvent, where string) {
	if w == nil {
		return
	}
	if err := w.Create(ctx, ev); err != nil {
		logger.Ctx(ctx).Warn().
			Str("where", where).
			Str("event_type", ev.EventType).
			Str("opportunity_id", ev.OpportunityID).
			Err(err).
			Msg("sales trace: 业务已提交但链路事件没写进去，ListByOpportunityID 在这一跳上断一条")
	}
}
