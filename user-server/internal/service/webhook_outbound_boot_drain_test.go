package service

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/edition"
	"hivemtk-user/internal/pkg/tenant"
)

func TestNewWebhookService_DrainsDueDelayedOnBootWithoutShopAuthorization(t *testing.T) {
	db := delayedReplayTestDB(t)
	priorEdition := edition.Current()
	edition.SetCurrent(edition.TypeCustom)
	t.Cleanup(func() { edition.SetCurrent(priorEdition) })
	ctx := tenant.OnlyTenant(context.Background(), tenant.DefaultTenantID)
	priorIngress := GlobalInboxIngressService()
	SetGlobalInboxIngressService(nil)
	t.Cleanup(func() { SetGlobalInboxIngressService(priorIngress) })

	suffix := fmt.Sprintf("%d", time.Now().UnixNano())
	conv := "conv-boot-" + suffix
	original, rec := seedPendingAIReplay(t, db, ctx, conv, "合成到期回复 "+suffix, model.DelayedKindQuietHours, time.Now().Add(-time.Minute))
	seedReplayAISession(t, db, ctx, rec)
	assertDelayedBridgeClaim(t, db, ctx, original, false)

	svc := NewWebhookService()
	defer svc.Stop(ctx)

	after := readDelayed(t, db, rec.ID)
	if after.Status != model.DelayedStatusFailed {
		t.Fatalf("服务装配时应同步消费并明确拒绝到期回复，status=%q reason=%q", after.Status, after.LastError)
	}
	if !strings.Contains(after.LastError, "capability_mapping_missing") || after.Attempts != 0 || after.SentAt != nil {
		t.Fatalf("缺店铺授权应留下不可重试拒绝且无成功时间，reason=%q attempts=%d sent_at=%v", after.LastError, after.Attempts, after.SentAt)
	}
	rows := hubOutbound(t, db, conv)
	if len(rows) != 1 || rows[0].ID != original.ID || !quietHoursHeld(&rows[0]) || rows[0].PushAttempts != 0 {
		t.Fatalf("缺店铺授权时只能保留原隔离行，实际出站 %d 条", len(rows))
	}
	assertDelayedBridgeClaim(t, db, ctx, original, false)
}
