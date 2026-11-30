package service

// follow_up_port_adapter_tenant_test.go — T-P1-0177 / F-S084-06
// 钉住 portcontract.FollowUpPort 的租户 ctx 契约：CompleteWithResult / Cancel
// 必须先经 requireTenantCtx 校验，再把请求 ctx 原样下传 service；
// 无租户必须 fail-closed，且绝不能悄悄换成 context.Background()（S062-01）。

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"hivemtk-user/internal/aiagent/agent/portcontract"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/repository"
)

// 编译期断言：适配器必须完整实现端口（含两个带 ctx 的写方法）。
var _ portcontract.FollowUpPort = (*FollowUpPortAdapter)(nil)

const followUpPortTenantReminderID = "rem_port_tenant_guard"

// newFollowUpPortTenantAdapter 用内存 service 造一条租户 42 的待办，
// 便于不连库地观察调用是否触达 service / 是否按 ctx 租户过滤。
func newFollowUpPortTenantAdapter(t *testing.T) (*FollowUpPortAdapter, *FollowUpService) {
	t.Helper()
	svc := NewFollowUpService(nil)
	now := time.Now()
	svc.reminders[followUpPortTenantReminderID] = &Reminder{
		ID:          followUpPortTenantReminderID,
		TenantID:    42,
		CustomerID:  "cust-port-tenant",
		OwnerID:     "u-port-tenant",
		Type:        ReminderCustom,
		Status:      "pending",
		DueAt:       now.Add(time.Hour),
		CreatedAt:   now,
		Description: "",
	}
	return &FollowUpPortAdapter{svc: svc}, svc
}

// TestFollowUpPortAdapterFailsClosedWithoutTenant 多租户模式下无租户绑定必须拒绝，
// 拒绝发生在调用 service 之前（nil svc 不 panic），且不改写任何行。
func TestFollowUpPortAdapterFailsClosedWithoutTenant(t *testing.T) {
	prev := tenant.CurrentMode()
	defer tenant.SetMode(prev)
	tenant.SetMode(tenant.ModeOn)

	// svc 为 nil：若适配器先透传再让 service 兜底，这里会 nil pointer panic。
	nilAdapter := &FollowUpPortAdapter{}
	if err := nilAdapter.CompleteWithResult(context.Background(), "rem_missing", string(FollowUpResultContacted), ""); !errors.Is(err, portcontract.ErrTenantRequired) {
		t.Fatalf("CompleteWithResult 无租户期望 ErrTenantRequired，实际 %v", err)
	}
	if err := nilAdapter.Cancel(context.Background(), "rem_missing"); !errors.Is(err, portcontract.ErrTenantRequired) {
		t.Fatalf("Cancel 无租户期望 ErrTenantRequired，实际 %v", err)
	}

	// 行确实存在时同样拒绝，并且零副作用（不得触达 service 改写状态）。
	adapter, svc := newFollowUpPortTenantAdapter(t)
	if err := adapter.CompleteWithResult(context.Background(), followUpPortTenantReminderID, string(FollowUpResultContacted), ""); !errors.Is(err, portcontract.ErrTenantRequired) {
		t.Fatalf("CompleteWithResult 无租户期望 ErrTenantRequired，实际 %v", err)
	}
	if got := svc.reminders[followUpPortTenantReminderID].Status; got != "pending" {
		t.Fatalf("无租户完成不得改写行状态，实际 %q", got)
	}
	if err := adapter.Cancel(context.Background(), followUpPortTenantReminderID); !errors.Is(err, portcontract.ErrTenantRequired) {
		t.Fatalf("Cancel 无租户期望 ErrTenantRequired，实际 %v", err)
	}
	if got := svc.reminders[followUpPortTenantReminderID].Status; got != "pending" {
		t.Fatalf("无租户取消不得改写行状态，实际 %q", got)
	}
}

// TestFollowUpPortAdapterThreadsRequestCtx 适配器必须把调用方 ctx 原样下传：
// 内存路径先钉住跨租户不得放行；测试库路径钉住带租户调用成功、无租户调用被拒。
func TestFollowUpPortAdapterThreadsRequestCtx(t *testing.T) {
	prev := tenant.CurrentMode()
	defer tenant.SetMode(prev)
	tenant.SetMode(tenant.ModeOn)

	// 源码判据：DB 不可用时依然钉住“校验 + 透传请求 ctx”，排除回退到
	// context.Background() 或绕过 requireTenantCtx 的退化。
	assertFollowUpPortCtxSource(t)

	// 内存路径：租户 43 的 ctx 不得改写租户 42 的行；若适配器丢了请求 ctx
	// 或换成 Background，service 侧就看不到租户，会错误地放行。
	adapter, svc := newFollowUpPortTenantAdapter(t)
	otherCtx := tenant.WithTenantID(context.Background(), 43)
	if err := adapter.CompleteWithResult(otherCtx, followUpPortTenantReminderID, string(FollowUpResultContacted), ""); err == nil {
		t.Fatal("跨租户 ctx 必须被 service 拒绝；适配器疑似丢了请求 ctx")
	}
	if got := svc.reminders[followUpPortTenantReminderID].Status; got != "pending" {
		t.Fatalf("跨租户调用不得改写行，实际 %q", got)
	}
	if err := adapter.Cancel(otherCtx, followUpPortTenantReminderID); err == nil {
		t.Fatal("跨租户 ctx 取消必须被 service 拒绝；适配器疑似丢了请求 ctx")
	}
	if got := svc.reminders[followUpPortTenantReminderID].Status; got != "pending" {
		t.Fatalf("跨租户取消不得改写行，实际 %q", got)
	}

	// 测试库配置门未给出口令时按 testutil 的安全门口径如实跳过 DB 路径。
	if os.Getenv("POSTGRES_TEST_DSN") == "" && os.Getenv("POSTGRES_TEST_PASSWORD") == "" && os.Getenv("POSTGRES_PASSWORD") == "" {
		t.Skip("未配置测试库口令：按 testutil 安全门跳过 DB 路径（源码与内存判据已执行）")
	}
	db := testutil.NewTestDB(t, &model.FollowUpReminder{}) // DB 不可达时 helper 自行 Skip
	store := repository.NewFollowUpReminderRepositoryWithDB(db)
	port := &FollowUpPortAdapter{svc: NewFollowUpServiceWithStore(NewCustomerJourneyService(), store)}

	ctx := tenant.WithTenantID(context.Background(), 42)
	now := time.Now()
	for _, row := range []*model.FollowUpReminder{
		{ID: "rem_port_db_done", TenantID: 42, CustomerID: "cust-1", OwnerID: "u1", Type: "custom", Priority: 1, Title: "完成", DueAt: now.Add(time.Hour), CreatedAt: now, Status: "pending"},
		{ID: "rem_port_db_cancel", TenantID: 42, CustomerID: "cust-2", OwnerID: "u1", Type: "custom", Priority: 1, Title: "取消", DueAt: now.Add(time.Hour), CreatedAt: now, Status: "pending"},
		{ID: "rem_port_db_noctx", TenantID: 42, CustomerID: "cust-3", OwnerID: "u1", Type: "custom", Priority: 1, Title: "无租户", DueAt: now.Add(time.Hour), CreatedAt: now, Status: "pending"},
	} {
		if err := db.Create(row).Error; err != nil {
			t.Fatalf("预置跟进行 %s 失败：%v", row.ID, err)
		}
	}

	if err := port.CompleteWithResult(ctx, "rem_port_db_done", string(FollowUpResultContacted), "port"); err != nil {
		t.Fatalf("带租户 ctx 完成失败：%v", err)
	}
	if err := port.Cancel(ctx, "rem_port_db_cancel"); err != nil {
		t.Fatalf("带租户 ctx 取消失败：%v", err)
	}
	if err := port.CompleteWithResult(context.Background(), "rem_port_db_noctx", string(FollowUpResultContacted), ""); !errors.Is(err, portcontract.ErrTenantRequired) {
		t.Fatalf("无租户完成期望 ErrTenantRequired，实际 %v", err)
	}
	if err := port.Cancel(context.Background(), "rem_port_db_noctx"); !errors.Is(err, portcontract.ErrTenantRequired) {
		t.Fatalf("无租户取消期望 ErrTenantRequired，实际 %v", err)
	}

	for _, want := range []struct{ id, status string }{
		{"rem_port_db_done", "done"},
		{"rem_port_db_cancel", "canceled"},
		{"rem_port_db_noctx", "pending"},
	} {
		row, err := store.GetByID(ctx, want.id)
		if err != nil {
			t.Fatalf("回读 %s 失败：%v", want.id, err)
		}
		if row.Status != want.status {
			t.Errorf("%s 状态=%q，期望 %q", want.id, row.Status, want.status)
		}
	}
}

// assertFollowUpPortCtxSource 读源码核对两件事：
//  1. 端口签名带 ctx；2. 适配器两个写方法都 requireTenantCtx(ctx) 且不含 context.Background()。
func assertFollowUpPortCtxSource(t *testing.T) {
	t.Helper()

	portSrc, err := os.ReadFile(filepath.Join("..", "aiagent", "agent", "portcontract", "followup.go"))
	if err != nil {
		t.Fatalf("读 portcontract/followup.go 失败：%v", err)
	}
	for _, sig := range []string{"CompleteWithResult(ctx context.Context", "Cancel(ctx context.Context"} {
		if !strings.Contains(string(portSrc), sig) {
			t.Errorf("portcontract.FollowUpPort 缺少签名 %q", sig)
		}
	}

	adapterSrc, err := os.ReadFile("tool_ports_adapter.go")
	if err != nil {
		t.Fatalf("读 tool_ports_adapter.go 失败：%v", err)
	}
	for _, method := range []string{"CompleteWithResult", "Cancel"} {
		start := strings.Index(string(adapterSrc), "func (a *FollowUpPortAdapter) "+method+"(")
		if start < 0 {
			t.Fatalf("找不到 FollowUpPortAdapter.%s 实现", method)
		}
		body := string(adapterSrc)[start:]
		if next := strings.Index(body, "\nfunc "); next > 0 {
			body = body[:next]
		}
		if !strings.Contains(body, "requireTenantCtx(ctx)") {
			t.Errorf("%s 未调用 requireTenantCtx(ctx)", method)
		}
		if strings.Contains(body, "context.Background()") {
			t.Errorf("%s 不得使用 context.Background() 顶替请求 ctx", method)
		}
	}
}
