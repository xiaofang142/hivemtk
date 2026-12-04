package service

import (
	"context"
	"testing"
	"time"
)

func stubOrderDraftCreate(t *testing.T, svc *OrderDraftService) {
	t.Helper()
	svc.createOrderFn = func(_ context.Context, d *OrderDraft) (*orderRecord, error) {
		return &orderRecord{
			ID:          "test-order-" + d.ID,
			AccountID:   d.CustomerID,
			ProductName: d.ProductName,
			Quantity:    d.Quantity,
			UnitPrice:   d.UnitPrice,
			TotalAmount: d.TotalAmount,
			Status:      "pending",
			Source:      "draft",
			CreatedAt:   time.Now(),
		}, nil
	}
}
