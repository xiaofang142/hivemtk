package service

import (
	"context"
	"hivemtk-user/internal/capregistry"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/repository"

	"gorm.io/gorm"
)

const unkPlatform = "douyin"

func newUnknownFixture(t *testing.T) (*gorm.DB, *InboxIngressService) {
	t.Helper()
	database := testutil.NewTestDB(t, &model.MessageHub{})
	return database, NewInboxIngressService(capregistry.AuthorizeBridgeSubmission)
}

func unkScopeCtx() context.Context {
	return tenant.WithSystemScope(context.Background())
}

func seedUnkRow(t *testing.T, db *gorm.DB, msgID, conv, status string, tenantID uint) uint {
	t.Helper()
	row := &model.MessageHub{
		TenantID:       tenantID,
		Platform:       unkPlatform,
		AccountID:      "acc1",
		ConversationID: conv,
		MsgID:          msgID,
		MsgType:        "text",
		Content:        "c-" + msgID,
		Direction:      "outbound",
		Status:         status,
	}
	if err := db.WithContext(unkScopeCtx()).Create(row).Error; err != nil {
		t.Fatalf("seed %s 失败: %v", msgID, err)
	}
	return row.ID
}

type unkRow struct {
	Status       string
	PushError    string
	PushAttempts int
	SentAt       time.Time
	ClaimedAt    *time.Time
}

func readUnkRow(t *testing.T, db *gorm.DB, msgID string) unkRow {
	t.Helper()
	var got unkRow
	err := db.WithContext(unkScopeCtx()).Model(&model.MessageHub{}).
		Select("status, push_error, push_attempts, sent_at, claimed_at").
		Where("platform = ? AND msg_id = ?", unkPlatform, msgID).
		Scan(&got).Error
	if err != nil {
		t.Fatalf("回读 %s 失败: %v", msgID, err)
	}
	return got
}

func unkIDOf(t *testing.T, db *gorm.DB, msgID string) uint {
	t.Helper()
	var id uint
	if err := db.WithContext(unkScopeCtx()).Model(&model.MessageHub{}).Select("id").
		Where("platform = ? AND msg_id = ?", unkPlatform, msgID).Scan(&id).Error; err != nil || id == 0 {
		t.Fatalf("取 %s 行 id 失败: id=%d err=%v", msgID, id, err)
	}
	return id
}

func msgIDsOf(rows []*model.MessageHub) []string {
	out := make([]string, 0, len(rows))
	for _, r := range rows {
		out = append(out, r.MsgID)
	}
	return out
}

func TestAckUnknown_EntryAndPersistence(t *testing.T) {
	db, svc := newUnknownFixture(t)
	ctx := context.Background()
	seedUnkRow(t, db, "unk-in-1", "conv-1", "pending", 1)

	res, err := svc.AckOutboundDeliveredDetailed(ctx, unkPlatform, "acc1", []string{"unk-in-1"}, "", model.BridgeAckStatusUnknown, nil)
	if err != nil {
		t.Fatalf("ack unknown 失败: %v", err)
	}
	if res.AffectedCount != 1 || res.UnknownItemsCount != 1 {
		t.Fatalf("affected/unknown = %d/%d, want 1/1, res=%+v", res.AffectedCount, res.UnknownItemsCount, res)
	}
	if len(res.Items) != 1 || res.Items[0].Status != model.BridgeAckStatusUnknown {
		t.Fatalf("items = %+v, want 单行 status=unknown", res.Items)
	}

	row := readUnkRow(t, db, "unk-in-1")
	if row.Status != model.BridgeAckStatusUnknown {
		t.Errorf("status = %q, want unknown", row.Status)
	}
	if row.PushError != "ack_unknown" {
		t.Errorf("push_error = %q, want ack_unknown（unknown 来源痕迹）", row.PushError)
	}
	if row.SentAt.IsZero() {
		t.Errorf("sent_at 不应为零（unknown 翻转照写 sent_at）")
	}
}

func TestAckUnknown_InvalidTerminalStillRejected(t *testing.T) {
	db, svc := newUnknownFixture(t)
	ctx := context.Background()
	seedUnkRow(t, db, "unk-inv-1", "conv-1", "pending", 1)

	for _, bad := range []string{"sent", "read", "UNKNOWN"} {
		res, err := svc.AckOutboundDeliveredDetailed(ctx, unkPlatform, "acc1", []string{"unk-inv-1"}, "", bad, nil)
		if err == nil {
			t.Fatalf("terminalStatus=%q 应报错，实际 res=%+v", bad, res)
		}
		if res != nil {
			t.Errorf("terminalStatus=%q 应返 nil result，实际 %+v", bad, res)
		}
	}
	row := readUnkRow(t, db, "unk-inv-1")
	if row.Status != "pending" {
		t.Errorf("拒绝后行不得翻转: status=%q", row.Status)
	}
}

func TestUnknownRow_InvisibleToAllResendPaths(t *testing.T) {
	db, svc := newUnknownFixture(t)
	ctx := localBridgeSubmitContext(t, tenant.WithTenantID(context.Background(), 1), unkPlatform, "acc1", "text")

	seedUnkRow(t, db, "unk-claim-p", "conv-1", "pending", 1)
	seedUnkRow(t, db, "unk-claim-u", "conv-1", model.BridgeAckStatusUnknown, 1)
	rows, err := svc.ClaimPendingOutbound(ctx, unkPlatform, "acc1", 10)
	if err != nil {
		t.Fatalf("ClaimPendingOutbound 失败: %v", err)
	}
	if len(rows) != 1 || rows[0].MsgID != "unk-claim-p" {
		t.Fatalf("认领应只返回 pending 行，实际 %v", msgIDsOf(rows))
	}
	items := commitOutboundAckItems(t, svc, ctx, rows...)
	items[0].Status = model.BridgeAckStatusUnknown
	result, err := svc.AckOutboundClaims(ctx, unkPlatform, "acc1", items)
	if err != nil || result.AffectedCount != 1 || result.UnknownItemsCount != 1 {
		t.Fatalf("当前提交租约必须恰确认1条unknown：result=%+v err=%v", result, err)
	}
	if row := readUnkRow(t, db, "unk-claim-p"); row.Status != model.BridgeAckStatusUnknown || row.PushError != "ack_unknown" {
		t.Fatalf("拨旧租约前必须已落unknown终态：%+v", row)
	}
	past := time.Now().Add(-2 * InboxOutboundClaimTimeout)
	if err := db.WithContext(unkScopeCtx()).Model(&model.MessageHub{}).
		Where("platform = ? AND msg_id = ?", unkPlatform, "unk-claim-p").
		Update("claimed_at", past).Error; err != nil {
		t.Fatalf("拨旧 claimed_at 失败: %v", err)
	}
	rows, err = svc.ClaimPendingOutbound(ctx, unkPlatform, "acc1", 10)
	if err != nil {
		t.Fatalf("二次认领失败: %v", err)
	}
	if len(rows) != 0 {
		t.Fatalf("unknown 行被回收重发（30s 租约场景失守）: %v", msgIDsOf(rows))
	}
	row := readUnkRow(t, db, "unk-claim-p")
	if row.Status != model.BridgeAckStatusUnknown || row.PushError != "ack_unknown" {
		t.Errorf("租约过期后行被改写: %+v", row)
	}
	if row.PushAttempts != 1 {
		t.Errorf("push_attempts = %d, want 1（回收不得清零/累加预算）", row.PushAttempts)
	}

	seedUnkRow(t, db, "unk-exh-u", "conv-1", model.BridgeAckStatusUnknown, 1)
	if err := db.WithContext(unkScopeCtx()).Model(&model.MessageHub{}).
		Where("platform = ? AND msg_id = ?", unkPlatform, "unk-exh-u").
		Updates(map[string]any{
			"push_attempts": repository.MaxOutboundPushAttempts,
			"claimed_at":    past,
			"push_error":    "ack_unknown",
		}).Error; err != nil {
		t.Fatalf("预置到界行失败: %v", err)
	}
	if _, err := svc.ClaimPendingOutbound(ctx, unkPlatform, "acc1", 10); err != nil {
		t.Fatalf("触发 exhaust 的认领失败: %v", err)
	}
	row = readUnkRow(t, db, "unk-exh-u")
	if row.Status != model.BridgeAckStatusUnknown || row.PushError != "ack_unknown" {
		t.Errorf("exhaust 改写了 unknown 行: %+v", row)
	}

	seedUnkRow(t, db, "unk-fetch-p", "conv-1", "pending", 1)
	seedUnkRow(t, db, "unk-fetch-u", "conv-1", model.BridgeAckStatusUnknown, 1)
	owed, err := svc.hubRepo.FetchOutboundUndelivered(ctx, unkPlatform, "acc1", InboxOutboundClaimTimeout, 200)
	if err != nil {
		t.Fatalf("FetchOutboundUndelivered 失败: %v", err)
	}
	sawPending := false
	for _, o := range owed {
		if o.MsgID == "unk-fetch-u" {
			t.Errorf("unknown 行进了欠交付集合（会被重投）")
		}
		if o.MsgID == "unk-fetch-p" {
			sawPending = true
		}
	}
	if !sawPending {
		t.Errorf("对照组 pending 行应在欠交付集合（夹具自检）")
	}

	ok, err := svc.hubRepo.ClaimOutboundForPush(ctx, uint64(unkIDOf(t, db, "unk-fetch-u")), InboxOutboundClaimTimeout)
	if err != nil {
		t.Fatalf("ClaimOutboundForPush 失败: %v", err)
	}
	if ok {
		t.Errorf("unknown 行被 SSE 即时下推路径认领（会重发）")
	}
	if ok, err := svc.hubRepo.ClaimOutboundForPush(ctx, uint64(unkIDOf(t, db, "unk-fetch-p")), InboxOutboundClaimTimeout); err != nil || !ok {
		t.Errorf("pending 行应可被 SSE 下推认领: ok=%v err=%v", ok, err)
	}
}

func TestUnknownRow_LegacyAckNoFlip(t *testing.T) {
	db, svc := newUnknownFixture(t)
	ctx := context.Background()
	seedUnkRow(t, db, "unk-leg-1", "conv-1", model.BridgeAckStatusUnknown, 1)

	n, err := svc.AckOutboundDelivered(ctx, unkPlatform, "acc1", []string{"unk-leg-1"})
	if err != nil {
		t.Fatalf("legacy ack 失败: %v", err)
	}
	if n != 0 {
		t.Fatalf("legacy ack 不得翻转 unknown 行: affected=%d", n)
	}

	res, err := svc.AckOutboundDeliveredDetailed(ctx, unkPlatform, "acc1", []string{"unk-leg-1"}, "", model.BridgeAckStatusDelivered, nil)
	if err != nil {
		t.Fatalf("详细 delivered ack 失败: %v", err)
	}
	if res.AffectedCount != 0 {
		t.Errorf("详细 delivered ack 不得翻转 unknown 行: affected=%d", res.AffectedCount)
	}
	sawDuplicate := false
	for _, it := range res.Items {
		if it.Status != model.BridgeAckStatusDuplicate {
			t.Errorf("unknown 行的迟到 delivered ack 应归 duplicate, got %q", it.Status)
		}
		if it.Status == model.BridgeAckStatusDuplicate {
			sawDuplicate = true
		}
	}
	if !sawDuplicate {
		t.Errorf("回执里应有 duplicate 分类项")
	}
	row := readUnkRow(t, db, "unk-leg-1")
	if row.Status != model.BridgeAckStatusUnknown {
		t.Errorf("行被迟到 ack 翻转: %+v", row)
	}
}

func TestLegacyTwoValue_Unchanged(t *testing.T) {
	db, svc := newUnknownFixture(t)
	ctx := context.Background()
	seedUnkRow(t, db, "unk-leg-d", "conv-1", "pending", 1)
	seedUnkRow(t, db, "unk-leg-f", "conv-1", "pending", 1)

	res, err := svc.AckOutboundDeliveredDetailed(ctx, unkPlatform, "acc1", []string{"unk-leg-d"}, "", model.BridgeAckStatusDelivered, nil)
	if err != nil || res.AffectedCount != 1 || res.AckedItemsCount != 1 || res.UnknownItemsCount != 0 {
		t.Fatalf("legacy delivered ack 读数异常: res=%+v err=%v", res, err)
	}
	row := readUnkRow(t, db, "unk-leg-d")
	if row.Status != model.BridgeAckStatusDelivered || row.PushError != "" {
		t.Errorf("delivered 翻转行为变化: %+v", row)
	}

	res, err = svc.AckOutboundDeliveredDetailed(ctx, unkPlatform, "acc1", []string{"unk-leg-f"}, "", model.BridgeAckStatusFailed, nil)
	if err != nil || res.FailedItemsCount != 1 || res.UnknownItemsCount != 0 {
		t.Fatalf("legacy failed ack 读数异常: res=%+v err=%v", res, err)
	}
	row = readUnkRow(t, db, "unk-leg-f")
	if row.Status != model.BridgeAckStatusFailed || row.PushError != "" {
		t.Errorf("failed 翻转行为变化（push_error 必须仍为空）: %+v", row)
	}
}

func TestReconcileUnknownOutbound_TwoTargets(t *testing.T) {
	db, svc := newUnknownFixture(t)
	ctx := context.Background()
	idD := seedUnkRow(t, db, "unk-rec-d", "conv-1", model.BridgeAckStatusUnknown, 1)
	idF := seedUnkRow(t, db, "unk-rec-f", "conv-1", model.BridgeAckStatusUnknown, 1)
	seedUnkRow(t, db, "unk-rec-t", "conv-1", "pending", 1)

	if _, err := svc.ReconcileUnknownOutbound(ctx, unkPlatform, "acc1", []uint{idD}, model.BridgeAckStatusUnknown, "admin_1"); err == nil {
		t.Errorf("target=unknown 应拒绝（unknown→unknown 无意义）")
	}
	if _, err := svc.ReconcileUnknownOutbound(ctx, unkPlatform, "acc1", []uint{idD}, "sent", "admin_1"); err == nil {
		t.Errorf("target=sent 应拒绝")
	}
	if _, err := svc.ReconcileUnknownOutbound(ctx, unkPlatform, "acc1", []uint{idD}, model.BridgeAckStatusDelivered, "  "); err == nil {
		t.Errorf("空 operator 应拒绝（对账必须留操作来源）")
	}

	var before int64
	if err := db.WithContext(unkScopeCtx()).Model(&model.MessageHub{}).
		Where("platform = ? AND status = ?", unkPlatform, model.BridgeAckStatusUnknown).
		Count(&before).Error; err != nil {
		t.Fatalf("计数失败: %v", err)
	}

	if n, err := svc.ReconcileUnknownOutbound(ctx, unkPlatform, "acc1", []uint{idD}, model.BridgeAckStatusDelivered, "admin_1"); err != nil || n != 1 {
		t.Fatalf("对账 delivered 失败: n=%d err=%v", n, err)
	}
	if n, err := svc.ReconcileUnknownOutbound(ctx, unkPlatform, "acc1", []uint{idF}, model.BridgeAckStatusFailed, "api:ops_7"); err != nil || n != 1 {
		t.Fatalf("对账 failed 失败: n=%d err=%v", n, err)
	}

	rowD := readUnkRow(t, db, "unk-rec-d")
	if rowD.Status != model.BridgeAckStatusDelivered || rowD.PushError != "reconciled_unknown:admin_1" {
		t.Errorf("delivered 对账行异常: %+v", rowD)
	}
	rowF := readUnkRow(t, db, "unk-rec-f")
	if rowF.Status != model.BridgeAckStatusFailed || rowF.PushError != "reconciled_unknown:api:ops_7" {
		t.Errorf("failed 对账行异常: %+v", rowF)
	}
	rowT := readUnkRow(t, db, "unk-rec-t")
	if rowT.Status != "pending" || rowT.PushError != "" {
		t.Errorf("pending 行被对账触碰: %+v", rowT)
	}

	var after int64
	if err := db.WithContext(unkScopeCtx()).Model(&model.MessageHub{}).
		Where("platform = ? AND status = ?", unkPlatform, model.BridgeAckStatusUnknown).
		Count(&after).Error; err != nil {
		t.Fatalf("计数失败: %v", err)
	}
	if after != before-2 {
		t.Errorf("unknown 计数未收敛: before=%d after=%d", before, after)
	}

	if n, err := svc.hubRepo.CountOutboundUnknown(ctx, unkPlatform, "acc1"); err != nil || n != after {
		t.Errorf("CountOutboundUnknown = %d err=%v, want %d", n, err, after)
	}
	if n, err := svc.ReconcileUnknownOutbound(ctx, unkPlatform, "acc1", []uint{idD}, model.BridgeAckStatusDelivered, "admin_1"); err != nil || n != 0 {
		t.Errorf("重复对账应 0 行: n=%d err=%v", n, err)
	}
}

func TestReconcileUnknownOutbound_TenantScope(t *testing.T) {
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() {
		tenant.ResetRegistryForTest()
		tenant.SetMode(tenant.ModeOff)
	})
	db, svc := newUnknownFixture(t)
	const (
		tenantA = uint(731)
		tenantB = uint(732)
	)
	idA := seedUnkRow(t, db, "unk-tn-a", "conv-a", model.BridgeAckStatusUnknown, tenantA)
	seedUnkRow(t, db, "unk-tn-b", "conv-b", model.BridgeAckStatusUnknown, tenantB)

	ctxA := tenant.WithTenantID(context.Background(), tenantA)
	if n, err := svc.hubRepo.CountOutboundUnknown(ctxA, unkPlatform, "acc1"); err != nil || n != 1 {
		t.Fatalf("租户作用域计数 = %d err=%v, want 1（仅本租户可见）", n, err)
	}
	if n, err := svc.ReconcileUnknownOutbound(ctxA, unkPlatform, "acc1", []uint{idA}, model.BridgeAckStatusDelivered, "admin_a"); err != nil || n != 1 {
		t.Fatalf("本租户对账失败: n=%d err=%v", n, err)
	}
	rowA := readUnkRow(t, db, "unk-tn-a")
	if rowA.Status != model.BridgeAckStatusDelivered {
		t.Errorf("本租户行未迁移: %+v", rowA)
	}
	rowB := readUnkRow(t, db, "unk-tn-b")
	if rowB.Status != model.BridgeAckStatusUnknown {
		t.Errorf("跨租户行被对账触碰（越界）: %+v", rowB)
	}
	if n, err := svc.ReconcileUnknownOutbound(ctxA, unkPlatform, "acc1", []uint{unkIDOf(t, db, "unk-tn-b")}, model.BridgeAckStatusDelivered, "admin_a"); err != nil || n != 0 {
		t.Errorf("跨租户对账应 0 行: n=%d err=%v", n, err)
	}
	if n, err := svc.hubRepo.CountOutboundUnknown(ctxA, unkPlatform, "acc1"); err != nil || n != 0 {
		t.Errorf("ctxA 计数 = %d err=%v, want 0", n, err)
	}
	if rowB := readUnkRow(t, db, "unk-tn-b"); rowB.Status != model.BridgeAckStatusUnknown {
		t.Errorf("B 行必须仍在库且保持 unknown: %+v", rowB)
	}
}

func TestUnknownRace_ReconcileVsAck_SingleWinner(t *testing.T) {
	db, svc := newUnknownFixture(t)
	ctx := context.Background()

	idR := seedUnkRow(t, db, "unk-race-r", "conv-1", model.BridgeAckStatusUnknown, 1)
	var total atomic.Int64
	var wg sync.WaitGroup
	start1 := make(chan struct{})
	for _, target := range []string{model.BridgeAckStatusDelivered, model.BridgeAckStatusFailed} {
		wg.Add(1)
		go func(target string) {
			defer wg.Done()
			<-start1
			n, _ := svc.ReconcileUnknownOutbound(ctx, unkPlatform, "acc1", []uint{idR}, target, "race_admin")
			total.Add(n)
		}(target)
	}
	close(start1)
	wg.Wait()
	if got := total.Load(); got != 1 {
		t.Fatalf("对账竞争总迁移行数 = %d, want 1（单胜者）", got)
	}
	row := readUnkRow(t, db, "unk-race-r")
	if row.Status != model.BridgeAckStatusDelivered && row.Status != model.BridgeAckStatusFailed {
		t.Fatalf("对账后终态异常: %q", row.Status)
	}

	seedUnkRow(t, db, "unk-race-a", "conv-1", "pending", 1)
	total.Store(0)
	start2 := make(chan struct{})
	for _, st := range []string{model.BridgeAckStatusUnknown, model.BridgeAckStatusDelivered} {
		wg.Add(1)
		go func(st string) {
			defer wg.Done()
			<-start2
			res, err := svc.AckOutboundDeliveredDetailed(ctx, unkPlatform, "acc1", []string{"unk-race-a"}, "", st, nil)
			if err == nil && res != nil {
				total.Add(int64(res.AffectedCount))
			}
		}(st)
	}
	close(start2)
	wg.Wait()
	if got := total.Load(); got != 1 {
		t.Fatalf("ack 竞争总翻转行数 = %d, want 1（单胜者）", got)
	}
	row = readUnkRow(t, db, "unk-race-a")
	if row.Status != model.BridgeAckStatusUnknown && row.Status != model.BridgeAckStatusDelivered {
		t.Fatalf("ack 竞争后终态异常: %q", row.Status)
	}
}
