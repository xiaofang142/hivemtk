package egolite

import (
	"context"
	"errors"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	hrepo "hivemtk-user/internal/repository"
)

// F-S061-01 回归：IngestTelemetry 的租户必须从 ctx 解析，on 模式无绑定整批拒收。

type tenantTelemetryRepo struct {
	calls int
	rows  []*model.EgoliteTelemetry
}

func (f *tenantTelemetryRepo) CreateBatch(_ context.Context, rows []*model.EgoliteTelemetry) error {
	f.calls++
	f.rows = append(f.rows, rows...)
	return nil
}
func (f *tenantTelemetryRepo) ListSince(_ context.Context, _ time.Time) ([]*model.EgoliteTelemetry, error) {
	return nil, nil
}

func TestIngestTelemetryTenantGuard(t *testing.T) {
	prev := tenant.CurrentMode()
	tenant.SetMode(tenant.ModeOn)
	defer tenant.SetMode(prev)

	raw := []map[string]any{{"kind": "run", "ok": true, "duration_ms": 12}}

	// on 模式无绑定：fail-closed，仓储一次都不该被调用。
	repo := &tenantTelemetryRepo{}
	accepted, _, _, err := IngestTelemetry(context.Background(), 7, repo, raw)
	if err == nil {
		t.Fatal("on 模式无租户绑定应报错")
	}
	if accepted != 0 || repo.calls != 0 {
		t.Fatalf("无绑定应整批拒收且 0 次写入，实得 accepted=%d calls=%d", accepted, repo.calls)
	}

	// 显式绑定租户 42：写入行必须落 TenantID=42（不是写死的 1）。
	repo = &tenantTelemetryRepo{}
	ctx := tenant.OnlyTenant(context.Background(), 42)
	accepted, _, _, err = IngestTelemetry(ctx, 7, repo, raw)
	if err != nil {
		t.Fatalf("已绑定租户应写入成功: %v", err)
	}
	if accepted != 1 || repo.calls != 1 || len(repo.rows) != 1 {
		t.Fatalf("应写 1 行，实得 accepted=%d calls=%d rows=%d", accepted, repo.calls, len(repo.rows))
	}
	if repo.rows[0].TenantID != 42 {
		t.Fatalf("写入行 TenantID 应为 42，实得 %d", repo.rows[0].TenantID)
	}
	if repo.rows[0].UserID != 7 {
		t.Fatalf("写入行 UserID 应为 7，实得 %d", repo.rows[0].UserID)
	}
}

// 令牌只证明 userID；归属租户必须经系统用户仓储反查（且用 SystemScope 读）。

type tenantLookupUserRepo struct {
	hrepo.SystemUserRepository // 嵌入接口，只覆写本用例用到的 GetByID
	user                       *model.SystemUser
	err                        error
	sawSystemScope             bool
}

func (f *tenantLookupUserRepo) GetByID(ctx context.Context, _ uint) (*model.SystemUser, error) {
	f.sawSystemScope = tenant.IsSystemScope(ctx)
	return f.user, f.err
}

func TestIngestTelemetryTenantRunnerResolution(t *testing.T) {
	prev := tenant.CurrentMode()
	defer tenant.SetMode(prev)

	plain, err := GenerateEgoToken(77)
	if err != nil {
		t.Fatal(err)
	}
	kv := newMemKV()
	kv.m[egoTokenKVKey] = plain
	ctx := context.Background() // 模拟无租户中间件的 runner engine

	// 正常路径：反查到租户 42，且必须带 SystemScope 读（否则 on 模式隔离回调拒）。
	tenant.SetMode(tenant.ModeOn)
	users := &tenantLookupUserRepo{user: &model.SystemUser{TenantID: 42}}
	svc := NewEgoRunnerAdminService(nil, kv, nil, users)
	uid, tid, ok := svc.AuthenticateWithTenant(ctx, plain)
	if !ok || uid != 77 || tid != 42 {
		t.Fatalf("应解析出 (77,42,true)，实得 (%d,%d,%v)", uid, tid, ok)
	}
	if !users.sawSystemScope {
		t.Fatal("GetByID 必须以 SystemScope 读系统用户表")
	}

	// 反查失败 + on 模式无绑定 ⇒ fail-closed（ok=false，不给后续 Ingest 机会）。
	users = &tenantLookupUserRepo{err: errors.New("db down")}
	svc = NewEgoRunnerAdminService(nil, kv, nil, users)
	if _, tid, ok := svc.AuthenticateWithTenant(ctx, plain); ok || tid != 0 {
		t.Fatalf("反查失败且无绑定应 fail-closed，实得 tid=%d ok=%v", tid, ok)
	}

	// 未注入仓储时退回 ctx：off 模式 ⇒ 默认租户（单机兼容）。
	tenant.SetMode(tenant.ModeOff)
	svc = NewEgoRunnerAdminService(nil, kv, nil)
	if _, tid, ok := svc.AuthenticateWithTenant(ctx, plain); !ok || tid != tenant.DefaultTenantID {
		t.Fatalf("off 模式兜底应 (ok=true,tenant=1)，实得 tid=%d ok=%v", tid, ok)
	}

	// 坏 token 一律拒。
	if _, _, ok := svc.AuthenticateWithTenant(ctx, "eg_77_bad"); ok {
		t.Fatal("无效令牌应拒")
	}
}
