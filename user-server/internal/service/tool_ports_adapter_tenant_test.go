package service

import (
	"context"
	"errors"
	"testing"

	"hivemtk-user/internal/aiagent/agent/portcontract"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/repository"
)

// recordingCustomerRepo 只实现 Create/FindByIdentity，并记录收到的 ctx 租户。
// 其余方法由嵌入的接口提供 nil 实现 —— 本测试不触达它们。
type recordingCustomerRepo struct {
	repository.CustomerRepository

	tenantSeen uint
	hasTenant  bool
}

func (r *recordingCustomerRepo) FindByIdentity(ctx context.Context, _, _, _, _, _ string) (*model.Customer, error) {
	r.tenantSeen, r.hasTenant = tenant.FromContext(ctx)
	return nil, nil
}

func (r *recordingCustomerRepo) Create(ctx context.Context, _ *model.Customer) error {
	r.tenantSeen, r.hasTenant = tenant.FromContext(ctx)
	return nil
}

// TestCustomerPortAdapterThreadsRequestCtx 适配器必须把调用方 ctx 原样下传，
// 租户随 ctx 到达仓储层（S062-01 修复前适配器用 context.Background()）。
func TestCustomerPortAdapterThreadsRequestCtx(t *testing.T) {
	prev := tenant.CurrentMode()
	defer tenant.SetMode(prev)
	tenant.SetMode(tenant.ModeOn)

	repo := &recordingCustomerRepo{}
	adapter := NewCustomerPortAdapter(&CustomerService{repo: repo})

	ctx := tenant.WithTenantID(context.Background(), 42)
	if _, err := adapter.CreateOrUpdate(ctx, &portcontract.CustomerIdentity{Phone: "13800138000"}); err != nil {
		t.Fatalf("CreateOrUpdate 失败：%v", err)
	}
	if !repo.hasTenant || repo.tenantSeen != 42 {
		t.Fatalf("仓储收到租户=(%d,%v)，期望 (42,true)：适配器丢了请求 ctx", repo.tenantSeen, repo.hasTenant)
	}
}

// TestCustomerPortAdapterFailsClosedWithoutTenant 多租户模式下无租户绑定必须拒绝，
// 不得以无租户 ctx 触达仓储（S062-01）。
func TestCustomerPortAdapterFailsClosedWithoutTenant(t *testing.T) {
	prev := tenant.CurrentMode()
	defer tenant.SetMode(prev)
	tenant.SetMode(tenant.ModeOn)

	repo := &recordingCustomerRepo{}
	adapter := NewCustomerPortAdapter(&CustomerService{repo: repo})

	_, err := adapter.CreateOrUpdate(context.Background(), &portcontract.CustomerIdentity{Phone: "13800138000"})
	if !errors.Is(err, portcontract.ErrTenantRequired) {
		t.Fatalf("期望 ErrTenantRequired，实际 %v", err)
	}
	if repo.hasTenant {
		t.Fatal("被拒绝的调用不应触达仓储")
	}
}

// TestRequireTenantCtxModes 单租户模式放行，多租户模式要求绑定。
func TestRequireTenantCtxModes(t *testing.T) {
	prev := tenant.CurrentMode()
	defer tenant.SetMode(prev)

	tenant.SetMode(tenant.ModeOff)
	if _, err := requireTenantCtx(context.Background()); err != nil {
		t.Fatalf("单租户模式应放行：%v", err)
	}

	tenant.SetMode(tenant.ModeOn)
	if _, err := requireTenantCtx(context.Background()); !errors.Is(err, portcontract.ErrTenantRequired) {
		t.Fatalf("多租户模式应拒绝：%v", err)
	}
	if _, err := requireTenantCtx(tenant.WithTenantID(context.Background(), 1)); err != nil {
		t.Fatalf("已绑定租户应放行：%v", err)
	}
}
