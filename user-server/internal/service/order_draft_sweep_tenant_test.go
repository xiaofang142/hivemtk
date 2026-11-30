// order_draft_sweep_tenant_test.go — T-P1-0201 / F-S094-01
//
// 静态判据钉住装配与扇出两处形状（防止有人把 Fanout 又改回裸调用），
// 动态判据用一个会把 ctx 里的租户号抄下来的假 store 证明"每个活跃租户各跑一轮、
// 结果汇总成一份 report、rounds 只加一次"。
package service

import (
	"context"
	"errors"
	"os"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"hivemtk-user/internal/pkg/tenant"

	"gorm.io/gorm"
)

// TestOrderDraftSweepTenant_WiringPassesDB 装配点必须把 DB 句柄递给 worker。
func TestOrderDraftSweepTenant_WiringPassesDB(t *testing.T) {
	src, err := os.ReadFile("../app/order_draft_wiring.go")
	if err != nil {
		t.Fatalf("读装配文件失败: %v", err)
	}
	re := regexp.MustCompile(`(?m)^\s*rt\.sweeper\s*=\s*service\.NewOrderDraftSweepWorker\([^\n]*\)\s*$`)
	matches := re.FindAllString(string(src), -1)
	if len(matches) != 1 {
		t.Fatalf("装配点应恰有一处 NewOrderDraftSweepWorker，实际 %d 处", len(matches))
	}
	if !strings.Contains(matches[0], ", db)") {
		t.Errorf("装配点必须把 db 递给 worker（否则 on 模式扇出拿不到句柄）: %s", matches[0])
	}
}

// TestOrderDraftSweepTenant_RunOnceFansOut 扇出必须写在 RunOnce 里，
// 裸的 ExpireOverdue/PurgeTerminal 只允许留在 runOnceScoped 内。
func TestOrderDraftSweepTenant_RunOnceFansOut(t *testing.T) {
	src, err := os.ReadFile("order_draft_sweep.go")
	if err != nil {
		t.Fatalf("读 worker 文件失败: %v", err)
	}
	bodyRE := regexp.MustCompile(`(?s)func \(w \*OrderDraftSweepWorker\) RunOnce\(ctx context\.Context\) \*OrderDraftSweepReport \{.*?\n\}`)
	body := bodyRE.FindString(string(src))
	if body == "" {
		t.Fatal("找不到 RunOnce 函数体（签名被改？静态判据需同步）")
	}
	if !strings.Contains(body, "tenant.Fanout(") {
		t.Error("RunOnce 必须经 tenant.Fanout 按租户扇出")
	}
	if !strings.Contains(body, "runOnceScoped(") {
		t.Error("RunOnce 应调用 runOnceScoped 执行单租户清扫")
	}
	for _, forbidden := range []string{"w.svc.ExpireOverdue(ctx)", "w.svc.PurgeTerminal(ctx"} {
		if strings.Contains(body, forbidden) {
			t.Errorf("RunOnce 不得直接调用 %s（没有租户 ctx，on 模式必 fail-closed）", forbidden)
		}
	}
}

// fanoutSweepStore 把每次过期/清理调用收到的租户号抄下来，并按租户注入失败。
// 两段的计数固定返回，便于断言扇出的累加与错误拼接。
type fanoutSweepStore struct {
	*recordingDraftStore
	mu         sync.Mutex
	seenExpire []uint
	seenPurge  []uint
	expireN    int
	purgeN     int
	expireErr  map[uint]error
	purgeErr   map[uint]error
}

func (s *fanoutSweepStore) capture(ctx context.Context, dst *[]uint) {
	id, ok := tenant.FromContext(ctx)
	if !ok {
		id = 0 // 没绑租户也要记成 0，断言会失败但不会误报成功
	}
	s.mu.Lock()
	*dst = append(*dst, id)
	s.mu.Unlock()
}

func (s *fanoutSweepStore) expireOverdue(ctx context.Context, now time.Time, ev func(*OrderDraft)) (int, error) {
	s.capture(ctx, &s.seenExpire)
	if err := s.expireErr[tenantIDOrZero(ctx)]; err != nil {
		return s.expireN, err
	}
	return s.expireN, nil
}

func (s *fanoutSweepStore) purgeTerminal(ctx context.Context, before time.Time) (int, error) {
	s.capture(ctx, &s.seenPurge)
	if err := s.purgeErr[tenantIDOrZero(ctx)]; err != nil {
		return s.purgeN, err
	}
	return s.purgeN, nil
}

func tenantIDOrZero(ctx context.Context) uint {
	id, _ := tenant.FromContext(ctx)
	return id
}

func (s *fanoutSweepStore) snapshotSeen() ([]uint, []uint) {
	s.mu.Lock()
	defer s.mu.Unlock()
	expire := append([]uint(nil), s.seenExpire...)
	purge := append([]uint(nil), s.seenPurge...)
	return expire, purge
}

func newFanoutSweepWorker(s *fanoutSweepStore) *OrderDraftSweepWorker {
	// Fanout 当前实现不使用 db 参数；这里传零值句柄只用于打通"worker 持有句柄"
	// 的真实调用路径，不需要（也不应该）为这个单测连库。
	return NewOrderDraftSweepWorker(newOrderDraftService(nil, s), time.Hour, 0, &gorm.DB{})
}

func setTenantFanout(t *testing.T, ids []uint) {
	t.Helper()
	tenant.SetMode(tenant.ModeOn)
	tenant.SetActiveTenantLoader(func(context.Context) ([]uint, error) {
		return append([]uint(nil), ids...), nil
	})
	t.Cleanup(func() {
		tenant.SetMode(tenant.ModeOff)
		tenant.SetActiveTenantLoader(nil)
	})
}

// 动态：on 模式每个活跃租户都跑一轮过期+清理，汇总成一份 report，rounds 只记一次。
func TestOrderDraftSweepFanout_OnModeRunsPerTenantAndAggregates(t *testing.T) {
	setTenantFanout(t, []uint{3, 5, 9})
	store := &fanoutSweepStore{
		recordingDraftStore: newRecordingStore(),
		expireN:             2,
		purgeN:              1,
	}
	w := newFanoutSweepWorker(store)
	if w.db == nil {
		t.Fatal("worker 未持有 DB 句柄")
	}

	report := w.RunOnce(context.Background())
	if report == nil {
		t.Fatal("RunOnce 返回 nil")
	}
	if report.Failed() {
		t.Fatalf("不该有错误: expire=%q purge=%q", report.ExpireError, report.PurgeError)
	}
	if report.Expired != 6 || report.Purged != 3 {
		t.Errorf("扇出结果应累加三租户（expired=6 purged=3），实际 expired=%d purged=%d", report.Expired, report.Purged)
	}
	if got := w.Rounds(); got != 1 {
		t.Errorf("一轮扇出只应记 1 轮，实际 %d", got)
	}
	if got := w.ExpiredTotal(); got != 6 {
		t.Errorf("ExpiredTotal 应为 6，实际 %d", got)
	}
	if got := w.PurgedTotal(); got != 3 {
		t.Errorf("PurgedTotal 应为 3，实际 %d", got)
	}
	if last := w.LastReport(); last == nil || last.Expired != 6 || last.Purged != 3 {
		t.Errorf("LastReport 应读到汇总结果，实际 %+v", last)
	}
	expireIDs, purgeIDs := store.snapshotSeen()
	want := []uint{3, 5, 9}
	if !equalIDs(expireIDs, want) || !equalIDs(purgeIDs, want) {
		t.Errorf("两段都应按租户 ctx 各跑一次：expire=%v purge=%v want=%v", expireIDs, purgeIDs, want)
	}
}

// 动态：on 模式枚举器漏装配时 fail-closed —— 回调一次都不跑，报告仍标失败。
func TestOrderDraftSweepFanout_LoaderMissingFailsClosed(t *testing.T) {
	tenant.SetMode(tenant.ModeOn)
	tenant.SetActiveTenantLoader(nil)
	t.Cleanup(func() {
		tenant.SetMode(tenant.ModeOff)
		tenant.SetActiveTenantLoader(nil)
	})

	store := &fanoutSweepStore{
		recordingDraftStore: newRecordingStore(),
		expireN:             2,
		purgeN:              1,
	}
	w := newFanoutSweepWorker(store)
	report := w.RunOnce(context.Background())
	if !report.Failed() {
		t.Fatal("枚举器缺失必须报失败（否则静默变成'扫过了但没有行'）")
	}
	if !strings.Contains(report.ExpireError, "枚举器未装配") || !strings.Contains(report.PurgeError, "枚举器未装配") {
		t.Errorf("扇出失败应写进两段错误字段: %+v", report)
	}
	if report.Expired != 0 || report.Purged != 0 {
		t.Errorf("fail-closed 不该清扫任何行: %+v", report)
	}
	expireIDs, purgeIDs := store.snapshotSeen()
	if len(expireIDs) != 0 || len(purgeIDs) != 0 {
		t.Errorf("fail-closed 不得执行任何租户回调: expire=%v purge=%v", expireIDs, purgeIDs)
	}
	if got := w.Rounds(); got != 1 {
		t.Errorf("失败轮也应计入轮次，实际 %d", got)
	}
}

// 动态：单租户失败被拼进报告，不阻断其余租户，计数仍是逐租户之和。
func TestOrderDraftSweepFanout_PerTenantErrorAggregated(t *testing.T) {
	setTenantFanout(t, []uint{3, 5})
	boom := errors.New("租户 5 过期段爆炸")
	store := &fanoutSweepStore{
		recordingDraftStore: newRecordingStore(),
		expireN:             1,
		purgeN:              1,
		expireErr:           map[uint]error{5: boom},
	}
	report := newFanoutSweepWorker(store).RunOnce(context.Background())
	if !strings.Contains(report.ExpireError, boom.Error()) {
		t.Errorf("失败租户的错误要在报告里可见: %+v", report)
	}
	if report.PurgeError != "" {
		t.Errorf("清理段没失败不该带错: %q", report.PurgeError)
	}
	if report.Expired != 2 || report.Purged != 2 {
		t.Errorf("单租户失败不阻断其余（含失败租户已翻的条数）: %+v", report)
	}
	expireIDs, _ := store.snapshotSeen()
	if !equalIDs(expireIDs, []uint{3, 5}) {
		t.Errorf("失败租户之后仍应跑完其余租户: %v", expireIDs)
	}
}

func equalIDs(got, want []uint) bool {
	if len(got) != len(want) {
		return false
	}
	for i := range got {
		if got[i] != want[i] {
			return false
		}
	}
	return true
}
