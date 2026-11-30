package service

import (
	"context"
	"errors"
	"testing"

	"hivemtk-user/internal/aiagent/agent/portcontract"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/repository"

	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

// 编译期钉住 SessionPort 接口形状：GetMessages 的第一参数必须是 ctx（T-P1-0125）。
var _ portcontract.SessionPort = (*SessionPortAdapter)(nil)

// TestSessionPortAdapterFailsClosedWithoutTenant 多租户模式下无租户绑定的
// GetMessages 必须 fail-closed，且不得触达 service（S062-01 / F-S064-02）。
// 本用例不连库：适配器拒绝发生在调用 svc 之前。
func TestSessionPortAdapterFailsClosedWithoutTenant(t *testing.T) {
	prev := tenant.CurrentMode()
	defer tenant.SetMode(prev)
	tenant.SetMode(tenant.ModeOn)

	// svc 由构造器默认创建，但拒绝路径不应触达它（此时全局 DB 句柄可能为 nil）。
	adapter := NewSessionPortAdapter(nil)

	msgs, total, err := adapter.GetMessages(context.Background(), "sess-x", 1, 20)
	if !errors.Is(err, portcontract.ErrTenantRequired) {
		t.Fatalf("期望 ErrTenantRequired，实际 %v", err)
	}
	if msgs != nil || total != 0 {
		t.Fatalf("被拒绝的调用不应返回数据：messages=%v total=%d", msgs, total)
	}
}

// TestSessionPortAdapterGetMessagesThreadsCtxDryRun 不连库的 ctx 下传判据。
//
// DryRun 句柄不执行 SQL，但仓储查询仍走 GORM callback；在 callback 里直接观察
// Statement.Context，即可在没有测试库的环境里抓住「适配器改回 context.Background()」
// 的回归（真实 DB 版见 TestSessionPortAdapterThreadsRequestCtx）。
func TestSessionPortAdapterGetMessagesThreadsCtxDryRun(t *testing.T) {
	prev := tenant.CurrentMode()
	defer tenant.SetMode(prev)
	tenant.SetMode(tenant.ModeOn)

	database, err := gorm.Open(postgres.New(postgres.Config{
		DSN: "host=127.0.0.1 port=1 sslmode=disable",
	}), &gorm.Config{DryRun: true, DisableAutomaticPing: true})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := database.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })

	var seen []context.Context
	if err := database.Callback().Query().Before("gorm:query").Register("test:session_port_ctx_probe", func(tx *gorm.DB) {
		seen = append(seen, tx.Statement.Context)
	}); err != nil {
		t.Fatal(err)
	}

	svc := &CustomerSessionService{
		sessionRepo: repository.NewCustomerSessionRepositoryWithDB(database),
		messageRepo: repository.NewSessionMessageRepositoryWithDB(database),
	}
	adapter := NewSessionPortAdapter(svc)

	// DryRun 不返回行，忽略业务结果，只看仓储实际收到的 ctx。
	_, _, _ = adapter.GetMessages(tenant.WithTenantID(context.Background(), 42), "sess-dryrun-ctx", 1, 20)
	if len(seen) < 2 {
		t.Fatalf("应观察到至少两次仓储查询（会话 + 消息），实际 %d 次", len(seen))
	}
	for i, got := range seen {
		id, ok := tenant.FromContext(got)
		if !ok || id != 42 {
			t.Fatalf("第 %d 次仓储查询的 ctx 租户=(%d,%v)，期望 (42,true)：适配器丢了请求 ctx", i+1, id, ok)
		}
	}
}

// TestSessionPortAdapterThreadsRequestCtx DB 版：租户 ctx 必须贯通到两条仓储查询，
// 否则多租户隔离 callback 会 fail-closed（S062-01 / F-S064-02）。
func TestSessionPortAdapterThreadsRequestCtx(t *testing.T) {
	database := testutil.NewTestDB(t, &model.CustomerSession{}, &model.SessionMessage{})
	prev := tenant.CurrentMode()
	defer tenant.SetMode(prev)
	tenant.SetMode(tenant.ModeOn)

	ctx := tenant.WithTenantID(context.Background(), 42)
	session := &model.CustomerSession{
		TenantID:  42,
		SessionID: "sess-ctx",
		Platform:  model.PlatformWebEmbed,
		Status:    model.SessionStatusPending,
	}
	if err := database.WithContext(ctx).Create(session).Error; err != nil {
		t.Fatalf("seed session: %v", err)
	}
	msg := &model.SessionMessage{
		TenantID:   42,
		SessionID:  "sess-ctx",
		SenderType: "customer",
		Content:    "ctx-threading",
	}
	if err := database.WithContext(ctx).Create(msg).Error; err != nil {
		t.Fatalf("seed message: %v", err)
	}

	svc := &CustomerSessionService{
		sessionRepo: repository.NewCustomerSessionRepositoryWithDB(database),
		messageRepo: repository.NewSessionMessageRepositoryWithDB(database),
	}
	adapter := NewSessionPortAdapter(svc)

	msgs, total, err := adapter.GetMessages(ctx, "sess-ctx", 1, 20)
	if err != nil {
		t.Fatalf("带租户 ctx 的 GetMessages 失败（适配器可能丢了 ctx）：%v", err)
	}
	if total != 1 || len(msgs) != 1 {
		t.Fatalf("期望 1 条消息 / total=1，实际 %d 条 / total=%d", len(msgs), total)
	}
	if msgs[0].Content != "ctx-threading" {
		t.Fatalf("读到错误消息：%q", msgs[0].Content)
	}

	msgs, total, err = adapter.GetMessages(context.Background(), "sess-ctx", 1, 20)
	if !errors.Is(err, portcontract.ErrTenantRequired) {
		t.Fatalf("无租户 ctx 期望 ErrTenantRequired，实际 %v", err)
	}
	if msgs != nil || total != 0 {
		t.Fatalf("被拒绝的调用不应返回数据：messages=%v total=%d", msgs, total)
	}
}
