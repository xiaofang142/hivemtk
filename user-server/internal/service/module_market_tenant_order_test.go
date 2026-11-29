package service

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"hivemtk-user/internal/config"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
)

// F-S092-02 回归：多租户下模块订单的平台回源必须证明订单归属。
// 本地镜像按租户隔离，查不到既可能是"没落镜像"，也可能是"别人家的单"。

// emptyModuleOrderRepo 本地订单镜像恒为空（模拟"未落镜像"）。
type emptyModuleOrderRepo struct{}

func (emptyModuleOrderRepo) Upsert(context.Context, *model.ModuleOrder) error { return nil }
func (emptyModuleOrderRepo) GetByOrderNo(context.Context, string) (*model.ModuleOrder, error) {
	return nil, nil
}
func (emptyModuleOrderRepo) GetByClientOrderNo(context.Context, string) (*model.ModuleOrder, error) {
	return nil, nil
}
func (emptyModuleOrderRepo) List(context.Context, int, int) ([]*model.ModuleOrder, int64, error) {
	return nil, 0, nil
}

// orderFallbackStub 平台桩：订单详情返回固定 tenant_code，并统计 pay 调用次数。
type orderFallbackStub struct {
	tenantCode string
	getCalls   int32
	payCalls   int32
}

func newOrderFallbackStub(t *testing.T, tenantCode string) *orderFallbackStub {
	t.Helper()
	stub := &orderFallbackStub{tenantCode: tenantCode}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if strings.HasSuffix(r.URL.Path, "/pay") {
			atomic.AddInt32(&stub.payCalls, 1)
			_ = json.NewEncoder(w).Encode(map[string]any{"code": 200, "msg": "", "data": map[string]any{
				"order_no": "ORD-OWNED", "status": "pending_payment", "total_amount_cents": 9900,
				"payment": map[string]any{"pay_url": "https://pay.example.com/submit.php"},
			}})
			return
		}
		atomic.AddInt32(&stub.getCalls, 1)
		_ = json.NewEncoder(w).Encode(map[string]any{"code": 200, "msg": "", "data": map[string]any{
			"order": map[string]any{
				"order_no": "ORD-OWNED", "status": "pending_payment", "tenant_code": stub.tenantCode,
			},
			"status":      "pending_payment",
			"tenant_code": stub.tenantCode,
		}})
	}))
	t.Cleanup(srv.Close)
	withPlatformEndpointCfg(t, &config.PlatformConfig{APIURL: srv.URL, Secret: "test-secret"})
	return stub
}

func setupModuleOrderFallbackTest(t *testing.T, platformTenantCode string) (*ModuleCatalogService, context.Context, *orderFallbackStub, *model.Tenant) {
	t.Helper()
	withTenantMode(t, tenant.ModeOn)
	t.Setenv("PLATFORM_ENABLED", "true")
	t.Setenv("PLATFORM_MERCHANT_KEY", "MKE2E")

	database := setupTenantCodeDB(t)
	mine := &model.Tenant{Code: "t-mine", Name: "本租户"}
	if err := database.Create(mine).Error; err != nil {
		t.Fatalf("写入本租户失败: %v", err)
	}
	other := &model.Tenant{Code: "t-foreign", Name: "外部租户"}
	if err := database.Create(other).Error; err != nil {
		t.Fatalf("写入外部租户失败: %v", err)
	}

	stub := newOrderFallbackStub(t, platformTenantCode)
	svc := NewModuleCatalogServiceWithRepos(nil, emptyModuleOrderRepo{})
	ctx := tenant.WithTenantID(context.Background(), mine.ID)
	return svc, ctx, stub, mine
}

// TestOrderDetail_ForeignTenantOrderNotFound 外部租户的订单回源必须 404。
func TestOrderDetail_ForeignTenantOrderNotFound(t *testing.T) {
	svc, ctx, stub, _ := setupModuleOrderFallbackTest(t, "t-foreign")

	if _, err := svc.OrderDetail(ctx, "ORD-OWNED"); !errors.Is(err, ErrModuleOrderNotFound) {
		t.Fatalf("外部租户订单应返回 ErrModuleOrderNotFound，实际 %v", err)
	}
	if atomic.LoadInt32(&stub.getCalls) == 0 {
		t.Error("应回源平台核对归属（否则无从判断是不是别人家的单）")
	}
}

// TestOrderDetail_SameTenantFallbackAllowed 本租户未落镜像的订单仍可回源。
func TestOrderDetail_SameTenantFallbackAllowed(t *testing.T) {
	svc, ctx, _, _ := setupModuleOrderFallbackTest(t, "t-mine")

	got, err := svc.OrderDetail(ctx, "ORD-OWNED")
	if err != nil {
		t.Fatalf("本租户订单回源应放行: %v", err)
	}
	if got == nil || got.OrderNo != "ORD-OWNED" {
		t.Fatalf("订单详情不正确: %+v", got)
	}
}

// TestPayOrder_ForeignTenantOrderRejected 外部租户的订单不得申请支付参数。
func TestPayOrder_ForeignTenantOrderRejected(t *testing.T) {
	svc, ctx, stub, _ := setupModuleOrderFallbackTest(t, "t-foreign")

	if _, err := svc.PayOrder(ctx, "ORD-OWNED"); !errors.Is(err, ErrModuleOrderNotFound) {
		t.Fatalf("外部租户订单应返回 ErrModuleOrderNotFound，实际 %v", err)
	}
	if n := atomic.LoadInt32(&stub.payCalls); n != 0 {
		t.Errorf("外部租户订单不应触发支付参数申请，实际 %d 次", n)
	}
}

// TestPayOrder_SameTenantFallbackAllowed 本租户订单可正常申请支付参数。
func TestPayOrder_SameTenantFallbackAllowed(t *testing.T) {
	svc, ctx, stub, _ := setupModuleOrderFallbackTest(t, "t-mine")

	res, err := svc.PayOrder(ctx, "ORD-OWNED")
	if err != nil {
		t.Fatalf("本租户订单应放行: %v", err)
	}
	if res.Payment == nil || res.Payment.PayURL == "" {
		t.Fatalf("应透传平台 payment 段: %+v", res.Payment)
	}
	if n := atomic.LoadInt32(&stub.payCalls); n != 1 {
		t.Errorf("应恰好申请一次支付参数，实际 %d 次", n)
	}
}

// TestPayOrder_SystemScopeBypassesTenantOwnership 平台运营方（SystemScope）保留回源能力。
func TestPayOrder_SystemScopeBypassesTenantOwnership(t *testing.T) {
	svc, ctx, _, mine := setupModuleOrderFallbackTest(t, "t-foreign")
	sysCtx := tenant.WithSystemScope(tenant.WithTenantID(ctx, mine.ID))

	if _, err := svc.PayOrder(sysCtx, "ORD-OWNED"); err != nil {
		t.Fatalf("SystemScope 应放行平台回源: %v", err)
	}
}
