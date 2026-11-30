package service

// F-S074-04：售后查询必须绑定请求者身份，且逐行过滤，不能把按 phone/orderID
// 查到的全部售后 PII 回传给任意调用方。这里用 fake repo 合成两行不同归属的记录，
// 全程不连库。

import (
	"context"
	"strings"
	"testing"

	"hivemtk-user/internal/aiagent/agent/toolidentity"
	"hivemtk-user/internal/model"
)

type fakeAfterSaleRepoForRequester struct {
	AfterSaleRepositoryOps // 嵌入接口：只覆盖 Query 用到的两个方法
	rows                   []model.AfterSale
}

func (f *fakeAfterSaleRepoForRequester) ListByOrder(context.Context, string, string) ([]model.AfterSale, error) {
	return f.rows, nil
}

func (f *fakeAfterSaleRepoForRequester) ListByCustomer(context.Context, string) ([]model.AfterSale, error) {
	return f.rows, nil
}

func s074AfterSaleRows() []model.AfterSale {
	return []model.AfterSale{
		{ID: 1, Platform: "douyin", OrderID: "A1", CustomerPhone: "138-0013-8000", CustomerName: "Alice"},
		{ID: 2, Platform: "douyin", OrderID: "B1", CustomerPhone: "13900139000", CustomerName: "Bob"},
	}
}

func TestAfterSaleRequesterMissingIdentityRejected(t *testing.T) {
	svc := NewAfterSaleService(&fakeAfterSaleRepoForRequester{rows: s074AfterSaleRows()})

	views, err := svc.Query(context.Background(), "", "A1", "13800138000")
	if err == nil {
		t.Fatalf("无绑定身份必须拒绝查询: views=%+v", views)
	}
	if !strings.Contains(err.Error(), "缺少已绑定客户身份") {
		t.Fatalf("错误应说明缺少绑定身份，实际: %v", err)
	}
}

func TestAfterSaleRequesterFiltersRowsByPhone(t *testing.T) {
	svc := NewAfterSaleService(&fakeAfterSaleRepoForRequester{rows: s074AfterSaleRows()})
	ctx := toolidentity.WithCallerID(context.Background(), "13800138000")

	// 走 order_id 分支：orderID 本身不隐含归属，必须按 requester 逐行过滤。
	views, err := svc.Query(ctx, "douyin", "A1", "")
	if err != nil {
		t.Fatalf("绑定身份后查询不应失败: %v", err)
	}
	if len(views) != 1 || views[0].ID != 1 || views[0].CustomerPhone != "138-0013-8000" {
		t.Fatalf("只应返回请求者自己的售后单，实际: %+v", views)
	}
}

func TestAfterSaleRequesterNameFallback(t *testing.T) {
	svc := NewAfterSaleService(&fakeAfterSaleRepoForRequester{rows: s074AfterSaleRows()})
	ctx := toolidentity.WithCallerID(context.Background(), "  ALICE  ")

	views, err := svc.Query(ctx, "", "", "")
	if err != nil {
		t.Fatalf("姓名身份查询不应失败: %v", err)
	}
	if len(views) != 1 || views[0].ID != 1 {
		t.Fatalf("客户名小写相等应匹配自己的售后单，实际: %+v", views)
	}
}
