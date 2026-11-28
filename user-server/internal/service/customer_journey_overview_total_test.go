package service

import (
	"context"
	"testing"
	"time"
)

type fakeCustomerCounter struct{ total int64 }

func (f fakeCustomerCounter) CountAll(context.Context) (int64, error) { return f.total, nil }

// D-13 回归：客户 360 有档案但从未触发旅程的客户，总览必须计入“陌生客户”，
// 不能出现“客户总数 1、客户 360 37 行”的误导读数。
func TestCustomerJourneyOverview_CountsUnindexedCustomersAsStranger(t *testing.T) {
	svc := &CustomerJourneyService{
		states:      make(map[string]*JourneyState),
		l1ExpiresAt: make(map[string]time.Time),
		customers:   fakeCustomerCounter{total: 50},
	}
	overview := svc.GetOverview(context.Background())
	if overview.TotalCustomers != 50 {
		t.Fatalf("客户总数应为 50，实际 %d", overview.TotalCustomers)
	}
	var stranger int
	for _, stage := range overview.Stages {
		if stage.Stage == StageStranger {
			stranger = stage.Count
		}
	}
	if stranger != 50 {
		t.Fatalf("未入旅程客户应计入陌生客户 50，实际 %d", stranger)
	}
}
