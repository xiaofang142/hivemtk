package reflux

import (
	"context"
	"os"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
)

// tenantCaptureRepo 纯内存 fake：记录 UpsertUnknownQuestion 收到的行与 ctx。
type tenantCaptureRepo struct {
	mu   sync.Mutex
	rows []model.UnknownQuestion
	ctxs []context.Context
}

func (r *tenantCaptureRepo) UpsertUnknownQuestion(ctx context.Context, row *model.UnknownQuestion) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.rows = append(r.rows, *row)
	r.ctxs = append(r.ctxs, ctx)
	return nil
}

func (r *tenantCaptureRepo) count() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.rows)
}

func (r *tenantCaptureRepo) at(i int) (model.UnknownQuestion, context.Context) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if i >= len(r.rows) {
		panic("tenantCaptureRepo: index out of range")
	}
	return r.rows[i], r.ctxs[i]
}

func newTenantCollector(t *testing.T, repo collectorRepo) *Collector {
	t.Helper()
	c := NewCollector(repo, 8, true)
	t.Cleanup(func() {
		close(c.ch) // 让 consumeLoop 排空后退出，避免 Stop() 的固定 5s 等待
		c.wg.Wait()
	})
	return c
}

// TestCollectorTenantCarriedInEvent on 模式：事件租户必须贯通到落库行与.ctx。
func TestCollectorTenantCarriedInEvent(t *testing.T) {
	prev := tenant.CurrentMode()
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() { tenant.SetMode(prev) })

	repo := &tenantCaptureRepo{}
	c := newTenantCollector(t, repo)
	c.Emit(Event{TenantID: 7, Question: "tenant-7-question", Source: model.UQSourceLowConfidence})

	requireEventually(t, 2*time.Second, func() bool { return repo.count() == 1 },
		"带租户事件应被消费并 upsert")
	row, ctx := repo.at(0)
	if row.TenantID != 7 {
		t.Fatalf("落库行 TenantID = %d, want 7", row.TenantID)
	}
	got, ok := tenant.FromContext(ctx)
	if !ok || got != 7 {
		t.Fatalf("upsert ctx 租户 = (%d,%v), want (7,true)", got, ok)
	}
}

// TestCollectorTenantZeroDroppedOnMode on 模式：TenantID=0 必须 fail-closed 丢弃。
// 利用 channel 的 FIFO：先发无租户事件，再发带租户事件；后者被消费即证明前者已处理。
func TestCollectorTenantZeroDroppedOnMode(t *testing.T) {
	prev := tenant.CurrentMode()
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() { tenant.SetMode(prev) })

	repo := &tenantCaptureRepo{}
	c := newTenantCollector(t, repo)
	c.Emit(Event{TenantID: 0, Question: "no-tenant-question"})
	c.Emit(Event{TenantID: 7, Question: "with-tenant-question"})

	requireEventually(t, 2*time.Second, func() bool { return repo.count() == 1 },
		"无租户事件应被丢弃，只有后一条带租户事件落库")
	row, _ := repo.at(0)
	if row.TenantID != 7 || row.Question != "with-tenant-question" {
		t.Fatalf("无租户事件不应落库, got tenant=%d question=%q", row.TenantID, row.Question)
	}
}

// TestCollectorTenantZeroFallbackOffMode off 模式：TenantID=0 回退默认租户。
func TestCollectorTenantZeroFallbackOffMode(t *testing.T) {
	prev := tenant.CurrentMode()
	tenant.SetMode(tenant.ModeOff)
	t.Cleanup(func() { tenant.SetMode(prev) })

	repo := &tenantCaptureRepo{}
	c := newTenantCollector(t, repo)
	c.Emit(Event{TenantID: 0, Question: "off-mode-question"})

	requireEventually(t, 2*time.Second, func() bool { return repo.count() == 1 },
		"off 模式无租户事件应落默认租户")
	row, ctx := repo.at(0)
	if row.TenantID != tenant.DefaultTenantID {
		t.Fatalf("落库行 TenantID = %d, want %d", row.TenantID, tenant.DefaultTenantID)
	}
	got, ok := tenant.FromContext(ctx)
	if !ok || got != tenant.DefaultTenantID {
		t.Fatalf("upsert ctx 租户 = (%d,%v), want (%d,true)", got, ok, tenant.DefaultTenantID)
	}
}

// TestCollectorTenantStatic 静态钉住：Event 带租户，消费端只用事件租户绑定 ctx。
func TestCollectorTenantStatic(t *testing.T) {
	src, err := os.ReadFile("collector.go")
	if err != nil {
		t.Fatalf("read collector.go: %v", err)
	}
	text := string(src)
	if !strings.Contains(text, "TenantID     uint") {
		t.Error("Event 必须携带 TenantID")
	}
	if !strings.Contains(text, "tenant.OnlyTenant(") {
		t.Error("processOne 必须用 tenant.OnlyTenant 绑定事件租户")
	}
	if !regexp.MustCompile(`TenantID:\s+tid,`).MatchString(text) {
		t.Error("UnknownQuestion 必须写事件租户，而非硬编码 0")
	}
	if regexp.MustCompile(`TenantID:\s+0,`).MatchString(text) {
		t.Error("UnknownQuestion 构造里不得再出现 TenantID: 0")
	}
	if !strings.Contains(text, "tenant.IsMultiTenant()") {
		t.Error("on 模式缺租户必须 fail-closed 丢弃")
	}
}
