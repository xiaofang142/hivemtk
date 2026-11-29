package service

import (
	"context"
	"testing"
	"time"
)

// stubOrderDraftCreate 给不关心真实订单服务的用例注入建单 seam。
// FA-ORDER-01 后 Confirm 在无 orderService/createOrderFn 时必须失败（不产假单号），
// 存量草稿用例只验证状态机，因此统一注入这个确定性假实现。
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
