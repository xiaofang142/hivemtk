package service

import (
	"context"
	"fmt"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil/outboundfixture"

	"gorm.io/gorm"
)

func seedReplayAISession(t *testing.T, database *gorm.DB, ctx context.Context, rec *model.DelayedOutboundReply) *model.CustomerSession {
	t.Helper()
	if err := database.AutoMigrate(&model.CustomerSession{}); err != nil {
		t.Fatal(err)
	}
	session := &model.CustomerSession{
		TenantID: rec.TenantID, SessionID: fmt.Sprintf("review-session-%d-%d", rec.ID, time.Now().UnixNano()),
		Platform: model.Platform(rec.Platform), AccountID: rec.AccountID, UserID: rec.SenderID,
		HandlerType: model.HandlerTypeAI, Status: model.SessionStatusAIHandling,
	}
	if err := database.WithContext(ctx).Create(session).Error; err != nil {
		t.Fatal(err)
	}
	return session
}

func TestDelayedReplayPermission_BothPathsRespectHumanAndNewReply(t *testing.T) {
	for _, path := range []string{"主重放", "离线回扫"} {
		for _, scenario := range []string{"合法AI会话", "人工锁", "人工会话", "较新已答", "会话缺失", "会话已更换"} {
			t.Run(path+"/"+scenario, func(t *testing.T) {
				offline, database := setupOfflineReplaySvc(t)
				svc := newOutboundParityService(t, database)
				svc.ingressSvc = GlobalInboxIngressService()
				ctx := tenant.OnlyTenant(context.Background(), tenant.DefaultTenantID)
				kind := model.DelayedKindQuietHours
				if path == "离线回扫" {
					kind = model.DelayedKindSendRetry
				}
				ctx = OutboundSessionIDToContext(ctx, "permission-original-session")
				original, rec := seedPendingAIReplay(t, database, ctx, "permission-conversation", "合成待投答案", kind, time.Now().Add(-time.Second))
				ctx = localBridgeSubmitContextCustomEdition(t, ctx, rec.Platform, rec.AccountID, "text")
				if scenario != "会话缺失" {
					session := seedReplayAISession(t, database, ctx, rec)
					if scenario != "会话已更换" {
						if err := database.WithContext(ctx).Model(session).Update("session_id", rec.SessionID).Error; err != nil {
							t.Fatal(err)
						}
					}
					if scenario == "人工锁" {
						if err := svc.ingressSvc.LockSessionForHuman(ctx, session.SessionID, "合成接管"); err != nil {
							t.Fatal(err)
						}
						t.Cleanup(func() { _ = svc.ingressSvc.UnlockSessionForHuman(ctx, session.SessionID) })
					}
					if scenario == "人工会话" {
						if err := database.WithContext(ctx).Model(session).Update("handler_type", model.HandlerTypeHuman).Error; err != nil {
							t.Fatal(err)
						}
					}
				}
				wantStatus := model.DelayedStatusSending
				wantRows := 1
				switch scenario {
				case "合法AI会话":
					wantStatus = model.DelayedStatusSent
				case "较新已答":
					wantStatus, wantRows = model.DelayedStatusSuperseded, 2
					seedDeliveredReplayAnswer(t, database, ctx, rec, rec.SenderID, time.Now())
				}
				assertDelayedBridgeClaim(t, database, ctx, original, false)
				if path == "主重放" {
					claims, err := svc.delayedRepo.PickDueForUpdate(ctx, time.Now(), 1)
					if err != nil || len(claims) != 1 || claims[0].ID != rec.ID {
						t.Fatalf("未能取得原任务租约，数量 %d，错误 %v", len(claims), err)
					}
					releaseReplyClaimForTest(t, fmt.Sprintf("delayed-%d-%s", rec.ID, claims[0].ClaimToken))
					svc.replayDelayedOutbound(ctx, &claims[0])
				} else {
					replayed, failed := offline.ReplayDelayedOutbound(ctx, rec.Platform, rec.AccountID, 10)
					if failed != 0 || (replayed == 1) != (wantStatus == model.DelayedStatusSent) || replayed > 1 {
						t.Fatalf("回扫结果不符合会话权限，成功 %d，失败 %d", replayed, failed)
					}
				}
				stored := readDelayed(t, database, rec.ID)
				if stored.Status != wantStatus || (stored.SentAt != nil) != (wantStatus == model.DelayedStatusSent) || stored.Attempts != 0 {
					t.Fatalf("重放任务状态 %s，期望 %s，成功时间 %v，次数 %d", stored.Status, wantStatus, stored.SentAt, stored.Attempts)
				}
				if stored.ClaimToken == "" || (stored.LeaseUntil != nil) != (wantStatus == model.DelayedStatusSending) {
					t.Fatalf("任务认领或租约释放不符合状态 %s", wantStatus)
				}
				if rows := hubOutbound(t, database, rec.ConversationID); len(rows) != wantRows {
					t.Fatalf("重放不得新增出站，实际 %d 条，期望 %d 条", len(rows), wantRows)
				}
				assertDelayedBridgeClaim(t, database, ctx, original, wantStatus == model.DelayedStatusSent)
			})
		}
	}
}

func seedDeliveredReplayAnswer(t *testing.T, database *gorm.DB, ctx context.Context, task *model.DelayedOutboundReply, receiverID string, sentAt time.Time) {
	t.Helper()
	answer := &model.MessageHub{
		TenantID: task.TenantID, Platform: task.Platform, AccountID: task.AccountID,
		ConversationID: task.ConversationID, MsgID: "human-answer-" + task.ConversationID, Direction: "outbound",
		Status: "delivered", Content: "合成人工已解决", SentAt: sentAt, MsgType: model.MsgTypeText, ReceiverID: receiverID,
	}
	outboundfixture.HumanReply(t, database.WithContext(ctx), answer)
	if err := database.WithContext(ctx).Create(answer).Error; err != nil {
		t.Fatal(err)
	}
}
